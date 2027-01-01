package collect

import (
	"testing"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// En vanlig medlem får inte se ut som ägare bara för att webbplatsen är svensk.
func TestMeansOwners(t *testing.T) {
	const id = "abc"
	tests := []struct {
		group, display, login string
		want                  bool
	}{
		{"Sälj", "Sälj Owners", "", true},
		{"Sälj", "Sälj ägare", "", true},
		{"Sälj", "Ägare på Sälj", "", true},
		{"Sälj", "Något annat", "c:0o.c|federateddirectoryclaimprovider|ABC_o", true},
		{"Sälj", "Sälj", "c:0o.c|federateddirectoryclaimprovider|abc", false},
		{"Sälj", "Medlemmar på Sälj", "", false},
		{"Ägare av båtar", "Ägare av båtar", "", false},
	}
	for _, tt := range tests {
		b := &spBuilder{s: &snapshot.Snapshot{Groups: []snapshot.Group{{ID: id, Name: tt.group, Kind: snapshot.KindM365}}}}
		is := gIdentitySet{Group: &gIdentity{ID: id, DisplayName: tt.display}}
		if tt.login != "" {
			is.SiteUser = &gIdentity{LoginName: tt.login}
		}
		if got := b.meansOwners(is); got != tt.want {
			t.Errorf("%q i gruppen %q: fick %v, väntade %v", tt.display, tt.group, got, tt.want)
		}
	}
}
