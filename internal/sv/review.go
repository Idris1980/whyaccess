package sv

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// ReviewItem är en åtkomst att titta på, i ord.
type ReviewItem struct {
	Level   string   `json:"level"` // high, medium eller low
	Title   string   `json:"title"`
	Where   string   `json:"where"` // var resursen ligger, t.ex. "Ekonomi › Dokument"
	Reasons []string `json:"reasons"`
	Ask     string   `json:"ask"`
	// Message är frågan färdig att skicka till den som vet.
	Message string `json:"message"`
	// Open är texten på knappen till stället där ändringen görs, om det är känt.
	Open     string `json:"open,omitempty"`
	Resource string `json:"resource"`
	User     string `json:"user,omitempty"` // satt när det gäller en enda person
	Key      string `json:"key"`
	// Decided är beslutet om att åtkomsten är meningen, i ord. Står den på en
	// punkt som ändå är med i listan gäller beslutet inte längre.
	Decided string `json:"decided,omitempty"`
}

// ReviewView är listan "Titta här först".
type ReviewView struct {
	Heading  string       `json:"heading"`
	Snapshot string       `json:"snapshot"`
	Summary  string       `json:"summary"`
	Items    []ReviewItem `json:"items"`
	// Accepted är åtkomsterna som någon har sagt är meningen.
	Accepted []ReviewItem `json:"accepted"`
	// CanDecide är om det går att spara beslut.
	CanDecide bool `json:"canDecide"`
	// Missing är det som inte är kontrollerat, t.ex. webbplatser kontot inte ser.
	Missing []string `json:"missing"`
	Notes   []string `json:"notes"`
}

var levelNames = map[string]string{"high": "först", "medium": "sedan", "low": "när du hinner"}

// BuildReview bygger listan, viktigast först. Det som enligt besluten är
// meningen hamnar för sig.
func BuildReview(s *snapshot.Snapshot, fs []engine.Finding, ds []engine.Decision) ReviewView {
	v := ReviewView{
		Heading:  "Titta här först",
		Snapshot: snapshotLine(s),
		Items:    []ReviewItem{},
		Accepted: []ReviewItem{},
		Missing:  missingLines(s),
		Notes: []string{
			"Listan visar vad som är värt en fråga, inte vad som är fel. Mycket kan vara helt i sin ordning.",
			"”Känsligt” gissas bara från namnen. Innehållet i filerna läses aldrig.",
			"Delningar till externa som inte finns som gäster i katalogen syns inte.",
			"Webbplatser som kontot inte ser och som saknar en Microsoft 365-grupp, t.ex. för privata kanaler, kan saknas utan att det syns här.",
		},
	}
	now := time.Now()
	for i := range fs {
		it := reviewItem(s, &fs[i])
		d, state := engine.Judge(&fs[i], ds, now)
		if d != nil {
			it.Decided = decided(d)
		}
		switch state {
		case engine.DecisionValid:
			v.Accepted = append(v.Accepted, it)
			continue
		case engine.DecisionOutgrown:
			it.Decided = "Den här var godkänd men har ändrats sedan dess. " + it.Decided
		case engine.DecisionOld:
			it.Decided = "Beslutet är mer än ett år gammalt. Gäller det fortfarande? " + it.Decided
		}
		v.Items = append(v.Items, it)
	}
	switch len(v.Items) {
	case 0:
		v.Summary = "Inget sticker ut i det som är inläst."
	case 1:
		v.Summary = "1 åtkomst är värd en titt."
	default:
		v.Summary = fmt.Sprintf("%d åtkomster är värda en titt, viktigast först.", len(v.Items))
	}
	return v
}

// decided är "Intranätet är till för alla. (Idris Altun 2027-01-01)".
func decided(d *engine.Decision) string {
	return fmt.Sprintf("”%s” (%s)", d.Note, strings.TrimSpace(d.By+" "+d.At.Local().Format(dateFmt)))
}

// Place är resursen i ord och var den ligger.
func Place(s *snapshot.Snapshot, r *snapshot.Resource) (title, in string) {
	return capitalize(res(r)), where(s, r)
}

// ReviewTitle är en åtkomst i en mening.
func ReviewTitle(s *snapshot.Snapshot, f *engine.Finding) string { return reviewItem(s, f).Title }

func reviewItem(s *snapshot.Snapshot, f *engine.Finding) ReviewItem {
	question := ""
	it := ReviewItem{Key: f.Key(), Open: openLabel(f, s), Level: "low", Resource: f.Resource.ID, Where: where(s, f.Resource)}
	switch {
	case f.Score >= engine.HighScore:
		it.Level = "high"
	case f.Score >= engine.MediumScore:
		it.Level = "medium"
	}
	r := res(f.Resource)
	switch {
	case f.Link != nil:
		can := linkCan(f.Link.Role) + " " + r
		switch f.Link.Scope {
		case snapshot.ScopeAnyone:
			it.Title = "Vem som helst som har länken kan " + can
		case snapshot.ScopeOrganization:
			it.Title = "Alla i organisationen som har länken kan " + can
		default:
			names := make([]string, 0, len(f.Link.Recipients))
			for _, id := range f.Link.Recipients {
				names = append(names, principal(s, id))
			}
			it.Title = capitalize(nameList(names)) + " kan " + can + " via en länk"
			if len(names) == 1 && s.User(f.Link.Recipients[0]) != nil {
				it.User = f.Link.Recipients[0]
			}
		}
		it.Ask = ask(s, f.Resource, giver(s, f.Link.CreatedBy, ""), r, "behövs länken fortfarande?")
		question = "Behövs länken fortfarande?"
	case f.Grant != nil:
		g := f.Grant
		verb := "har"
		if g.Eligible {
			verb = "kan slå på"
		}
		it.Title = fmt.Sprintf("%s %s %s på %s", capitalize(principal(s, g.Principal)), verb, right(g.Role, g.RoleName), place(f.Resource, g.InheritedFrom))
		if s.User(g.Principal) != nil {
			it.User = g.Principal
		}
		it.Ask = ask(s, f.Resource, giver(s, g.GrantedBy, ""), place(f.Resource, g.InheritedFrom), "behövs den här åtkomsten fortfarande?")
		question = "Behövs åtkomsten fortfarande?"
	case f.Disabled != nil:
		it.Title = fmt.Sprintf("%s har kvar åtkomst till %s", f.Disabled.Name, r)
		it.User = f.Disabled.ID
		it.Ask = fmt.Sprintf("Fråga IT: varför är kontot %s avstängt? Har personen slutat? Ta då bort det ur grupper och delningar. Är det en delad postlåda eller ett mötesrum ska kontot vara avstängt.", f.Disabled.Name)
		question = "Har personen slutat, eller är det en delad postlåda eller ett mötesrum? Kan åtkomsten tas bort?"
	}
	in := ""
	if it.Where != "" {
		in = " (finns i " + it.Where + ")"
	}
	it.Message = fmt.Sprintf("Hej! Jag går igenom vem som kommer åt vad hos oss och undrar över en sak:\n\n%s%s.\n\n%s", it.Title, in, question)
	for _, k := range f.Reasons {
		it.Reasons = append(it.Reasons, reasonText(f, k))
	}
	if n := len(f.More); n > 0 {
		names := make([]string, n)
		for i, m := range f.More {
			names[i] = q(m.Name)
			if site := top(s, m); site != m && site != top(s, f.Resource) {
				names[i] += " på " + site.Name
			}
		}
		it.Reasons = append(it.Reasons, "Gäller även "+nameList(names)+".")
	}
	return it
}

func reasonText(f *engine.Finding, k engine.ReasonKind) string {
	switch k {
	case engine.ReasonAnyoneLink:
		return "Ingen inloggning krävs. Länken kan skickas vidare."
	case engine.ReasonOrgLink:
		return "Länken kan skickas vidare till vem som helst på företaget."
	case engine.ReasonGuest:
		names := make([]string, len(f.Guests))
		for i, g := range f.Guests {
			names[i] = g.Name
		}
		if len(names) == 1 {
			return "Extern gäst som kommer åt: " + names[0] + "."
		}
		return fmt.Sprintf("%d externa gäster kommer åt: %s.", len(names), nameList(names))
	case engine.ReasonBroad:
		return fmt.Sprintf("Når %d av %d aktiva konton i organisationen.", f.Reached, f.Total)
	case engine.ReasonStanding:
		return "Rollen är alltid på, gäller allt under och kan ge andra åtkomst. Någon behöver ha den, men så få som möjligt."
	case engine.ReasonOld:
		return "Delningen är från" + when(f.Since) + ", alltså mer än ett år gammal."
	case engine.ReasonDisabled:
		return "Kontot är avstängt och kan inte logga in nu, men åtkomsten gäller direkt om det slås på igen."
	case engine.ReasonSensitive:
		names := make([]string, len(f.Sensitive))
		for i, n := range f.Sensitive {
			names[i] = q(n)
		}
		return "Namnet tyder på känsligt innehåll: " + nameList(names) + "."
	case engine.ReasonNoExpiry:
		return "Länken har inget slutdatum."
	}
	return ""
}

// missingLines säger vilka webbplatser som inte är kontrollerade och varför.
func missingLines(s *snapshot.Snapshot) []string {
	out := []string{}
	if s.Partial {
		out = append(out, "Bara utpekade webbplatser lästes in. Resten av organisationen är inte kontrollerad.")
	}
	for _, x := range []struct {
		reason snapshot.SkipReason
		text   string
	}{
		{snapshot.SkipNoAccess, "kontot kommer inte åt webbplatsen"},
		{snapshot.SkipDenied, "kontot får inte läsa behörigheterna där"},
		{snapshot.SkipLimited, "bara delvis läst. Kontot är inte ägare där, så behörigheter och länkar kan saknas"},
		{snapshot.SkipNoSite, "ingen webbplats hittades för gruppen. Den kan sakna webbplats eller vara dold för kontot"},
		{snapshot.SkipNotFound, "adressen hittades inte"},
		{snapshot.SkipError, "gick inte att läsa just nu"},
		{snapshot.SkipNotSelected, "valdes inte"},
	} {
		var names []string
		for _, k := range s.Skipped {
			if k.Reason == x.reason {
				names = append(names, k.Name)
			}
		}
		if len(names) > 0 {
			out = append(out, namesUpTo(names, 10)+": "+x.text+".")
		}
	}
	return out
}

func top(s *snapshot.Snapshot, r *snapshot.Resource) *snapshot.Resource {
	for r.Parent != "" {
		r = s.Resource(r.Parent)
	}
	return r
}

// ask säger vem man ska fråga: den som delade, om det är känt, annars de som
// äger webbplatsen.
func ask(s *snapshot.Snapshot, r *snapshot.Resource, by, what, question string) string {
	if by == "" {
		if owners, sure := engine.Owners(s, r); len(owners) > 0 {
			names := make([]string, len(owners))
			for i, u := range owners {
				names[i] = u.Name
			}
			list := names[0]
			if n := len(names); n > 1 {
				list = strings.Join(names[:n-1], ", ") + " eller " + names[n-1]
			}
			why := "som har full behörighet på "
			if sure {
				why = "som äger "
			}
			return "Fråga " + list + ", " + why + top(s, r).Name + ": " + question
		}
		return "Fråga den som ansvarar för " + what + ": " + question
	}
	return "Fråga " + by + ", som delade: " + question
}

func linkCan(r snapshot.Role) string {
	if r == snapshot.RoleRead {
		return "läsa"
	}
	return "ändra i"
}

// where är stället resursen ligger på, uppifrån och ner.
func where(s *snapshot.Snapshot, r *snapshot.Resource) string {
	var names []string
	for p := r; p.Parent != ""; {
		p = s.Resource(p.Parent)
		names = append([]string{p.Name}, names...)
	}
	return strings.Join(names, " › ")
}

// nameList är "A", "A och B" eller "A, B, C och 4 till".
func nameList(names []string) string { return namesUpTo(names, 3) }

func namesUpTo(names []string, max int) string {
	if n := len(names); n > max+1 {
		return strings.Join(names[:max], ", ") + fmt.Sprintf(" och %d till", n-max)
	}
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + " och " + names[n-1]
	}
	return strings.Join(names, "")
}

// Review skriver listan som text. top är hur många som visas; 0 är alla.
func Review(out io.Writer, s *snapshot.Snapshot, fs []engine.Finding, top int) error {
	v := BuildReview(s, fs, nil)
	w := &writer{w: out}
	w.line(0, "%s", v.Heading)
	w.line(0, "(%s)", v.Snapshot)
	w.line(0, "")
	w.line(0, "%s", v.Summary)
	items := v.Items
	if len(v.Missing) > 0 {
		w.line(0, "")
		w.line(1, "Det här är inte kontrollerat")
		for _, m := range v.Missing {
			w.line(2, "! %s", m)
		}
	}
	if top > 0 && len(items) > top {
		items = items[:top]
	}
	for i, it := range items {
		w.line(0, "")
		w.line(1, "%d. %s  [%s]", i+1, it.Title, levelNames[it.Level])
		if it.Where != "" {
			w.line(2, "Finns i: %s", it.Where)
		}
		for _, r := range it.Reasons {
			w.line(2, "• %s", r)
		}
		w.line(2, "→ %s", it.Ask)
	}
	if n := len(v.Items) - len(items); n > 0 {
		w.line(0, "")
		w.line(0, "… och %d till. Visa alla med -top 0.", n)
	}
	w.line(0, "")
	w.line(1, "Att tänka på")
	for _, n := range v.Notes {
		w.line(2, "• %s", n)
	}
	return w.err
}

// Missing säger vilka webbplatser som inte är kontrollerade och varför.
func Missing(s *snapshot.Snapshot) []string { return missingLines(s) }
