// Package push sends Web Push notifications: payload encryption (RFC 8291), VAPID (RFC 8292),
// the push services' answers, and the notify run that turns a group's events into messages.
package push

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"concerts/internal/store"
)

// recordSize is the one record's size in the aes128gcm header; a message fits in one.
const recordSize = 4096

// encrypt encrypts plaintext for a subscription's keys (RFC 8291) as one aes128gcm record,
// from salt (16 bytes) and the sender's ephemeral key, both random but for tests.
func encrypt(plaintext, uaPublic, authSecret, salt []byte, asPrivate *ecdh.PrivateKey) ([]byte, error) {
	ua, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, fmt.Errorf("p256dh: %w", err)
	}
	if len(authSecret) != 16 || len(salt) != 16 {
		return nil, errors.New("auth secret and salt must be 16 bytes")
	}
	shared, err := asPrivate.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPublic := asPrivate.PublicKey().Bytes()

	prkKey, err := hkdf.Extract(sha256.New, shared, authSecret)
	if err != nil {
		return nil, err
	}
	keyInfo := "WebPush: info\x00" + string(uaPublic) + string(asPublic)
	ikm, err := hkdf.Expand(sha256.New, prkKey, keyInfo, 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(plaintext)+1+gcm.Overhead() > recordSize-headerSize {
		return nil, fmt.Errorf("%w: %d bytes", errTooLarge, len(plaintext))
	}

	out := make([]byte, 0, headerSize+len(plaintext)+1+gcm.Overhead())
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, 65) // key id length: an uncompressed P-256 point
	out = append(out, asPublic...)
	record := append(append([]byte{}, plaintext...), 0x02) // last record, no padding
	return gcm.Seal(out, nonce, record, nil), nil
}

// errTooLarge is a payload over one record: a message to drop, not a subscription.
var errTooLarge = errors.New("payload too large")

// headerSize is the aes128gcm header's: salt, record size, key id length, P-256 public key.
const headerSize = 16 + 4 + 1 + 65

// Key is the VAPID key pair that identifies this server to the push services (RFC 8292).
type Key struct {
	private *ecdsa.PrivateKey
	public  []byte // uncompressed P-256 point
}

// NewKey returns a fresh raw P-256 private key, for the store's PushKey.
func NewKey() []byte {
	k, _ := ecdh.P256().GenerateKey(rand.Reader) // never fails, see crypto/rand.Read
	return k.Bytes()
}

// ParseKey reads a raw P-256 private key, as NewKey makes them.
func ParseKey(raw []byte) (Key, error) {
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return Key{}, fmt.Errorf("VAPID key: %w", err)
	}
	pub, err := k.PublicKey.Bytes()
	if err != nil {
		return Key{}, err
	}
	return Key{k, pub}, nil
}

// LoadKey returns the stored VAPID key, created on first use.
func LoadKey(ctx context.Context, st *store.Store) (Key, error) {
	raw, err := st.PushKey(ctx, NewKey())
	if err != nil {
		return Key{}, err
	}
	return ParseKey(raw)
}

// Public is the public key as the browser's subscribe() takes it: base64url, no padding.
func (k Key) Public() string { return base64.RawURLEncoding.EncodeToString(k.public) }

// authorization is the VAPID Authorization header for a push service origin aud.
func (k Key) authorization(aud, sub string, exp time.Time) (string, error) {
	enc := base64.RawURLEncoding
	claims, err := json.Marshal(map[string]any{"aud": aud, "exp": exp.Unix(), "sub": sub})
	if err != nil {
		return "", err
	}
	input := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + enc.EncodeToString(claims)
	h := sha256.Sum256([]byte(input))
	// JWS wants r||s, 32 bytes each, not the ASN.1 of ecdsa.SignASN1.
	r, s, err := ecdsa.Sign(rand.Reader, k.private, h[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + input + "." + enc.EncodeToString(sig) + ", k=" + k.Public(), nil
}
