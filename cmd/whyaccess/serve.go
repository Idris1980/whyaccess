package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"time"

	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/internal/web"
)

func runServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	snapPath := fs.String("snapshot", "", "ögonblicksbild (JSON)")
	port := fs.Int("port", 0, "port (standard: valfri ledig)")
	noOpen := fs.Bool("no-open", false, "öppna inte webbläsaren")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *snapPath == "" {
		usage(os.Stderr)
		return 2
	}
	s, err := snapshot.Load(*snapPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return serveSource(web.Fixed(s), *port, !*noOpen)
}

// serveSource visar webbsidan tills Ctrl+C.
func serveSource(src web.Source, port int, open bool) int {
	// Bara den här datorn: lyssna på 127.0.0.1, aldrig på nätverket.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	// Adressen innehåller en hemlig nyckel; utan den kommer man inte åt sidan.
	token, err := web.NewToken()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	url := "http://" + ln.Addr().String() + "/?t=" + token
	srv := &http.Server{
		Handler:           web.Handler(src, web.AllowedHosts(ln.Addr()), token),
		ReadHeaderTimeout: 10 * time.Second,
	}

	fmt.Fprintf(os.Stderr, "Webbsidan finns på %s\n", url)
	fmt.Fprintln(os.Stderr, "Webbsidan fungerar så länge det här fönstret är öppet, och den nås bara från den här datorn.")
	if src.Open != nil {
		fmt.Fprintln(os.Stderr, "Stäng fönstret när du är klar – då försvinner allt som lästs.")
	} else {
		fmt.Fprintln(os.Stderr, "Stäng fönstret (eller tryck Ctrl+C) när du är klar.")
	}
	if open {
		openBrowser(url)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(shut)
	}()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
