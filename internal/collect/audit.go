package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// AuditOptions styr läsningen av granskningsloggarna.
type AuditOptions struct {
	// SharePoint: sök i Purview efter delningar (kräver en sökning, POST).
	SharePoint bool
	// Wait är hur länge programmet väntar på att sökningen i Purview blir klar.
	Wait time.Duration
	// Query är id för en sökning som redan är startad; då startas ingen ny.
	Query string
}

// ErrAuditPending betyder att sökningen i Purview inte hann bli klar.
var ErrAuditPending = errors.New("sökningen i granskningsloggen är inte klar än")

// Audit läser vem som gjorde vad ur granskningsloggarna och fyller i det i
// ögonblicksbilden: vem som lade någon i en grupp (Entra) och vem som delade
// en fil eller mapp (Purview). Rolltilldelningar i Azure läses i Azure.
//
// Om sökningen i Purview inte hinner bli klar returneras ErrAuditPending och
// sökningens id, så att den kan hämtas senare med AuditOptions.Query.
func Audit(ctx context.Context, cred azcore.TokenCredential, s *snapshot.Snapshot, opts AuditOptions, log io.Writer) (string, error) {
	g := newGraph(cred)
	m := newMatcher(s)

	n, err := groupAudits(ctx, g, s, m)
	switch {
	case err != nil:
		fmt.Fprintf(log, "  Entra: grupploggen gick inte att läsa (%s)\n", short(err))
	default:
		fmt.Fprintf(log, "  Entra: %d tillägg i grupper hittades\n", n)
	}

	if !opts.SharePoint {
		return "", nil
	}
	id, records, err := sharingAudits(ctx, g, opts, log)
	if err != nil {
		return id, err
	}
	grants, links := applySharing(s, m, records)
	fmt.Fprintf(log, "  Purview: %d delningshändelser, %d behörigheter och %d länkar fick vem och när\n", len(records), grants, links)
	return id, nil
}

// matcher slår upp användare och resurser från namnen i loggarna.
type matcher struct {
	users     map[string]string // upn/e-post (gemener) → användarens id
	resources map[string]int    // id (gemener) → plats i s.Resources
}

func newMatcher(s *snapshot.Snapshot) *matcher {
	m := &matcher{users: map[string]string{}, resources: map[string]int{}}
	for _, u := range s.Users {
		upn := strings.ToLower(u.UPN)
		m.users[upn] = u.ID
		m.users[strings.ToLower(u.ID)] = u.ID
		if mail := guestMail(upn); mail != "" {
			m.users[mail] = u.ID
		}
	}
	for i, r := range s.Resources {
		m.resources[strings.ToLower(r.ID)] = i
	}
	return m
}

// guestMail gör om en gästs inloggningsnamn till e-postadressen, som är det
// loggen ofta använder: karin_firma.se#EXT#@x.onmicrosoft.com → karin@firma.se.
func guestMail(upn string) string {
	i := strings.Index(upn, "#ext#")
	if i < 0 {
		return ""
	}
	local := upn[:i]
	j := strings.LastIndex(local, "_")
	if j < 0 {
		return ""
	}
	return local[:j] + "@" + local[j+1:]
}

func (m *matcher) user(name string) string { return m.users[strings.ToLower(strings.TrimSpace(name))] }

func (m *matcher) resource(objectURL string) (int, bool) {
	u := objectURL
	if strings.Contains(u, "%") {
		if d, err := url.PathUnescape(u); err == nil {
			u = d
		}
	}
	i, ok := m.resources[strings.ToLower(strings.TrimRight(u, "/"))]
	return i, ok
}

// --- Entra: vem lade till medlemmen? ---

type dirAudit struct {
	ActivityDateTime time.Time `json:"activityDateTime"`
	InitiatedBy      struct {
		User *struct {
			ID                string `json:"id"`
			UserPrincipalName string `json:"userPrincipalName"`
		} `json:"user"`
		App *struct {
			DisplayName string `json:"displayName"`
		} `json:"app"`
	} `json:"initiatedBy"`
	TargetResources []struct {
		ID                 string `json:"id"`
		Type               string `json:"type"`
		ModifiedProperties []struct {
			DisplayName string `json:"displayName"`
			NewValue    string `json:"newValue"`
		} `json:"modifiedProperties"`
	} `json:"targetResources"`
}

func groupAudits(ctx context.Context, g *api, s *snapshot.Snapshot, m *matcher) (int, error) {
	filter := url.QueryEscape("activityDisplayName eq 'Add member to group' and result eq 'success'")
	list, err := getAll[dirAudit](ctx, g, graphBase+"/auditLogs/directoryAudits?$filter="+filter+"&$top=999")
	if err != nil {
		return 0, err
	}
	return applyGroupAudits(s, m, list), nil
}

// applyGroupAudits fyller i Group.MemberAdded. Den senaste händelsen gäller.
func applyGroupAudits(s *snapshot.Snapshot, m *matcher, list []dirAudit) int {
	sort.Slice(list, func(i, j int) bool { return list[i].ActivityDateTime.Before(list[j].ActivityDateTime) })
	groups := map[string]*snapshot.Group{}
	for i := range s.Groups {
		groups[strings.ToLower(s.Groups[i].ID)] = &s.Groups[i]
	}
	n := 0
	for _, a := range list {
		if len(a.TargetResources) == 0 {
			continue
		}
		member := a.TargetResources[0].ID
		var groupID string
		for _, t := range a.TargetResources {
			for _, p := range t.ModifiedProperties {
				if p.DisplayName == "Group.ObjectID" {
					groupID = strings.Trim(p.NewValue, `"`)
				}
			}
		}
		if groupID == "" && len(a.TargetResources) > 1 {
			groupID = a.TargetResources[1].ID
		}
		grp := groups[strings.ToLower(groupID)]
		if grp == nil {
			continue
		}
		if member = memberID(grp, member); member == "" {
			continue
		}
		e := snapshot.Event{At: a.ActivityDateTime.UTC()}
		switch {
		case a.InitiatedBy.User != nil && m.user(a.InitiatedBy.User.ID) != "":
			e.By = m.user(a.InitiatedBy.User.ID)
		case a.InitiatedBy.User != nil && isSyncAccount(a.InitiatedBy.User.UserPrincipalName),
			a.InitiatedBy.App != nil && isSyncAccount(a.InitiatedBy.App.DisplayName):
			e.ByName = "synken från lokala AD"
		case a.InitiatedBy.User != nil && a.InitiatedBy.User.UserPrincipalName != "":
			e.ByName = a.InitiatedBy.User.UserPrincipalName
		case a.InitiatedBy.App != nil && a.InitiatedBy.App.DisplayName != "":
			e.ByName = "programmet " + a.InitiatedBy.App.DisplayName
		}
		if grp.MemberAdded == nil {
			grp.MemberAdded = map[string]snapshot.Event{}
		}
		if _, seen := grp.MemberAdded[member]; !seen {
			n++
		}
		grp.MemberAdded[member] = e
	}
	return n
}

// memberID ger medlemmens id så som det står i gruppen, eller "" om den
// inte är medlem längre.
func memberID(g *snapshot.Group, id string) string {
	for _, m := range g.Members {
		if strings.EqualFold(m, id) {
			return m
		}
	}
	return ""
}

// isSyncAccount känner igen synken från lokala AD: kontot Sync_… (äldre
// Entra Connect) eller programmet ConnectSyncProvisioning_… (nyare).
func isSyncAccount(name string) bool {
	u := strings.ToLower(name)
	return strings.HasPrefix(u, "sync_") || strings.HasPrefix(u, "adtoaadsyncserviceaccount") ||
		strings.HasPrefix(u, "connectsyncprovisioning_")
}

// --- Purview: vem delade? ---

type auditQuery struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type auditRecord struct {
	CreatedDateTime   time.Time       `json:"createdDateTime"`
	Operation         string          `json:"operation"`
	UserPrincipalName string          `json:"userPrincipalName"`
	ObjectID          string          `json:"objectId"`
	AuditData         json.RawMessage `json:"auditData"`
}

// sharingData är delarna av en delningshändelse som behövs.
type sharingData struct {
	ObjectID              string `json:"ObjectId"`
	TargetUserOrGroupName string `json:"TargetUserOrGroupName"`
	UserID                string `json:"UserId"`
}

type sharingEvent struct {
	At        time.Time
	Operation string
	Actor     string // upn
	Object    string // adress
	Target    string // upn/e-post
}

// auditBases provas i tur och ordning: sökningen i granskningsloggen kan
// saknas i v1.0 i vissa tenanter.
var auditBases = []string{graphBase, "https://graph.microsoft.com/beta"}

func sharingAudits(ctx context.Context, g *api, opts AuditOptions, log io.Writer) (string, []sharingEvent, error) {
	id, base := opts.Query, auditBases[0]
	if id == "" {
		end := time.Now().UTC()
		body := map[string]any{
			"displayName":         "whyaccess " + end.Format("2006-01-02 15:04"),
			"filterStartDateTime": end.AddDate(0, 0, -180).Format(time.RFC3339),
			"filterEndDateTime":   end.Format(time.RFC3339),
			"recordTypeFilters":   []string{"sharePointSharingOperation"},
		}
		var q auditQuery
		var err error
		for _, b := range auditBases {
			base = b
			err = g.startAuditSearch(ctx, b+"/security/auditLog/queries", body, &q)
			var he *httpError
			if err == nil || !errors.As(err, &he) || (he.Status != http.StatusNotFound && he.Status != http.StatusBadRequest) {
				break
			}
		}
		if err != nil {
			return "", nil, fmt.Errorf("kunde inte starta sökningen i granskningsloggen: %w", err)
		}
		id = q.ID
		fmt.Fprintf(log, "  Purview: sökning startad (id %s), de senaste 180 dagarna\n", id)
	} else {
		// Ta reda på vilken adress sökningen finns under.
		for _, b := range auditBases {
			var q auditQuery
			if err := g.get(ctx, b+"/security/auditLog/queries/"+id, &q); err == nil {
				base = b
				break
			}
		}
	}

	start := time.Now()
	waiting := false // står det en vänterad som behöver avslutas?
	endLine := func() {
		if waiting {
			fmt.Fprintln(log)
		}
	}
	for {
		var q auditQuery
		if err := g.get(ctx, base+"/security/auditLog/queries/"+id, &q); err != nil {
			return id, nil, fmt.Errorf("kunde inte läsa sökningen i granskningsloggen: %w", err)
		}
		switch strings.ToLower(q.Status) {
		case "succeeded":
			endLine()
			records, err := getAll[auditRecord](ctx, g, base+"/security/auditLog/queries/"+id+"/records?$top=999")
			if err != nil {
				return id, nil, fmt.Errorf("kunde inte läsa svaren från granskningsloggen: %w", err)
			}
			return id, toSharingEvents(records), nil
		case "failed", "cancelled":
			endLine()
			return id, nil, fmt.Errorf("sökningen i granskningsloggen blev %s", q.Status)
		}
		waited := time.Since(start)
		if waited >= opts.Wait {
			endLine()
			return id, nil, ErrAuditPending
		}
		// Fyll ut med mellanslag så att inget blir kvar av en längre rad före.
		line := fmt.Sprintf("  Purview: väntar på sökningen (%s, %d min hittills)", q.Status, int(waited.Minutes()))
		fmt.Fprintf(log, "\r%-70s", line)
		waiting = true
		select {
		case <-time.After(20 * time.Second):
		case <-ctx.Done():
			return id, nil, ctx.Err()
		}
	}
}

func toSharingEvents(records []auditRecord) []sharingEvent {
	var out []sharingEvent
	for _, r := range records {
		var d sharingData
		_ = json.Unmarshal(r.AuditData, &d)
		e := sharingEvent{At: r.CreatedDateTime.UTC(), Operation: r.Operation, Actor: r.UserPrincipalName, Object: r.ObjectID, Target: d.TargetUserOrGroupName}
		if e.Actor == "" {
			e.Actor = d.UserID
		}
		if e.Object == "" {
			e.Object = d.ObjectID
		}
		out = append(out, e)
	}
	return out
}

// applySharing fyller i vem som gav en behörighet eller skapade en länk, och
// när. Den senaste händelsen gäller. Den returnerar hur många som fylldes i.
func applySharing(s *snapshot.Snapshot, m *matcher, events []sharingEvent) (grants, links int) {
	sort.Slice(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	gotGrant := map[*snapshot.Grant]bool{}
	gotLink := map[*snapshot.Link]bool{}
	for _, e := range events {
		i, ok := m.resource(e.Object)
		if !ok {
			continue
		}
		r := &s.Resources[i]
		actor := m.user(e.Actor)
		at := e.At
		switch e.Operation {
		case "SharingSet", "SharingInvitationCreated":
			target := m.user(e.Target)
			for k := range r.Grants {
				gr := &r.Grants[k]
				if target == "" || gr.Principal != target {
					continue
				}
				if actor != "" {
					gr.GrantedBy = actor
				}
				gr.GrantedAt = &at
				gotGrant[gr] = true
			}
		case "AnonymousLinkCreated", "CompanyLinkCreated", "SecureLinkCreated", "AddedToSecureLink":
			scope := map[string]snapshot.LinkScope{
				"AnonymousLinkCreated": snapshot.ScopeAnyone,
				"CompanyLinkCreated":   snapshot.ScopeOrganization,
				"SecureLinkCreated":    snapshot.ScopeUsers,
				"AddedToSecureLink":    snapshot.ScopeUsers,
			}[e.Operation]
			target := ""
			if e.Operation == "AddedToSecureLink" {
				if target = m.user(e.Target); target == "" {
					continue
				}
			}
			// Bara om det är tydligt vilken länk det gäller.
			var cand []*snapshot.Link
			for k := range s.Links {
				l := &s.Links[k]
				if l.Resource == r.ID && l.Scope == scope && (target == "" || hasRecipient(l, target)) {
					cand = append(cand, l)
				}
			}
			if len(cand) != 1 {
				continue
			}
			l := cand[0]
			if actor != "" && l.CreatedBy == "" {
				l.CreatedBy = actor
			}
			if l.Created == nil {
				l.Created = &at
			}
			gotLink[l] = true
		}
	}
	return len(gotGrant), len(gotLink)
}

func hasRecipient(l *snapshot.Link, id string) bool {
	for _, r := range l.Recipients {
		if r == id {
			return true
		}
	}
	return false
}
