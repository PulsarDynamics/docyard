package httpapi

import (
	"fmt"
	"html"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pulsarsoftwares/docyard/internal/analytics"
	"github.com/pulsarsoftwares/docyard/internal/auth"
	"github.com/pulsarsoftwares/docyard/internal/projects"
)

func (a *App) resolveSiteForRuntime(r *http.Request, projectParam, versionParam, hostParam string) (*projects.PublicResolvedSite, error) {
	if projectParam != "" {
		return a.projects.ResolvePublicBySlug(r.Context(), projectParam, versionParam)
	}
	host := hostParam
	if host == "" {
		host = r.Host
	}
	return a.projects.ResolvePublicByHostname(r.Context(), host)
}

func (a *App) isAuthorizedForSite(r *http.Request, site *projects.PublicResolvedSite) bool {
	switch site.Visibility {
	case "public":
		return true
	case "password":
		if a.verifyPortalUnlockCookie(r, site.ProjectID) {
			return true
		}
		if p, err := auth.AuthenticateRequest(r.Context(), a.pool, r); err == nil && p.OrganizationID == site.OrganizationID {
			return true
		}
		return false
	case "authenticated":
		p, err := auth.AuthenticateRequest(r.Context(), a.pool, r)
		return err == nil && p.OrganizationID == site.OrganizationID
	default:
		return false
	}
}

func (a *App) handlePublicSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	projectSlug := r.URL.Query().Get("project")
	versionSlug := r.URL.Query().Get("version")

	site, err := a.resolveSiteForRuntime(r, projectSlug, versionSlug, r.Host)
	if err != nil || site.DeploymentID == uuid.Nil {
		writeJSON(w, http.StatusOK, map[string]any{"query": q, "results": []any{}})
		return
	}
	if !a.isAuthorizedForSite(r, site) {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}

	hits, err := a.search.Query(r.Context(), site.OrganizationID, site.ProjectID, site.VersionID, site.DeploymentID, site.VersionSlug, q, 12)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "search query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"query":   q,
		"results": hits,
	})
}

func (a *App) handleAnalyticsEvent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProjectSlug string `json:"project_slug"`
		Host        string `json:"host"`
		VersionSlug string `json:"version_slug"`
		EventType   string `json:"event_type"`
		PagePath    string `json:"page_path"`
		APIEndpoint string `json:"api_endpoint"`
		HelpfulVote *int16 `json:"helpful_vote"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid event payload")
		return
	}
	site, err := a.resolveSiteForRuntime(r, body.ProjectSlug, body.VersionSlug, body.Host)
	if err != nil {
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
		return
	}
	_ = a.analytics.RecordEvent(r.Context(), analytics.EventInput{
		OrganizationID: site.OrganizationID,
		ProjectID:      site.ProjectID,
		VersionSlug:    site.VersionSlug,
		EventType:      body.EventType,
		PagePath:       body.PagePath,
		APIEndpoint:    body.APIEndpoint,
		HelpfulVote:    body.HelpfulVote,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (a *App) handleTLSCheck(w http.ResponseWriter, r *http.Request) {
	domain := r.URL.Query().Get("domain")
	if a.domains.IsDomainAllowedForTLS(r.Context(), domain) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
		return
	}
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte("domain not verified"))
}

func (a *App) handlePortalUnlock(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid form")
		return
	}
	projectSlug := r.FormValue("project_slug")
	password := r.FormValue("password")
	nextPath := r.FormValue("next")
	if nextPath == "" || !strings.HasPrefix(nextPath, "/") || strings.HasPrefix(nextPath, "//") {
		nextPath = "/docs/" + projectSlug + "/"
	}

	site, err := a.projects.ResolvePublicBySlug(r.Context(), projectSlug, "")
	if err != nil || site.PasswordHash == "" || !auth.VerifyPassword(password, site.PasswordHash) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(renderPasswordGateHTML(projectSlug, nextPath, "Incorrect password. Please try again.")))
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "dy_portal_" + site.ProjectID.String(),
		Value:    a.signPortalUnlockCookie(site.ProjectID),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.cfg.CookieSecure,
		MaxAge:   24 * 3600,
	})
	http.Redirect(w, r, nextPath, http.StatusSeeOther)
}

func (a *App) handleServeDocsPath(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "project_slug")
	versionSlug := chi.URLParam(r, "version_slug")
	rest := chi.URLParam(r, "*")

	// Redirect /docs/{slug} -> /docs/{slug}/ so relative links work uniformly
	if versionSlug == "" && rest == "" && !strings.HasSuffix(r.URL.Path, "/") {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
		return
	}

	site, err := a.projects.ResolvePublicBySlug(r.Context(), slug, versionSlug)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	a.serveSiteArtifact(w, r, site, rest)
}

func (a *App) serveSiteArtifact(w http.ResponseWriter, r *http.Request, site *projects.PublicResolvedSite, relPath string) {
	if !a.isAuthorizedForSite(r, site) {
		if site.Visibility == "password" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(renderPasswordGateHTML(site.Slug, r.URL.Path, "")))
			return
		}
		http.Redirect(w, r, "/?next="+html.EscapeString(r.URL.Path), http.StatusSeeOther)
		return
	}

	if site.ArtifactPrefix == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("<!doctype html><html><body style='font-family:sans-serif;padding:3rem;'><h1>Documentation build in progress</h1><p>This project has not finished its initial build yet. Refresh in a few seconds.</p></body></html>"))
		return
	}

	cleanRel := strings.TrimPrefix(relPath, "/")
	if cleanRel == "" {
		cleanRel = "index.html"
	}

	f, info, err := a.store.OpenFile(site.ArtifactPrefix, cleanRel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	// Determine content type
	ext := strings.ToLower(filepath.Ext(info.Name()))
	ctype := mime.TypeByExtension(ext)
	if ext == ".md" || ext == ".txt" {
		ctype = "text/plain; charset=utf-8"
	} else if ext == ".xml" {
		ctype = "application/xml; charset=utf-8"
	} else if ctype == "" {
		ctype = "application/octet-stream"
	}

	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("Content-Security-Policy", fmt.Sprintf(
		"default-src 'self'; script-src 'self' 'sha256-%s'; style-src 'self'; img-src 'self' data: https:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'",
		a.foucScriptSHA256,
	))
	if site.Visibility == "public" {
		w.Header().Set("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
	}

	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func renderPasswordGateHTML(projectSlug, nextPath, errMsg string) string {
	errBlock := ""
	if errMsg != "" {
		errBlock = `<p style="color:#dc2626;font-size:0.9rem;margin:0 0 1rem;">` + html.EscapeString(errMsg) + `</p>`
	}
	return `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>Protected Documentation</title>
</head>
<body style="font-family:system-ui,sans-serif;background:#0c0f12;color:#eef2f6;display:grid;place-items:center;min-height:100vh;margin:0;">
  <form method="POST" action="/_docyard/portal/unlock" style="background:#13181e;border:1px solid #26303b;border-radius:12px;padding:2rem;width:min(380px,90vw);">
    <h1 style="margin:0 0 0.5rem;font-size:1.25rem;">Protected Documentation</h1>
    <p style="margin:0 0 1.25rem;color:#9aa6b2;font-size:0.92rem;">Enter the portal password to access this documentation site.</p>
    ` + errBlock + `
    <input type="hidden" name="project_slug" value="` + html.EscapeString(projectSlug) + `">
    <input type="hidden" name="next" value="` + html.EscapeString(nextPath) + `">
    <input type="password" name="password" placeholder="Portal password" required autofocus style="width:100%;box-sizing:border-box;padding:0.65rem 0.8rem;border-radius:8px;border:1px solid #26303b;background:#0c0f12;color:#fff;margin-bottom:1rem;">
    <button type="submit" style="width:100%;padding:0.65rem;border:none;border-radius:8px;background:#0f766e;color:#fff;font-weight:600;cursor:pointer;">Unlock Docs</button>
  </form>
</body>
</html>`
}
