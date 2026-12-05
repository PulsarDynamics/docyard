use crate::config::{
    collect_all_nav_slugs, resolve_markdown_file, slug_to_url_path, DocsConfig,
};
use crate::mdx::{compile_mdx, extract_search_chunks, HeadingItem};
use crate::openapi::{group_endpoints_by_tag, parse_openapi_specs, OpenApiSpecSummary};
use crate::search::SearchChunk;
use html_escape::encode_text;
use serde::Serialize;
use std::collections::HashMap;
use std::fs;
use std::path::Path;
use walkdir::WalkDir;

pub const FOUC_INLINE_SCRIPT: &str =
    r#"try{document.querySelector('meta[name="color-scheme"]').content=localStorage.getItem("color-scheme")??"light dark"}catch(_){}"#;

#[derive(Debug, Clone)]
pub struct BuiltPage {
    pub slug: String,
    pub url_path: String,
    pub title: String,
    pub sidebar_title: String,
    pub description: String,
    pub badge: String,
    pub noindex: bool,
    pub html: String,
    pub raw_markdown: String,
    pub headings: Vec<HeadingItem>,
    pub method_badge: Option<String>,
}

#[derive(Debug, Serialize)]
pub struct BuildManifest {
    pub name: String,
    pub page_count: usize,
    pub endpoint_count: usize,
    pub warnings: Vec<String>,
    pub openapi_specs: Vec<OpenApiSpecSummary>,
    pub pages: Vec<ManifestPage>,
    pub fouc_script: String,
}

#[derive(Debug, Serialize)]
pub struct ManifestPage {
    pub slug: String,
    pub url_path: String,
    pub title: String,
    pub method: Option<String>,
}

#[derive(Debug, Serialize)]
struct NavGroupRender {
    title: String,
    items: Vec<NavItemRender>,
}

#[derive(Debug, Serialize)]
struct NavItemRender {
    title: String,
    url_path: String,
    badge: String,
    method: Option<String>,
}

pub fn build_site(
    input_dir: &Path,
    output_dir: &Path,
    site_url: &str,
    branding_json: Option<&str>,
) -> Result<BuildManifest, String> {
    if output_dir.exists() {
        fs::remove_dir_all(output_dir)
            .map_err(|e| format!("failed to clear output directory: {e}"))?;
    }
    fs::create_dir_all(output_dir.join("assets"))
        .map_err(|e| format!("failed to create assets dir: {e}"))?;

    let (cfg, mut warnings) = crate::config::load_config(input_dir, branding_json)?;
    let ordered_slugs = collect_all_nav_slugs(&cfg, input_dir);

    let mut pages_by_slug: HashMap<String, BuiltPage> = HashMap::new();
    let mut all_pages: Vec<BuiltPage> = Vec::new();
    let mut all_chunks: Vec<SearchChunk> = Vec::new();

    for slug in &ordered_slugs {
        let Some(file_path) = resolve_markdown_file(input_dir, slug) else {
            warnings.push(format!("Navigation references missing page: {slug}"));
            continue;
        };
        let raw = fs::read_to_string(&file_path)
            .map_err(|e| format!("failed to read {}: {e}", file_path.display()))?;
        let fallback = title_from_slug(slug);
        let compiled = compile_mdx(&raw, &fallback);
        warnings.extend(compiled.warnings.clone());

        let url_path = slug_to_url_path(slug);
        let sidebar_title = if !compiled.frontmatter.sidebar_title.trim().is_empty() {
            compiled.frontmatter.sidebar_title.trim().to_string()
        } else {
            compiled.title.clone()
        };

        let chunks = extract_search_chunks(&compiled, &url_path, "prose");
        all_chunks.extend(chunks);

        let built = BuiltPage {
            slug: slug.clone(),
            url_path,
            title: compiled.title,
            sidebar_title,
            description: compiled.description,
            badge: compiled.frontmatter.badge,
            noindex: compiled.frontmatter.noindex,
            html: compiled.html,
            raw_markdown: compiled.raw_markdown,
            headings: compiled.headings,
            method_badge: None,
        };
        pages_by_slug.insert(slug.clone(), built.clone());
        all_pages.push(built);
    }

    // Ensure a root index page exists even if user omitted index.mdx
    if !pages_by_slug.contains_key("index") {
        let first_summary = all_pages
            .iter()
            .map(|p| format!("- [{}]({})", p.title, p.url_path.trim_start_matches('/')))
            .collect::<Vec<_>>()
            .join("\n");
        let md = format!(
            "# {}\n\n{}\n\n## Pages\n\n{}",
            cfg.name,
            if cfg.description.is_empty() {
                "Welcome to the documentation."
            } else {
                &cfg.description
            },
            first_summary
        );
        let compiled = compile_mdx(&md, &cfg.name);
        let built = BuiltPage {
            slug: "index".to_string(),
            url_path: "/".to_string(),
            title: compiled.title,
            sidebar_title: "Overview".to_string(),
            description: cfg.description.clone(),
            badge: String::new(),
            noindex: false,
            html: compiled.html,
            raw_markdown: compiled.raw_markdown,
            headings: compiled.headings,
            method_badge: None,
        };
        pages_by_slug.insert("index".to_string(), built.clone());
        all_pages.insert(0, built);
    }

    // Parse OpenAPI specs
    let (openapi_specs, api_pages) = parse_openapi_specs(input_dir, &cfg.openapi, &mut warnings);
    for ap in &api_pages {
        all_chunks.extend(ap.search_chunks.clone());
        let built = BuiltPage {
            slug: ap.slug.clone(),
            url_path: ap.url_path.clone(),
            title: ap.title.clone(),
            sidebar_title: ap.title.clone(),
            description: ap.description.clone(),
            badge: String::new(),
            noindex: false,
            html: ap.html.clone(),
            raw_markdown: ap.raw_markdown.clone(),
            headings: ap.headings.clone(),
            method_badge: Some(ap.method.clone()),
        };
        pages_by_slug.insert(ap.slug.clone(), built.clone());
        all_pages.push(built);
    }

    // Build navigation tree
    let mut nav_groups: Vec<NavGroupRender> = Vec::new();
    let mut rendered_nav_slugs = std::collections::HashSet::new();
    for g in &cfg.navigation {
        let mut items = Vec::new();
        for p_slug in &g.pages {
            let norm = p_slug.trim_matches('/').to_string();
            let norm = if norm.is_empty() { "index".to_string() } else { norm };
            if let Some(bp) = pages_by_slug.get(&norm) {
                rendered_nav_slugs.insert(norm);
                items.push(NavItemRender {
                    title: bp.sidebar_title.clone(),
                    url_path: bp.url_path.clone(),
                    badge: bp.badge.clone(),
                    method: bp.method_badge.clone(),
                });
            }
        }
        if !items.is_empty() {
            nav_groups.push(NavGroupRender {
                title: g.group.clone(),
                items,
            });
        }
    }

    // Add ungrouped prose pages if any
    let mut ungrouped = Vec::new();
    for bp in &all_pages {
        if bp.method_badge.is_none() && !rendered_nav_slugs.contains(&bp.slug) && bp.slug != "index" {
            ungrouped.push(NavItemRender {
                title: bp.sidebar_title.clone(),
                url_path: bp.url_path.clone(),
                badge: bp.badge.clone(),
                method: None,
            });
        }
    }
    if !ungrouped.is_empty() {
        nav_groups.push(NavGroupRender {
            title: "Guides".to_string(),
            items: ungrouped,
        });
    }

    // Add OpenAPI grouped sections
    let grouped_api = group_endpoints_by_tag(&api_pages);
    for (tag, eps) in grouped_api {
        let items = eps
            .into_iter()
            .map(|ep| NavItemRender {
                title: ep.title.clone(),
                url_path: ep.url_path.clone(),
                badge: String::new(),
                method: Some(ep.method.clone()),
            })
            .collect();
        nav_groups.push(NavGroupRender {
            title: format!("API · {tag}"),
            items,
        });
    }

    // Flatten navigation order for Prev/Next links
    let flat_nav: Vec<&NavItemRender> = nav_groups.iter().flat_map(|g| g.items.iter()).collect();

    // Write static CSS & JS
    write_assets(output_dir, &cfg)?;

    // Copy safe media assets (images, fonts, icons excluding html/js/svg scripts)
    copy_safe_media(input_dir, output_dir)?;

    // Render every page to HTML and raw .md
    let mut llms_links = Vec::new();
    let mut llms_full = String::new();
    let mut manifest_pages = Vec::new();

    for page in &all_pages {
        let nav_idx = flat_nav.iter().position(|n| n.url_path == page.url_path);
        let prev = nav_idx.and_then(|i| if i > 0 { flat_nav.get(i - 1).copied() } else { None });
        let next = nav_idx.and_then(|i| flat_nav.get(i + 1).copied());

        let html_doc = render_page_html(&cfg, page, &nav_groups, prev, next, site_url);
        let out_file = url_path_to_output_file(output_dir, &page.url_path);
        if let Some(parent) = out_file.parent() {
            fs::create_dir_all(parent)
                .map_err(|e| format!("failed to create page dir: {e}"))?;
        }
        fs::write(&out_file, html_doc)
            .map_err(|e| format!("failed to write {}: {e}", out_file.display()))?;

        // Write clean .md mirror for AI agents
        let md_rel = if page.url_path == "/" {
            "index.md".to_string()
        } else {
            format!("{}.md", page.url_path.trim_matches('/'))
        };
        let md_out = output_dir.join(&md_rel);
        if let Some(parent) = md_out.parent() {
            let _ = fs::create_dir_all(parent);
        }
        let _ = fs::write(&md_out, format!("# {}\n\n{}\n", page.title, page.raw_markdown));

        llms_links.push(format!(
            "- [{}]({}{}){}",
            page.title,
            site_url.trim_end_matches('/'),
            page.url_path,
            if page.description.is_empty() {
                String::new()
            } else {
                format!(": {}", page.description)
            }
        ));
        llms_full.push_str(&format!(
            "---\nurl: {}\ntitle: {}\n---\n\n{}\n\n",
            page.url_path, page.title, page.raw_markdown
        ));

        manifest_pages.push(ManifestPage {
            slug: page.slug.clone(),
            url_path: page.url_path.clone(),
            title: page.title.clone(),
            method: page.method_badge.clone(),
        });
    }

    // Write redirects
    for rule in &cfg.redirects {
        let src_url = if rule.source.starts_with('/') {
            rule.source.clone()
        } else {
            format!("/{}", rule.source)
        };
        let dest = if rule.destination.starts_with("http://") || rule.destination.starts_with("https://") {
            rule.destination.clone()
        } else {
            let prefix = rel_prefix(&src_url);
            format!("{prefix}{}", rule.destination.trim_start_matches('/'))
        };
        let r_html = format!(
            "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta http-equiv=\"refresh\" content=\"0;url={0}\"><title>Redirecting…</title></head><body><p>Redirecting to <a href=\"{0}\">{0}</a></p></body></html>",
            encode_text(&dest)
        );
        let out_file = url_path_to_output_file(output_dir, &src_url);
        if let Some(parent) = out_file.parent() {
            let _ = fs::create_dir_all(parent);
        }
        let _ = fs::write(out_file, r_html);
    }

    // Write SEO files: sitemap.xml & robots.txt
    let sitemap = render_sitemap(&all_pages, site_url);
    fs::write(output_dir.join("sitemap.xml"), sitemap)
        .map_err(|e| format!("failed to write sitemap.xml: {e}"))?;
    let robots = format!(
        "User-agent: *\nAllow: /\nSitemap: {}/sitemap.xml\n",
        site_url.trim_end_matches('/')
    );
    fs::write(output_dir.join("robots.txt"), robots)
        .map_err(|e| format!("failed to write robots.txt: {e}"))?;

    // Write AI-agent files: llms.txt & llms-full.txt
    let llms_txt = format!(
        "# {}\n\n> {}\n\n## Documentation Pages\n\n{}\n",
        cfg.name,
        if cfg.description.is_empty() {
            "Developer documentation"
        } else {
            &cfg.description
        },
        llms_links.join("\n")
    );
    fs::write(output_dir.join("llms.txt"), llms_txt)
        .map_err(|e| format!("failed to write llms.txt: {e}"))?;
    fs::write(output_dir.join("llms-full.txt"), llms_full)
        .map_err(|e| format!("failed to write llms-full.txt: {e}"))?;

    // Write search chunks (PostgreSQL indexer) & compact offline search index
    let chunks_json = serde_json::to_string_pretty(&all_chunks)
        .map_err(|e| format!("failed to serialize search_chunks.json: {e}"))?;
    fs::write(output_dir.join("search_chunks.json"), chunks_json)
        .map_err(|e| format!("failed to write search_chunks.json: {e}"))?;
    fs::write(
        output_dir.join("search-index.json"),
        serde_json::to_string(&all_chunks).unwrap_or_else(|_| "[]".to_string()),
    )
    .map_err(|e| format!("failed to write search-index.json: {e}"))?;

    let manifest = BuildManifest {
        name: cfg.name.clone(),
        page_count: all_pages.len(),
        endpoint_count: api_pages.len(),
        warnings,
        openapi_specs,
        pages: manifest_pages,
        fouc_script: FOUC_INLINE_SCRIPT.to_string(),
    };
    let manifest_json = serde_json::to_string_pretty(&manifest)
        .map_err(|e| format!("failed to serialize manifest.json: {e}"))?;
    fs::write(output_dir.join("manifest.json"), manifest_json)
        .map_err(|e| format!("failed to write manifest.json: {e}"))?;

    Ok(manifest)
}

fn title_from_slug(slug: &str) -> String {
    if slug == "index" || slug.is_empty() {
        return "Overview".to_string();
    }
    let last = slug.rsplit('/').next().unwrap_or(slug);
    last.split(['-', '_'])
        .filter(|w| !w.is_empty())
        .map(|w| {
            let mut chars = w.chars();
            match chars.next() {
                Some(first) => first.to_uppercase().to_string() + chars.as_str(),
                None => String::new(),
            }
        })
        .collect::<Vec<_>>()
        .join(" ")
}

fn url_path_to_output_file(output_dir: &Path, url_path: &str) -> std::path::PathBuf {
    let trimmed = url_path.trim_matches('/');
    if trimmed.is_empty() {
        output_dir.join("index.html")
    } else {
        output_dir.join(trimmed).join("index.html")
    }
}

pub fn rel_prefix(url_path: &str) -> String {
    let trimmed = url_path.trim_matches('/');
    if trimmed.is_empty() {
        return String::new();
    }
    let depth = trimmed.split('/').count();
    "../".repeat(depth)
}

fn rel_href(from_url_path: &str, target_url_path: &str) -> String {
    if target_url_path.starts_with("http://") || target_url_path.starts_with("https://") {
        return target_url_path.to_string();
    }
    let prefix = rel_prefix(from_url_path);
    let target = target_url_path.trim_start_matches('/');
    if target.is_empty() {
        if prefix.is_empty() {
            "./".to_string()
        } else {
            prefix
        }
    } else {
        format!("{prefix}{target}")
    }
}

fn render_page_html(
    cfg: &DocsConfig,
    page: &BuiltPage,
    nav_groups: &[NavGroupRender],
    prev: Option<&NavItemRender>,
    next: Option<&NavItemRender>,
    site_url: &str,
) -> String {
    let prefix = rel_prefix(&page.url_path);
    let page_title = if page.url_path == "/" {
        cfg.name.clone()
    } else {
        format!("{} — {}", page.title, cfg.name)
    };
    let desc = if page.description.is_empty() {
        cfg.description.clone()
    } else {
        page.description.clone()
    };
    let canonical = format!("{}{}", site_url.trim_end_matches('/'), page.url_path);
    let robots_meta = if page.noindex {
        r#"<meta name="robots" content="noindex,nofollow">"#
    } else {
        ""
    };

    // Sidebar nav HTML
    let mut nav_html = String::new();
    for group in nav_groups {
        nav_html.push_str(&format!(
            "<div class=\"pd-nav-group\"><div class=\"pd-nav-group-title\">{}</div><ul class=\"pd-nav-list\">",
            encode_text(&group.title)
        ));
        for item in &group.items {
            let active = if item.url_path == page.url_path {
                " is-active\" aria-current=\"page"
            } else {
                ""
            };
            let href = rel_href(&page.url_path, &item.url_path);
            let method_html = item
                .method
                .as_ref()
                .map(|m| {
                    let ml = m.to_ascii_lowercase();
                    format!("<span class=\"pd-nav-method pd-method-{ml}\">{}</span>", encode_text(m))
                })
                .unwrap_or_default();
            let badge_html = if item.badge.is_empty() {
                String::new()
            } else {
                format!("<span class=\"pd-nav-badge\">{}</span>", encode_text(&item.badge))
            };
            nav_html.push_str(&format!(
                "<li><a class=\"pd-nav-link{active}\" href=\"{}\">{method_html}<span>{}</span>{badge_html}</a></li>",
                encode_text(&href),
                encode_text(&item.title)
            ));
        }
        nav_html.push_str("</ul></div>");
    }

    // Topbar links
    let mut topbar_html = String::new();
    for link in &cfg.topbar_links {
        let href = rel_href(&page.url_path, &link.href);
        topbar_html.push_str(&format!(
            "<a class=\"pd-top-link\" href=\"{}\">{}</a>",
            encode_text(&href),
            encode_text(&link.label)
        ));
    }
    let cta_html = cfg
        .topbar_cta
        .as_ref()
        .map(|cta| {
            let href = rel_href(&page.url_path, &cta.href);
            format!(
                "<a class=\"pd-top-cta\" href=\"{}\">{}</a>",
                encode_text(&href),
                encode_text(&cta.label)
            )
        })
        .unwrap_or_default();

    // Right TOC
    let toc_html = if page.headings.is_empty() {
        String::new()
    } else {
        let mut items = String::new();
        for h in &page.headings {
            let indent = if h.level == 3 { " pd-toc-sub" } else { "" };
            items.push_str(&format!(
                "<li><a class=\"pd-toc-link{indent}\" href=\"#{}\">{}</a></li>",
                encode_text(&h.id),
                encode_text(&h.text)
            ));
        }
        format!(
            "<aside class=\"pd-toc\" aria-label=\"On this page\"><div class=\"pd-toc-title\">On this page</div><ul>{items}</ul></aside>"
        )
    };

    // Prev / Next pager
    let prev_html = prev
        .map(|p| {
            let href = rel_href(&page.url_path, &p.url_path);
            format!(
                "<a class=\"pd-pager-card pd-pager-prev\" href=\"{}\"><span class=\"pd-pager-dir\">← Previous</span><span class=\"pd-pager-label\">{}</span></a>",
                encode_text(&href),
                encode_text(&p.title)
            )
        })
        .unwrap_or_else(|| "<div></div>".to_string());
    let next_html = next
        .map(|n| {
            let href = rel_href(&page.url_path, &n.url_path);
            format!(
                "<a class=\"pd-pager-card pd-pager-next\" href=\"{}\"><span class=\"pd-pager-dir\">Next →</span><span class=\"pd-pager-label\">{}</span></a>",
                encode_text(&href),
                encode_text(&n.title)
            )
        })
        .unwrap_or_else(|| "<div></div>".to_string());

    let home_href = rel_href(&page.url_path, "/");
    let logo_text = if cfg.logo.trim().is_empty() {
        cfg.name.clone()
    } else {
        cfg.logo.clone()
    };

    let json_ld = serde_json::json!({
        "@context": "https://schema.org",
        "@type": "TechArticle",
        "headline": page.title,
        "description": desc,
        "url": canonical,
    })
    .to_string();

    let footer_text = if cfg.footer.text.is_empty() {
        format!("Published with Docyard · {}", cfg.name)
    } else {
        cfg.footer.text.clone()
    };

    format!(
        r##"<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="color-scheme" content="light dark">
  <script>{FOUC_INLINE_SCRIPT}</script>
  <title>{page_title}</title>
  <meta name="description" content="{desc}">
  <meta name="pd-root" content="{prefix}">
  <meta name="pd-page" content="{url_path}">
  {robots_meta}
  <link rel="canonical" href="{canonical}">
  <meta property="og:type" content="article">
  <meta property="og:title" content="{page_title}">
  <meta property="og:description" content="{desc}">
  <meta property="og:url" content="{canonical}">
  <link rel="stylesheet" href="{prefix}assets/docs.css">
  <script type="application/ld+json">{json_ld}</script>
</head>
<body>
  <a class="pd-skip-link" href="#pd-main">Skip to content</a>

  <header class="pd-header">
    <div class="pd-header-inner">
      <div class="pd-brand-wrap">
        <button type="button" class="pd-mobile-menu-btn" id="pd-mobile-menu-btn" aria-label="Open navigation" aria-expanded="false" aria-controls="pd-sidebar">
          <span aria-hidden="true">☰</span>
        </button>
        <a class="pd-brand" href="{home_href}">
          <span class="pd-brand-mark" aria-hidden="true">{brand_initial}</span>
          <span class="pd-brand-name">{logo_text}</span>
        </a>
      </div>

      <div class="pd-header-actions">
        <button type="button" class="pd-search-trigger" id="pd-search-trigger" aria-label="Search documentation">
          <span class="pd-search-trigger-text">Search docs…</span>
          <kbd class="pd-kbd">⌘K</kbd>
        </button>
        <nav class="pd-top-links" aria-label="Top navigation">{topbar_html}{cta_html}</nav>
        <button type="button" class="pd-theme-toggle" id="pd-theme-toggle" aria-label="Toggle color theme" title="Toggle color theme">
          <span class="pd-theme-icon-light" aria-hidden="true">☀</span>
          <span class="pd-theme-icon-dark" aria-hidden="true">☾</span>
          <span class="pd-sr-only pd-theme-label-to-dark">Switch to dark theme</span>
          <span class="pd-sr-only pd-theme-label-to-light">Switch to light theme</span>
        </button>
      </div>
    </div>
  </header>

  <div class="pd-shell">
    <aside class="pd-sidebar" id="pd-sidebar" aria-label="Documentation navigation">
      <div class="pd-sidebar-scroll">{nav_html}</div>
    </aside>

    <main class="pd-main" id="pd-main" tabindex="-1">
      <article class="pd-article">
        <header class="pd-article-header">
          <h1 class="pd-article-title">{title}</h1>
          {desc_html}
        </header>
        <div class="pd-prose">
          {body_html}
        </div>
        <section class="pd-feedback" aria-label="Page feedback">
          <span class="pd-feedback-prompt">Was this page helpful?</span>
          <div class="pd-feedback-actions">
            <button type="button" class="pd-feedback-btn" data-vote="1">Yes</button>
            <button type="button" class="pd-feedback-btn" data-vote="-1">No</button>
          </div>
          <span class="pd-feedback-thanks" id="pd-feedback-thanks" hidden>Thanks for your feedback.</span>
        </section>
        <nav class="pd-pager" aria-label="Page pagination">
          {prev_html}
          {next_html}
        </nav>
        <footer class="pd-footer">
          <span>{footer_text}</span>
          <a href="{prefix}llms.txt">llms.txt</a>
        </footer>
      </article>
      {toc_html}
    </main>
  </div>

  <dialog id="pd-search-dialog" class="pd-search-dialog" closedby="any" aria-labelledby="pd-search-title">
    <div class="pd-search-box">
      <div class="pd-search-head">
        <h2 id="pd-search-title" class="pd-sr-only">Search documentation</h2>
        <input id="pd-search-input" class="pd-search-input" type="text" inputmode="search" placeholder="Search guides, components, and API endpoints…" autocomplete="off" autofocus>
        <form method="dialog">
          <button class="pd-search-close" value="close" aria-label="Close search">Esc</button>
        </form>
      </div>
      <div id="pd-search-results" class="pd-search-results" role="region" aria-live="polite">
        <div class="pd-search-empty">Type to search documentation…</div>
      </div>
    </div>
  </dialog>

  <script src="{prefix}assets/docs.js" defer></script>
</body>
</html>
"##,
        FOUC_INLINE_SCRIPT = FOUC_INLINE_SCRIPT,
        page_title = encode_text(&page_title),
        desc = encode_text(&desc),
        prefix = encode_text(&prefix),
        url_path = encode_text(&page.url_path),
        robots_meta = robots_meta,
        canonical = encode_text(&canonical),
        json_ld = json_ld,
        home_href = encode_text(&home_href),
        brand_initial = encode_text(&cfg.name.chars().next().unwrap_or('P').to_string()),
        logo_text = encode_text(&logo_text),
        topbar_html = topbar_html,
        cta_html = cta_html,
        nav_html = nav_html,
        title = encode_text(&page.title),
        desc_html = if page.description.is_empty() {
            String::new()
        } else {
            format!("<p class=\"pd-article-desc\">{}</p>", encode_text(&page.description))
        },
        body_html = page.html,
        prev_html = prev_html,
        next_html = next_html,
        footer_text = encode_text(&footer_text),
        toc_html = toc_html,
    )
}

fn render_sitemap(pages: &[BuiltPage], site_url: &str) -> String {
    let base = site_url.trim_end_matches('/');
    let mut urls = String::new();
    for p in pages {
        if p.noindex {
            continue;
        }
        urls.push_str(&format!(
            "  <url><loc>{}{}</loc></url>\n",
            encode_text(base),
            encode_text(&p.url_path)
        ));
    }
    format!(
        "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<urlset xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\">\n{urls}</urlset>\n"
    )
}

fn copy_safe_media(input_dir: &Path, output_dir: &Path) -> Result<(), String> {
    let allowed_exts = ["png", "jpg", "jpeg", "webp", "gif", "ico", "woff2"];
    for entry in WalkDir::new(input_dir)
        .follow_links(false)
        .into_iter()
        .filter_map(Result::ok)
    {
        if !entry.file_type().is_file() {
            continue;
        }
        let path = entry.path();
        if path.components().any(|c| c.as_os_str() == ".git" || c.as_os_str() == "node_modules") {
            continue;
        }
        let Some(ext) = path.extension().and_then(|e| e.to_str()) else {
            continue;
        };
        if allowed_exts.iter().any(|a| a.eq_ignore_ascii_case(ext)) {
            if let Ok(rel) = path.strip_prefix(input_dir) {
                let target = output_dir.join(rel);
                if let Some(parent) = target.parent() {
                    let _ = fs::create_dir_all(parent);
                }
                let _ = fs::copy(path, target);
            }
        }
    }
    Ok(())
}

fn write_assets(output_dir: &Path, cfg: &DocsConfig) -> Result<(), String> {
    let css = format!(
        r#":root {{
  color-scheme: light dark;
  --pd-primary: {primary};
  --pd-accent: {accent};
  --pd-font-sans: {font_sans};
  --pd-font-mono: {font_mono};

  --pd-bg: light-dark(#FAF9F6, #0C0F12);
  --pd-surface: light-dark(#FFFFFF, #13181E);
  --pd-surface-2: light-dark(#F3F1EC, #1A2129);
  --pd-text: light-dark(#14171A, #EEF2F6);
  --pd-muted: light-dark(#56606B, #9AA6B2);
  --pd-border: light-dark(#E2DFD7, #26303B);
  --pd-code-bg: light-dark(#161B22, #090C10);
  --pd-code-fg: #E6EDF3;
  --pd-header-bg: light-dark(rgba(250, 249, 246, 0.9), rgba(12, 15, 18, 0.9));
  --pd-shadow: light-dark(0 12px 32px rgba(20, 23, 26, 0.08), 0 16px 40px rgba(0, 0, 0, 0.45));
}}
:root:has(> head > meta[name="color-scheme"][content="dark"]) {{
  color-scheme: dark;
}}
:root:has(> head > meta[name="color-scheme"][content="light"]) {{
  color-scheme: light;
}}

*, *::before, *::after {{ box-sizing: border-box; }}
html {{ scroll-behavior: smooth; scroll-padding-top: 4.5rem; }}
body {{
  margin: 0;
  font-family: var(--pd-font-sans);
  background: var(--pd-bg);
  color: var(--pd-text);
  line-height: 1.65;
  -webkit-font-smoothing: antialiased;
}}

.pd-sr-only {{
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}}
.pd-skip-link {{
  position: fixed;
  top: -100px;
  left: 1rem;
  z-index: 100;
  background: var(--pd-primary);
  color: #fff;
  padding: 0.5rem 0.9rem;
  border-radius: 6px;
  text-decoration: none;
  font-weight: 600;
}}
.pd-skip-link:focus {{ top: 0.75rem; }}

/* Theme toggle accessible labels & icons without JS class reliance */
.pd-theme-icon-light {{ display: none; }}
.pd-theme-label-to-light {{ display: none; }}
@media (prefers-color-scheme: dark) {{
  :root:not(:has(> head > meta[name="color-scheme"][content="light"])) .pd-theme-icon-dark {{ display: none; }}
  :root:not(:has(> head > meta[name="color-scheme"][content="light"])) .pd-theme-icon-light {{ display: inline; }}
  :root:not(:has(> head > meta[name="color-scheme"][content="light"])) .pd-theme-label-to-dark {{ display: none; }}
  :root:not(:has(> head > meta[name="color-scheme"][content="light"])) .pd-theme-label-to-light {{ display: inline; }}
}}
:root:has(> head > meta[name="color-scheme"][content="dark"]) .pd-theme-icon-dark {{ display: none; }}
:root:has(> head > meta[name="color-scheme"][content="dark"]) .pd-theme-icon-light {{ display: inline; }}
:root:has(> head > meta[name="color-scheme"][content="dark"]) .pd-theme-label-to-dark {{ display: none; }}
:root:has(> head > meta[name="color-scheme"][content="dark"]) .pd-theme-label-to-light {{ display: inline; }}

.pd-header {{
  position: sticky;
  top: 0;
  z-index: 30;
  backdrop-filter: blur(12px);
  background: var(--pd-header-bg);
  border-bottom: 1px solid var(--pd-border);
}}
.pd-header-inner {{
  max-width: 1440px;
  margin: 0 auto;
  height: 3.75rem;
  padding: 0 1.25rem;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
}}
.pd-brand-wrap {{ display: flex; align-items: center; gap: 0.75rem; }}
.pd-mobile-menu-btn {{
  display: none;
  background: var(--pd-surface);
  border: 1px solid var(--pd-border);
  color: var(--pd-text);
  border-radius: 8px;
  width: 2.2rem;
  height: 2.2rem;
  cursor: pointer;
}}
.pd-brand {{
  display: inline-flex;
  align-items: center;
  gap: 0.6rem;
  text-decoration: none;
  color: var(--pd-text);
  font-weight: 700;
  letter-spacing: -0.02em;
}}
.pd-brand-mark {{
  width: 1.85rem;
  height: 1.85rem;
  border-radius: 8px;
  background: var(--pd-primary);
  color: #fff;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 0.9rem;
}}
.pd-header-actions {{ display: flex; align-items: center; gap: 0.75rem; }}
.pd-search-trigger {{
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  gap: 2.5rem;
  padding: 0.42rem 0.75rem;
  border-radius: 8px;
  border: 1px solid var(--pd-border);
  background: var(--pd-surface);
  color: var(--pd-muted);
  cursor: pointer;
  font-size: 0.85rem;
}}
.pd-search-trigger:hover {{ border-color: var(--pd-primary); color: var(--pd-text); }}
.pd-kbd {{
  font-family: var(--pd-font-mono);
  font-size: 0.72rem;
  padding: 0.1rem 0.35rem;
  border-radius: 5px;
  background: var(--pd-surface-2);
  border: 1px solid var(--pd-border);
}}
.pd-top-links {{ display: flex; align-items: center; gap: 1rem; }}
.pd-top-link {{ text-decoration: none; color: var(--pd-muted); font-size: 0.88rem; font-weight: 500; }}
.pd-top-link:hover {{ color: var(--pd-text); }}
.pd-top-cta {{
  text-decoration: none;
  background: var(--pd-primary);
  color: #fff;
  font-size: 0.84rem;
  font-weight: 600;
  padding: 0.42rem 0.85rem;
  border-radius: 8px;
}}
.pd-theme-toggle {{
  width: 2.2rem;
  height: 2.2rem;
  border-radius: 8px;
  border: 1px solid var(--pd-border);
  background: var(--pd-surface);
  color: var(--pd-text);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}}

.pd-shell {{
  max-width: 1440px;
  margin: 0 auto;
  display: grid;
  grid-template-columns: 270px minmax(0, 1fr);
}}
.pd-sidebar {{
  border-right: 1px solid var(--pd-border);
  position: sticky;
  top: 3.75rem;
  height: calc(100vh - 3.75rem);
  overflow-y: auto;
  padding: 1.5rem 1rem 2rem;
}}
.pd-nav-group {{ margin-bottom: 1.4rem; }}
.pd-nav-group-title {{
  font-size: 0.72rem;
  text-transform: uppercase;
  letter-spacing: 0.08em;
  font-weight: 700;
  color: var(--pd-muted);
  padding: 0 0.65rem 0.45rem;
}}
.pd-nav-list {{ list-style: none; margin: 0; padding: 0; display: grid; gap: 2px; }}
.pd-nav-link {{
  display: flex;
  align-items: center;
  gap: 0.45rem;
  padding: 0.42rem 0.65rem;
  border-radius: 7px;
  text-decoration: none;
  color: var(--pd-muted);
  font-size: 0.88rem;
  font-weight: 500;
}}
.pd-nav-link:hover {{ background: var(--pd-surface-2); color: var(--pd-text); }}
.pd-nav-link.is-active {{
  background: color-mix(in srgb, var(--pd-primary) 13%, transparent);
  color: var(--pd-primary);
  font-weight: 600;
}}
.pd-nav-badge {{
  margin-left: auto;
  font-size: 0.68rem;
  padding: 0.1rem 0.4rem;
  border-radius: 999px;
  background: var(--pd-surface-2);
  border: 1px solid var(--pd-border);
}}
.pd-nav-method {{
  font-family: var(--pd-font-mono);
  font-size: 0.65rem;
  font-weight: 700;
  padding: 0.08rem 0.35rem;
  border-radius: 4px;
}}

.pd-main {{
  display: grid;
  grid-template-columns: minmax(0, 1fr) 230px;
  gap: 2.5rem;
  padding: 2.25rem 2.5rem 4rem;
  min-width: 0;
}}
.pd-article {{ max-width: 780px; min-width: 0; }}
.pd-article-header {{
  margin-bottom: 2rem;
  padding-bottom: 1.25rem;
  border-bottom: 1px solid var(--pd-border);
}}
.pd-article-title {{
  margin: 0 0 0.5rem;
  font-size: clamp(1.85rem, 3vw, 2.35rem);
  line-height: 1.18;
  letter-spacing: -0.025em;
}}
.pd-article-desc {{
  margin: 0;
  color: var(--pd-muted);
  font-size: 1.05rem;
}}

.pd-prose h2 {{
  margin: 2.25rem 0 0.75rem;
  font-size: 1.4rem;
  letter-spacing: -0.02em;
}}
.pd-prose h3 {{ margin: 1.65rem 0 0.5rem; font-size: 1.12rem; }}
.pd-prose p {{ margin: 0 0 1rem; }}
.pd-prose a {{ color: var(--pd-primary); text-underline-offset: 3px; }}
.pd-heading-anchor {{
  opacity: 0;
  text-decoration: none;
  color: var(--pd-muted);
  margin-left: 0.35rem;
  font-weight: 400;
}}
h2:hover .pd-heading-anchor, h3:hover .pd-heading-anchor {{ opacity: 1; }}
.pd-prose code:not(.language-text):not([class*="language-"]) {{
  font-family: var(--pd-font-mono);
  font-size: 0.86em;
  background: var(--pd-surface-2);
  border: 1px solid var(--pd-border);
  padding: 0.12rem 0.36rem;
  border-radius: 5px;
}}
.pd-prose table {{
  width: 100%;
  border-collapse: collapse;
  margin: 1.25rem 0;
  font-size: 0.9rem;
}}
.pd-prose th, .pd-prose td {{
  border: 1px solid var(--pd-border);
  padding: 0.55rem 0.75rem;
  text-align: left;
}}
.pd-prose th {{ background: var(--pd-surface-2); font-weight: 600; }}
.pd-prose blockquote {{
  margin: 1.25rem 0;
  padding: 0.25rem 1rem;
  border-left: 3px solid var(--pd-primary);
  color: var(--pd-muted);
}}

/* Code Blocks */
.pd-code-block {{
  margin: 1.25rem 0;
  border-radius: 10px;
  overflow: hidden;
  border: 1px solid light-dark(#242B35, #26303B);
  background: var(--pd-code-bg);
  color: var(--pd-code-fg);
}}
.pd-code-head {{
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0.5rem 0.9rem;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  font-size: 0.78rem;
  font-family: var(--pd-font-mono);
  color: #9AA6B2;
}}
.pd-copy-btn {{
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.14);
  color: #E6EDF3;
  border-radius: 6px;
  padding: 0.18rem 0.55rem;
  font-size: 0.74rem;
  cursor: pointer;
}}
.pd-copy-btn:hover {{ background: rgba(255, 255, 255, 0.16); }}
.pd-pre {{
  margin: 0;
  padding: 0.85rem 0;
  overflow-x: auto;
  font-family: var(--pd-font-mono);
  font-size: 0.84rem;
  line-height: 1.55;
}}
.pd-line {{ display: flex; padding: 0 0.9rem; min-width: max-content; }}
.pd-line-hl {{ background: rgba(56, 189, 248, 0.14); border-left: 2px solid #38BDF8; }}
.pd-ln {{
  user-select: none;
  width: 2.2rem;
  flex-shrink: 0;
  color: #6B7785;
  text-align: right;
  padding-right: 0.9rem;
}}
.tok-com {{ color: #8B949E; font-style: italic; }}
.tok-str {{ color: #A5D6FF; }}
.tok-key {{ color: #7EE787; }}
.tok-num {{ color: #79C0FF; }}
.tok-kw {{ color: #FF7B72; }}
.tok-typ {{ color: #FFA657; }}
.tok-fn {{ color: #D2A8FF; }}

/* Callouts */
.pd-callout {{
  margin: 1.25rem 0;
  padding: 0.9rem 1.05rem;
  border-radius: 10px;
  border: 1px solid var(--pd-border);
  border-left: 4px solid var(--pd-primary);
  background: var(--pd-surface);
}}
.pd-callout-tip {{ border-left-color: #10B981; }}
.pd-callout-info {{ border-left-color: #0284C7; }}
.pd-callout-warning {{ border-left-color: #D97706; }}
.pd-callout-danger {{ border-left-color: #DC2626; }}
.pd-callout-title {{ font-weight: 700; font-size: 0.9rem; margin-bottom: 0.3rem; }}
.pd-callout-body > :last-child {{ margin-bottom: 0; }}

/* Tabs with hidden="until-found" on panels; borders & padding on inner wrapper */
.pd-tabs {{
  margin: 1.25rem 0;
  border: 1px solid var(--pd-border);
  border-radius: 10px;
  background: var(--pd-surface);
  overflow: hidden;
}}
.pd-tablist {{
  display: flex;
  flex-wrap: wrap;
  gap: 0.25rem;
  padding: 0.4rem 0.6rem 0;
  border-bottom: 1px solid var(--pd-border);
  background: var(--pd-surface-2);
}}
.pd-tab-btn {{
  background: transparent;
  border: none;
  border-bottom: 2px solid transparent;
  padding: 0.5rem 0.8rem;
  cursor: pointer;
  color: var(--pd-muted);
  font-weight: 600;
  font-size: 0.85rem;
}}
.pd-tab-btn.is-active {{ color: var(--pd-primary); border-bottom-color: var(--pd-primary); }}
.pd-tab-inner {{ padding: 1rem; }}
.pd-tab-inner.pd-tab-code {{ padding: 0; }}
.pd-tab-inner.pd-tab-code .pd-code-block {{ margin: 0; border: none; border-radius: 0; }}

/* Native Accordion (<details>/<summary>) per modern-web-guidance */
.pd-accordion-group {{ display: grid; gap: 0.55rem; margin: 1.25rem 0; }}
.pd-accordion {{
  border: 1px solid var(--pd-border);
  border-radius: 10px;
  background: var(--pd-surface);
  margin: 0.6rem 0;
  overflow: hidden;
}}
.pd-accordion-summary {{
  list-style: none;
  display: flex;
  align-items: center;
  gap: 0.55rem;
  padding: 0.85rem 1rem;
  font-weight: 600;
  cursor: pointer;
}}
.pd-accordion-summary::-webkit-details-marker {{ display: none; }}
.pd-accordion-summary::before {{
  content: "";
  inline-size: 0.55rem;
  block-size: 0.55rem;
  flex-shrink: 0;
  border-right: 2px solid currentColor;
  border-bottom: 2px solid currentColor;
  transform: rotate(-45deg);
}}
.pd-accordion[open] > .pd-accordion-summary::before {{
  transform: rotate(45deg);
}}
@media (prefers-reduced-motion: no-preference) {{
  .pd-accordion-summary::before {{ transition: transform 0.2s ease; }}
  .pd-accordion::details-content {{
    interpolate-size: allow-keywords;
    overflow: clip;
    contain: layout;
    transition: block-size 0.25s ease, content-visibility 0.25s ease allow-discrete;
  }}
  .pd-accordion:not([open])::details-content {{ block-size: 0; }}
}}
.pd-accordion-body {{ padding: 0 1rem 0.9rem; border-top: 1px solid var(--pd-border); }}
.pd-accordion-body > :first-child {{ margin-top: 0.75rem; }}

/* Steps & Cards */
.pd-steps {{ display: grid; gap: 1rem; margin: 1.5rem 0; }}
.pd-step {{ display: grid; grid-template-columns: 2rem minmax(0, 1fr); gap: 0.9rem; }}
.pd-step-num {{
  width: 2rem;
  height: 2rem;
  border-radius: 999px;
  background: var(--pd-primary);
  color: #fff;
  font-weight: 700;
  font-size: 0.85rem;
  display: flex;
  align-items: center;
  justify-content: center;
}}
.pd-step-title {{ font-weight: 700; margin-bottom: 0.35rem; }}
.pd-card-group {{
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.9rem;
  margin: 1.25rem 0;
}}
.pd-card-group[data-cols="3"] {{ grid-template-columns: repeat(3, minmax(0, 1fr)); }}
.pd-card {{
  display: block;
  padding: 1rem;
  border-radius: 10px;
  border: 1px solid var(--pd-border);
  background: var(--pd-surface);
  text-decoration: none;
  color: inherit;
}}
.pd-card-interactive {{ position: relative; }}
.pd-card-interactive:hover {{ border-color: var(--pd-primary); box-shadow: var(--pd-shadow); }}
.pd-card-link {{ font-weight: 700; color: var(--pd-text); text-decoration: none; }}
.pd-card-link::after {{ content: ""; position: absolute; inset: 0; }}
.pd-card-head {{ display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; margin-bottom: 0.35rem; }}
.pd-card-title {{ font-weight: 700; }}
.pd-card-badge {{
  font-size: 0.7rem;
  padding: 0.1rem 0.45rem;
  border-radius: 999px;
  background: var(--pd-surface-2);
  border: 1px solid var(--pd-border);
}}
.pd-card-body {{ color: var(--pd-muted); font-size: 0.9rem; }}
.pd-card-body > :last-child {{ margin-bottom: 0; }}

/* OpenAPI Badges */
.pd-api-header {{
  display: flex;
  align-items: center;
  gap: 0.7rem;
  padding: 0.75rem 1rem;
  border-radius: 10px;
  border: 1px solid var(--pd-border);
  background: var(--pd-surface);
  margin-bottom: 1.25rem;
}}
.pd-method-badge {{
  font-family: var(--pd-font-mono);
  font-weight: 700;
  font-size: 0.78rem;
  padding: 0.2rem 0.55rem;
  border-radius: 6px;
}}
.pd-method-get {{ background: rgba(16, 185, 129, 0.15); color: #059669; }}
.pd-method-post {{ background: rgba(14, 165, 233, 0.15); color: #0284C7; }}
.pd-method-put, .pd-method-patch {{ background: rgba(217, 119, 6, 0.15); color: #D97706; }}
.pd-method-delete {{ background: rgba(220, 38, 38, 0.15); color: #DC2626; }}
.pd-api-path {{ font-family: var(--pd-font-mono); font-size: 0.95rem; font-weight: 600; }}

/* TOC */
.pd-toc {{
  position: sticky;
  top: 5.25rem;
  align-self: start;
  font-size: 0.82rem;
}}
.pd-toc-title {{ font-weight: 700; margin-bottom: 0.5rem; color: var(--pd-text); }}
.pd-toc ul {{ list-style: none; margin: 0; padding: 0; border-left: 1px solid var(--pd-border); }}
.pd-toc-link {{
  display: block;
  padding: 0.25rem 0 0.25rem 0.75rem;
  text-decoration: none;
  color: var(--pd-muted);
}}
.pd-toc-link:hover {{ color: var(--pd-primary); }}
.pd-toc-sub {{ padding-left: 1.35rem; }}

/* Feedback & Pager */
.pd-feedback {{
  margin-top: 2.5rem;
  padding: 1rem 1.2rem;
  border-radius: 10px;
  border: 1px solid var(--pd-border);
  background: var(--pd-surface);
  display: flex;
  align-items: center;
  gap: 0.9rem;
  flex-wrap: wrap;
}}
.pd-feedback-prompt {{ font-weight: 600; font-size: 0.9rem; }}
.pd-feedback-actions {{ display: flex; gap: 0.45rem; }}
.pd-feedback-btn {{
  padding: 0.3rem 0.8rem;
  border-radius: 7px;
  border: 1px solid var(--pd-border);
  background: var(--pd-surface-2);
  color: var(--pd-text);
  cursor: pointer;
  font-weight: 600;
}}
.pd-feedback-btn:hover {{ border-color: var(--pd-primary); }}
.pd-feedback-thanks {{ color: var(--pd-primary); font-size: 0.88rem; font-weight: 600; }}
.pd-pager {{
  margin-top: 1.5rem;
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 1rem;
}}
.pd-pager-card {{
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
  padding: 0.95rem 1.1rem;
  border-radius: 10px;
  border: 1px solid var(--pd-border);
  background: var(--pd-surface);
  text-decoration: none;
  color: var(--pd-text);
}}
.pd-pager-card:hover {{ border-color: var(--pd-primary); }}
.pd-pager-next {{ text-align: right; }}
.pd-pager-dir {{ font-size: 0.76rem; color: var(--pd-muted); }}
.pd-pager-label {{ font-weight: 600; }}
.pd-footer {{
  margin-top: 2.5rem;
  padding-top: 1.25rem;
  border-top: 1px solid var(--pd-border);
  display: flex;
  justify-content: space-between;
  color: var(--pd-muted);
  font-size: 0.82rem;
}}

/* Native Search <dialog> per modern-web-guidance */
dialog.pd-search-dialog {{
  margin: 8vh auto auto;
  padding: 0;
  width: min(640px, 92vw);
  border: 1px solid var(--pd-border);
  border-radius: 14px;
  background: var(--pd-surface);
  color: var(--pd-text);
  box-shadow: var(--pd-shadow);
}}
dialog.pd-search-dialog:modal {{ overscroll-behavior: contain; }}
dialog.pd-search-dialog::backdrop {{
  background: rgba(10, 14, 18, 0.55);
  backdrop-filter: blur(4px);
  overflow: hidden;
  overscroll-behavior: contain;
}}
.pd-search-head {{
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.8rem 1rem;
  border-bottom: 1px solid var(--pd-border);
}}
.pd-search-input {{
  flex: 1;
  border: none;
  background: transparent;
  color: var(--pd-text);
  font-size: 1rem;
  outline: none;
}}
.pd-search-close {{
  border: 1px solid var(--pd-border);
  background: var(--pd-surface-2);
  color: var(--pd-muted);
  border-radius: 6px;
  padding: 0.2rem 0.5rem;
  font-size: 0.75rem;
  cursor: pointer;
}}
.pd-search-results {{ max-height: 55vh; overflow-y: auto; padding: 0.5rem; }}
.pd-search-empty {{ padding: 1.5rem; text-align: center; color: var(--pd-muted); font-size: 0.9rem; }}
.pd-search-hit {{
  display: block;
  padding: 0.7rem 0.85rem;
  border-radius: 8px;
  text-decoration: none;
  color: inherit;
}}
.pd-search-hit:hover {{ background: var(--pd-surface-2); }}
.pd-search-hit-title {{ font-weight: 600; font-size: 0.94rem; }}
.pd-search-hit-path {{ font-size: 0.76rem; color: var(--pd-primary); }}
.pd-search-hit-snip {{ font-size: 0.83rem; color: var(--pd-muted); margin-top: 0.2rem; }}

@media (max-width: 1100px) {{
  .pd-main {{ grid-template-columns: minmax(0, 1fr); padding: 1.75rem 1.5rem 3rem; }}
  .pd-toc {{ display: none; }}
}}
@media (max-width: 820px) {{
  .pd-shell {{ grid-template-columns: minmax(0, 1fr); }}
  .pd-mobile-menu-btn {{ display: inline-flex; align-items: center; justify-content: center; }}
  .pd-sidebar {{
    display: none;
    position: fixed;
    left: 0;
    right: 0;
    top: 3.75rem;
    z-index: 25;
    background: var(--pd-bg);
    height: calc(100vh - 3.75rem);
  }}
  .pd-sidebar.is-open {{ display: block; }}
  .pd-top-links {{ display: none; }}
  .pd-card-group, .pd-card-group[data-cols="3"] {{ grid-template-columns: 1fr; }}
}}
"#,
        primary = cfg.theme.primary,
        accent = cfg.theme.accent,
        font_sans = cfg.theme.font_sans,
        font_mono = cfg.theme.font_mono,
    );

    fs::write(output_dir.join("assets").join("docs.css"), css)
        .map_err(|e| format!("failed to write docs.css: {e}"))?;

    let js = r#"(() => {
  const rootMeta = document.querySelector('meta[name="pd-root"]')?.content ?? '';
  const pagePath = document.querySelector('meta[name="pd-page"]')?.content ?? '/';

  // 1. Two-state persistent color-scheme toggle per modern-web-guidance dark-mode-toggle
  const colorMeta = document.querySelector('meta[name="color-scheme"]');
  const themeBtn = document.getElementById('pd-theme-toggle');
  const osDarkQuery = window.matchMedia('(prefers-color-scheme: dark)');

  function currentRenderedScheme() {
    const c = colorMeta?.content;
    if (c === 'dark' || c === 'light') return c;
    return osDarkQuery.matches ? 'dark' : 'light';
  }
  function applyStoredScheme(val) {
    if (!colorMeta) return;
    colorMeta.content = val ?? 'light dark';
  }
  themeBtn?.addEventListener('click', () => {
    const target = currentRenderedScheme() === 'dark' ? 'light' : 'dark';
    const sys = osDarkQuery.matches ? 'dark' : 'light';
    try {
      if (target === sys) {
        localStorage.removeItem('color-scheme');
        applyStoredScheme(null);
      } else {
        localStorage.setItem('color-scheme', target);
        applyStoredScheme(target);
      }
    } catch (_) {
      applyStoredScheme(target);
    }
  });
  window.addEventListener('storage', (e) => {
    if (e.key === 'color-scheme') applyStoredScheme(e.newValue);
  });

  // 2. Mobile drawer toggle
  const menuBtn = document.getElementById('pd-mobile-menu-btn');
  const sidebar = document.getElementById('pd-sidebar');
  menuBtn?.addEventListener('click', () => {
    const open = sidebar?.classList.toggle('is-open');
    menuBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
  });

  // 3. Copy code buttons
  document.addEventListener('click', async (e) => {
    const btn = e.target.closest('.pd-copy-btn');
    if (!btn) return;
    const text = btn.getAttribute('data-copy') ?? '';
    try {
      await navigator.clipboard.writeText(text);
      const orig = btn.textContent;
      btn.textContent = 'Copied';
      setTimeout(() => { btn.textContent = orig; }, 1600);
      sendAnalytics('code_copy', {});
    } catch (_) {}
  });

  // 4. Tabs with hidden="until-found" & beforematch listener per search-hidden-content
  function activateTab(group, panelId) {
    group.querySelectorAll('.pd-tab-btn').forEach((b) => {
      const match = b.getAttribute('data-tab-id') === panelId;
      b.classList.toggle('is-active', match);
      b.setAttribute('aria-selected', match ? 'true' : 'false');
    });
    group.querySelectorAll('.pd-tab-panel').forEach((p) => {
      if (p.id === panelId) {
        p.removeAttribute('hidden');
      } else {
        p.setAttribute('hidden', 'until-found');
      }
    });
  }
  document.addEventListener('click', (e) => {
    const btn = e.target.closest('.pd-tab-btn');
    if (!btn) return;
    const group = btn.closest('[data-pd-tabs]');
    const panelId = btn.getAttribute('data-tab-id');
    if (group && panelId) activateTab(group, panelId);
  });
  document.addEventListener('beforematch', (e) => {
    const panel = e.target.closest('.pd-tab-panel');
    const group = panel?.closest('[data-pd-tabs]');
    if (group && panel?.id) activateTab(group, panel.id);
  });

  // 5. Native Search <dialog> per modern-web-guidance dialog
  const searchDialog = document.getElementById('pd-search-dialog');
  const searchTrigger = document.getElementById('pd-search-trigger');
  const searchInput = document.getElementById('pd-search-input');
  const searchResults = document.getElementById('pd-search-results');
  let offlineIndex = null;

  if (searchDialog) {
    searchDialog.addEventListener('close', () => {
      searchDialog.returnValue = '';
    });
    if (!('closedBy' in HTMLDialogElement.prototype)) {
      const outside = (e, d) => {
        const r = d.getBoundingClientRect();
        return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
      };
      let pressedOutside = false;
      searchDialog.addEventListener('pointerdown', (e) => { pressedOutside = outside(e, searchDialog); });
      searchDialog.addEventListener('pointerup', (e) => {
        if (pressedOutside && outside(e, searchDialog)) searchDialog.close();
      });
    }
  }

  function openSearch() {
    if (!searchDialog) return;
    if (!searchDialog.open) searchDialog.showModal();
    searchInput?.focus();
  }
  searchTrigger?.addEventListener('click', openSearch);
  document.addEventListener('keydown', (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      openSearch();
    }
  });

  function resolveUrl(p) {
    const clean = (p || '/').replace(/^\/+/, '');
    return rootMeta + clean;
  }

  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  }

  async function runSearch(query) {
    if (!searchResults) return;
    const q = query.trim();
    if (!q) {
      searchResults.innerHTML = '<div class="pd-search-empty">Type to search documentation…</div>';
      return;
    }

    let hits = null;
    if (window.location.protocol !== 'file:') {
      try {
        const slugMatch = window.location.pathname.match(/^\/docs\/([^/]+)/);
        const projectParam = slugMatch ? `&project=${encodeURIComponent(slugMatch[1])}` : '';
        const res = await fetch(`/_docyard/search?q=${encodeURIComponent(q)}${projectParam}`);
        if (res.ok) {
          const data = await res.json();
          if (Array.isArray(data.results)) hits = data.results;
        }
      } catch (_) {}
    }

    if (hits === null) {
      if (!offlineIndex) {
        try {
          const r = await fetch(rootMeta + 'search-index.json');
          if (r.ok) offlineIndex = await r.json();
        } catch (_) { offlineIndex = []; }
      }
      const lower = q.toLowerCase();
      hits = (offlineIndex || [])
        .filter((c) => (c.title + ' ' + c.heading_path + ' ' + c.content_text).toLowerCase().includes(lower))
        .slice(0, 10)
        .map((c) => ({
          page_path: c.page_path,
          anchor: c.anchor,
          title: c.title,
          heading_path: c.heading_path,
          snippet: (c.content_text || '').slice(0, 140),
        }));
    }

    if (!hits.length) {
      searchResults.innerHTML = `<div class="pd-search-empty">No results for "${escapeHtml(q)}"</div>`;
      return;
    }
    searchResults.innerHTML = hits.map((h) => {
      const href = resolveUrl(h.page_path) + (h.anchor || '');
      return `<a class="pd-search-hit" href="${escapeHtml(href)}">
        <div class="pd-search-hit-title">${escapeHtml(h.title)}</div>
        <div class="pd-search-hit-path">${escapeHtml(h.heading_path || h.page_path)}</div>
        <div class="pd-search-hit-snip">${escapeHtml(h.snippet || '')}</div>
      </a>`;
    }).join('');
  }

  let debounceTimer = null;
  searchInput?.addEventListener('input', () => {
    clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => runSearch(searchInput.value), 120);
  });

  // 6. Privacy-respecting Analytics Beacon & Feedback Widget
  function sendAnalytics(eventType, extra) {
    if (window.location.protocol === 'file:') return;
    const slugMatch = window.location.pathname.match(/^\/docs\/([^/]+)/);
    const payload = JSON.stringify({
      project_slug: slugMatch ? slugMatch[1] : '',
      host: window.location.hostname,
      event_type: eventType,
      page_path: pagePath,
      ...extra,
    });
    if (navigator.sendBeacon) {
      const blob = new Blob([payload], { type: 'application/json' });
      navigator.sendBeacon('/_docyard/analytics/event', blob);
    } else {
      fetch('/_docyard/analytics/event', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: payload,
        keepalive: true,
      }).catch(() => {});
    }
  }

  sendAnalytics('pageview', {});

  const thanksEl = document.getElementById('pd-feedback-thanks');
  document.querySelectorAll('.pd-feedback-btn').forEach((btn) => {
    btn.addEventListener('click', () => {
      const vote = Number(btn.getAttribute('data-vote') || '1');
      sendAnalytics('feedback', { helpful_vote: vote });
      if (thanksEl) thanksEl.hidden = false;
    });
  });
})();
"#;

    fs::write(output_dir.join("assets").join("docs.js"), js)
        .map_err(|e| format!("failed to write docs.js: {e}"))?;

    Ok(())
}
