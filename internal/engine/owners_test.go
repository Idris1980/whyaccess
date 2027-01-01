package engine

import "testing"

func TestOwners(t *testing.T) {
	s := parse(t, `{"tenant":"X","takenAt":"2026-11-22T10:00:00Z",
	"users":[{"id":"a","name":"A","upn":"a"},{"id":"b","name":"B","upn":"b"},{"id":"c","name":"C","upn":"c","disabled":true},{"id":"d","name":"D","upn":"d"}],
	"groups":[{"id":"g_o","name":"S (ägare)","kind":"m365","members":["a","c"]}],
	"resources":[
	 {"id":"s","name":"S","kind":"site"},
	 {"id":"s/l","name":"Dok","kind":"library","parent":"s","uniquePermissions":true,"grants":[{"principal":"g_o","role":"full"},{"principal":"b","role":"full"}]},
	 {"id":"s/l/f","name":"F","kind":"file","parent":"s/l","uniquePermissions":true,"grants":[{"principal":"d","role":"full"}]},
	 {"id":"t","name":"T","kind":"site","grants":[{"principal":"b","role":"full"}]},
	 {"id":"u","name":"U","kind":"site"}],
	"links":[]}`)
	for _, tt := range []struct {
		id, want string
		sure     bool
	}{{"s/l/f", "A", true}, {"t", "B", false}, {"u", "", false}} {
		owners, sure := Owners(s, s.Resource(tt.id))
		got := ""
		for _, u := range owners {
			got += u.Name
		}
		if got != tt.want || sure != tt.sure {
			t.Errorf("%s: %q %v", tt.id, got, sure)
		}
	}
}
