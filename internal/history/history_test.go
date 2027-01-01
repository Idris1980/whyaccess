package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppendAndLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "under", "historik.jsonl")
	if es, n, err := Load(p); len(es) != 0 || n != 0 || err != nil {
		t.Fatal(es, n, err)
	}
	e := Entry{At: time.Now().UTC(), Kind: Accepted, Title: "å\när", Tenant: "X"}
	if err := Append(p, e); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(p)
	// En halv rad efter ett avbrott får inte förstöra nästa.
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"at":"2027`)
	f.Close()
	if err := Append(p, e, e); err != nil {
		t.Fatal(err)
	}
	es, damaged, err := Load(p)
	if len(es) != 3 || damaged != 1 || err != nil || es[2].Title != e.Title {
		t.Errorf("%d rader, %d skadade, %v", len(es), damaged, err)
	}
	if all, _ := os.ReadFile(p); !strings.HasPrefix(string(all), string(first)) {
		t.Error("det gamla skrevs om")
	}
}
