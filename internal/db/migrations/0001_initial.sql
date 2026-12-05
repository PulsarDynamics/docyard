CREATE EXTENSION IF NOT EXISTS "pgcrypto";
CREATE EXTENSION IF NOT EXISTS "pg_trgm";

CREATE TABLE organizations (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL UNIQUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    full_name     TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE organization_members (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role            TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'editor', 'viewer')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (organization_id, user_id)
);

CREATE TABLE sessions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash      TEXT NOT NULL UNIQUE,
    csrf_token      TEXT NOT NULL,
    expires_at      TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_sessions_token ON sessions (token_hash);

CREATE TABLE api_keys (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    created_by      UUID REFERENCES users(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    key_prefix      TEXT NOT NULL,
    key_hash        TEXT NOT NULL UNIQUE,
    scopes          TEXT[] NOT NULL DEFAULT ARRAY['projects:read'],
    last_used_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE projects (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id   UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name              TEXT NOT NULL,
    slug              TEXT NOT NULL UNIQUE,
    docs_root_path    TEXT NOT NULL DEFAULT '/',
    default_branch    TEXT NOT NULL DEFAULT 'main',
    visibility        TEXT NOT NULL DEFAULT 'public' CHECK (visibility IN ('public', 'password', 'authenticated')),
    password_hash     TEXT,
    branding_config   JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (organization_id, id)
);
CREATE INDEX idx_projects_org ON projects (organization_id, created_at DESC);

CREATE TABLE project_versions (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id      UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id           UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name                 TEXT NOT NULL,
    slug                 TEXT NOT NULL,
    git_ref              TEXT NOT NULL,
    is_default           BOOLEAN NOT NULL DEFAULT false,
    active_deployment_id UUID,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, slug)
);

CREATE TABLE custom_domains (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id    UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id         UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    hostname           TEXT NOT NULL UNIQUE,
    tls_status         TEXT NOT NULL DEFAULT 'pending' CHECK (tls_status IN ('pending', 'provisioning', 'active', 'failed')),
    verification_token TEXT NOT NULL,
    verified           BOOLEAN NOT NULL DEFAULT false,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (organization_id, project_id) REFERENCES projects(organization_id, id) ON DELETE CASCADE
);

CREATE TABLE deployments (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id      UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version_id      UUID REFERENCES project_versions(id) ON DELETE SET NULL,
    trigger_type    TEXT NOT NULL CHECK (trigger_type IN ('git_push', 'pull_request', 'web_editor', 'manual', 'api', 'seed')),
    git_branch      TEXT NOT NULL,
    git_commit_sha  TEXT NOT NULL,
    commit_message  TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL CHECK (status IN ('queued', 'building', 'succeeded', 'failed', 'cancelled')),
    artifact_prefix TEXT NOT NULL,
    preview_url     TEXT,
    build_logs      TEXT NOT NULL DEFAULT '',
    page_count      INTEGER NOT NULL DEFAULT 0,
    endpoint_count  INTEGER NOT NULL DEFAULT 0,
    duration_ms     INTEGER,
    error_summary   TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at    TIMESTAMPTZ
);
CREATE INDEX idx_deployments_org_proj ON deployments (organization_id, project_id, created_at DESC);

CREATE TABLE openapi_specs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id      UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    deployment_id   UUID NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
    version_label   TEXT NOT NULL,
    source_path     TEXT NOT NULL,
    endpoint_count  INTEGER NOT NULL DEFAULT 0,
    parsed_summary  JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE TABLE search_chunks (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id      UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version_id      UUID NOT NULL REFERENCES project_versions(id) ON DELETE CASCADE,
    deployment_id   UUID NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
    page_path       TEXT NOT NULL,
    anchor          TEXT NOT NULL DEFAULT '',
    title           TEXT NOT NULL,
    heading_path    TEXT NOT NULL,
    chunk_type      TEXT NOT NULL CHECK (chunk_type IN ('prose', 'code', 'openapi_endpoint')),
    content_text    TEXT NOT NULL,
    search_tsv      TSVECTOR GENERATED ALWAYS AS (
        setweight(to_tsvector('english', coalesce(title, '')), 'A') ||
        setweight(to_tsvector('english', coalesce(heading_path, '')), 'B') ||
        setweight(to_tsvector('english', coalesce(content_text, '')), 'C')
    ) STORED,
    visibility      TEXT NOT NULL DEFAULT 'public'
);
CREATE INDEX idx_search_chunks_tsv ON search_chunks USING GIN (search_tsv);
CREATE INDEX idx_search_chunks_trgm ON search_chunks USING GIN (title gin_trgm_ops);
CREATE INDEX idx_search_chunks_scope ON search_chunks (organization_id, project_id, version_id, deployment_id);

CREATE TABLE docs_analytics_events (
    id              UUID NOT NULL DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL,
    project_id      UUID NOT NULL,
    version_slug    TEXT NOT NULL DEFAULT 'latest',
    event_type      TEXT NOT NULL CHECK (event_type IN ('pageview', 'api_playground', 'feedback', 'code_copy')),
    page_path       TEXT NOT NULL,
    api_endpoint    TEXT,
    helpful_vote    SMALLINT,
    visitor_hash    BIGINT,
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id, occurred_at)
) PARTITION BY RANGE (occurred_at);

CREATE TABLE docs_analytics_events_default PARTITION OF docs_analytics_events DEFAULT;
CREATE INDEX idx_docs_analytics_proj_time ON docs_analytics_events (organization_id, project_id, occurred_at DESC);

CREATE TABLE search_analytics_logs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id      UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version_slug    TEXT NOT NULL DEFAULT 'latest',
    query_text      TEXT NOT NULL,
    result_count    INTEGER NOT NULL,
    clicked_path    TEXT,
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_search_logs_proj_time ON search_analytics_logs (organization_id, project_id, occurred_at DESC);

CREATE TABLE outbox_jobs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    job_type        TEXT NOT NULL,
    payload         JSONB NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'completed', 'failed')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    max_attempts    INTEGER NOT NULL DEFAULT 3,
    run_after       TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_error      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at    TIMESTAMPTZ
);
CREATE INDEX idx_outbox_jobs_claim ON outbox_jobs (status, run_after) WHERE status = 'pending';

-- Multi-tenant Row-Level Security (RLS)
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'organization_members',
        'sessions',
        'api_keys',
        'projects',
        'project_versions',
        'custom_domains',
        'deployments',
        'openapi_specs',
        'search_chunks',
        'docs_analytics_events',
        'search_analytics_logs',
        'outbox_jobs'
    ]
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %I USING (
                current_setting(''app.actor_type'', true) = ''system''
                OR organization_id = NULLIF(current_setting(''app.current_org_id'', true), '''')::uuid
            ) WITH CHECK (
                current_setting(''app.actor_type'', true) = ''system''
                OR organization_id = NULLIF(current_setting(''app.current_org_id'', true), '''')::uuid
            )',
            tbl
        );
    END LOOP;
END $$;

-- Grant privileges to non-superuser application role if present
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'docyard_app') THEN
        GRANT USAGE ON SCHEMA public TO docyard_app;
        GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO docyard_app;
        GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO docyard_app;
    END IF;
END $$;
