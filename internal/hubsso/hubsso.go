// Package hubsso carries the signed-in Hub user to a product.
//
// The Hub's gateway adds X-Pulsar-Hub-Assertion to every request it forwards to a
// product. The value is "<payload>.<signature>": payload is base64url JSON
// (Assertion), signature is hex HMAC-SHA256 of the payload with the secret the Hub
// and the product share (HUB_SSO_SECRET). A product trusts it only when it has that
// secret set, and only for the audience that is its own id.
//
// Copied from pulsar-hub-api/internal/hubsso (keep the two in step). It has no
// dependencies outside the standard library.
package hubsso

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Header is the request header the gateway sets.
const Header = "X-Pulsar-Hub-Assertion"

// MaxAge is how long an assertion is valid after it was issued.
const MaxAge = 2 * time.Minute

// Assertion says who is signed in to the Hub.
type Assertion struct {
	Issuer   string   `json:"iss"` // always "pulsar-hub"
	Audience string   `json:"aud"` // the product id, e.g. "docyard"
	Subject  string   `json:"sub"` // stable id at the identity provider
	Email    string   `json:"email"`
	Name     string   `json:"name"`
	Groups   []string `json:"groups,omitempty"`
	// Role is the Hub's suggestion for a new member: "admin" for members of the
	// Hub admin group, otherwise "member". Products map it to their own roles.
	Role     string `json:"role"`
	IssuedAt int64  `json:"iat"`
	Expires  int64  `json:"exp"`
}

var (
	ErrMissing  = errors.New("hubsso: no assertion")
	ErrInvalid  = errors.New("hubsso: invalid assertion")
	ErrExpired  = errors.New("hubsso: assertion expired")
	ErrAudience = errors.New("hubsso: assertion is for another product")
)

// Sign returns the header value for a.
func Sign(secret []byte, a Assertion) (string, error) {
	if len(secret) == 0 {
		return "", errors.New("hubsso: empty secret")
	}
	a.Issuer = "pulsar-hub"
	raw, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + mac(secret, payload), nil
}

// Verify checks value and returns its assertion for audience.
func Verify(secret []byte, audience, value string, now time.Time) (Assertion, error) {
	var a Assertion
	if value == "" {
		return a, ErrMissing
	}
	if len(secret) == 0 {
		return a, ErrInvalid
	}
	payload, sig, ok := strings.Cut(value, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(mac(secret, payload))) {
		return a, ErrInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(raw, &a) != nil || a.Issuer != "pulsar-hub" || a.Email == "" {
		return Assertion{}, ErrInvalid
	}
	if a.Audience != audience {
		return Assertion{}, ErrAudience
	}
	t := now.Unix()
	if a.Expires < t || a.IssuedAt > t+60 || a.Expires-a.IssuedAt > int64(MaxAge/time.Second) {
		return Assertion{}, ErrExpired
	}
	a.Email = strings.ToLower(strings.TrimSpace(a.Email))
	return a, nil
}

// FromRequest verifies the assertion on r.
func FromRequest(r *http.Request, secret []byte, audience string) (Assertion, error) {
	return Verify(secret, audience, r.Header.Get(Header), time.Now())
}

func mac(secret []byte, payload string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}
