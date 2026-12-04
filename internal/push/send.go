package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strings"
	"time"

	"concerts/internal/prefill"
)

// MaxEndpoint bounds a subscription's endpoint URL.
const MaxEndpoint = 1024

// pushHosts are the push services browsers use; the server calls no other host.
var pushHosts = []struct {
	host   string
	suffix bool // any subdomain of host
}{
	{"fcm.googleapis.com", false},                // Chrome, Edge on Android, Samsung Internet
	{"updates.push.services.mozilla.com", false}, // Firefox
	{"push.apple.com", true},                     // Safari, iPhone home-screen apps
	{"notify.windows.com", true},                 // Edge on Windows
}

// CheckSubscription validates what a browser's PushSubscription gives: an https endpoint on a
// known push service, without credentials or port, and keys that parse.
func CheckSubscription(endpoint string, p256dh, auth []byte) error {
	u, err := neturl.Parse(endpoint)
	switch {
	case len(endpoint) > MaxEndpoint:
		return errors.New("endpoint too long")
	case err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Opaque != "" || u.Fragment != "":
		return errors.New("endpoint: want https://host/path")
	case !knownHost(u.Host):
		return fmt.Errorf("endpoint host %q: not a known push service", u.Host)
	case len(auth) != 16:
		return errors.New("auth: want 16 bytes")
	}
	if _, err := ecdh.P256().NewPublicKey(p256dh); err != nil {
		return fmt.Errorf("p256dh: %w", err)
	}
	return nil
}

func knownHost(host string) bool {
	host = strings.ToLower(host)
	for _, h := range pushHosts {
		if host == h.host || h.suffix && strings.HasSuffix(host, "."+h.host) {
			return true
		}
	}
	return false
}

// Outcome is what to do with a subscription after a send.
type Outcome int

const (
	Sent     Outcome = iota // delivered to the push service
	Gone                    // the subscription no longer exists: delete it
	Rejected                // the push service refused this message: drop it
	Retry                   // try again at the next run
)

// Sender posts encrypted messages to push services.
type Sender struct {
	Client  *http.Client
	Key     Key
	Subject string // VAPID contact: the app's base URL
	Now     func() time.Time
	// salt and ephemeral key, random unless a test sets them
	rand func() ([]byte, *ecdh.PrivateKey)
}

// NewClient returns the HTTP client for push services: prefill's dial checks (public addresses,
// ports 80 and 443), no redirects, a short timeout.
func NewClient() *http.Client {
	return &http.Client{
		Timeout:       10 * time.Second,
		Transport:     prefill.NewClient().Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

const (
	ttl       = 24 * time.Hour // how long a push service keeps a message for an offline device
	maxAnswer = 4 << 10        // what is read of a push service's answer
)

// Send encrypts payload for the subscription and posts it. Errors name the endpoint's host
// only: its path is a capability.
func (s *Sender) Send(ctx context.Context, endpoint string, p256dh, auth, payload []byte) (Outcome, error) {
	u, err := neturl.Parse(endpoint)
	if err != nil {
		return Gone, errors.New("unparsable endpoint")
	}
	host := u.Host
	salt, eph := s.randomness()
	body, err := encrypt(payload, p256dh, auth, salt, eph)
	if errors.Is(err, errTooLarge) {
		return Rejected, fmt.Errorf("push to %s: %w", host, err)
	}
	if err != nil {
		return Gone, fmt.Errorf("push to %s: %w", host, err) // keys that never worked
	}
	vapid, err := s.Key.authorization(u.Scheme+"://"+u.Host, s.Subject, s.Now().Add(12*time.Hour))
	if err != nil {
		return Retry, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Gone, fmt.Errorf("push to %s: bad request", host)
	}
	req.Header.Set("Authorization", vapid)
	req.Header.Set("TTL", fmt.Sprint(int(ttl.Seconds())))
	req.Header.Set("Urgency", "normal")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := s.Client.Do(req)
	if err != nil {
		if ue := (*neturl.Error)(nil); errors.As(err, &ue) {
			err = ue.Err // its message holds the whole URL
		}
		return Retry, fmt.Errorf("push to %s: %w", host, err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer)) // lets the connection be reused
	_ = resp.Body.Close()
	switch c := resp.StatusCode; {
	case c >= 200 && c < 300: // 201 Created, in practice
		return Sent, nil
	// Not 403: Apple and FCM also send it for this server's VAPID token (a clock or claim fault),
	// which would delete every subscription in one run.
	case c == http.StatusNotFound || c == http.StatusGone:
		return Gone, fmt.Errorf("push to %s: status %d", host, c)
	case c == http.StatusTooManyRequests || c >= 500:
		return Retry, fmt.Errorf("push to %s: status %d", host, c)
	default:
		return Rejected, fmt.Errorf("push to %s: status %d", host, c)
	}
}

func (s *Sender) randomness() ([]byte, *ecdh.PrivateKey) {
	if s.rand != nil {
		return s.rand()
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)                       // never fails, see crypto/rand.Read
	k, _ := ecdh.P256().GenerateKey(rand.Reader) // likewise
	return salt, k
}
