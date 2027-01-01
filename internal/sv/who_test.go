package sv

import (
	"slices"
	"testing"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// Avstängda konton visas i listan men räknas inte i siffrorna.
func TestWhoDoesNotCountDisabled(t *testing.T) {
	s, err := snapshot.Parse([]byte(`{"tenant":"X","takenAt":"2027-01-01T12:00:00Z",
	"users":[{"id":"a","name":"A","upn":"a"},{"id":"b","name":"B","upn":"b","disabled":true},
	         {"id":"c","name":"C","upn":"c"},{"id":"d","name":"D","upn":"d","disabled":true}],
	"groups":[],
	"resources":[{"id":"s","name":"S","kind":"site","grants":[{"principal":"a","role":"read"},{"principal":"b","role":"read"}]}],
	"links":[{"id":"l","resource":"s","scope":"organization","role":"edit"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	all, err := engine.Who(s, "s")
	if err != nil {
		t.Fatal(err)
	}
	v := BuildWho(s, s.Resource("s"), all)
	if len(v.Firm) != 2 || len(v.ViaLink) != 2 {
		t.Errorf("alla ska visas: %d fasta, %d med länk", len(v.Firm), len(v.ViaLink))
	}
	for _, want := range []string{"1 person har fast åtkomst.", "1 person till kan komma åt om de har fått en länk.",
		"2 avstängda konton är inte medräknade. De kan inte logga in nu."} {
		if !slices.Contains(v.Summary, want) {
			t.Errorf("saknar %q i %q", want, v.Summary)
		}
	}
}
