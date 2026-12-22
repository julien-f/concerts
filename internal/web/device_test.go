package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"concerts/internal/store"
)

var shownCode = regexp.MustCompile(`class="code">([0-9]{3})\x{202f}([0-9]{3})<`)

// newCode asks « Ajouter un appareil » on b's device and returns the code shown.
func (b *browser) newCode(t *testing.T, secret string) string {
	t.Helper()
	resp, body := b.post(t, "/g/"+secret+"/device/code", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("device code: status = %d; body:\n%s", resp.StatusCode, body)
	}
	m := shownCode.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no code shown:\n%s", body)
	}
	return m[1] + m[2]
}

// typeCode posts code on the invitation of secret.
func (b *browser) typeCode(t *testing.T, secret, code string) (*http.Response, string) {
	t.Helper()
	return b.post(t, "/g/"+secret+"/join/code", url.Values{"code": {code}})
}

func (ts *testServer) device(t *testing.T, b *browser) store.Device {
	t.Helper()
	d, err := ts.store.DeviceAccount(context.Background(), b.token(t))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSettingsPage(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	g := "/g/" + secret
	lea := ts.browser(t)
	body := lea.join(t, secret, "Léa")
	assertContains(t, body, `<a class="gear" href="`+g+`/settings" aria-label="Réglages"><svg`)

	// Alone in the group: the members' list holds Léa only.
	_, body = lea.get(t, g+"/settings")
	assertContains(t, body, "<title>Réglages · g · Sorties</title>", `<link rel="manifest" href="`+g+`/manifest.webmanifest">`, `action="`+g+`/device/code"`, `href="`+g+`/device/sign-out"`)
	if got := strings.Join(headings(body), " | "); got != "Notifications sur cet appareil | Mon agenda | Appareils | Membres du groupe | Aide | Se déconnecter" {
		t.Errorf("headings = %q", got)
	}
	assertOrder(t, body, "<h1>Réglages</h1>", "tu es Léa", `<section id="push" class="push panel" hidden`,
		// Off, the button says what it turns on, described by what one then receives.
		`<p id="push-what" data-push-what hidden>Reçois une notification la veille de tes sorties,`,
		`aria-describedby="push-what" hidden>Activer les notifications</button>`)
	if got := members(body); got != "Léa (toi)" {
		t.Errorf("members alone = %q", got)
	}
	// An unclaimed member (from before accounts) is listed too, in alphabetical order.
	if _, err := ts.store.CreateMember(context.Background(), 1, "Anna", 0); err != nil {
		t.Fatal(err)
	}
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	_, body = tom.get(t, g+"/settings")
	if got := members(body); got != "Anna | Léa | Tom (toi)" {
		t.Errorf("members = %q", got)
	}

	// The only device: the confirmation warns that coming back needs the organiser.
	_, body = lea.get(t, g+"/device/sign-out")
	assertContains(t, body, "C'est ton seul appareil\u202f: pour revenir, il faudra demander à l'organisateur du groupe.",
		`action="`+g+`/device/sign-out" data-sign-out`, `<a class="back" href="`+g+`/settings">← Annuler</a>`)

	// Without identity, all lead to the invitation.
	for _, path := range []string{"/settings", "/device/sign-out"} {
		if resp, _ := ts.browser(t).get(t, g+path); location(t, resp) != g {
			t.Errorf("GET %s without identity: Location = %q, want %q", path, location(t, resp), g)
		}
	}
	if resp, _ := ts.browser(t).post(t, g+"/device/code", nil); location(t, resp) != g {
		t.Errorf("code without identity: Location = %q", location(t, resp))
	}
}

// members lists « Membres du groupe »'s names, without their discs.
func members(body string) string {
	_, list, _ := strings.Cut(body, `<ul class="names members"`)
	list, _, _ = strings.Cut(list, "</ul>")
	var names []string
	for _, m := range regexp.MustCompile(`</span>([^<]*)</li>`).FindAllStringSubmatch(list, -1) {
		names = append(names, m[1])
	}
	return strings.Join(names, " | ")
}

// TestFormerDevicePaths: « Cet appareil » and « Ce n'est pas moi » lead to « Réglages », a visitor on to the invitation.
func TestFormerDevicePaths(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	for _, b := range []*browser{lea, ts.browser(t)} {
		resp, _ := b.get(t, g+"/device?account=new")
		if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusMovedPermanently || loc != g+"/settings?account=new" {
			t.Errorf("GET /device: %d to %q, want 301 to %s/settings?account=new", resp.StatusCode, loc, g)
		}
	}
	// A stale « Ce n'est pas moi » deletes nothing.
	resp, _ := lea.post(t, g+"/logout", nil)
	if resp.StatusCode != http.StatusSeeOther || location(t, resp) != g+"/settings" {
		t.Errorf("POST /logout: %d to %q, want 303 to %s/settings", resp.StatusCode, location(t, resp), g)
	}
	_, body := lea.get(t, g+"/settings")
	assertContains(t, body, "tu es Léa")
}

// TestDeviceCode: a code from one device signs another in, once, within 10 minutes, in a group of its account.
func TestDeviceCode(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	other := ts.newGroup(t, "other")
	g := "/g/" + secret
	lea := ts.browser(t)
	lea.join(t, secret, "Léa")

	resp, body := lea.post(t, g+"/device/code", nil)
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("code page: Cache-Control = %q, want no-store", cc)
	}
	// 20:00 UTC is 22:00 in Paris (summer).
	assertContains(t, body, "Valable jusqu'à 22\u00a0h\u00a010", "sur ce téléphone", "écran d'accueil")

	// Reloading makes another code: the first is dead.
	first := shownCode.FindStringSubmatch(body)
	code := lea.newCode(t, secret)
	if resp, _ := ts.browser(t).typeCode(t, secret, first[1]+first[2]); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("replaced code: status = %d, want 422", resp.StatusCode)
	}

	// Typed with spaces on another browser: a new device of Léa's account, back to the page asked for.
	phone := ts.browser(t)
	resp, _ = phone.post(t, g+"/join/code", url.Values{"code": {" " + code[:3] + " \u202f" + code[3:]}, "next": {"/news"}})
	if got := location(t, resp); got != g+"/news" {
		t.Fatalf("code: Location = %q, want %q", got, g+"/news")
	}
	if d := ts.device(t, phone); d.AccountID != ts.device(t, lea).AccountID || d.ID == ts.device(t, lea).ID {
		t.Errorf("phone's device = %+v, want a second device of Léa's account", d)
	}
	_, body = phone.get(t, g+"/settings")
	assertContains(t, body, "tu es Léa")

	// Reused, then wrong: refused on the invitation, the error tied to the field.
	for name, typed := range map[string]string{"reused": code, "wrong": "12345", "empty": ""} {
		resp, body := ts.browser(t).typeCode(t, secret, typed)
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s code: status = %d, want 422", name, resp.StatusCode)
		}
		assertContains(t, body, "<title>Erreur – ", `aria-invalid="true" aria-describedby="code-hint code-error"`, `id="code-error"`)
	}

	// In the URL only: refused, the code stays good.
	code = lea.newCode(t, secret)
	b := ts.browser(t)
	if resp, _ := b.post(t, g+"/join/code?code="+code, nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("code in the URL: status = %d, want 422", resp.StatusCode)
	}
	// Another group, where Léa's account has no member: refused, and still good here.
	if resp, _ := b.typeCode(t, other, code); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("code typed in another group: status = %d, want 422", resp.StatusCode)
	}
	if resp, _ := b.typeCode(t, secret, code); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("code after a wrong group: status = %d, want 303", resp.StatusCode)
	}

	// Expired at 10 minutes.
	code = lea.newCode(t, secret)
	ts.clock.Advance(10 * time.Minute)
	if resp, _ := ts.browser(t).typeCode(t, secret, code); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expired code: status = %d, want 422", resp.StatusCode)
	}
}

// TestDeviceCodeSignedIn: a browser signed in to another account leaves it, its push subscriptions with it.
func TestDeviceCodeSignedIn(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ctx := context.Background()
	secret := ts.newGroup(t, "g")
	other := ts.newGroup(t, "other")
	lea := ts.browser(t)
	lea.join(t, secret, "Léa")
	shared := ts.browser(t)
	shared.join(t, other, "Marc")
	if resp, _ := shared.post(t, "/g/"+other+"/push", subscription(t, "https://fcm.googleapis.com/fcm/send/marc")); resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode)
	}
	old := shared.token(t)

	if resp, _ := shared.typeCode(t, secret, lea.newCode(t, secret)); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("code: status = %d, want 303", resp.StatusCode)
	}
	if d := ts.device(t, shared); d.AccountID != ts.device(t, lea).AccountID {
		t.Errorf("device = %+v, want Léa's account", d)
	}
	if _, err := ts.store.DeviceAccount(ctx, old); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the old device: err = %v, want ErrNotFound", err)
	}
	if _, err := ts.store.GroupSubscription(ctx, 2, "https://fcm.googleapis.com/fcm/send/marc"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the old device's subscription: err = %v, want ErrNotFound", err)
	}
	_, body := shared.get(t, "/g/"+other)
	assertContains(t, body, "<h1>Rejoindre other</h1>")
}

// TestDeviceCodeLockout: 20 failures in 10 minutes close code entry in that group only, for 10 minutes.
func TestDeviceCodeLockout(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	other := ts.newGroup(t, "other")
	lea := ts.browser(t)
	lea.join(t, secret, "Léa")
	lea.join(t, other, "Léa")
	guesser := ts.browser(t)
	for i := range codeFailures {
		ts.clock.Advance(time.Second)
		if resp, _ := guesser.typeCode(t, secret, "00000"+string(rune('0'+i%10))); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("failure %d: status = %d, want 422", i+1, resp.StatusCode)
		}
	}
	code := lea.newCode(t, secret)
	resp, body := ts.browser(t).typeCode(t, secret, code)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("after %d failures: status = %d, want 429", codeFailures, resp.StatusCode)
	}
	assertContains(t, body, "Trop d&#39;essais, réessaie dans 10\u00a0minutes.")

	// Other groups are unaffected.
	if resp, _ := ts.browser(t).typeCode(t, other, lea.newCode(t, other)); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("another group: status = %d, want 303", resp.StatusCode)
	}

	ts.clock.Advance(codeWindow - time.Second)
	code = lea.newCode(t, secret)
	if resp, _ := ts.browser(t).typeCode(t, secret, code); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("just before 10 minutes: status = %d, want 429", resp.StatusCode)
	}
	ts.clock.Advance(time.Second)
	if resp, _ := ts.browser(t).typeCode(t, secret, code); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("after 10 minutes: status = %d, want 303", resp.StatusCode)
	}
}

// TestDeviceCodeLockoutConcurrent: guesses sent at once cannot outrun the limit: at most codeFailures reach the
// store, the others are refused.
func TestDeviceCodeLockoutConcurrent(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	const n = 3 * codeFailures
	statuses := make(chan int, n)
	var wg sync.WaitGroup
	for range n {
		b := ts.browser(t)
		wg.Go(func() {
			resp, _ := b.typeCode(t, secret, "000000")
			statuses <- resp.StatusCode
		})
	}
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for s := range statuses {
		counts[s]++
	}
	if counts[http.StatusUnprocessableEntity] > codeFailures || counts[http.StatusTooManyRequests] != n-counts[http.StatusUnprocessableEntity] {
		t.Errorf("statuses = %v, want at most %d wrong-code answers (422), the rest refused (429)", counts, codeFailures)
	}
}

// TestSignOut: signing out deletes this device only, with its push subscriptions of every group.
func TestSignOut(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ctx := context.Background()
	secret := ts.newGroup(t, "g")
	other := ts.newGroup(t, "other")
	g := "/g/" + secret
	lea := ts.browser(t)
	lea.join(t, secret, "Léa")
	lea.join(t, other, "Léa")
	phone := ts.browser(t)
	if resp, _ := phone.typeCode(t, secret, lea.newCode(t, secret)); resp.StatusCode != http.StatusSeeOther {
		t.Fatal(resp.StatusCode)
	}
	for _, s := range []string{secret, other} {
		if resp, _ := lea.post(t, "/g/"+s+"/push", subscription(t, "https://fcm.googleapis.com/fcm/send/lea")); resp.StatusCode != http.StatusOK {
			t.Fatal(resp.StatusCode)
		}
	}
	if resp, _ := phone.post(t, g+"/push", subscription(t, "https://fcm.googleapis.com/fcm/send/phone")); resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode)
	}

	_, body := lea.get(t, g+"/device/sign-out")
	assertContains(t, body, "Tes autres appareils restent connectés.")
	assertLacks(t, body, "seul appareil")

	// An old group cookie still naming a member is rewritten, so no migration signs the browser back in.
	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	lea.client.Jar.SetCookies(u, []*http.Cookie{{Name: "g2", Value: other + ".2", Path: "/"}}) //nolint:gosec // G124: the test server is plain http
	_, body = lea.postRedirect(t, g+"/device/sign-out", nil)
	assertContains(t, body, "<h1>Rejoindre g</h1>")
	if tok := lea.token(t); tok != "" {
		t.Errorf("account cookie %q kept", tok)
	}
	for _, c := range lea.client.Jar.Cookies(u) {
		if c.Name == "g2" && c.Value != other+"." {
			t.Errorf("g2 = %q, want %q", c.Value, other+".")
		}
	}
	_, body = lea.get(t, "/g/"+other)
	assertContains(t, body, "<h1>Rejoindre other</h1>")

	for _, id := range []int64{1, 2} {
		if _, err := ts.store.GroupSubscription(ctx, id, "https://fcm.googleapis.com/fcm/send/lea"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("group %d: the signed-out device's subscription: err = %v, want ErrNotFound", id, err)
		}
	}
	if _, err := ts.store.GroupSubscription(ctx, 1, "https://fcm.googleapis.com/fcm/send/phone"); err != nil {
		t.Errorf("the other device's subscription: %v", err)
	}

	// The phone stays signed in, now the last device.
	_, body = phone.get(t, g+"/device/sign-out")
	assertContains(t, body, "C'est ton seul appareil")
}
