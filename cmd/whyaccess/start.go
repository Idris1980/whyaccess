package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// config är det start kommer ihåg mellan gångerna.
type config struct {
	Tenant string `json:"tenant"`
	Client string `json:"client"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "whyaccess", "config.json"), nil
}

func loadConfig() config {
	var c config
	if p, err := configPath(); err == nil {
		if data, err := os.ReadFile(p); err == nil {
			json.Unmarshal(data, &c)
		}
	}
	return c
}

func saveConfig(c config) (string, error) {
	p, err := configPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	data, _ := json.MarshalIndent(c, "", "  ")
	return p, os.WriteFile(p, append(data, '\n'), 0o600)
}

// reparse gör en kontrollerad kopia, med uppslagen byggda.
func reparse(s *snapshot.Snapshot) (*snapshot.Snapshot, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return snapshot.Parse(data)
}

// find ger id:t för resursen med den adressen, oavsett stora och små bokstäver.
func find(s *snapshot.Snapshot, addr string) string {
	addr = strings.TrimRight(addr, "/")
	for _, r := range s.Resources {
		if strings.EqualFold(r.ID, addr) {
			return r.ID
		}
	}
	return ""
}
