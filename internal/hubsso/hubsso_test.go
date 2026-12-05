package hubsso

import (
	"errors"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSignVerify(t *testing.T) {
	secret := []byte("s3cret")
	now := time.Unix(1_800_000_000, 0)
	a := Assertion{Audience: "docyard", Subject: "u1", Email: " Berk@Example.com ", Name: "Berk", Role: "admin", IssuedAt: now.Unix(), Expires: now.Add(time.Minute).Unix()}
	v, err := Sign(secret, a)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(secret, "docyard", v, now)
	if err != nil || got.Email != "berk@example.com" || got.Role != "admin" || got.Issuer != "pulsar-hub" {
		t.Fatalf("verify: %+v %v", got, err)
	}
	cases := map[string]struct {
		secret, aud, value string
		at                 time.Time
		want               error
	}{
		"other product": {"s3cret", "workdeck", v, now, ErrAudience},
		"wrong secret":  {"nope", "docyard", v, now, ErrInvalid},
		"tampered":      {"s3cret", "docyard", "x" + v, now, ErrInvalid},
		"no signature":  {"s3cret", "docyard", v[:len(v)-65], now, ErrInvalid},
		"expired":       {"s3cret", "docyard", v, now.Add(2 * time.Minute), ErrExpired},
		"from future":   {"s3cret", "docyard", v, now.Add(-2 * time.Minute), ErrExpired},
		"missing":       {"s3cret", "docyard", "", now, ErrMissing},
		"no secret":     {"", "docyard", v, now, ErrInvalid},
	}
	for name, c := range cases {
		if _, err := Verify([]byte(c.secret), c.aud, c.value, c.at); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v want %v", name, err, c.want)
		}
	}
	long := a
	long.Expires = now.Add(time.Hour).Unix()
	lv, _ := Sign(secret, long)
	if _, err := Verify(secret, "docyard", lv, now); !errors.Is(err, ErrExpired) {
		t.Errorf("long-lived assertion accepted: %v", err)
	}
	noEmail := a
	noEmail.Email = ""
	nv, _ := Sign(secret, noEmail)
	if _, err := Verify(secret, "docyard", nv, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("assertion without email accepted: %v", err)
	}
}

func TestFromRequest(t *testing.T) {
	secret := []byte("s3cret")
	now := time.Now()
	v, err := Sign(secret, Assertion{Audience: "docyard", Email: "a@b.c", IssuedAt: now.Unix(), Expires: now.Add(time.Minute).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/auth/hub", nil)
	if _, err := FromRequest(r, secret, "docyard"); !errors.Is(err, ErrMissing) {
		t.Fatalf("no header: %v", err)
	}
	r.Header.Set(Header, v)
	if a, err := FromRequest(r, secret, "docyard"); err != nil || a.Email != "a@b.c" {
		t.Fatalf("with header: %+v %v", a, err)
	}
}
