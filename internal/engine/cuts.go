package engine

import "github.com/Idris1980/whyaccess/internal/snapshot"

type CutKind int

const (
	// CutMembership: ta ut Member ur Group.
	CutMembership CutKind = iota
	// CutGrant: ta bort behörigheten för Principal på Resource.
	CutGrant
	// CutRecipient: ta bort Member från länkens mottagare.
	CutRecipient
	// CutLink: ta bort hela länken.
	CutLink
)

// Blocker säger varför en ändring inte kan göras direkt där den syns.
type Blocker int

const (
	NotBlocked Blocker = iota
	BlockedDynamic
	BlockedSynced
)

// Cut är ett sätt att stänga en väg.
type Cut struct {
	Kind      CutKind
	Member    string
	Group     string
	Principal string
	Role      snapshot.Role
	Resource  *snapshot.Resource
	Link      *snapshot.Link
	// Affected är hur många användare som förlorar den här vägen;
	// -1 betyder okänt (alla som har länken).
	Affected int
	Blocker  Blocker
	// AlsoOn är satt när samma behörighet finns där arvet bröts; att ta bort
	// den bara här rättar bara den här resursen.
	AlsoOn *snapshot.Resource
	// RoleName, Eligible och InheritedFrom beskriver rollen i Azure.
	RoleName      string
	Eligible      bool
	InheritedFrom string
}

// Cuts listar ställena där vägen kan klippas, i samma ordning som vägen går:
// närmast användaren först.
func Cuts(s *snapshot.Snapshot, u *snapshot.User, p Path) []Cut {
	if p.NeedsLink {
		return []Cut{{Kind: CutLink, Link: p.Link, Affected: -1}}
	}
	var out []Cut
	member := u.ID
	for _, g := range p.Chain {
		if !snapshot.IsSpecial(g) {
			c := Cut{Kind: CutMembership, Member: member, Group: g, Affected: len(s.UsersUnder(member))}
			if grp := s.Group(g); grp != nil {
				switch {
				case grp.Dynamic:
					c.Blocker = BlockedDynamic
				case grp.OnPremSynced:
					c.Blocker = BlockedSynced
				}
			}
			out = append(out, c)
		}
		member = g
	}
	if p.Link != nil {
		all := map[string]bool{}
		for _, rec := range p.Link.Recipients {
			for _, id := range s.UsersUnder(rec) {
				all[id] = true
			}
		}
		if len(p.Link.Recipients) > 1 {
			out = append(out, Cut{Kind: CutRecipient, Member: p.Principal, Link: p.Link, Affected: len(s.UsersUnder(p.Principal))})
		}
		return append(out, Cut{Kind: CutLink, Link: p.Link, Affected: len(all)})
	}
	return append(out, Cut{
		Kind: CutGrant, Principal: p.Principal, Role: p.Role, Resource: p.GrantOn,
		Affected: len(s.UsersUnder(p.Principal)), AlsoOn: p.CopiedFrom,
		RoleName: p.RoleName, Eligible: p.Eligible, InheritedFrom: p.InheritedFrom,
	})
}

// Key identifierar en ändring, så att samma ändring känns igen i flera vägar.
func (c Cut) Key() string {
	switch c.Kind {
	case CutMembership:
		return "m|" + c.Member + "|" + c.Group
	case CutGrant:
		k := "g|" + c.Principal + "|" + c.Resource.ID
		if c.RoleName != "" || c.Eligible || c.InheritedFrom != "" {
			// I Azure kan samma huvudman ha flera roller på samma ställe.
			k += "|" + c.RoleName + "|" + c.InheritedFrom
			if c.Eligible {
				k += "|pim"
			}
		}
		return k
	case CutRecipient:
		return "r|" + c.Member + "|" + c.Link.ID
	}
	return "l|" + c.Link.ID
}

// Plan beskriver hur ändringar stänger flera vägar på en gång.
type Plan struct {
	// Cuts är ändringarna per väg, i samma ordning som vägarna.
	Cuts [][]Cut
	// Closes säger vilka vägar (index) varje ändring stänger.
	Closes map[string][]int
	// Minimal är ett litet antal ändringar som tillsammans stänger alla vägar.
	Minimal []Cut
}

// PlanCuts räknar ut ändringarna för alla vägar och vilka som delas.
func PlanCuts(s *snapshot.Snapshot, u *snapshot.User, paths []Path) Plan {
	pl := Plan{Closes: map[string][]int{}}
	unique := map[string]Cut{}
	var order []string
	for i, p := range paths {
		cs := Cuts(s, u, p)
		pl.Cuts = append(pl.Cuts, cs)
		for _, c := range cs {
			k := c.Key()
			if _, seen := unique[k]; !seen {
				unique[k] = c
				order = append(order, k)
			}
			if l := pl.Closes[k]; len(l) == 0 || l[len(l)-1] != i {
				pl.Closes[k] = append(l, i)
			}
		}
	}

	// Girigt val: ta den ändring som stänger flest öppna vägar; vid lika,
	// en som går att göra direkt och som påverkar färst personer.
	open := map[int]bool{}
	for i := range paths {
		open[i] = true
	}
	better := func(a, b Cut, na, nb int) bool {
		if na != nb {
			return na > nb
		}
		if (a.Blocker == NotBlocked) != (b.Blocker == NotBlocked) {
			return a.Blocker == NotBlocked
		}
		return a.Affected >= 0 && (b.Affected < 0 || a.Affected < b.Affected)
	}
	for len(open) > 0 {
		var best Cut
		bestN := 0
		for _, k := range order {
			n := 0
			for _, i := range pl.Closes[k] {
				if open[i] {
					n++
				}
			}
			if n > 0 && (bestN == 0 || better(unique[k], best, n, bestN)) {
				best, bestN = unique[k], n
			}
		}
		if bestN == 0 {
			break
		}
		pl.Minimal = append(pl.Minimal, best)
		for _, i := range pl.Closes[best.Key()] {
			delete(open, i)
		}
	}
	return pl
}
