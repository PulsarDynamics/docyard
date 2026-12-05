package seed

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/auth"
	"github.com/pulsarsoftwares/docyard/internal/config"
	"github.com/pulsarsoftwares/docyard/internal/db"
	"github.com/pulsarsoftwares/docyard/internal/deployments"
	"github.com/pulsarsoftwares/docyard/internal/gitrepo"
	"github.com/pulsarsoftwares/docyard/internal/jobs"
	"github.com/pulsarsoftwares/docyard/internal/projects"
)

func Run(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, git *gitrepo.Manager, worker *jobs.Worker) error {
	var existingOrg uuid.UUID
	err := db.WithTx(ctx, pool, db.Scope{ActorType: db.ActorSystem}, true, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM organizations WHERE slug = 'pulsar-softwares'`).Scan(&existingOrg)
	})
	if err == nil && existingOrg != uuid.Nil {
		// Ensure outbox jobs are drained if any pending
		for {
			did, werr := worker.ProcessNext(ctx)
			if werr != nil || !did {
				break
			}
		}
		return nil
	}

	pwHash, err := auth.HashPassword("docyard-demo")
	if err != nil {
		return err
	}

	orgID := uuid.New()
	userID := uuid.New()
	projectID := uuid.New()

	err = db.WithTx(ctx, pool, db.Scope{ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO organizations (id, name, slug) VALUES ($1, 'Pulsar Softwares', 'pulsar-softwares')
		`, orgID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO users (id, email, password_hash, full_name)
			VALUES ($1, 'admin@leyra.pulsarsoftwares.com', $2, 'Berk Ormanli')
		`, userID, pwHash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO organization_members (organization_id, user_id, role)
			VALUES ($1, $2, 'owner')
		`, orgID, userID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("seed org/user: %w", err)
	}

	scope := db.Scope{OrganizationID: orgID, ActorType: db.ActorMember, UserID: userID, Role: "owner"}
	projSvc := projects.NewService(pool)
	proj, ver, err := projSvc.Create(ctx, scope, projectID, projects.CreateInput{
		Name:           "Leyra Developer Docs",
		Slug:           "leyra-docs",
		DocsRootPath:   "/",
		DefaultBranch:  "main",
		Visibility:     "public",
		BrandingConfig: json.RawMessage(`{"primaryColor":"#0F766E","accentColor":"#D97706"}`),
	})
	if err != nil {
		return fmt.Errorf("seed project: %w", err)
	}

	sha, err := git.InitStarterRepo(ctx, orgID, proj.ID, proj.Name, proj.Slug, proj.DefaultBranch)
	if err != nil {
		return fmt.Errorf("seed starter git repo: %w", err)
	}

	depSvc := deployments.NewService(pool)
	if _, err := depSvc.Enqueue(ctx, scope, proj.ID, &ver.ID, "seed", proj.DefaultBranch, sha, "chore: initial seeded build"); err != nil {
		return fmt.Errorf("seed deployment: %w", err)
	}

	// Build synchronously so live docs are immediately ready after `make seed`
	for {
		did, err := worker.ProcessNext(ctx)
		if err != nil {
			return fmt.Errorf("seed build failed: %w", err)
		}
		if !did {
			break
		}
	}

	// Seed a custom domain example (pending verification)
	_ = db.WithTx(ctx, pool, scope, false, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO custom_domains (organization_id, project_id, hostname, verification_token)
			VALUES ($1, $2, 'docs.leyra.local', 'docyard-verify=leyra-demo-token')
			ON CONFLICT DO NOTHING
		`, orgID, proj.ID)
		return err
	})

	return nil
}
