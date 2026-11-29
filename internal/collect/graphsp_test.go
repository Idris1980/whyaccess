package collect

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// Svar i samma form som Graph ger för /drives/{id}/items/{id}/permissions.
const graphPermsJSON = `[
  {"id":"p1","roles":["read"],"grantedToV2":{"siteGroup":{"id":"5","displayName":"Ekonomi Visitors","loginName":"Ekonomi Visitors"}}},
  {"id":"p2","roles":["read"],"grantedToV2":{"user":{"id":"u-johan","displayName":"Johan Strand","email":"johan@x"}},
   "invitation":{"invitedBy":{"user":{"id":"u-anna","displayName":"Anna Berg"}}}},
  {"id":"p3","roles":["read"],"link":{"scope":"organization","type":"view"},"createdDateTime":"2026-11-24T10:00:00Z","expirationDateTime":"0001-01-01T00:00:00Z"},
  {"id":"p4","roles":["write"],"link":{"scope":"users","type":"edit"},"grantedToIdentitiesV2":[{"user":{"id":"u-anna"}}],
   "grantedBy":{"user":{"id":"u-anna"}},"expirationDateTime":"2026-12-31T00:00:00Z"},
  {"id":"p5","roles":["read"],"link":{"scope":"existingAccess","type":"view"}},
  {"id":"p6","roles":["write"],"grantedToV2":{"siteGroup":{"id":"6","displayName":"Ekonomi Members"}},"inheritedFrom":{"id":"parent"}},
  {"id":"p7","roles":["sp.limited access"],"grantedToV2":{"siteUser":{"loginName":"c:0-.f|rolemanager|spo-grid-all-users/x"}}}
]`

func TestGraphGrants(t *testing.T) {
	b := testBuilder()
	b.userIDs = map[string]bool{"u-anna": true, "u-johan": true}
	b.siteGroups[6] = spSiteGroup{ID: 6, Title: "Ekonomi Members"}
	var perms []gPermission
	if err := json.Unmarshal([]byte(graphPermsJSON), &perms); err != nil {
		t.Fatal(err)
	}
	grants := b.graphGrants(context.Background(), "fil", perms, false)

	want := []snapshot.Grant{
		{Principal: "https://x.sharepoint.com/sites/Ekonomi#5", Role: snapshot.RoleRead},
		{Principal: "u-johan", Role: snapshot.RoleRead, GrantedBy: "u-anna"},
	}
	if len(grants) != len(want) {
		t.Fatalf("grants: %+v", grants)
	}
	for i := range want {
		if grants[i] != want[i] {
			t.Errorf("grant %d: got %+v, want %+v", i, grants[i], want[i])
		}
	}

	if len(b.s.Links) != 2 {
		t.Fatalf("links: %+v", b.s.Links)
	}
	org, users := b.s.Links[0], b.s.Links[1]
	if org.Scope != snapshot.ScopeOrganization || org.Created == nil || org.Expires != nil {
		t.Errorf("organisationslänk: %+v", org)
	}
	if users.Scope != snapshot.ScopeUsers || users.Role != snapshot.RoleEdit || users.CreatedBy != "u-anna" ||
		len(users.Recipients) != 1 || users.Expires == nil {
		t.Errorf("länk till personer: %+v", users)
	}
}

func TestUniqueDetectionIgnoresOwnerEntry(t *testing.T) {
	inherited := &struct {
		ID string `json:"id"`
	}{ID: "parent"}
	owner := gPermission{ID: "o", Roles: []string{"owner"}, GrantedToV2: &gIdentitySet{Group: &gIdentity{ID: "g", DisplayName: "EkonomiTest Owners"}}}
	ärvd := gPermission{ID: "a", Roles: []string{"read"}, InheritedFrom: inherited}
	egen := gPermission{ID: "e", Roles: []string{"read"}}
	if hasUniquePermissions([]gPermission{owner, ärvd}) {
		t.Error("fil som ärver (ägare + ärvd) räknades som egen")
	}
	if !hasUniquePermissions([]gPermission{owner, egen}) {
		t.Error("fil med egna behörigheter räknades som ärvd")
	}
}

func TestEmptyInheritedFromCountsAsInherited(t *testing.T) {
	var perms []gPermission
	if err := json.Unmarshal([]byte(`[{"id":"a","roles":["read"],"inheritedFrom":{}},{"id":"b","roles":["owner"]}]`), &perms); err != nil {
		t.Fatal(err)
	}
	if hasUniquePermissions(perms) {
		t.Error(`"inheritedFrom":{} räknades inte som ärvt`)
	}
}

func TestM365OwnersMapToOwnersGroup(t *testing.T) {
	b := testBuilder()
	b.s.Groups = append(b.s.Groups, snapshot.Group{ID: "m365", Name: "EkonomiTest", Kind: snapshot.KindM365})
	b.entraGr["m365"] = true
	b.owners["m365"] = true // ägargruppen finns redan, inget Graph-anrop
	id, ok := b.identity(context.Background(), gIdentitySet{Group: &gIdentity{ID: "m365", DisplayName: "EkonomiTest Owners"}})
	if !ok || id != "m365_o" {
		t.Errorf("ägare: got %q %v, want m365_o", id, ok)
	}
	id, ok = b.identity(context.Background(), gIdentitySet{Group: &gIdentity{ID: "m365", DisplayName: "EkonomiTest"}})
	if !ok || id != "m365" {
		t.Errorf("medlemmar: got %q %v, want m365", id, ok)
	}
}

func TestGraphGrantsAllKeepsInherited(t *testing.T) {
	b := testBuilder()
	b.siteGroups[6] = spSiteGroup{ID: 6, Title: "Ekonomi Members"}
	perms := []gPermission{{ID: "p6", Roles: []string{"write"},
		GrantedToV2: &gIdentitySet{SiteGroup: &gIdentity{ID: "6"}},
		InheritedFrom: &struct {
			ID string `json:"id"`
		}{ID: "x"}}}
	if got := b.graphGrants(context.Background(), "bibliotek", perms, true); len(got) != 1 || got[0].Role != snapshot.RoleEdit {
		t.Errorf("got %+v", got)
	}
}
