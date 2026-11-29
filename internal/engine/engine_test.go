package engine

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

func load(t *testing.T) *snapshot.Snapshot {
	t.Helper()
	s, err := snapshot.Load("../../testdata/exempelbolaget.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// sig gör en väg till en kort text som är lätt att jämföra.
func sig(p Path) string {
	via := "-"
	if len(p.Chain) > 0 {
		via = strings.Join(p.Chain, ">")
	}
	switch {
	case p.NeedsLink:
		return string(p.Role) + " link:" + p.Link.ID + " needs-link"
	case p.Link != nil:
		return string(p.Role) + " link:" + p.Link.ID + " via " + via
	default:
		return string(p.Role) + " grant@" + p.GrantOn.ID + " via " + via
	}
}

func sigs(ps []Path) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, sig(p))
	}
	return out
}

func noteSigs(ns []Note) []string {
	out := []string{}
	for _, n := range ns {
		switch n.Kind {
		case NoteDisabled:
			out = append(out, "disabled")
		case NoteExpiredLink:
			out = append(out, "expired:"+n.Link.ID)
		case NoteLinkBlocked:
			out = append(out, "blocked:"+n.Link.ID+"@"+n.BlockedBy.ID)
		}
	}
	return out
}

func TestExempelbolaget(t *testing.T) {
	s := load(t)
	cases := []struct {
		name, user, res string
		firm, cond      []string
		notes           []string
		effective       snapshot.Role
	}{
		{
			name: "lagerarbetare ser budgeten via Alla anställda", user: "u-erik", res: "ekonomi/dokument/budget-2027.xlsx",
			firm:      []string{"read grant@ekonomi via g-lager>g-alla>sp-ekonomi-besokare"},
			cond:      []string{"read link:l-ekonomidok-org needs-link"},
			notes:     []string{},
			effective: snapshot.RoleRead,
		},
		{
			name: "lönemappen har egna behörigheter", user: "u-erik", res: "ekonomi/dokument/loner/lonelista-2026.xlsx",
			firm: []string{}, cond: []string{},
			notes: []string{"blocked:l-ekonomidok-org@ekonomi/dokument/loner"},
		},
		{
			name: "konsulten har kvar en gammal länk", user: "u-johan", res: "ekonomi/dokument/budget-2027.xlsx",
			firm:      []string{"read link:l-budget-johan via -"},
			cond:      []string{"read link:l-ekonomidok-org needs-link"},
			notes:     []string{},
			effective: snapshot.RoleRead,
		},
		{
			name: "konsulten sitter kvar i projektgruppen", user: "u-johan", res: "norr/dokument/anbud.docx",
			firm:      []string{"edit grant@norr via g-projektnorr>sp-norr-medlemmar"},
			cond:      []string{},
			notes:     []string{},
			effective: snapshot.RoleEdit,
		},
		{
			name: "revisorns länk har gått ut", user: "u-karin", res: "ekonomi/dokument/revision",
			firm: []string{}, cond: []string{},
			notes: []string{"expired:l-revision-karin"},
		},
		{
			name: "ekonomichefen i lönemappen", user: "u-anna", res: "ekonomi/dokument/loner/lonelista-2026.xlsx",
			firm:      []string{"full grant@ekonomi/dokument/loner via g-ekonomi>sp-ekonomi-agare"},
			cond:      []string{},
			notes:     []string{},
			effective: snapshot.RoleFull,
		},
		{
			name: "vd har fått läsrätt direkt", user: "u-mikael", res: "ekonomi/dokument/loner/lonelista-2026.xlsx",
			firm:      []string{"read grant@ekonomi/dokument/loner via -"},
			cond:      []string{},
			notes:     []string{},
			effective: snapshot.RoleRead,
		},
		{
			name: "intranätet för alla anställda", user: "u-lisa", res: "intranat/dokument/personalhandbok.pdf",
			firm:      []string{"read grant@intranat via special:everyone-except-external>sp-intra-besokare"},
			cond:      []string{},
			notes:     []string{},
			effective: snapshot.RoleRead,
		},
		{
			name: "gäster når inte intranätet", user: "u-karin", res: "intranat/dokument/personalhandbok.pdf",
			firm: []string{}, cond: []string{}, notes: []string{},
		},
		{
			name: "länk för vem som helst", user: "u-erik", res: "salj/dokument/prislista-2027.pdf",
			firm: []string{}, cond: []string{"read link:l-prislista-alla needs-link"}, notes: []string{},
		},
		{
			name: "avstängt konto har kvar sin åtkomst", user: "u-petra", res: "ekonomi/dokument/budget-2027.xlsx",
			firm: []string{
				"full grant@ekonomi via g-ekonomi>sp-ekonomi-agare",
				"read grant@ekonomi via g-ekonomi>g-alla>sp-ekonomi-besokare",
			},
			cond:      []string{"read link:l-ekonomidok-org needs-link"},
			notes:     []string{"disabled"},
			effective: snapshot.RoleFull,
		},
		{
			name: "flera vägar samtidigt", user: "u-anna", res: "ekonomi/dokument/budget-2027.xlsx",
			firm: []string{
				"full grant@ekonomi via g-ekonomi>sp-ekonomi-agare",
				"edit grant@ekonomi via g-ledning>sp-ekonomi-medlemmar",
				"read grant@ekonomi via g-ekonomi>g-alla>sp-ekonomi-besokare",
				"read grant@ekonomi via g-ledning>g-alla>sp-ekonomi-besokare",
			},
			cond:      []string{"read link:l-ekonomidok-org needs-link"},
			notes:     []string{},
			effective: snapshot.RoleFull,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Explain(s, tc.user, tc.res)
			if err != nil {
				t.Fatal(err)
			}
			if got := sigs(r.Firm()); !reflect.DeepEqual(got, tc.firm) {
				t.Errorf("fasta vägar\n got: %q\nwant: %q", got, tc.firm)
			}
			if got := sigs(r.Conditional()); !reflect.DeepEqual(got, tc.cond) {
				t.Errorf("länkvägar\n got: %q\nwant: %q", got, tc.cond)
			}
			if got := noteSigs(r.Notes); !reflect.DeepEqual(got, tc.notes) {
				t.Errorf("anteckningar\n got: %q\nwant: %q", got, tc.notes)
			}
			if got := r.Effective(); got != tc.effective {
				t.Errorf("högsta behörighet: got %q, want %q", got, tc.effective)
			}
		})
	}
}

func TestGrantedByFollowsPath(t *testing.T) {
	s := load(t)
	r, err := Explain(s, "u-mikael", "ekonomi/dokument/loner/lonelista-2026.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Firm()[0].GrantedBy; got != "u-anna" {
		t.Errorf("GrantedBy = %q, want u-anna", got)
	}
}

func TestCutsForErik(t *testing.T) {
	s := load(t)
	r, err := Explain(s, "u-erik", "ekonomi/dokument/budget-2027.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	cuts := Cuts(s, r.User, r.Firm()[0])
	type short struct {
		kind              CutKind
		member, group, on string
		affected          int
		blocker           Blocker
	}
	var got []short
	for _, c := range cuts {
		on := ""
		if c.Resource != nil {
			on = c.Resource.ID
		}
		got = append(got, short{c.Kind, c.Member + c.Principal, c.Group, on, c.Affected, c.Blocker})
	}
	want := []short{
		{CutMembership, "u-erik", "g-lager", "", 1, BlockedSynced},
		{CutMembership, "g-lager", "g-alla", "", 2, NotBlocked},
		{CutMembership, "g-alla", "sp-ekonomi-besokare", "", 7, NotBlocked},
		{CutGrant, "sp-ekonomi-besokare", "", "ekonomi", 7, NotBlocked},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got: %+v\nwant: %+v", got, want)
	}
}

func TestCyclicGroupsTerminate(t *testing.T) {
	s, err := snapshot.Parse([]byte(`{
	  "takenAt": "2026-11-22T10:00:00Z",
	  "users": [{"id": "u1", "name": "Test", "upn": "t@x.example"}],
	  "groups": [
	    {"id": "ga", "name": "A", "kind": "security", "members": ["u1", "gb"]},
	    {"id": "gb", "name": "B", "kind": "security", "members": ["ga"]}
	  ],
	  "resources": [{"id": "r", "name": "R", "kind": "site", "grants": [{"principal": "gb", "role": "read"}]}],
	  "links": []
	}`))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Explain(s, "u1", "r")
	if err != nil {
		t.Fatal(err)
	}
	if got := sigs(r.Firm()); !reflect.DeepEqual(got, []string{"read grant@r via ga>gb"}) {
		t.Errorf("got %q", got)
	}
}

func TestValidationCatchesUnknownMember(t *testing.T) {
	_, err := snapshot.Parse([]byte(`{
	  "users": [], "links": [],
	  "groups": [{"id": "g", "name": "G", "kind": "security", "members": ["finns-inte"]}],
	  "resources": []
	}`))
	var ve *snapshot.ValidationError
	if !errors.As(err, &ve) || !strings.Contains(err.Error(), "finns-inte") {
		t.Fatalf("väntade valideringsfel om okänd medlem, fick %v", err)
	}
}

func TestInheritDiffForLoner(t *testing.T) {
	s := load(t)
	r, err := Explain(s, "u-erik", "ekonomi/dokument/loner/lonelista-2026.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	d := r.Diff
	if d == nil || d.From.ID != "ekonomi" {
		t.Fatalf("diff: %+v", d)
	}
	grantSigs := func(gs []snapshot.Grant) []string {
		out := []string{}
		for _, g := range gs {
			out = append(out, string(g.Role)+":"+g.Principal)
		}
		return out
	}
	if got := grantSigs(d.Added); !reflect.DeepEqual(got, []string{"read:u-mikael"}) {
		t.Errorf("tillagt: %q", got)
	}
	if got := grantSigs(d.Removed); !reflect.DeepEqual(got, []string{"edit:sp-ekonomi-medlemmar", "read:sp-ekonomi-besokare"}) {
		t.Errorf("borttaget: %q", got)
	}
	if got := grantSigs(d.Copied); !reflect.DeepEqual(got, []string{"full:sp-ekonomi-agare"}) {
		t.Errorf("kopierat: %q", got)
	}
}

func TestCopiedGrantIsMarkedOnPathAndCut(t *testing.T) {
	s := load(t)
	r, err := Explain(s, "u-anna", "ekonomi/dokument/loner/lonelista-2026.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	p := r.Firm()[0]
	if p.CopiedFrom == nil || p.CopiedFrom.ID != "ekonomi" {
		t.Fatalf("CopiedFrom: %+v", p.CopiedFrom)
	}
	cuts := Cuts(s, r.User, p)
	last := cuts[len(cuts)-1]
	if last.Kind != CutGrant || last.AlsoOn == nil || last.AlsoOn.ID != "ekonomi" {
		t.Errorf("sista ändringen: %+v", last)
	}
}

func TestNoDiffWithoutBrokenInheritance(t *testing.T) {
	s := load(t)
	r, err := Explain(s, "u-erik", "ekonomi/dokument/budget-2027.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if r.Diff != nil {
		t.Errorf("väntade ingen jämförelse för en fil som ärver, fick %+v", r.Diff)
	}
}

func TestSameDiffWhenNothingChanged(t *testing.T) {
	s, err := snapshot.Parse([]byte(`{
	  "takenAt": "2026-11-22T10:00:00Z",
	  "users": [{"id": "u1", "name": "Test", "upn": "t@x.example"}],
	  "groups": [],
	  "resources": [
	    {"id": "site", "name": "S", "kind": "site", "grants": [{"principal": "u1", "role": "read"}]},
	    {"id": "site/f", "name": "F", "kind": "folder", "parent": "site", "uniquePermissions": true,
	     "grants": [{"principal": "u1", "role": "read"}]}
	  ],
	  "links": []
	}`))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Explain(s, "u1", "site/f")
	if err != nil {
		t.Fatal(err)
	}
	if r.Diff == nil || !r.Diff.Same() {
		t.Errorf("väntade 'exakt desamma', fick %+v", r.Diff)
	}
}

func TestPlanSharedCuts(t *testing.T) {
	s := load(t)
	r, err := Explain(s, "u-anna", "ekonomi/dokument/budget-2027.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	pl := PlanCuts(s, r.User, r.Firm())
	if got := pl.Closes["m|u-anna|g-ekonomi"]; !reflect.DeepEqual(got, []int{0, 2}) {
		t.Errorf("Anna ur Ekonomi stänger %v, want [0 2]", got)
	}
	if got := pl.Closes["m|g-alla|sp-ekonomi-besokare"]; !reflect.DeepEqual(got, []int{2, 3}) {
		t.Errorf("Alla anställda ur besökare stänger %v, want [2 3]", got)
	}
	if len(pl.Minimal) != 2 {
		t.Errorf("minsta antal ändringar = %d, want 2: %+v", len(pl.Minimal), pl.Minimal)
	}
}

func TestPlanSingleCutClosesAll(t *testing.T) {
	s := load(t)
	r, err := Explain(s, "u-petra", "ekonomi/dokument/budget-2027.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	pl := PlanCuts(s, r.User, r.Firm())
	if len(pl.Minimal) != 1 || pl.Minimal[0].Key() != "m|u-petra|g-ekonomi" {
		t.Errorf("väntade en enda ändring (Petra ur Ekonomi), fick %+v", pl.Minimal)
	}
}

func TestWho(t *testing.T) {
	s := load(t)
	got, err := Who(s, "ekonomi/dokument/loner/lonelista-2026.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range got {
		names = append(names, a.User.ID+":"+string(a.Result.Effective()))
	}
	want := []string{"u-anna:full", "u-petra:full", "u-mikael:read"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("got %q, want %q", names, want)
	}

	// Prislistan har bara en länk för vem som helst: alla kommer åt med länk.
	got, err = Who(s, "salj/dokument/prislista-2027.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(s.Users) {
		t.Errorf("prislistan: %d personer, want alla %d", len(got), len(s.Users))
	}
	if got[0].User.ID != "u-lisa" || got[0].Result.Effective() != snapshot.RoleFull {
		t.Errorf("först ska Lisa (ägare) komma, fick %s %s", got[0].User.ID, got[0].Result.Effective())
	}
}
