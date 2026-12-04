package push

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// subscriber is a browser's side of a subscription: it decrypts what the push service relays.
type subscriber struct {
	private *ecdh.PrivateKey
	auth    []byte
}

func newSubscriber(t *testing.T) subscriber {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return subscriber{k, auth}
}

func (s subscriber) p256dh() []byte { return s.private.PublicKey().Bytes() }

// decrypt undoes encrypt, as RFC 8291 has the browser do it.
func (s subscriber) decrypt(body []byte) ([]byte, error) {
	if len(body) < headerSize || binary.BigEndian.Uint32(body[16:20]) != recordSize || body[20] != 65 {
		return nil, errors.New("bad header")
	}
	salt, asPublic := body[:16], body[21:86]
	as, err := ecdh.P256().NewPublicKey(asPublic)
	if err != nil {
		return nil, err
	}
	shared, err := s.private.ECDH(as)
	if err != nil {
		return nil, err
	}
	prkKey, _ := hkdf.Extract(sha256.New, shared, s.auth)
	ikm, _ := hkdf.Expand(sha256.New, prkKey, "WebPush: info\x00"+string(s.p256dh())+string(asPublic), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[headerSize:], nil)
	if err != nil {
		return nil, err
	}
	if len(plain) == 0 || plain[len(plain)-1] != 0x02 {
		return nil, errors.New("no last-record delimiter")
	}
	return plain[:len(plain)-1], nil
}

func testSender(t *testing.T, client *http.Client) *Sender {
	t.Helper()
	k, err := ParseKey(NewKey())
	if err != nil {
		t.Fatal(err)
	}
	return &Sender{Client: client, Key: k, Subject: "https://concerts.example.com",
		Now: func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) }}
}

func TestSendRoundTrip(t *testing.T) {
	t.Parallel()
	sub := newSubscriber(t)
	var (
		mu   sync.Mutex
		got  []byte
		hdrs http.Header
	)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		plain, err := sub.decrypt(b)
		if err != nil {
			t.Error(err)
		}
		mu.Lock()
		got, hdrs = plain, r.Header
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	s := testSender(t, srv.Client())
	out, err := s.Send(context.Background(), srv.URL+"/push/abc", sub.p256dh(), sub.auth, []byte(`{"title":"Potes"}`))
	if out != Sent || err != nil {
		t.Fatalf("Send = %v, %v", out, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if string(got) != `{"title":"Potes"}` {
		t.Fatalf("decrypted %q", got)
	}
	if hdrs.Get("TTL") != "86400" || hdrs.Get("Content-Encoding") != "aes128gcm" || hdrs.Get("Urgency") != "normal" ||
		!strings.HasPrefix(hdrs.Get("Authorization"), "vapid t=") {
		t.Fatalf("headers %v", hdrs)
	}
}

func TestSendOutcomes(t *testing.T) {
	t.Parallel()
	sub := newSubscriber(t)
	for _, tc := range []struct {
		status int
		want   Outcome
	}{
		{201, Sent}, {404, Gone}, {410, Gone}, {403, Rejected}, {400, Rejected}, {413, Rejected},
		{429, Retry}, {500, Retry}, {503, Retry}, {301, Rejected},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "https://elsewhere.example/")
			w.WriteHeader(tc.status)
		}))
		s := testSender(t, srv.Client())
		s.Client.CheckRedirect = NewClient().CheckRedirect
		out, err := s.Send(context.Background(), srv.URL+"/secret-path", sub.p256dh(), sub.auth, []byte("x"))
		srv.Close()
		if out != tc.want || (err != nil && strings.Contains(err.Error(), "secret-path")) {
			t.Errorf("status %d: Send = %v, %v; want %v, host-only error", tc.status, out, err, tc.want)
		}
	}

	// Network errors retry, and name the host only.
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	url := srv.URL + "/secret-path"
	srv.Close()
	out, err := testSender(t, http.DefaultClient).Send(context.Background(), url, sub.p256dh(), sub.auth, []byte("x"))
	if out != Retry || err == nil || strings.Contains(err.Error(), "secret-path") {
		t.Errorf("closed server: Send = %v, %v", out, err)
	}

	// A payload over one record is refused before any request.
	out, err = testSender(t, http.DefaultClient).Send(context.Background(), url, sub.p256dh(), sub.auth, make([]byte, recordSize))
	if out != Rejected || err == nil {
		t.Errorf("oversized payload: Send = %v, %v; want Rejected (the message dropped, not the subscription)", out, err)
	}
}

func TestCheckSubscription(t *testing.T) {
	t.Parallel()
	sub := newSubscriber(t)
	key, auth := sub.p256dh(), sub.auth
	for _, tc := range []struct {
		endpoint  string
		key, auth []byte
		ok        bool
	}{
		{"https://fcm.googleapis.com/fcm/send/abc", key, auth, true},
		{"https://web.push.apple.com/QGx", key, auth, true},
		{"https://wns2-par02p.notify.windows.com/w/?token=x", key, auth, true},
		{"https://updates.push.services.mozilla.com/wpush/v2/x", key, auth, true},
		{"http://fcm.googleapis.com/fcm/send/abc", key, auth, false},
		{"https://evil.example/fcm", key, auth, false},
		{"https://push.apple.com.evil.example/x", key, auth, false},
		{"https://fcm.googleapis.com:8443/x", key, auth, false},
		{"https://u:p@fcm.googleapis.com/x", key, auth, false},
		{"https://fcm.googleapis.com/" + strings.Repeat("a", MaxEndpoint), key, auth, false},
		{"https://fcm.googleapis.com/x", []byte("bad"), auth, false},
		{"https://fcm.googleapis.com/x", key, auth[:15], false},
	} {
		if err := CheckSubscription(tc.endpoint, tc.key, tc.auth); (err == nil) != tc.ok {
			t.Errorf("CheckSubscription(%.60q) = %v, want ok %v", tc.endpoint, err, tc.ok)
		}
	}
}
