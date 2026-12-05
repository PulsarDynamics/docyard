package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulsarsoftwares/docyard/internal/builder"
	"github.com/pulsarsoftwares/docyard/internal/config"
	"github.com/pulsarsoftwares/docyard/internal/db"
	"github.com/pulsarsoftwares/docyard/internal/gitrepo"
	"github.com/pulsarsoftwares/docyard/internal/httpapi"
	"github.com/pulsarsoftwares/docyard/internal/jobs"
	"github.com/pulsarsoftwares/docyard/internal/storage"
)

type testEnv struct {
	srv    *httptest.Server
	pool   *pgxpool.Pool
	worker *jobs.Worker
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return setupTestEnvWith(t, nil)
}

// setupTestEnvWith is setupTestEnv with a hook to adjust the config.
func setupTestEnvWith(t *testing.T, adjust func(*config.Config)) *testEnv {
	t.Helper()

	adminURL := os.Getenv("DOCYARD_TEST_ADMIN_DATABASE_URL")
	if adminURL == "" {
		adminURL = "postgres://berkormanli@localhost:5432/docyard_test?sslmode=disable"
	}
	appURL := os.Getenv("DOCYARD_TEST_DATABASE_URL")
	if appURL == "" {
		appURL = "postgres://docyard_app:docyard_app@localhost:5432/docyard_test?sslmode=disable"
	}
	builderBin := os.Getenv("DOCYARD_TEST_BUILDER_BIN")
	if builderBin == "" {
		abs, err := filepath.Abs("../../bin/docyard-builder")
		if err != nil {
			t.Fatal(err)
		}
		builderBin = abs
	}

	ctx := context.Background()
	adminPool, err := db.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect admin db: %v", err)
	}
	_, err = adminPool.Exec(ctx, `
		DROP SCHEMA public CASCADE;
		CREATE SCHEMA public;
		GRANT ALL ON SCHEMA public TO berkormanli;
		GRANT USAGE ON SCHEMA public TO docyard_app;
	`)
	adminPool.Close()
	if err != nil {
		t.Fatalf("reset schema: %v", err)
	}

	if err := db.Migrate(ctx, adminURL); err != nil {
		t.Fatalf("migrate test db: %v", err)
	}

	pool, err := db.Connect(ctx, appURL)
	if err != nil {
		t.Fatalf("connect app db: %v", err)
	}
	t.Cleanup(pool.Close)

	dataDir := t.TempDir()
	gitMgr, err := gitrepo.NewManager(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewArtifactStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	runner := builder.NewRunner(builderBin, 60)

	cfg := config.Config{
		Port:                "0",
		BaseURL:             "http://localhost",
		DatabaseURL:         appURL,
		AdminDatabaseURL:    adminURL,
		DataDir:             dataDir,
		BuilderBin:          builderBin,
		CookieSecure:        false,
		DevMode:             true,
		BuildTimeoutSeconds: 60,
	}
	if adjust != nil {
		adjust(&cfg)
	}

	worker := jobs.NewWorker(pool, cfg, gitMgr, store, runner)
	router := httpapi.NewRouter(pool, cfg, gitMgr, store, runner)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	return &testEnv{srv: srv, pool: pool, worker: worker}
}

func newClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 15 * time.Second}
}

func doJSON(t *testing.T, client *http.Client, method, url, csrf, bearer string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(rawResp, &out)
	return resp, out
}

func doGetRaw(t *testing.T, client *http.Client, url, hostHeader string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if hostHeader != "" {
		req.Host = hostHeader
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

func drainWorker(t *testing.T, w *jobs.Worker) {
	t.Helper()
	ctx := context.Background()
	for {
		did, err := w.ProcessNext(ctx)
		if err != nil {
			t.Fatalf("worker failed: %v", err)
		}
		if !did {
			break
		}
	}
}

func TestEndToEndLifecycleAndRLSIsolation(t *testing.T) {
	env := setupTestEnv(t)

	// 1. Register Org A and Org B
	clientA := newClient(t)
	resp, bodyA := doJSON(t, clientA, http.MethodPost, env.srv.URL+"/v1/auth/register", "", "", map[string]any{
		"email":     "alice@orga.dev",
		"password":  "password1234",
		"full_name": "Alice OrgA",
		"org_name":  "Org Alpha",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register org A: %d %v", resp.StatusCode, bodyA)
	}
	csrfA := bodyA["csrf_token"].(string)
	orgAID := uuid.MustParse(bodyA["user"].(map[string]any)["organization_id"].(string))

	clientB := newClient(t)
	resp, bodyB := doJSON(t, clientB, http.MethodPost, env.srv.URL+"/v1/auth/register", "", "", map[string]any{
		"email":     "bob@orgb.dev",
		"password":  "password1234",
		"full_name": "Bob OrgB",
		"org_name":  "Org Beta",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register org B: %d %v", resp.StatusCode, bodyB)
	}
	csrfB := bodyB["csrf_token"].(string)
	orgBID := uuid.MustParse(bodyB["user"].(map[string]any)["organization_id"].(string))

	// 2. Enforce CSRF protection on mutating cookie requests
	resp, _ = doJSON(t, clientA, http.MethodPost, env.srv.URL+"/v1/projects", "", "", map[string]any{
		"name": "No CSRF",
		"slug": "no-csrf",
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without CSRF token, got %d", resp.StatusCode)
	}

	// 3. Org A creates a project -> worker builds initial static bundle
	resp, createRes := doJSON(t, clientA, http.MethodPost, env.srv.URL+"/v1/projects", csrfA, "", map[string]any{
		"name": "Alpha SDK Docs",
		"slug": "alpha-sdk",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project: %d %v", resp.StatusCode, createRes)
	}
	projID := createRes["project"].(map[string]any)["id"].(string)
	verID := createRes["version"].(map[string]any)["id"].(string)
	dep1ID := createRes["deployment"].(map[string]any)["id"].(string)

	drainWorker(t, env.worker)

	// 4. Verify live static site, sitemap.xml, llms.txt, OpenAPI page, and strict CSP
	pubClient := newClient(t)
	resp, htmlBytes := doGetRaw(t, pubClient, env.srv.URL+"/docs/alpha-sdk/", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /docs/alpha-sdk/ status %d", resp.StatusCode)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "sha256-") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("unexpected CSP header: %q", csp)
	}
	if !strings.Contains(string(htmlBytes), "Welcome to Alpha SDK Docs") {
		t.Fatalf("expected starter heading in HTML")
	}

	resp, sitemapBytes := doGetRaw(t, pubClient, env.srv.URL+"/docs/alpha-sdk/sitemap.xml", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(sitemapBytes), "<urlset") {
		t.Fatalf("invalid sitemap.xml: %d", resp.StatusCode)
	}

	resp, llmsBytes := doGetRaw(t, pubClient, env.srv.URL+"/docs/alpha-sdk/llms.txt", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(llmsBytes), "Alpha SDK Docs") {
		t.Fatalf("invalid llms.txt: %d", resp.StatusCode)
	}

	resp, apiPageBytes := doGetRaw(t, pubClient, env.srv.URL+"/docs/alpha-sdk/api-reference/get-v1-workspaces/", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(apiPageBytes), "/v1/workspaces") {
		t.Fatalf("expected OpenAPI endpoint page, got %d", resp.StatusCode)
	}

	// 5. Cross-tenant RLS isolation checks (API + raw SQL)
	resp, listB := doJSON(t, clientB, http.MethodGet, env.srv.URL+"/v1/projects", "", "", nil)
	if resp.StatusCode != http.StatusOK || len(listB["items"].([]any)) != 0 {
		t.Fatalf("Org B should see 0 projects, got %v", listB)
	}
	resp, _ = doJSON(t, clientB, http.MethodGet, env.srv.URL+"/v1/projects/"+projID, "", "", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("Org B should get 404 on Org A project, got %d", resp.StatusCode)
	}
	resp, _ = doJSON(t, clientB, http.MethodPost, env.srv.URL+"/v1/projects/"+projID+"/domains", csrfB, "", map[string]any{
		"hostname": "evil.orgb.test",
	})
	if resp.StatusCode == http.StatusCreated {
		t.Fatalf("Org B must not be able to add domain to Org A project")
	}

	// Verify direct PostgreSQL RLS enforcement using non-superuser app pool
	var rlsProjectCount int
	err := db.WithTx(context.Background(), env.pool, db.Scope{OrganizationID: orgBID, ActorType: db.ActorMember}, true, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM projects`).Scan(&rlsProjectCount)
	})
	if err != nil || rlsProjectCount != 0 {
		t.Fatalf("RLS check failed: err=%v count=%d", err, rlsProjectCount)
	}
	_ = orgAID

	// 6. Preview XSS sanitization + Editor commit -> worker build #2
	resp, prevRes := doJSON(t, clientA, http.MethodPost, env.srv.URL+"/v1/projects/"+projID+"/preview", csrfA, "", map[string]any{
		"path":     "index.mdx",
		"markdown": "# Hello\n\n<script>alert('xss')</script>\n\n<Callout type=\"tip\">Safe note</Callout>",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview failed: %d %v", resp.StatusCode, prevRes)
	}
	prevHTML := prevRes["html"].(string)
	if strings.Contains(prevHTML, "<script") || !strings.Contains(prevHTML, "pd-callout-tip") {
		t.Fatalf("preview XSS sanitization failed: %s", prevHTML)
	}

	resp, commitRes := doJSON(t, clientA, http.MethodPost, env.srv.URL+"/v1/projects/"+projID+"/editor/commit", csrfA, "", map[string]any{
		"commit_message": "docs: add telemetry section",
		"files": []map[string]string{
			{
				"path":    "index.mdx",
				"content": "---\ntitle: Alpha SDK v2\ndescription: Updated docs\n---\n\n## Telemetry Pipeline\n\nSearchable zephyrrusttoken phrase for FTS verification.\n",
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("editor commit failed: %d %v", resp.StatusCode, commitRes)
	}
	dep2ID := commitRes["deployment"].(map[string]any)["id"].(string)
	drainWorker(t, env.worker)

	resp, htmlV2 := doGetRaw(t, pubClient, env.srv.URL+"/docs/alpha-sdk/", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(htmlV2), "zephyrrusttoken") {
		t.Fatalf("expected updated content live after build #2")
	}

	// 7. Full-text search + failed search + analytics
	resp, searchHitRes := doGetRaw(t, pubClient, env.srv.URL+"/_docyard/search?q=zephyrrusttoken&project=alpha-sdk", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(searchHitRes), "Telemetry Pipeline") {
		t.Fatalf("expected FTS hit for zephyrrusttoken, got %d %s", resp.StatusCode, string(searchHitRes))
	}

	_, _ = doGetRaw(t, pubClient, env.srv.URL+"/_docyard/search?q=nonexistentquantumterm&project=alpha-sdk", "")
	_, _ = doJSON(t, pubClient, http.MethodPost, env.srv.URL+"/_docyard/analytics/event", "", "", map[string]any{
		"project_slug": "alpha-sdk",
		"event_type":   "pageview",
		"page_path":    "/",
	})
	_, _ = doJSON(t, pubClient, http.MethodPost, env.srv.URL+"/_docyard/analytics/event", "", "", map[string]any{
		"project_slug": "alpha-sdk",
		"event_type":   "feedback",
		"page_path":    "/",
		"helpful_vote": 1,
	})

	resp, analyticsRes := doJSON(t, clientA, http.MethodGet, env.srv.URL+"/v1/projects/"+projID+"/analytics/overview?range=30d", "", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("analytics overview failed: %d", resp.StatusCode)
	}
	if int(analyticsRes["page_views"].(float64)) < 1 || int(analyticsRes["helpful_votes"].(float64)) < 1 {
		t.Fatalf("expected page_views and helpful_votes >= 1, got %v", analyticsRes)
	}
	failedList := analyticsRes["failed_searches"].([]any)
	if len(failedList) == 0 || failedList[0].(map[string]any)["query_text"] != "nonexistentquantumterm" {
		t.Fatalf("expected nonexistentquantumterm in failed_searches, got %v", failedList)
	}

	// 8. Atomic Rollback to Deployment #1 + Offline ZIP export
	resp, _ = doJSON(t, clientA, http.MethodPost, env.srv.URL+"/v1/projects/"+projID+"/versions/"+verID+"/rollback", csrfA, "", map[string]any{
		"deployment_id": dep1ID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rollback failed: %d", resp.StatusCode)
	}
	resp, htmlRolledBack := doGetRaw(t, pubClient, env.srv.URL+"/docs/alpha-sdk/", "")
	if resp.StatusCode != http.StatusOK || strings.Contains(string(htmlRolledBack), "zephyrrusttoken") {
		t.Fatalf("expected rolled-back HTML without zephyrrusttoken")
	}

	resp, zipBytes := doGetRaw(t, clientA, env.srv.URL+"/v1/deployments/"+dep2ID+"/offline-bundle", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("offline bundle failed: %d", resp.StatusCode)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid offline zip: %v", err)
	}
	foundFiles := map[string]bool{}
	for _, f := range zr.File {
		foundFiles[f.Name] = true
	}
	for _, required := range []string{"index.html", "assets/docs.css", "assets/docs.js", "llms.txt", "search-index.json"} {
		if !foundFiles[required] {
			t.Fatalf("offline zip missing %s", required)
		}
	}

	// 9. Custom Domain Verification, On-Demand TLS Check & Host Routing
	resp, domRes := doJSON(t, clientA, http.MethodPost, env.srv.URL+"/v1/projects/"+projID+"/domains", csrfA, "", map[string]any{
		"hostname": "docs.acme.test",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add domain failed: %d %v", resp.StatusCode, domRes)
	}
	domID := domRes["domain"].(map[string]any)["id"].(string)

	resp, _ = doGetRaw(t, pubClient, env.srv.URL+"/_docyard/tls/check?domain=docs.acme.test", "")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unverified domain should return 403 on tls check, got %d", resp.StatusCode)
	}

	resp, verDomRes := doJSON(t, clientA, http.MethodPost, env.srv.URL+"/v1/projects/"+projID+"/domains/"+domID+"/verify", csrfA, "", map[string]any{
		"simulate_dns": true,
	})
	if resp.StatusCode != http.StatusOK || verDomRes["domain"].(map[string]any)["verified"] != true {
		t.Fatalf("verify domain failed: %d %v", resp.StatusCode, verDomRes)
	}

	resp, _ = doGetRaw(t, pubClient, env.srv.URL+"/_docyard/tls/check?domain=docs.acme.test", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("verified domain should return 200 on tls check, got %d", resp.StatusCode)
	}

	resp, hostHTML := doGetRaw(t, pubClient, env.srv.URL+"/", "docs.acme.test")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(hostHTML), "Welcome to Alpha SDK Docs") {
		t.Fatalf("custom domain Host routing failed: status=%d", resp.StatusCode)
	}

	// 10. Scoped Bearer API Key auth & revocation
	resp, keyRes := doJSON(t, clientA, http.MethodPost, env.srv.URL+"/v1/api-keys", csrfA, "", map[string]any{
		"name": "CI Key",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create api key failed: %d %v", resp.StatusCode, keyRes)
	}
	rawKey := keyRes["token"].(string)
	keyID := keyRes["id"].(string)

	bearerClient := newClient(t)
	resp, _ = doJSON(t, bearerClient, http.MethodGet, env.srv.URL+"/v1/projects", "", rawKey, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("api key auth failed: %d", resp.StatusCode)
	}

	resp, _ = doJSON(t, clientA, http.MethodDelete, env.srv.URL+"/v1/api-keys/"+keyID, csrfA, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke api key failed: %d", resp.StatusCode)
	}

	resp, _ = doJSON(t, bearerClient, http.MethodGet, env.srv.URL+"/v1/projects", "", rawKey, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked api key should fail with 401, got %d", resp.StatusCode)
	}
}
