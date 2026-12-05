package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pulsarsoftwares/docyard/internal/auth"
	"github.com/pulsarsoftwares/docyard/internal/db"
	"github.com/pulsarsoftwares/docyard/internal/gitrepo"
	"github.com/pulsarsoftwares/docyard/internal/projects"
)

func scopeFromPrincipal(p *auth.Principal) db.Scope {
	return db.Scope{
		OrganizationID: p.OrganizationID,
		ActorType:      db.ActorMember,
		UserID:         p.UserID,
		Role:           p.Role,
	}
}

func (a *App) handleListProjects(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("projects:read") {
		writeErr(w, http.StatusForbidden, "missing projects:read scope")
		return
	}
	items, err := a.projects.List(r.Context(), scopeFromPrincipal(p))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to list projects")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *App) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("projects:write") {
		writeErr(w, http.StatusForbidden, "missing projects:write scope")
		return
	}
	var body struct {
		Name           string          `json:"name"`
		Slug           string          `json:"slug"`
		DocsRootPath   string          `json:"docs_root_path"`
		DefaultBranch  string          `json:"default_branch"`
		Visibility     string          `json:"visibility"`
		BrandingConfig json.RawMessage `json:"branding_config"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	projectID := uuid.New()
	scope := scopeFromPrincipal(p)
	proj, ver, err := a.projects.Create(r.Context(), scope, projectID, projects.CreateInput{
		Name:           body.Name,
		Slug:           body.Slug,
		DocsRootPath:   body.DocsRootPath,
		DefaultBranch:  body.DefaultBranch,
		Visibility:     body.Visibility,
		BrandingConfig: body.BrandingConfig,
	})
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			writeErr(w, http.StatusConflict, "project slug already taken")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	sha, err := a.git.InitStarterRepo(r.Context(), p.OrganizationID, proj.ID, proj.Name, proj.Slug, proj.DefaultBranch)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to initialize starter repository")
		return
	}
	dep, err := a.deployments.Enqueue(r.Context(), scope, proj.ID, &ver.ID, "manual", proj.DefaultBranch, sha, "chore: initial starter build")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to queue initial deployment")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"project":    proj,
		"version":    ver,
		"deployment": dep,
	})
}

func (a *App) handleGetProject(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("projects:read") {
		writeErr(w, http.StatusForbidden, "missing projects:read scope")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	proj, err := a.projects.Get(r.Context(), scopeFromPrincipal(p), projID)
	if err != nil {
		if err == pgx.ErrNoRows {
			writeErr(w, http.StatusNotFound, "project not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, "failed to load project")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": proj})
}

func (a *App) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("projects:write") {
		writeErr(w, http.StatusForbidden, "missing projects:write scope")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	var body struct {
		Name           *string         `json:"name"`
		DefaultBranch  *string         `json:"default_branch"`
		Visibility     *string         `json:"visibility"`
		Password       *string         `json:"password"`
		BrandingConfig json.RawMessage `json:"branding_config"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	proj, err := a.projects.Update(r.Context(), scopeFromPrincipal(p), projID, projects.UpdateInput{
		Name:           body.Name,
		DefaultBranch:  body.DefaultBranch,
		Visibility:     body.Visibility,
		Password:       body.Password,
		BrandingConfig: body.BrandingConfig,
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			writeErr(w, http.StatusNotFound, "project not found")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": proj})
}

func (a *App) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("projects:write") || (p.Role != "owner" && p.Role != "admin") {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	if err := a.projects.Delete(r.Context(), scopeFromPrincipal(p), projID); err != nil {
		if err == pgx.ErrNoRows {
			writeErr(w, http.StatusNotFound, "project not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, "failed to delete project")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleListVersions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	items, err := a.projects.ListVersions(r.Context(), scopeFromPrincipal(p), projID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to list versions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *App) handleCreateVersion(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	var body struct {
		Name      string `json:"name"`
		Slug      string `json:"slug"`
		GitRef    string `json:"git_ref"`
		IsDefault bool   `json:"is_default"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	v, err := a.projects.CreateVersion(r.Context(), scopeFromPrincipal(p), projID, body.Name, body.Slug, body.GitRef, body.IsDefault)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"version": v})
}

func (a *App) handleRollbackVersion(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("deployments:write") {
		writeErr(w, http.StatusForbidden, "missing deployments:write scope")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	verID, err := uuid.Parse(chi.URLParam(r, "version_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid version_id")
		return
	}
	var body struct {
		DeploymentID uuid.UUID `json:"deployment_id"`
	}
	if err := decodeJSON(r, &body); err != nil || body.DeploymentID == uuid.Nil {
		writeErr(w, http.StatusBadRequest, "deployment_id is required")
		return
	}
	v, err := a.projects.RollbackVersion(r.Context(), scopeFromPrincipal(p), projID, verID, body.DeploymentID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": v})
}

func (a *App) handleGetTree(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	proj, err := a.projects.Get(r.Context(), scopeFromPrincipal(p), projID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "project not found")
		return
	}
	ref := r.URL.Query().Get("ref")
	if ref == "" {
		ref = proj.DefaultBranch
	}
	files, err := a.git.ListTree(r.Context(), p.OrganizationID, projID, ref)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to read repository tree")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ref": ref, "files": files})
}

func (a *App) handleReadFile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	proj, err := a.projects.Get(r.Context(), scopeFromPrincipal(p), projID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "project not found")
		return
	}
	ref := r.URL.Query().Get("ref")
	if ref == "" {
		ref = proj.DefaultBranch
	}
	relPath := r.URL.Query().Get("path")
	content, err := a.git.ReadFile(r.Context(), p.OrganizationID, projID, ref, relPath)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": relPath, "ref": ref, "content": content})
}

func (a *App) handlePreviewMDX(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	if _, err := a.projects.Get(r.Context(), scopeFromPrincipal(p), projID); err != nil {
		writeErr(w, http.StatusNotFound, "project not found")
		return
	}
	var body struct {
		Markdown string `json:"markdown"`
		Path     string `json:"path"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	res, err := a.runner.Preview(r.Context(), body.Markdown, body.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *App) handleEditorCommit(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("projects:write") {
		writeErr(w, http.StatusForbidden, "missing projects:write scope")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	scope := scopeFromPrincipal(p)
	proj, err := a.projects.Get(r.Context(), scope, projID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "project not found")
		return
	}

	var body struct {
		Branch        string              `json:"branch"`
		CommitMessage string              `json:"commit_message"`
		Deploy        *bool               `json:"deploy"`
		Files         []gitrepo.FileWrite `json:"files"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.Files) == 0 {
		writeErr(w, http.StatusBadRequest, "files array is required")
		return
	}
	branch := body.Branch
	if branch == "" {
		branch = proj.DefaultBranch
	}
	authorName := p.FullName
	if authorName == "" {
		authorName = "Pulsar Editor"
	}
	authorEmail := p.Email
	if authorEmail == "" {
		authorEmail = "editor@pulsarsoftwares.com"
	}

	sha, err := a.git.CommitFiles(r.Context(), p.OrganizationID, projID, branch, authorName, authorEmail, body.CommitMessage, body.Files)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	shouldDeploy := body.Deploy == nil || *body.Deploy
	var dep any
	if shouldDeploy {
		d, err := a.deployments.Enqueue(r.Context(), scope, projID, nil, "web_editor", branch, sha, body.CommitMessage)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "committed to git, but failed to queue deployment")
			return
		}
		dep = d
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"commit_sha": sha,
		"branch":     branch,
		"deployment": dep,
	})
}

func (a *App) handleUploadMedia(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("projects:write") {
		writeErr(w, http.StatusForbidden, "missing projects:write scope")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	proj, err := a.projects.Get(r.Context(), scopeFromPrincipal(p), projID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "project not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "file too large (max 5MB)")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "missing file field")
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".ico":
	default:
		writeErr(w, http.StatusBadRequest, "unsupported media file type")
		return
	}
	data, err := io.ReadAll(file)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "failed to read file")
		return
	}
	base := projects.NormalizeSlug(strings.TrimSuffix(filepath.Base(header.Filename), ext))
	if base == "" {
		base = "image"
	}
	relPath := "media/" + base + ext
	sha, err := a.git.WriteBinaryFile(r.Context(), p.OrganizationID, projID, proj.DefaultBranch, p.FullName, p.Email, relPath, data)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"path":       relPath,
		"commit_sha": sha,
	})
}

func (a *App) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	items, err := a.deployments.ListByProject(r.Context(), scopeFromPrincipal(p), projID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to list deployments")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *App) handleCreateDeployment(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("deployments:write") {
		writeErr(w, http.StatusForbidden, "missing deployments:write scope")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	scope := scopeFromPrincipal(p)
	proj, err := a.projects.Get(r.Context(), scope, projID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "project not found")
		return
	}
	var body struct {
		Branch    string     `json:"branch"`
		CommitSHA string     `json:"commit_sha"`
		VersionID *uuid.UUID `json:"version_id"`
	}
	_ = decodeJSON(r, &body)
	branch := body.Branch
	if branch == "" {
		branch = proj.DefaultBranch
	}
	sha := body.CommitSHA
	if sha == "" {
		sha, err = a.git.HeadCommit(r.Context(), p.OrganizationID, projID, branch)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "could not resolve branch head commit")
			return
		}
	}
	dep, err := a.deployments.Enqueue(r.Context(), scope, projID, body.VersionID, "manual", branch, sha, "Manual build")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to queue deployment")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"deployment": dep})
}

func (a *App) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	depID, err := uuid.Parse(chi.URLParam(r, "deployment_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid deployment_id")
		return
	}
	dep, err := a.deployments.Get(r.Context(), scopeFromPrincipal(p), depID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployment": dep})
}

func (a *App) handleGetDeploymentLogs(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	depID, err := uuid.Parse(chi.URLParam(r, "deployment_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid deployment_id")
		return
	}
	dep, err := a.deployments.Get(r.Context(), scopeFromPrincipal(p), depID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deployment_id": dep.ID,
		"status":        dep.Status,
		"build_logs":    dep.BuildLogs,
		"error_summary": dep.ErrorSummary,
	})
}

func (a *App) handleDownloadOfflineBundle(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	depID, err := uuid.Parse(chi.URLParam(r, "deployment_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid deployment_id")
		return
	}
	dep, err := a.deployments.Get(r.Context(), scopeFromPrincipal(p), depID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	if dep.Status != "succeeded" {
		writeErr(w, http.StatusBadRequest, "offline bundle is only available for succeeded deployments")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="docs-offline-`+dep.ID.String()[:8]+`.zip"`)
	if err := a.store.ExportZip(dep.ArtifactPrefix, w); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to export offline zip")
	}
}

func (a *App) handleListDomains(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	items, err := a.domains.List(r.Context(), scopeFromPrincipal(p), projID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to list domains")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *App) handleAddDomain(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("projects:write") {
		writeErr(w, http.StatusForbidden, "missing projects:write scope")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	var body struct {
		Hostname string `json:"hostname"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	cd, err := a.domains.Add(r.Context(), scopeFromPrincipal(p), projID, body.Hostname)
	if err != nil {
		if err == pgx.ErrNoRows {
			writeErr(w, http.StatusNotFound, "project not found")
			return
		}
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			writeErr(w, http.StatusConflict, "domain is already registered")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"domain": cd})
}

func (a *App) handleVerifyDomain(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("projects:write") {
		writeErr(w, http.StatusForbidden, "missing projects:write scope")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	domainID, err := uuid.Parse(chi.URLParam(r, "domain_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid domain_id")
		return
	}
	var body struct {
		SimulateDNS bool `json:"simulate_dns"`
	}
	_ = decodeJSON(r, &body)
	cd, err := a.domains.Verify(r.Context(), scopeFromPrincipal(p), projID, domainID, body.SimulateDNS)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": err.Error(), "domain": cd})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"domain": cd})
}

func (a *App) handleDeleteDomain(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	domainID, err := uuid.Parse(chi.URLParam(r, "domain_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid domain_id")
		return
	}
	if err := a.domains.Delete(r.Context(), scopeFromPrincipal(p), projID, domainID); err != nil {
		writeErr(w, http.StatusNotFound, "domain not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleAnalyticsOverview(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if !p.HasScope("analytics:read") {
		writeErr(w, http.StatusForbidden, "missing analytics:read scope")
		return
	}
	projID, err := uuid.Parse(chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project_id")
		return
	}
	rangeParam := r.URL.Query().Get("range")
	overview, err := a.analytics.Overview(r.Context(), scopeFromPrincipal(p), projID, rangeParam)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to query analytics")
		return
	}
	writeJSON(w, http.StatusOK, overview)
}
