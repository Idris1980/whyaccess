package sv

import (
	"strings"
	"testing"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/testdata"
)

// Varje punkt i listan har steg som tar bort den och en färdig fråga.
func TestFixForAll(t *testing.T) {
	s, err := snapshot.Parse(testdata.Exempelbolaget)
	if err != nil {
		t.Fatal(err)
	}
	fs := engine.Review(s)
	for i := range fs {
		it, steps := reviewItem(s, &fs[i]), Fix(s, &fs[i])
		t.Logf("%s\n  %s\n  %q", it.Title, strings.Join(steps, "\n  "), it.Message)
		if strings.Contains(strings.Join(steps, " "), "alla i organisationen") && fs[i].Disabled != nil {
			t.Errorf("stänger ute alla för ett avstängt konto: %q", steps)
		}
		if len(steps) == 0 || !strings.HasSuffix(it.Message, "?") {
			t.Errorf("%s: %q %q", it.Title, steps, it.Message)
		}
	}
}

// På en fil syns både vad som ärvs och att ägare alltid kommer in.
func TestBuildManage(t *testing.T) {
	s, err := snapshot.Parse([]byte(`{"tenant":"x","takenAt":"2027-01-01T00:00:00Z","users":[{"id":"u","name":"U"}],
	"groups":[{"id":"g_o","name":"G (ägare)","kind":"m365","members":["u"]},{"id":"g","name":"G","kind":"m365","members":["u"]}],
	"resources":[{"id":"https://x.sharepoint.com/sites/a","name":"A","kind":"site","uniquePermissions":true,"grants":[{"principal":"g_o","role":"full"}]},
	{"id":"https://x.sharepoint.com/sites/a/D","name":"D","kind":"library","parent":"https://x.sharepoint.com/sites/a"},
	{"id":"https://x.sharepoint.com/sites/a/D/f 1.docx","name":"f 1.docx","kind":"file","parent":"https://x.sharepoint.com/sites/a/D"}],"links":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	r := s.Resource("https://x.sharepoint.com/sites/a/D/f 1.docx")
	v := BuildManage(s, r)
	text := strings.Join(v.Notes, "\n")
	if v.Open == "" || v.Incomplete || !strings.Contains(text, "ärver sina behörigheter från webbplatsen") || !strings.Contains(text, "kan alltid komma in") {
		t.Errorf("%+v", v)
	}
	if got := PlaceURL(s, r); got != "https://x.sharepoint.com/sites/a/D" {
		t.Error(got)
	}
}

func TestSharePointURL(t *testing.T) {
	for id, want := range map[string]string{
		"https://x.sharepoint.com/sites/a/Shared Documents/50% #1": "https://x.sharepoint.com/sites/a/Shared%20Documents/50%25%20%231",
		"https://x.sharepoint.com.ond.se/a":                        "",
		"https://ond.se/x.sharepoint.com":                          "",
		"https://ond.se@x.sharepoint.com/a":                        "",
		"http://x.sharepoint.com/a":                                "",
		"file:///c:/windows":                                       "",
		"salj":                                                     "",
	} {
		if got := sharePointURL(id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}
