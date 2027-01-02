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

// Where a notice shows, and what a cancelled outing no longer offers: to buy, « Complet », who goes (public card).
func TestNoticeShown(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		notice, hint string
		sells        bool
	}{
		{store.Cancelled, "", false},
		{store.Postponed, "Reporté\u202f: vérifie la date auprès de la salle.", true},
		{store.Gone, "La salle ne l&#39;annonce plus à cette date\u202f: vérifie auprès d&#39;elle.", true},
	} {
		t.Run(tt.notice, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer(t) // 2026-06-01
			lea, secret := ts.member(t, "Léa")
			g := "/g/" + secret
			ts.importInto(t, secret, "salle-a",
				store.Concert{Artist: "Pomme", Date: "2026-06-05", Venue: "V", TicketURL: "https://tickets.example/p", SoldOut: true},
				store.Concert{Artist: "Zaz", Date: "2026-06-05", Venue: "V"})
			lea.postRedirect(t, g+"/concerts/2/status", url.Values{"status": {"going"}})
			ts.exec(t, "UPDATE concerts SET notice = ?, notice_date = date WHERE id = 1", tt.notice)
			_, listings := lea.get(t, g+"/listings") // « À l'affiche », until answered
			lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
			label, page := noticeLabel(tt.notice), ts.concertURL(t, secret, 1)
			tag := `<span class="tag">` + label + `</span>`
			_, list := lea.get(t, g)
			_, member := lea.get(t, page)
			_, public := ts.browser(t).get(t, page)
			assertContains(t, listings, tag)
			assertContains(t, list, tag)
			assertContains(t, member, tag, `data-share-text="`+label+` · Pomme, `)
			assertContains(t, public, tag, `<meta property="og:title" content="`+label+` · Pomme">`)
			for name, body := range map[string]string{"listings": listings, "list": list, "concert page": member, "public card": public} {
				if got := strings.Contains(body, "https://tickets.example/p"); got != tt.sells {
					t.Errorf("%s: ticket link %v, want %v", name, got, tt.sells)
				}
				if got := strings.Contains(body, ">Complet</span>"); got != tt.sells {
					t.Errorf("%s: « Complet » %v, want %v", name, got, tt.sells)
				}
				if tt.hint != "" && name != "list" && name != "listings" {
					assertContains(t, body, tt.hint)
				}
			}
			_, other := lea.get(t, ts.concertURL(t, secret, 2))
			if got := strings.Contains(other, "Même jour"); got != tt.sells {
				t.Errorf("« Même jour » names it: %v, want %v", got, tt.sells)
			}
			// Dated otherwise by a member since: « gone » was about the old date only.
			ts.exec(t, "UPDATE concerts SET date = '2026-06-06' WHERE id = 1")
			_, member = lea.get(t, page)
			_, public = ts.browser(t).get(t, page)
			for name, body := range map[string]string{"concert page": member, "public card": public} {
				if got := strings.Contains(body, label); got != (tt.notice != store.Gone) {
					t.Errorf("%s, dated otherwise: the notice shows: %v", name, got)
				}
				if tt.hint != "" && strings.Contains(body, tt.hint) {
					t.Errorf("%s, dated otherwise: still %q", name, tt.hint)
				}
			}
		})
	}
}
