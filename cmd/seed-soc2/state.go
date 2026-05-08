package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// State is the on-disk seeding state. Every command reads it at start and
// writes it back at the end, so commands can be invoked independently.
type State struct {
	BaseURL              string            `json:"base_url"`
	AdminEmail           string            `json:"admin_email"`
	OrganizationID       string            `json:"organization_id,omitempty"`
	OrganizationName     string            `json:"organization_name,omitempty"`
	APIKeyToken          string            `json:"api_key_token,omitempty"`
	APIKeyID             string            `json:"api_key_id,omitempty"`
	FrameworkID          string            `json:"framework_id,omitempty"`
	FrameworkName        string            `json:"framework_name,omitempty"`
	ControlIDsBySection  map[string]string `json:"control_ids_by_section,omitempty"`
	MeasureIDsByEvidence map[string]string `json:"measure_ids_by_evidence,omitempty"`
}

func defaultStatePath() string {
	if v := os.Getenv("SEED_SOC2_STATE"); v != "" {
		return v
	}
	return filepath.Join("contrib", "dkt-docker-vm", "soc2", "state.json")
}

func loadState(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &State{
			ControlIDsBySection:  map[string]string{},
			MeasureIDsByEvidence: map[string]string{},
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("parse state: %w", err)
	}
	if s.ControlIDsBySection == nil {
		s.ControlIDsBySection = map[string]string{}
	}
	if s.MeasureIDsByEvidence == nil {
		s.MeasureIDsByEvidence = map[string]string{}
	}
	return &s, nil
}

func saveState(path string, s *State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("mkdir state dir: %w", err)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	return os.Rename(tmp, path)
}
