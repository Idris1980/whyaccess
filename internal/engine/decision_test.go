package engine

import (
	"fmt"
	"testing"
	"time"
)

func TestDecision(t *testing.T) {
	// Alla anställda får mappen; %s är rollen, %s det som ligger i den och %s länken.
	find := func(role, file, link string) []Finding {
		return Review(parse(t, fmt.Sprintf(`{"tenant":"X","takenAt":"2027-01-01T10:00:00Z",
		"users":[{"id":"a","name":"A","upn":"a"},{"id":"b","name":"B","upn":"b"},{"id":"c","name":"C","upn":"c"},{"id":"d","name":"D","upn":"d"},{"id":"e","name":"E","upn":"e"},{"id":"x","name":"X","upn":"x","disabled":true}],
		"groups":[{"id":"alla","name":"Alla","kind":"security","members":["a","b","c","d","e"]}],
		"resources":[{"id":"s","name":"S","kind":"site","grants":[{"principal":"alla","role":"%s"},{"principal":"x","role":"read"}]},
		 {"id":"s/f","name":"%s","kind":"file","parent":"s"}],
		"links":[%s]}`, role, file, link)))
	}
	pick := func(fs []Finding, prefix string) *Finding {
		for i := range fs {
			if k := fs[i].Key(); len(k) >= len(prefix) && k[:len(prefix)] == prefix {
				return &fs[i]
			}
		}
		t.Fatalf("hittar inte %q", prefix)
		return nil
	}
	now := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	decide := func(f *Finding) []Decision {
		return []Decision{{Key: f.Key(), Facets: f.Facets(), At: now}}
	}
	check := func(what string, f *Finding, ds []Decision, at time.Time, want DecisionState) {
		t.Helper()
		if _, got := Judge(f, ds, at); got != want {
			t.Errorf("%s: %v, väntade %v", what, got, want)
		}
	}

	edit := pick(find("edit", "Meny.docx", ""), "grant|alla")
	ds := decide(edit)
	check("utan beslut", edit, nil, now, DecisionNone)
	check("oförändrat", pick(find("edit", "Meny.docx", ""), "grant|alla"), ds, now, DecisionValid)
	check("efter ett år", edit, ds, now.Add(366*24*time.Hour), DecisionOld)
	check("starkare roll", pick(find("full", "Meny.docx", ""), "grant|alla"), ds, now, DecisionOutgrown)
	check("känslig fil", pick(find("edit", "Löner.xlsx", ""), "grant|alla"), ds, now, DecisionOutgrown)
	check("svagare roll", pick(find("edit", "Meny.docx", ""), "grant|alla"), decide(pick(find("full", "Meny.docx", ""), "grant|alla")), now, DecisionValid)

	link := `{"id":"l","resource":"s/f","scope":"%s","role":"read"}`
	org := decide(pick(find("read", "Meny.docx", fmt.Sprintf(link, "organization")), "link|l"))
	check("länken öppnas för alla", pick(find("read", "Meny.docx", fmt.Sprintf(link, "anyone")), "link|l"), org, now, DecisionOutgrown)

	off := pick(find("read", "Meny.docx", ""), "disabled|x")
	check("avstängt konto", off, decide(off), now, DecisionValid)
	more := pick(find("read", "Meny.docx", `{"id":"l","resource":"s/f","scope":"users","role":"edit","recipients":["x"]}`), "disabled|x")
	check("avstängt konto får mer", more, decide(off), now, DecisionOutgrown)
	for k := ReasonAnyoneLink; k <= ReasonNoExpiry; k++ {
		if reasonNames[k] == "" {
			t.Errorf("anledning %d saknar namn", k)
		}
	}
}
