package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

// A cancelled outing asks nothing; one postponed without a new date, not how it was the day it did not take
// place. push.TestNotifyNoticeReminders checks the same of notifications.
func TestNoticeAsks(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		notice                 string
		ask, went, rated, soon bool
	}{
		{"", true, true, true, true},
		{store.Cancelled, false, false, false, false},
		{store.Postponed, false, true, true, true},
		{store.Gone, true, true, true, true},
	} {
		t.Run(tt.notice, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer(t) // 2026-06-01
			lea, secret := ts.member(t, "Léa")
			g := "/g/" + secret
			events := []store.Concert{{Artist: "Pomme", Date: "2026-06-02", Venue: "V"}, {Artist: "Zaz", Date: "2026-06-06", Venue: "V"}}
			ts.importInto(t, secret, "salle-a", events...)
			lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
			lea.postRedirect(t, g+"/concerts/2/status", url.Values{"status": {"interested"}})
			if tt.notice != "" {
				ts.exec(t, "UPDATE concerts SET notice = ?, notice_date = date", tt.notice)
			}
			ts.clock.Advance(36 * time.Hour) // the 3rd
			_, list := lea.get(t, g+"?past=all")
			_, news := lea.get(t, g+"/news")
			resp, _ := lea.post(t, g+"/concerts/1/rating", url.Values{"rating": {"liked"}})
			for _, v := range []struct {
				name      string
				got, want bool
			}{
				{"« Alors, … ? »", strings.Contains(list, "Alors, Pomme hier"), tt.ask},
				{"« J'y étais »", strings.Contains(list, "J&#39;y étais"), tt.went},
				{"the rating form", strings.Contains(list, `id="c1-liked"`), tt.rated},
				{"a rating accepted", resp.StatusCode == http.StatusSeeOther, tt.rated},
				{"« Bientôt »", strings.Contains(news, "Bientôt</h2>"), tt.soon},
				{"« Tu y vas ? »", strings.Contains(news, "Tu y vas"), tt.soon},
			} {
				if v.got != v.want {
					t.Errorf("%s: %v, want %v", v.name, v.got, v.want)
				}
			}
			assertContains(t, list, "Pomme", "Zaz") // nothing hidden
		})
	}
}
