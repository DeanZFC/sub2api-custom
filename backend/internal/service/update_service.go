package service

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/sysutil"
	"github.com/Wei-Shaw/sub2api/internal/updatepolicy"
	"golang.org/x/mod/semver"
)

var (
	ErrNoUpdateAvailable         = infraerrors.Conflict("ALREADY_UP_TO_DATE", "no update available; current version is latest")
	ErrRollbackVersionNotAllowed = infraerrors.BadRequest("ROLLBACK_VERSION_NOT_ALLOWED", "version is not in the allowed rollback list")
	ErrSourceBuildUpdateRequired = infraerrors.Conflict("SOURCE_BUILD_UPDATE_REQUIRED", "source builds must be updated with git pull and rebuilt")
)

const (
	updateCacheKey     = "update_check_cache"
	updateChannel      = "published-image-v1"
	updateCacheTTL     = 1200 // 20 minutes
	githubRepo         = "DeanZFC/sub2api-custom"
	projectDisplayName = "sub2api-custom"

	// Security: allowed download domains for updates
	allowedDownloadHost = "github.com"
	allowedAssetHost    = "objects.githubusercontent.com"

	// Security: max download size (500MB)
	maxDownloadSize = 500 * 1024 * 1024

	// Rollback: expose at most the 3 most recent versions older than current
	maxRollbackVersions = 3
	// Fetch a few extra releases so filtering (current/newer/prerelease) still leaves enough candidates
	rollbackFetchPageSize = 15
)

// UpdateCache defines cache operations for update service
type UpdateCache interface {
	GetUpdateInfo(ctx context.Context) (string, error)
	SetUpdateInfo(ctx context.Context, data string, ttl time.Duration) error
}

// GitHubReleaseClient 获取 GitHub release 信息的接口
type GitHubReleaseClient interface {
	FetchLatestRelease(ctx context.Context, repo string) (*GitHubRelease, error)
	FetchRecentReleases(ctx context.Context, repo string, perPage int) ([]*GitHubRelease, error)
	FetchRepositoryFile(ctx context.Context, repo, ref, filePath string) ([]byte, error)
	DownloadFile(ctx context.Context, url, dest string, maxSize int64) error
	FetchChecksumFile(ctx context.Context, url string) ([]byte, error)
}

// UpdateService handles software updates
type UpdateService struct {
	cache          UpdateCache
	githubClient   GitHubReleaseClient
	currentVersion string
	buildType      string // "source" for manual builds, "release" for CI builds
	sourceAgent    SourceUpdateAgent

	// Optional test seams; nil uses production sysutil implementations.
	executablePathFn func() (string, error)
	verifyBinaryFn   func(ctx context.Context, path string) error
}

// NewUpdateService creates a new UpdateService
func NewUpdateService(cache UpdateCache, githubClient GitHubReleaseClient, version, buildType string) *UpdateService {
	return &UpdateService{
		cache:          cache,
		githubClient:   githubClient,
		currentVersion: version,
		buildType:      buildType,
	}
}

// SetSourceUpdateAgent attaches the host updater for container deployments,
// including containers running prebuilt release binaries.
func (s *UpdateService) SetSourceUpdateAgent(agent SourceUpdateAgent) {
	if s == nil {
		return
	}
	s.sourceAgent = agent
}

func (s *UpdateService) SourceUpdateConfigured() bool {
	return s != nil && s.sourceAgent != nil
}

func (s *UpdateService) sourceUpdateReady(ctx context.Context) bool {
	if !s.SourceUpdateConfigured() {
		return false
	}
	healthCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return s.sourceAgent.Health(healthCtx) == nil
}

func (s *UpdateService) StartSourceUpdate(ctx context.Context, requestID, expectedVersion string) (SourceUpdateJob, error) {
	if s == nil || s.sourceAgent == nil {
		return SourceUpdateJob{}, ErrSourceUpdaterUnavailable
	}
	return s.sourceAgent.Start(ctx, requestID, expectedVersion)
}

func (s *UpdateService) SourceUpdateStatus(ctx context.Context, jobID string) (SourceUpdateJob, error) {
	if s == nil || s.sourceAgent == nil {
		return SourceUpdateJob{}, ErrSourceUpdaterUnavailable
	}
	return s.sourceAgent.Status(ctx, jobID)
}

// UpdateInfo contains update information
type UpdateInfo struct {
	CurrentVersion      string       `json:"current_version"`
	LatestVersion       string       `json:"latest_version"`
	HasUpdate           bool         `json:"has_update"`
	SourceUpdateEnabled bool         `json:"source_update_enabled,omitempty"`
	HostUpdateManaged   bool         `json:"host_update_managed,omitempty"`
	ReleaseInfo         *ReleaseInfo `json:"release_info,omitempty"`
	Cached              bool         `json:"cached"`
	Warning             string       `json:"warning,omitempty"`
	BuildType           string       `json:"build_type"` // "source" or "release"
}

// ReleaseInfo contains GitHub release details
type ReleaseInfo struct {
	Name        string  `json:"name"`
	Body        string  `json:"body"`
	PublishedAt string  `json:"published_at"`
	HTMLURL     string  `json:"html_url"`
	Assets      []Asset `json:"assets,omitempty"`
}

// Asset represents a release asset
type Asset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"download_url"`
	Size        int64  `json:"size"`
}

// GitHubRelease represents GitHub API response
type GitHubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	PublishedAt string        `json:"published_at"`
	HTMLURL     string        `json:"html_url"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	Assets      []GitHubAsset `json:"assets"`
}

// RollbackVersion describes a release version the system can roll back to
type RollbackVersion struct {
	Version     string `json:"version"` // without "v" prefix, e.g. "0.1.146"
	PublishedAt string `json:"published_at"`
	HTMLURL     string `json:"html_url"`
}

type GitHubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// CheckUpdate checks for available updates
func (s *UpdateService) CheckUpdate(ctx context.Context, force bool) (*UpdateInfo, error) {
	// Try cache first
	if !force {
		if cached, err := s.getFromCache(ctx); err == nil && cached != nil {
			cached.SourceUpdateEnabled = s.sourceUpdateReady(ctx)
			cached.HostUpdateManaged = s.SourceUpdateConfigured()
			return cached, nil
		}
	}

	info, err := s.fetchPublishedUpdate(ctx)
	if err != nil {
		// Return cached on error
		if cached, cacheErr := s.getFromCache(ctx); cacheErr == nil && cached != nil {
			cached.SourceUpdateEnabled = s.sourceUpdateReady(ctx)
			cached.HostUpdateManaged = s.SourceUpdateConfigured()
			cached.Warning = "Using cached data: " + err.Error()
			return cached, nil
		}
		return &UpdateInfo{
			CurrentVersion:      s.currentVersion,
			LatestVersion:       s.currentVersion,
			HasUpdate:           false,
			SourceUpdateEnabled: s.sourceUpdateReady(ctx),
			HostUpdateManaged:   s.SourceUpdateConfigured(),
			Warning:             err.Error(),
			BuildType:           s.buildType,
		}, nil
	}
	info.SourceUpdateEnabled = s.sourceUpdateReady(ctx)
	info.HostUpdateManaged = s.SourceUpdateConfigured()

	// Cache result
	s.saveToCache(ctx, info)
	return info, nil
}

// PerformUpdate downloads and applies the update
// Uses atomic file replacement pattern for safe in-place updates
func (s *UpdateService) PerformUpdate(ctx context.Context) error {
	if s.SourceUpdateConfigured() {
		return ErrSourceUpdaterUnavailable
	}
	if s.buildType == "source" {
		return ErrSourceBuildUpdateRequired
	}
	info, err := s.CheckUpdate(ctx, true)
	if err != nil {
		return err
	}

	if !info.HasUpdate {
		return ErrNoUpdateAvailable
	}

	return s.applyReleaseAssets(ctx, info.ReleaseInfo.Assets)
}

// applyReleaseAssets downloads the platform archive from the given release assets,
// verifies its checksum, and atomically swaps the running binary.
// Shared by PerformUpdate (latest) and RollbackToVersion (specific older version).
func (s *UpdateService) applyReleaseAssets(ctx context.Context, releaseAssets []Asset) error {
	// Find matching archive and checksum for current platform
	archiveName := s.getArchiveName()
	var downloadURL string
	var checksumURL string

	for _, asset := range releaseAssets {
		if strings.Contains(asset.Name, archiveName) && !strings.HasSuffix(asset.Name, ".txt") {
			downloadURL = asset.DownloadURL
		}
		if asset.Name == "checksums.txt" {
			checksumURL = asset.DownloadURL
		}
	}

	if downloadURL == "" {
		return fmt.Errorf("no compatible release found for %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	// SECURITY: Validate download URL is from trusted domain
	if err := validateDownloadURL(downloadURL); err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}
	if checksumURL != "" {
		if err := validateDownloadURL(checksumURL); err != nil {
			return fmt.Errorf("invalid checksum URL: %w", err)
		}
	}

	// Resolve canonical on-disk executable path (safe across multiple hot reloads on Linux
	// where /proc/self/exe would otherwise follow a renamed ".backup" inode).
	exePath, err := s.resolveExecutablePath()
	if err != nil {
		return fmt.Errorf("failed to get executable path: %w", err)
	}

	exeDir := filepath.Dir(exePath)

	// Create temp directory in the SAME directory as executable
	// This ensures os.Rename is atomic (same filesystem)
	tempDir, err := os.MkdirTemp(exeDir, ".sub2api-update-*")
	if err != nil {
		return fmt.Errorf("failed to create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	// Download archive
	archivePath := filepath.Join(tempDir, filepath.Base(downloadURL))
	if err := s.downloadFile(ctx, downloadURL, archivePath); err != nil {
		return fmt.Errorf("download failed: %w", err)
	}

	// Verify checksum if available
	if checksumURL != "" {
		if err := s.verifyChecksum(ctx, archivePath, checksumURL); err != nil {
			return fmt.Errorf("checksum verification failed: %w", err)
		}
	}

	// Extract binary from archive (preserve .exe extension on Windows so preflight CreateProcess succeeds)
	extractedName := "sub2api"
	if runtime.GOOS == "windows" {
		extractedName = "sub2api.exe"
	}
	newBinaryPath := filepath.Join(tempDir, extractedName)
	if err := s.extractBinary(archivePath, newBinaryPath); err != nil {
		return fmt.Errorf("extraction failed: %w", err)
	}

	// Set executable permission before verification and replacement
	if err := os.Chmod(newBinaryPath, 0755); err != nil {
		return fmt.Errorf("chmod failed: %w", err)
	}

	// Verify executable format, CPU architecture, and runnable preflight check
	// BEFORE touching the active binary on disk.
	if err := s.verifyBinary(ctx, newBinaryPath); err != nil {
		return fmt.Errorf("binary verification failed: %w", err)
	}

	// Atomic replacement using rename pattern:
	// 1. Rename current -> backup (atomic on Unix)
	// 2. Rename new -> current (atomic on Unix, same filesystem)
	// If step 2 fails, restore backup
	backupPath := exePath + ".backup"

	// Remove old backup if exists; if locked by a retiring process (e.g. on Windows), move it aside.
	if removeErr := os.Remove(backupPath); removeErr != nil && !os.IsNotExist(removeErr) {
		_ = os.Rename(backupPath, fmt.Sprintf("%s.old.%d", backupPath, time.Now().UnixNano()))
	}

	// Step 1: Move current binary to backup
	if err := os.Rename(exePath, backupPath); err != nil {
		return fmt.Errorf("backup failed: %w", err)
	}

	// Step 2: Move new binary to target location (atomic, same filesystem)
	if err := os.Rename(newBinaryPath, exePath); err != nil {
		// Restore backup on failure
		if restoreErr := os.Rename(backupPath, exePath); restoreErr != nil {
			return fmt.Errorf("replace failed and restore failed: %w (restore error: %v)", err, restoreErr)
		}
		return fmt.Errorf("replace failed (restored backup): %w", err)
	}

	// Success - backup file is kept for rollback capability
	// It will be cleaned up on next successful update
	return nil
}

// Rollback restores the previous version
func (s *UpdateService) Rollback() error {
	if s.SourceUpdateConfigured() {
		return ErrSourceBuildUpdateRequired
	}
	exePath, err := s.resolveExecutablePath()
	if err != nil {
		return fmt.Errorf("failed to get executable path: %w", err)
	}

	backupFile := exePath + ".backup"
	if _, err := os.Stat(backupFile); os.IsNotExist(err) {
		return fmt.Errorf("no backup found")
	}

	if err := sysutil.VerifyBinaryForCurrentPlatform(backupFile); err != nil {
		return fmt.Errorf("backup binary verification failed: %w", err)
	}

	// Atomic two-step swap (also safe on platforms that disallow renaming directly over an open executable)
	stagingOld := exePath + ".rollback-old"
	_ = os.Remove(stagingOld)
	hadCurrent := false
	if _, statErr := os.Stat(exePath); statErr == nil {
		if err := os.Rename(exePath, stagingOld); err != nil {
			return fmt.Errorf("rollback staging failed: %w", err)
		}
		hadCurrent = true
	}

	if err := os.Rename(backupFile, exePath); err != nil {
		if hadCurrent {
			_ = os.Rename(stagingOld, exePath)
		}
		return fmt.Errorf("rollback failed: %w", err)
	}
	if hadCurrent {
		_ = os.Remove(stagingOld)
	}

	return nil
}

func (s *UpdateService) resolveExecutablePath() (string, error) {
	if s.executablePathFn != nil {
		return s.executablePathFn()
	}
	return sysutil.TargetExecutableFile("")
}

func (s *UpdateService) verifyBinary(ctx context.Context, path string) error {
	if s.verifyBinaryFn != nil {
		return s.verifyBinaryFn(ctx, path)
	}
	return sysutil.VerifyBinaryRunnable(ctx, path)
}

// ListRollbackVersions returns up to maxRollbackVersions release versions that are
// strictly older than the current version (the current version itself is excluded),
// newest first. Draft and prerelease entries are skipped.
func (s *UpdateService) ListRollbackVersions(ctx context.Context) ([]RollbackVersion, error) {
	releases, err := s.fetchRollbackCandidates(ctx)
	if err != nil {
		return nil, err
	}

	versions := make([]RollbackVersion, 0, len(releases))
	for _, r := range releases {
		versions = append(versions, RollbackVersion{
			Version:     strings.TrimPrefix(r.TagName, "v"),
			PublishedAt: r.PublishedAt,
			HTMLURL:     r.HTMLURL,
		})
	}
	return versions, nil
}

// RollbackToVersion downloads and installs a specific older version.
// The target must be one of the versions returned by ListRollbackVersions;
// anything else (including the current version) is rejected.
func (s *UpdateService) RollbackToVersion(ctx context.Context, version string) error {
	if s.SourceUpdateConfigured() {
		return ErrSourceBuildUpdateRequired
	}
	target := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if target == "" {
		return ErrRollbackVersionNotAllowed
	}

	releases, err := s.fetchRollbackCandidates(ctx)
	if err != nil {
		return err
	}

	var match *GitHubRelease
	for _, r := range releases {
		if strings.TrimPrefix(r.TagName, "v") == target {
			match = r
			break
		}
	}
	if match == nil {
		return ErrRollbackVersionNotAllowed
	}

	assets := make([]Asset, len(match.Assets))
	for i, a := range match.Assets {
		assets[i] = Asset{
			Name:        a.Name,
			DownloadURL: a.BrowserDownloadURL,
			Size:        a.Size,
		}
	}

	return s.applyReleaseAssets(ctx, assets)
}

// fetchRollbackCandidates fetches recent releases and keeps the newest
// maxRollbackVersions entries strictly older than the current version.
func (s *UpdateService) fetchRollbackCandidates(ctx context.Context) ([]*GitHubRelease, error) {
	releases, err := s.githubClient.FetchRecentReleases(ctx, githubRepo, rollbackFetchPageSize)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(releases))
	candidates := make([]*GitHubRelease, 0, maxRollbackVersions)
	for _, r := range releases {
		if r == nil || r.Draft || r.Prerelease {
			continue
		}
		v := strings.TrimPrefix(r.TagName, "v")
		if v == "" || seen[v] {
			continue
		}
		// Only versions strictly older than current (also excludes current itself)
		if compareVersions(v, s.currentVersion) >= 0 {
			continue
		}
		seen[v] = true
		candidates = append(candidates, r)
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		return compareVersions(
			strings.TrimPrefix(candidates[i].TagName, "v"),
			strings.TrimPrefix(candidates[j].TagName, "v"),
		) > 0
	})

	if len(candidates) > maxRollbackVersions {
		candidates = candidates[:maxRollbackVersions]
	}
	return candidates, nil
}

// A manifest is uploaded last by release CI. Branch commits and unfinished
// releases must never be advertised as an installable update. Custom tags are
// semver prereleases, so /releases/latest is intentionally not used.
func (s *UpdateService) fetchPublishedUpdate(ctx context.Context) (*UpdateInfo, error) {
	releases, err := s.githubClient.FetchRecentReleases(ctx, githubRepo, 30)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(releases, func(i, j int) bool {
		if releases[i] == nil {
			return false
		}
		if releases[j] == nil {
			return true
		}
		return compareVersions(releases[i].TagName, releases[j].TagName) > 0
	})
	var invalid error
	for _, r := range releases {
		if r == nil || r.Draft || !updatepolicy.ValidVersion(r.TagName) {
			continue
		}
		expectedURL, _ := updatepolicy.AssetURL(r.TagName)
		ready := false
		for _, a := range r.Assets {
			if a.Name == updatepolicy.AssetName && a.BrowserDownloadURL == expectedURL && a.Size > 0 && a.Size <= updatepolicy.MaxManifestSize {
				ready = true
				break
			}
		}
		if !ready {
			continue
		}
		raw, fetchErr := s.githubClient.FetchChecksumFile(ctx, expectedURL)
		if fetchErr != nil {
			return nil, fmt.Errorf("read release readiness manifest: %w", fetchErr)
		}
		manifest, parseErr := updatepolicy.Parse(raw, r.TagName)
		if parseErr != nil {
			invalid = parseErr
			continue
		}
		if _, supported := manifest.Images[runtime.GOARCH]; !supported {
			continue
		}
		assets := make([]Asset, 0, len(r.Assets))
		for _, a := range r.Assets {
			assets = append(assets, Asset{Name: a.Name, DownloadURL: a.BrowserDownloadURL, Size: a.Size})
		}
		return &UpdateInfo{CurrentVersion: s.currentVersion, LatestVersion: strings.TrimPrefix(r.TagName, "v"), HasUpdate: compareVersions(s.currentVersion, r.TagName) < 0, BuildType: s.buildType, ReleaseInfo: &ReleaseInfo{Name: r.Name, Body: r.Body, PublishedAt: r.PublishedAt, HTMLURL: r.HTMLURL, Assets: assets}}, nil
	}
	if invalid != nil {
		return nil, invalid
	}
	return &UpdateInfo{CurrentVersion: s.currentVersion, LatestVersion: s.currentVersion, BuildType: s.buildType}, nil
}

func (s *UpdateService) downloadFile(ctx context.Context, downloadURL, dest string) error {
	return s.githubClient.DownloadFile(ctx, downloadURL, dest, maxDownloadSize)
}

func (s *UpdateService) getArchiveName() string {
	osName := runtime.GOOS
	arch := runtime.GOARCH
	return fmt.Sprintf("%s_%s", osName, arch)
}

// validateDownloadURL checks if the URL is from an allowed domain
// SECURITY: This prevents SSRF and ensures downloads only come from trusted GitHub domains
func validateDownloadURL(rawURL string) error {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}

	// Must be HTTPS
	if parsedURL.Scheme != "https" {
		return fmt.Errorf("only HTTPS URLs are allowed")
	}

	// Check against allowed hosts
	host := parsedURL.Host
	// GitHub release URLs can be from github.com or objects.githubusercontent.com
	if host != allowedDownloadHost &&
		!strings.HasSuffix(host, "."+allowedDownloadHost) &&
		host != allowedAssetHost &&
		!strings.HasSuffix(host, "."+allowedAssetHost) {
		return fmt.Errorf("download from untrusted host: %s", host)
	}

	return nil
}

func (s *UpdateService) verifyChecksum(ctx context.Context, filePath, checksumURL string) error {
	// Download checksums file
	checksumData, err := s.githubClient.FetchChecksumFile(ctx, checksumURL)
	if err != nil {
		return fmt.Errorf("failed to download checksums: %w", err)
	}

	// Calculate file hash
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actualHash := hex.EncodeToString(h.Sum(nil))

	// Find expected hash in checksums file
	fileName := filepath.Base(filePath)
	scanner := bufio.NewScanner(strings.NewReader(string(checksumData)))
	for scanner.Scan() {
		line := scanner.Text()
		parts := strings.Fields(line)
		if len(parts) == 2 && parts[1] == fileName {
			if parts[0] == actualHash {
				return nil
			}
			return fmt.Errorf("checksum mismatch: expected %s, got %s", parts[0], actualHash)
		}
	}

	return fmt.Errorf("checksum not found for %s", fileName)
}

func (s *UpdateService) extractBinary(archivePath, destPath string) error {
	if strings.HasSuffix(strings.ToLower(archivePath), ".zip") {
		return extractBinaryFromZip(archivePath, destPath)
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	var reader io.Reader = f

	// Handle gzip compression
	if strings.HasSuffix(archivePath, ".gz") || strings.HasSuffix(archivePath, ".tar.gz") || strings.HasSuffix(archivePath, ".tgz") {
		gzr, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer func() { _ = gzr.Close() }()
		reader = gzr
	}

	// Handle tar archive
	if strings.Contains(archivePath, ".tar") {
		tr := tar.NewReader(reader)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}

			// SECURITY: Prevent Zip Slip / Path Traversal attack
			// Only allow files with safe base names, no directory traversal
			baseName := filepath.Base(hdr.Name)

			// Check for path traversal attempts
			if strings.Contains(hdr.Name, "..") {
				return fmt.Errorf("path traversal attempt detected: %s", hdr.Name)
			}

			// Validate the entry is a regular file
			if hdr.Typeflag != tar.TypeReg {
				continue // Skip directories and special files
			}

			// Only extract the specific binary we need
			if baseName == "sub2api" || baseName == "sub2api.exe" {
				// Additional security: limit file size (max 500MB)
				const maxBinarySize = 500 * 1024 * 1024
				if hdr.Size > maxBinarySize {
					return fmt.Errorf("binary too large: %d bytes (max %d)", hdr.Size, maxBinarySize)
				}

				out, err := os.Create(destPath)
				if err != nil {
					return err
				}

				// Use LimitReader to prevent decompression bombs
				limited := io.LimitReader(tr, maxBinarySize)
				if _, err := io.Copy(out, limited); err != nil {
					_ = out.Close()
					return err
				}
				if err := out.Close(); err != nil {
					return err
				}
				return nil
			}
		}
		return fmt.Errorf("binary not found in archive")
	}

	// Direct copy for non-tar files (with size limit)
	const maxBinarySize = 500 * 1024 * 1024
	out, err := os.Create(destPath)
	if err != nil {
		return err
	}

	limited := io.LimitReader(reader, maxBinarySize)
	if _, err := io.Copy(out, limited); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func extractBinaryFromZip(archivePath, destPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()

	const maxBinarySize = 500 * 1024 * 1024
	for _, entry := range zr.File {
		cleanName := filepath.ToSlash(entry.Name)
		if strings.Contains(cleanName, "..") {
			return fmt.Errorf("path traversal attempt detected: %s", entry.Name)
		}
		if entry.FileInfo().IsDir() || !entry.Mode().IsRegular() {
			continue
		}
		baseName := filepath.Base(cleanName)
		if baseName != "sub2api" && baseName != "sub2api.exe" {
			continue
		}
		if entry.UncompressedSize64 > uint64(maxBinarySize) {
			return fmt.Errorf("binary too large: %d bytes (max %d)", entry.UncompressedSize64, maxBinarySize)
		}

		rc, err := entry.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(destPath)
		if err != nil {
			_ = rc.Close()
			return err
		}
		limited := io.LimitReader(rc, maxBinarySize+1)
		written, copyErr := io.Copy(out, limited)
		_ = rc.Close()
		if copyErr != nil {
			_ = out.Close()
			return copyErr
		}
		if written > maxBinarySize {
			_ = out.Close()
			return fmt.Errorf("binary exceeds maximum allowed size (%d bytes)", maxBinarySize)
		}
		return out.Close()
	}
	return fmt.Errorf("binary not found in zip archive")
}

func (s *UpdateService) getFromCache(ctx context.Context) (*UpdateInfo, error) {
	if s.cache == nil {
		return nil, fmt.Errorf("no update cache")
	}
	data, err := s.cache.GetUpdateInfo(ctx)
	if err != nil {
		return nil, err
	}

	var cached struct {
		Latest      string       `json:"latest"`
		ReleaseInfo *ReleaseInfo `json:"release_info"`
		Timestamp   int64        `json:"timestamp"`
		Repository  string       `json:"repository"`
		Channel     string       `json:"channel"`
		BuildType   string       `json:"build_type"`
	}
	if err := json.Unmarshal([]byte(data), &cached); err != nil {
		return nil, err
	}

	if time.Now().Unix()-cached.Timestamp > updateCacheTTL {
		return nil, fmt.Errorf("cache expired")
	}
	if cached.Channel != updateChannel || cached.Repository != githubRepo || cached.BuildType != s.buildType {
		return nil, fmt.Errorf("cache belongs to a different update source")
	}

	return &UpdateInfo{
		CurrentVersion:      s.currentVersion,
		LatestVersion:       cached.Latest,
		HasUpdate:           compareVersions(s.currentVersion, cached.Latest) < 0,
		SourceUpdateEnabled: s.sourceUpdateReady(ctx),
		HostUpdateManaged:   s.SourceUpdateConfigured(),
		ReleaseInfo:         cached.ReleaseInfo,
		Cached:              true,
		BuildType:           s.buildType,
	}, nil
}

func (s *UpdateService) saveToCache(ctx context.Context, info *UpdateInfo) {
	if s.cache == nil {
		return
	}
	cacheData := struct {
		Latest      string       `json:"latest"`
		ReleaseInfo *ReleaseInfo `json:"release_info"`
		Timestamp   int64        `json:"timestamp"`
		Repository  string       `json:"repository"`
		Channel     string       `json:"channel"`
		BuildType   string       `json:"build_type"`
	}{
		Latest:      info.LatestVersion,
		ReleaseInfo: info.ReleaseInfo,
		Timestamp:   time.Now().Unix(),
		Repository:  githubRepo,
		Channel:     updateChannel,
		BuildType:   s.buildType,
	}

	data, _ := json.Marshal(cacheData)
	_ = s.cache.SetUpdateInfo(ctx, string(data), time.Duration(updateCacheTTL)*time.Second)
}

// compareVersions compares two semantic versions
func compareVersions(current, latest string) int {
	currentSemver := canonicalVersion(current)
	latestSemver := canonicalVersion(latest)
	if currentSemver != "" && latestSemver != "" {
		return semver.Compare(currentSemver, latestSemver)
	}
	currentParts := parseVersion(current)
	latestParts := parseVersion(latest)

	for i := 0; i < 3; i++ {
		if currentParts[i] < latestParts[i] {
			return -1
		}
		if currentParts[i] > latestParts[i] {
			return 1
		}
	}
	return 0
}

func canonicalVersion(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if !strings.HasPrefix(value, "v") {
		value = "v" + value
	}
	if !semver.IsValid(value) {
		return ""
	}
	return value
}

func parseVersion(v string) [3]int {
	v = strings.TrimPrefix(v, "v")
	if idx := strings.IndexByte(v, '-'); idx != -1 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	result := [3]int{0, 0, 0}
	for i := 0; i < len(parts) && i < 3; i++ {
		if parsed, err := strconv.Atoi(parts[i]); err == nil {
			result[i] = parsed
		}
	}
	return result
}
