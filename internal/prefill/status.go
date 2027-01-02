package prefill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"regexp"
)

// statusToken is the anonymous customer token a billetterie's page gives its own script.
var statusToken = regexp.MustCompile(`\stoken="([\w-]+\.[\w-]+\.[\w-]+)"`)

// apiSoldOut asks the API of the billetterie (hopHosts) that served body at page whether its event
// is sold out, as its script does: the page itself always says InStock (ADR 0020). nil when the API
// does not tell. The token goes to that host only, never after a redirect nor into an error.
func apiSoldOut(ctx context.Context, client *http.Client, page *neturl.URL, body []byte) (*bool, error) {
	link := billetterieLink.FindStringSubmatch(page.String())
	token := statusToken.FindSubmatch(body)
	if link == nil || token == nil {
		return nil, errors.New("no event id or token in the page")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://"+link[1]+"/api/v2/sessions/"+link[2]+"?features%5B%5D=status", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+string(token[1]))
	direct := *client
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := direct.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var v struct {
		Data struct {
			Status *struct {
				Publication string `json:"publication"`
				Available   bool   `json:"available"`
				Labels      []struct {
					Key string `json:"key"`
				} `json:"additionnals"`
			} `json:"infos_status"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxPage)).Decode(&v); err != nil {
		return nil, err
	}
	s := v.Data.Status
	if s == nil {
		return nil, errors.New("no infos_status")
	}
	for _, l := range s.Labels {
		switch l.Key {
		case "full", "full_in_no_quota": // « Complet », « Complet hors places spéciales »
			return new(true), nil
		}
	}
	if s.Publication == "on_sale" && s.Available {
		return new(false), nil
	}
	return nil, nil // not on sale yet, closed…
}
