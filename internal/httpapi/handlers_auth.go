package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pulsarsoftwares/docyard/internal/auth"
	"github.com/pulsarsoftwares/docyard/internal/db"
	"github.com/pulsarsoftwares/docyard/internal/projects"
)

func (a *App) handleRegister(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		FullName string `json:"full_name"`
		OrgName  string `json:"org_name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if email == "" || !strings.Contains(email, "@") || len(body.Password) < 8 || strings.TrimSpace(body.FullName) == "" {
		writeErr(w, http.StatusBadRequest, "valid email, full_name, and password (min 8 chars) are required")
		return
	}
	orgName := strings.TrimSpace(body.OrgName)
	if orgName == "" {
		orgName = strings.Split(email, "@")[0] + " Docs"
	}
	orgSlug := projects.NormalizeSlug(orgName)
	if orgSlug == "" {
		orgSlug = "org"
	}
	pwHash, err := auth.HashPassword(body.Password)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to hash password")
		return
	}

	orgID := uuid.New()
	userID := uuid.New()
	uniqueSlug := orgSlug + "-" + orgID.String()[:6]

	err = db.WithTx(r.Context(), a.pool, db.Scope{ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO organizations (id, name, slug) VALUES ($1, $2, $3)
		`, orgID, orgName, uniqueSlug); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO users (id, email, password_hash, full_name) VALUES ($1, $2, $3, $4)
		`, userID, email, pwHash, strings.TrimSpace(body.FullName)); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `
			INSERT INTO organization_members (organization_id, user_id, role) VALUES ($1, $2, 'owner')
		`, orgID, userID)
		return err
	})
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			writeErr(w, http.StatusConflict, "an account with this email already exists")
			return
		}
		writeErr(w, http.StatusInternalServerError, "failed to create account")
		return
	}

	rawToken, csrf, err := auth.CreateSession(r.Context(), a.pool, orgID, userID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	auth.SetSessionCookie(w, rawToken, a.cfg.CookieSecure)
	writeJSON(w, http.StatusCreated, map[string]any{
		"user": map[string]any{
			"id":              userID,
			"email":           email,
			"full_name":       strings.TrimSpace(body.FullName),
			"organization_id": orgID,
			"role":            "owner",
		},
		"csrf_token": csrf,
	})
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))

	var userID, orgID uuid.UUID
	var pwHash, fullName, role string
	err := db.WithTx(r.Context(), a.pool, db.Scope{ActorType: db.ActorSystem}, true, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			SELECT u.id, u.password_hash, u.full_name, m.organization_id, m.role
			FROM users u
			JOIN organization_members m ON m.user_id = u.id
			WHERE u.email = $1
			LIMIT 1
		`, email).Scan(&userID, &pwHash, &fullName, &orgID, &role)
	})
	if err != nil || !auth.VerifyPassword(body.Password, pwHash) {
		writeErr(w, http.StatusUnauthorized, "invalid email or password")
		return
	}

	rawToken, csrf, err := auth.CreateSession(r.Context(), a.pool, orgID, userID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	auth.SetSessionCookie(w, rawToken, a.cfg.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":              userID,
			"email":           email,
			"full_name":       fullName,
			"organization_id": orgID,
			"role":            role,
		},
		"csrf_token": csrf,
	})
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.SessionCookieName); err == nil && c.Value != "" {
		_ = auth.DeleteSession(r.Context(), a.pool, c.Value)
	}
	auth.ClearSessionCookie(w, a.cfg.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var orgName, orgSlug string
	_ = db.WithTx(r.Context(), a.pool, db.Scope{OrganizationID: p.OrganizationID, ActorType: db.ActorSystem}, true, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `SELECT name, slug FROM organizations WHERE id = $1`, p.OrganizationID).Scan(&orgName, &orgSlug)
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":                p.UserID,
			"email":             p.Email,
			"full_name":         p.FullName,
			"organization_id":   p.OrganizationID,
			"organization_name": orgName,
			"organization_slug": orgSlug,
			"role":              p.Role,
		},
		"csrf_token": p.CSRFToken,
	})
}

func (a *App) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	scope := db.Scope{OrganizationID: p.OrganizationID, ActorType: db.ActorMember, UserID: p.UserID, Role: p.Role}
	type apiKeyItem struct {
		ID         uuid.UUID  `json:"id"`
		Name       string     `json:"name"`
		KeyPrefix  string     `json:"key_prefix"`
		Scopes     []string   `json:"scopes"`
		LastUsedAt *time.Time `json:"last_used_at,omitempty"`
		CreatedAt  time.Time  `json:"created_at"`
	}
	items := []apiKeyItem{}
	err := db.WithTx(r.Context(), a.pool, scope, true, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, name, key_prefix, scopes, last_used_at, created_at
			FROM api_keys
			ORDER BY created_at DESC
		`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it apiKeyItem
			if err := rows.Scan(&it.ID, &it.Name, &it.KeyPrefix, &it.Scopes, &it.LastUsedAt, &it.CreatedAt); err != nil {
				return err
			}
			items = append(items, it)
		}
		return rows.Err()
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to list api keys")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *App) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if p.Role != "owner" && p.Role != "admin" {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	var body struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeErr(w, http.StatusBadRequest, "api key name is required")
		return
	}
	if len(body.Scopes) == 0 {
		body.Scopes = []string{"projects:read", "projects:write", "deployments:write", "analytics:read"}
	}
	tok, err := auth.RandomToken(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to generate key")
		return
	}
	rawKey := "dy_live_" + tok
	prefix := rawKey[:14]
	scope := db.Scope{OrganizationID: p.OrganizationID, ActorType: db.ActorMember, UserID: p.UserID, Role: p.Role}
	var keyID uuid.UUID
	err = db.WithTx(r.Context(), a.pool, scope, false, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			INSERT INTO api_keys (organization_id, created_by, name, key_prefix, key_hash, scopes)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id
		`, p.OrganizationID, p.UserID, strings.TrimSpace(body.Name), prefix, auth.HashToken(rawKey), body.Scopes).Scan(&keyID)
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to create api key")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         keyID,
		"name":       strings.TrimSpace(body.Name),
		"key_prefix": prefix,
		"token":      rawKey,
		"scopes":     body.Scopes,
	})
}

func (a *App) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if p.Role != "owner" && p.Role != "admin" {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	keyID, err := uuid.Parse(chi.URLParam(r, "key_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid key_id")
		return
	}
	scope := db.Scope{OrganizationID: p.OrganizationID, ActorType: db.ActorMember, UserID: p.UserID, Role: p.Role}
	err = db.WithTx(r.Context(), a.pool, scope, false, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `DELETE FROM api_keys WHERE id = $1`, keyID)
		return err
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to revoke api key")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	return dec.Decode(dst)
}

func (a *App) signPortalUnlockCookie(projectID uuid.UUID) string {
	mac := hmac.New(sha256.New, a.portalSecret)
	mac.Write([]byte(projectID.String()))
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *App) verifyPortalUnlockCookie(r *http.Request, projectID uuid.UUID) bool {
	c, err := r.Cookie("dy_portal_" + projectID.String())
	if err != nil || c.Value == "" {
		return false
	}
	expected := a.signPortalUnlockCookie(projectID)
	return hmac.Equal([]byte(c.Value), []byte(expected))
}
