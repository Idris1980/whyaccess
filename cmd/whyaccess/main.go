package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/internal/sv"
)

// version sätts när releasen byggs (-ldflags "-X main.version=v0.1.0").
var version = "utvecklingsversion"

// defaultClient är den gemensamma appregistreringen som releaserna byggs
// med (-ldflags "-X main.defaultClient=…"). Den står inte i koden; den som
// bygger själv anger sin egen app med -client.
var defaultClient = ""

func usage(w io.Writer) {
	fmt.Fprint(w, `whyaccess – förklarar varför en person kommer åt en fil, mapp, webbplats eller Azure-resurs.

Användning:
  whyaccess                (samma som start)
  whyaccess start   [-tenant DOMÄN] [-client APP-ID] [-azure] [-device]
  whyaccess collect [-tenant TENANT-ID] [-client APP-ID] [-out FIL] [-site URL] [-no-sharepoint] [-rest]
                    [-azure] [-subscription ID] [-audit] [-device]
  whyaccess explain -snapshot FIL -user VEM -resource VAD
  whyaccess who     -snapshot FIL -resource VAD
  whyaccess review  -snapshot FIL [-top ANTAL]
  whyaccess serve   -snapshot FIL

start    öppnar programmet i ett eget fönster, samma sak som att dubbelklicka
         på filen. Där loggar man in, väljer webbplatser och ser resultatet.
  -tenant    organisationen som föreslås (sparas till nästa gång)
  -client    program-id för en egen appregistrering (sparas)
  -device    logga in med kod, om webbläsaren inte kan öppnas härifrån

collect  läser (ändrar aldrig) användare, grupper och SharePoint från
         Microsoft 365, och om man vill rollerna i Azure, och sparar en
         ögonblicksbild.
  -tenant    domän eller katalog-id; behövs inte med en färdig release,
             då loggar man in i den organisation kontot hör till
  -client    program-id för en egen appregistrering (standard: den
             gemensamma appen i en färdig release)
  -out       fil att spara i (standard snapshot.json)
  -site      läs bara den här webbplatsen (kan anges flera gånger);
             utan -site läses alla webbplatser kontot ser
  -no-sharepoint  hoppa över SharePoint
  -rest      läs SharePoint-behörigheterna på det gamla sättet (kräver
             AllSites.FullControl); standard är Graph med läsbehörighet
  -azure     läs även hanteringsgrupper, prenumerationer, resursgrupper,
             resurser och rolltilldelningar i Azure (även PIM)
  -subscription  läs bara den här prenumerationen, id eller namn (kan
             anges flera gånger; betyder -azure)
  -audit     läs även granskningsloggarna: vem som delade filer och när
             (Purview, 180 dagar), vem som lade till medlemmar i grupper
             (Entra, 7–30 dagar) och vem som gav roller i Azure (90 dagar).
             OBS: startar en sökning i Purview, det enda som inte är en
             ren läsning. Sökningen ändrar inget men syns i Purview.
  -audit-wait   hur länge sökningen får ta (standard 20m)
  -audit-query  hämta en sökning som redan är startad i stället för en ny
  -device    logga in med kod i stället för att öppna webbläsaren

who      listar alla som kommer åt något, och hur.

review   listar åtkomsterna som är värda att titta på först: länkar för vem
         som helst, gäster, stora grupper, gamla delningar och avstängda
         konton. Säger också vem man kan fråga.
  -top       hur många som visas (standard 10, 0 visar alla)

serve    öppnar en webbsida på den här datorn där man väljer person och
         resurs och ser vägarna. Inget skickas någonstans.

explain  förklarar varför någon kommer åt något.
  -snapshot  ögonblicksbild av miljön (JSON)
  -user      id, e-postadress eller del av namnet
  -resource  id eller del av namnet

Exempel:
  whyaccess explain -snapshot testdata/exempelbolaget.json -user erik -resource budget
`)
}

func main() {
	if len(os.Args) < 2 {
		os.Exit(runApp(nil, true))
	}
	switch os.Args[1] {
	case "start":
		os.Exit(runApp(os.Args[2:], false))
	case "explain":
		os.Exit(runExplain(os.Args[2:]))
	case "collect":
		os.Exit(runCollect(os.Args[2:]))
	case "who":
		os.Exit(runWho(os.Args[2:]))
	case "review":
		os.Exit(runReview(os.Args[2:]))
	case "serve":
		os.Exit(runServe(os.Args[2:]))
	case "help", "-h", "--help":
		usage(os.Stdout)
	case "version", "-version", "--version":
		fmt.Println("whyaccess", version)
	default:
		fmt.Fprintf(os.Stderr, "okänt kommando %q\n\n", os.Args[1])
		usage(os.Stderr)
		os.Exit(2)
	}
}

func runExplain(args []string) int {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	snapPath := fs.String("snapshot", "", "ögonblicksbild (JSON)")
	userQ := fs.String("user", "", "vem")
	resQ := fs.String("resource", "", "vad")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *snapPath == "" || *userQ == "" || *resQ == "" {
		usage(os.Stderr)
		return 2
	}
	s, err := snapshot.Load(*snapPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	u := findUser(s, *userQ)
	t := findResource(s, *resQ)
	if u == nil || t == nil {
		return 1
	}
	r, err := engine.Explain(s, u.ID, t.ID)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := sv.Explain(os.Stdout, s, r); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runWho(args []string) int {
	fs := flag.NewFlagSet("who", flag.ContinueOnError)
	snapPath := fs.String("snapshot", "", "ögonblicksbild (JSON)")
	resQ := fs.String("resource", "", "vad")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *snapPath == "" || *resQ == "" {
		usage(os.Stderr)
		return 2
	}
	s, err := snapshot.Load(*snapPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	t := findResource(s, *resQ)
	if t == nil {
		return 1
	}
	all, err := engine.Who(s, t.ID)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := sv.Who(os.Stdout, s, t, all); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runReview(args []string) int {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	snapPath := fs.String("snapshot", "", "ögonblicksbild (JSON)")
	top := fs.Int("top", 10, "hur många som visas (0 = alla)")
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
	if err := sv.Review(os.Stdout, s, engine.Review(s), *top); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// findUser letar upp exakt en användare, eller skriver vad som gick fel.
func findUser(s *snapshot.Snapshot, q string) *snapshot.User {
	users := s.FindUser(q)
	switch len(users) {
	case 0:
		fmt.Fprintf(os.Stderr, "hittar ingen användare som matchar %q\n", q)
		return nil
	case 1:
		return users[0]
	}
	fmt.Fprintf(os.Stderr, "%q matchar flera användare – var mer exakt:\n", q)
	for _, u := range users {
		fmt.Fprintf(os.Stderr, "  %s  (%s)\n", u.Name, u.UPN)
	}
	return nil
}

// findResource letar upp exakt en resurs, eller skriver vad som gick fel.
func findResource(s *snapshot.Snapshot, q string) *snapshot.Resource {
	resources := s.FindResource(q)
	switch len(resources) {
	case 0:
		fmt.Fprintf(os.Stderr, "hittar ingen resurs som matchar %q\n", q)
		return nil
	case 1:
		return resources[0]
	}
	fmt.Fprintf(os.Stderr, "%q matchar flera resurser – var mer exakt:\n", q)
	for _, r := range resources {
		fmt.Fprintf(os.Stderr, "  %s  (%s)\n", r.ID, r.Name)
	}
	return nil
}
