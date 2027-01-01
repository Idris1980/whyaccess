// Package snapshot beskriver en ögonblicksbild av en miljö: användare, grupper,
// resurser (webbplatser, bibliotek, mappar, filer och Azure-resurser),
// behörigheter och delningslänkar.
// Samma format används oavsett om uppgifterna kommer från Microsoft Graph eller
// från en påhittad testfil.
package snapshot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

type Role string

const (
	RoleRead Role = "read"
	RoleEdit Role = "edit"
	RoleFull Role = "full"
)

// Rank ger rollens styrka; 0 betyder okänd eller ingen.
func (r Role) Rank() int {
	switch r {
	case RoleRead:
		return 1
	case RoleEdit:
		return 2
	case RoleFull:
		return 3
	}
	return 0
}

type GroupKind string

const (
	KindSecurity   GroupKind = "security"
	KindM365       GroupKind = "m365"
	KindSharePoint GroupKind = "sharepoint"
)

type ResourceKind string

const (
	KindSite    ResourceKind = "site"
	KindLibrary ResourceKind = "library"
	KindFolder  ResourceKind = "folder"
	KindFile    ResourceKind = "file"

	// Azure: hanteringsgrupp, prenumeration, resursgrupp och resurs. Roller
	// ärvs alltid nedåt i Azure och arvet går inte att stänga av.
	KindManagementGroup ResourceKind = "management-group"
	KindSubscription    ResourceKind = "subscription"
	KindResourceGroup   ResourceKind = "resource-group"
	KindAzureResource   ResourceKind = "azure-resource"
)

// Azure säger om resursen hör till Azure (och inte till SharePoint).
func (k ResourceKind) Azure() bool {
	switch k {
	case KindManagementGroup, KindSubscription, KindResourceGroup, KindAzureResource:
		return true
	}
	return false
}

// allowedParent säger vilka sorters föräldrar en sort får ha. SharePoint och
// Azure får inte blandas; inom Azure måste ordningen stämma.
func allowedParent(child, parent ResourceKind) bool {
	switch child {
	case KindSite, KindLibrary, KindFolder, KindFile:
		return !parent.Azure()
	case KindManagementGroup, KindSubscription:
		return parent == KindManagementGroup
	case KindResourceGroup:
		return parent == KindSubscription
	case KindAzureResource:
		return parent == KindResourceGroup || parent == KindAzureResource
	}
	return false
}

type LinkScope string

const (
	ScopeAnyone       LinkScope = "anyone"
	ScopeOrganization LinkScope = "organization"
	ScopeUsers        LinkScope = "users"
)

// Särskilda huvudmän som alla användare (eller alla utom gäster) räknas till.
const (
	Everyone               = "special:everyone"
	EveryoneExceptExternal = "special:everyone-except-external"
)

func IsSpecial(id string) bool { return id == Everyone || id == EveryoneExceptExternal }

type Snapshot struct {
	Tenant    string     `json:"tenant"`
	TakenAt   time.Time  `json:"takenAt"`
	Users     []User     `json:"users"`
	Groups    []Group    `json:"groups"`
	Resources []Resource `json:"resources"`
	Links     []Link     `json:"links"`
	// Skipped är webbplatser som inte är (helt) kontrollerade.
	Skipped []Skipped `json:"skipped,omitempty"`
	// Partial betyder att bara utpekade webbplatser lästes (collect -site).
	Partial bool `json:"partial,omitempty"`

	users     map[string]*User
	groups    map[string]*Group
	resources map[string]*Resource
	memberOf  map[string][]string
	linksOn   map[string][]*Link
}

// SkipReason är varför en webbplats inte är (helt) kontrollerad.
type SkipReason string

const (
	SkipNoAccess    SkipReason = "no-access"    // gruppens webbplats syns inte för kontot
	SkipNoSite      SkipReason = "no-site"      // ingen webbplats hittades för gruppen
	SkipDenied      SkipReason = "denied"       // kontot får inte läsa behörigheterna
	SkipNotFound    SkipReason = "not-found"    // adressen finns inte
	SkipError       SkipReason = "error"        // något annat gick fel
	SkipLimited     SkipReason = "limited"      // läst av någon som inte är ägare
	SkipNotSelected SkipReason = "not-selected" // valdes bort
)

// Skipped är en webbplats som inte är (helt) kontrollerad.
type Skipped struct {
	Name   string     `json:"name"`
	Site   string     `json:"site,omitempty"`
	Reason SkipReason `json:"reason"`
}

type User struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	UPN          string `json:"upn"`
	Guest        bool   `json:"guest,omitempty"`
	Disabled     bool   `json:"disabled,omitempty"`
	OnPremSynced bool   `json:"onPremSynced,omitempty"`
}

type Group struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Kind         GroupKind `json:"kind"`
	Site         string    `json:"site,omitempty"` // för SharePoint-grupper: webbplatsen gruppen hör till
	Members      []string  `json:"members"`
	OnPremSynced bool      `json:"onPremSynced,omitempty"`
	Dynamic      bool      `json:"dynamic,omitempty"`
	// MemberAdded säger vem som lade till en medlem och när, om det står i
	// granskningsloggen. Nyckeln är medlemmens id.
	MemberAdded map[string]Event `json:"memberAdded,omitempty"`
}

// Event är en händelse ur en granskningslogg: vem som gjorde något och när.
type Event struct {
	// By är användaren som gjorde det, om det är en känd användare.
	By string `json:"by,omitempty"`
	// ByName är ett namn när det inte är en känd användare, t.ex. ett program
	// eller synken från lokala AD.
	ByName string    `json:"byName,omitempty"`
	At     time.Time `json:"at"`
}

type Resource struct {
	ID                string       `json:"id"`
	Name              string       `json:"name"`
	Kind              ResourceKind `json:"kind"`
	Parent            string       `json:"parent,omitempty"`
	UniquePermissions bool         `json:"uniquePermissions,omitempty"`
	// Type är resurstypen i Azure, t.ex. "Microsoft.Storage/storageAccounts".
	Type   string  `json:"type,omitempty"`
	Grants []Grant `json:"grants,omitempty"`
}

type Grant struct {
	Principal string `json:"principal"`
	Role      Role   `json:"role"`
	// GrantedBy är användaren som gav behörigheten, om det är känt
	// (till exempel den som delade en fil direkt med någon).
	GrantedBy string `json:"grantedBy,omitempty"`
	// GrantedByName är den som gav behörigheten när det inte är en känd
	// användare, t.ex. ett program.
	GrantedByName string `json:"grantedByName,omitempty"`
	// GrantedAt är när behörigheten gavs, om det är känt.
	GrantedAt *time.Time `json:"grantedAt,omitempty"`
	// RoleName är rollens namn i Azure, t.ex. "Contributor". Role är då
	// rollens styrka: läsa, ändra, eller ändra och ge andra åtkomst.
	RoleName string `json:"roleName,omitempty"`
	// Eligible betyder att rollen måste slås på (PIM) innan den gäller.
	Eligible bool `json:"eligible,omitempty"`
	// InheritedFrom är namnet på en hanteringsgrupp där rollen egentligen
	// sitter, när hanteringsgrupperna inte gick att läsa in.
	InheritedFrom string `json:"inheritedFrom,omitempty"`
}

type Link struct {
	ID         string     `json:"id"`
	Resource   string     `json:"resource"`
	Scope      LinkScope  `json:"scope"`
	Role       Role       `json:"role"`
	CreatedBy  string     `json:"createdBy,omitempty"`
	Created    *time.Time `json:"created,omitempty"`
	Expires    *time.Time `json:"expires,omitempty"`
	Recipients []string   `json:"recipients,omitempty"`
}

// ExpiredAt säger om länken hade gått ut vid tidpunkten t.
func (l *Link) ExpiredAt(t time.Time) bool { return l.Expires != nil && !l.Expires.After(t) }

// ValidationError samlar alla fel som hittades i en ögonblicksbild.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	return "ögonblicksbilden har fel:\n  - " + strings.Join(e.Problems, "\n  - ")
}

func Load(path string) (*Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

func Parse(data []byte) (*Snapshot, error) {
	var s Snapshot
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("kunde inte läsa ögonblicksbilden: %w", err)
	}
	if err := s.index(); err != nil {
		return nil, err
	}
	return &s, nil
}

func (s *Snapshot) index() error {
	var problems []string
	bad := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }

	s.users = map[string]*User{}
	s.groups = map[string]*Group{}
	s.resources = map[string]*Resource{}
	s.memberOf = map[string][]string{}
	s.linksOn = map[string][]*Link{}
	seen := map[string]bool{}
	claim := func(id, what string) bool {
		switch {
		case id == "":
			bad("en %s saknar id", what)
			return false
		case IsSpecial(id):
			bad("id %q är reserverat", id)
			return false
		case seen[id]:
			bad("id %q finns flera gånger", id)
			return false
		}
		seen[id] = true
		return true
	}

	for i := range s.Users {
		u := &s.Users[i]
		if claim(u.ID, "användare") {
			s.users[u.ID] = u
		}
	}
	for i := range s.Groups {
		g := &s.Groups[i]
		if claim(g.ID, "grupp") {
			s.groups[g.ID] = g
		}
	}
	for i := range s.Resources {
		r := &s.Resources[i]
		if claim(r.ID, "resurs") {
			s.resources[r.ID] = r
		}
	}
	isPrincipal := func(id string) bool { return IsSpecial(id) || s.users[id] != nil || s.groups[id] != nil }
	validRole := func(r Role) bool { return r.Rank() > 0 }

	for _, g := range s.groups {
		switch g.Kind {
		case KindSecurity, KindM365:
		case KindSharePoint:
			if site := s.resources[g.Site]; site == nil || site.Kind != KindSite {
				bad("SharePoint-gruppen %q måste ha en webbplats i \"site\"", g.ID)
			}
		default:
			bad("gruppen %q har okänd sort %q", g.ID, g.Kind)
		}
		added := map[string]bool{}
		for _, m := range g.Members {
			switch {
			case !isPrincipal(m):
				bad("gruppen %q har en okänd medlem %q", g.ID, m)
			case m == g.ID:
				bad("gruppen %q är medlem i sig själv", g.ID)
			case !added[m]:
				added[m] = true
				s.memberOf[m] = append(s.memberOf[m], g.ID)
			}
		}
		for m, e := range g.MemberAdded {
			if !added[m] {
				bad("gruppen %q har en händelse för %q, som inte är medlem", g.ID, m)
			}
			if e.By != "" && s.users[e.By] == nil {
				bad("gruppen %q har en händelse gjord av en okänd användare %q", g.ID, e.By)
			}
		}
	}
	for _, list := range s.memberOf {
		sort.Strings(list)
	}

	for _, r := range s.resources {
		switch r.Kind {
		case KindSite, KindLibrary, KindFolder, KindFile:
		case KindManagementGroup, KindSubscription, KindResourceGroup, KindAzureResource:
		default:
			bad("resursen %q har okänd sort %q", r.ID, r.Kind)
		}
		if r.Parent != "" {
			if p := s.resources[r.Parent]; p == nil {
				bad("resursen %q har en okänd förälder %q", r.ID, r.Parent)
			} else if !allowedParent(r.Kind, p.Kind) {
				bad("resursen %q (%s) kan inte ligga i %q (%s)", r.ID, r.Kind, p.ID, p.Kind)
			}
		}
		switch {
		case r.Kind.Azure() && r.UniquePermissions:
			bad("Azure-resursen %q kan inte ha \"uniquePermissions\"; i Azure ärvs roller alltid", r.ID)
		case !r.Kind.Azure() && r.Parent != "" && !r.UniquePermissions && len(r.Grants) > 0:
			bad("resursen %q ärver sina behörigheter men har ändå egna; sätt \"uniquePermissions\" eller ta bort dem", r.ID)
		}
		if r.Type != "" && r.Kind != KindAzureResource {
			bad("resursen %q har en resurstyp men är ingen Azure-resurs", r.ID)
		}
		for _, gr := range r.Grants {
			if !r.Kind.Azure() && (gr.Eligible || gr.InheritedFrom != "") {
				bad("resursen %q har en roll som bara finns i Azure (eligible/inheritedFrom)", r.ID)
			}
			if !isPrincipal(gr.Principal) {
				bad("resursen %q ger behörighet till en okänd %q", r.ID, gr.Principal)
			}
			if !validRole(gr.Role) {
				bad("resursen %q har okänd roll %q", r.ID, gr.Role)
			}
			if gr.GrantedBy != "" && s.users[gr.GrantedBy] == nil {
				bad("resursen %q har en behörighet given av en okänd användare %q", r.ID, gr.GrantedBy)
			}
		}
	}
	for _, r := range s.resources {
		cur, steps := r, 0
		for cur != nil && cur.Parent != "" && steps <= len(s.resources) {
			cur = s.resources[cur.Parent]
			steps++
		}
		if steps > len(s.resources) {
			bad("resursen %q ligger i en cirkel av föräldrar", r.ID)
		}
	}

	linkIDs := map[string]bool{}
	for i := range s.Links {
		l := &s.Links[i]
		if l.ID == "" || linkIDs[l.ID] {
			bad("länk %q saknar id eller finns flera gånger", l.ID)
			continue
		}
		linkIDs[l.ID] = true
		if s.resources[l.Resource] == nil {
			bad("länken %q pekar på en okänd resurs %q", l.ID, l.Resource)
			continue
		}
		if s.resources[l.Resource].Kind.Azure() {
			bad("länken %q pekar på Azure-resursen %q; delningslänkar finns bara i SharePoint", l.ID, l.Resource)
		}
		if !validRole(l.Role) {
			bad("länken %q har okänd roll %q", l.ID, l.Role)
		}
		if l.CreatedBy != "" && s.users[l.CreatedBy] == nil {
			bad("länken %q skapades av en okänd användare %q", l.ID, l.CreatedBy)
		}
		switch l.Scope {
		case ScopeAnyone, ScopeOrganization:
			if len(l.Recipients) > 0 {
				bad("länken %q gäller alla men har ändå mottagare", l.ID)
			}
		case ScopeUsers:
			if len(l.Recipients) == 0 {
				bad("länken %q gäller specifika personer men saknar mottagare", l.ID)
			}
			for _, rec := range l.Recipients {
				if !isPrincipal(rec) || IsSpecial(rec) {
					bad("länken %q har en okänd mottagare %q", l.ID, rec)
				}
			}
		default:
			bad("länken %q har okänd sort %q", l.ID, l.Scope)
		}
		s.linksOn[l.Resource] = append(s.linksOn[l.Resource], l)
	}

	if len(problems) > 0 {
		sort.Strings(problems)
		return &ValidationError{Problems: problems}
	}
	return nil
}

func (s *Snapshot) User(id string) *User              { return s.users[id] }
func (s *Snapshot) Group(id string) *Group            { return s.groups[id] }
func (s *Snapshot) Resource(id string) *Resource      { return s.resources[id] }
func (s *Snapshot) MemberOf(id string) []string       { return s.memberOf[id] }
func (s *Snapshot) LinksOn(resourceID string) []*Link { return s.linksOn[resourceID] }

// FindUser letar upp användare på id, e-postadress eller del av namnet.
func (s *Snapshot) FindUser(q string) []*User {
	if u := s.users[q]; u != nil {
		return []*User{u}
	}
	lq := strings.ToLower(strings.TrimSpace(q))
	var exact, partial []*User
	for i := range s.Users {
		u := &s.Users[i]
		name, upn := strings.ToLower(u.Name), strings.ToLower(u.UPN)
		switch {
		case upn == lq || name == lq:
			exact = append(exact, u)
		case strings.Contains(name, lq) || strings.Contains(upn, lq):
			partial = append(partial, u)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return partial
}

// FindResource letar upp resurser på id eller del av id eller namn.
func (s *Snapshot) FindResource(q string) []*Resource {
	if r := s.resources[q]; r != nil {
		return []*Resource{r}
	}
	lq := strings.ToLower(strings.TrimSpace(q))
	var exact, partial []*Resource
	for i := range s.Resources {
		r := &s.Resources[i]
		id, name := strings.ToLower(r.ID), strings.ToLower(r.Name)
		switch {
		case name == lq:
			exact = append(exact, r)
		case strings.Contains(id, lq) || strings.Contains(name, lq):
			partial = append(partial, r)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return partial
}

// UsersUnder returnerar id för alla användare som täcks av en huvudman:
// användaren själv, alla medlemmar i en grupp (även via undergrupper) eller
// alla som räknas till en särskild huvudman.
func (s *Snapshot) UsersUnder(principal string) []string {
	set := map[string]bool{}
	var walk func(id string, visited map[string]bool)
	walk = func(id string, visited map[string]bool) {
		if visited[id] {
			return
		}
		visited[id] = true
		switch {
		case s.users[id] != nil:
			set[id] = true
		case id == Everyone:
			for _, u := range s.Users {
				set[u.ID] = true
			}
		case id == EveryoneExceptExternal:
			for _, u := range s.Users {
				if !u.Guest {
					set[u.ID] = true
				}
			}
		case s.groups[id] != nil:
			for _, m := range s.groups[id].Members {
				walk(m, visited)
			}
		}
	}
	walk(principal, map[string]bool{})
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
