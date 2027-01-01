package sv

import (
	"strings"
	"testing"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/testdata"
)

// En länk för vem som helst når fler än dem som finns i katalogen. Det måste
// synas, annars ser antalet personer ut som hela svaret.
func TestWhoAnyone(t *testing.T) {
	s, err := snapshot.Parse(testdata.Exempelbolaget)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"Prislista 2027.pdf": true, "Budget 2027.xlsx": false} {
		r := s.FindResource(name)[0]
		all, err := engine.Who(s, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		v := BuildWho(s, r, all)
		if v.Anyone != want || strings.Contains(strings.Join(v.Summary, " "), "utanför organisationen") != want {
			t.Errorf("%s: %v %q", name, v.Anyone, v.Summary)
		}
	}
}
