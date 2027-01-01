package engine

import (
	"strings"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// CheckResult är vad som hände med en åtkomst sedan förra inläsningen.
type CheckResult string

const (
	// CheckGone: åtkomsten är inte längre värd en titt.
	CheckGone CheckResult = "gone"
	// CheckLeft: åtkomsten finns kvar, helt eller på något av ställena.
	CheckLeft CheckResult = "left"
	// CheckUnknown: platsen gick inte att läsa lika bra som förut. Att
	// åtkomsten inte syns säger då ingenting.
	CheckUnknown CheckResult = "unknown"
)

// Check letar efter f, som hittades i old, i den nyare ögonblicksbilden.
func Check(old, now *snapshot.Snapshot, f *Finding) CheckResult {
	return check(old, now, f, Review(now))
}

func check(old, now *snapshot.Snapshot, f *Finding, left []Finding) CheckResult {
	key := f.Key()
	places := f.at()
	for i := range left {
		n := &left[i]
		if n.Key() == key {
			return CheckLeft
		}
		// Samma behörighet på flera ställen är en enda punkt. Försvinner den
		// bara på ett av dem får punkten en ny nyckel.
		if f.Grant != nil && n.Grant != nil && places[n.Resource.ID] && sameGrant(f.Grant, n.Grant) {
			return CheckLeft
		}
	}
	for id := range places {
		if !sameReach(old, now, id) {
			return CheckUnknown
		}
	}
	return CheckGone
}

func (f *Finding) at() map[string]bool {
	out := map[string]bool{f.Resource.ID: true}
	for _, r := range f.More {
		out[r.ID] = true
	}
	return out
}

func sameGrant(a, b *snapshot.Grant) bool {
	return a.Principal == b.Principal && a.RoleName == b.RoleName && a.Eligible == b.Eligible
}

// sameReach säger om webbplatsen som id ligger på är läst lika bra i now som i old.
func sameReach(old, now *snapshot.Snapshot, id string) bool {
	r := old.Resource(id)
	for r.Parent != "" {
		r = old.Resource(r.Parent)
	}
	return now.Resource(r.ID) != nil && (!Incomplete(now, r.ID) || Incomplete(old, r.ID))
}

// Closed är en åtkomst som inte längre är värd en titt. Removed är att den är
// borta; annars finns den kvar men har ändrats.
type Closed struct {
	Finding *Finding
	Removed bool
}

// Gone listar det som var värt en titt i old men inte i now. Det som inte gick
// att läsa lika bra som förut är inte med.
func Gone(old, now *snapshot.Snapshot) []Closed {
	var out []Closed
	left, before := Review(now), Review(old)
	for i := range before {
		if f := &before[i]; check(old, now, f, left) == CheckGone {
			out = append(out, Closed{f, removed(now, f)})
		}
	}
	return out
}

// removed säger om själva åtkomsten är borta. En punkt kan också försvinna för
// att något annat ändrats, t.ex. att ett avstängt konto slagits på igen.
func removed(now *snapshot.Snapshot, f *Finding) bool {
	switch {
	case f.Link != nil:
		for i := range now.Links {
			if now.Links[i].ID == f.Link.ID {
				return false
			}
		}
	case f.Grant != nil:
		for id := range f.at() {
			if r := now.Resource(id); r != nil {
				for i := range r.Grants {
					if sameGrant(&r.Grants[i], f.Grant) {
						return false
					}
				}
			}
		}
	case f.Disabled != nil:
		u := now.User(f.Disabled.ID)
		return u == nil || u.Disabled
	}
	return true
}

// Lost ger de aktiva konton som kom in på resursen i old men inte i now.
func Lost(old, now *snapshot.Snapshot, resource string) []*snapshot.User {
	if old.Resource(resource) == nil || !sameReach(old, now, resource) {
		return nil
	}
	before, err := Who(old, resource)
	if err != nil {
		return nil
	}
	in := map[string]bool{}
	if now.Resource(resource) != nil {
		after, err := Who(now, resource)
		if err != nil {
			return nil
		}
		for _, a := range after {
			in[a.User.ID] = true
		}
	}
	var out []*snapshot.User
	for _, a := range before {
		if !a.User.Disabled && !in[a.User.ID] {
			out = append(out, a.User)
		}
	}
	return out
}

// Incomplete säger om webbplatsen inte är (helt) läst.
func Incomplete(s *snapshot.Snapshot, site string) bool {
	for _, k := range s.Skipped {
		if k.Site != "" && strings.EqualFold(strings.TrimRight(k.Site, "/"), site) {
			return true
		}
	}
	return false
}
