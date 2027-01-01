package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/history"
)

func TestHistory(t *testing.T) {
	f := &fake{}
	s := newFakeSession(t, f)
	do(t, s, "login", config{})
	wait(t, s, "sites")
	do(t, s, "read", map[string]any{"sites": []string{host + "salj"}})
	n := wait(t, s, "ready").Loaded
	refresh := func(body any) {
		t.Helper()
		do(t, s, "refresh", body)
		n++
		for range 1000 {
			if v, _ := s.State(); !v.(state).Busy && v.(state).Loaded == n {
				if v.(state).Error != "" {
					t.Error(v.(state).Error)
				}
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("blev aldrig klar")
	}
	kinds := func() string {
		t.Helper()
		es, damaged, err := s.history()
		if err != nil || damaged != 0 {
			t.Fatal(damaged, err)
		}
		var out []string
		for _, e := range es {
			out = append(out, string(e.Kind))
			if e.By != "Idris Altun" || e.Tenant != "Exempel AB" || e.At.IsZero() {
				t.Errorf("%+v", e)
			}
		}
		return strings.Join(out, " ")
	}
	file := map[string]string{"resource": host + "salj/Dok/Avtal.docx"}

	do(t, s, "accept", map[string]string{"key": "link|l", "note": "behövs"})
	do(t, s, "unaccept", map[string]string{"key": "link|l"})
	refresh(file) // inget har hänt
	if got := kinds(); got != "accepted undone" {
		t.Fatal(got)
	}
	// Att platsen inte går att läsa är ingen borttagning.
	f.denied = true
	refresh(file)
	f.denied = false
	refresh(nil)
	if got := kinds(); got != "accepted undone" {
		t.Fatal(got)
	}
	f.fixed = true
	refresh(file)
	refresh(file)
	if got := kinds(); got != "accepted undone removed lost" {
		t.Fatal(got)
	}
	es, _, _ := s.history()
	if got := strings.Join(es[3].People, ","); got != "Erik Berg,Oskar Dahl,Sara Lind" {
		t.Error(got)
	}

	// Ett nytt fönster minns, och en annan organisation ser inget av det.
	m := newSession(config{}, false, false, "")
	m.store, m.snap = s.store, s.snap
	if es, _, _ := m.history(); len(es) != 4 {
		t.Errorf("%d rader i ett nytt fönster", len(es))
	}
	before, _ := os.ReadFile(s.logPath())
	do(t, s, "demo", nil)
	do(t, s, "accept", map[string]string{"key": engine.Review(s.get())[0].Key(), "note": "prov"})
	if es, _, _ := s.history(); len(es) != 1 || es[0].Kind != history.Accepted {
		t.Errorf("i provet: %+v", es)
	}
	if after, _ := os.ReadFile(s.logPath()); string(after) != string(before) {
		t.Error("provet skrev i historiken")
	}
}
