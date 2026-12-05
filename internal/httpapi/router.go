package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/analytics"
	"github.com/pulsarsoftwares/docyard/internal/auth"
	"github.com/pulsarsoftwares/docyard/internal/builder"
	"github.com/pulsarsoftwares/docyard/internal/config"
	"github.com/pulsarsoftwares/docyard/internal/deployments"
	"github.com/pulsarsoftwares/docyard/internal/domains"
	"github.com/pulsarsoftwares/docyard/internal/gitrepo"
	"github.com/pulsarsoftwares/docyard/internal/projects"
	"github.com/pulsarsoftwares/docyard/internal/search"
	"github.com/pulsarsoftwares/docyard/internal/storage"
	"github.com/pulsarsoftwares/docyard/internal/webembed"
)

const foucInlineScript = `try{document.querySelector('meta[name="color-scheme"]').content=localStorage.getItem("color-scheme")??"light dark"}catch(_){}`

type App struct {
	pool             *pgxpool.Pool
	cfg              config.Config
	git              *gitrepo.Manager
	store            *storage.ArtifactStore
	runner           *builder.Runner
	projects         *projects.Service
	deployments      *deployments.Service
	domains          *domains.Service
	search           *search.Service
	analytics        *analytics.Service
	portalSecret     []byte
	foucScriptSHA256 string
}

func NewRouter(pool *pgxpool.Pool, cfg config.Config, git *gitrepo.Manager, store *storage.ArtifactStore, runner *builder.Runner) http.Handler {
	sum := sha256.Sum256([]byte(foucInlineScript))
	sec := sha256.Sum256([]byte(cfg.DatabaseURL + "::docyard-portal"))

	app := &App{
		pool:             pool,
		cfg:              cfg,
		git:              git,
		store:            store,
		runner:           runner,
		projects:         projects.NewService(pool),
		deployments:      deployments.NewService(pool),
		domains:          domains.NewService(pool, cfg.DevMode),
		search:           search.NewService(pool),
		analytics:        analytics.NewService(pool),
		portalSecret:     sec[:],
		foucScriptSHA256: base64.StdEncoding.EncodeToString(sum[:]),
	}

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RealIP)
	r.Use(app.customDomainMiddleware)

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	})
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			writeErr(w, http.StatusServiceUnavailable, "database unavailable")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ready"})
	})

	// Public & Runtime Docs Endpoints
	r.Get("/_docyard/search", app.handlePublicSearch)
	r.Post("/_docyard/analytics/event", app.handleAnalyticsEvent)
	r.Get("/_docyard/tls/check", app.handleTLSCheck)
	r.Post("/_docyard/portal/unlock", app.handlePortalUnlock)

	// Published Docs Static Routes
	r.Get("/docs/{project_slug}", app.handleServeDocsPath)
	r.Get("/docs/{project_slug}/v/{version_slug}/*", app.handleServeDocsPath)
	r.Get("/docs/{project_slug}/*", app.handleServeDocsPath)

	// Control Plane REST API (/v1)
	r.Route("/v1", func(r chi.Router) {
		r.Post("/auth/register", guardSignup(app.handleRegister))
		r.Post("/auth/login", app.handleLogin)
		r.Post("/auth/logout", app.handleLogout)
		r.Post("/auth/hub", app.handleHubLogin)

		r.Group(func(r chi.Router) {
			r.Use(app.requireAuthMiddleware)

			r.Get("/auth/me", app.handleMe)
			r.Get("/api-keys", app.handleListAPIKeys)
			r.Post("/api-keys", app.handleCreateAPIKey)
			r.Delete("/api-keys/{key_id}", app.handleDeleteAPIKey)

			r.Get("/projects", app.handleListProjects)
			r.Post("/projects", app.handleCreateProject)
			r.Get("/projects/{project_id}", app.handleGetProject)
			r.Patch("/projects/{project_id}", app.handleUpdateProject)
			r.Delete("/projects/{project_id}", app.handleDeleteProject)

			r.Get("/projects/{project_id}/versions", app.handleListVersions)
			r.Post("/projects/{project_id}/versions", app.handleCreateVersion)
			r.Post("/projects/{project_id}/versions/{version_id}/rollback", app.handleRollbackVersion)

			r.Get("/projects/{project_id}/domains", app.handleListDomains)
			r.Post("/projects/{project_id}/domains", app.handleAddDomain)
			r.Post("/projects/{project_id}/domains/{domain_id}/verify", app.handleVerifyDomain)
			r.Delete("/projects/{project_id}/domains/{domain_id}", app.handleDeleteDomain)

			r.Get("/projects/{project_id}/tree", app.handleGetTree)
			r.Get("/projects/{project_id}/files", app.handleReadFile)
			r.Post("/projects/{project_id}/preview", app.handlePreviewMDX)
			r.Post("/projects/{project_id}/editor/commit", app.handleEditorCommit)
			r.Post("/projects/{project_id}/media", app.handleUploadMedia)

			r.Get("/projects/{project_id}/deployments", app.handleListDeployments)
			r.Post("/projects/{project_id}/deployments", app.handleCreateDeployment)
			r.Get("/deployments/{deployment_id}", app.handleGetDeployment)
			r.Get("/deployments/{deployment_id}/logs", app.handleGetDeploymentLogs)
			r.Get("/deployments/{deployment_id}/offline-bundle", app.handleDownloadOfflineBundle)

			r.Get("/projects/{project_id}/analytics/overview", app.handleAnalyticsOverview)
		})
	})

	// Embedded Studio SPA Fallback
	r.NotFound(app.handleStudioSPA)
	return r
}

func (a *App) customDomainMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/v1/") || strings.HasPrefix(p, "/_docyard/") || strings.HasPrefix(p, "/docs/") || p == "/healthz" || p == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		if site, err := a.projects.ResolvePublicByHostname(r.Context(), r.Host); err == nil && site != nil {
			a.serveSiteArtifact(w, r, site, strings.TrimPrefix(p, "/"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) requireAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err := auth.AuthenticateRequest(r.Context(), a.pool, r)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, err.Error())
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
	})
}

func (a *App) handleStudioSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/v1/") || strings.HasPrefix(r.URL.Path, "/_docyard/") {
		writeErr(w, http.StatusNotFound, "endpoint not found")
		return
	}
	subFS, err := fs.Sub(webembed.DistFS, "dist")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	reqPath := strings.TrimPrefix(filepath.Clean("/"+r.URL.Path), "/")
	if reqPath != "" && reqPath != "." {
		if f, err := subFS.Open(reqPath); err == nil {
			defer f.Close()
			if stat, err := f.Stat(); err == nil && !stat.IsDir() {
				if seeker, ok := f.(io.ReadSeeker); ok {
					http.ServeContent(w, r, stat.Name(), stat.ModTime(), seeker)
					return
				}
			}
		}
	}
	indexFile, err := subFS.Open("index.html")
	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><html><body><h1>Docyard API</h1><p>Studio frontend is not built yet. Run <code>make build-web</code>.</p></body></html>"))
		return
	}
	defer indexFile.Close()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.Copy(w, indexFile)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
