package db

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ActorType string

const (
	ActorAnonymous ActorType = "anonymous"
	ActorMember    ActorType = "member"
	ActorSystem    ActorType = "system"
)

type Scope struct {
	OrganizationID uuid.UUID
	ActorType      ActorType
	UserID         uuid.UUID
	Role           string
}

func WithTx(ctx context.Context, pool *pgxpool.Pool, scope Scope, readOnly bool, fn func(pgx.Tx) error) error {
	accessMode := pgx.ReadWrite
	if readOnly {
		accessMode = pgx.ReadOnly
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: accessMode})
	if err != nil {
		return fmt.Errorf("begin scoped tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	orgStr := ""
	if scope.OrganizationID != uuid.Nil {
		orgStr = scope.OrganizationID.String()
	}
	actor := string(scope.ActorType)
	if actor == "" {
		actor = string(ActorAnonymous)
	}

	_, err = tx.Exec(ctx, `
		SELECT
			set_config('app.current_org_id', $1, true),
			set_config('app.actor_type', $2, true)
	`, orgStr, actor)
	if err != nil {
		return fmt.Errorf("set rls settings: %w", err)
	}

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit scoped tx: %w", err)
	}
	return nil
}
