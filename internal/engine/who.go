package engine

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// Access är en persons åtkomst till en resurs.
type Access struct {
	User   *snapshot.User
	Result *Result
}

// Who tar fram alla som kommer åt en resurs, fast eller med länk. Högst
// behörighet först, sedan de som bara kommer åt med länk, sedan namn.
func Who(s *snapshot.Snapshot, resourceID string) ([]Access, error) {
	if s.Resource(resourceID) == nil {
		return nil, fmt.Errorf("okänd resurs %q", resourceID)
	}
	var out []Access
	for i := range s.Users {
		u := &s.Users[i]
		r, err := Explain(s, u.ID, resourceID)
		if err != nil {
			return nil, err
		}
		if len(r.Paths) > 0 {
			out = append(out, Access{User: u, Result: r})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Result, out[j].Result
		if ra, rb := a.Effective().Rank(), b.Effective().Rank(); ra != rb {
			return ra > rb
		}
		return strings.ToLower(out[i].User.Name) < strings.ToLower(out[j].User.Name)
	})
	return out, nil
}

// Inheritance ger resursen där behörigheterna för r bestäms och, om arvet är
// brutet där, skillnaden mot stället den annars hade ärvt från.
func Inheritance(s *snapshot.Snapshot, r *snapshot.Resource) (*snapshot.Resource, *Diff) {
	if r.Kind.Azure() {
		// I Azure gäller roller från alla nivåer uppåt; inget ställe "bestämmer".
		return r, nil
	}
	root := permissionRoot(s, r)
	return root, inheritDiff(s, root)
}

// Owners är de man kan fråga om en resurs i SharePoint: ägarna till
// webbplatsens Microsoft 365-grupp (sure=true), annars de som har full
// behörighet där. Är de för många för att vara till hjälp blir listan tom.
func Owners(s *snapshot.Snapshot, r *snapshot.Resource) (owners []*snapshot.User, sure bool) {
	const max = 4
	if r.Kind.Azure() {
		return nil, false
	}
	// Det översta stället med egna behörigheter säger vem som äger webbplatsen.
	var at *snapshot.Resource
	for p := r; p != nil; p = s.Resource(p.Parent) {
		if len(p.Grants) > 0 {
			at = p
		}
		if p.Parent == "" {
			break
		}
	}
	if at == nil {
		return nil, false
	}
	pick := func(use func(principal string) bool) []*snapshot.User {
		var out []*snapshot.User
		seen := map[string]bool{}
		for _, g := range at.Grants {
			if g.Role != snapshot.RoleFull || snapshot.IsSpecial(g.Principal) || !use(g.Principal) {
				continue
			}
			for _, id := range s.UsersUnder(g.Principal) {
				if u := s.User(id); !seen[id] && !u.Guest && !u.Disabled {
					seen[id] = true
					out = append(out, u)
				}
			}
		}
		if len(out) > max {
			return nil
		}
		return out
	}
	if o := pick(func(p string) bool { return strings.HasSuffix(p, "_o") }); len(o) > 0 {
		return o, true
	}
	return pick(func(string) bool { return true }), false
}
