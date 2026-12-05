package domains

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/auth"
	"github.com/pulsarsoftwares/docyard/internal/db"
)

var hostnameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

type CustomDomain struct {
	ID                uuid.UUID `json:"id"`
	OrganizationID    uuid.UUID `json:"organization_id"`
	ProjectID         uuid.UUID `json:"project_id"`
	Hostname          string    `json:"hostname"`
	TLSStatus         string    `json:"tls_status"`
	VerificationToken string    `json:"verification_token"`
	Verified          bool      `json:"verified"`
	CreatedAt         time.Time `json:"created_at"`
}

type Service struct {
	pool    *pgxpool.Pool
	devMode bool
}

func NewService(pool *pgxpool.Pool, devMode bool) *Service {
	return &Service{pool: pool, devMode: devMode}
}

func (s *Service) List(ctx context.Context, scope db.Scope, projectID uuid.UUID) ([]CustomDomain, error) {
	var list []CustomDomain
	err := db.WithTx(ctx, s.pool, scope, true, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, organization_id, project_id, hostname, tls_status, verification_token, verified, created_at
			FROM custom_domains
			WHERE project_id = $1
			ORDER BY created_at DESC
		`, projectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d CustomDomain
			if err := rows.Scan(&d.ID, &d.OrganizationID, &d.ProjectID, &d.Hostname, &d.TLSStatus, &d.VerificationToken, &d.Verified, &d.CreatedAt); err != nil {
				return err
			}
			list = append(list, d)
		}
		return rows.Err()
	})
	if list == nil {
		list = []CustomDomain{}
	}
	return list, err
}

func (s *Service) Add(ctx context.Context, scope db.Scope, projectID uuid.UUID, rawHostname string) (*CustomDomain, error) {
	host := strings.ToLower(strings.TrimSpace(rawHostname))
	if !hostnameRe.MatchString(host) {
		return nil, errors.New("invalid hostname format (e.g. docs.acme.com)")
	}
	tok, err := auth.RandomToken(16)
	if err != nil {
		return nil, err
	}
	verifyToken := "docyard-verify=" + tok

	var cd CustomDomain
	err = db.WithTx(ctx, s.pool, scope, false, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM projects WHERE id = $1)`, projectID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		return tx.QueryRow(ctx, `
			INSERT INTO custom_domains (organization_id, project_id, hostname, verification_token)
			VALUES ($1, $2, $3, $4)
			RETURNING id, organization_id, project_id, hostname, tls_status, verification_token, verified, created_at
		`, scope.OrganizationID, projectID, host, verifyToken).Scan(
			&cd.ID, &cd.OrganizationID, &cd.ProjectID, &cd.Hostname, &cd.TLSStatus, &cd.VerificationToken, &cd.Verified, &cd.CreatedAt,
		)
	})
	if err != nil {
		return nil, err
	}
	return &cd, nil
}

func (s *Service) Verify(ctx context.Context, scope db.Scope, projectID, domainID uuid.UUID, simulateDNS bool) (*CustomDomain, error) {
	var cd CustomDomain
	err := db.WithTx(ctx, s.pool, scope, true, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, organization_id, project_id, hostname, tls_status, verification_token, verified, created_at
			FROM custom_domains
			WHERE id = $1 AND project_id = $2
		`, domainID, projectID).Scan(
			&cd.ID, &cd.OrganizationID, &cd.ProjectID, &cd.Hostname, &cd.TLSStatus, &cd.VerificationToken, &cd.Verified, &cd.CreatedAt,
		)
	})
	if err != nil {
		return nil, err
	}

	verified := false
	if s.devMode && simulateDNS {
		verified = true
	} else {
		txtRecords, _ := net.DefaultResolver.LookupTXT(ctx, "_docyard-verify."+cd.Hostname)
		for _, txt := range txtRecords {
			if strings.TrimSpace(txt) == cd.VerificationToken {
				verified = true
				break
			}
		}
		if !verified {
			if cname, err := net.DefaultResolver.LookupCNAME(ctx, cd.Hostname); err == nil && cname != "" {
				// CNAME exists; require TXT match in production, allow explicit simulateDNS in devMode
				_ = cname
			}
		}
	}

	if !verified {
		return &cd, errors.New("DNS verification record not found yet (_docyard-verify." + cd.Hostname + ")")
	}

	err = db.WithTx(ctx, s.pool, scope, false, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			UPDATE custom_domains
			SET verified = true, tls_status = 'active'
			WHERE id = $1 AND project_id = $2
			RETURNING id, organization_id, project_id, hostname, tls_status, verification_token, verified, created_at
		`, domainID, projectID).Scan(
			&cd.ID, &cd.OrganizationID, &cd.ProjectID, &cd.Hostname, &cd.TLSStatus, &cd.VerificationToken, &cd.Verified, &cd.CreatedAt,
		)
	})
	return &cd, err
}

func (s *Service) Delete(ctx context.Context, scope db.Scope, projectID, domainID uuid.UUID) error {
	return db.WithTx(ctx, s.pool, scope, false, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM custom_domains WHERE id = $1 AND project_id = $2`, domainID, projectID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return nil
	})
}

func (s *Service) IsDomainAllowedForTLS(ctx context.Context, hostname string) bool {
	host := strings.ToLower(strings.TrimSpace(strings.Split(hostname, ":")[0]))
	if host == "" {
		return false
	}
	var exists bool
	_ = db.WithTx(ctx, s.pool, db.Scope{ActorType: db.ActorSystem}, true, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM custom_domains WHERE lower(hostname) = $1 AND verified = true
			)
		`, host).Scan(&exists)
	})
	return exists
}
