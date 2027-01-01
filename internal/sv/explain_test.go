package sv

import (
	"strings"
	"testing"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// Rådet måste stänga alla vägar, även länken.
func TestRemedyClosesEverything(t *testing.T) {
	s, err := snapshot.Parse([]byte(`{"tenant":"X","takenAt":"2027-01-01T12:00:00Z",
	"users":[{"id":"a","name":"Anna","upn":"a"},{"id":"b","name":"Bo","upn":"b"}],
	"groups":[{"id":"g","name":"Sälj","kind":"m365","members":["b"]},{"id":"g_o","name":"Sälj (ägare)","kind":"m365","members":["a"]}],
	"resources":[{"id":"s","name":"S","kind":"site","grants":[{"principal":"g_o","role":"full"}]}],
	"links":[{"id":"l","resource":"s","scope":"organization","role":"edit"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		user, why string
		steps     []string
	}{
		{"a", "Anna äger ”Sälj”.", []string{"Ta bort Anna som ägare av ”Sälj”", "Ta bort länken"}},
		{"b", "Det finns en länk till webbplatsen ”S”. Den som har fått länken kommer in.", []string{"Ta bort länken"}},
	} {
		r, err := engine.Explain(s, tt.user, "s")
		if err != nil {
			t.Fatal(err)
		}
		v := BuildExplain(s, r)
		if v.Why != tt.why {
			t.Errorf("%s: %q", tt.user, v.Why)
		}
		if len(v.Remedy.Lines) != len(tt.steps) {
			t.Fatalf("%s: %q", tt.user, v.Remedy.Lines)
		}
		for i, want := range tt.steps {
			if !strings.HasPrefix(v.Remedy.Lines[i], want) {
				t.Errorf("%s: %q, väntade %q", tt.user, v.Remedy.Lines[i], want)
			}
		}
	}
}
