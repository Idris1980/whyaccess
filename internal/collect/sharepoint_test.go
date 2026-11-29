package collect

import (
	"context"
	"io"
	"testing"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

func TestSPRole(t *testing.T) {
	cases := []struct {
		defs []spRoleDef
		want snapshot.Role
		ok   bool
	}{
		{[]spRoleDef{{"Read", 2}}, snapshot.RoleRead, true},
		{[]spRoleDef{{"Edit", 6}}, snapshot.RoleEdit, true},
		{[]spRoleDef{{"Contribute", 3}}, snapshot.RoleEdit, true},
		{[]spRoleDef{{"Full Control", 5}}, snapshot.RoleFull, true},
		{[]spRoleDef{{"Limited Access", 1}}, "", false},
		{[]spRoleDef{{"Web-Only Limited Access", 0}}, "", false},
		{[]spRoleDef{{"Limited Access", 1}, {"Read", 2}}, snapshot.RoleRead, true},
		{[]spRoleDef{{"Read", 2}, {"Edit", 6}}, snapshot.RoleEdit, true},
		{[]spRoleDef{{"Egen roll", 0}}, snapshot.RoleRead, true},
	}
	for _, c := range cases {
		got, ok := spRole(c.defs)
		if got != c.want || ok != c.ok {
			t.Errorf("%v: got %q %v, want %q %v", c.defs, got, ok, c.want, c.ok)
		}
	}
}

func testBuilder() *spBuilder {
	s := &snapshot.Snapshot{
		Users:  []snapshot.User{{ID: "u-anna", UPN: "Anna.Berg@contoso.onmicrosoft.com"}},
		Groups: []snapshot.Group{{ID: "11111111-aaaa", Name: "Alla anställda"}},
	}
	b := &spBuilder{
		s: s, log: io.Discard, siteID: "https://x.sharepoint.com/sites/Ekonomi",
		userUPN: map[string]string{"anna.berg@contoso.onmicrosoft.com": "u-anna"},
		entraGr: map[string]bool{"11111111-aaaa": true}, owners: map[string]bool{}, warned: map[string]bool{},
		siteGroups: map[int]spSiteGroup{
			5:  {ID: 5, Title: "Ekonomi Visitors"},
			12: {ID: 12, Title: "SharingLinks.abc.Flexible.def", Users: []spMember{{LoginName: "i:0#.f|membership|anna.berg@contoso.onmicrosoft.com", PrincipalType: 1}}},
			13: {ID: 13, Title: "SharingLinks.abc.OrganizationView.ghi"},
		},
	}
	return b
}

func TestPrincipal(t *testing.T) {
	b := testBuilder()
	cases := []struct {
		m    spMember
		want string
		ok   bool
	}{
		{spMember{LoginName: "i:0#.f|membership|anna.berg@contoso.onmicrosoft.com", PrincipalType: 1}, "u-anna", true},
		{spMember{LoginName: "c:0t.c|tenant|11111111-aaaa", PrincipalType: 4}, "11111111-aaaa", true},
		{spMember{LoginName: "c:0o.c|federateddirectoryclaimprovider|11111111-aaaa", PrincipalType: 4}, "11111111-aaaa", true},
		{spMember{LoginName: "c:0-.f|rolemanager|spo-grid-all-users/tenant", PrincipalType: 4}, snapshot.EveryoneExceptExternal, true},
		{spMember{LoginName: "c:0(.s|true", PrincipalType: 4}, snapshot.Everyone, true},
		{spMember{ID: 5, PrincipalType: 8}, "https://x.sharepoint.com/sites/Ekonomi#5", true},
		{spMember{ID: 12, PrincipalType: 8}, "", false},
		{spMember{LoginName: "SHAREPOINT\\system", PrincipalType: 1}, "", false},
		{spMember{LoginName: "i:0#.f|membership|okand@x.com", PrincipalType: 1}, "", false},
	}
	for _, c := range cases {
		got, ok := b.principal(context.Background(), c.m)
		if got != c.want || ok != c.ok {
			t.Errorf("%+v: got %q %v, want %q %v", c.m, got, ok, c.want, c.ok)
		}
	}
}

func TestSharingLinkGroupsBecomeLinks(t *testing.T) {
	b := testBuilder()
	ras := []spRoleAssignment{
		{Member: spMember{ID: 5, PrincipalType: 8, Title: "Ekonomi Visitors"}, Bindings: []spRoleDef{{"Read", 2}}},
		{Member: spMember{ID: 12, PrincipalType: 8, Title: "SharingLinks.abc.Flexible.def"}, Bindings: []spRoleDef{{"Read", 2}}},
		{Member: spMember{ID: 13, PrincipalType: 8, Title: "SharingLinks.abc.OrganizationView.ghi"}, Bindings: []spRoleDef{{"Read", 2}}},
		{Member: spMember{ID: 5, PrincipalType: 8, Title: "Ekonomi Visitors"}, Bindings: []spRoleDef{{"Limited Access", 1}}},
	}
	grants := b.grants(context.Background(), "fil", ras)
	if len(grants) != 1 || grants[0].Principal != "https://x.sharepoint.com/sites/Ekonomi#5" {
		t.Errorf("grants: %+v", grants)
	}
	if len(b.s.Links) != 2 {
		t.Fatalf("links: %+v", b.s.Links)
	}
	if l := b.s.Links[0]; l.Scope != snapshot.ScopeUsers || len(l.Recipients) != 1 || l.Recipients[0] != "u-anna" {
		t.Errorf("specifik länk: %+v", l)
	}
	if l := b.s.Links[1]; l.Scope != snapshot.ScopeOrganization {
		t.Errorf("organisationslänk: %+v", l)
	}
}
