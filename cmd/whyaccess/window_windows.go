package main

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

func browsers() []string {
	var out []string
	for _, app := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
		for _, dir := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			if d := os.Getenv(dir); d != "" {
				out = append(out, filepath.Join(d, app))
			}
		}
	}
	return out
}

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
)

// hideConsole stänger det svarta fönstret som Windows öppnar vid dubbelklick.
// Nyare Windows 11 öppnar det aldrig, se winres/app.manifest. Startades
// programmet från en terminal delas fönstret med den och får vara kvar.
func hideConsole() {
	var ids [2]uint32
	n, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	if n == 1 {
		kernel32.NewProc("FreeConsole").Call()
	}
}

func showError(msg string) {
	text, err := syscall.UTF16PtrFromString(msg)
	if err != nil {
		return
	}
	title, _ := syscall.UTF16PtrFromString("whyaccess")
	const iconError = 0x10
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), iconError)
}
