package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/builder"
	"github.com/pulsarsoftwares/docyard/internal/config"
	"github.com/pulsarsoftwares/docyard/internal/db"
	"github.com/pulsarsoftwares/docyard/internal/deployments"
	"github.com/pulsarsoftwares/docyard/internal/gitrepo"
	"github.com/pulsarsoftwares/docyard/internal/storage"
)

type Worker struct {
	pool    *pgxpool.Pool
	cfg     config.Config
	git     *gitrepo.Manager
	store   *storage.ArtifactStore
	runner  *builder.Runner
	deploys *deployments.Service
}

func NewWorker(pool *pgxpool.Pool, cfg config.Config, git *gitrepo.Manager, store *storage.ArtifactStore, runner *builder.Runner) *Worker {
	return &Worker{
		pool:    pool,
		cfg:     cfg,
		git:     git,
		store:   store,
		runner:  runner,
		deploys: deployments.NewService(pool),
	}
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(750 * time.Millisecond)
	defer ticker.Stop()

	for {
		processed, err := w.ProcessNext(ctx)
		if err != nil {
			log.Printf("worker error: %v", err)
		}
		if processed {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *Worker) ProcessNext(ctx context.Context) (bool, error) {
	var jobID, orgID uuid.UUID
	var jobType string
	var payloadRaw []byte
	var attempts, maxAttempts int

	err := db.WithTx(ctx, w.pool, db.Scope{ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT id, organization_id, job_type, payload, attempts, max_attempts
			FROM outbox_jobs
			WHERE status = 'pending' AND run_after <= now()
			ORDER BY created_at ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		`).Scan(&jobID, &orgID, &jobType, &payloadRaw, &attempts, &maxAttempts)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE outbox_jobs SET status = 'running', attempts = attempts + 1 WHERE id = $1
		`, jobID)
		return err
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return false, nil
		}
		return false, err
	}

	var jobErr error
	switch jobType {
	case "build_deployment":
		jobErr = w.handleBuildDeployment(ctx, orgID, payloadRaw)
	default:
		jobErr = fmt.Errorf("unknown job type: %s", jobType)
	}

	_ = db.WithTx(ctx, w.pool, db.Scope{OrganizationID: orgID, ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		if jobErr == nil {
			_, err := tx.Exec(ctx, `
				UPDATE outbox_jobs SET status = 'completed', completed_at = now() WHERE id = $1
			`, jobID)
			return err
		}
		nextStatus := "failed"
		if attempts+1 < maxAttempts {
			nextStatus = "pending"
		}
		_, err := tx.Exec(ctx, `
			UPDATE outbox_jobs
			SET status = $2, last_error = $3, run_after = now() + interval '5 seconds'
			WHERE id = $1
		`, jobID, nextStatus, jobErr.Error())
		return err
	})

	return true, jobErr
}

func (w *Worker) handleBuildDeployment(ctx context.Context, orgID uuid.UUID, payloadRaw []byte) error {
	var payload deployments.BuildJobPayload
	if err := json.Unmarshal(payloadRaw, &payload); err != nil {
		return err
	}

	start := time.Now()
	var projectSlug, visibility, commitSHA, artifactPrefix, versionSlug string
	var brandingBytes []byte

	err := db.WithTx(ctx, w.pool, db.Scope{OrganizationID: orgID, ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT d.git_commit_sha, d.artifact_prefix, p.slug, p.visibility, p.branding_config, coalesce(pv.slug, 'latest')
			FROM deployments d
			JOIN projects p ON p.id = d.project_id
			LEFT JOIN project_versions pv ON pv.id = d.version_id
			WHERE d.id = $1
		`, payload.DeploymentID).Scan(&commitSHA, &artifactPrefix, &projectSlug, &visibility, &brandingBytes, &versionSlug)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE deployments SET status = 'building' WHERE id = $1`, payload.DeploymentID)
		return err
	})
	if err != nil {
		return err
	}

	tmpRoot, err := os.MkdirTemp("", "pd-build-*")
	if err != nil {
		_ = w.deploys.MarkFailed(ctx, orgID, payload.DeploymentID, err.Error(), "temp dir failed", int(time.Since(start).Milliseconds()))
		return err
	}
	defer os.RemoveAll(tmpRoot)

	inDir := tmpRoot + "/in"
	outDir := tmpRoot + "/out"

	if err := w.git.CheckoutCommit(ctx, orgID, payload.ProjectID, commitSHA, inDir); err != nil {
		_ = w.deploys.MarkFailed(ctx, orgID, payload.DeploymentID, err.Error(), "git checkout failed", int(time.Since(start).Milliseconds()))
		return err
	}

	siteURL := strings.TrimRight(w.cfg.BaseURL, "/") + "/docs/" + projectSlug
	res, err := w.runner.Build(ctx, inDir, outDir, siteURL, string(brandingBytes))
	if err != nil {
		logs := ""
		if res != nil {
			logs = res.Logs
		}
		_ = w.deploys.MarkFailed(ctx, orgID, payload.DeploymentID, logs+"\n"+err.Error(), err.Error(), int(time.Since(start).Milliseconds()))
		return err
	}

	if err := w.store.WriteDir(artifactPrefix, outDir); err != nil {
		_ = w.deploys.MarkFailed(ctx, orgID, payload.DeploymentID, res.Logs+"\n"+err.Error(), "artifact upload failed", int(time.Since(start).Milliseconds()))
		return err
	}

	var logLines []string
	logLines = append(logLines, fmt.Sprintf("Checked out commit %s", commitSHA))
	logLines = append(logLines, fmt.Sprintf("Compiled %d pages and %d OpenAPI endpoints", res.Manifest.PageCount, res.Manifest.EndpointCount))
	for _, warn := range res.Manifest.Warnings {
		logLines = append(logLines, "WARN: "+warn)
	}
	logLines = append(logLines, "Uploaded immutable static bundle to "+artifactPrefix)

	previewURL := fmt.Sprintf("/docs/%s/", projectSlug)
	durationMS := int(time.Since(start).Milliseconds())

	return w.deploys.MarkSucceeded(
		ctx, orgID, payload.ProjectID, payload.VersionID, payload.DeploymentID,
		previewURL, strings.Join(logLines, "\n"), durationMS, visibility, res,
	)
}
