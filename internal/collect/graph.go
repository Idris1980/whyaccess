// Package collect hämtar en ögonblicksbild från Microsoft 365 och Azure. Den
// LÄSER bara; inga anrop här ändrar något i tenanten. Det enda anropet som inte
// är GET startar en sökning i granskningsloggen (bara med -audit).
package collect

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
)

const graphBase = "https://graph.microsoft.com/v1.0"

// api är en klient som läser från ett Microsoft-gränssnitt (Graph, SharePoint
// REST eller Azure). Den gör bara GET, med ett enda undantag: startAuditSearch,
// som startar en sökning i granskningsloggen och bara används med -audit.
type api struct {
	cred   azcore.TokenCredential
	http   *http.Client
	scope  string
	accept string
	strip  string // tas bort ur adresser i felmeddelanden
}

func newGraph(cred azcore.TokenCredential) *api {
	return &api{
		cred: cred, http: &http.Client{Timeout: 60 * time.Second},
		scope: "https://graph.microsoft.com/.default", accept: "application/json", strip: graphBase,
	}
}

func newSharePoint(cred azcore.TokenCredential, origin string) *api {
	return &api{
		cred: cred, http: &http.Client{Timeout: 60 * time.Second},
		scope: origin + "/.default", accept: "application/json;odata=nometadata", strip: origin,
	}
}

// httpError är ett svar som inte var 200 OK.
type httpError struct {
	Status int
	URL    string
	Detail string
}

func (e *httpError) Error() string {
	return fmt.Sprintf("svaret blev %d på %s: %s", e.Status, e.URL, e.Detail)
}

func (a *api) get(ctx context.Context, url string, out any) error {
	return a.send(ctx, http.MethodGet, url, nil, out)
}

// startAuditSearch startar en sökning i Microsoft Purviews granskningslogg.
// Det är programmets enda anrop som inte är GET. Sökningen ändrar inget i
// tenanten, men den sparas och syns i Purview. Den görs aldrig om automatiskt.
func (a *api) startAuditSearch(ctx context.Context, url string, body, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return a.send(ctx, http.MethodPost, url, data, out)
}

func (a *api) send(ctx context.Context, method, url string, body []byte, out any) error {
	tok, err := a.cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{a.scope}})
	if err != nil {
		return fmt.Errorf("inloggningen misslyckades: %w", err)
	}
	for attempt := 0; ; attempt++ {
		var rd io.Reader
		if body != nil {
			rd = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, url, rd)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok.Token)
		req.Header.Set("Accept", a.accept)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := a.http.Do(req)
		if err != nil {
			return err
		}
		answer, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return err
		}
		// Bara läsningar görs om; en sökning ska inte startas två gånger.
		retry := method == http.MethodGet || resp.StatusCode == http.StatusTooManyRequests
		if retry && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500) && attempt < 4 {
			wait := time.Duration(1<<attempt) * time.Second
			if s := resp.Header.Get("Retry-After"); s != "" {
				if d, err := time.ParseDuration(s + "s"); err == nil {
					wait = d
				}
			}
			select {
			case <-time.After(wait):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
			return &httpError{Status: resp.StatusCode, URL: a.shorten(url), Detail: apiError(answer)}
		}
		return json.Unmarshal(answer, out)
	}
}

// getAll följer nästa-sida-länkarna och samlar alla sidor.
func getAll[T any](ctx context.Context, a *api, url string) ([]T, error) {
	var all []T
	for url != "" {
		var page struct {
			Value     []T    `json:"value"`
			GraphNext string `json:"@odata.nextLink"`
			SPNext    string `json:"odata.nextLink"`
			ARMNext   string `json:"nextLink"`
		}
		if err := a.get(ctx, url, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Value...)
		switch {
		case page.GraphNext != "":
			url = page.GraphNext
		case page.SPNext != "":
			url = page.SPNext
		default:
			url = page.ARMNext
		}
	}
	return all, nil
}

func apiError(body []byte) string {
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		SP struct {
			Code    string `json:"code"`
			Message struct {
				Value string `json:"value"`
			} `json:"message"`
		} `json:"odata.error"`
	}
	if json.Unmarshal(body, &e) == nil {
		if e.Error.Code != "" {
			return e.Error.Code + ": " + e.Error.Message
		}
		if e.SP.Code != "" {
			return e.SP.Code + ": " + e.SP.Message.Value
		}
	}
	s := strings.TrimSpace(string(body))
	if len(s) > 300 {
		s = s[:300] + " …"
	}
	return s
}

func (a *api) shorten(url string) string {
	url = strings.TrimPrefix(url, a.strip)
	if i := strings.Index(url, "?"); i >= 0 {
		url = url[:i]
	}
	return url
}
