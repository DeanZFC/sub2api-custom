package lmfpd

import (
	"embed"
	"encoding/json"
	"fmt"
)

// Official Dubias reference data snapshot. See VERSION for the pinned source commit.
//
//go:embed shared_detector.bin reference.json
var referenceFS embed.FS

// LoadEmbedded constructs a detector exclusively from the versioned application bundle.
func LoadEmbedded() (*Detector, error) {
	bankBytes, err := referenceFS.ReadFile("reference.json")
	if err != nil {
		return nil, err
	}
	b := &bank{}
	if err := json.Unmarshal(bankBytes, b); err != nil {
		return nil, fmt.Errorf("decode embedded reference bank: %w", err)
	}
	detectorBytes, err := referenceFS.ReadFile(detectorFile)
	if err != nil {
		return nil, err
	}
	det, err := decodeDetector(detectorBytes)
	if err != nil {
		return nil, fmt.Errorf("decode embedded detector: %w", err)
	}
	return newDetector(b, det)
}
