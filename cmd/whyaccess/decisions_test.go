package main

import (
	"os"
	"testing"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/sv"
)

func TestDecisions(t *testing.T) {
	s := newFakeSession(t, &fake{})
	do(t, s, "login", config{})
	wait(t, s, "sites")
	do(t, s, "read", map[string]any{"sites": []string{host + "salj"}})
	wait(t, s, "ready")
	view := func(s *session) sv.ReviewView { return sv.BuildReview(s.get(), engine.Review(s.get()), s.decisions()) }
	before := view(s)
	key := before.Items[0].Key
	if err := s.Do("accept", []byte(`{"key":"`+"link|l"+`","note":"  "}`)); err == nil {
		t.Error("gick att godkänna utan anledning")
	}
	if err := s.Do("accept", []byte(`{"key":"påhittad","note":"x"}`)); err == nil {
		t.Error("gick att godkänna något som inte finns")
	}
	do(t, s, "accept", map[string]string{"key": key, "note": "Alla säljare behöver den"})
	v := view(s)
	if len(v.Items) != len(before.Items)-1 || len(v.Accepted) != 1 || v.Accepted[0].Key != key {
		t.Fatalf("efter beslut: %d kvar, %+v", len(v.Items), v.Accepted)
	}
	// Ett nytt fönster minns beslutet.
	n := newSession(config{}, false, false, "")
	n.store, n.snap = s.store, s.snap
	if v := view(n); len(v.Accepted) != 1 {
		t.Error("beslutet glömdes")
	}
	do(t, s, "unaccept", map[string]string{"key": key})
	if v := view(s); len(v.Items) != len(before.Items) {
		t.Error("gick inte att ångra")
	}

	// En skadad fil får inte dölja något eller skrivas över.
	if err := os.WriteFile(s.store, []byte("{trasig"), 0o600); err != nil {
		t.Fatal(err)
	}
	if v := view(s); len(v.Accepted) != 0 {
		t.Error("en skadad fil dolde något")
	}
	if err := s.Do("accept", []byte(`{"key":"link|l","note":"x"}`)); err == nil {
		t.Error("en skadad fil skrevs över")
	}

	// Det påhittade företaget sparas aldrig.
	do(t, s, "demo", nil)
	do(t, s, "accept", map[string]string{"key": view(s).Items[0].Key, "note": "prov"})
	if v := view(s); len(v.Accepted) != 1 {
		t.Error("beslutet syns inte i provet")
	}
	if data, _ := os.ReadFile(s.store); string(data) != "{trasig" {
		t.Error("provet skrev till filen")
	}
}
