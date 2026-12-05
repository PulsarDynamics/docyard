package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pulsarsoftwares/docyard/internal/auth"
	"github.com/pulsarsoftwares/docyard/internal/db"
	"github.com/pulsarsoftwares/docyard/internal/hubsso"
)

// hubUnusablePassword is the password hash of a user created by Hub sign-in: it is
// not an argon2id hash, so password sign-in never matches it.
const hubUnusablePassword = "!hub-sso"

var errHubOrgAmbiguous = errors.New("several organizations exist: set DOCYARD_HUB_ORG_SLUG")

type hubMember struct {
	UserID, OrgID    uuid.UUID
	Email, FullName  string
	Role             string
	OrgName, OrgSlug string
}

// handleHubLogin signs in the person the Pulsar Hub vouches for (POST /v1/auth/hub).
//
// The Hub's gateway adds a signed X-Pulsar-Hub-Assertion header; with
// DOCYARD_HUB_SSO_SECRET set, a valid assertion for "docyard" finds or creates the
// user and their organization membership, then starts a normal Studio session (the
// docyard_session cookie) and answers like GET /v1/auth/me. Without the secret the
// route answers 404, so a standalone Docyard behaves as before.
func (a *App) handleHubLogin(w http.ResponseWriter, r *http.Request) {
	if a.cfg.HubSSOSecret == "" {
		writeErr(w, http.StatusNotFound, "hub sign-in is not enabled")
		return
	}
	as, err := hubsso.FromRequest(r, []byte(a.cfg.HubSSOSecret), "docyard")
	if err != nil {
		msg := "sign in to the hub first"
		if !errors.Is(err, hubsso.ErrMissing) {
			msg = "the hub sign-in could not be verified"
		}
		writeErr(w, http.StatusUnauthorized, msg)
		return
	}

	m, err := a.provisionHubMember(r.Context(), as)
	if err != nil {
		if errors.Is(err, errHubOrgAmbiguous) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, "hub sign-in failed")
		return
	}

	rawToken, csrf, err := auth.CreateSession(r.Context(), a.pool, m.OrgID, m.UserID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	auth.SetSessionCookie(w, rawToken, a.cfg.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":                m.UserID,
			"email":             m.Email,
			"full_name":         m.FullName,
			"organization_id":   m.OrgID,
			"organization_name": m.OrgName,
			"organization_slug": m.OrgSlug,
			"role":              m.Role,
		},
		"csrf_token": csrf,
	})
}

// provisionHubMember finds or creates the user for a Hub assertion and their
// membership. The organization is DOCYARD_HUB_ORG_SLUG, else the user's existing
// one, else the only one; on a fresh install it is created. A new user gets an
// unusable password. A new member is the owner when the organization has nobody
// yet, an admin when the Hub says so, an editor otherwise; an existing member keeps
// their role. (Docyard has no suspended members.)
func (a *App) provisionHubMember(ctx context.Context, as hubsso.Assertion) (hubMember, error) {
	m := hubMember{Email: as.Email}
	err := db.WithTx(ctx, a.pool, db.Scope{ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		// The user.
		err := tx.QueryRow(ctx, `SELECT id, full_name FROM users WHERE lower(email) = $1`, as.Email).Scan(&m.UserID, &m.FullName)
		if errors.Is(err, pgx.ErrNoRows) {
			m.FullName = strings.TrimSpace(as.Name)
			if m.FullName == "" {
				m.FullName = strings.SplitN(as.Email, "@", 2)[0]
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO users (email, password_hash, full_name) VALUES ($1, $2, $3)
				ON CONFLICT (email) DO NOTHING
			`, as.Email, hubUnusablePassword, m.FullName)
			if err == nil {
				err = tx.QueryRow(ctx, `SELECT id, full_name FROM users WHERE email = $1`, as.Email).Scan(&m.UserID, &m.FullName)
			}
		}
		if err != nil {
			return err
		}

		// The organization.
		if slug := strings.TrimSpace(a.cfg.HubOrgSlug); slug != "" {
			err = tx.QueryRow(ctx, `SELECT id FROM organizations WHERE slug = $1`, slug).Scan(&m.OrgID)
		} else {
			err = tx.QueryRow(ctx, `
				SELECT organization_id FROM organization_members
				WHERE user_id = $1 ORDER BY created_at LIMIT 1
			`, m.UserID).Scan(&m.OrgID)
			if errors.Is(err, pgx.ErrNoRows) {
				var n int
				if err = tx.QueryRow(ctx, `SELECT count(*) FROM organizations`).Scan(&n); err != nil {
					return err
				}
				switch {
				case n == 1:
					err = tx.QueryRow(ctx, `SELECT id FROM organizations`).Scan(&m.OrgID)
				case n > 1:
					return errHubOrgAmbiguous
				default:
					err = pgx.ErrNoRows
				}
			}
		}
		if errors.Is(err, pgx.ErrNoRows) {
			// Nothing to join: only a fresh install gets an organization made for it.
			var n int
			if err = tx.QueryRow(ctx, `SELECT count(*) FROM organizations`).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return errors.New("hub organization not found: " + a.cfg.HubOrgSlug)
			}
			slug := strings.TrimSpace(a.cfg.HubOrgSlug)
			if slug == "" {
				slug = "pulsar"
			}
			_, err = tx.Exec(ctx, `INSERT INTO organizations (name, slug) VALUES ('Pulsar', $1) ON CONFLICT (slug) DO NOTHING`, slug)
			if err == nil {
				err = tx.QueryRow(ctx, `SELECT id FROM organizations WHERE slug = $1`, slug).Scan(&m.OrgID)
			}
		}
		if err != nil {
			return err
		}

		// The membership.
		err = tx.QueryRow(ctx, `
			SELECT role FROM organization_members WHERE organization_id = $1 AND user_id = $2
		`, m.OrgID, m.UserID).Scan(&m.Role)
		if errors.Is(err, pgx.ErrNoRows) {
			var empty bool
			if err = tx.QueryRow(ctx, `
				SELECT NOT EXISTS (SELECT 1 FROM organization_members WHERE organization_id = $1)
			`, m.OrgID).Scan(&empty); err != nil {
				return err
			}
			role := "editor"
			switch {
			case empty:
				role = "owner"
			case as.Role == "admin":
				role = "admin"
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO organization_members (organization_id, user_id, role) VALUES ($1, $2, $3)
				ON CONFLICT (organization_id, user_id) DO NOTHING
			`, m.OrgID, m.UserID, role)
			if err == nil {
				err = tx.QueryRow(ctx, `
					SELECT role FROM organization_members WHERE organization_id = $1 AND user_id = $2
				`, m.OrgID, m.UserID).Scan(&m.Role)
			}
		}
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT name, slug FROM organizations WHERE id = $1`, m.OrgID).Scan(&m.OrgName, &m.OrgSlug)
	})
	return m, err
}
