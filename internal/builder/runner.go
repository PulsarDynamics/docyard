package builder

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type Runner struct {
	binPath string
	timeout time.Duration
}

type SearchChunk struct {
	PagePath    string `json:"page_path"`
	Anchor      string `json:"anchor"`
	Title       string `json:"title"`
	HeadingPath string `json:"heading_path"`
	ChunkType   string `json:"chunk_type"`
	ContentText string `json:"content_text"`
}

type OpenApiSpecSummary struct {
	SourcePath    string          `json:"source_path"`
	Title         string          `json:"title"`
	VersionLabel  string          `json:"version_label"`
	ServerURL     string          `json:"server_url"`
	EndpointCount int             `json:"endpoint_count"`
	Endpoints     json.RawMessage `json:"endpoints"`
}

type BuildManifest struct {
	Name          string               `json:"name"`
	PageCount     int                  `json:"page_count"`
	EndpointCount int                  `json:"endpoint_count"`
	Warnings      []string             `json:"warnings"`
	OpenApiSpecs  []OpenApiSpecSummary `json:"openapi_specs"`
	FOUCScript    string               `json:"fouc_script"`
}

type BuildResult struct {
	Manifest BuildManifest
	Chunks   []SearchChunk
	Logs     string
	FOUCHash string
}

type PreviewResult struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	HTML        string `json:"html"`
	Headings    []struct {
		Level int    `json:"level"`
		ID    string `json:"id"`
		Text  string `json:"text"`
	} `json:"headings"`
	Warnings []string `json:"warnings"`
}

func NewRunner(binPath string, timeoutSeconds int) *Runner {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 60
	}
	return &Runner{
		binPath: binPath,
		timeout: time.Duration(timeoutSeconds) * time.Second,
	}
}

func (r *Runner) Build(ctx context.Context, inputDir, outputDir, siteURL, brandingJSON string) (*BuildResult, error) {
	runCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	args := []string{
		"build",
		"--input", inputDir,
		"--output", outputDir,
		"--site-url", siteURL,
	}
	if brandingJSON != "" {
		args = append(args, "--branding-json", brandingJSON)
	}

	cmd := exec.CommandContext(runCtx, r.binPath, args...)
	// Sandboxed environment: minimal PATH, no inherited secrets or HOME
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=/nonexistent",
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	logs := stdout.String()
	if stderr.Len() > 0 {
		logs += "\n" + stderr.String()
	}
	if err != nil {
		return &BuildResult{Logs: logs}, fmt.Errorf("sandboxed builder failed: %w (%s)", err, stderr.String())
	}

	manifestRaw, err := os.ReadFile(filepath.Join(outputDir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("read manifest.json: %w", err)
	}
	var manifest BuildManifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		return nil, fmt.Errorf("parse manifest.json: %w", err)
	}

	chunksRaw, err := os.ReadFile(filepath.Join(outputDir, "search_chunks.json"))
	if err != nil {
		return nil, fmt.Errorf("read search_chunks.json: %w", err)
	}
	var chunks []SearchChunk
	if err := json.Unmarshal(chunksRaw, &chunks); err != nil {
		return nil, fmt.Errorf("parse search_chunks.json: %w", err)
	}

	sum := sha256.Sum256([]byte(manifest.FOUCScript))
	foucHash := base64.StdEncoding.EncodeToString(sum[:])

	return &BuildResult{
		Manifest: manifest,
		Chunks:   chunks,
		Logs:     logs,
		FOUCHash: foucHash,
	}, nil
}

func (r *Runner) Preview(ctx context.Context, markdown, path string) (*PreviewResult, error) {
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	payload, err := json.Marshal(map[string]string{
		"markdown": markdown,
		"path":     path,
	})
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(runCtx, r.binPath, "preview")
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=/nonexistent",
	}
	cmd.Stdin = bytes.NewReader(payload)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("builder preview failed: %w (%s)", err, stderr.String())
	}
	var res PreviewResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		return nil, fmt.Errorf("parse preview json: %w", err)
	}
	return &res, nil
}
