use crate::highlight::render_code_block;
use crate::search::{strip_html_for_index, SearchChunk};
use ammonia::Builder as AmmoniaBuilder;
use html_escape::encode_text;
use pulldown_cmark::{CodeBlockKind, Event, HeadingLevel, Options, Parser, Tag, TagEnd};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, HashMap};
use std::sync::atomic::{AtomicUsize, Ordering};

static TAB_GROUP_COUNTER: AtomicUsize = AtomicUsize::new(1);

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct Frontmatter {
    #[serde(default)]
    pub title: String,
    #[serde(default)]
    pub description: String,
    #[serde(default, alias = "sidebarTitle")]
    pub sidebar_title: String,
    #[serde(default)]
    pub badge: String,
    #[serde(default)]
    pub noindex: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct HeadingItem {
    pub level: u8,
    pub id: String,
    pub text: String,
}

#[derive(Debug, Clone)]
pub struct CompiledDoc {
    pub frontmatter: Frontmatter,
    pub title: String,
    pub description: String,
    pub html: String,
    pub raw_markdown: String,
    pub headings: Vec<HeadingItem>,
    pub warnings: Vec<String>,
}

pub fn compile_mdx(raw: &str, fallback_title: &str) -> CompiledDoc {
    let mut warnings = Vec::new();
    let (mut fm, body) = split_frontmatter(raw, &mut warnings);

    let preprocessed = preprocess_mdx(body, &mut warnings);
    let (raw_html, headings) = render_markdown_with_headings(&preprocessed, &mut fm);

    let title = if !fm.title.trim().is_empty() {
        fm.title.trim().to_string()
    } else {
        fallback_title.to_string()
    };

    let sanitized = sanitize_html(&raw_html);

    CompiledDoc {
        frontmatter: fm.clone(),
        title,
        description: fm.description.trim().to_string(),
        html: sanitized,
        raw_markdown: body.trim().to_string(),
        headings,
        warnings,
    }
}

pub fn extract_search_chunks(
    doc: &CompiledDoc,
    page_path: &str,
    chunk_type: &str,
) -> Vec<SearchChunk> {
    let mut chunks = Vec::new();
    let plain = strip_html_for_index(&doc.html);
    if plain.is_empty() {
        return chunks;
    }

    // Split by heading anchors if available so search deep-links to sections
    if doc.headings.is_empty() {
        chunks.push(SearchChunk {
            page_path: page_path.to_string(),
            anchor: String::new(),
            title: doc.title.clone(),
            heading_path: doc.title.clone(),
            chunk_type: chunk_type.to_string(),
            content_text: truncate_chars(&plain, 4000),
        });
        return chunks;
    }

    // Create intro chunk + per-heading section chunks by splitting HTML at `<h2` / `<h3`
    let mut parts: Vec<(String, String, String)> = Vec::new();
    let mut current_anchor = String::new();
    let mut current_heading = doc.title.clone();
    let mut current_buf = String::new();

    for line in doc.html.split_inclusive('>') {
        if (line.starts_with("<h2 ") || line.starts_with("<h3 ")) && line.contains("id=\"") {
            let text_so_far = strip_html_for_index(&current_buf);
            if !text_so_far.is_empty() {
                parts.push((current_anchor.clone(), current_heading.clone(), text_so_far));
            }
            current_buf.clear();
            if let Some(id) = extract_attr(line, "id") {
                current_anchor = format!("#{id}");
                if let Some(h) = doc.headings.iter().find(|h| h.id == id) {
                    current_heading = format!("{} > {}", doc.title, h.text);
                }
            }
        }
        current_buf.push_str(line);
    }
    let tail = strip_html_for_index(&current_buf);
    if !tail.is_empty() {
        parts.push((current_anchor, current_heading, tail));
    }

    if parts.is_empty() {
        chunks.push(SearchChunk {
            page_path: page_path.to_string(),
            anchor: String::new(),
            title: doc.title.clone(),
            heading_path: doc.title.clone(),
            chunk_type: chunk_type.to_string(),
            content_text: truncate_chars(&plain, 4000),
        });
    } else {
        for (anchor, heading_path, text) in parts {
            chunks.push(SearchChunk {
                page_path: page_path.to_string(),
                anchor,
                title: doc.title.clone(),
                heading_path,
                chunk_type: chunk_type.to_string(),
                content_text: truncate_chars(&text, 3500),
            });
        }
    }
    chunks
}

fn truncate_chars(s: &str, max: usize) -> String {
    if s.chars().count() <= max {
        s.to_string()
    } else {
        s.chars().take(max).collect()
    }
}

fn extract_attr(tag: &str, attr: &str) -> Option<String> {
    let needle = format!("{attr}=\"");
    let start = tag.find(&needle)? + needle.len();
    let end = tag[start..].find('"')?;
    Some(tag[start..start + end].to_string())
}

pub fn split_frontmatter<'a>(raw: &'a str, warnings: &mut Vec<String>) -> (Frontmatter, &'a str) {
    let normalized = raw.trim_start_matches('\u{feff}');
    if let Some(rest) = normalized.strip_prefix("---\n") {
        if let Some(end_idx) = rest.find("\n---\n") {
            let yaml_str = &rest[..end_idx];
            let body = &rest[end_idx + 5..];
            match serde_yaml::from_str::<Frontmatter>(yaml_str) {
                Ok(fm) => return (fm, body),
                Err(e) => {
                    warnings.push(format!("Invalid YAML frontmatter: {e}"));
                    return (Frontmatter::default(), body);
                }
            }
        }
        if let Some(end_idx) = rest.find("\n---") {
            if rest[end_idx + 4..].trim().is_empty() {
                let yaml_str = &rest[..end_idx];
                let fm = serde_yaml::from_str::<Frontmatter>(yaml_str).unwrap_or_default();
                return (fm, "");
            }
        }
    }
    if let Some(rest) = normalized.strip_prefix("---\r\n") {
        if let Some(end_idx) = rest.find("\r\n---\r\n") {
            let yaml_str = &rest[..end_idx];
            let body = &rest[end_idx + 7..];
            let fm = serde_yaml::from_str::<Frontmatter>(yaml_str).unwrap_or_default();
            return (fm, body);
        }
    }
    (Frontmatter::default(), normalized)
}

fn preprocess_mdx(input: &str, warnings: &mut Vec<String>) -> String {
    // Strip top-level import/export lines and JSX comments outside fenced code blocks
    let mut filtered_lines = Vec::new();
    let mut in_fence = false;
    let mut fence_char = '`';

    for line in input.lines() {
        let trimmed = line.trim_start();
        if !in_fence && (trimmed.starts_with("```") || trimmed.starts_with("~~~")) {
            in_fence = true;
            fence_char = trimmed.chars().next().unwrap_or('`');
            filtered_lines.push(line);
            continue;
        } else if in_fence {
            if trimmed.starts_with(&fence_char.to_string().repeat(3)) {
                in_fence = false;
            }
            filtered_lines.push(line);
            continue;
        }

        if trimmed.starts_with("import ") || trimmed.starts_with("export ") {
            warnings.push(format!(
                "Stripped JS import/export statement for sandbox safety: {}",
                trimmed.chars().take(60).collect::<String>()
            ));
            continue;
        }
        if trimmed.starts_with("{/*") && trimmed.ends_with("*/}") {
            continue;
        }
        filtered_lines.push(line);
    }

    let joined = filtered_lines.join("\n");
    transform_mdx_components(&joined, warnings, 0)
}

fn transform_mdx_components(input: &str, warnings: &mut Vec<String>, depth: usize) -> String {
    if depth > 12 {
        warnings.push("Maximum MDX component nesting depth exceeded".to_string());
        return encode_text(input).to_string();
    }

    let mut out = String::with_capacity(input.len());
    let lines: Vec<&str> = input.lines().collect();
    let mut i = 0;
    let mut in_fence = false;
    let mut fence_marker = "";

    while i < lines.len() {
        let line = lines[i];
        let trimmed = line.trim();

        if !in_fence {
            if trimmed.starts_with("```") {
                in_fence = true;
                fence_marker = "```";
                out.push_str(line);
                out.push('\n');
                i += 1;
                continue;
            }
            if trimmed.starts_with("~~~") {
                in_fence = true;
                fence_marker = "~~~";
                out.push_str(line);
                out.push('\n');
                i += 1;
                continue;
            }
        } else {
            out.push_str(line);
            out.push('\n');
            if trimmed.starts_with(fence_marker) {
                in_fence = false;
            }
            i += 1;
            continue;
        }

        if let Some((tag_name, attrs, self_closing, rest_on_line)) = parse_opening_component_line(trimmed) {
            if is_known_component(&tag_name) {
                if self_closing {
                    let rendered = render_component(&tag_name, &attrs, "", warnings, depth + 1);
                    out.push_str(&rendered);
                    out.push('\n');
                    i += 1;
                    continue;
                }

                // Single-line <Tag ...>content</Tag>
                let close_tag = format!("</{tag_name}>");
                if let Some(close_pos) = rest_on_line.find(&close_tag) {
                    let inner = &rest_on_line[..close_pos];
                    let rendered = render_component(&tag_name, &attrs, inner, warnings, depth + 1);
                    out.push_str(&rendered);
                    out.push('\n');
                    i += 1;
                    continue;
                }

                // Multi-line component matching balanced open/close tags
                let mut inner_lines = Vec::new();
                if !rest_on_line.is_empty() {
                    inner_lines.push(rest_on_line);
                }
                i += 1;
                let mut nest = 1usize;
                let mut child_fence = false;
                while i < lines.len() {
                    let cur = lines[i];
                    let ctrim = cur.trim();
                    if ctrim.starts_with("```") || ctrim.starts_with("~~~") {
                        child_fence = !child_fence;
                        inner_lines.push(cur);
                        i += 1;
                        continue;
                    }
                    if !child_fence {
                        if let Some((inner_tag, _, inner_self, inner_rest)) =
                            parse_opening_component_line(ctrim)
                        {
                            if inner_tag == tag_name && !inner_self && !inner_rest.contains(&close_tag) {
                                nest += 1;
                            }
                        }
                        if ctrim == close_tag || ctrim.ends_with(&close_tag) {
                            nest -= 1;
                            if nest == 0 {
                                let before_close = ctrim.strip_suffix(&close_tag).unwrap_or("").trim();
                                if !before_close.is_empty() {
                                    inner_lines.push(before_close);
                                }
                                i += 1;
                                break;
                            }
                        }
                    }
                    inner_lines.push(cur);
                    i += 1;
                }

                let inner_body = inner_lines.join("\n");
                let rendered = render_component(&tag_name, &attrs, &inner_body, warnings, depth + 1);
                out.push_str(&rendered);
                out.push('\n');
                continue;
            }
        }

        // Neutralize inline {expression} outside inline backticks
        let clean_line = neutralize_inline_expressions(line, warnings);
        out.push_str(&clean_line);
        out.push('\n');
        i += 1;
    }

    out
}

fn is_known_component(name: &str) -> bool {
    matches!(
        name,
        "Callout"
            | "Note"
            | "Info"
            | "Tip"
            | "Warning"
            | "Danger"
            | "Tabs"
            | "Tab"
            | "CodeGroup"
            | "Accordion"
            | "AccordionGroup"
            | "Steps"
            | "Step"
            | "Card"
            | "CardGroup"
            | "Frame"
    )
}

fn parse_opening_component_line(line: &str) -> Option<(String, BTreeMap<String, String>, bool, &str)> {
    if !line.starts_with('<') || line.starts_with("</") || line.starts_with("<!--") {
        return None;
    }
    let after_lt = &line[1..];
    let name_end = after_lt
        .find(|c: char| !c.is_ascii_alphanumeric() && c != '_' && c != '-')
        .unwrap_or(after_lt.len());
    if name_end == 0 {
        return None;
    }
    let tag_name = &after_lt[..name_end];
    if !tag_name.chars().next()?.is_ascii_uppercase() {
        return None;
    }

    // Find closing '>' outside quotes
    let rest = &after_lt[name_end..];
    let mut in_quote: Option<char> = None;
    let mut close_idx = None;
    for (idx, ch) in rest.char_indices() {
        match in_quote {
            Some(q) if ch == q => in_quote = None,
            Some(_) => {}
            None if ch == '"' || ch == '\'' => in_quote = Some(ch),
            None if ch == '>' => {
                close_idx = Some(idx);
                break;
            }
            None => {}
        }
    }
    let close_pos = close_idx?;
    let attr_str = rest[..close_pos].trim();
    let self_closing = attr_str.ends_with('/');
    let attr_clean = attr_str.trim_end_matches('/').trim();
    let attrs = parse_attrs(attr_clean);
    let trailing = rest[close_pos + 1..].trim();

    Some((tag_name.to_string(), attrs, self_closing, trailing))
}

fn parse_attrs(raw: &str) -> BTreeMap<String, String> {
    let mut map = BTreeMap::new();
    let bytes = raw.as_bytes();
    let mut i = 0;
    while i < bytes.len() {
        while i < bytes.len() && bytes[i].is_ascii_whitespace() {
            i += 1;
        }
        if i >= bytes.len() {
            break;
        }
        let key_start = i;
        while i < bytes.len() && !bytes[i].is_ascii_whitespace() && bytes[i] != b'=' {
            i += 1;
        }
        let key = raw[key_start..i].trim().to_string();
        if key.is_empty() {
            i += 1;
            continue;
        }
        while i < bytes.len() && bytes[i].is_ascii_whitespace() {
            i += 1;
        }
        if i < bytes.len() && bytes[i] == b'=' {
            i += 1;
            while i < bytes.len() && bytes[i].is_ascii_whitespace() {
                i += 1;
            }
            if i < bytes.len() && (bytes[i] == b'"' || bytes[i] == b'\'') {
                let q = bytes[i];
                i += 1;
                let val_start = i;
                while i < bytes.len() && bytes[i] != q {
                    i += 1;
                }
                let val = raw[val_start..i].to_string();
                if i < bytes.len() {
                    i += 1;
                }
                map.insert(key, val);
            } else if i < bytes.len() && bytes[i] == b'{' {
                i += 1;
                let val_start = i;
                let mut depth = 1;
                while i < bytes.len() && depth > 0 {
                    if bytes[i] == b'{' {
                        depth += 1;
                    } else if bytes[i] == b'}' {
                        depth -= 1;
                    }
                    if depth > 0 {
                        i += 1;
                    }
                }
                let val = raw[val_start..i].trim().to_string();
                if i < bytes.len() {
                    i += 1;
                }
                map.insert(key, val);
            } else {
                let val_start = i;
                while i < bytes.len() && !bytes[i].is_ascii_whitespace() {
                    i += 1;
                }
                map.insert(key, raw[val_start..i].to_string());
            }
        } else {
            map.insert(key, "true".to_string());
        }
    }
    map
}

fn dedent(input: &str) -> String {
    let lines: Vec<&str> = input.lines().collect();
    let min_indent = lines
        .iter()
        .filter(|l| !l.trim().is_empty())
        .map(|l| l.chars().take_while(|c| *c == ' ' || *c == '\t').count())
        .min()
        .unwrap_or(0);
    if min_indent == 0 {
        return input.to_string();
    }
    lines
        .into_iter()
        .map(|l| {
            if l.trim().is_empty() {
                ""
            } else {
                let mut byte_idx = 0;
                for (count, (idx, _)) in l.char_indices().enumerate() {
                    if count == min_indent {
                        byte_idx = idx;
                        break;
                    }
                    byte_idx = l.len();
                }
                &l[byte_idx..]
            }
        })
        .collect::<Vec<_>>()
        .join("\n")
}

fn render_component(
    tag_name: &str,
    attrs: &BTreeMap<String, String>,
    inner: &str,
    warnings: &mut Vec<String>,
    depth: usize,
) -> String {
    match tag_name {
        "Callout" | "Note" | "Info" | "Tip" | "Warning" | "Danger" => {
            let kind = match tag_name {
                "Note" => "note",
                "Info" => "info",
                "Tip" => "tip",
                "Warning" => "warning",
                "Danger" => "danger",
                _ => attrs.get("type").map(String::as_str).unwrap_or("note"),
            };
            let normalized_kind = match kind.to_ascii_lowercase().as_str() {
                "info" | "tip" | "warning" | "danger" | "note" => kind.to_ascii_lowercase(),
                _ => "note".to_string(),
            };
            let default_title = match normalized_kind.as_str() {
                "tip" => "Tip",
                "warning" => "Warning",
                "danger" => "Caution",
                "info" => "Info",
                _ => "Note",
            };
            let title = attrs.get("title").map(String::as_str).unwrap_or(default_title);
            let clean_inner = dedent(inner);
            let nested = transform_mdx_components(&clean_inner, warnings, depth);
            let inner_html = render_markdown_fragment(&nested);
            format!(
                "<div class=\"pd-callout pd-callout-{normalized_kind}\"><div class=\"pd-callout-title\">{}</div><div class=\"pd-callout-body\">{inner_html}</div></div>",
                encode_text(title)
            )
        }
        "AccordionGroup" => {
            let clean_inner = dedent(inner);
            let nested = transform_mdx_components(&clean_inner, warnings, depth);
            let inner_html = render_markdown_fragment(&nested);
            format!("<div class=\"pd-accordion-group\">{inner_html}</div>")
        }
        "Accordion" => {
            let title = attrs.get("title").map(String::as_str).unwrap_or("Details");
            let open_attr = if attrs.contains_key("defaultOpen") || attrs.get("open").is_some_and(|v| v == "true") {
                " open"
            } else {
                ""
            };
            let clean_inner = dedent(inner);
            let nested = transform_mdx_components(&clean_inner, warnings, depth);
            let inner_html = render_markdown_fragment(&nested);
            // Per modern-web-guidance accordion guide: do NOT put headings inside <summary>
            format!(
                "<details class=\"pd-accordion\"{open_attr}><summary class=\"pd-accordion-summary\">{}</summary><div class=\"pd-accordion-body\">{inner_html}</div></details>",
                encode_text(title)
            )
        }
        "Tabs" => {
            let tab_items = extract_child_blocks(inner, "Tab");
            if tab_items.is_empty() {
                let clean_inner = dedent(inner);
                let nested = transform_mdx_components(&clean_inner, warnings, depth);
                return format!("<div class=\"pd-tabs-fallback\">{}</div>", render_markdown_fragment(&nested));
            }
            let group_id = TAB_GROUP_COUNTER.fetch_add(1, Ordering::Relaxed);
            let mut buttons = String::new();
            let mut panels = String::new();
            for (idx, (t_attrs, t_body)) in tab_items.iter().enumerate() {
                let label = t_attrs.get("title").map(String::as_str).unwrap_or("Tab");
                let tab_id = format!("pd-tab-{group_id}-{idx}");
                let panel_id = format!("pd-panel-{group_id}-{idx}");
                let selected = if idx == 0 { "true" } else { "false" };
                let active_cls = if idx == 0 { " is-active" } else { "" };
                // Per modern-web-guidance search-hidden-content:
                // Use hidden="until-found" on inactive panels and keep padding/borders on inner wrapper.
                let hidden_attr = if idx == 0 { "" } else { " hidden=\"until-found\"" };
                let clean_body = dedent(t_body);
                let nested = transform_mdx_components(&clean_body, warnings, depth);
                let panel_html = render_markdown_fragment(&nested);

                buttons.push_str(&format!(
                    "<button type=\"button\" role=\"tab\" id=\"{tab_id}\" class=\"pd-tab-btn{active_cls}\" aria-selected=\"{selected}\" aria-controls=\"{panel_id}\" data-tab-id=\"{panel_id}\">{}</button>",
                    encode_text(label)
                ));
                panels.push_str(&format!(
                    "<div role=\"tabpanel\" id=\"{panel_id}\" class=\"pd-tab-panel\" aria-labelledby=\"{tab_id}\"{hidden_attr}><div class=\"pd-tab-inner\">{panel_html}</div></div>"
                ));
            }
            format!(
                "<div class=\"pd-tabs\" data-pd-tabs=\"true\"><div class=\"pd-tablist\" role=\"tablist\">{buttons}</div><div class=\"pd-tabpanels\">{panels}</div></div>"
            )
        }
        "Tab" => {
            // Standalone Tab outside Tabs
            let clean_inner = dedent(inner);
            let nested = transform_mdx_components(&clean_inner, warnings, depth);
            render_markdown_fragment(&nested)
        }
        "CodeGroup" => {
            let blocks = extract_fenced_blocks(inner);
            if blocks.is_empty() {
                let clean_inner = dedent(inner);
                let nested = transform_mdx_components(&clean_inner, warnings, depth);
                return render_markdown_fragment(&nested);
            }
            let group_id = TAB_GROUP_COUNTER.fetch_add(1, Ordering::Relaxed);
            let mut buttons = String::new();
            let mut panels = String::new();
            for (idx, (info, code)) in blocks.iter().enumerate() {
                let meta = crate::highlight::parse_info_string(info);
                let label = meta.title.as_deref().unwrap_or(&meta.lang);
                let tab_id = format!("pd-cg-tab-{group_id}-{idx}");
                let panel_id = format!("pd-cg-panel-{group_id}-{idx}");
                let selected = if idx == 0 { "true" } else { "false" };
                let active_cls = if idx == 0 { " is-active" } else { "" };
                let hidden_attr = if idx == 0 { "" } else { " hidden=\"until-found\"" };
                let code_html = render_code_block(code, info);

                buttons.push_str(&format!(
                    "<button type=\"button\" role=\"tab\" id=\"{tab_id}\" class=\"pd-tab-btn{active_cls}\" aria-selected=\"{selected}\" aria-controls=\"{panel_id}\" data-tab-id=\"{panel_id}\">{}</button>",
                    encode_text(label)
                ));
                panels.push_str(&format!(
                    "<div role=\"tabpanel\" id=\"{panel_id}\" class=\"pd-tab-panel\" aria-labelledby=\"{tab_id}\"{hidden_attr}><div class=\"pd-tab-inner pd-tab-code\">{code_html}</div></div>"
                ));
            }
            format!(
                "<div class=\"pd-tabs pd-code-group\" data-pd-tabs=\"true\"><div class=\"pd-tablist\" role=\"tablist\">{buttons}</div><div class=\"pd-tabpanels\">{panels}</div></div>"
            )
        }
        "Steps" => {
            let step_items = extract_child_blocks(inner, "Step");
            if step_items.is_empty() {
                let clean_inner = dedent(inner);
                let nested = transform_mdx_components(&clean_inner, warnings, depth);
                return format!("<div class=\"pd-steps\">{}</div>", render_markdown_fragment(&nested));
            }
            let mut body = String::new();
            for (idx, (s_attrs, s_body)) in step_items.iter().enumerate() {
                let step_no = idx + 1;
                let title = s_attrs.get("title").map(String::as_str).unwrap_or("Step");
                let clean_body = dedent(s_body);
                let nested = transform_mdx_components(&clean_body, warnings, depth);
                let step_html = render_markdown_fragment(&nested);
                body.push_str(&format!(
                    "<div class=\"pd-step\" data-step=\"{step_no}\"><div class=\"pd-step-num\">{step_no}</div><div class=\"pd-step-content\"><div class=\"pd-step-title\">{}</div><div class=\"pd-step-body\">{step_html}</div></div></div>",
                    encode_text(title)
                ));
            }
            format!("<div class=\"pd-steps\">{body}</div>")
        }
        "Step" => {
            let title = attrs.get("title").map(String::as_str).unwrap_or("Step");
            let clean_inner = dedent(inner);
            let nested = transform_mdx_components(&clean_inner, warnings, depth);
            let step_html = render_markdown_fragment(&nested);
            format!(
                "<div class=\"pd-step\"><div class=\"pd-step-num\">•</div><div class=\"pd-step-content\"><div class=\"pd-step-title\">{}</div><div class=\"pd-step-body\">{step_html}</div></div></div>",
                encode_text(title)
            )
        }
        "CardGroup" => {
            let cols = attrs
                .get("cols")
                .and_then(|c| c.parse::<u8>().ok())
                .filter(|&c| (1..=4).contains(&c))
                .unwrap_or(2);
            let clean_inner = dedent(inner);
            let nested = transform_mdx_components(&clean_inner, warnings, depth);
            let inner_html = render_markdown_fragment(&nested);
            format!("<div class=\"pd-card-group\" data-cols=\"{cols}\">{inner_html}</div>")
        }
        "Card" => {
            let title = attrs.get("title").map(String::as_str).unwrap_or("Card");
            let badge = attrs.get("badge").map(String::as_str).unwrap_or("");
            let href = attrs.get("href").map(String::as_str).unwrap_or("");
            let clean_inner = dedent(inner);
            let nested = transform_mdx_components(&clean_inner, warnings, depth);
            let body_html = render_markdown_fragment(&nested);
            let badge_html = if badge.is_empty() {
                String::new()
            } else {
                format!("<span class=\"pd-card-badge\">{}</span>", encode_text(badge))
            };
            if !href.is_empty() && is_safe_href(href) {
                format!(
                    "<div class=\"pd-card pd-card-interactive\"><div class=\"pd-card-head\"><a class=\"pd-card-link\" href=\"{}\">{}</a>{badge_html}</div><div class=\"pd-card-body\">{body_html}</div></div>",
                    encode_text(href),
                    encode_text(title)
                )
            } else {
                format!(
                    "<div class=\"pd-card\"><div class=\"pd-card-head\"><span class=\"pd-card-title\">{}</span>{badge_html}</div><div class=\"pd-card-body\">{body_html}</div></div>",
                    encode_text(title)
                )
            }
        }
        "Frame" => {
            let caption = attrs.get("caption").map(String::as_str).unwrap_or("");
            let clean_inner = dedent(inner);
            let nested = transform_mdx_components(&clean_inner, warnings, depth);
            let body_html = render_markdown_fragment(&nested);
            let cap_html = if caption.is_empty() {
                String::new()
            } else {
                format!("<figcaption class=\"pd-frame-caption\">{}</figcaption>", encode_text(caption))
            };
            format!("<figure class=\"pd-frame\">{body_html}{cap_html}</figure>")
        }
        _ => encode_text(inner).to_string(),
    }
}

fn extract_child_blocks(input: &str, target_tag: &str) -> Vec<(BTreeMap<String, String>, String)> {
    let mut items = Vec::new();
    let lines: Vec<&str> = input.lines().collect();
    let mut i = 0;
    let close_tag = format!("</{target_tag}>");

    while i < lines.len() {
        let trimmed = lines[i].trim();
        if let Some((tag, attrs, self_closing, rest)) = parse_opening_component_line(trimmed) {
            if tag == target_tag {
                if self_closing {
                    items.push((attrs, String::new()));
                    i += 1;
                    continue;
                }
                if let Some(pos) = rest.find(&close_tag) {
                    items.push((attrs, rest[..pos].to_string()));
                    i += 1;
                    continue;
                }
                let mut body = Vec::new();
                if !rest.is_empty() {
                    body.push(rest);
                }
                i += 1;
                let mut fence = false;
                while i < lines.len() {
                    let cur = lines[i];
                    let ctrim = cur.trim();
                    if ctrim.starts_with("```") || ctrim.starts_with("~~~") {
                        fence = !fence;
                        body.push(cur);
                        i += 1;
                        continue;
                    }
                    if !fence && (ctrim == close_tag || ctrim.ends_with(&close_tag)) {
                        let before = ctrim.strip_suffix(&close_tag).unwrap_or("").trim();
                        if !before.is_empty() {
                            body.push(before);
                        }
                        i += 1;
                        break;
                    }
                    body.push(cur);
                    i += 1;
                }
                items.push((attrs, body.join("\n")));
                continue;
            }
        }
        i += 1;
    }
    items
}

fn extract_fenced_blocks(input: &str) -> Vec<(String, String)> {
    let mut blocks = Vec::new();
    let mut in_fence = false;
    let mut current_info = String::new();
    let mut current_code = Vec::new();

    for line in input.lines() {
        let trimmed = line.trim();
        if !in_fence {
            if let Some(info) = trimmed.strip_prefix("```") {
                in_fence = true;
                current_info = info.trim().to_string();
                current_code.clear();
            }
        } else if trimmed.starts_with("```") {
            in_fence = false;
            blocks.push((current_info.clone(), current_code.join("\n")));
        } else {
            current_code.push(line);
        }
    }
    blocks
}

fn neutralize_inline_expressions(line: &str, warnings: &mut Vec<String>) -> String {
    let mut out = String::with_capacity(line.len());
    let chars: Vec<char> = line.chars().collect();
    let mut i = 0;
    let mut in_code = false;

    while i < chars.len() {
        let ch = chars[i];
        if ch == '`' {
            in_code = !in_code;
            out.push(ch);
            i += 1;
            continue;
        }
        if !in_code && ch == '{' {
            // Find matching brace on same line
            let mut j = i + 1;
            let mut depth = 1;
            while j < chars.len() && depth > 0 {
                if chars[j] == '{' {
                    depth += 1;
                } else if chars[j] == '}' {
                    depth -= 1;
                }
                j += 1;
            }
            if depth == 0 {
                let expr: String = chars[i + 1..j - 1].iter().collect();
                if expr.contains("process.") || expr.contains("eval(") || expr.contains("window.") || expr.contains("document.") {
                    warnings.push("Neutralized unsafe inline MDX expression".to_string());
                    out.push_str("`[expression removed]`");
                } else {
                    out.push_str(&encode_text(&chars[i..j].iter().collect::<String>()));
                }
                i = j;
                continue;
            }
        }
        out.push(ch);
        i += 1;
    }
    out
}

fn is_safe_href(href: &str) -> bool {
    let lower = href.trim().to_ascii_lowercase();
    !lower.starts_with("javascript:")
        && !lower.starts_with("vbscript:")
        && !lower.starts_with("data:")
}

fn render_markdown_fragment(md: &str) -> String {
    let mut dummy_fm = Frontmatter::default();
    let (html, _) = render_markdown_with_headings(md, &mut dummy_fm);
    html
}

fn render_markdown_with_headings(md: &str, fm: &mut Frontmatter) -> (String, Vec<HeadingItem>) {
    let mut options = Options::empty();
    options.insert(Options::ENABLE_TABLES);
    options.insert(Options::ENABLE_STRIKETHROUGH);
    options.insert(Options::ENABLE_TASKLISTS);
    options.insert(Options::ENABLE_FOOTNOTES);

    let parser = Parser::new_ext(md, options);
    let mut events: Vec<Event> = Vec::new();
    let mut headings = Vec::new();
    let mut slug_counts: HashMap<String, usize> = HashMap::new();

    let mut in_code_block = false;
    let mut code_info = String::new();
    let mut code_buf = String::new();

    let mut in_heading: Option<HeadingLevel> = None;
    let mut heading_text = String::new();
    let mut heading_events: Vec<Event> = Vec::new();

    for ev in parser {
        if in_code_block {
            match ev {
                Event::Text(t) => code_buf.push_str(&t),
                Event::End(TagEnd::CodeBlock) => {
                    in_code_block = false;
                    let rendered = render_code_block(&code_buf, &code_info);
                    events.push(Event::Html(rendered.into()));
                    code_buf.clear();
                    code_info.clear();
                }
                _ => {}
            }
            continue;
        }

        if let Some(level) = in_heading {
            match ev {
                Event::End(TagEnd::Heading(_)) => {
                    in_heading = None;
                    let clean_text = heading_text.trim().to_string();
                    if level == HeadingLevel::H1 && fm.title.trim().is_empty() {
                        fm.title = clean_text.clone();
                    }
                    let base_slug = slugify(&clean_text);
                    let count = slug_counts.entry(base_slug.clone()).or_insert(0);
                    let final_id = if *count == 0 {
                        base_slug
                    } else {
                        format!("{base_slug}-{}", *count)
                    };
                    *count += 1;

                    let lvl_num = match level {
                        HeadingLevel::H1 => 1,
                        HeadingLevel::H2 => 2,
                        HeadingLevel::H3 => 3,
                        HeadingLevel::H4 => 4,
                        HeadingLevel::H5 => 5,
                        HeadingLevel::H6 => 6,
                    };
                    if lvl_num == 2 || lvl_num == 3 {
                        headings.push(HeadingItem {
                            level: lvl_num,
                            id: final_id.clone(),
                            text: clean_text,
                        });
                    }

                    let mut inner_html = String::new();
                    pulldown_cmark::html::push_html(&mut inner_html, heading_events.drain(..));
                    let anchor_link = if lvl_num >= 2 {
                        format!(" <a class=\"pd-heading-anchor\" href=\"#{final_id}\" aria-label=\"Link to section\">#</a>")
                    } else {
                        String::new()
                    };
                    let tag = format!("h{lvl_num}");
                    let h_html = format!("<{tag} id=\"{final_id}\">{inner_html}{anchor_link}</{tag}>\n");
                    events.push(Event::Html(h_html.into()));
                    heading_text.clear();
                }
                Event::Text(ref t) | Event::Code(ref t) => {
                    heading_text.push_str(t);
                    heading_events.push(ev);
                }
                other => {
                    heading_events.push(other);
                }
            }
            continue;
        }

        match ev {
            Event::Start(Tag::CodeBlock(kind)) => {
                in_code_block = true;
                code_buf.clear();
                code_info = match kind {
                    CodeBlockKind::Fenced(info) => info.to_string(),
                    CodeBlockKind::Indented => String::new(),
                };
            }
            Event::Start(Tag::Heading { level, .. }) => {
                in_heading = Some(level);
                heading_text.clear();
                heading_events.clear();
            }
            other => events.push(other),
        }
    }

    let mut html_out = String::new();
    pulldown_cmark::html::push_html(&mut html_out, events.into_iter());
    (html_out, headings)
}

pub fn slugify(text: &str) -> String {
    let mut out = String::new();
    let mut prev_dash = true;
    for ch in text.chars() {
        if ch.is_ascii_alphanumeric() {
            out.push(ch.to_ascii_lowercase());
            prev_dash = false;
        } else if !prev_dash {
            out.push('-');
            prev_dash = true;
        }
    }
    let trimmed = out.trim_matches('-').to_string();
    if trimmed.is_empty() {
        "section".to_string()
    } else {
        trimmed
    }
}

pub fn sanitize_html(raw_html: &str) -> String {
    let mut builder = AmmoniaBuilder::default();
    builder.add_tags(&[
        "div",
        "span",
        "section",
        "figure",
        "figcaption",
        "details",
        "summary",
        "button",
        "table",
        "thead",
        "tbody",
        "tr",
        "th",
        "td",
        "kbd",
        "pre",
        "code",
        "blockquote",
        "hr",
        "input",
    ]);
    builder.add_generic_attributes(&[
        "id",
        "title",
        "role",
        "tabindex",
        "hidden",
        "open",
        "aria-label",
        "aria-labelledby",
        "aria-selected",
        "aria-controls",
        "data-pd-tabs",
        "data-tab-id",
        "data-copy",
        "data-lang",
        "data-cols",
        "data-step",
    ]);
    builder.add_tag_attributes("button", &["type"]);
    builder.add_tag_attributes("input", &["type", "checked", "disabled"]);
    builder.add_allowed_classes("div", &[
        "pd-callout",
        "pd-callout-note",
        "pd-callout-info",
        "pd-callout-tip",
        "pd-callout-warning",
        "pd-callout-danger",
        "pd-callout-title",
        "pd-callout-body",
        "pd-accordion-group",
        "pd-accordion-body",
        "pd-tabs",
        "pd-code-group",
        "pd-tablist",
        "pd-tabpanels",
        "pd-tab-panel",
        "pd-tab-inner",
        "pd-tab-code",
        "pd-tabs-fallback",
        "pd-steps",
        "pd-step",
        "pd-step-num",
        "pd-step-content",
        "pd-step-title",
        "pd-step-body",
        "pd-card-group",
        "pd-card",
        "pd-card-interactive",
        "pd-card-head",
        "pd-card-body",
        "pd-code-block",
        "pd-code-head",
        "pd-api-endpoint",
        "pd-api-header",
        "pd-api-section",
        "pd-schema-tree",
    ]);
    builder.add_allowed_classes("span", &[
        "pd-line",
        "pd-line-hl",
        "pd-ln",
        "pd-lc",
        "pd-code-title",
        "pd-card-title",
        "pd-card-badge",
        "pd-method-badge",
        "pd-method-get",
        "pd-method-post",
        "pd-method-put",
        "pd-method-patch",
        "pd-method-delete",
        "pd-api-path",
        "tok-com",
        "tok-str",
        "tok-key",
        "tok-num",
        "tok-kw",
        "tok-typ",
        "tok-fn",
    ]);
    builder.add_allowed_classes("a", &["pd-card", "pd-card-link", "pd-heading-anchor"]);
    builder.add_allowed_classes("details", &["pd-accordion"]);
    builder.add_allowed_classes("summary", &["pd-accordion-summary"]);
    builder.add_allowed_classes("button", &["pd-copy-btn", "pd-tab-btn", "is-active"]);
    builder.add_allowed_classes("pre", &["pd-pre"]);
    builder.add_allowed_classes("code", &[
        "pd-api-path",
        "language-typescript",
        "language-javascript",
        "language-python",
        "language-rust",
        "language-go",
        "language-bash",
        "language-yaml",
        "language-json",
        "language-sql",
        "language-html",
        "language-css",
        "language-http",
        "language-text",
    ]);
    builder.add_allowed_classes("figure", &["pd-frame"]);
    builder.add_allowed_classes("figcaption", &["pd-frame-caption"]);
    builder.link_rel(Some("noopener noreferrer"));
    builder.clean(raw_html).to_string()
}
