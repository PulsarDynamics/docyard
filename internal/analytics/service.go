package analytics

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/db"
)

type EventInput struct {
	OrganizationID uuid.UUID
	ProjectID      uuid.UUID
	VersionSlug    string
	EventType      string
	PagePath       string
	APIEndpoint    string
	HelpfulVote    *int16
}

type PopularPage struct {
	PagePath string `json:"page_path"`
	Views    int64  `json:"views"`
}

type QueryStat struct {
	QueryText string `json:"query_text"`
	Count     int64  `json:"count"`
}

type Overview struct {
	Range          string        `json:"range"`
	PageViews      int64         `json:"page_views"`
	CodeCopies     int64         `json:"code_copies"`
	HelpfulVotes   int64         `json:"helpful_votes"`
	UnhelpfulVotes int64         `json:"unhelpful_votes"`
	PopularPages   []PopularPage `json:"popular_pages"`
	TopSearches    []QueryStat   `json:"top_searches"`
	FailedSearches []QueryStat   `json:"failed_searches"`
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) RecordEvent(ctx context.Context, ev EventInput) error {
	switch ev.EventType {
	case "pageview", "api_playground", "feedback", "code_copy":
	default:
		ev.EventType = "pageview"
	}
	if ev.VersionSlug == "" {
		ev.VersionSlug = "latest"
	}
	if ev.PagePath == "" {
		ev.PagePath = "/"
	}
	return db.WithTx(ctx, s.pool, db.Scope{OrganizationID: ev.OrganizationID, ActorType: db.ActorSystem}, false, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO docs_analytics_events (organization_id, project_id, version_slug, event_type, page_path, api_endpoint, helpful_vote)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7)
		`, ev.OrganizationID, ev.ProjectID, ev.VersionSlug, ev.EventType, ev.PagePath, ev.APIEndpoint, ev.HelpfulVote)
		return err
	})
}

func (s *Service) Overview(ctx context.Context, scope db.Scope, projectID uuid.UUID, rangeLabel string) (*Overview, error) {
	days := 30
	switch rangeLabel {
	case "7d":
		days = 7
	case "90d":
		days = 90
	default:
		rangeLabel = "30d"
	}

	out := &Overview{
		Range:          rangeLabel,
		PopularPages:   []PopularPage{},
		TopSearches:    []QueryStat{},
		FailedSearches: []QueryStat{},
	}

	err := db.WithTx(ctx, s.pool, scope, true, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT
				coalesce(count(*) FILTER (WHERE event_type = 'pageview'), 0),
				coalesce(count(*) FILTER (WHERE event_type = 'code_copy'), 0),
				coalesce(count(*) FILTER (WHERE event_type = 'feedback' AND helpful_vote > 0), 0),
				coalesce(count(*) FILTER (WHERE event_type = 'feedback' AND helpful_vote < 0), 0)
			FROM docs_analytics_events
			WHERE project_id = $1 AND occurred_at >= now() - ($2::int * interval '1 day')
		`, projectID, days).Scan(&out.PageViews, &out.CodeCopies, &out.HelpfulVotes, &out.UnhelpfulVotes)
		if err != nil {
			return err
		}

		rows, err := tx.Query(ctx, `
			SELECT page_path, count(*) AS views
			FROM docs_analytics_events
			WHERE project_id = $1 AND event_type = 'pageview' AND occurred_at >= now() - ($2::int * interval '1 day')
			GROUP BY page_path
			ORDER BY views DESC
			LIMIT 10
		`, projectID, days)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p PopularPage
			if err := rows.Scan(&p.PagePath, &p.Views); err != nil {
				rows.Close()
				return err
			}
			out.PopularPages = append(out.PopularPages, p)
		}
		rows.Close()

		topRows, err := tx.Query(ctx, `
			SELECT query_text, count(*) AS cnt
			FROM search_analytics_logs
			WHERE project_id = $1 AND occurred_at >= now() - ($2::int * interval '1 day')
			GROUP BY query_text
			ORDER BY cnt DESC
			LIMIT 10
		`, projectID, days)
		if err != nil {
			return err
		}
		for topRows.Next() {
			var q QueryStat
			if err := topRows.Scan(&q.QueryText, &q.Count); err != nil {
				topRows.Close()
				return err
			}
			out.TopSearches = append(out.TopSearches, q)
		}
		topRows.Close()

		failRows, err := tx.Query(ctx, `
			SELECT query_text, count(*) AS cnt
			FROM search_analytics_logs
			WHERE project_id = $1 AND result_count = 0 AND occurred_at >= now() - ($2::int * interval '1 day')
			GROUP BY query_text
			ORDER BY cnt DESC
			LIMIT 10
		`, projectID, days)
		if err != nil {
			return err
		}
		for failRows.Next() {
			var q QueryStat
			if err := failRows.Scan(&q.QueryText, &q.Count); err != nil {
				failRows.Close()
				return err
			}
			out.FailedSearches = append(out.FailedSearches, q)
		}
		failRows.Close()

		return nil
	})
	return out, err
}
