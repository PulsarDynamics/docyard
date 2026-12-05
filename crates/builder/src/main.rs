mod config;
mod highlight;
mod mdx;
mod openapi;
mod render;
mod search;

use clap::{Parser, Subcommand};
use serde::{Deserialize, Serialize};
use std::io::{self, Read};
use std::path::PathBuf;
use std::process;

#[derive(Parser)]
#[command(name = "docyard-builder", version = "0.1.0")]
struct Cli {
    #[command(subcommand)]
    command: Commands,
}

#[derive(Subcommand)]
enum Commands {
    /// Compile a docs directory into an immutable static site bundle
    Build {
        #[arg(long)]
        input: PathBuf,
        #[arg(long)]
        output: PathBuf,
        #[arg(long, default_value = "https://docs.example.com")]
        site_url: String,
        #[arg(long)]
        branding_json: Option<String>,
    },
    /// Compile a single MDX document from stdin JSON for Studio live preview
    Preview,
}

#[derive(Deserialize)]
struct PreviewRequest {
    markdown: String,
    #[serde(default)]
    path: String,
}

#[derive(Serialize)]
struct PreviewResponse {
    title: String,
    description: String,
    html: String,
    headings: Vec<mdx::HeadingItem>,
    warnings: Vec<String>,
}

fn main() {
    let cli = Cli::parse();
    match cli.command {
        Commands::Build {
            input,
            output,
            site_url,
            branding_json,
        } => match render::build_site(&input, &output, &site_url, branding_json.as_deref()) {
            Ok(manifest) => {
                println!(
                    "{}",
                    serde_json::to_string(&manifest).unwrap_or_else(|_| "{}".to_string())
                );
            }
            Err(err) => {
                eprintln!("Build failed: {err}");
                process::exit(1);
            }
        },
        Commands::Preview => {
            let mut buf = String::new();
            if let Err(e) = io::stdin().read_to_string(&mut buf) {
                eprintln!("Failed to read stdin: {e}");
                process::exit(1);
            }
            let req: PreviewRequest = match serde_json::from_str(&buf) {
                Ok(r) => r,
                Err(e) => {
                    eprintln!("Invalid preview JSON: {e}");
                    process::exit(1);
                }
            };
            let fallback = if req.path.trim().is_empty() {
                "Preview"
            } else {
                req.path.trim()
            };
            let compiled = mdx::compile_mdx(&req.markdown, fallback);
            let resp = PreviewResponse {
                title: compiled.title,
                description: compiled.description,
                html: compiled.html,
                headings: compiled.headings,
                warnings: compiled.warnings,
            };
            println!(
                "{}",
                serde_json::to_string(&resp).unwrap_or_else(|_| "{}".to_string())
            );
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::fs;

    #[test]
    fn compiles_mdx_components_and_sanitizes_xss() {
        let mdx_src = r#"---
title: Security Guide
description: Testing safe MDX
---

import Evil from 'fs'

# Security Guide

<Callout type="warning" title="Important">
Check **tokens** before deploying.
</Callout>

<Tabs>
  <Tab title="cURL">
    ```bash title="auth.sh"
    curl https://api.example.com
    ```
  </Tab>
  <Tab title="Go">
    ```go
    fmt.Println("hi")
    ```
  </Tab>
</Tabs>

<Accordion title="FAQ item">
    Hidden answer text searchable via find-in-page.
</Accordion>

<CardGroup cols="2">
  <Card title="Quickstart" href="quickstart/">
    Indented card description should render as prose, not a code block.
  </Card>
  <Card title="API Ref" href="api/">
    Second card body.
  </Card>
</CardGroup>

<script>alert('xss')</script>
<img src="x" onerror="alert(1)" />
<a href="javascript:alert(2)">bad link</a>
"#;
        let compiled = mdx::compile_mdx(mdx_src, "Fallback");
        assert_eq!(compiled.title, "Security Guide");
        assert!(compiled.html.contains("pd-callout-warning"));
        assert!(compiled.html.contains("pd-tabs"));
        assert!(compiled.html.contains("hidden=\"until-found\""));
        assert!(compiled.html.contains("<details class=\"pd-accordion\""));
        assert!(compiled.html.contains("pd-card-interactive"));
        assert!(!compiled.html.contains("data-lang=\"text\""), "4-space indented MDX body leaked into code block: {}", compiled.html);
        assert!(!compiled.html.contains("<script"));
        assert!(!compiled.html.contains("onerror"));
        assert!(!compiled.html.contains("javascript:"));
        assert!(!compiled.warnings.is_empty());
    }

    #[test]
    fn handles_circular_openapi_refs_and_builds_site() {
        let tmp = std::env::temp_dir().join(format!("pd_test_{}", process::id()));
        let in_dir = tmp.join("in");
        let out_dir = tmp.join("out");
        let _ = fs::remove_dir_all(&tmp);
        fs::create_dir_all(&in_dir).unwrap();

        fs::write(
            in_dir.join("docyard.json"),
            r#"{
              "name": "Test Docs",
              "navigation": [{"group": "Start", "pages": ["index"]}],
              "openapi": ["openapi.yaml"]
            }"#,
        )
        .unwrap();
        fs::write(
            in_dir.join("index.mdx"),
            "---\ntitle: Home\n---\n\nHello **world**!\n",
        )
        .unwrap();
        fs::write(
            in_dir.join("openapi.yaml"),
            r##"openapi: 3.0.3
info:
  title: Cycle API
  version: "1.0"
paths:
  /nodes:
    get:
      summary: List nodes
      tags: [Nodes]
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Node"
components:
  schemas:
    Node:
      type: object
      properties:
        id:
          type: string
        parent:
          $ref: "#/components/schemas/Node"
"##,
        )
        .unwrap();

        let manifest =
            render::build_site(&in_dir, &out_dir, "https://docs.test.dev", None).unwrap();
        assert_eq!(manifest.page_count, 2);
        assert_eq!(manifest.endpoint_count, 1);
        assert!(out_dir.join("index.html").is_file());
        assert!(out_dir.join("sitemap.xml").is_file());
        assert!(out_dir.join("llms.txt").is_file());
        assert!(out_dir.join("llms-full.txt").is_file());
        assert!(out_dir.join("search_chunks.json").is_file());
        assert!(out_dir.join("api-reference/get-nodes/index.html").is_file());

        let _ = fs::remove_dir_all(&tmp);
    }
}
