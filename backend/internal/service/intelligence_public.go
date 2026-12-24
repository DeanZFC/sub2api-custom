package service

import (
	"context"
	"errors"
	"time"
)

type PublicIntelligenceGroup struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	Models           []string `json:"models"`
	HasLegacyResults bool     `json:"has_legacy_results"`
}
type PublicIntelligenceDirectory struct {
	RoundsVisible bool                      `json:"rounds_visible"`
	Groups        []PublicIntelligenceGroup `json:"groups"`
}

type PublicIntelligenceRound struct {
	ID         string                   `json:"id"`
	StartedAt  time.Time                `json:"started_at"`
	FinishedAt time.Time                `json:"finished_at"`
	State      string                   `json:"state"`
	Types      []PublicIntelligenceType `json:"types,omitempty"`
}

type PublicIntelligenceType struct {
	Key  string `json:"key"`
	Name string `json:"name,omitempty"`
}

type PublicIntelligenceCheck struct {
	Name   string `json:"name,omitempty"`
	Key    string `json:"key"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type PublicIntelligenceArtwork struct {
	Key  string `json:"key,omitempty"`
	Name string `json:"name"`
	HTML string `json:"html"`
}
type PublicIntelligenceSample struct {
	Artworks      []PublicIntelligenceArtwork `json:"artworks,omitempty"`
	Model         string                      `json:"model"`
	Effort        string                      `json:"effort"`
	Verdict       string                      `json:"verdict"`
	Checks        []PublicIntelligenceCheck   `json:"checks"`
	ArtworkStatus string                      `json:"artwork_status"`
	OutputHTML    string                      `json:"output_html"`
}

type PublicIntelligenceRoundDetails struct {
	Samples []PublicIntelligenceSample `json:"samples"`
}

type PublicIntelligenceRepository interface {
	PublicIntelligenceDirectory(context.Context, int64) (*PublicIntelligenceDirectory, error)
	PublicIntelligenceRounds(context.Context, int64, int64, string) ([]PublicIntelligenceRound, error)
	PublicIntelligenceRoundDetails(context.Context, int64, int64, string, string) (*PublicIntelligenceRoundDetails, error)
	PublicIntelligenceProbes(context.Context, int64, int64, string) ([]PublicIntelligenceProbe, error)
	PublicIntelligenceProbeRounds(context.Context, int64, int64, string) ([]PublicIntelligenceProbe, error)
	PublicIntelligenceRoundProbes(context.Context, int64, int64, string, string) ([]PublicIntelligenceProbe, error)
}

func (s *ScheduledTestService) PublicIntelligence() (PublicIntelligenceRepository, error) {
	if s != nil {
		if repo, ok := s.resultRepo.(PublicIntelligenceRepository); ok {
			return repo, nil
		}
	}
	return nil, errors.New("intelligence monitoring unavailable")
}
