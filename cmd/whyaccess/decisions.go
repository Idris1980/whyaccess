package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/history"
	"github.com/Idris1980/whyaccess/internal/sv"
)

// Besluten om vad som är meningen sparas i en fil bland användarens egna
// inställningar. Åtkomsternas id:n är unika mellan organisationer, så samma
// fil räcker för alla. Besluten för det påhittade företaget sparas inte.

func decisionPath() string {
	p, err := configPath()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(p), "beslut.json")
}

func loadDecisions(path string) ([]engine.Decision, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ds []engine.Decision
	if err := json.Unmarshal(data, &ds); err != nil {
		return nil, fmt.Errorf("filen med besluten är skadad: %s", path)
	}
	return ds, nil
}

// saveDecisions skriver en ny fil och byter sedan namn på den, så att ett
// avbrott inte lämnar en halv fil.
func saveDecisions(path string, ds []engine.Decision) error {
	if path == "" {
		return errors.New("hittar ingen plats att spara besluten på")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(ds, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".ny"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *session) decisions() []engine.Decision {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.demo {
		return append([]engine.Decision(nil), s.made...)
	}
	ds, err := loadDecisions(s.store)
	if err != nil {
		// Hellre visa allt än att dölja något på osäkra grunder.
		fmt.Fprintln(os.Stderr, err)
	}
	return ds
}

// change byter beslutet för key mot d, eller tar bort det om d är nil.
func (s *session) change(key string, d *engine.Decision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ds := s.made
	if !s.demo {
		// Läs filen på nytt: ett annat fönster kan ha sparat något.
		var err error
		if ds, err = loadDecisions(s.store); err != nil {
			return err
		}
	}
	kept := []engine.Decision{}
	for _, x := range ds {
		if x.Key != key {
			kept = append(kept, x)
		}
	}
	if d != nil {
		kept = append(kept, *d)
	}
	if s.demo {
		s.made = kept
		return nil
	}
	return saveDecisions(s.store, kept)
}

func (s *session) accept(body []byte) error {
	var in struct{ Key, Note string }
	if err := json.Unmarshal(body, &in); err != nil {
		return err
	}
	if in.Note = strings.TrimSpace(in.Note); in.Note == "" {
		return errors.New("skriv varför åtkomsten ska finnas")
	}
	s.mu.Lock()
	snap, by := s.snap, s.st.Name
	s.mu.Unlock()
	f := engine.Find(snap, in.Key)
	if f == nil {
		return errors.New("åtkomsten finns inte längre. Klicka på Uppdatera")
	}
	// Vad som gäller hämtas ur det inlästa, aldrig från sidan.
	d := engine.Decision{Key: in.Key, Facets: f.Facets(), Title: sv.ReviewTitle(snap, f), Note: in.Note, By: by, At: now()}
	if err := s.change(in.Key, &d); err != nil {
		return err
	}
	_, where := sv.Place(snap, f.Resource)
	return s.note(snap.Tenant, history.Entry{At: d.At, Kind: history.Accepted, Title: d.Title, Where: where, Note: d.Note, Key: d.Key})
}

func (s *session) unaccept(body []byte) error {
	var in struct{ Key string }
	if err := json.Unmarshal(body, &in); err != nil {
		return err
	}
	var d *engine.Decision
	for _, x := range s.decisions() {
		if x.Key == in.Key {
			d = &x
		}
	}
	snap := s.get()
	if d == nil || snap == nil {
		return errors.New("godkännandet finns inte längre")
	}
	if err := s.change(in.Key, nil); err != nil {
		return err
	}
	// Godkännandet ska synas även om det är äldre än historiken.
	where := ""
	if f := engine.Find(snap, in.Key); f != nil {
		_, where = sv.Place(snap, f.Resource)
	}
	es := []history.Entry{{Kind: history.Undone, Title: d.Title, Where: where, Note: d.Note, Key: d.Key}}
	return s.note(snap.Tenant, es...)
}

// note skriver i historiken efter ett beslut som redan är sparat.
func (s *session) note(tenant string, es ...history.Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.log(tenant, es...); err != nil {
		return fmt.Errorf("beslutet är sparat, men det gick inte att skriva i historiken: %w", err)
	}
	return nil
}
