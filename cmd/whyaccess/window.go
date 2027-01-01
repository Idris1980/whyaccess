package main

import (
	"os"
	"os/exec"
)

// openWindow öppnar sidan i ett eget fönster utan flikar och adressfält. Det
// kan Edge och Chrome. Finns ingen av dem blir det en vanlig flik.
func openWindow(url string) {
	for _, exe := range browsers() {
		if _, err := os.Stat(exe); err != nil {
			continue
		}
		if exec.Command(exe, "--app="+url, "--window-size=1320,900").Start() == nil {
			return
		}
	}
	openBrowser(url)
}
