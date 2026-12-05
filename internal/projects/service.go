package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/auth"
	"github.com/pulsarsoftwares/docyard/internal/db"
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)

type Project struct {
	ID                 uuid.UUID       `json:"id"`
	OrganizationID     uuid.UUID       `json:"organization_id"`
	Name               string          `json:"name"`
	Slug               string          `json:"slug"`
	DocsRootPath       string          `json:"docs_root_path"`
	DefaultBranch      string          `json:"default_branch"`
	Visibility         string          `json:"visibility"`
	BrandingConfig     json.RawMessage `json:"branding_config"`
	ActiveDeploymentID *uuid.UUID      `json:"active_deployment_id,omitempty"`
	ActiveVersionSlug  string          `json:"active_version_slug,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

type Version struct {
	ID                 uuid.UUID  `json:"id"`
	OrganizationID     uuid.UUID  `json:"organization_id"`
	ProjectID          uuid.UUID  `json:"project_id"`
	Name               string     `json:"name"`
	Slug               string     `json:"slug"`
	GitRef             string     `json:"git_ref"`
	IsDefault          bool       `json:"is_default"`
	ActiveDeploymentID *uuid.UUID `json:"active_deployment_id,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

type CreateInput struct {
	Name           string
	Slug           string
	DocsRootPath   string
	DefaultBranch  string
	Visibility     string
	BrandingConfig json.RawMessage
}

type UpdateInput struct {
	Name           *string
	DefaultBranch  *string
	Visibility     *string
	Password       *string
	BrandingConfig json.RawMessage
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func NormalizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, " ", "-")
	var b strings.Builder
	prevDash := true
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash {
			b.WriteRune('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func (s *Service) List(ctx context.Context, scope db.Scope) ([]Project, error) {
	var list []Project
	err := db.WithTx(ctx, s.pool, scope, true, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT p.id, p.organization_id, p.name, p.slug, p.docs_root_path, p.default_branch,
			       p.visibility, p.branding_config, pv.active_deployment_id, coalesce(pv.slug, 'latest'),
			       p.created_at, p.updated_at
			FROM projects p
			LEFT JOIN project_versions pv ON pv.project_id = p.id AND pv.is_default = true
			ORDER BY p.created_at DESC
		`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p Project
			if err := rows.Scan(
				&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.DocsRootPath, &p.DefaultBranch,
				&p.Visibility, &p.BrandingConfig, &p.ActiveDeploymentID, &p.ActiveVersionSlug,
				&p.CreatedAt, &p.UpdatedAt,
			); err != nil {
				return err
			}
			list = append(list, p)
		}
		return rows.Err()
	})
	if list == nil {
		list = []Project{}
	}
	return list, err
}

func (s *Service) Get(ctx context.Context, scope db.Scope, projectID uuid.UUID) (*Project, error) {
	var p Project
	err := db.WithTx(ctx, s.pool, scope, true, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT p.id, p.organization_id, p.name, p.slug, p.docs_root_path, p.default_branch,
			       p.visibility, p.branding_config, pv.active_deployment_id, coalesce(pv.slug, 'latest'),
			       p.created_at, p.updated_at
			FROM projects p
			LEFT JOIN project_versions pv ON pv.project_id = p.id AND pv.is_default = true
			WHERE p.id = $1
		`, projectID).Scan(
			&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.DocsRootPath, &p.DefaultBranch,
			&p.Visibility, &p.BrandingConfig, &p.ActiveDeploymentID, &p.ActiveVersionSlug,
			&p.CreatedAt, &p.UpdatedAt,
		)
	})
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Service) Create(ctx context.Context, scope db.Scope, projectID uuid.UUID, in CreateInput) (*Project, *Version, error) {
	slug := NormalizeSlug(in.Slug)
	if slug == "" {
		slug = NormalizeSlug(in.Name)
	}
	if !slugRe.MatchString(slug) {
		return nil, nil, errors.New("slug must be 3-64 lowercase alphanumeric or hyphen characters")
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, nil, errors.New("project name is required")
	}
	if in.DocsRootPath == "" {
		in.DocsRootPath = "/"
	}
	if in.DefaultBranch == "" {
		in.DefaultBranch = "main"
	}
	if in.Visibility == "" {
		in.Visibility = "public"
	}
	if len(in.BrandingConfig) == 0 {
		in.BrandingConfig = json.RawMessage(`{}`)
	}

	var proj Project
	var ver Version
	err := db.WithTx(ctx, s.pool, scope, false, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO projects (id, organization_id, name, slug, docs_root_path, default_branch, visibility, branding_config)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING id, organization_id, name, slug, docs_root_path, default_branch, visibility, branding_config, created_at, updated_at
		`, projectID, scope.OrganizationID, strings.TrimSpace(in.Name), slug, in.DocsRootPath, in.DefaultBranch, in.Visibility, in.BrandingConfig).Scan(
			&proj.ID, &proj.OrganizationID, &proj.Name, &proj.Slug, &proj.DocsRootPath, &proj.DefaultBranch, &proj.Visibility, &proj.BrandingConfig, &proj.CreatedAt, &proj.UpdatedAt,
		)
		if err != nil {
			return err
		}

		err = tx.QueryRow(ctx, `
			INSERT INTO project_versions (organization_id, project_id, name, slug, git_ref, is_default)
			VALUES ($1, $2, 'Latest', 'latest', $3, true)
			RETURNING id, organization_id, project_id, name, slug, git_ref, is_default, active_deployment_id, created_at
		`, scope.OrganizationID, proj.ID, in.DefaultBranch).Scan(
			&ver.ID, &ver.OrganizationID, &ver.ProjectID, &ver.Name, &ver.Slug, &ver.GitRef, &ver.IsDefault, &ver.ActiveDeploymentID, &ver.CreatedAt,
		)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	proj.ActiveVersionSlug = ver.Slug
	return &proj, &ver, nil
}

func (s *Service) Update(ctx context.Context, scope db.Scope, projectID uuid.UUID, in UpdateInput) (*Project, error) {
	err := db.WithTx(ctx, s.pool, scope, false, func(tx pgx.Tx) error {
		if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
			if _, err := tx.Exec(ctx, `UPDATE projects SET name = $2, updated_at = now() WHERE id = $1`, projectID, strings.TrimSpace(*in.Name)); err != nil {
				return err
			}
		}
		if in.DefaultBranch != nil && strings.TrimSpace(*in.DefaultBranch) != "" {
			if _, err := tx.Exec(ctx, `UPDATE projects SET default_branch = $2, updated_at = now() WHERE id = $1`, projectID, strings.TrimSpace(*in.DefaultBranch)); err != nil {
				return err
			}
		}
		if in.Visibility != nil {
			switch *in.Visibility {
			case "public", "password", "authenticated":
				if _, err := tx.Exec(ctx, `UPDATE projects SET visibility = $2, updated_at = now() WHERE id = $1`, projectID, *in.Visibility); err != nil {
					return err
				}
			default:
				return fmt.Errorf("invalid visibility %q", *in.Visibility)
			}
		}
		if in.Password != nil && *in.Password != "" {
			hashed, err := auth.HashPassword(*in.Password)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE projects SET password_hash = $2, updated_at = now() WHERE id = $1`, projectID, hashed); err != nil {
				return err
			}
		}
		if len(in.BrandingConfig) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE projects SET branding_config = $2, updated_at = now() WHERE id = $1`, projectID, in.BrandingConfig); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, scope, projectID)
}

func (s *Service) Delete(ctx context.Context, scope db.Scope, projectID uuid.UUID) error {
	return db.WithTx(ctx, s.pool, scope, false, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM projects WHERE id = $1`, projectID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return nil
	})
}

func (s *Service) ListVersions(ctx context.Context, scope db.Scope, projectID uuid.UUID) ([]Version, error) {
	var versions []Version
	err := db.WithTx(ctx, s.pool, scope, true, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, organization_id, project_id, name, slug, git_ref, is_default, active_deployment_id, created_at
			FROM project_versions
			WHERE project_id = $1
			ORDER BY is_default DESC, created_at ASC
		`, projectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v Version
			if err := rows.Scan(&v.ID, &v.OrganizationID, &v.ProjectID, &v.Name, &v.Slug, &v.GitRef, &v.IsDefault, &v.ActiveDeploymentID, &v.CreatedAt); err != nil {
				return err
			}
			versions = append(versions, v)
		}
		return rows.Err()
	})
	if versions == nil {
		versions = []Version{}
	}
	return versions, err
}

func (s *Service) CreateVersion(ctx context.Context, scope db.Scope, projectID uuid.UUID, name, slug, gitRef string, isDefault bool) (*Version, error) {
	slug = NormalizeSlug(slug)
	if slug == "" || strings.TrimSpace(name) == "" || strings.TrimSpace(gitRef) == "" {
		return nil, errors.New("name, slug, and git_ref are required")
	}
	var v Version
	err := db.WithTx(ctx, s.pool, scope, false, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM projects WHERE id = $1)`, projectID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		if isDefault {
			if _, err := tx.Exec(ctx, `UPDATE project_versions SET is_default = false WHERE project_id = $1`, projectID); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `
			INSERT INTO project_versions (organization_id, project_id, name, slug, git_ref, is_default)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id, organization_id, project_id, name, slug, git_ref, is_default, active_deployment_id, created_at
		`, scope.OrganizationID, projectID, strings.TrimSpace(name), slug, strings.TrimSpace(gitRef), isDefault).Scan(
			&v.ID, &v.OrganizationID, &v.ProjectID, &v.Name, &v.Slug, &v.GitRef, &v.IsDefault, &v.ActiveDeploymentID, &v.CreatedAt,
		)
	})
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Service) RollbackVersion(ctx context.Context, scope db.Scope, projectID, versionID, deploymentID uuid.UUID) (*Version, error) {
	var v Version
	err := db.WithTx(ctx, s.pool, scope, false, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `
			SELECT status FROM deployments WHERE id = $1 AND project_id = $2
		`, deploymentID, projectID).Scan(&status)
		if err != nil {
			return errors.New("deployment not found for project")
		}
		if status != "succeeded" {
			return errors.New("can only roll back to a succeeded deployment")
		}
		return tx.QueryRow(ctx, `
			UPDATE project_versions
			SET active_deployment_id = $3
			WHERE id = $1 AND project_id = $2
			RETURNING id, organization_id, project_id, name, slug, git_ref, is_default, active_deployment_id, created_at
		`, versionID, projectID, deploymentID).Scan(
			&v.ID, &v.OrganizationID, &v.ProjectID, &v.Name, &v.Slug, &v.GitRef, &v.IsDefault, &v.ActiveDeploymentID, &v.CreatedAt,
		)
	})
	if err != nil {
		return nil, err
	}
	return &v, nil
}

type PublicResolvedSite struct {
	ProjectID        uuid.UUID
	OrganizationID   uuid.UUID
	Slug             string
	Name             string
	Visibility       string
	PasswordHash     string
	VersionID        uuid.UUID
	VersionSlug      string
	DeploymentID     uuid.UUID
	ArtifactPrefix   string
}

func (s *Service) ResolvePublicBySlug(ctx context.Context, projectSlug, versionSlug string) (*PublicResolvedSite, error) {
	var res PublicResolvedSite
	err := db.WithTx(ctx, s.pool, db.Scope{ActorType: db.ActorSystem}, true, func(tx pgx.Tx) error {
		var pwHash *string
		var depID *uuid.UUID
		var artPrefix *string
		var query string
		var args []any
		if versionSlug != "" {
			query = `
				SELECT p.id, p.organization_id, p.slug, p.name, p.visibility, p.password_hash,
				       pv.id, pv.slug, pv.active_deployment_id, d.artifact_prefix
				FROM projects p
				JOIN project_versions pv ON pv.project_id = p.id AND pv.slug = $2
				LEFT JOIN deployments d ON d.id = pv.active_deployment_id
				WHERE p.slug = $1
			`
			args = []any{projectSlug, versionSlug}
		} else {
			query = `
				SELECT p.id, p.organization_id, p.slug, p.name, p.visibility, p.password_hash,
				       pv.id, pv.slug, pv.active_deployment_id, d.artifact_prefix
				FROM projects p
				JOIN project_versions pv ON pv.project_id = p.id AND pv.is_default = true
				LEFT JOIN deployments d ON d.id = pv.active_deployment_id
				WHERE p.slug = $1
			`
			args = []any{projectSlug}
		}
		err := tx.QueryRow(ctx, query, args...).Scan(
			&res.ProjectID, &res.OrganizationID, &res.Slug, &res.Name, &res.Visibility, &pwHash,
			&res.VersionID, &res.VersionSlug, &depID, &artPrefix,
		)
		if err != nil {
			return err
		}
		if pwHash != nil {
			res.PasswordHash = *pwHash
		}
		if depID != nil {
			res.DeploymentID = *depID
		}
		if artPrefix != nil {
			res.ArtifactPrefix = *artPrefix
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &res, nil
}

func (s *Service) ResolvePublicByHostname(ctx context.Context, hostname string) (*PublicResolvedSite, error) {
	host := strings.ToLower(strings.TrimSpace(strings.Split(hostname, ":")[0]))
	if host == "" {
		return nil, pgx.ErrNoRows
	}
	var res PublicResolvedSite
	err := db.WithTx(ctx, s.pool, db.Scope{ActorType: db.ActorSystem}, true, func(tx pgx.Tx) error {
		var pwHash *string
		var depID *uuid.UUID
		var artPrefix *string
		err := tx.QueryRow(ctx, `
			SELECT p.id, p.organization_id, p.slug, p.name, p.visibility, p.password_hash,
			       pv.id, pv.slug, pv.active_deployment_id, d.artifact_prefix
			FROM custom_domains cd
			JOIN projects p ON p.id = cd.project_id
			JOIN project_versions pv ON pv.project_id = p.id AND pv.is_default = true
			LEFT JOIN deployments d ON d.id = pv.active_deployment_id
			WHERE lower(cd.hostname) = $1 AND cd.verified = true
		`, host).Scan(
			&res.ProjectID, &res.OrganizationID, &res.Slug, &res.Name, &res.Visibility, &pwHash,
			&res.VersionID, &res.VersionSlug, &depID, &artPrefix,
		)
		if err != nil {
			return err
		}
		if pwHash != nil {
			res.PasswordHash = *pwHash
		}
		if depID != nil {
			res.DeploymentID = *depID
		}
		if artPrefix != nil {
			res.ArtifactPrefix = *artPrefix
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &res, nil
}
