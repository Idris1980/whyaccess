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
	key := f.Key()
	places := map[string]bool{}
	for _, r := range append([]*snapshot.Resource{f.Resource}, f.More...) {
		places[r.ID] = true
	}
	for _, n := range Review(now) {
		if n.Key() == key {
			return CheckLeft
		}
		// Samma behörighet på flera ställen är en enda punkt. Försvinner den
		// bara på ett av dem får punkten en ny nyckel.
		if f.Grant != nil && n.Grant != nil && places[n.Resource.ID] && n.Grant.Principal == f.Grant.Principal &&
			n.Grant.RoleName == f.Grant.RoleName && n.Grant.Eligible == f.Grant.Eligible {
			return CheckLeft
		}
	}
	for id := range places {
		r := old.Resource(id)
		for r.Parent != "" {
			r = old.Resource(r.Parent)
		}
		if now.Resource(r.ID) == nil || Incomplete(now, r.ID) && !Incomplete(old, r.ID) {
			return CheckUnknown
		}
	}
	return CheckGone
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
