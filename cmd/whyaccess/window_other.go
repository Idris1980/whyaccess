//go:build !windows

package main

import "runtime"

func browsers() []string {
	if runtime.GOOS == "darwin" {
		return []string{
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		}
	}
	return []string{"/usr/bin/microsoft-edge", "/usr/bin/google-chrome", "/usr/bin/chromium"}
}

func hideConsole() {}

func showError(string) {}
