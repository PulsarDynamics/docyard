package search

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/db"
)

type Hit struct {
	PagePath    string  `json:"page_path"`
	Anchor      string  `json:"anchor"`
	Title       string  `json:"title"`
	HeadingPath string  `json:"heading_path"`
	Snippet     string  `json:"snippet"`
	ChunkType   string  `json:"chunk_type"`
	Score       float64 `json:"score"`
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) Query(ctx context.Context, orgID, projectID, versionID, deploymentID uuid.UUID, versionSlug, queryText string, limit int) ([]Hit, error) {
	q := strings.TrimSpace(queryText)
	if q == "" {
		return []Hit{}, nil
	}
	if limit <= 0 || limit > 25 {
		limit = 12
	}

	var hits []Hit
	err := db.WithTx(ctx, s.pool, db.Scope{OrganizationID: orgID, ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT
				page_path,
				anchor,
				title,
				heading_path,
				left(content_text, 180) AS snippet,
				chunk_type,
				GREATEST(
					ts_rank_cd(search_tsv, websearch_to_tsquery('english', $5)),
					similarity(title, $5) * 0.5
				) AS score
			FROM search_chunks
			WHERE organization_id = $1
			  AND project_id = $2
			  AND version_id = $3
			  AND deployment_id = $4
			  AND (
			      search_tsv @@ websearch_to_tsquery('english', $5)
			      OR title ILIKE '%' || $5 || '%'
			      OR content_text ILIKE '%' || $5 || '%'
			      OR similarity(title, $5) > 0.25
			  )
			ORDER BY score DESC, length(page_path) ASC
			LIMIT $6
		`, orgID, projectID, versionID, deploymentID, q, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h Hit
			if err := rows.Scan(&h.PagePath, &h.Anchor, &h.Title, &h.HeadingPath, &h.Snippet, &h.ChunkType, &h.Score); err != nil {
				return err
			}
			hits = append(hits, h)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		// Record search query & result_count for analytics (including zero-result failed searches)
		_, err = tx.Exec(ctx, `
			INSERT INTO search_analytics_logs (organization_id, project_id, version_slug, query_text, result_count)
			VALUES ($1, $2, $3, $4, $5)
		`, orgID, projectID, versionSlug, q, len(hits))
		return err
	})
	if hits == nil {
		hits = []Hit{}
	}
	return hits, err
}
