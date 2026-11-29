// Package engine räknar ut varför en användare kommer åt en resurs: alla vägar
// dit, och vad som stänger varje väg.
package engine

import (
	"fmt"
	"sort"
	"time"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// Path är en väg från användaren till resursen.
type Path struct {
	Role snapshot.Role
	// Chain är grupperna (eller de särskilda huvudmännen) från användaren och
	// utåt. Tom betyder att användaren själv står i behörigheten eller länken.
	Chain []string
	// Principal är den som behörigheten eller länken faktiskt gäller:
	// sista länken i Chain, eller användaren. Tom för länkar till alla.
	Principal string
	// GrantOn är resursen där behörigheten sitter (för vägar via behörighet).
	GrantOn *snapshot.Resource
	// GrantedBy är användaren som gav behörigheten, om det är känt.
	GrantedBy string
	// GrantedByName är den som gav behörigheten när det inte är en känd
	// användare, och GrantedAt när, om det står i granskningsloggen.
	GrantedByName string
	GrantedAt     *time.Time
	// CopiedFrom är satt när samma behörighet finns på stället som GrantOn
	// annars hade ärvt från, dvs. den kopierades när arvet bröts.
	CopiedFrom *snapshot.Resource
	// Link är delningslänken (för vägar via länk).
	Link *snapshot.Link
	// NeedsLink betyder att vägen bara fungerar om användaren har fått länken.
	NeedsLink bool
	// RoleName är rollens namn i Azure, t.ex. "Contributor".
	RoleName string
	// Eligible betyder att rollen måste slås på (PIM) innan vägen gäller.
	Eligible bool
	// InheritedFrom är hanteringsgruppen där rollen egentligen sitter, när
	// den inte kunde läsas in som egen resurs.
	InheritedFrom string
}

// Conditional säger om vägen bara gäller på ett villkor: att användaren har
// fått en länk eller slår på en roll.
func (p Path) Conditional() bool { return p.NeedsLink || p.Eligible }

type NoteKind int

const (
	// NoteDisabled: kontot är avstängt men åtkomsten finns kvar.
	NoteDisabled NoteKind = iota
	// NoteExpiredLink: en länk som hade gällt användaren har gått ut.
	NoteExpiredLink
	// NoteLinkBlocked: en länk högre upp når inte hit eftersom arvet är brutet.
	NoteLinkBlocked
)

type Note struct {
	Kind      NoteKind
	Link      *snapshot.Link
	BlockedBy *snapshot.Resource
}

type Result struct {
	User     *snapshot.User
	Resource *snapshot.Resource
	// Root är resursen där behörigheterna för Resource bestäms.
	Root  *snapshot.Resource
	Paths []Path
	Notes []Note
	// Diff jämför Root med stället den annars hade ärvt från. Nil om Root
	// inte har brutit något arv eller om det inte finns något att jämföra med.
	Diff *Diff
}

// Diff är skillnaden mellan en resurs med egna behörigheter och stället den
// annars hade ärvt från.
type Diff struct {
	From    *snapshot.Resource
	Added   []snapshot.Grant
	Removed []snapshot.Grant
	Changed []Change
	Copied  []snapshot.Grant
}

type Change struct {
	Principal string
	From, To  snapshot.Role
}

// Same säger om behörigheterna är exakt desamma som där arvet bröts.
func (d *Diff) Same() bool { return len(d.Added)+len(d.Removed)+len(d.Changed) == 0 }

// permissionRoot går uppåt till resursen där behörigheterna bestäms.
func permissionRoot(s *snapshot.Snapshot, r *snapshot.Resource) *snapshot.Resource {
	for !r.UniquePermissions && r.Parent != "" {
		r = s.Resource(r.Parent)
	}
	return r
}

// inheritDiff jämför en resurs med egna behörigheter med stället den annars
// hade ärvt från. Om det stället saknar behörigheter (t.ex. webbplatsen när
// den läses via Graph) finns inget att jämföra med.
func inheritDiff(s *snapshot.Snapshot, root *snapshot.Resource) *Diff {
	if !root.UniquePermissions || root.Parent == "" {
		return nil
	}
	from := permissionRoot(s, s.Resource(root.Parent))
	if len(from.Grants) == 0 {
		return nil
	}
	d := &Diff{From: from}
	before := map[string]snapshot.Role{}
	for _, g := range from.Grants {
		before[g.Principal] = g.Role
	}
	now := map[string]bool{}
	for _, g := range root.Grants {
		now[g.Principal] = true
		old, ok := before[g.Principal]
		switch {
		case !ok:
			d.Added = append(d.Added, g)
		case old != g.Role:
			d.Changed = append(d.Changed, Change{Principal: g.Principal, From: old, To: g.Role})
		default:
			d.Copied = append(d.Copied, g)
		}
	}
	for _, g := range from.Grants {
		if !now[g.Principal] {
			d.Removed = append(d.Removed, g)
		}
	}
	return d
}

// Firm är vägarna som fungerar utan villkor.
func (r *Result) Firm() []Path { return r.filter(false) }

// Conditional är vägarna som kräver att användaren har fått en länk eller
// slår på en roll (PIM).
func (r *Result) Conditional() []Path { return r.filter(true) }

func (r *Result) filter(cond bool) []Path {
	var out []Path
	for _, p := range r.Paths {
		if p.Conditional() == cond {
			out = append(out, p)
		}
	}
	return out
}

// Effective är den högsta behörigheten via fasta vägar ("" om ingen).
func (r *Result) Effective() snapshot.Role {
	var best snapshot.Role
	for _, p := range r.Firm() {
		if p.Role.Rank() > best.Rank() {
			best = p.Role
		}
	}
	return best
}

const (
	maxDepth           = 30
	maxChainsPerTarget = 25
)

// reach räknar ut alla sätt användaren når varje grupp eller särskild huvudman.
func reach(s *snapshot.Snapshot, u *snapshot.User) map[string][][]string {
	type item struct {
		id    string
		chain []string
	}
	out := map[string][][]string{u.ID: {nil}}
	queue := []item{{u.ID, nil}}
	start := []string{snapshot.Everyone}
	if !u.Guest {
		start = append(start, snapshot.EveryoneExceptExternal)
	}
	for _, sp := range start {
		c := []string{sp}
		out[sp] = [][]string{c}
		queue = append(queue, item{sp, c})
	}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		if len(it.chain) >= maxDepth {
			continue
		}
		for _, g := range s.MemberOf(it.id) {
			if g == u.ID || contains(it.chain, g) || len(out[g]) >= maxChainsPerTarget {
				continue
			}
			c := append(append([]string{}, it.chain...), g)
			out[g] = append(out[g], c)
			queue = append(queue, item{g, c})
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Explain tar fram alla vägar från användaren till resursen.
func Explain(s *snapshot.Snapshot, userID, resourceID string) (*Result, error) {
	u := s.User(userID)
	if u == nil {
		return nil, fmt.Errorf("okänd användare %q", userID)
	}
	target := s.Resource(resourceID)
	if target == nil {
		return nil, fmt.Errorf("okänd resurs %q", resourceID)
	}
	res := &Result{User: u, Resource: target}
	if u.Disabled {
		res.Notes = append(res.Notes, Note{Kind: NoteDisabled})
	}
	rch := reach(s, u)
	if target.Kind.Azure() {
		res.Root = target
		res.Paths = azurePaths(s, target, rch)
		sortPaths(res.Paths)
		return res, nil
	}

	// Gå uppåt tills vi hittar resursen där behörigheterna bestäms.
	root := target
	scope := []*snapshot.Resource{target}
	for !root.UniquePermissions && root.Parent != "" {
		root = s.Resource(root.Parent)
		scope = append(scope, root)
	}
	res.Root = root
	res.Diff = inheritDiff(s, root)
	copied := map[string]bool{}
	if res.Diff != nil {
		for _, g := range res.Diff.Copied {
			copied[g.Principal] = true
		}
	}

	for _, g := range root.Grants {
		for _, c := range rch[g.Principal] {
			p := Path{Role: g.Role, Chain: c, Principal: g.Principal, GrantOn: root, GrantedBy: g.GrantedBy, GrantedByName: g.GrantedByName, GrantedAt: g.GrantedAt}
			if copied[g.Principal] {
				p.CopiedFrom = res.Diff.From
			}
			res.Paths = append(res.Paths, p)
		}
	}
	for _, r := range scope {
		for _, l := range s.LinksOn(r.ID) {
			if !applies(l, u, rch) {
				continue
			}
			if l.ExpiredAt(s.TakenAt) {
				res.Notes = append(res.Notes, Note{Kind: NoteExpiredLink, Link: l})
				continue
			}
			res.Paths = append(res.Paths, linkPaths(l, rch)...)
		}
	}
	// Länkar ovanför den brutna ärvningen når inte hit. Det är bara värt att
	// berätta om när användaren saknar fast åtkomst ("varför kommer jag inte åt?").
	hasFirm := false
	for _, p := range res.Paths {
		hasFirm = hasFirm || !p.NeedsLink
	}
	for a := root; !hasFirm && a.Parent != ""; {
		a = s.Resource(a.Parent)
		for _, l := range s.LinksOn(a.ID) {
			if applies(l, u, rch) && !l.ExpiredAt(s.TakenAt) {
				res.Notes = append(res.Notes, Note{Kind: NoteLinkBlocked, Link: l, BlockedBy: root})
			}
		}
	}

	sortPaths(res.Paths)
	return res, nil
}

// sortPaths: fasta vägar först, sedan högst behörighet, sedan kortast kedja.
func sortPaths(ps []Path) {
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := ps[i], ps[j]
		if a.Conditional() != b.Conditional() {
			return !a.Conditional()
		}
		if a.Role.Rank() != b.Role.Rank() {
			return a.Role.Rank() > b.Role.Rank()
		}
		return len(a.Chain) < len(b.Chain)
	})
}

// azurePaths: i Azure gäller alla roller från resursen själv och uppåt,
// eftersom roller alltid ärvs nedåt.
func azurePaths(s *snapshot.Snapshot, target *snapshot.Resource, rch map[string][][]string) []Path {
	var out []Path
	for r := target; r != nil; r = s.Resource(r.Parent) {
		for _, g := range r.Grants {
			for _, c := range rch[g.Principal] {
				out = append(out, Path{
					Role: g.Role, Chain: c, Principal: g.Principal, GrantOn: r, GrantedBy: g.GrantedBy, GrantedByName: g.GrantedByName, GrantedAt: g.GrantedAt,
					RoleName: g.RoleName, Eligible: g.Eligible, InheritedFrom: g.InheritedFrom,
				})
			}
		}
		if r.Parent == "" {
			break
		}
	}
	return out
}

func applies(l *snapshot.Link, u *snapshot.User, rch map[string][][]string) bool {
	switch l.Scope {
	case snapshot.ScopeAnyone:
		return true
	case snapshot.ScopeOrganization:
		return !u.Guest
	case snapshot.ScopeUsers:
		for _, rec := range l.Recipients {
			if len(rch[rec]) > 0 {
				return true
			}
		}
	}
	return false
}

func linkPaths(l *snapshot.Link, rch map[string][][]string) []Path {
	if l.Scope != snapshot.ScopeUsers {
		return []Path{{Role: l.Role, Link: l, NeedsLink: true}}
	}
	var out []Path
	for _, rec := range l.Recipients {
		for _, c := range rch[rec] {
			out = append(out, Path{Role: l.Role, Chain: c, Principal: rec, Link: l})
		}
	}
	return out
}
