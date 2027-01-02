package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"concerts/internal/push"
	"concerts/internal/store"
)

// demoClock is the store's clock under demo: set back, it dates the venues' first sync days ago.
type demoClock struct {
	base func() time.Time
	back time.Duration
}

func (c *demoClock) now() time.Time { return c.base().Add(-c.back) }

// demo fills a fresh database with a group for `make demo` and scripts/verify-ui.sh:
// members, upcoming and past concerts relative to now; then a second group, and Sam's choir.
func demo(ctx context.Context, st *store.Store, baseURL string, clock *demoClock) error {
	now := clock.base()
	g, err := newGroup(ctx, st, os.Stdout, baseURL, "Les copains du concert")
	if err != nil {
		return err
	}
	// Each member has an account of their own but Léa, verify-ui's identity: the one free name on the invitation.
	account := func(name string) int64 {
		if name == "Léa" {
			return 0
		}
		return store.NewAccount
	}
	var ids []int64
	for _, name := range []string{"Léa", "Marc", "Sam"} {
		m, err := st.CreateMember(ctx, g.ID, name, account(name))
		if err != nil {
			return err
		}
		ids = append(ids, m.ID)
	}
	day := func(offset int) string { return now.AddDate(0, 0, offset).Format(time.DateOnly) }
	var concerts []int64
	seed := []store.Concert{
		{Artist: "Fontaines D.C. + Kneecap", Date: day(10), Time: "20:00", Venue: "Zénith Paris", Address: "211 av. Jean Jaurès, 75019 Paris", TicketURL: "https://example.com/billets/fontaines",
			Price: "39,90–52 €", Genre: "Post-punk, Rap",
			// A glued word and a long link, as pasted pages bring: they must not widen the page.
			Description: "FONTAINES D.C.Le groupe de Dublin revient avec Romance, son quatrième album.\n\n" +
				"Première partie à 19 h 30. Infos : https://example.com/billets/fontaines/informations-pratiques-et-acces"},
		{Artist: "Yuksek", Date: day(25), Venue: "La Cigale", Price: "Prix libre"},
		{Artist: "Zaho de Sagazan", Date: day(60), Time: "20:30", Venue: "L'Olympia", OnSaleDate: day(5)},
		{Artist: "Air", Date: day(-20), Time: "20:00", Venue: "Salle Pleyel"},
		{Artist: "Justice", Date: day(-60), Venue: "Accor Arena"},
	}
	for i, c := range seed {
		id, err := st.CreateConcert(ctx, g.ID, ids[i%len(ids)], c, day(0))
		if err != nil {
			return err
		}
		concerts = append(concerts, id)
	}
	lea, marc, sam := ids[0], ids[1], ids[2]
	// Tom only answers Yuksek: kept out of ids, which spread the other concerts and answers.
	tom, err := st.CreateMember(ctx, g.ID, "Tom", store.NewAccount)
	if err != nil {
		return err
	}
	for _, s := range []struct {
		concert, member int64
		status          string
	}{
		{concerts[0], marc, store.Going}, {concerts[0], sam, store.Going}, {concerts[0], lea, store.Interested},
		{concerts[1], marc, store.Interested}, {concerts[1], sam, store.Interested}, {concerts[1], tom.ID, store.Going},
		{concerts[1], lea, store.Going}, {concerts[3], lea, store.Going}, {concerts[3], sam, store.Going},
	} {
		if err := st.SetStatus(ctx, g.ID, s.concert, s.member, s.status); err != nil {
			return err
		}
	}
	// Martin shares Marc's first letter (discs « MC », « MT »); with Inès and Nina, Fontaines has five going, six
	// once verify-ui answers as Léa: five discs, then « +1 ».
	for _, name := range []string{"Martin", "Inès", "Nina"} {
		m, err := st.CreateMember(ctx, g.ID, name, store.NewAccount)
		if err != nil {
			return err
		}
		if err := st.SetStatus(ctx, g.ID, concerts[0], m.ID, store.Going); err != nil {
			return err
		}
	}
	// Yuksek's card carries the spare places line; Léa, verify-ui's identity, goes without spare
	// places, so her spare buttons show (not on concert 1, whose answer verify-ui changes).
	if err := st.SetTicket(ctx, g.ID, concerts[1], tom.ID, store.Spare2, day(0)); err != nil {
		return err
	}
	// Sam rated Air; Léa, verify-ui's identity, went unrated, so her rating buttons show.
	if err := st.SetRating(ctx, g.ID, concerts[3], sam, store.Loved, day(0)); err != nil {
		return err
	}
	// Two edits of the first concert, revisions 1 and 2 (verify-ui relies on them): its history and undo banner.
	first := seed[0]
	first.OnSaleDate = day(-30)
	first.Listen = "Fontaines D.C.\thttps://open.spotify.com/artist/5S5ZoCXCnLQGvVxLeUMXgi" // Kneecap keeps the YouTube search
	if _, err := st.UpdateConcert(ctx, g.ID, marc, concerts[0], first, day(0)); err != nil {
		return err
	}
	first.Time = "20:30"
	if _, err := st.UpdateConcert(ctx, g.ID, sam, concerts[0], first, day(0)); err != nil {
		return err
	}
	// Older history, created after the concerts above (verify-ui relies on their ids): more past
	// concerts than the list shows, so its link to all of them is checked too.
	artists := []string{"Phoenix", "Feu! Chatterton", "Bon Iver", "Christine and the Queens", "Arctic Monkeys"}
	venues := []string{"La Cigale", "Le Trianon", "Zénith Paris", "L'Olympia"}
	for i := range 29 {
		c := store.Concert{Artist: artists[i%len(artists)], Date: day(-90 - 14*i), Venue: venues[i%len(venues)]}
		id, err := st.CreateConcert(ctx, g.ID, ids[i%len(ids)], c, day(0))
		if err != nil {
			return err
		}
		if err := st.SetStatus(ctx, g.ID, id, ids[(i+1)%len(ids)], store.Going); err != nil {
			return err
		}
	}
	if err := demoImports(ctx, st, g.ID, marc, day, clock); err != nil {
		return err
	}
	// « Bientôt » on « Quoi de neuf »: Léa, verify-ui's identity, is interested in a concert in 3 days.
	soon, err := st.CreateConcert(ctx, g.ID, sam, store.Concert{Artist: "Pomme", Date: day(3), Time: "20:00", Venue: "La Cigale",
		TicketURL: "https://example.com/billets/pomme", SoldOut: true}, day(0))
	if err != nil {
		return err
	}
	if err := st.SetStatus(ctx, g.ID, soon, lea, store.Interested); err != nil {
		return err
	}
	// Other kinds of outings, added by hand: each genre makes its own « Genre » filter (verify-ui picks « Randonnée »);
	// the film, without a link, gets « Bande-annonce » (verify-ui's concert-film).
	for _, c := range []store.Concert{
		{Artist: "Anatomie d'une chute", Date: day(9), Time: "20:15", Venue: "Le Méliès", Price: "7 €", Genre: "Cinéma"},
		{Artist: "Tour du Moucherotte", Date: day(16), Time: "09:00", Venue: "Col de l'Arc", Genre: "Randonnée"},
		{Artist: "Bal folk de la Bobine", Date: day(23), Time: "20:30", Venue: "La Bobine", Price: "8 €", Genre: "Bal folk"},
	} {
		id, err := st.CreateConcert(ctx, g.ID, sam, c, day(0))
		if err != nil {
			return err
		}
		if err := st.SetStatus(ctx, g.ID, id, marc, store.Going); err != nil {
			return err
		}
	}
	// Léa, verify-ui's identity, went yesterday, unrated: « Alors, Clara Ysé hier ? » atop the list.
	yesterday, err := st.CreateConcert(ctx, g.ID, sam, store.Concert{Artist: "Clara Ysé", Date: day(-1), Time: "20:00", Venue: "La Source"}, day(0))
	if err != nil {
		return err
	}
	if err := st.SetStatus(ctx, g.ID, yesterday, lea, store.Going); err != nil {
		return err
	}
	// Léa's colleagues, printed second (scripts use the first link): « Autres groupes ».
	other, err := newGroup(ctx, st, os.Stdout, baseURL, "Les collègues")
	if err != nil {
		return err
	}
	leaOther, err := st.CreateMember(ctx, other.ID, "Léa", 0)
	if err != nil {
		return err
	}
	// The day of Fontaines: « Même jour » on its card once Léa is in both groups, as verify-ui's is.
	games, err := st.CreateConcert(ctx, other.ID, leaOther.ID, store.Concert{Artist: "Soirée jeux", Date: day(10), Time: "19:00", Venue: "Chez Inès"}, day(0))
	if err != nil {
		return err
	}
	// Two to come here: verify-ui's calendar tip.
	picnic, err := st.CreateConcert(ctx, other.ID, leaOther.ID, store.Concert{Artist: "Pique-nique", Date: day(17), Time: "12:30", Venue: "Parc de la Villette"}, day(0))
	if err != nil {
		return err
	}
	for _, id := range []int64{games, picnic} {
		if err := st.SetStatus(ctx, other.ID, id, leaOther.ID, store.Going); err != nil {
			return err
		}
	}
	// Notification kinds of every scope: Marc follows his account's in his one group, « Résumé » with the venues;
	// Sam, in two, has his own here (« À faire » only) and « Rien » in his choir.
	samHere, err := st.Member(ctx, g.ID, sam) // for his account
	if err != nil {
		return err
	}
	choir, err := newGroup(ctx, st, os.Stdout, baseURL, "La chorale")
	if err != nil {
		return err
	}
	samChoir, err := st.CreateMember(ctx, choir.ID, "Sam", samHere.AccountID)
	if err != nil {
		return err
	}
	if err := st.SetPushKinds(ctx, marc, []string{push.KindTodo, push.KindAdded, push.KindActivity, push.KindAffiche, push.KindDigest}, false); err != nil {
		return err
	}
	if err := st.SetPushKinds(ctx, sam, []string{push.KindTodo}, true); err != nil {
		return err
	}
	if err := st.SetPushKinds(ctx, samChoir.ID, nil, true); err != nil {
		return err
	}
	if err := demoFeedback(ctx, st, g.ID, marc, sam, concerts[0]); err != nil {
		return err
	}
	// The operator's /status (verify-ui makes Léa the operator): one venue failing, the rest ok.
	for key, kind := range map[string]string{"belle-electrique": "", "la-source": store.SourceParser,
		store.SyncSource: "", store.BackupSource: ""} {
		if err := st.SourceResult(ctx, key, kind); err != nil {
			return err
		}
	}
	// Every part of the members' last send, taken by some: no second failing panel.
	return st.RecordPushRun(ctx, 5, 1, 2)
}

// demoFeedback is members' messages to the operator: Marc's answered, Sam's new, about concert.
func demoFeedback(ctx context.Context, st *store.Store, groupID, marc, sam, concert int64) error {
	send := func(member int64, f store.Feedback) error {
		m, err := st.Member(ctx, groupID, member)
		if err != nil {
			return err
		}
		f.GroupID, f.AccountID = groupID, m.AccountID
		f.UserAgent = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36"
		f.Display = "appli installée, 390 × 844"
		return st.AddFeedback(ctx, f)
	}
	if err := send(marc, store.Feedback{Kind: store.FeedbackIdea, Body: "J'aimerais retrouver une sortie par son nom.", Route: "list"}); err != nil {
		return err
	}
	open, err := st.OpenFeedback(ctx)
	if err != nil {
		return err
	}
	if err := st.AnswerFeedback(ctx, open[0].ID, store.FeedbackDone, "C'est fait\u202f: la loupe, en haut à droite."); err != nil {
		return err
	}
	return send(sam, store.Feedback{Kind: store.FeedbackBug, Body: "Le lien de la billetterie ouvre une page blanche.\n\nÇa marchait hier.",
		Route: "concert", ConcertID: concert})
}

// demoAgendas is what the demo's venues list: their first sync, then « late », imported 3 days
// after.
func demoAgendas(day func(int) string) (first map[string][]store.Concert, late store.Concert) {
	first = map[string][]store.Concert{
		"belle-electrique": {
			{Artist: "Bagarre", Date: day(12), Time: "20:00", Venue: "La Belle Électrique", Price: "22 €", Genre: "Pop, Électro",
				SoldOut: true},
			{Artist: "Orchestre National de Barbès + Les Ogres de Barback & invités", Date: day(33), Time: "19:30",
				Venue: "La Belle Électrique, grande salle (debout)", Price: "25–28 €",
				Genre: "Musiques du monde, Chanson festive, Fanfare, Raï, DJ set"},
			{Artist: "Lysistrata", Date: day(40), Time: "20:30", Venue: "La Belle Électrique", Genre: "Rock"},
		},
		"la-source": {
			{Artist: "Pomme", Date: day(18), Venue: "La Source", Genre: "Chanson, Folk"},
			{Artist: "Kompromat", Date: day(45), Time: "21:00", Venue: "La Source", Genre: "Électro, Techno"},
			// No genre, as L'ilyade and MC2 publish none: verify-ui adds one from its page.
			{Artist: "Maîtrise de Grenoble", Date: day(28), Time: "20:00", Venue: "La Source"},
			// With the above, one upcoming card per genre family on « À l'affiche ».
			{Artist: "Rouge Béton", Date: day(21), Time: "20:30", Venue: "La Source", Genre: "Rap"},
			{Artist: "Ensemble baroque alpin", Date: day(35), Time: "18:00", Venue: "La Source", Genre: "Baroque"},
			{Artist: "Cabaret mécanique", Date: day(55), Time: "20:00", Venue: "La Source", Genre: "Cabaret"},
		},
	}
	late = store.Concert{Artist: "Bolis Pupul", Date: day(50), Time: "20:00",
		Venue: "La Belle Électrique", Genre: "Électro"}
	return first, late
}

// demoLink is the ticket link of a demo venue's event.
func demoLink(venue, artist string) string {
	return "https://example.com/" + venue + "/" + strings.ToLower(strings.Fields(artist)[0])
}

// demoImports follows two venues and imports their agenda, created last (verify-ui relies on the
// ids above): « À l'affiche » with a sold-out concert, one without time and a long artist, venue
// and genre, one import answered, so in the list, one edited whose ticketing page differs
// (demoFetch), and one « Nouveau », imported 3 days after the first sync.
func demoImports(ctx context.Context, st *store.Store, groupID, marc int64, day func(int) string, clock *demoClock) error {
	agendas, late := demoAgendas(day)
	sync := func(venue string, cs ...store.Concert) error {
		var events []store.Event
		for _, c := range cs {
			c.TicketURL = demoLink(venue, c.Artist)
			events = append(events, store.Event{SourceID: c.TicketURL, Concert: c})
		}
		_, err := st.ApplyImports(ctx, groupID, venue, events, day(0))
		return err
	}
	clock.back = 3 * 24 * time.Hour
	for _, venue := range []string{"belle-electrique", "la-source"} {
		if err := st.Follow(ctx, groupID, venue); err != nil {
			return err
		}
		if err := sync(venue, agendas[venue]...); err != nil {
			return err
		}
	}
	clock.back = 0
	if err := sync("belle-electrique", late); err != nil {
		return err
	}
	cs, err := st.ConcertsOn(ctx, groupID, day(45))
	if err != nil || len(cs) == 0 {
		return cmp.Or(err, errors.New("demo: Kompromat not imported"))
	}
	if err := st.SetStatus(ctx, groupID, cs[0].ID, marc, store.Interested); err != nil {
		return err
	}
	// Lysistrata, moved by Marc, then sold out on its ticketing page (demoFetch): « Relire la
	// billetterie » offers Heure and Complet.
	if cs, err = st.ConcertsOn(ctx, groupID, day(40)); err != nil || len(cs) == 0 {
		return cmp.Or(err, errors.New("demo: Lysistrata not imported"))
	}
	moved := cs[0]
	moved.Time = "21:00"
	if _, err = st.UpdateConcert(ctx, groupID, marc, moved.ID, moved, day(0)); err != nil {
		return err
	}
	// One per venue's notice: cancelled, postponed without a new date, and gone.
	cancelled, postponed, gone := agendas["la-source"][5], agendas["belle-electrique"][1], agendas["la-source"][4]
	cancelled.VenueNotice, postponed.VenueNotice = store.Cancelled, store.Postponed
	if err := cmp.Or(sync("la-source", cancelled), sync("belle-electrique", postponed)); err != nil {
		return err
	}
	link := demoLink("la-source", gone.Artist)
	_, err = st.EventChecked(ctx, "la-source", store.EventPage{SourceID: link, Date: gone.Date, Page: link}, true, day(0))
	return err
}

// demoFetch is `concerts serve-demo`'s client for ticketing pages: the demo's venue ticket links
// get a page of what their agenda says (Lysistrata sold out since), any other link a 404 or, off
// example.com, an error: the demo never reaches the network. Its pages are dated from now, the
// stored imports from the day `concerts demo` ran: on an older database « Relire » offers other
// dates (make demo always recreates it).
func demoFetch(now time.Time) *http.Client {
	day := func(offset int) string { return now.AddDate(0, 0, offset).Format(time.DateOnly) }
	agendas, late := demoAgendas(day)
	agendas["belle-electrique"] = append(agendas["belle-electrique"], late)
	pages := map[string]store.Concert{}
	for venue, cs := range agendas {
		for _, c := range cs {
			c.SoldOut = c.SoldOut || c.Artist == "Lysistrata"
			pages[demoLink(venue, c.Artist)] = c
		}
	}
	return &http.Client{Transport: demoPages(pages)}
}

// demoPages answers a ticket link with a schema.org page of its concert.
type demoPages map[string]store.Concert

func (p demoPages) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "example.com" {
		return nil, errors.New("demo: no network")
	}
	resp := &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{"Content-Type": {"text/html"}},
		Body: io.NopCloser(strings.NewReader("")), Request: r}
	c, ok := p[r.URL.String()]
	if !ok {
		return resp, nil
	}
	availability := "https://schema.org/InStock"
	if c.SoldOut {
		availability = "https://schema.org/SoldOut"
	}
	ld, err := json.Marshal(map[string]any{"@context": "https://schema.org", "@type": "MusicEvent", "name": c.Artist,
		"startDate": strings.TrimSuffix(c.Date+"T"+c.Time, "T"), "location": map[string]any{"@type": "Place", "name": c.Venue},
		"genre": c.Genre, "offers": map[string]any{"@type": "Offer", "availability": availability}})
	if err != nil {
		return nil, err
	}
	resp.StatusCode = http.StatusOK
	resp.Body = io.NopCloser(strings.NewReader(`<!doctype html><script type="application/ld+json">` + string(ld) + `</script>`))
	return resp, nil
}
