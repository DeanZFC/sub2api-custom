package service

import (
	"context"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/net/publicsuffix"
)

// The endpoint is private configuration. Do not include it in public settings
// or pass a raw DirectAccessState to the browser.
type DirectAccessConfig struct {
	Enabled      bool   `json:"enabled"`
	Endpoint     string `json:"endpoint"`
	MaxIPs       int    `json:"max_ips"`
	Instructions string `json:"instructions"`
}

type DirectAccessRequest struct {
	ID             int64          `json:"id"`
	UserID         int64          `json:"user_id"`
	UserEmail      string         `json:"user_email"`
	IPs            []string       `json:"ips"`
	PreviousIPs    []string       `json:"previous_ips"`
	Reason         string         `json:"reason"`
	Status         string         `json:"status"`
	Note           string         `json:"note"`
	ReviewerID     *int64         `json:"reviewer_id"`
	CreatedAt      time.Time      `json:"created_at"`
	ReviewedAt     *time.Time     `json:"reviewed_at"`
	RevokedAt      *time.Time     `json:"revoked_at"`
	RevokedBy      *int64         `json:"revoked_by"`
	RevokeReason   string         `json:"revoke_reason"`
	SharedIPCounts map[string]int `json:"shared_ip_counts,omitempty"`
}

type DirectAccessState struct {
	Config DirectAccessConfig `json:"-"`
	Active *DirectAccessRequest
	Latest *DirectAccessRequest
}

type DirectAccessView struct {
	Enabled      bool                 `json:"enabled"`
	MaxIPs       int                  `json:"max_ips"`
	Instructions string               `json:"instructions"`
	Endpoint     string               `json:"endpoint,omitempty"`
	Active       *DirectAccessRequest `json:"active,omitempty"`
	Latest       *DirectAccessRequest `json:"latest,omitempty"`
}

type DirectAccessFilter struct {
	View, Search   string
	Page, PageSize int
}

type DirectAccessRepository interface {
	Config(context.Context) (*DirectAccessConfig, error)
	SaveConfig(context.Context, DirectAccessConfig) error
	State(ctx context.Context, userID int64) (*DirectAccessState, error)
	Submit(ctx context.Context, userID int64, ips []string, reason string) error
	Decide(ctx context.Context, id, actorID int64, action, note string) error
	List(context.Context, DirectAccessFilter) ([]DirectAccessRequest, int64, error)
	Allowed(ctx context.Context, userID int64, ip, host string) (bool, error)
}

type DirectAccessService struct {
	repo DirectAccessRepository
}

func NewDirectAccessService(repo DirectAccessRepository) *DirectAccessService {
	return &DirectAccessService{repo: repo}
}

// netip.IsGlobalUnicast includes shared, documentation, benchmark and reserved blocks.
var excludedDirectAccessPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func IsDirectAccessIP(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is4() || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	for _, prefix := range excludedDirectAccessPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

func validDirectHost(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if len(label) < 1 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	tld := labels[len(labels)-1]
	_, icann := publicsuffix.PublicSuffix(tld)
	return icann
}

func validDirectText(text string, maxLen int) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0) && utf8.RuneCountInString(text) <= maxLen
}

var errDirectAdmin = infraerrors.Forbidden("DIRECT_ACCESS_ADMIN_REQUIRED", "Full administrator access is required")

func (s *DirectAccessService) Config(ctx context.Context) (*DirectAccessConfig, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, errDirectAdmin
	}
	return s.repo.Config(ctx)
}

func (s *DirectAccessService) SaveConfig(ctx context.Context, cfg DirectAccessConfig) (*DirectAccessConfig, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, errDirectAdmin
	}
	cfg.Endpoint = strings.ToLower(strings.TrimSpace(cfg.Endpoint))
	if cfg.Endpoint != "" || cfg.Enabled {
		u, err := url.Parse(cfg.Endpoint)
		if err != nil || u.Scheme != "https" || !validDirectHost(u.Host) || (cfg.Endpoint != "https://"+u.Host && cfg.Endpoint != "https://"+u.Host+"/") {
			return nil, infraerrors.BadRequest("INVALID_DIRECT_ACCESS_ENDPOINT", "Use a public HTTPS domain without a port, path or query")
		}
		cfg.Endpoint = "https://" + u.Host
	}
	cfg.Instructions = strings.TrimSpace(cfg.Instructions)
	if !validDirectText(cfg.Instructions, 2000) {
		return nil, infraerrors.BadRequest("INVALID_DIRECT_ACCESS_INSTRUCTIONS", "Instructions must be at most 2000 characters")
	}
	if cfg.MaxIPs < 1 || cfg.MaxIPs > 20 {
		return nil, infraerrors.BadRequest("INVALID_DIRECT_ACCESS_LIMIT", "IP limit must be between 1 and 20")
	}
	if err := s.repo.SaveConfig(ctx, cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (s *DirectAccessService) State(ctx context.Context, userID int64) (*DirectAccessView, error) {
	st, err := s.repo.State(ctx, userID)
	if err != nil {
		return nil, err
	}
	view := &DirectAccessView{Enabled: st.Config.Enabled, MaxIPs: st.Config.MaxIPs}
	if !view.Enabled {
		return view, nil
	}
	view.Instructions = st.Config.Instructions
	// Admin identity and associations with other users are never part of the user's view.
	forUser := func(req *DirectAccessRequest) *DirectAccessRequest {
		if req == nil || req.UserID != userID {
			return nil
		}
		item := *req
		item.ReviewerID = nil
		item.RevokedBy = nil
		item.SharedIPCounts = nil
		return &item
	}
	view.Latest = forUser(st.Latest)
	if active := forUser(st.Active); active != nil && active.Status == "approved" && len(active.IPs) > 0 {
		view.Active = active
		view.Endpoint = st.Config.Endpoint
	}
	return view, nil
}

func (s *DirectAccessService) Submit(ctx context.Context, userID int64, ips []string, reason string) error {
	if len(ips) < 1 || len(ips) > 20 {
		return infraerrors.BadRequest("DIRECT_ACCESS_IP_LIMIT", "Invalid number of IP addresses")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || !validDirectText(reason, 200) {
		return infraerrors.BadRequest("INVALID_DIRECT_ACCESS_REASON", "Provide a reason of 1–200 characters")
	}
	normalized := make([]string, 0, len(ips))
	seen := make(map[string]bool, len(ips))
	for _, value := range ips {
		v := strings.TrimSpace(value)
		if !IsDirectAccessIP(v) || seen[v] {
			return infraerrors.BadRequest("INVALID_DIRECT_ACCESS_IP", "Provide unique public IPv4 addresses")
		}
		seen[v] = true
		normalized = append(normalized, v)
	}
	sort.Strings(normalized)
	return s.repo.Submit(ctx, userID, normalized, reason)
}

func (s *DirectAccessService) Withdraw(ctx context.Context, userID, id int64) error {
	return s.repo.Decide(ctx, id, userID, "withdraw", "")
}

func (s *DirectAccessService) Review(ctx context.Context, actorID, id int64, action, note string) error {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return errDirectAdmin
	}
	switch action {
	case "approve":
		note = ""
	case "reject", "revoke":
		note = strings.TrimSpace(note)
		if note == "" || !validDirectText(note, 200) {
			return infraerrors.BadRequest("INVALID_DIRECT_ACCESS_NOTE", "Provide a reason of 1–200 characters")
		}
	default:
		return infraerrors.BadRequest("INVALID_DIRECT_ACCESS_ACTION", "Unknown approval action")
	}
	return s.repo.Decide(ctx, id, actorID, action, note)
}

func (s *DirectAccessService) List(ctx context.Context, f DirectAccessFilter) ([]DirectAccessRequest, int64, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, 0, errDirectAdmin
	}
	f.Search = strings.TrimSpace(f.Search)
	if (f.View != "pending" && f.View != "active" && f.View != "history") || !validDirectText(f.Search, 254) || f.Page < 1 || f.Page > 10000000 || f.PageSize < 1 || f.PageSize > 1000 {
		return nil, 0, infraerrors.BadRequest("INVALID_DIRECT_ACCESS_FILTER", "Invalid direct access filters")
	}
	return s.repo.List(ctx, f)
}

// Allowed checks the current configuration and grant in one database snapshot.
// A zero userID is reserved for the coarse pre-authentication check at ingress.
func (s *DirectAccessService) Allowed(ctx context.Context, userID int64, ip, host string) (bool, error) {
	if userID < 0 || !IsDirectAccessIP(ip) || !validDirectHost(host) {
		return false, nil
	}
	return s.repo.Allowed(ctx, userID, ip, host)
}
