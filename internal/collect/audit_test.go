package collect

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

func auditSnapshot() *snapshot.Snapshot {
	return &snapshot.Snapshot{
		Users: []snapshot.User{
			{ID: "u-anna", Name: "Anna", UPN: "anna@x.example"},
			{ID: "u-erik", Name: "Erik", UPN: "erik@x.example"},
			{ID: "u-karin", Name: "Karin", UPN: "karin.vik_byran.example#EXT#@x.onmicrosoft.com", Guest: true},
		},
		Groups: []snapshot.Group{
			{ID: "g-lager", Name: "Lager", Kind: snapshot.KindSecurity, Members: []string{"u-erik"}},
			{ID: "g-alla", Name: "Alla", Kind: snapshot.KindSecurity, Members: []string{"g-lager"}},
		},
		Resources: []snapshot.Resource{
			{ID: "https://x.sharepoint.com/sites/Ekonomi", Name: "Ekonomi", Kind: snapshot.KindSite},
			{ID: "https://x.sharepoint.com/sites/Ekonomi/Delade dokument", Name: "Delade dokument", Kind: snapshot.KindLibrary, Parent: "https://x.sharepoint.com/sites/Ekonomi"},
			{ID: "https://x.sharepoint.com/sites/Ekonomi/Delade dokument/Löner", Name: "Löner", Kind: snapshot.KindFolder,
				Parent: "https://x.sharepoint.com/sites/Ekonomi/Delade dokument", UniquePermissions: true,
				Grants: []snapshot.Grant{{Principal: "u-karin", Role: snapshot.RoleRead}}},
		},
		Links: []snapshot.Link{
			{ID: "l1", Resource: "https://x.sharepoint.com/sites/Ekonomi/Delade dokument", Scope: snapshot.ScopeOrganization, Role: snapshot.RoleRead},
		},
	}
}

func TestGuestMail(t *testing.T) {
	if got := guestMail("karin.vik_byran.example#ext#@x.onmicrosoft.com"); got != "karin.vik@byran.example" {
		t.Errorf("got %q", got)
	}
	if got := guestMail("anna@x.example"); got != "" {
		t.Errorf("vanlig användare: %q", got)
	}
}

func TestIsSyncAccount(t *testing.T) {
	for _, name := range []string{"Sync_DC01_abc@x.onmicrosoft.com", "ConnectSyncProvisioning_DC01_abc123def456"} {
		if !isSyncAccount(name) {
			t.Errorf("%q ska räknas som synken", name)
		}
	}
	if isSyncAccount("Mitt skript") {
		t.Error("Mitt skript är inte synken")
	}
}

func TestApplyGroupAudits(t *testing.T) {
	s := auditSnapshot()
	var list []dirAudit
	if err := json.Unmarshal([]byte(`[
	  {"activityDateTime": "2026-11-18T14:02:00Z",
	   "initiatedBy": {"user": {"id": "u-anna", "userPrincipalName": "anna@x.example"}},
	   "targetResources": [
	     {"id": "g-lager", "type": "Group", "modifiedProperties": [{"displayName": "Group.ObjectID", "newValue": "\"G-ALLA\""}]},
	     {"id": "g-alla", "type": "Group"}]},
	  {"activityDateTime": "2026-11-20T09:00:00Z",
	   "initiatedBy": {"user": {"id": "okänd", "userPrincipalName": "Sync_DC01_abc@x.onmicrosoft.com"}},
	   "targetResources": [
	     {"id": "U-ERIK", "type": "User", "modifiedProperties": [{"displayName": "Group.ObjectID", "newValue": "\"g-lager\""}]}]},
	  {"activityDateTime": "2026-11-21T09:00:00Z",
	   "initiatedBy": {"app": {"displayName": "Mitt skript"}},
	   "targetResources": [
	     {"id": "u-anna", "type": "User", "modifiedProperties": [{"displayName": "Group.ObjectID", "newValue": "\"g-lager\""}]}]}
	]`), &list); err != nil {
		t.Fatal(err)
	}
	n := applyGroupAudits(s, newMatcher(s), list)
	if n != 2 {
		t.Errorf("n = %d, want 2 (Anna är inte kvar i Lager)", n)
	}
	if e := s.Groups[1].MemberAdded["g-lager"]; e.By != "u-anna" || e.At.Day() != 18 {
		t.Errorf("Lager i Alla: %+v", e)
	}
	if e, ok := s.Groups[0].MemberAdded["u-erik"]; !ok || e.ByName != "synken från lokala AD" {
		t.Errorf("Erik i Lager: %+v", e)
	}
	// Det som byggts ska klara kontrollen.
	data, _ := json.Marshal(s)
	if _, err := snapshot.Parse(data); err != nil {
		t.Fatal(err)
	}
}

func TestApplySharing(t *testing.T) {
	s := auditSnapshot()
	var records []auditRecord
	if err := json.Unmarshal([]byte(`[
	  {"createdDateTime": "2026-06-10T08:45:00Z", "operation": "SharingSet", "userPrincipalName": "anna@x.example",
	   "objectId": "https://x.sharepoint.com/sites/Ekonomi/Delade%20dokument/L%C3%B6ner",
	   "auditData": {"TargetUserOrGroupName": "karin.vik@byran.example", "TargetUserOrGroupType": "Guest"}},
	  {"createdDateTime": "2026-02-01T10:00:00Z", "operation": "CompanyLinkCreated", "userPrincipalName": "anna@x.example",
	   "objectId": "https://x.sharepoint.com/sites/Ekonomi/Delade dokument", "auditData": {}},
	  {"createdDateTime": "2026-03-01T10:00:00Z", "operation": "SharingSet", "userPrincipalName": "anna@x.example",
	   "objectId": "https://x.sharepoint.com/sites/Annat/fil.docx", "auditData": {"TargetUserOrGroupName": "erik@x.example"}}
	]`), &records); err != nil {
		t.Fatal(err)
	}
	grants, links := applySharing(s, newMatcher(s), toSharingEvents(records))
	if grants != 1 || links != 1 {
		t.Errorf("grants %d, links %d, want 1 och 1", grants, links)
	}
	g := s.Resources[2].Grants[0]
	if g.GrantedBy != "u-anna" || g.GrantedAt == nil || !g.GrantedAt.Equal(time.Date(2026, 6, 10, 8, 45, 0, 0, time.UTC)) {
		t.Errorf("Karins behörighet: %+v", g)
	}
	if l := s.Links[0]; l.CreatedBy != "u-anna" || l.Created == nil {
		t.Errorf("länken: %+v", l)
	}
}

func TestApplyActivity(t *testing.T) {
	s := &snapshot.Snapshot{
		Users: []snapshot.User{{ID: "u-anna", Name: "Anna", UPN: "anna@x.example"}},
		Resources: []snapshot.Resource{{ID: "/subscriptions/s1", Name: "S", Kind: snapshot.KindSubscription,
			Grants: []snapshot.Grant{
				{Principal: "u-anna", Role: snapshot.RoleRead, RoleName: "Reader"},
				{Principal: "u-anna", Role: snapshot.RoleFull, RoleName: "Owner"},
			}}},
	}
	assignments := map[string]grantRef{
		"/subscriptions/s1/providers/microsoft.authorization/roleassignments/a1": {0, 0},
		"/subscriptions/s1/providers/microsoft.authorization/roleassignments/a2": {0, 1},
	}
	var events []armEvent
	if err := json.Unmarshal([]byte(`[
	  {"caller": "anna@x.example", "eventTimestamp": "2026-09-15T11:20:00Z",
	   "resourceId": "/subscriptions/S1/providers/Microsoft.Authorization/roleAssignments/A1",
	   "operationName": {"value": "Microsoft.Authorization/roleAssignments/write"}, "status": {"value": "Succeeded"}},
	  {"caller": "anna@x.example", "eventTimestamp": "2026-09-15T11:19:00Z",
	   "resourceId": "/subscriptions/S1/providers/Microsoft.Authorization/roleAssignments/A2",
	   "operationName": {"value": "Microsoft.Authorization/roleAssignments/write"}, "status": {"value": "Started"}},
	  {"caller": "0f7e5b1c-1111-2222-3333-444455556666", "eventTimestamp": "2026-10-01T07:00:00Z",
	   "resourceId": "/subscriptions/s1/providers/Microsoft.Authorization/roleAssignments/a2",
	   "operationName": {"value": "Microsoft.Authorization/roleAssignments/write"}, "status": {"value": "Succeeded"}}
	]`), &events); err != nil {
		t.Fatal(err)
	}
	if n := applyActivity(s, map[string]string{"anna@x.example": "u-anna"}, assignments, events); n != 2 {
		t.Errorf("n = %d, want 2", n)
	}
	g := s.Resources[0].Grants
	if g[0].GrantedBy != "u-anna" || g[0].GrantedAt.Month() != 9 {
		t.Errorf("Reader: %+v", g[0])
	}
	if g[1].GrantedBy != "" || g[1].GrantedByName != "programmet 0f7e5b1c-1111-2222-3333-444455556666" {
		t.Errorf("Owner: %+v", g[1])
	}
}
