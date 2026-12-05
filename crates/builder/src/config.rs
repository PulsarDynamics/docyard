use serde::{Deserialize, Serialize};
use std::collections::HashSet;
use std::fs;
use std::path::{Path, PathBuf};
use walkdir::WalkDir;

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ThemeConfig {
    #[serde(default = "default_primary")]
    pub primary: String,
    #[serde(default = "default_accent")]
    pub accent: String,
    #[serde(default = "default_font_sans")]
    pub font_sans: String,
    #[serde(default = "default_font_mono")]
    pub font_mono: String,
}

fn default_primary() -> String {
    "#0F766E".to_string()
}

fn default_accent() -> String {
    "#D97706".to_string()
}

fn default_font_sans() -> String {
    "'IBM Plex Sans', ui-sans-serif, system-ui, -apple-system, sans-serif".to_string()
}

fn default_font_mono() -> String {
    "'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace".to_string()
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct NavLink {
    pub label: String,
    pub href: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct NavGroup {
    pub group: String,
    #[serde(default)]
    pub pages: Vec<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct RedirectRule {
    pub source: String,
    pub destination: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct FooterConfig {
    #[serde(default)]
    pub text: String,
    #[serde(default)]
    pub links: Vec<NavLink>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DocsConfig {
    #[serde(default = "default_name")]
    pub name: String,
    #[serde(default)]
    pub description: String,
    #[serde(default)]
    pub logo: String,
    #[serde(default)]
    pub theme: ThemeConfig,
    #[serde(default)]
    pub topbar_links: Vec<NavLink>,
    #[serde(default)]
    pub topbar_cta: Option<NavLink>,
    #[serde(default)]
    pub navigation: Vec<NavGroup>,
    #[serde(default)]
    pub openapi: Vec<String>,
    #[serde(default)]
    pub redirects: Vec<RedirectRule>,
    #[serde(default)]
    pub footer: FooterConfig,
}

fn default_name() -> String {
    "Developer Documentation".to_string()
}

impl Default for DocsConfig {
    fn default() -> Self {
        Self {
            name: default_name(),
            description: String::new(),
            logo: String::new(),
            theme: ThemeConfig::default(),
            topbar_links: Vec::new(),
            topbar_cta: None,
            navigation: Vec::new(),
            openapi: Vec::new(),
            redirects: Vec::new(),
            footer: FooterConfig::default(),
        }
    }
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct BrandingOverride {
    pub name: Option<String>,
    pub description: Option<String>,
    pub logo: Option<String>,
    pub primary_color: Option<String>,
    pub accent_color: Option<String>,
}

pub fn load_config(
    input_dir: &Path,
    branding_json: Option<&str>,
) -> Result<(DocsConfig, Vec<String>), String> {
    let mut warnings = Vec::new();
    let primary_path = input_dir.join("docyard.json");
    let legacy_path = input_dir.join("pulsar.docs.json");
    let cfg_path = if primary_path.exists() {
        Some((primary_path, "docyard.json"))
    } else if legacy_path.exists() {
        Some((legacy_path, "pulsar.docs.json"))
    } else {
        None
    };
    let mut cfg = if let Some((path, label)) = cfg_path {
        let raw = fs::read_to_string(&path)
            .map_err(|e| format!("failed to read {label}: {e}"))?;
        serde_json::from_str::<DocsConfig>(&raw)
            .map_err(|e| format!("invalid {label}: {e}"))?
    } else {
        warnings.push("docyard.json not found; auto-discovering markdown pages".to_string());
        DocsConfig::default()
    };

    if let Some(raw_brand) = branding_json {
        if !raw_brand.trim().is_empty() && raw_brand.trim() != "{}" {
            if let Ok(over) = serde_json::from_str::<BrandingOverride>(raw_brand) {
                if let Some(n) = over.name.filter(|s| !s.trim().is_empty()) {
                    cfg.name = n;
                }
                if let Some(d) = over.description.filter(|s| !s.trim().is_empty()) {
                    cfg.description = d;
                }
                if let Some(l) = over.logo.filter(|s| !s.trim().is_empty()) {
                    cfg.logo = l;
                }
                if let Some(p) = over.primary_color.filter(|s| is_safe_color(s)) {
                    cfg.theme.primary = p;
                }
                if let Some(a) = over.accent_color.filter(|s| is_safe_color(s)) {
                    cfg.theme.accent = a;
                }
            }
        }
    }

    if !is_safe_color(&cfg.theme.primary) {
        cfg.theme.primary = default_primary();
    }
    if !is_safe_color(&cfg.theme.accent) {
        cfg.theme.accent = default_accent();
    }

    if cfg.navigation.is_empty() {
        let discovered = discover_markdown_slugs(input_dir);
        if !discovered.is_empty() {
            cfg.navigation.push(NavGroup {
                group: "Documentation".to_string(),
                pages: discovered,
            });
        }
    }

    Ok((cfg, warnings))
}

pub fn is_safe_color(color: &str) -> bool {
    let trimmed = color.trim();
    if trimmed.is_empty() || trimmed.len() > 32 {
        return false;
    }
    if let Some(hex) = trimmed.strip_prefix('#') {
        return (hex.len() == 3 || hex.len() == 6 || hex.len() == 8)
            && hex.chars().all(|c| c.is_ascii_hexdigit());
    }
    false
}

pub fn discover_markdown_slugs(input_dir: &Path) -> Vec<String> {
    let mut slugs = Vec::new();
    for entry in WalkDir::new(input_dir)
        .follow_links(false)
        .into_iter()
        .filter_map(Result::ok)
    {
        if !entry.file_type().is_file() {
            continue;
        }
        let path = entry.path();
        if let Some(ext) = path.extension().and_then(|e| e.to_str()) {
            if ext.eq_ignore_ascii_case("md") || ext.eq_ignore_ascii_case("mdx") {
                if let Ok(rel) = path.strip_prefix(input_dir) {
                    let slug = normalize_page_slug(rel);
                    slugs.push(slug);
                }
            }
        }
    }
    slugs.sort();
    // Put index first if present
    if let Some(pos) = slugs.iter().position(|s| s == "index") {
        let idx = slugs.remove(pos);
        slugs.insert(0, idx);
    }
    slugs
}

pub fn normalize_page_slug(rel: &Path) -> String {
    let mut s = rel.to_string_lossy().replace('\\', "/");
    if let Some(stripped) = s.strip_suffix(".mdx") {
        s = stripped.to_string();
    } else if let Some(stripped) = s.strip_suffix(".md") {
        s = stripped.to_string();
    }
    let s = s.trim_start_matches('/').to_string();
    if s.is_empty() {
        "index".to_string()
    } else {
        s
    }
}

pub fn resolve_markdown_file(input_dir: &Path, slug: &str) -> Option<PathBuf> {
    let clean = slug.trim_matches('/');
    if clean.contains("..") {
        return None;
    }
    let candidates = if clean.is_empty() || clean == "index" {
        vec![
            input_dir.join("index.mdx"),
            input_dir.join("index.md"),
            input_dir.join("README.mdx"),
            input_dir.join("README.md"),
        ]
    } else {
        vec![
            input_dir.join(format!("{clean}.mdx")),
            input_dir.join(format!("{clean}.md")),
            input_dir.join(clean).join("index.mdx"),
            input_dir.join(clean).join("index.md"),
        ]
    };
    for cand in candidates {
        if cand.is_file() {
            return Some(cand);
        }
    }
    None
}

pub fn slug_to_url_path(slug: &str) -> String {
    let clean = slug.trim_matches('/');
    if clean.is_empty() || clean == "index" {
        "/".to_string()
    } else if let Some(stripped) = clean.strip_suffix("/index") {
        format!("/{stripped}/")
    } else {
        format!("/{clean}/")
    }
}

pub fn collect_all_nav_slugs(cfg: &DocsConfig, input_dir: &Path) -> Vec<String> {
    let mut seen = HashSet::new();
    let mut ordered = Vec::new();
    for group in &cfg.navigation {
        for page in &group.pages {
            let norm = page.trim_matches('/').to_string();
            let norm = if norm.is_empty() {
                "index".to_string()
            } else {
                norm
            };
            if seen.insert(norm.clone()) {
                ordered.push(norm);
            }
        }
    }
    for disc in discover_markdown_slugs(input_dir) {
        if seen.insert(disc.clone()) {
            ordered.push(disc);
        }
    }
    ordered
}
