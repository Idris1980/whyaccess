package engine

import (
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// ReasonKind är en anledning att titta närmare på en åtkomst.
type ReasonKind int

const (
	// ReasonAnyoneLink: länken fungerar för vem som helst, utan inloggning.
	ReasonAnyoneLink ReasonKind = iota
	// ReasonOrgLink: länken fungerar för alla i organisationen.
	ReasonOrgLink
	// ReasonGuest: gäster kommer åt.
	ReasonGuest
	// ReasonBroad: behörigheten når en stor del av organisationen.
	ReasonBroad
	// ReasonStanding: en rätt att ge andra åtkomst är alltid på, högt upp i Azure.
	ReasonStanding
	// ReasonOld: delningen är äldre än ett år.
	ReasonOld
	// ReasonDisabled: kontot är avstängt men åtkomsten finns kvar.
	ReasonDisabled
	// ReasonSensitive: namnet tyder på känsligt innehåll. Räcker inte ensamt.
	ReasonSensitive
	// ReasonNoExpiry: en länk för vem som helst saknar slutdatum. Räcker inte ensamt.
	ReasonNoExpiry
)

// Finding är en åtkomst som är värd att titta på: en länk, en behörighet
// eller ett avstängt konto.
type Finding struct {
	Score    int
	Reasons  []ReasonKind
	Resource *snapshot.Resource
	// Precis en av de här tre är satt.
	Link     *snapshot.Link
	Grant    *snapshot.Grant
	Disabled *snapshot.User

	// Guests är gästerna som kommer åt (ReasonGuest).
	Guests []*snapshot.User
	// Reached av Total aktiva konton nås (ReasonBroad).
	Reached, Total int
	// Sensitive är namnen som tyder på känsligt innehåll.
	Sensitive []string
	// Since är när delningen gjordes, om det är känt.
	Since *time.Time
	// More är fler ställen på samma webbplats där samma sak gäller.
	More []*snapshot.Resource

	// places är allt ett avstängt konto kommer åt, och som vad.
	places map[string]snapshot.Role
}

// Has säger om anledningen finns med.
func (f *Finding) Has(k ReasonKind) bool {
	for _, r := range f.Reasons {
		if r == k {
			return true
		}
	}
	return false
}

// Poängen avgör bara ordningen i listan. De är en bedömning, inget mått på risk.
var reasonScore = map[ReasonKind]int{
	ReasonAnyoneLink: 60,
	ReasonStanding:   45,
	ReasonGuest:      35,
	ReasonSensitive:  30,
	ReasonOrgLink:    25,
	ReasonBroad:      25,
	ReasonDisabled:   10,
	ReasonOld:        15,
	ReasonNoExpiry:   5,
}

const (
	// HighScore och MediumScore är gränserna för nivåerna.
	HighScore   = 75
	MediumScore = 45

	oldAfter = 365 * 24 * time.Hour
	// En grupp räknas som stor när den når minst hälften av de aktiva
	// kontona, och minst så här många.
	broadMin = 5
)

// Review letar upp åtkomster som är värda att titta på, viktigast först.
func Review(s *snapshot.Snapshot) []Finding {
	rv := &reviewer{s: s, children: map[string][]*snapshot.Resource{}, under: map[string][]string{}}
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.Parent != "" {
			rv.children[r.Parent] = append(rv.children[r.Parent], r)
		}
	}
	for _, u := range s.Users {
		if !u.Guest && !u.Disabled {
			rv.active++
		}
	}

	var out []Finding
	for i := range s.Links {
		if f, ok := rv.link(&s.Links[i]); ok {
			out = append(out, f)
		}
	}
	var grants []Finding
	for i := range s.Resources {
		r := &s.Resources[i]
		for j := range r.Grants {
			if f, ok := rv.grant(r, &r.Grants[j]); ok {
				grants = append(grants, f)
			}
		}
	}
	out = append(out, rv.merge(grants)...)
	for i := range s.Users {
		if s.Users[i].Disabled {
			if f, ok := rv.disabled(&s.Users[i]); ok {
				out = append(out, f)
			}
		}
	}
	sortFindings(out)
	return out
}

// Find letar upp åtkomsten med en viss nyckel, eller ger nil.
func Find(s *snapshot.Snapshot, key string) *Finding {
	if s == nil || key == "" {
		return nil
	}
	fs := Review(s)
	for i := range fs {
		if fs[i].Key() == key {
			return &fs[i]
		}
	}
	return nil
}

func sortFindings(fs []Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].Score != fs[j].Score {
			return fs[i].Score > fs[j].Score
		}
		return fs[i].Resource.ID < fs[j].Resource.ID
	})
}

type reviewer struct {
	s        *snapshot.Snapshot
	children map[string][]*snapshot.Resource
	under    map[string][]string // huvudman → användare, sparat mellan frågorna
	active   int                 // aktiva konton som inte är gäster
}

func (rv *reviewer) usersUnder(principal string) []string {
	u, ok := rv.under[principal]
	if !ok {
		u = rv.s.UsersUnder(principal)
		rv.under[principal] = u
	}
	return u
}

// guests ger de aktiva gästerna som en huvudman täcker.
func (rv *reviewer) guests(principal string) []*snapshot.User {
	if snapshot.IsSpecial(principal) {
		return nil
	}
	var out []*snapshot.User
	for _, id := range rv.usersUnder(principal) {
		if u := rv.s.User(id); u.Guest && !u.Disabled {
			out = append(out, u)
		}
	}
	return out
}

// reached räknar de aktiva konton, utom gäster, som en huvudman täcker.
func (rv *reviewer) reached(principal string) int {
	n := 0
	for _, id := range rv.usersUnder(principal) {
		if u := rv.s.User(id); !u.Guest && !u.Disabled {
			n++
		}
	}
	return n
}

func (rv *reviewer) old(t *time.Time) bool { return t != nil && rv.s.TakenAt.Sub(*t) > oldAfter }

func (f *Finding) add(k ReasonKind) {
	f.Reasons = append(f.Reasons, k)
	f.Score += reasonScore[k]
}

// amplify lägger till det som gör en redan funnen åtkomst viktigare.
func (rv *reviewer) amplify(f *Finding, role snapshot.Role) {
	if f.Sensitive = rv.sensitive(f.Resource); len(f.Sensitive) > 0 {
		f.add(ReasonSensitive)
	}
	if !f.Has(ReasonStanding) {
		switch role {
		case snapshot.RoleEdit:
			f.Score += 10
		case snapshot.RoleFull:
			f.Score += 15
		}
	}
}

func (rv *reviewer) link(l *snapshot.Link) (Finding, bool) {
	f := Finding{Resource: rv.s.Resource(l.Resource), Link: l, Since: l.Created}
	if l.ExpiredAt(rv.s.TakenAt) {
		return f, false
	}
	switch l.Scope {
	case snapshot.ScopeAnyone:
		f.add(ReasonAnyoneLink)
		if l.Expires == nil {
			f.add(ReasonNoExpiry)
		}
	case snapshot.ScopeOrganization:
		f.add(ReasonOrgLink)
	case snapshot.ScopeUsers:
		seen := map[string]bool{}
		for _, rec := range l.Recipients {
			for _, g := range rv.guests(rec) {
				if !seen[g.ID] {
					seen[g.ID] = true
					f.Guests = append(f.Guests, g)
				}
			}
		}
		if len(f.Guests) > 0 {
			f.add(ReasonGuest)
		}
	}
	if rv.old(l.Created) {
		f.add(ReasonOld)
	}
	if len(f.Reasons) == 0 {
		return f, false
	}
	rv.amplify(&f, l.Role)
	return f, true
}

func (rv *reviewer) grant(r *snapshot.Resource, g *snapshot.Grant) (Finding, bool) {
	f := Finding{Resource: r, Grant: g, Since: g.GrantedAt}
	if f.Guests = rv.guests(g.Principal); len(f.Guests) > 0 {
		f.add(ReasonGuest)
	}
	if r.Kind.Azure() && g.Role == snapshot.RoleFull && !g.Eligible && rv.reached(g.Principal) > 0 &&
		(r.Kind == snapshot.KindSubscription || r.Kind == snapshot.KindManagementGroup || g.InheritedFrom != "") {
		f.add(ReasonStanding)
	}
	// Att alla kan läsa något vanligt, t.ex. intranätet, är meningen.
	f.Reached, f.Total = rv.reached(g.Principal), rv.active
	broad := f.Reached >= broadMin && f.Reached*2 >= f.Total
	if broad && (g.Role != snapshot.RoleRead || len(rv.sensitive(r)) > 0) {
		f.add(ReasonBroad)
	}
	if u := rv.s.User(g.Principal); u != nil && !u.Disabled && !r.Kind.Azure() && rv.old(g.GrantedAt) {
		f.add(ReasonOld)
	}
	if len(f.Reasons) == 0 {
		return f, false
	}
	rv.amplify(&f, g.Role)
	return f, true
}

// merge slår ihop samma behörighet på flera ställen på samma webbplats, så
// att en grupp som kopierats till femtio mappar inte fyller listan.
func (rv *reviewer) merge(in []Finding) []Finding {
	sortFindings(in)
	type key struct {
		top, principal, role string
		reasons              [ReasonNoExpiry + 1]bool
		eligible             bool
	}
	at := map[key]int{}
	var out []Finding
	for _, f := range in {
		top := f.Resource
		for top.Parent != "" {
			top = rv.s.Resource(top.Parent)
		}
		k := key{top: top.ID, principal: f.Grant.Principal, role: string(f.Grant.Role) + f.Grant.RoleName, eligible: f.Grant.Eligible}
		for _, r := range f.Reasons {
			k.reasons[r] = true
		}
		if i, ok := at[k]; ok {
			out[i].More = append(out[i].More, f.Resource)
			continue
		}
		at[k] = len(out)
		out = append(out, f)
	}
	return out
}

// disabled samlar allt ett avstängt konto fortfarande kommer åt i en punkt.
func (rv *reviewer) disabled(u *snapshot.User) (Finding, bool) {
	f := Finding{Disabled: u}
	type place struct {
		r         *snapshot.Resource
		role      snapshot.Role
		sensitive []string
	}
	// Det kontot får som en av alla räknas inte: det finns inget att ta bort
	// för just det här kontot.
	own := map[string]bool{u.ID: true}
	for queue := []string{u.ID}; len(queue) > 0; queue = queue[1:] {
		for _, g := range rv.s.MemberOf(queue[0]) {
			if !own[g] {
				own[g] = true
				queue = append(queue, g)
			}
		}
	}
	var places []place
	seen := map[string]int{}
	add := func(r *snapshot.Resource, principal string, role snapshot.Role) {
		if !own[principal] {
			return
		}
		if i, ok := seen[r.ID]; ok {
			if role.Rank() > places[i].role.Rank() {
				places[i].role = role
			}
			return
		}
		seen[r.ID] = len(places)
		places = append(places, place{r, role, rv.sensitive(r)})
	}
	for i := range rv.s.Resources {
		r := &rv.s.Resources[i]
		for _, g := range r.Grants {
			add(r, g.Principal, g.Role)
		}
	}
	for i := range rv.s.Links {
		l := &rv.s.Links[i]
		if l.ExpiredAt(rv.s.TakenAt) {
			continue
		}
		for _, rec := range l.Recipients {
			add(rv.s.Resource(l.Resource), rec, l.Role)
		}
	}
	if len(places) == 0 {
		return f, false
	}
	sort.SliceStable(places, func(i, j int) bool {
		a, b := places[i], places[j]
		if (len(a.sensitive) > 0) != (len(b.sensitive) > 0) {
			return len(a.sensitive) > 0
		}
		return a.role.Rank() > b.role.Rank()
	})
	f.add(ReasonDisabled)
	f.Resource, f.Sensitive = places[0].r, places[0].sensitive
	if len(f.Sensitive) > 0 {
		f.add(ReasonSensitive)
	}
	f.places = map[string]snapshot.Role{}
	for _, p := range places {
		f.places[p.r.ID] = p.role
	}
	for _, p := range places[1:] {
		f.More = append(f.More, p.r)
	}
	return f, true
}

// sensitive ger namnen som tyder på känsligt innehåll: resursen själv, det
// den ligger i, och det under den som ärver dess behörigheter. Bara
// SharePoint; i Azure säger namnet för lite.
func (rv *reviewer) sensitive(r *snapshot.Resource) []string {
	if r.Kind.Azure() {
		return nil
	}
	var out []string
	add := func(x *snapshot.Resource) {
		if sensitiveName(x.Name) && !contains(out, x.Name) {
			out = append(out, x.Name)
		}
	}
	var down func(x *snapshot.Resource)
	down = func(x *snapshot.Resource) {
		add(x)
		for _, c := range rv.children[x.ID] {
			if !c.UniquePermissions {
				down(c)
			}
		}
	}
	down(r)
	for p := r; p.Parent != ""; {
		p = rv.s.Resource(p.Parent)
		add(p)
	}
	return out
}

// Delar av namn, och hela ord, som tyder på känsligt innehåll. Korta ord
// jämförs hela, så att "HR" inte hittas i "Christina" och "lön" inte i "lönsam".
var (
	sensitiveParts = []string{
		"löne", "budget", "ekonomi", "bokslut", "avtal", "kontrakt", "styrelse", "kundregister",
		"lösenord", "personnummer", "personalakt", "medarbetarsamtal", "uppsägning", "sjukskriv", "sjukfrånvaro",
		"rehab", "läkarintyg", "sekretess", "hemlig", "konfidentiell",
		"confidential", "password", "payroll", "salary", "salaries", "finance", "contract",
	}
	sensitiveWords = map[string]bool{"lön": true, "löner": true, "loner": true, "lonelista": true, "hr": true}
	// Filer från Mac kan ha bokstaven och prickarna som två tecken.
	composed = strings.NewReplacer("a\u030a", "å", "a\u0308", "ä", "o\u0308", "ö")
)

func sensitiveName(name string) bool {
	n := composed.Replace(strings.ToLower(name))
	for _, p := range sensitiveParts {
		if strings.Contains(n, p) {
			return true
		}
	}
	for _, w := range strings.FieldsFunc(n, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if sensitiveWords[w] {
			return true
		}
	}
	return false
}
