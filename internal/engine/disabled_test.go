package engine

import "testing"

// Ett avstängt konto som bara kommer in som en av alla ska inte vara med: det
// finns inget att ta bort. Är kontot också med på egen hand räknas bara det.
func TestDisabledOnlyViaEveryone(t *testing.T) {
	build := func(members string) []Finding {
		s := parse(t, `{"tenant":"X","takenAt":"2026-11-22T10:00:00Z",
		"users":[{"id":"m","name":"Maria","upn":"m","disabled":true},{"id":"a","name":"A","upn":"a"}],
		"groups":[{"id":"sp","name":"Medlemmar på All Company","kind":"sharepoint","site":"all","members":["special:everyone-except-external"]},
		 {"id":"inner","name":"Inre","kind":"security","members":[`+members+`]},
		 {"id":"g","name":"Sälj","kind":"m365","members":["a","inner"]}],
		"resources":[{"id":"all","name":"All Company","kind":"site","grants":[{"principal":"sp","role":"edit"}]},
		 {"id":"salj","name":"Sälj","kind":"site","grants":[{"principal":"g","role":"edit"}]}],"links":[]}`)
		var out []Finding
		for _, f := range Review(s) {
			if f.Disabled != nil {
				out = append(out, f)
			}
		}
		return out
	}
	if fs := build(""); len(fs) != 0 {
		t.Errorf("%d punkter, want 0", len(fs))
	}
	if fs := build(`"m"`); len(fs) != 1 || fs[0].Resource.ID != "salj" || len(fs[0].More) != 0 {
		t.Errorf("%+v", fs)
	}
}
