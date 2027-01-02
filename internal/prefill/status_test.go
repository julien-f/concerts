package prefill

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// TestFetchSoldOutAPI: the billetterie's page says InStock even sold out, its API tells; an API
// that fails leaves the rest of the page, and its token goes neither into the error nor elsewhere.
func TestFetchSoldOutAPI(t *testing.T) {
	t.Parallel()
	const anonymous = "head-1.body-2.sign-3"
	ticket := strings.Replace(fixture(t, "belle-electrique.html"), "<body>", `<body><x-app
		token="`+anonymous+`"></x-app>`, 1)
	status := func(publication, available, key string) string {
		return `{"data":{"infos_status":{"publication":"` + publication + `","available":` + available + `,"additionnals":[{"key":"` + key + `"}]}}}`
	}
	for _, tt := range []struct {
		name, page, body string
		code             int
		want             *bool
		wantErr          string
	}{
		{"sold out", ticket, status("on_sale", "false", "full"), 200, new(true), ""},
		{"special seats left", ticket, status("on_sale", "true", "full_in_no_quota"), 200, new(true), ""},
		{"on sale", ticket, status("on_sale", "true", "almost_full"), 200, new(false), ""},
		{"not on sale yet", ticket, status("scheduled", "false", ""), 200, nil, ""},
		{"refused", ticket, "", 401, nil, "status 401"},
		{"redirected", ticket, "", 302, nil, "status 302"},
		{"changed", ticket, `{"data":{}}`, 200, nil, "no infos_status"},
		{"no token", fixture(t, "belle-electrique.html"), "", 200, nil, "no event id or token"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := &http.Client{CheckRedirect: checkRedirect, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				switch r.URL.String() {
				case "https://billetterie.la-belle-electrique.com/agenda/747-Les-Hiboux":
					w.Header().Set("Content-Type", "text/html")
					_, _ = w.WriteString(tt.page)
				case "https://billetterie.la-belle-electrique.com/api/v2/sessions/747?features%5B%5D=status":
					if got := r.Header.Get("Authorization"); got != "Bearer "+anonymous {
						t.Errorf("Authorization = %q", got)
					}
					w.Header().Set("Location", "https://evil.example/")
					w.WriteHeader(tt.code)
					_, _ = w.WriteString(tt.body)
				default:
					t.Errorf("requested %s", r.URL)
				}
				resp := w.Result()
				resp.Request = r
				return resp, nil
			})}
			res, apiErr, err := Fetch(context.Background(), client, "https://billetterie.la-belle-electrique.com/agenda/747-Les-Hiboux", now)
			if err != nil || res.Date != "2027-04-23" || !reflect.DeepEqual(res.SoldOut, tt.want) {
				t.Fatalf("Fetch = %+v, %v; want the page's event, SoldOut %v", res, err, tt.want)
			}
			switch {
			case tt.wantErr == "" && apiErr != nil, tt.wantErr != "" && (apiErr == nil || !strings.Contains(apiErr.Error(), tt.wantErr)):
				t.Errorf("API error = %v, want %q", apiErr, tt.wantErr)
			case apiErr != nil && strings.Contains(apiErr.Error(), anonymous):
				t.Errorf("token in the error: %v", apiErr)
			}
		})
	}
}
