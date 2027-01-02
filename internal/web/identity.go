package web

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"concerts/internal/store"
	"concerts/internal/validate"
)

const (
	// accountCookie holds the browser's device token: who it is, in every group of its account.
	accountCookie = "account"
	// memberCookie named the member before accounts (Path=/g/<secret>): ignored, expired on sight.
	// Remove 400 days (its Max-Age) after accounts deploy.
	memberCookie = "member"
	cookieMaxAge = 400 * 24 * 3600
	maxNameRunes = 30
)

// CleanGroupName applies the concert form's text rules to the operator's new-group.
func CleanGroupName(v string) (string, bool) { return validate.Text(v, validate.MaxTextRunes) }

// groupRequest is what every /g/{secret} handler gets: the group, its base path
// and the member of the browser's account in it (nil if none).
type groupRequest struct {
	Group  store.Group
	Base   string // "/g/<secret>", prefix of every link in the group
	Me     *store.Member
	Notice string // <title> prefix (banner or « Erreur »), heard after a no-JS redirect
	// Welcome: the banner saying what to do first and that the name is now this browser's, once, after the
	// migration or the join that created its account (welcomeQuery on the page joining leads to).
	Welcome bool
	// NextOuting: Welcome asks to add the « première » or « prochaine » outing, there being none to come (view).
	NextOuting string
	// Tab: the tab bar's current view ("list", "listings", "mine" or "news"), "" on other pages.
	Tab string
	// AfficheLink: « À l'affiche » has anything (store.HasAffiche), so its tab shows; members only.
	AfficheLink bool
	// Replies: my messages whose answer I have not seen, for the banner leading to it (newReplies).
	Replies []store.Feedback

	from      string                // the page, a name of feedbackPages, "" on others (FeedbackURL)
	concert   string                // its outing's id, "" if none
	answers   []store.AccountAnswer // my upcoming answers in all my groups, as the request found them (sameDay)
	device    *store.Device         // the browser's, nil if none or signed out
	codeFirst bool                  // this request's migration could not claim the member this group's old cookie named
}

// identity is what the browser's account cookie proves.
type identity struct {
	device *store.Device  // nil without a valid account cookie
	named  map[int64]bool // groups whose old cookie named a member, on the request that migrated them
	// migrated: this request's migration created the account.
	migrated bool
}

// welcomeQuery asks the page a new account lands on for its Welcome banner. From the URL, as the other
// banners: the next visit, from the bare link or the home-screen app, goes without.
const welcomeQuery = "account=new"

// welcome sets gr's Welcome banner, and its <title> prefix, when due.
func (gr *groupRequest) welcome(r *http.Request, id identity) {
	if gr.Me != nil && r.Method == http.MethodGet && (id.migrated || r.URL.Query().Get("account") == "new") {
		gr.Welcome, gr.Notice = true, "Bienvenue"
	}
}

// withWelcome adds welcomeQuery to target, a path with or without query.
func withWelcome(target string) string {
	if strings.Contains(target, "?") {
		return target + "&" + welcomeQuery
	}
	return target + "?" + welcomeQuery
}

// identify reads the account cookie; a GET refreshes it at most once a day per device. A top-level
// navigation without one migrates the browser's old group cookies.
func (s *server) identify(w http.ResponseWriter, r *http.Request) (identity, error) {
	c, err := r.Cookie(accountCookie)
	if err != nil {
		if !isNavigation(r) {
			return identity{}, nil
		}
		return s.migrate(w, r)
	}
	d, err := s.store.DeviceAccount(r.Context(), c.Value)
	if errors.Is(err, store.ErrNotFound) {
		return identity{}, nil
	}
	if err != nil {
		return identity{}, err
	}
	if today := s.today(); r.Method == http.MethodGet && d.SeenOn != today {
		if err := s.store.SetDeviceSeen(r.Context(), d.ID, today); err != nil {
			return identity{}, err
		}
		s.setAccountCookie(w, c.Value, cookieMaxAge)
	}
	return identity{device: &d}, nil
}

// setAccountCookie sets the device token; "" and -1 expire it.
func (s *server) setAccountCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure follows the base URL scheme (plain http in development)
		Name: accountCookie, Value: token, Path: "/",
		MaxAge: maxAge, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
}

// resolve builds the request of group g for the browser's device: its account's member there, whose
// visit it records.
func (s *server) resolve(ctx context.Context, g store.Group, secret string, d *store.Device) (*groupRequest, error) {
	// Base only ever holds a secret that matched a group: a plain base64url segment.
	gr := &groupRequest{Group: g, Base: "/g/" + secret, device: d}
	if d == nil {
		return gr, nil
	}
	m, err := s.store.AccountMember(ctx, g.ID, d.AccountID)
	if errors.Is(err, store.ErrNotFound) {
		return gr, nil
	}
	if err != nil {
		return nil, err
	}
	gr.Me = &m
	today := s.today()
	if gr.AfficheLink, err = s.store.HasAffiche(ctx, g.ID, today); err != nil {
		return nil, err
	}
	if gr.answers, err = s.store.AccountAnswers(ctx, d.AccountID, today); err != nil {
		return nil, err
	}
	// One write per member and day, not per request.
	if m.SeenOn != today {
		if err := s.store.SetSeen(ctx, m.ID, today); err != nil {
			return nil, err
		}
	}
	return gr, nil
}

// inGroup resolves the secret (404 if unknown) and the browser's account.
func (s *server) inGroup(h groupHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := r.PathValue("secret")
		g, err := s.store.GroupBySecret(r.Context(), secret)
		if errors.Is(err, store.ErrNotFound) {
			s.notFound(w, r, nil)
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		id, err := s.identify(w, r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		gr, err := s.resolve(r.Context(), g, secret, id.device)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		gr.cameFrom(r)
		gr.codeFirst = gr.Me == nil && id.named[g.ID]
		gr.welcome(r, id)
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("Vary", "Cookie")
		if r.Method == http.MethodGet {
			s.setGroupCookie(w, g.ID, secret)
			if _, err := r.Cookie(memberCookie); err == nil {
				http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: as setGroupCookie
					Name: memberCookie, Path: gr.Base,
					MaxAge: -1, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
				})
			}
		}
		h(w, r, gr)
	}
}

// setGroupCookie lets /c and /n pages, whose URL lacks the secret, and the site's root link to the
// group: "<secret>.", the secret the server keeps only the hash of. Before accounts, a member id
// followed the dot.
func (s *server) setGroupCookie(w http.ResponseWriter, groupID int64, secret string) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure follows the base URL scheme (plain http in development)
		Name: groupCookie(groupID), Value: secret + ".", Path: "/",
		MaxAge: cookieMaxAge, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
	// Expires the former Path=/c copy, which /c would read first; remove 400 days (its Max-Age) after this deploys.
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: as above
		Name: groupCookie(groupID), Path: "/c",
		MaxAge: -1, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
}

func groupCookie(groupID int64) string { return "g" + strconv.FormatInt(groupID, 10) }

// groupCookieName matches a group cookie's name, capturing the group id.
var groupCookieName = regexp.MustCompile(`^g([0-9]+)$`)

// maxOldCookies bounds the queries the client-controlled cookies of one request can cause.
const maxOldCookies = 10

// isNavigation tells a top-level page load from a sub-request (htmx fragment, manifest, script).
func isNavigation(r *http.Request) bool {
	dest := r.Header.Get("Sec-Fetch-Dest")
	return r.Method == http.MethodGet && !isHTMX(r) && (dest == "" || dest == "document")
}

// migrate moves a browser from before accounts: its group cookies then held "<secret>.<member id>".
// The members they name that are still unclaimed become a new account's, with this browser as its
// device, in one transaction; a claimed member is never joined, since anyone holding the link can forge
// such a cookie. Each such cookie is then rewritten to "<secret>.", so this runs once. The first
// maxOldCookies group cookies are looked at, invalid ones included. Remove 400 days (their Max-Age)
// after accounts deploy, with the member id in groupCookieValue.
func (s *server) migrate(w http.ResponseWriter, r *http.Request) (identity, error) {
	ctx := r.Context()
	type old struct {
		groupID, memberID int64
		secret            string
	}
	var olds []old
	seen := map[string]bool{}
	for _, c := range r.Cookies() {
		n := groupCookieName.FindStringSubmatch(c.Name)
		if n == nil || seen[c.Name] {
			continue
		}
		if seen[c.Name] = true; len(seen) > maxOldCookies {
			break
		}
		v := groupCookieValue.FindStringSubmatch(c.Value)
		if v == nil || v[2] == "" {
			continue
		}
		groupID, err := strconv.ParseInt(n[1], 10, 64)
		if err != nil {
			continue
		}
		memberID, err := strconv.ParseInt(v[2], 10, 64)
		if err != nil {
			continue
		}
		g, err := s.store.GroupBySecret(ctx, v[1])
		if errors.Is(err, store.ErrNotFound) || (err == nil && g.ID != groupID) {
			continue
		}
		if err != nil {
			return identity{}, err
		}
		// MigrateMembers takes member ids alone: one of another group would be claimed without its secret.
		if _, err := s.store.Member(ctx, groupID, memberID); errors.Is(err, store.ErrNotFound) {
			continue
		} else if err != nil {
			return identity{}, err
		}
		olds = append(olds, old{groupID, memberID, v[1]})
	}
	if len(olds) == 0 {
		return identity{}, nil
	}
	ids := make([]int64, len(olds))
	id := identity{named: map[int64]bool{}}
	for i, o := range olds {
		ids[i] = o.memberID
		id.named[o.groupID] = true
	}
	token, err := s.store.MigrateMembers(ctx, ids)
	if err != nil {
		return identity{}, err
	}
	for _, o := range olds {
		s.setGroupCookie(w, o.groupID, o.secret)
	}
	if token == "" {
		return id, nil
	}
	d, err := s.store.DeviceAccount(ctx, token)
	if err != nil {
		return identity{}, err
	}
	d.SeenOn = s.today()
	if err := s.store.SetDeviceSeen(ctx, d.ID, d.SeenOn); err != nil {
		return identity{}, err
	}
	s.setAccountCookie(w, token, cookieMaxAge)
	id.device, id.migrated = &d, true
	return id, nil
}

// groupCookieValue matches a well-formed group cookie: a secret as NewSecret makes it, then an optional
// member id (before accounts).
var groupCookieValue = regexp.MustCompile(`^([A-Za-z0-9_-]{22})\.([0-9]*)$`)

// cookieGroup returns groupID and its secret as its group cookie holds it; secret "" if the cookie is
// absent, malformed, rotated or another group's.
func (s *server) cookieGroup(r *http.Request, groupID int64) (g store.Group, secret string, err error) {
	c, err := r.Cookie(groupCookie(groupID))
	if err != nil {
		return g, "", nil
	}
	m := groupCookieValue.FindStringSubmatch(c.Value)
	if m == nil {
		return g, "", nil
	}
	g, err = s.store.GroupBySecret(r.Context(), m[1])
	if errors.Is(err, store.ErrNotFound) || (err == nil && g.ID != groupID) {
		return g, "", nil
	}
	return g, m[1], err
}

// knownGroup links to a group of the browser's account, in « Autres groupes » and on the site's root.
type knownGroup struct {
	ID         int64
	Name, Base string // Base "" without the group's cookie: listed without link
}

// knownGroups lists the groups where the device's account has a member, except group id except (0:
// none), by name ignoring case (as members), then oldest first, each linked through its group cookie.
func (s *server) knownGroups(r *http.Request, d *store.Device, except int64) ([]knownGroup, error) {
	if d == nil {
		return nil, nil
	}
	gs, err := s.store.AccountGroups(r.Context(), d.AccountID)
	if err != nil {
		return nil, err
	}
	var ks []knownGroup
	for _, g := range gs {
		if g.ID == except {
			continue
		}
		_, secret, err := s.cookieGroup(r, g.ID)
		if err != nil {
			return nil, err
		}
		k := knownGroup{ID: g.ID, Name: g.Name}
		if secret != "" {
			k.Base = "/g/" + secret
		}
		ks = append(ks, k)
	}
	slices.SortStableFunc(ks, func(a, b knownGroup) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return ks, nil
}

// fromCookie resolves groupID through its group cookie, for the browser's account; nil if the cookie
// is absent, malformed, rotated or another group's.
func (s *server) fromCookie(w http.ResponseWriter, r *http.Request, groupID int64) (*groupRequest, error) {
	// First: a navigation migrates even without this group's cookie.
	id, err := s.identify(w, r)
	if err != nil {
		return nil, err
	}
	g, secret, err := s.cookieGroup(r, groupID)
	if secret == "" || err != nil {
		return nil, err
	}
	gr, err := s.resolve(r.Context(), g, secret, id.device)
	if err == nil {
		gr.welcome(r, id)
	}
	return gr, err
}

type groupHandler = func(http.ResponseWriter, *http.Request, *groupRequest)

// requireMe sends a request without identity to the invitation, which returns to the page asked for (GET only).
func requireMe(h groupHandler) groupHandler {
	return func(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
		if gr.Me == nil {
			target := gr.Base
			if next := validNext(strings.TrimPrefix(r.URL.Path, gr.Base)); r.Method == http.MethodGet && next != "" {
				target += "?next=" + next
			}
			seeOther(w, r, target)
			return
		}
		h(w, r, gr)
	}
}

// pickName is a member with their disc, as the status lines show them: the invitation's unclaimed ones, « Réglages »'s all.
type pickName struct {
	store.Member
	person
}

type joinPage struct {
	*groupRequest
	Next      string // group-relative page to return to after joining
	Members   []pickName
	MaxRunes  int
	Name      string        // refilled first-name field
	Error     string        // validation error on Name
	Taken     *store.Member // existing member whose name was typed again, or claimed meanwhile
	CodeFirst bool          // the code section first: this browser's old cookie named a claimed member
	CodeError string        // why the typed device code was refused
	Join      string        // one-time value of this render: a join replaying it signs in again (lost response)
	Confirm   *pickName     // the free name tapped in the list, asked again before claiming it
	pick      int64
}

// nextPage keeps only a group page that can be opened by a link as the invitation's return target, so it cannot redirect elsewhere.
var nextPage = regexp.MustCompile(`^/(concerts/(new|[0-9]+(/edit)?)|news|mine|listings|search|feedback)$`)

func validNext(v string) string {
	if nextPage.MatchString(v) {
		return v
	}
	return ""
}

// invitation renders the group's invitation: its unclaimed names, a new name and a device code.
func (s *server) invitation(w http.ResponseWriter, r *http.Request, status int, p *joinPage) {
	ms, err := s.store.Members(r.Context(), p.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	discs := newRoster(ms)
	for _, m := range ms {
		if m.AccountID == 0 {
			n := pickName{m, discs[m.ID]}
			p.Members = append(p.Members, n)
			if m.ID == p.pick {
				p.Confirm = &n
			}
		}
	}
	p.MaxRunes, p.CodeFirst, p.Join = maxNameRunes, p.codeFirst, rand.Text()
	if p.Error != "" || p.Taken != nil || p.CodeError != "" {
		p.Notice = "Erreur"
	}
	s.render(w, r, status, "join", p)
}

// join handles the invitation: name buttons send pick (a free member, asked again), its confirmation and
// « C'est moi » send member_id, the name form sends name. The browser's account, or a new one with this
// browser as its device, takes the member.
func (s *server) join(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	next := validNext(r.PostForm.Get("next"))
	if gr.Me != nil { // a replayed join
		seeOther(w, r, gr.Base+next)
		return
	}
	p := &joinPage{groupRequest: gr, Next: next}
	join := r.PostForm.Get("join")
	// A tapped name only asks « Tu es bien … ? »: a claimed name is locked, so a wrong tap needs the operator.
	if v := r.PostForm.Get("pick"); v != "" {
		id, _ := strconv.ParseInt(v, 10, 64)
		m, err := s.store.Member(r.Context(), gr.Group.ID, id)
		switch {
		case errors.Is(err, store.ErrNotFound):
			seeOther(w, r, gr.Base+next)
		case err != nil:
			s.fail(w, r, err)
		case m.AccountID != 0:
			s.taken(w, r, p, m)
		default:
			p.pick = id
			s.invitation(w, r, http.StatusOK, p)
		}
		return
	}
	if v := r.PostForm.Get("member_id"); v != "" {
		id, _ := strconv.ParseInt(v, 10, 64)
		var token string
		var err error
		if gr.device == nil {
			token, err = s.store.ClaimMemberSignIn(r.Context(), gr.Group.ID, id, join)
		} else {
			_, err = s.store.ClaimMember(r.Context(), gr.Group.ID, id, gr.device.AccountID)
		}
		switch {
		case errors.Is(err, store.ErrTaken):
			m, err := s.store.Member(r.Context(), gr.Group.ID, id)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			s.taken(w, r, p, m)
		case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrHasMember):
			seeOther(w, r, gr.Base+next)
		case err != nil:
			s.fail(w, r, err)
		default:
			s.signIn(w, r, gr, token, next)
		}
		return
	}

	p.Name = r.PostForm.Get("name")
	name, ok := CleanName(p.Name)
	if !ok {
		p.Error = fmt.Sprintf("Indique un nom de 1 à %d caractères, commençant par une lettre ou un chiffre.", maxNameRunes)
		s.invitation(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	var m store.Member
	var token string
	var err error
	if gr.device == nil {
		m, token, err = s.store.CreateMemberSignIn(r.Context(), gr.Group.ID, name, join)
	} else {
		m, err = s.store.CreateMember(r.Context(), gr.Group.ID, name, gr.device.AccountID)
	}
	switch {
	case errors.Is(err, store.ErrDuplicate):
		p.Taken, p.Name = &m, suggestion(m.Name)
		s.invitation(w, r, http.StatusUnprocessableEntity, p)
	case errors.Is(err, store.ErrLimit):
		p.Error = fmt.Sprintf("Le groupe est complet (%d membres au plus).", store.MaxMembers)
		s.invitation(w, r, http.StatusUnprocessableEntity, p)
	case errors.Is(err, store.ErrHasMember):
		seeOther(w, r, gr.Base+next)
	case err != nil:
		s.fail(w, r, err)
	default:
		s.signIn(w, r, gr, token, next)
	}
}

// taken shows the invitation for a tapped name claimed meanwhile.
func (s *server) taken(w http.ResponseWriter, r *http.Request, p *joinPage, m store.Member) {
	p.Taken, p.Name = &m, suggestion(m.Name)
	s.invitation(w, r, http.StatusUnprocessableEntity, p)
}

// suggestion refills the name field with a taken name, ready for an initial.
func suggestion(name string) string {
	if utf8.RuneCountInString(name) < maxNameRunes {
		name += " "
	}
	return name
}

// signIn ends a join: a browser without device gets token, its new account's device, then goes to the page
// asked for, with the Welcome banner since the join created the account.
func (s *server) signIn(w http.ResponseWriter, r *http.Request, gr *groupRequest, token, next string) {
	target := gr.Base + next
	if token != "" {
		s.setAccountCookie(w, token, cookieMaxAge)
		target = withWelcome(target)
	}
	seeOther(w, r, target)
}

// seeOther answers 303 (Post/Redirect/Get, or to the invitation). Every target is built from
// groupRequest.Base, the path of a secret that matched a group, never from raw input.
// An htmx request gets HX-Redirect instead: it would follow a 303 silently and
// swap the whole target page into the fragment.
func seeOther(w http.ResponseWriter, r *http.Request, target string) {
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", target)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther) //nolint:gosec // G710: see above
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }
