// Package history är loggen över vad som har hänt med åtkomsterna: vad som har
// godkänts och vad whyaccess har sett försvinna.
package history

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Kind är vad som hände.
type Kind string

const (
	// Removed: länken, behörigheten eller kontots egen väg in finns inte kvar.
	Removed Kind = "removed"
	// Changed: åtkomsten finns kvar i någon form men behöver ingen titt.
	Changed Kind = "changed"
	// Lost: personer kommer inte längre in på en plats.
	Lost Kind = "lost"
	// Accepted: någon sa att åtkomsten ska finnas.
	Accepted Kind = "accepted"
	// Undone: ett godkännande togs tillbaka.
	Undone Kind = "undone"
)

// Entry är en rad i loggen. By är den som använde whyaccess. Vem som gjorde
// själva ändringen hos Microsoft vet whyaccess inte.
type Entry struct {
	At     time.Time `json:"at"`
	Tenant string    `json:"tenant"`
	By     string    `json:"by,omitempty"`
	UPN    string    `json:"upn,omitempty"`
	Kind   Kind      `json:"kind"`
	Title  string    `json:"title"`
	Where  string    `json:"where,omitempty"`
	Note   string    `json:"note,omitempty"`
	People []string  `json:"people,omitempty"`
	Key    string    `json:"key,omitempty"`
}

// Append lägger till rader sist i filen. Det som redan står där ändras aldrig.
func Append(path string, es ...Entry) error {
	if len(es) == 0 {
		return nil
	}
	if path == "" {
		return errors.New("hittar ingen plats att spara historiken på")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	var b bytes.Buffer
	// Ett avbrott kan ha lämnat en halv rad. Börja då på en ny.
	if n, err := f.Seek(0, io.SeekEnd); err != nil {
		return err
	} else if n > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, n-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			b.WriteByte('\n')
		}
	}
	enc := json.NewEncoder(&b)
	for _, e := range es {
		if err := enc.Encode(e); err != nil {
			return err
		}
	}
	if _, err := f.Write(b.Bytes()); err != nil {
		return err
	}
	return f.Sync()
}

// Load läser loggen, äldst först. damaged är hur många rader som inte gick att
// läsa; resten visas ändå.
func Load(path string) (es []Entry, damaged int, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			var e Entry
			if json.Unmarshal(line, &e) != nil || e.At.IsZero() || e.Title == "" {
				damaged++
			} else {
				es = append(es, e)
			}
		}
		if err == io.EOF {
			return es, damaged, nil
		}
		if err != nil {
			return es, damaged, err
		}
	}
}
