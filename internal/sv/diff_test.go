package sv

import (
	"strings"
	"testing"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// Finns det en länk är det fel att säga att ingen förlorar åtkomst.
func TestDiffMentionsLinks(t *testing.T) {
	lib := &snapshot.Resource{ID: "lib", Name: "Dokument", Kind: snapshot.KindLibrary}
	file := &snapshot.Resource{ID: "fil", Name: "Avtal.docx", Kind: snapshot.KindFile, Parent: "lib"}
	s := &snapshot.Snapshot{}
	d := &engine.Diff{From: lib}

	_, lines := diffLines(s, file, d)
	if got := strings.Join(lines, " "); !strings.Contains(got, "exakt desamma") {
		t.Errorf("utan länk: %s", got)
	}
	s.Links = []snapshot.Link{{ID: "l", Resource: "fil", Scope: snapshot.ScopeOrganization, Role: snapshot.RoleEdit}}
	_, lines = diffLines(s, file, d)
	if got := strings.Join(lines, " "); strings.Contains(got, "exakt desamma") || !strings.Contains(got, "delningslänk") {
		t.Errorf("med länk: %s", got)
	}
}
