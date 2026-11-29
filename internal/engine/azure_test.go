package engine

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

func TestAzure(t *testing.T) {
	s := load(t)
	cases := []struct {
		name, user, res string
		firm, cond      []string
		effective       snapshot.Role
	}{
		{
			name: "ägare på prenumerationen når nyckelvalvet", user: "u-mikael", res: "kv-ekonomi",
			firm: []string{
				"full grant@sub-produktion via -",
				"read grant@mg-exempel via g-ledning>g-alla",
			},
			cond:      []string{},
			effective: snapshot.RoleFull,
		},
		{
			name: "PIM-rollen är villkorad", user: "u-sara", res: "st-ekonomi",
			firm:      []string{"read grant@mg-exempel via g-it>g-alla"},
			cond:      []string{"full grant@sub-produktion via g-it"},
			effective: snapshot.RoleRead,
		},
		{
			name: "konsulten har kvar Contributor", user: "u-johan", res: "rg-ekonomi",
			firm:      []string{"edit grant@sub-produktion via g-konsulter"},
			cond:      []string{},
			effective: snapshot.RoleEdit,
		},
		{
			name: "roller ärvs inte uppåt", user: "u-karin", res: "rg-ekonomi",
			firm: []string{}, cond: []string{},
		},
		{
			name: "alla nivåer räknas", user: "u-petra", res: "kv-ekonomi",
			firm: []string{
				"edit grant@kv-ekonomi via -",
				"edit grant@rg-ekonomi via g-ekonomi",
				"read grant@mg-exempel via g-ekonomi>g-alla",
			},
			cond:      []string{},
			effective: snapshot.RoleEdit,
		},
		{
			name: "en annan prenumeration", user: "u-mikael", res: "rg-test",
			firm:      []string{"read grant@mg-exempel via g-ledning>g-alla"},
			cond:      []string{},
			effective: snapshot.RoleRead,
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
				t.Errorf("villkorade vägar\n got: %q\nwant: %q", got, tc.cond)
			}
			if got := r.Effective(); got != tc.effective {
				t.Errorf("högsta behörighet: got %q, want %q", got, tc.effective)
			}
			if r.Root != r.Resource || r.Diff != nil {
				t.Errorf("Azure ska inte ha någon arvsrot eller jämförelse: root %s, diff %+v", r.Root.ID, r.Diff)
			}
		})
	}
}

func TestAzureRoleNameOnPathAndCut(t *testing.T) {
	s := load(t)
	r, err := Explain(s, "u-sara", "st-ekonomi")
	if err != nil {
		t.Fatal(err)
	}
	p := r.Conditional()[0]
	if !p.Eligible || p.RoleName != "Owner" {
		t.Fatalf("väntade PIM-roll Owner, fick %+v", p)
	}
	cuts := Cuts(s, r.User, p)
	last := cuts[len(cuts)-1]
	if last.Kind != CutGrant || !last.Eligible || last.RoleName != "Owner" || last.Resource.ID != "sub-produktion" {
		t.Errorf("sista ändringen: %+v", last)
	}
	if got, want := last.Key(), "g|g-it|sub-produktion|Owner||pim"; got != want {
		t.Errorf("nyckel %q, want %q", got, want)
	}
}

func TestAzureSamePrincipalTwoRoles(t *testing.T) {
	s, err := snapshot.Parse([]byte(`{
	  "takenAt": "2026-11-22T10:00:00Z",
	  "users": [{"id": "u1", "name": "Test", "upn": "t@x.example"}],
	  "groups": [],
	  "resources": [
	    {"id": "sub", "name": "S", "kind": "subscription", "grants": [
	      {"principal": "u1", "role": "read", "roleName": "Reader"},
	      {"principal": "u1", "role": "edit", "roleName": "Contributor"}
	    ]},
	    {"id": "rg", "name": "RG", "kind": "resource-group", "parent": "sub"}
	  ],
	  "links": []
	}`))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Explain(s, "u1", "rg")
	if err != nil {
		t.Fatal(err)
	}
	pl := PlanCuts(s, r.User, r.Firm())
	if len(pl.Minimal) != 2 {
		t.Errorf("två olika roller ska kräva två ändringar, fick %+v", pl.Minimal)
	}
}

func TestWhoAzure(t *testing.T) {
	s := load(t)
	got, err := Who(s, "kv-ekonomi")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range got {
		names = append(names, a.User.ID+":"+string(a.Result.Effective()))
	}
	want := []string{
		"u-mikael:full", "u-anna:edit", "u-johan:edit", "u-petra:edit",
		"u-erik:read", "u-lisa:read", "u-omar:read", "u-sara:read",
	}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("got %q\nwant %q", names, want)
	}
	if root, d := Inheritance(s, s.Resource("kv-ekonomi")); root.ID != "kv-ekonomi" || d != nil {
		t.Errorf("Inheritance för Azure: %s %+v", root.ID, d)
	}
}

func TestAzureValidation(t *testing.T) {
	cases := map[string]string{
		"egna behörigheter": `{"users": [], "groups": [], "links": [], "resources": [
		  {"id": "sub", "name": "S", "kind": "subscription", "uniquePermissions": true}]}`,
		"fel ordning": `{"users": [], "groups": [], "links": [], "resources": [
		  {"id": "mg", "name": "M", "kind": "management-group"},
		  {"id": "rg", "name": "RG", "kind": "resource-group", "parent": "mg"}]}`,
		"blandat med SharePoint": `{"users": [], "groups": [], "links": [], "resources": [
		  {"id": "site", "name": "S", "kind": "site"},
		  {"id": "rg", "name": "RG", "kind": "resource-group", "parent": "site"}]}`,
		"länk till Azure": `{"users": [], "groups": [], "resources": [
		  {"id": "sub", "name": "S", "kind": "subscription"}],
		  "links": [{"id": "l", "resource": "sub", "scope": "anyone", "role": "read"}]}`,
		"PIM i SharePoint": `{"users": [{"id": "u1", "name": "T", "upn": "t@x.example"}], "groups": [], "links": [], "resources": [
		  {"id": "site", "name": "S", "kind": "site", "grants": [{"principal": "u1", "role": "read", "eligible": true}]}]}`,
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := snapshot.Parse([]byte(data))
			var ve *snapshot.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("väntade valideringsfel, fick %v", err)
			}
			if strings.TrimSpace(err.Error()) == "" {
				t.Error("tomt felmeddelande")
			}
		})
	}
}
