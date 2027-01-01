package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/Idris1980/whyaccess/internal/web"
)

// runApp är programmet med eget fönster. bare betyder att det startades utan
// argument, t.ex. med dubbelklick; då finns ingen som läser i en terminal.
func runApp(args []string, bare bool) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, err)
		if bare {
			showError(err.Error())
		}
		return 1
	}
	c := loadConfig()
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	fs.StringVar(&c.Tenant, "tenant", c.Tenant, "organisation som föreslås")
	fs.StringVar(&c.Client, "client", c.Client, "program-id för en egen appregistrering")
	device := fs.Bool("device", false, "logga in med kod")
	azure := fs.Bool("azure", false, "föreslå att läsa även rollerna i Azure")
	port := fs.Int("port", 0, "port (standard: valfri ledig)")
	noOpen := fs.Bool("no-open", false, "öppna inte fönstret, skriv bara adressen")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if bare {
		hideConsole()
	}

	// Bara den här datorn: lyssna på 127.0.0.1, aldrig på nätverket.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return fail(err)
	}
	token, err := web.NewToken()
	if err != nil {
		return fail(err)
	}
	_, p, _ := net.SplitHostPort(ln.Addr().String())
	s := newSession(c, *device, *azure, "http://localhost:"+p)
	srv := &http.Server{
		Handler:           web.Handler(web.Source{Get: s.get, Open: s.open, App: s, Decisions: s.decisions, History: s.history}, web.AllowedHosts(ln.Addr()), token),
		ReadHeaderTimeout: 10 * time.Second,
	}
	url := "http://" + ln.Addr().String() + "/?t=" + token

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		if *noOpen {
			<-ctx.Done()
		} else {
			s.waitClosed(ctx, 8*time.Second, 5*time.Minute)
		}
		s.Do("reset", nil) // avbryter det som pågår
		srv.Close()
	}()
	if *noOpen {
		fmt.Fprintln(os.Stderr, "Öppna", url)
	} else {
		fmt.Fprintln(os.Stderr, "whyaccess är öppet i ett eget fönster. Programmet avslutas när du stänger det.")
		openWindow(url)
	}
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		return fail(err)
	}
	return 0
}
