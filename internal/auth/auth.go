package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/db"
	"golang.org/x/crypto/argon2"
)

const SessionCookieName = "docyard_session"

type Principal struct {
	UserID         uuid.UUID
	OrganizationID uuid.UUID
	Email          string
	FullName       string
	Role           string
	CSRFToken      string
	IsAPIKey       bool
	Scopes         []string
}

func (p Principal) HasScope(scope string) bool {
	if !p.IsAPIKey {
		return true
	}
	for _, s := range p.Scopes {
		if s == scope || s == "*" {
			return true
		}
	}
	return false
}

func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, 32)
	return fmt.Sprintf("$argon2id$v=19$m=65536,t=3,p=2$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func RandomToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func CreateSession(ctx context.Context, pool *pgxpool.Pool, orgID, userID uuid.UUID) (rawToken string, csrf string, err error) {
	rawToken, err = RandomToken(32)
	if err != nil {
		return "", "", err
	}
	csrf, err = RandomToken(24)
	if err != nil {
		return "", "", err
	}
	err = db.WithTx(ctx, pool, db.Scope{OrganizationID: orgID, ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO sessions (organization_id, user_id, token_hash, csrf_token, expires_at)
			VALUES ($1, $2, $3, $4, $5)
		`, orgID, userID, HashToken(rawToken), csrf, time.Now().Add(7*24*time.Hour))
		return err
	})
	return rawToken, csrf, err
}

func DeleteSession(ctx context.Context, pool *pgxpool.Pool, rawToken string) error {
	return db.WithTx(ctx, pool, db.Scope{ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, HashToken(rawToken))
		return err
	})
}

func AuthenticateRequest(ctx context.Context, pool *pgxpool.Pool, r *http.Request) (*Principal, error) {
	// 1. Check Bearer API Key first
	if authHdr := r.Header.Get("Authorization"); strings.HasPrefix(authHdr, "Bearer ") {
		rawKey := strings.TrimSpace(strings.TrimPrefix(authHdr, "Bearer "))
		if !strings.HasPrefix(rawKey, "dy_live_") {
			return nil, errors.New("invalid api key prefix")
		}
		var p Principal
		err := db.WithTx(ctx, pool, db.Scope{ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
			var id uuid.UUID
			err := tx.QueryRow(ctx, `
				SELECT id, organization_id, scopes
				FROM api_keys
				WHERE key_hash = $1
			`, HashToken(rawKey)).Scan(&id, &p.OrganizationID, &p.Scopes)
			if err != nil {
				return err
			}
			_, _ = tx.Exec(ctx, `UPDATE api_keys SET last_used_at = now() WHERE id = $1`, id)
			p.IsAPIKey = true
			p.Role = "admin"
			return nil
		})
		if err != nil {
			return nil, errors.New("invalid api key")
		}
		return &p, nil
	}

	// 2. Session Cookie
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil, errors.New("missing session")
	}
	var p Principal
	err = db.WithTx(ctx, pool, db.Scope{ActorType: db.ActorSystem}, true, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT s.user_id, s.organization_id, u.email, u.full_name, m.role, s.csrf_token
			FROM sessions s
			JOIN users u ON u.id = s.user_id
			JOIN organization_members m ON m.organization_id = s.organization_id AND m.user_id = s.user_id
			WHERE s.token_hash = $1 AND s.expires_at > now()
		`, HashToken(cookie.Value)).Scan(&p.UserID, &p.OrganizationID, &p.Email, &p.FullName, &p.Role, &p.CSRFToken)
	})
	if err != nil {
		return nil, errors.New("invalid or expired session")
	}

	// Enforce CSRF token on mutating session requests
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		got := r.Header.Get("X-CSRF-Token")
		if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(p.CSRFToken)) != 1 {
			return nil, errors.New("invalid csrf token")
		}
	}
	return &p, nil
}

func SetSessionCookie(w http.ResponseWriter, rawToken string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   7 * 24 * 3600,
	})
}

func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   -1,
	})
}

type ctxKey struct{}

func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

func PrincipalFromContext(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(*Principal)
	return p, ok && p != nil
}
