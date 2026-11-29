package collect

import (
	"context"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

const armBase = "https://management.azure.com"

const (
	apiSubscriptions = "2022-12-01"
	apiResources     = "2021-04-01"
	apiAuthorization = "2022-04-01"
	apiPIM           = "2020-10-01"
	apiManagement    = "2023-04-01"
)

func newARM(cred azcore.TokenCredential) *api {
	return &api{
		cred: cred, http: &http.Client{Timeout: 60 * time.Second},
		scope: armBase + "/.default", accept: "application/json", strip: armBase,
	}
}

// AzureOptions styr vad som läses från Azure.
type AzureOptions struct {
	// Subscriptions är prenumerationer (id eller namn) att läsa. Tom = alla
	// som kontot ser.
	Subscriptions []string
	// Audit: läs även aktivitetsloggen för vem som gav rollerna och när.
	Audit bool
}

type armSub struct {
	SubscriptionID string `json:"subscriptionId"`
	DisplayName    string `json:"displayName"`
	State          string `json:"state"`
	TenantID       string `json:"tenantId"`
}

type armItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type armPermission struct {
	Actions        []string `json:"actions"`
	NotActions     []string `json:"notActions"`
	DataActions    []string `json:"dataActions"`
	NotDataActions []string `json:"notDataActions"`
}

type armRoleDef struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Properties struct {
		RoleName    string          `json:"roleName"`
		Permissions []armPermission `json:"permissions"`
	} `json:"properties"`
}

// armAssignment är både en rolltilldelning och en roll som kan slås på (PIM).
type armAssignment struct {
	ID         string `json:"id"`
	Properties struct {
		Scope            string `json:"scope"`
		RoleDefinitionID string `json:"roleDefinitionId"`
		PrincipalID      string `json:"principalId"`
		PrincipalType    string `json:"principalType"`
		// Vem som skapade tilldelningen och när. Azure sparar det på själva
		// tilldelningen, så det finns även när aktivitetsloggen är för kort.
		CreatedBy string     `json:"createdBy"`
		CreatedOn *time.Time `json:"createdOn"`
	} `json:"properties"`
}

type armMG struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Properties struct {
		DisplayName string    `json:"displayName"`
		Children    []armItem `json:"children"`
	} `json:"properties"`
}

type azRole struct {
	name string
	role snapshot.Role
}

type azBuilder struct {
	s     *snapshot.Snapshot
	a     *api
	log   io.Writer
	idx   map[string]int // id (gemener) → plats i s.Resources
	who   map[string]string
	roles map[string]azRole // rolldefinitionens guid → roll
	// placed är tilldelningar som redan är med, och assignments var varje
	// tilldelnings id hamnade (för aktivitetsloggen).
	placed      map[string]grantRef
	assignments map[string]grantRef
	upn         map[string]string // upn (gemener) → användarens id
	users       map[string]string // användarens id (gemener) → id
	audit       bool
	// skipped räknar huvudmän som inte kan vara personer här, per sort.
	skipped map[string]int
}

// Azure läser hanteringsgrupper, prenumerationer, resursgrupper, resurser och
// rolltilldelningar och lägger till dem i ögonblicksbilden. Användare och
// grupper måste redan vara inlästa (Entra). Den LÄSER bara.
func Azure(ctx context.Context, cred azcore.TokenCredential, s *snapshot.Snapshot, opts AzureOptions, log io.Writer) error {
	b := &azBuilder{
		s: s, a: newARM(cred), log: log,
		idx: map[string]int{}, who: map[string]string{}, roles: map[string]azRole{},
		placed: map[string]grantRef{}, assignments: map[string]grantRef{}, upn: map[string]string{}, users: map[string]string{},
		skipped: map[string]int{}, audit: opts.Audit,
	}
	for i, r := range s.Resources {
		b.idx[strings.ToLower(r.ID)] = i
	}
	for _, u := range s.Users {
		b.who[strings.ToLower(u.ID)] = u.ID
		b.upn[strings.ToLower(u.UPN)] = u.ID
		b.users[strings.ToLower(u.ID)] = u.ID
	}
	for _, g := range s.Groups {
		if g.Kind != snapshot.KindSharePoint {
			b.who[strings.ToLower(g.ID)] = g.ID
		}
	}

	subs, err := getAll[armSub](ctx, b.a, armBase+"/subscriptions?api-version="+apiSubscriptions)
	if err != nil {
		return fmt.Errorf("kunde inte läsa prenumerationer: %w", err)
	}
	subs, err = pickSubs(subs, opts.Subscriptions)
	if err != nil {
		return err
	}
	if len(subs) == 0 {
		fmt.Fprintln(log, "  kontot ser inga prenumerationer")
		return nil
	}

	parentOf := b.managementGroups(ctx)
	for _, sub := range subs {
		id := "/subscriptions/" + strings.ToLower(sub.SubscriptionID)
		r := snapshot.Resource{ID: id, Name: sub.DisplayName, Kind: snapshot.KindSubscription}
		if p, ok := parentOf[id]; ok && b.has(p) {
			r.Parent = b.s.Resources[b.idx[p]].ID
		}
		b.add(r)
	}
	for _, sub := range subs {
		if err := b.subscription(ctx, sub); err != nil {
			return fmt.Errorf("prenumerationen %q: %w", sub.DisplayName, err)
		}
	}
	if len(b.skipped) > 0 {
		var parts []string
		for k, n := range b.skipped {
			parts = append(parts, fmt.Sprintf("%d %s", n, k))
		}
		sort.Strings(parts)
		fmt.Fprintf(log, "  hoppade över rolltilldelningar till: %s\n", strings.Join(parts, ", "))
	}
	return nil
}

// pickSubs väljer prenumerationerna som ska läsas.
func pickSubs(all []armSub, want []string) ([]armSub, error) {
	var out []armSub
	for _, sub := range all {
		if !strings.EqualFold(sub.State, "Enabled") && !strings.EqualFold(sub.State, "Warned") && sub.State != "" {
			continue
		}
		if len(want) == 0 {
			out = append(out, sub)
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	for _, w := range want {
		found := false
		for _, sub := range all {
			if strings.EqualFold(sub.SubscriptionID, w) || strings.EqualFold(sub.DisplayName, w) {
				out = append(out, sub)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("hittar ingen prenumeration %q som kontot ser", w)
		}
	}
	return out, nil
}

// managementGroups läser hanteringsgrupperna, om kontot får se dem, och
// returnerar vem som är förälder till vad (id i gemener).
func (b *azBuilder) managementGroups(ctx context.Context) map[string]string {
	parentOf := map[string]string{}
	list, err := getAll[armMG](ctx, b.a, armBase+"/providers/Microsoft.Management/managementGroups?api-version="+apiManagement)
	if err != nil {
		fmt.Fprintf(b.log, "  hanteringsgrupperna gick inte att läsa (%s); roller där läggs på prenumerationerna\n", short(err))
		return parentOf
	}
	for _, m := range list {
		var full armMG
		url := armBase + "/providers/Microsoft.Management/managementGroups/" + m.Name + "?api-version=" + apiManagement + "&$expand=children"
		if err := b.a.get(ctx, url, &full); err != nil {
			fmt.Fprintf(b.log, "  hanteringsgruppen %q gick inte att läsa (%s)\n", m.Properties.DisplayName, short(err))
			full = m
		}
		name := full.Properties.DisplayName
		if name == "" {
			name = full.Name
		}
		id := strings.ToLower(full.ID)
		b.add(snapshot.Resource{ID: id, Name: name, Kind: snapshot.KindManagementGroup})
		for _, c := range full.Properties.Children {
			parentOf[strings.ToLower(c.ID)] = id
		}
	}
	for i := range b.s.Resources {
		r := &b.s.Resources[i]
		if r.Kind == snapshot.KindManagementGroup {
			if p, ok := parentOf[r.ID]; ok && b.has(p) {
				r.Parent = p
			}
		}
	}
	fmt.Fprintf(b.log, "  %d hanteringsgrupper\n", len(list))
	return parentOf
}

func (b *azBuilder) subscription(ctx context.Context, sub armSub) error {
	subID := "/subscriptions/" + strings.ToLower(sub.SubscriptionID)
	base := armBase + "/subscriptions/" + sub.SubscriptionID

	defs, err := getAll[armRoleDef](ctx, b.a, base+"/providers/Microsoft.Authorization/roleDefinitions?api-version="+apiAuthorization)
	if err != nil {
		return fmt.Errorf("kunde inte läsa rollerna: %w", err)
	}
	for _, d := range defs {
		b.roles[strings.ToLower(d.Name)] = azRole{name: d.Properties.RoleName, role: classify(d.Properties.Permissions)}
	}

	rgs, err := getAll[armItem](ctx, b.a, base+"/resourcegroups?api-version="+apiResources)
	if err != nil {
		return fmt.Errorf("kunde inte läsa resursgrupperna: %w", err)
	}
	items, err := getAll[armItem](ctx, b.a, base+"/resources?api-version="+apiResources)
	if err != nil {
		return fmt.Errorf("kunde inte läsa resurserna: %w", err)
	}
	for _, rg := range rgs {
		b.ensure(strings.ToLower(rg.ID), rg.Name, "")
	}
	// Kortast id först, så att en resurs förälder läggs till före den.
	sort.Slice(items, func(i, j int) bool { return len(items[i].ID) < len(items[j].ID) })
	for _, it := range items {
		b.ensure(strings.ToLower(it.ID), it.Name, it.Type)
	}

	assigned, err := getAll[armAssignment](ctx, b.a, base+"/providers/Microsoft.Authorization/roleAssignments?api-version="+apiAuthorization)
	if err != nil {
		return fmt.Errorf("kunde inte läsa rolltilldelningarna: %w", err)
	}
	na := 0
	for _, x := range assigned {
		if b.grant(ctx, sub, subID, x, false) {
			na++
		}
	}
	np := 0
	eligible, err := getAll[armAssignment](ctx, b.a, base+"/providers/Microsoft.Authorization/roleEligibilityScheduleInstances?api-version="+apiPIM)
	if err != nil {
		fmt.Fprintf(b.log, "  %s: roller som kan slås på (PIM) gick inte att läsa (%s)\n", sub.DisplayName, short(err))
	}
	for _, x := range eligible {
		if b.grant(ctx, sub, subID, x, true) {
			np++
		}
	}
	fmt.Fprintf(b.log, "  %s: %d resursgrupper, %d resurser, %d rolltilldelningar, %d som kan slås på (PIM)\n",
		sub.DisplayName, len(rgs), len(items), na, np)
	if b.audit {
		b.activity(ctx, sub, base)
	}
	return nil
}

func (b *azBuilder) has(id string) bool { _, ok := b.idx[id]; return ok }

func (b *azBuilder) add(r snapshot.Resource) {
	k := strings.ToLower(r.ID)
	if b.has(k) {
		return
	}
	b.idx[k] = len(b.s.Resources)
	b.s.Resources = append(b.s.Resources, r)
}

// ensure ser till att ett ställe inne i en prenumeration finns som resurs,
// med alla föräldrar. Namn och typ gissas ur id:t om de inte är kända.
func (b *azBuilder) ensure(id, name, typ string) bool {
	if b.has(id) {
		return true
	}
	parent := parentScope(id)
	if parent == "" || !b.ensure(parent, "", "") {
		return false
	}
	if name == "" {
		name = id[strings.LastIndex(id, "/")+1:]
	}
	r := snapshot.Resource{ID: id, Name: name, Parent: b.s.Resources[b.idx[parent]].ID}
	if isResourceGroup(id) {
		r.Kind = snapshot.KindResourceGroup
	} else {
		r.Kind = snapshot.KindAzureResource
		if typ == "" {
			typ = typeOf(id)
		}
		r.Type = typ
	}
	b.add(r)
	return true
}

// grant lägger till en rolltilldelning. Den säger om den kom med.
func (b *azBuilder) grant(ctx context.Context, sub armSub, subID string, x armAssignment, eligible bool) bool {
	p := x.Properties
	scope := strings.ToLower(strings.TrimRight(p.Scope, "/"))
	if scope == "" {
		scope = "/"
	}
	who, ok := b.who[strings.ToLower(p.PrincipalID)]
	if !ok || (p.PrincipalType != "User" && p.PrincipalType != "Group") {
		kind := map[string]string{"ServicePrincipal": "tjänstekonton", "ForeignGroup": "grupper i andra kataloger", "Device": "enheter"}[p.PrincipalType]
		if kind == "" {
			kind = "okända konton"
		}
		b.skipped[kind]++
		return false
	}
	role, ok := b.role(ctx, p.RoleDefinitionID)
	if !ok {
		b.skipped["okända roller"]++
		return false
	}
	g := snapshot.Grant{Principal: who, Role: role.role, RoleName: role.name, Eligible: eligible}
	created(&g, p.CreatedBy, p.CreatedOn, b.users)

	// Hitta stället där rollen ska sitta.
	var target string
	switch {
	case b.has(scope):
		target = scope
	case scope == "/" || strings.HasPrefix(scope, "/providers/microsoft.management/managementgroups/"):
		// Hanteringsgruppen gick inte att läsa: lägg rollen på prenumerationen
		// och skriv var den egentligen sitter.
		target = subID
		g.InheritedFrom = mgName(scope, sub.TenantID)
	case strings.HasPrefix(scope, subID+"/") && b.ensure(scope, "", ""):
		target = scope
	case strings.HasPrefix(scope, subID+"/"):
		b.skipped["ställen som inte gick att placera"]++
		return false
	default:
		// En tilldelning i en annan prenumeration; läses när den är på tur.
		return false
	}
	key := target + "|" + strings.ToLower(p.PrincipalID) + "|" + strings.ToLower(p.RoleDefinitionID) + "|" + g.InheritedFrom
	if eligible {
		key += "|pim"
	}
	if ref, ok := b.placed[key]; ok {
		if !eligible {
			b.assignments[strings.ToLower(x.ID)] = ref
		}
		return false
	}
	r := &b.s.Resources[b.idx[target]]
	ref := grantRef{res: b.idx[target], grant: len(r.Grants)}
	b.placed[key] = ref
	if !eligible {
		b.assignments[strings.ToLower(x.ID)] = ref
	}
	r.Grants = append(r.Grants, g)
	return true
}

// grantRef pekar ut en behörighet i ögonblicksbilden.
type grantRef struct{ res, grant int }

type armEvent struct {
	Caller         string    `json:"caller"`
	EventTimestamp time.Time `json:"eventTimestamp"`
	ResourceID     string    `json:"resourceId"`
	OperationName  struct {
		Value string `json:"value"`
	} `json:"operationName"`
	Status struct {
		Value string `json:"value"`
	} `json:"status"`
}

// activity läser prenumerationens aktivitetslogg (90 dagar) och fyller i vem
// som gav varje roll och när. Roller på hanteringsgrupper finns inte där.
func (b *azBuilder) activity(ctx context.Context, sub armSub, base string) {
	to := time.Now().UTC()
	from := to.AddDate(0, 0, -89)
	filter := fmt.Sprintf("eventTimestamp ge '%s' and eventTimestamp le '%s' and resourceProvider eq 'Microsoft.Authorization'",
		from.Format(time.RFC3339), to.Format(time.RFC3339))
	events, err := getAll[armEvent](ctx, b.a, base+"/providers/Microsoft.Insights/eventtypes/management/values?api-version=2015-04-01&$filter="+
		neturl.QueryEscape(filter)+"&$select=caller,eventTimestamp,resourceId,operationName,status")
	if err != nil {
		fmt.Fprintf(b.log, "  %s: aktivitetsloggen gick inte att läsa (%s)\n", sub.DisplayName, short(err))
		return
	}
	n := applyActivity(b.s, b.upn, b.assignments, events)
	fmt.Fprintf(b.log, "  %s: aktivitetsloggen gav vem och när för %d rolltilldelningar\n", sub.DisplayName, n)
}

// created fyller i vem som skapade tilldelningen och när, så som Azure
// sparat det. Är skaparen inte en person (t.ex. PIM eller ett skript) blir
// bara tiden kvar.
func created(g *snapshot.Grant, by string, on *time.Time, users map[string]string) {
	if on != nil && !on.IsZero() {
		at := on.UTC()
		g.GrantedAt = &at
	}
	if id, ok := users[strings.ToLower(by)]; ok {
		g.GrantedBy = id
	}
}

// applyActivity fyller i vem som skapade rolltilldelningarna. Den senaste
// händelsen gäller.
func applyActivity(s *snapshot.Snapshot, upn map[string]string, assignments map[string]grantRef, events []armEvent) int {
	sort.Slice(events, func(i, j int) bool { return events[i].EventTimestamp.Before(events[j].EventTimestamp) })
	done := map[grantRef]bool{}
	for _, e := range events {
		if !strings.EqualFold(e.OperationName.Value, "Microsoft.Authorization/roleAssignments/write") ||
			!strings.EqualFold(e.Status.Value, "Succeeded") {
			continue
		}
		ref, ok := assignments[strings.ToLower(e.ResourceID)]
		if !ok {
			continue
		}
		g := &s.Resources[ref.res].Grants[ref.grant]
		switch id, ok := upn[strings.ToLower(e.Caller)]; {
		case ok:
			g.GrantedBy, g.GrantedByName = id, ""
		case e.Caller != "" && g.GrantedBy == "":
			g.GrantedByName = "programmet " + e.Caller
		}
		at := e.EventTimestamp.UTC()
		g.GrantedAt = &at
		done[ref] = true
	}
	return len(done)
}

// role slår upp en rolldefinition, och hämtar den om den inte redan är känd.
func (b *azBuilder) role(ctx context.Context, defID string) (azRole, bool) {
	guid := strings.ToLower(defID[strings.LastIndex(defID, "/")+1:])
	if r, ok := b.roles[guid]; ok {
		return r, true
	}
	var d armRoleDef
	if err := b.a.get(ctx, armBase+defID+"?api-version="+apiAuthorization, &d); err != nil || d.Properties.RoleName == "" {
		return azRole{}, false
	}
	r := azRole{name: d.Properties.RoleName, role: classify(d.Properties.Permissions)}
	b.roles[guid] = r
	return r, true
}

// classify bedömer vad en roll låter en göra: ge andra åtkomst (full),
// ändra något (edit) eller bara läsa.
func classify(perms []armPermission) snapshot.Role {
	assign, write := false, false
	for _, p := range perms {
		if allows(p.Actions, p.NotActions, "Microsoft.Authorization/roleAssignments/write") {
			assign = true
		}
		for _, a := range p.Actions {
			if changes(a) && !allExcluded(a, p.NotActions) {
				write = true
			}
		}
		for _, a := range p.DataActions {
			if changes(a) && !allExcluded(a, p.NotDataActions) {
				write = true
			}
		}
	}
	switch {
	case assign:
		return snapshot.RoleFull
	case write:
		return snapshot.RoleEdit
	}
	return snapshot.RoleRead
}

// changes säger om en åtgärd kan ändra något. Läsning, supportärenden och
// att hämta en tillfällig läsnyckel räknas inte.
func changes(action string) bool {
	a := strings.ToLower(action)
	switch {
	case strings.HasSuffix(a, "/read"),
		strings.HasPrefix(a, "microsoft.support/"),
		strings.HasSuffix(a, "/generateuserdelegationkey/action"):
		return false
	}
	return true
}

func allows(actions, notActions []string, op string) bool {
	for _, a := range actions {
		if glob(a, op) {
			for _, n := range notActions {
				if glob(n, op) {
					return false
				}
			}
			return true
		}
	}
	return false
}

// allExcluded säger om en åtgärd tas bort helt av notActions, t.ex. när
// samma mönster står i båda.
func allExcluded(action string, notActions []string) bool {
	for _, n := range notActions {
		if strings.EqualFold(n, action) || n == "*" {
			return true
		}
	}
	return false
}

// glob jämför en åtgärd med ett mönster där * står för vad som helst.
func glob(pattern, s string) bool {
	re := "(?i)^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*") + "$"
	ok, _ := regexp.MatchString(re, s)
	return ok
}

// parentScope ger stället ovanför ett Azure-id inom en prenumeration, eller
// "" för prenumerationen själv.
//
//	/subscriptions/s/resourcegroups/rg/providers/ns/t1/n1/t2/n2 → …/ns/t1/n1
//	/subscriptions/s/resourcegroups/rg/providers/ns/t1/n1       → /subscriptions/s/resourcegroups/rg
//	/subscriptions/s/resourcegroups/rg                          → /subscriptions/s
func parentScope(id string) string {
	seg := strings.Split(strings.Trim(id, "/"), "/")
	if len(seg) < 2 || seg[0] != "subscriptions" {
		return ""
	}
	if len(seg) == 2 {
		return ""
	}
	p := -1
	for i, x := range seg {
		if x == "providers" {
			p = i
		}
	}
	switch {
	case p >= 0 && len(seg)-p > 4:
		return "/" + strings.Join(seg[:len(seg)-2], "/")
	case p >= 0:
		return "/" + strings.Join(seg[:p], "/")
	case len(seg) == 4 && seg[2] == "resourcegroups":
		return "/" + strings.Join(seg[:2], "/")
	}
	return ""
}

func isResourceGroup(id string) bool {
	seg := strings.Split(strings.Trim(id, "/"), "/")
	return len(seg) == 4 && seg[0] == "subscriptions" && seg[2] == "resourcegroups"
}

// typeOf gissar resurstypen ur id:t, t.ex. "microsoft.storage/storageaccounts".
func typeOf(id string) string {
	seg := strings.Split(strings.Trim(id, "/"), "/")
	for i := len(seg) - 1; i >= 0; i-- {
		if seg[i] == "providers" && i+1 < len(seg) {
			parts := []string{seg[i+1]}
			for j := i + 2; j < len(seg); j += 2 {
				parts = append(parts, seg[j])
			}
			return strings.Join(parts, "/")
		}
	}
	return ""
}

// mgName är namnet på en hanteringsgrupp som inte gick att läsa.
func mgName(scope, tenantID string) string {
	if scope == "/" {
		return "Tenant Root Group (/)"
	}
	name := scope[strings.LastIndex(scope, "/")+1:]
	if strings.EqualFold(name, tenantID) {
		return "Tenant Root Group"
	}
	return name
}

// short gör ett fel kort nog för en loggrad.
func short(err error) string {
	if he, ok := err.(*httpError); ok {
		return fmt.Sprintf("%d %s", he.Status, he.Detail)
	}
	return err.Error()
}
