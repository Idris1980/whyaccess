package collect

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

type graphUser struct {
	ID                    string `json:"id"`
	DisplayName           string `json:"displayName"`
	UserPrincipalName     string `json:"userPrincipalName"`
	UserType              string `json:"userType"`
	AccountEnabled        *bool  `json:"accountEnabled"`
	OnPremisesSyncEnabled *bool  `json:"onPremisesSyncEnabled"`
}

type graphGroup struct {
	ID                    string   `json:"id"`
	DisplayName           string   `json:"displayName"`
	GroupTypes            []string `json:"groupTypes"`
	SecurityEnabled       bool     `json:"securityEnabled"`
	OnPremisesSyncEnabled *bool    `json:"onPremisesSyncEnabled"`
}

type graphMember struct {
	Type string `json:"@odata.type"`
	ID   string `json:"id"`
}

// Entra hämtar användare och grupper (med medlemmar) och bygger en
// ögonblicksbild utan resurser. log får lägesrapporter.
func Entra(ctx context.Context, cred azcore.TokenCredential, log io.Writer) (*snapshot.Snapshot, error) {
	g := newGraph(cred)
	s := &snapshot.Snapshot{TakenAt: time.Now().UTC().Truncate(time.Second)}

	orgs, err := getAll[struct {
		DisplayName string `json:"displayName"`
	}](ctx, g, graphBase+"/organization?$select=displayName")
	if err != nil {
		return nil, err
	}
	if len(orgs) > 0 {
		s.Tenant = orgs[0].DisplayName
	}

	users, err := getAll[graphUser](ctx, g, graphBase+"/users?$select=id,displayName,userPrincipalName,userType,accountEnabled,onPremisesSyncEnabled&$top=999")
	if err != nil {
		return nil, fmt.Errorf("kunde inte läsa användare: %w", err)
	}
	known := map[string]bool{}
	for _, u := range users {
		known[u.ID] = true
		s.Users = append(s.Users, snapshot.User{
			ID:           u.ID,
			Name:         u.DisplayName,
			UPN:          u.UserPrincipalName,
			Guest:        strings.EqualFold(u.UserType, "Guest"),
			Disabled:     u.AccountEnabled != nil && !*u.AccountEnabled,
			OnPremSynced: u.OnPremisesSyncEnabled != nil && *u.OnPremisesSyncEnabled,
		})
	}
	fmt.Fprintf(log, "  %d användare\n", len(s.Users))

	groups, err := getAll[graphGroup](ctx, g, graphBase+"/groups?$select=id,displayName,groupTypes,securityEnabled,onPremisesSyncEnabled&$top=999")
	if err != nil {
		return nil, fmt.Errorf("kunde inte läsa grupper: %w", err)
	}
	// Rena distributionslistor kan inte ge behörigheter och tas inte med.
	var kept []graphGroup
	for _, gr := range groups {
		unified := has(gr.GroupTypes, "Unified")
		if unified || gr.SecurityEnabled {
			kept = append(kept, gr)
			known[gr.ID] = true
		}
	}
	for i, gr := range kept {
		fmt.Fprintf(log, "\r  grupper: %d av %d", i+1, len(kept))
		members, err := getAll[graphMember](ctx, g, graphBase+"/groups/"+gr.ID+"/members?$select=id&$top=999")
		if err != nil {
			return nil, fmt.Errorf("kunde inte läsa medlemmar i %q: %w", gr.DisplayName, err)
		}
		kind := snapshot.KindSecurity
		if has(gr.GroupTypes, "Unified") {
			kind = snapshot.KindM365
		}
		sg := snapshot.Group{
			ID:           gr.ID,
			Name:         gr.DisplayName,
			Kind:         kind,
			Dynamic:      has(gr.GroupTypes, "DynamicMembership"),
			OnPremSynced: gr.OnPremisesSyncEnabled != nil && *gr.OnPremisesSyncEnabled,
			Members:      []string{},
		}
		for _, m := range members {
			// Enheter, tjänstekonton och distributionslistor kan inte öppna filer här.
			if known[m.ID] && m.ID != gr.ID {
				sg.Members = append(sg.Members, m.ID)
			}
		}
		sort.Strings(sg.Members)
		s.Groups = append(s.Groups, sg)
	}
	if len(kept) > 0 {
		fmt.Fprintln(log)
	}
	fmt.Fprintf(log, "  %d grupper (av %d; distributionslistor räknas inte)\n", len(s.Groups), len(groups))
	return s, nil
}

func has(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
