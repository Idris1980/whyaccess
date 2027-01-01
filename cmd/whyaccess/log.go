package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/history"
	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/internal/sv"
)

// Historiken sparas bredvid besluten. För det påhittade företaget finns den
// bara i minnet.

func (s *session) logPath() string {
	if s.store == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.store), "historik.jsonl")
}

// log skriver rader i historiken, med vem och vilken organisation. Anropas med
// låset.
func (s *session) log(tenant string, es ...history.Entry) error {
	for i := range es {
		es[i].Tenant, es[i].By, es[i].UPN = tenant, s.st.Name, s.st.UPN
		if es[i].At.IsZero() {
			es[i].At = now()
		}
	}
	if s.demo {
		s.logged = append(s.logged, es...)
		return nil
	}
	return history.Append(s.logPath(), es...)
}

func now() time.Time { return time.Now().UTC().Truncate(time.Second) }

// history ger raderna för organisationen som visas, äldst först.
func (s *session) history() ([]history.Entry, int, error) {
	ds := s.decisions()
	s.mu.Lock()
	snap, demo, es := s.snap, s.demo, append([]history.Entry(nil), s.logged...)
	path := s.logPath()
	s.mu.Unlock()
	if snap == nil {
		return nil, 0, nil
	}
	damaged := 0
	if !demo {
		var err error
		if es, damaged, err = history.Load(path); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return nil, 0, fmt.Errorf("historiken gick inte att läsa: %s", path)
		}
	}
	out := []history.Entry{}
	seen := map[string]bool{}
	for _, e := range es {
		if e.Tenant == snap.Tenant {
			out = append(out, e)
			seen[e.Key+e.At.String()] = true
		}
	}
	// Godkännanden från tiden innan historiken fanns.
	old := []history.Entry{}
	fs := engine.Review(snap)
	for i := range fs {
		for _, d := range ds {
			if d.Key == fs[i].Key() && !seen[d.Key+d.At.String()] {
				_, where := sv.Place(snap, fs[i].Resource)
				old = append(old, history.Entry{At: d.At, Tenant: snap.Tenant, By: d.By, Kind: history.Accepted, Title: d.Title, Where: where, Note: d.Note, Key: d.Key})
			}
		}
	}
	return append(old, out...), damaged, nil
}

// changes är det som har försvunnit mellan två läsningar. place är resursen som
// visas; för den räknas även vilka personer som inte längre kommer in.
func changes(old, now *snapshot.Snapshot, place string) []history.Entry {
	var out []history.Entry
	for _, c := range engine.Gone(old, now) {
		k := history.Changed
		if c.Removed {
			k = history.Removed
		}
		_, where := sv.Place(old, c.Finding.Resource)
		out = append(out, history.Entry{Kind: k, Title: sv.ReviewTitle(old, c.Finding), Where: where, Key: c.Finding.Key()})
	}
	if lost := engine.Lost(old, now, place); len(lost) > 0 {
		title, where := sv.Place(old, old.Resource(place))
		e := history.Entry{Kind: history.Lost, Title: title, Where: where}
		for _, u := range lost {
			e.People = append(e.People, u.Name)
		}
		out = append(out, e)
	}
	return out
}
