package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// DecisionAge är hur länge ett beslut gäller. Sedan ställs frågan igen.
const DecisionAge = 365 * 24 * time.Hour

// Decision är ett beslut om att en åtkomst är meningen.
type Decision struct {
	Key string `json:"key"`
	// Facets är det som var sant när beslutet togs. Tillkommer något gäller
	// beslutet inte längre; försvinner något gör det ingenting.
	Facets []string  `json:"facets"`
	Title  string    `json:"title"`
	Note   string    `json:"note"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
}

// DecisionState är om ett beslut fortfarande gäller.
type DecisionState int

const (
	DecisionNone DecisionState = iota
	DecisionValid
	// DecisionOutgrown: åtkomsten ger mer, eller till fler, än när beslutet togs.
	DecisionOutgrown
	// DecisionOld: beslutet är äldre än DecisionAge.
	DecisionOld
)

// Judge letar upp beslutet om f och säger om det fortfarande gäller.
func Judge(f *Finding, ds []Decision, now time.Time) (*Decision, DecisionState) {
	key := f.Key()
	for i := range ds {
		d := &ds[i]
		if d.Key != key {
			continue
		}
		known := map[string]bool{}
		for _, x := range d.Facets {
			known[x] = true
		}
		for _, x := range f.Facets() {
			if !known[x] {
				return d, DecisionOutgrown
			}
		}
		if now.Sub(d.At) > DecisionAge {
			return d, DecisionOld
		}
		return d, DecisionValid
	}
	return nil, DecisionNone
}

// Key känner igen samma åtkomst nästa gång organisationen läses.
func (f *Finding) Key() string {
	switch {
	case f.Link != nil:
		return "link|" + f.Link.ID
	case f.Grant != nil:
		return fmt.Sprintf("grant|%s|%s|%s|%t", f.Grant.Principal, f.Resource.ID, f.Grant.RoleName, f.Grant.Eligible)
	case f.Disabled != nil:
		return "disabled|" + f.Disabled.ID
	}
	return ""
}

// Facets är allt som skulle göra åtkomsten större om det tillkom: starkare
// roll, fler ställen, fler gäster, känsligare innehåll eller nya anledningar.
func (f *Finding) Facets() []string {
	var out []string
	// En starkare roll innehåller de svagare, så att en sänkning inte frågar igen.
	role := func(prefix string, r snapshot.Role) {
		for _, x := range []snapshot.Role{snapshot.RoleRead, snapshot.RoleEdit, snapshot.RoleFull} {
			if x.Rank() <= r.Rank() {
				out = append(out, prefix+string(x))
			}
		}
	}
	for _, k := range f.Reasons {
		out = append(out, "reason|"+reasonNames[k])
	}
	for _, g := range f.Guests {
		out = append(out, "guest|"+g.ID)
	}
	for _, n := range f.Sensitive {
		out = append(out, "sensitive|"+strings.ToLower(n))
	}
	switch {
	case f.Link != nil:
		role("role|", f.Link.Role)
		out = append(out, "scope|"+string(f.Link.Scope))
		for _, r := range f.Link.Recipients {
			out = append(out, "recipient|"+r)
		}
	case f.Grant != nil:
		role("role|", f.Grant.Role)
	}
	if f.Disabled == nil {
		for _, r := range append([]*snapshot.Resource{f.Resource}, f.More...) {
			out = append(out, "place|"+r.ID)
		}
	}
	for id, r := range f.places {
		role("place|"+id+"|", r)
	}
	return out
}

// Namnen sparas på disk, så de får inte ändras.
var reasonNames = map[ReasonKind]string{
	ReasonAnyoneLink: "anyone-link", ReasonOrgLink: "org-link", ReasonGuest: "guest", ReasonBroad: "broad",
	ReasonStanding: "standing", ReasonOld: "old", ReasonDisabled: "disabled", ReasonSensitive: "sensitive", ReasonNoExpiry: "no-expiry",
}
