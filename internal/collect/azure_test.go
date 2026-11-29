package collect

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

func TestClassifyBuiltInRoles(t *testing.T) {
	cases := map[string]struct {
		perm armPermission
		want snapshot.Role
	}{
		"Owner":                     {armPermission{Actions: []string{"*"}}, snapshot.RoleFull},
		"Contributor":               {armPermission{Actions: []string{"*"}, NotActions: []string{"Microsoft.Authorization/*/Delete", "Microsoft.Authorization/*/Write", "Microsoft.Authorization/elevateAccess/Action"}}, snapshot.RoleEdit},
		"Reader":                    {armPermission{Actions: []string{"*/read"}}, snapshot.RoleRead},
		"User Access Administrator": {armPermission{Actions: []string{"*/read", "Microsoft.Authorization/*", "Microsoft.Support/*"}}, snapshot.RoleFull},
		"Role Based Access Control Administrator": {armPermission{Actions: []string{"Microsoft.Authorization/roleAssignments/write", "*/read"}}, snapshot.RoleFull},
		"Monitoring Reader":                       {armPermission{Actions: []string{"*/read", "Microsoft.Support/*"}}, snapshot.RoleRead},
		"Storage Blob Data Reader": {armPermission{
			Actions:     []string{"Microsoft.Storage/storageAccounts/blobServices/containers/read", "Microsoft.Storage/storageAccounts/blobServices/generateUserDelegationKey/action"},
			DataActions: []string{"Microsoft.Storage/storageAccounts/blobServices/containers/blobs/read"},
		}, snapshot.RoleRead},
		"Key Vault Administrator": {armPermission{
			Actions:     []string{"Microsoft.Authorization/*/read", "Microsoft.Resources/deployments/*"},
			DataActions: []string{"Microsoft.KeyVault/vaults/*"},
		}, snapshot.RoleEdit},
	}
	for name, tc := range cases {
		if got := classify([]armPermission{tc.perm}); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestParentScope(t *testing.T) {
	cases := map[string]string{
		"/subscriptions/s":                   "",
		"/subscriptions/s/resourcegroups/rg": "/subscriptions/s",
		"/subscriptions/s/resourcegroups/rg/providers/microsoft.storage/storageaccounts/st":                                    "/subscriptions/s/resourcegroups/rg",
		"/subscriptions/s/resourcegroups/rg/providers/microsoft.sql/servers/srv/databases/db":                                  "/subscriptions/s/resourcegroups/rg/providers/microsoft.sql/servers/srv",
		"/subscriptions/s/resourcegroups/rg/providers/microsoft.storage/storageaccounts/st/blobservices/default/containers/c1": "/subscriptions/s/resourcegroups/rg/providers/microsoft.storage/storageaccounts/st/blobservices/default",
		"/providers/microsoft.management/managementgroups/mg":                                                                  "",
	}
	for id, want := range cases {
		if got := parentScope(id); got != want {
			t.Errorf("parentScope(%q) = %q, want %q", id, got, want)
		}
	}
	if got := typeOf("/subscriptions/s/resourcegroups/rg/providers/microsoft.sql/servers/srv/databases/db"); got != "microsoft.sql/servers/databases" {
		t.Errorf("typeOf: %q", got)
	}
}

// builder ger en byggare med en användare, en grupp, en prenumeration och
// kända roller, utan nätverk.
func builder(t *testing.T) *azBuilder {
	t.Helper()
	s := &snapshot.Snapshot{
		Users:  []snapshot.User{{ID: "user-1", Name: "Anna", UPN: "anna@x.example"}},
		Groups: []snapshot.Group{{ID: "group-1", Name: "Drift", Kind: snapshot.KindSecurity, Members: []string{"user-1"}}},
	}
	b := &azBuilder{
		s: s, log: io.Discard,
		idx: map[string]int{}, who: map[string]string{"user-1": "user-1", "group-1": "group-1"},
		roles: map[string]azRole{
			"owner-guid":  {name: "Owner", role: snapshot.RoleFull},
			"reader-guid": {name: "Reader", role: snapshot.RoleRead},
		},
		placed: map[string]grantRef{}, assignments: map[string]grantRef{}, upn: map[string]string{"anna@x.example": "user-1"},
		skipped: map[string]int{},
	}
	b.add(snapshot.Resource{ID: "/subscriptions/s1", Name: "Produktion", Kind: snapshot.KindSubscription})
	return b
}

func assignment(t *testing.T, js string) armAssignment {
	t.Helper()
	var a armAssignment
	if err := json.Unmarshal([]byte(js), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestGrantPlacement(t *testing.T) {
	b := builder(t)
	sub := armSub{SubscriptionID: "S1", DisplayName: "Produktion", TenantID: "tenant-1"}
	ctx := context.Background()

	// En roll på ett lagringskonto som inte fanns i resurslistan: stället skapas.
	ok := b.grant(ctx, sub, "/subscriptions/s1", assignment(t, `{"id": "a1", "properties": {
	  "scope": "/subscriptions/S1/resourceGroups/RG-Ekonomi/providers/Microsoft.Storage/storageAccounts/st1",
	  "roleDefinitionId": "/subscriptions/S1/providers/Microsoft.Authorization/roleDefinitions/reader-guid",
	  "principalId": "USER-1", "principalType": "User"}}`), false)
	if !ok {
		t.Fatal("rollen kom inte med")
	}
	st := b.s.Resources[b.idx["/subscriptions/s1/resourcegroups/rg-ekonomi/providers/microsoft.storage/storageaccounts/st1"]]
	if st.Kind != snapshot.KindAzureResource || st.Type != "microsoft.storage/storageaccounts" || len(st.Grants) != 1 || st.Grants[0].RoleName != "Reader" {
		t.Errorf("lagringskontot: %+v", st)
	}
	rg := b.s.Resources[b.idx["/subscriptions/s1/resourcegroups/rg-ekonomi"]]
	if rg.Kind != snapshot.KindResourceGroup || rg.Parent != "/subscriptions/s1" {
		t.Errorf("resursgruppen: %+v", rg)
	}

	// En roll på en hanteringsgrupp som inte gick att läsa hamnar på prenumerationen.
	b.grant(ctx, sub, "/subscriptions/s1", assignment(t, `{"id": "a2", "properties": {
	  "scope": "/providers/Microsoft.Management/managementGroups/tenant-1",
	  "roleDefinitionId": "/providers/Microsoft.Authorization/roleDefinitions/owner-guid",
	  "principalId": "group-1", "principalType": "Group"}}`), true)
	g := b.s.Resources[b.idx["/subscriptions/s1"]].Grants
	if len(g) != 1 || g[0].InheritedFrom != "Tenant Root Group" || !g[0].Eligible || g[0].Role != snapshot.RoleFull {
		t.Errorf("prenumerationen: %+v", g)
	}

	// Tjänstekonton räknas men kommer inte med.
	if b.grant(ctx, sub, "/subscriptions/s1", assignment(t, `{"id": "a3", "properties": {
	  "scope": "/subscriptions/S1", "roleDefinitionId": "x/owner-guid",
	  "principalId": "sp-1", "principalType": "ServicePrincipal"}}`), false) {
		t.Error("tjänstekontot kom med")
	}
	if b.skipped["tjänstekonton"] != 1 {
		t.Errorf("skipped: %v", b.skipped)
	}

	// Samma tilldelning två gånger (t.ex. från två prenumerationer) läggs bara till en gång.
	again := assignment(t, `{"id": "a2b", "properties": {
	  "scope": "/providers/Microsoft.Management/managementGroups/tenant-1",
	  "roleDefinitionId": "/providers/Microsoft.Authorization/roleDefinitions/owner-guid",
	  "principalId": "group-1", "principalType": "Group"}}`)
	if b.grant(ctx, sub, "/subscriptions/s1", again, true) {
		t.Error("dubbletten kom med")
	}

	// Det som byggts måste klara kontrollen.
	b.s.Links = []snapshot.Link{}
	data, _ := json.Marshal(b.s)
	if _, err := snapshot.Parse(data); err != nil {
		t.Fatal(err)
	}
}

func TestCreated(t *testing.T) {
	users := map[string]string{"u-anna": "u-anna"}
	on := time.Date(2026, 11, 29, 11, 40, 0, 0, time.UTC)

	var g snapshot.Grant
	created(&g, "U-ANNA", &on, users)
	if g.GrantedBy != "u-anna" || g.GrantedAt == nil || !g.GrantedAt.Equal(on) {
		t.Errorf("person: %+v", g)
	}

	// Skapad av något som inte är en person (t.ex. PIM): bara tiden.
	var p snapshot.Grant
	created(&p, "0f7e5b1c-1111-2222-3333-444455556666", &on, users)
	if p.GrantedBy != "" || p.GrantedByName != "" || p.GrantedAt == nil {
		t.Errorf("program: %+v", p)
	}
}
