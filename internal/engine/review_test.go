package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

func findingSigs(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		what := ""
		switch {
		case f.Link != nil:
			what = "link:" + f.Link.ID
		case f.Grant != nil:
			what = "grant:" + f.Grant.Principal + "@" + f.Resource.ID
		case f.Disabled != nil:
			what = "disabled:" + f.Disabled.ID
		}
		out = append(out, fmt.Sprintf("%d %s", f.Score, what))
	}
	return out
}

func TestReviewExempelbolaget(t *testing.T) {
	got := strings.Join(findingSigs(Review(load(t))), "\n")
	// Intranätet (alla läser), den utgångna länken till Karin och rollen som
	// måste slås på (PIM) ska inte vara med.
	want := strings.Join([]string{
		"65 link:l-prislista-alla",
		"55 grant:sp-ekonomi-besokare@ekonomi",
		"55 link:l-ekonomidok-org",
		"45 link:l-budget-johan",
		"45 grant:u-mikael@sub-produktion",
		"40 disabled:u-petra",
		"35 grant:u-karin@st-ekonomi",
	}, "\n")
	if got != want {
		t.Errorf("fick:\n%s\n\nvill ha:\n%s", got, want)
	}
}

func parse(t *testing.T, js string) *snapshot.Snapshot {
	t.Helper()
	s, err := snapshot.Parse([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Samma gästgrupp på flera mappar blir en punkt, men den känsliga mappen
// står för sig och kommer först.
func TestReviewMerge(t *testing.T) {
	s := parse(t, `{"tenant":"X","takenAt":"2026-11-22T10:00:00Z",
	"users":[{"id":"g","name":"G","upn":"g","guest":true}],
	"groups":[{"id":"grp","name":"Externa","kind":"security","members":["g"]}],
	"resources":[
	 {"id":"s","name":"Projekt","kind":"site","grants":[{"principal":"grp","role":"read"}]},
	 {"id":"s/a","name":"A","kind":"folder","parent":"s","uniquePermissions":true,"grants":[{"principal":"grp","role":"read"}]},
	 {"id":"s/b","name":"B","kind":"folder","parent":"s","uniquePermissions":true,"grants":[{"principal":"grp","role":"read"}]},
	 {"id":"s/l","name":"Löner","kind":"folder","parent":"s","uniquePermissions":true,"grants":[{"principal":"grp","role":"read"}]}],
	"links":[]}`)
	fs := Review(s)
	if len(fs) != 2 || fs[0].Resource.ID != "s/l" || fs[0].Score != 65 || len(fs[0].More) != 0 {
		t.Fatalf("fel: %v", findingSigs(fs))
	}
	if fs[1].Resource.ID != "s" || len(fs[1].More) != 2 {
		t.Errorf("sammanslagningen: %s, %d till", fs[1].Resource.ID, len(fs[1].More))
	}
}

// En mapp med egna behörigheter under en delad mapp nås inte av länken.
func TestReviewSensitiveStopsAtUnique(t *testing.T) {
	js := `{"tenant":"X","takenAt":"2026-11-22T10:00:00Z","users":[],"groups":[],
	"resources":[
	 {"id":"s","name":"Projekt","kind":"site"},
	 {"id":"s/m","name":"Mapp","kind":"folder","parent":"s"},
	 {"id":"s/m/l","name":"Löner","kind":"folder","parent":"s/m"%s}],
	"links":[{"id":"l","resource":"s/m","scope":"anyone","role":"edit","expires":"2027-01-01T00:00:00Z"}]}`
	if fs := Review(parse(t, fmt.Sprintf(js, ""))); len(fs) != 1 || fs[0].Score != 100 {
		t.Errorf("ärvd: %v", findingSigs(fs))
	}
	if fs := Review(parse(t, fmt.Sprintf(js, `,"uniquePermissions":true`))); len(fs) != 1 || fs[0].Score != 70 {
		t.Errorf("egna behörigheter: %v", findingSigs(fs))
	}
}

func TestSensitiveName(t *testing.T) {
	for name, want := range map[string]bool{
		"Löner": true, "Lönelista 2026.xlsx": true, "lo\u0308ner": true, "HR": true, "HR-policy.docx": true, "Anställningsavtal": true,
		"Christina.jpg": false, "Lönsamhet.pptx": false, "Personalhandbok.pdf": false, "Chrome.exe": false,
	} {
		if got := sensitiveName(name); got != want {
			t.Errorf("%q = %v", name, got)
		}
	}
}
