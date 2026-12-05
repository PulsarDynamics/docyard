package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"
)

type Manager struct {
	reposRoot string
}

type FileWrite struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func NewManager(dataDir string) (*Manager, error) {
	root := filepath.Join(dataDir, "repos")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create repos root: %w", err)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &Manager{reposRoot: abs}, nil
}

func (m *Manager) BareRepoPath(orgID, projectID uuid.UUID) string {
	return filepath.Join(m.reposRoot, "orgs", orgID.String(), "projects", projectID.String()+".git")
}

func ValidateRelPath(rel string) (string, error) {
	cleaned := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "/")
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "..") || strings.Contains(cleaned, "/../") {
		return "", errors.New("invalid relative file path")
	}
	if cleaned == ".git" || strings.HasPrefix(cleaned, ".git/") {
		return "", errors.New("cannot modify .git directory")
	}
	return cleaned, nil
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (m *Manager) InitStarterRepo(ctx context.Context, orgID, projectID uuid.UUID, projectName, projectSlug, defaultBranch string) (string, error) {
	if defaultBranch == "" {
		defaultBranch = "main"
	}
	barePath := m.BareRepoPath(orgID, projectID)
	if err := os.MkdirAll(filepath.Dir(barePath), 0o755); err != nil {
		return "", err
	}
	if _, err := os.Stat(barePath); err == nil {
		// Already initialized
		return m.HeadCommit(ctx, orgID, projectID, defaultBranch)
	}
	if _, err := runGit(ctx, "", "init", "--bare", "--initial-branch="+defaultBranch, barePath); err != nil {
		return "", err
	}

	files := starterFiles(projectName, projectSlug)
	return m.CommitFiles(ctx, orgID, projectID, defaultBranch, "Docyard", "bot@pulsarsoftwares.com", "chore: initialize starter documentation", files)
}

func (m *Manager) HeadCommit(ctx context.Context, orgID, projectID uuid.UUID, branch string) (string, error) {
	barePath := m.BareRepoPath(orgID, projectID)
	return runGit(ctx, barePath, "rev-parse", "refs/heads/"+branch)
}

func (m *Manager) ListTree(ctx context.Context, orgID, projectID uuid.UUID, ref string) ([]string, error) {
	if ref == "" {
		ref = "main"
	}
	barePath := m.BareRepoPath(orgID, projectID)
	out, err := runGit(ctx, barePath, "ls-tree", "-r", "--name-only", ref)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return []string{}, nil
	}
	lines := strings.Split(out, "\n")
	sort.Strings(lines)
	return lines, nil
}

func (m *Manager) ReadFile(ctx context.Context, orgID, projectID uuid.UUID, ref, relPath string) (string, error) {
	if ref == "" {
		ref = "main"
	}
	clean, err := ValidateRelPath(relPath)
	if err != nil {
		return "", err
	}
	barePath := m.BareRepoPath(orgID, projectID)
	cmd := exec.CommandContext(ctx, "git", "show", fmt.Sprintf("%s:%s", ref, clean))
	cmd.Dir = barePath
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("read git file %s: %w (%s)", clean, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func (m *Manager) CommitFiles(ctx context.Context, orgID, projectID uuid.UUID, branch, authorName, authorEmail, message string, files []FileWrite) (string, error) {
	if branch == "" {
		branch = "main"
	}
	if message == "" {
		message = "docs: update documentation"
	}
	if authorName == "" {
		authorName = "Docyard Editor"
	}
	if authorEmail == "" {
		authorEmail = "editor@pulsarsoftwares.com"
	}

	barePath := m.BareRepoPath(orgID, projectID)
	tmpDir, err := os.MkdirTemp("", "pd-commit-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	// Clone bare repo into temp dir (handles empty repo cleanly too)
	if _, err := runGit(ctx, "", "clone", barePath, tmpDir); err != nil {
		return "", err
	}
	_, _ = runGit(ctx, tmpDir, "config", "user.name", authorName)
	_, _ = runGit(ctx, tmpDir, "config", "user.email", authorEmail)

	// Checkout branch or create orphan/new branch if needed
	if _, err := runGit(ctx, tmpDir, "checkout", branch); err != nil {
		if _, err2 := runGit(ctx, tmpDir, "checkout", "-b", branch); err2 != nil {
			return "", err2
		}
	}

	for _, f := range files {
		clean, err := ValidateRelPath(f.Path)
		if err != nil {
			return "", err
		}
		target := filepath.Join(tmpDir, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(target, []byte(f.Content), 0o644); err != nil {
			return "", err
		}
	}

	if _, err := runGit(ctx, tmpDir, "add", "-A"); err != nil {
		return "", err
	}

	// Check if there are changes to commit
	statusOut, _ := runGit(ctx, tmpDir, "status", "--porcelain")
	if statusOut == "" {
		return m.HeadCommit(ctx, orgID, projectID, branch)
	}

	if _, err := runGit(ctx, tmpDir, "commit", "-m", message); err != nil {
		return "", err
	}
	if _, err := runGit(ctx, tmpDir, "push", "origin", "HEAD:refs/heads/"+branch); err != nil {
		return "", err
	}
	return runGit(ctx, tmpDir, "rev-parse", "HEAD")
}

func (m *Manager) WriteBinaryFile(ctx context.Context, orgID, projectID uuid.UUID, branch, authorName, authorEmail, relPath string, data []byte) (string, error) {
	clean, err := ValidateRelPath(relPath)
	if err != nil {
		return "", err
	}
	if branch == "" {
		branch = "main"
	}
	barePath := m.BareRepoPath(orgID, projectID)
	tmpDir, err := os.MkdirTemp("", "pd-media-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	if _, err := runGit(ctx, "", "clone", barePath, tmpDir); err != nil {
		return "", err
	}
	_, _ = runGit(ctx, tmpDir, "config", "user.name", authorName)
	_, _ = runGit(ctx, tmpDir, "config", "user.email", authorEmail)
	_, _ = runGit(ctx, tmpDir, "checkout", branch)

	target := filepath.Join(tmpDir, filepath.FromSlash(clean))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return "", err
	}
	if _, err := runGit(ctx, tmpDir, "add", clean); err != nil {
		return "", err
	}
	if _, err := runGit(ctx, tmpDir, "commit", "-m", "docs: upload media "+clean); err != nil {
		return "", err
	}
	if _, err := runGit(ctx, tmpDir, "push", "origin", "HEAD:refs/heads/"+branch); err != nil {
		return "", err
	}
	return runGit(ctx, tmpDir, "rev-parse", "HEAD")
}

func (m *Manager) CheckoutCommit(ctx context.Context, orgID, projectID uuid.UUID, commitSHA, destDir string) error {
	if commitSHA == "" {
		commitSHA = "HEAD"
	}
	barePath := m.BareRepoPath(orgID, projectID)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	archiveCmd := exec.CommandContext(ctx, "git", "archive", "--format=tar", commitSHA)
	archiveCmd.Dir = barePath
	tarCmd := exec.CommandContext(ctx, "tar", "-xf", "-", "-C", destDir)

	pipe, err := archiveCmd.StdoutPipe()
	if err != nil {
		return err
	}
	tarCmd.Stdin = pipe
	var archErr, tarErr bytes.Buffer
	archiveCmd.Stderr = &archErr
	tarCmd.Stderr = &tarErr

	if err := tarCmd.Start(); err != nil {
		return err
	}
	if err := archiveCmd.Start(); err != nil {
		return err
	}
	if err := archiveCmd.Wait(); err != nil {
		return fmt.Errorf("git archive: %w (%s)", err, archErr.String())
	}
	if err := tarCmd.Wait(); err != nil {
		return fmt.Errorf("tar extract: %w (%s)", err, tarErr.String())
	}
	return nil
}

func starterFiles(projectName, projectSlug string) []FileWrite {
	configJSON := fmt.Sprintf(`{
  "name": %q,
  "description": "Developer documentation, guides, and OpenAPI reference.",
  "theme": {
    "primary": "#0F766E",
    "accent": "#D97706"
  },
  "topbarLinks": [
    { "label": "Quickstart", "href": "/quickstart/" },
    { "label": "Components", "href": "/guides/components/" }
  ],
  "topbarCta": { "label": "API Reference", "href": "/api-reference/get-v1-workspaces/" },
  "navigation": [
    {
      "group": "Getting Started",
      "pages": ["index", "quickstart"]
    },
    {
      "group": "Authoring & Hosting",
      "pages": ["guides/components", "guides/custom-domains"]
    }
  ],
  "openapi": ["api-reference/openapi.yaml"],
  "footer": {
    "text": "Powered by Docyard"
  }
}
`, projectName)

	indexMDX := fmt.Sprintf(`---
title: Welcome to %s
description: Git-native developer documentation compiled in sandboxed Rust and served statically.
sidebarTitle: Introduction
badge: v1
---

Treat documentation as part of your software development lifecycle. Every edit in the Studio web editor commits cleanly to Git and compiles into an immutable static bundle.

<Callout type="tip" title="Zero-Trust Sandboxed Builds">
All MDX pages and OpenAPI specs are compiled inside an isolated Rust AST compiler with strict HTML sanitization—never arbitrary server-side eval.
</Callout>

## Explore the Platform

<CardGroup cols="2">
  <Card title="Quickstart Guide" badge="5 min" href="quickstart/">
    Create your first documentation page, commit to Git, and inspect the live static bundle.
  </Card>
  <Card title="MDX Components" badge="Interactive" href="guides/components/">
    Use Callouts, Tabs, CodeGroups, Accordions, and Steps with built-in find-in-page support.
  </Card>
  <Card title="Custom Domains & TLS" badge="Hosting" href="guides/custom-domains/">
    Bind a custom hostname like docs.acme.com with CNAME/TXT verification.
  </Card>
  <Card title="OpenAPI Reference" badge="3.1" href="api-reference/get-v1-workspaces/">
    Browse parsed endpoints, schema trees, and multi-language request snippets.
  </Card>
</CardGroup>

## Quick CLI Check

`+"```bash title=\"verify.sh\""+`
curl -fsS https://api.leyra.pulsarsoftwares.com/v1/workspaces \
  -H "Authorization: Bearer dy_live_demo"
`+"```"+`
`, projectName)

	quickstartMDX := fmt.Sprintf(`---
title: Quickstart
description: Publish your %s documentation site in three steps.
---

<Steps>
  <Step title="Connect or Initialize Repository">
    Your documentation lives as standard Markdown/MDX files alongside docyard.json and openapi.yaml.
  </Step>
  <Step title="Author with MDX & Live Preview">
    Use the Studio editor to preview callouts, tabbed code blocks, and accordions rendered by the exact Rust compiler.
  </Step>
  <Step title="Commit, Build & Roll Back Anytime">
    Each deployment produces an immutable artifact directory with instant 1-click rollback and offline ZIP export.
  </Step>
</Steps>

## SDK Installation

<CodeGroup>
`+"```typescript title=\"TypeScript\""+`
import { PulsarClient } from "@pulsar/sdk";

const client = new PulsarClient({
  apiKey: process.env.PULSAR_API_KEY!,
});
const workspaces = await client.workspaces.list();
`+"```"+`
`+"```go title=\"Go\""+`
client := pulsar.NewClient(os.Getenv("PULSAR_API_KEY"))
workspaces, err := client.ListWorkspaces(ctx)
if err != nil {
    log.Fatal(err)
}
`+"```"+`
`+"```python title=\"Python\""+`
from pulsar_sdk import PulsarClient

client = PulsarClient(api_key=os.environ["PULSAR_API_KEY"])
workspaces = client.workspaces.list()
`+"```"+`
</CodeGroup>
`, projectName)

	componentsMDX := `---
title: Built-in MDX Components
description: Safe declarative components compiled without arbitrary JavaScript execution.
---

<Note title="Declarative AST Pipeline">
Components compile to accessible native HTML semantics (` + "`<details>`" + `, ` + "`hidden=\"until-found\"`" + `, ` + "`<dialog>`" + `) with zero runtime bloat.
</Note>

## Synchronized Tabs

<Tabs>
  <Tab title="CLI">
    Run ` + "`docyard serve`" + ` to launch the control plane, worker, and static docs router on a single port.
  </Tab>
  <Tab title="Docker Compose">
    Run ` + "`docker compose up --build`" + ` to boot PostgreSQL 16 and Docyard together.
  </Tab>
</Tabs>

## Frequently Asked Questions

<AccordionGroup>
  <Accordion title="How does search work for offline ZIP exports?" defaultOpen>
    Hosted sites query PostgreSQL ` + "`tsvector`" + ` full-text search at ` + "`/_docyard/search`" + `, while offline archives automatically fall back to the bundled ` + "`search-index.json`" + `.
  </Accordion>
  <Accordion title="Are custom scripts stripped from MDX?">
    Yes. ` + "`import`" + `/` + "`export`" + ` statements and unsafe HTML tags like ` + "`<script>`" + ` or event handlers are stripped and sanitized via Ammonia.
  </Accordion>
</AccordionGroup>
`

	domainsMDX := fmt.Sprintf(`---
title: Custom Domains & SSL
description: Bind custom hostnames and configure automated TLS verification for %s.
---

Point your DNS CNAME record to your Docyard edge host and verify ownership using the generated TXT token.

<Callout type="info" title="On-Demand TLS Endpoint">
Self-hosted deployments expose ` + "`GET /_docyard/tls/check?domain=...`" + ` for Caddy on-demand TLS certificate issuance.
</Callout>

| Step | Record Type | Target |
| :--- | :--- | :--- |
| Routing | ` + "`CNAME`" + ` | ` + "`edge.docyard.dev`" + ` |
| Ownership | ` + "`TXT`" + ` | ` + "`_docyard-verify.<your-domain>`" + ` |
`, projectSlug)

	openapiYAML := `openapi: 3.0.3
info:
  title: Leyra Workspace API
  version: "1.0.0"
servers:
  - url: https://api.leyra.pulsarsoftwares.com
security:
  - bearerAuth: []
paths:
  /v1/workspaces:
    get:
      summary: List workspaces
      description: Returns all workspaces accessible to the authenticated API key.
      tags:
        - Workspaces
      parameters:
        - name: limit
          in: query
          required: false
          description: Maximum number of workspaces to return.
          schema:
            type: integer
      responses:
        "200":
          description: Paginated workspace list
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/WorkspaceList"
    post:
      summary: Create workspace
      description: Provisions a new workspace inside the organization.
      tags:
        - Workspaces
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/CreateWorkspaceRequest"
      responses:
        "201":
          description: Created workspace
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Workspace"
  /v1/documents/{doc_id}:
    get:
      summary: Get document
      description: Fetches a single document by ID.
      tags:
        - Documents
      parameters:
        - name: doc_id
          in: path
          required: true
          description: Document UUID
          schema:
            type: string
      responses:
        "200":
          description: Document payload
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Document"
components:
  securitySchemes:
    bearerAuth:
      type: http
      scheme: bearer
  schemas:
    Workspace:
      type: object
      required: [id, name, slug]
      properties:
        id:
          type: string
          description: Unique workspace UUID
          example: "ws_0193a8c0"
        name:
          type: string
          description: Display name
          example: "Engineering Handbook"
        slug:
          type: string
          description: URL-safe slug
          example: "eng-handbook"
    WorkspaceList:
      type: object
      properties:
        items:
          type: array
          items:
            $ref: "#/components/schemas/Workspace"
    CreateWorkspaceRequest:
      type: object
      required: [name, slug]
      properties:
        name:
          type: string
          example: "Product Docs"
        slug:
          type: string
          example: "product-docs"
    Document:
      type: object
      required: [id, title]
      properties:
        id:
          type: string
          example: "doc_9912"
        title:
          type: string
          example: "Architecture Overview"
        parent:
          $ref: "#/components/schemas/Document"
`

	return []FileWrite{
		{Path: "docyard.json", Content: configJSON},
		{Path: "index.mdx", Content: indexMDX},
		{Path: "quickstart.mdx", Content: quickstartMDX},
		{Path: "guides/components.mdx", Content: componentsMDX},
		{Path: "guides/custom-domains.mdx", Content: domainsMDX},
		{Path: "api-reference/openapi.yaml", Content: openapiYAML},
	}
}
