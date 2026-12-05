package deployments

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/builder"
	"github.com/pulsarsoftwares/docyard/internal/db"
)

type Deployment struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	ProjectID      uuid.UUID  `json:"project_id"`
	VersionID      *uuid.UUID `json:"version_id,omitempty"`
	TriggerType    string     `json:"trigger_type"`
	GitBranch      string     `json:"git_branch"`
	GitCommitSHA   string     `json:"git_commit_sha"`
	CommitMessage  string     `json:"commit_message"`
	Status         string     `json:"status"`
	ArtifactPrefix string     `json:"artifact_prefix"`
	PreviewURL     *string    `json:"preview_url,omitempty"`
	BuildLogs      string     `json:"build_logs,omitempty"`
	PageCount      int        `json:"page_count"`
	EndpointCount  int        `json:"endpoint_count"`
	DurationMS     *int       `json:"duration_ms,omitempty"`
	ErrorSummary   *string    `json:"error_summary,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
}

type BuildJobPayload struct {
	DeploymentID uuid.UUID `json:"deployment_id"`
	ProjectID    uuid.UUID `json:"project_id"`
	VersionID    uuid.UUID `json:"version_id"`
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) Enqueue(ctx context.Context, scope db.Scope, projectID uuid.UUID, versionID *uuid.UUID, triggerType, branch, commitSHA, commitMessage string) (*Deployment, error) {
	if branch == "" {
		branch = "main"
	}
	if triggerType == "" {
		triggerType = "manual"
	}
	deployID := uuid.New()
	prefix := fmt.Sprintf("orgs/%s/projects/%s/deployments/%s", scope.OrganizationID, projectID, deployID)

	var dep Deployment
	err := db.WithTx(ctx, s.pool, scope, false, func(tx pgx.Tx) error {
		var resolvedVersionID uuid.UUID
		if versionID != nil && *versionID != uuid.Nil {
			resolvedVersionID = *versionID
		} else {
			err := tx.QueryRow(ctx, `
				SELECT id FROM project_versions
				WHERE project_id = $1 AND (git_ref = $2 OR is_default = true)
				ORDER BY (git_ref = $2) DESC, is_default DESC
				LIMIT 1
			`, projectID, branch).Scan(&resolvedVersionID)
			if err != nil {
				return fmt.Errorf("resolve project version: %w", err)
			}
		}

		err := tx.QueryRow(ctx, `
			INSERT INTO deployments (
				id, organization_id, project_id, version_id, trigger_type,
				git_branch, git_commit_sha, commit_message, status, artifact_prefix
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'queued', $9)
			RETURNING id, organization_id, project_id, version_id, trigger_type,
			          git_branch, git_commit_sha, commit_message, status, artifact_prefix,
			          preview_url, page_count, endpoint_count, duration_ms, error_summary, created_at, completed_at
		`, deployID, scope.OrganizationID, projectID, resolvedVersionID, triggerType, branch, commitSHA, commitMessage, prefix).Scan(
			&dep.ID, &dep.OrganizationID, &dep.ProjectID, &dep.VersionID, &dep.TriggerType,
			&dep.GitBranch, &dep.GitCommitSHA, &dep.CommitMessage, &dep.Status, &dep.ArtifactPrefix,
			&dep.PreviewURL, &dep.PageCount, &dep.EndpointCount, &dep.DurationMS, &dep.ErrorSummary, &dep.CreatedAt, &dep.CompletedAt,
		)
		if err != nil {
			return err
		}

		payloadBytes, err := json.Marshal(BuildJobPayload{
			DeploymentID: deployID,
			ProjectID:    projectID,
			VersionID:    resolvedVersionID,
		})
		if err != nil {
			return err
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO outbox_jobs (organization_id, job_type, payload)
			VALUES ($1, 'build_deployment', $2)
		`, scope.OrganizationID, payloadBytes)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &dep, nil
}

func (s *Service) ListByProject(ctx context.Context, scope db.Scope, projectID uuid.UUID) ([]Deployment, error) {
	var items []Deployment
	err := db.WithTx(ctx, s.pool, scope, true, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, organization_id, project_id, version_id, trigger_type,
			       git_branch, git_commit_sha, commit_message, status, artifact_prefix,
			       preview_url, page_count, endpoint_count, duration_ms, error_summary, created_at, completed_at
			FROM deployments
			WHERE project_id = $1
			ORDER BY created_at DESC
			LIMIT 50
		`, projectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d Deployment
			if err := rows.Scan(
				&d.ID, &d.OrganizationID, &d.ProjectID, &d.VersionID, &d.TriggerType,
				&d.GitBranch, &d.GitCommitSHA, &d.CommitMessage, &d.Status, &d.ArtifactPrefix,
				&d.PreviewURL, &d.PageCount, &d.EndpointCount, &d.DurationMS, &d.ErrorSummary, &d.CreatedAt, &d.CompletedAt,
			); err != nil {
				return err
			}
			items = append(items, d)
		}
		return rows.Err()
	})
	if items == nil {
		items = []Deployment{}
	}
	return items, err
}

func (s *Service) Get(ctx context.Context, scope db.Scope, deploymentID uuid.UUID) (*Deployment, error) {
	var d Deployment
	err := db.WithTx(ctx, s.pool, scope, true, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, organization_id, project_id, version_id, trigger_type,
			       git_branch, git_commit_sha, commit_message, status, artifact_prefix,
			       preview_url, build_logs, page_count, endpoint_count, duration_ms, error_summary, created_at, completed_at
			FROM deployments
			WHERE id = $1
		`, deploymentID).Scan(
			&d.ID, &d.OrganizationID, &d.ProjectID, &d.VersionID, &d.TriggerType,
			&d.GitBranch, &d.GitCommitSHA, &d.CommitMessage, &d.Status, &d.ArtifactPrefix,
			&d.PreviewURL, &d.BuildLogs, &d.PageCount, &d.EndpointCount, &d.DurationMS, &d.ErrorSummary, &d.CreatedAt, &d.CompletedAt,
		)
	})
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Service) MarkSucceeded(ctx context.Context, orgID, projectID, versionID, deploymentID uuid.UUID, previewURL, logs string, durationMS int, visibility string, res *builder.BuildResult) error {
	return db.WithTx(ctx, s.pool, db.Scope{OrganizationID: orgID, ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE deployments
			SET status = 'succeeded',
			    preview_url = $2,
			    build_logs = $3,
			    page_count = $4,
			    endpoint_count = $5,
			    duration_ms = $6,
			    completed_at = now()
			WHERE id = $1
		`, deploymentID, previewURL, logs, res.Manifest.PageCount, res.Manifest.EndpointCount, durationMS)
		if err != nil {
			return err
		}

		// Store OpenAPI spec snapshots
		for _, spec := range res.Manifest.OpenApiSpecs {
			_, err := tx.Exec(ctx, `
				INSERT INTO openapi_specs (organization_id, project_id, deployment_id, version_label, source_path, endpoint_count, parsed_summary)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
			`, orgID, projectID, deploymentID, spec.VersionLabel, spec.SourcePath, spec.EndpointCount, spec.Endpoints)
			if err != nil {
				return err
			}
		}

		// Store permission-tagged search chunks for this immutable deployment
		for _, ch := range res.Chunks {
			_, err := tx.Exec(ctx, `
				INSERT INTO search_chunks (organization_id, project_id, version_id, deployment_id, page_path, anchor, title, heading_path, chunk_type, content_text, visibility)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			`, orgID, projectID, versionID, deploymentID, ch.PagePath, ch.Anchor, ch.Title, ch.HeadingPath, ch.ChunkType, ch.ContentText, visibility)
			if err != nil {
				return err
			}
		}

		// Atomically update active_deployment_id pointer on the target version
		_, err = tx.Exec(ctx, `
			UPDATE project_versions
			SET active_deployment_id = $2
			WHERE id = $1 AND project_id = $3
		`, versionID, deploymentID, projectID)
		return err
	})
}

func (s *Service) MarkFailed(ctx context.Context, orgID, deploymentID uuid.UUID, logs, errSummary string, durationMS int) error {
	return db.WithTx(ctx, s.pool, db.Scope{OrganizationID: orgID, ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE deployments
			SET status = 'failed',
			    build_logs = $2,
			    error_summary = $3,
			    duration_ms = $4,
			    completed_at = now()
			WHERE id = $1
		`, deploymentID, logs, errSummary, durationMS)
		return err
	})
}
