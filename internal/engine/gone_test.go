package engine

import "testing"

// Att en punkt försvinner ur listan betyder inte alltid att åtkomsten är borta.
func TestGone(t *testing.T) {
	const a = `{"tenant":"X","takenAt":"2026-11-22T10:00:00Z",
	"users":[{"id":"m","name":"M","upn":"m","disabled":true},{"id":"a","name":"A","upn":"a"},{"id":"x","name":"X","upn":"x","guest":true}],
	"groups":[{"id":"g","name":"G","kind":"m365","members":["a","m","x"]}],
	"resources":[{"id":"s","name":"S","kind":"site","grants":[{"principal":"g","role":"edit"}]}],
	"links":[{"id":"l","resource":"s","scope":"anyone","role":"read"}]}`
	count := func(now string) (gone, removed int) {
		for _, c := range Gone(parse(t, a), parse(t, now)) {
			gone++
			if c.Removed {
				removed++
			}
		}
		return
	}
	// Kontot slogs på, gästen togs ur gruppen och länken gäller nu bara en person.
	changed := `{"tenant":"X","takenAt":"2026-11-22T10:00:00Z",
	"users":[{"id":"m","name":"M","upn":"m"},{"id":"a","name":"A","upn":"a"},{"id":"x","name":"X","upn":"x","guest":true}],
	"groups":[{"id":"g","name":"G","kind":"m365","members":["a","m"]}],
	"resources":[{"id":"s","name":"S","kind":"site","grants":[{"principal":"g","role":"edit"}]}],
	"links":[{"id":"l","resource":"s","scope":"users","role":"read","recipients":["a"]}]}`
	if g, r := count(changed); g != 3 || r != 0 {
		t.Errorf("ändrat: %d borta ur listan, %d borttagna", g, r)
	}
	gone := `{"tenant":"X","takenAt":"2026-11-22T10:00:00Z","users":[{"id":"a","name":"A","upn":"a"}],"groups":[],
	"resources":[{"id":"s","name":"S","kind":"site"}],"links":[]}`
	if g, r := count(gone); g != 3 || r != 3 {
		t.Errorf("borttaget: %d borta ur listan, %d borttagna", g, r)
	}
	if g, _ := count(`{"tenant":"X","takenAt":"2026-11-22T10:00:00Z","users":[],"groups":[],"resources":[],"links":[]}`); g != 0 {
		t.Errorf("oläst webbplats: %d borta", g)
	}
}
