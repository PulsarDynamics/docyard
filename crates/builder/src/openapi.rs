use crate::highlight::render_code_block;
use crate::mdx::{sanitize_html, slugify, HeadingItem};
use crate::search::{strip_html_for_index, SearchChunk};
use html_escape::encode_text;
use serde::{Deserialize, Serialize};
use serde_json::{json, Map, Value};
use std::collections::{BTreeMap, HashSet};
use std::fs;
use std::path::Path;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct OpenApiEndpointPage {
    pub slug: String,
    pub url_path: String,
    pub method: String,
    pub path: String,
    pub title: String,
    pub summary: String,
    pub description: String,
    pub tag: String,
    pub html: String,
    pub raw_markdown: String,
    pub headings: Vec<HeadingItem>,
    pub search_chunks: Vec<SearchChunk>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct OpenApiSpecSummary {
    pub source_path: String,
    pub title: String,
    pub version_label: String,
    pub server_url: String,
    pub endpoint_count: usize,
    pub endpoints: Vec<EndpointSummaryItem>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct EndpointSummaryItem {
    pub method: String,
    pub path: String,
    pub title: String,
    pub slug: String,
    pub tag: String,
}

pub fn parse_openapi_specs(
    input_dir: &Path,
    spec_paths: &[String],
    warnings: &mut Vec<String>,
) -> (Vec<OpenApiSpecSummary>, Vec<OpenApiEndpointPage>) {
    let mut summaries = Vec::new();
    let mut pages = Vec::new();
    let mut used_slugs = HashSet::new();

    for rel in spec_paths {
        let clean = rel.trim_start_matches('/');
        if clean.contains("..") {
            warnings.push(format!("Rejected unsafe OpenAPI path: {rel}"));
            continue;
        }
        let full_path = input_dir.join(clean);
        let raw = match fs::read_to_string(&full_path) {
            Ok(s) => s,
            Err(e) => {
                warnings.push(format!("Failed to read OpenAPI spec {rel}: {e}"));
                continue;
            }
        };

        let root: Value = if clean.ends_with(".json") {
            match serde_json::from_str(&raw) {
                Ok(v) => v,
                Err(e) => {
                    warnings.push(format!("Invalid OpenAPI JSON {rel}: {e}"));
                    continue;
                }
            }
        } else {
            match serde_yaml::from_str::<Value>(&raw) {
                Ok(v) => v,
                Err(e) => {
                    warnings.push(format!("Invalid OpenAPI YAML {rel}: {e}"));
                    continue;
                }
            }
        };

        let info = root.get("info").and_then(Value::as_object);
        let api_title = info
            .and_then(|o| o.get("title"))
            .and_then(Value::as_str)
            .unwrap_or("API Reference")
            .to_string();
        let version_label = info
            .and_then(|o| o.get("version"))
            .and_then(Value::as_str)
            .unwrap_or("1.0.0")
            .to_string();
        let server_url = root
            .get("servers")
            .and_then(Value::as_array)
            .and_then(|arr| arr.first())
            .and_then(|s| s.get("url"))
            .and_then(Value::as_str)
            .unwrap_or("https://api.example.com")
            .trim_end_matches('/')
            .to_string();

        let mut summary_items = Vec::new();

        if let Some(paths_obj) = root.get("paths").and_then(Value::as_object) {
            for (api_path, path_item) in paths_obj {
                let Some(path_map) = path_item.as_object() else {
                    continue;
                };
                let shared_params = path_map
                    .get("parameters")
                    .and_then(Value::as_array)
                    .cloned()
                    .unwrap_or_default();

                for method in ["get", "post", "put", "patch", "delete"] {
                    let Some(op) = path_map.get(method).and_then(Value::as_object) else {
                        continue;
                    };
                    let op_summary = op
                        .get("summary")
                        .and_then(Value::as_str)
                        .or_else(|| op.get("operationId").and_then(Value::as_str))
                        .unwrap_or(api_path)
                        .to_string();
                    let op_desc = op
                        .get("description")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .to_string();
                    let tag = op
                        .get("tags")
                        .and_then(Value::as_array)
                        .and_then(|t| t.first())
                        .and_then(Value::as_str)
                        .unwrap_or("Endpoints")
                        .to_string();

                    let base_slug = format!("api-reference/{}-{}", method, slugify(api_path));
                    let mut final_slug = base_slug.clone();
                    let mut n = 2;
                    while !used_slugs.insert(final_slug.clone()) {
                        final_slug = format!("{base_slug}-{n}");
                        n += 1;
                    }

                    let page = render_endpoint_page(
                        &root,
                        &server_url,
                        method,
                        api_path,
                        &op_summary,
                        &op_desc,
                        &tag,
                        &final_slug,
                        op,
                        &shared_params,
                    );
                    summary_items.push(EndpointSummaryItem {
                        method: method.to_ascii_uppercase(),
                        path: api_path.clone(),
                        title: op_summary,
                        slug: final_slug,
                        tag,
                    });
                    pages.push(page);
                }
            }
        }

        summaries.push(OpenApiSpecSummary {
            source_path: rel.clone(),
            title: api_title,
            version_label,
            server_url,
            endpoint_count: summary_items.len(),
            endpoints: summary_items,
        });
    }

    (summaries, pages)
}

#[allow(clippy::too_many_arguments)]
fn render_endpoint_page(
    root: &Value,
    server_url: &str,
    method: &str,
    api_path: &str,
    summary: &str,
    description: &str,
    tag: &str,
    slug: &str,
    op: &Map<String, Value>,
    shared_params: &[Value],
) -> OpenApiEndpointPage {
    let method_upper = method.to_ascii_uppercase();
    let method_lower = method.to_ascii_lowercase();
    let url_path = format!("/{slug}/");

    let mut all_params = shared_params.to_vec();
    if let Some(op_params) = op.get("parameters").and_then(Value::as_array) {
        all_params.extend(op_params.iter().cloned());
    }

    let mut html = String::new();
    let mut headings = Vec::new();

    html.push_str(&format!(
        "<div class=\"pd-api-endpoint\"><div class=\"pd-api-header\"><span class=\"pd-method-badge pd-method-{method_lower}\">{method_upper}</span><code class=\"pd-api-path\">{}</code></div>",
        encode_text(api_path)
    ));

    // Security section
    let security_schemes = extract_security_names(root, op);
    if !security_schemes.is_empty() {
        headings.push(HeadingItem {
            level: 2,
            id: "authentication".to_string(),
            text: "Authentication".to_string(),
        });
        html.push_str("<h2 id=\"authentication\">Authentication</h2>");
        html.push_str("<ul>");
        for sec in &security_schemes {
            html.push_str(&format!("<li><code>{}</code></li>", encode_text(sec)));
        }
        html.push_str("</ul>");
    }

    // Parameters table
    if !all_params.is_empty() {
        headings.push(HeadingItem {
            level: 2,
            id: "parameters".to_string(),
            text: "Parameters".to_string(),
        });
        html.push_str("<h2 id=\"parameters\">Parameters</h2>");
        html.push_str("<table><thead><tr><th>Name</th><th>In</th><th>Type</th><th>Required</th><th>Description</th></tr></thead><tbody>");
        for p in &all_params {
            let resolved = resolve_value(root, p, &mut HashSet::new(), 0);
            let name = resolved.get("name").and_then(Value::as_str).unwrap_or("-");
            let loc = resolved.get("in").and_then(Value::as_str).unwrap_or("query");
            let req = if resolved.get("required").and_then(Value::as_bool).unwrap_or(false) {
                "Yes"
            } else {
                "No"
            };
            let ptype = resolved
                .get("schema")
                .and_then(|s| s.get("type"))
                .and_then(Value::as_str)
                .unwrap_or("string");
            let desc = resolved
                .get("description")
                .and_then(Value::as_str)
                .unwrap_or("");
            html.push_str(&format!(
                "<tr><td><code>{}</code></td><td>{}</td><td><code>{}</code></td><td>{}</td><td>{}</td></tr>",
                encode_text(name),
                encode_text(loc),
                encode_text(ptype),
                req,
                encode_text(desc)
            ));
        }
        html.push_str("</tbody></table>");
    }

    // Request Body
    let mut req_example_json = None;
    if let Some(req_body) = op.get("requestBody") {
        let resolved_rb = resolve_value(root, req_body, &mut HashSet::new(), 0);
        if let Some(schema) = resolved_rb
            .get("content")
            .and_then(|c| c.get("application/json"))
            .and_then(|j| j.get("schema"))
        {
            headings.push(HeadingItem {
                level: 2,
                id: "request-body".to_string(),
                text: "Request Body".to_string(),
            });
            html.push_str("<h2 id=\"request-body\">Request Body</h2>");
            html.push_str(&render_schema_table(root, schema));

            let example = resolved_rb
                .get("content")
                .and_then(|c| c.get("application/json"))
                .and_then(|j| j.get("example"))
                .cloned()
                .unwrap_or_else(|| build_example_json(root, schema, &mut HashSet::new(), 0));
            let pretty = serde_json::to_string_pretty(&example).unwrap_or_else(|_| "{}".to_string());
            req_example_json = Some(pretty.clone());
            html.push_str(&render_code_block(&pretty, "json title=\"Request Example\""));
        }
    }

    // Responses
    if let Some(responses) = op.get("responses").and_then(Value::as_object) {
        headings.push(HeadingItem {
            level: 2,
            id: "responses".to_string(),
            text: "Responses".to_string(),
        });
        html.push_str("<h2 id=\"responses\">Responses</h2>");
        for (status, resp_val) in responses {
            let resolved_resp = resolve_value(root, resp_val, &mut HashSet::new(), 0);
            let rdesc = resolved_resp
                .get("description")
                .and_then(Value::as_str)
                .unwrap_or("Response");
            html.push_str(&format!(
                "<h3><code>{}</code> — {}</h3>",
                encode_text(status),
                encode_text(rdesc)
            ));
            if let Some(schema) = resolved_resp
                .get("content")
                .and_then(|c| c.get("application/json"))
                .and_then(|j| j.get("schema"))
            {
                html.push_str(&render_schema_table(root, schema));
                let ex = resolved_resp
                    .get("content")
                    .and_then(|c| c.get("application/json"))
                    .and_then(|j| j.get("example"))
                    .cloned()
                    .unwrap_or_else(|| build_example_json(root, schema, &mut HashSet::new(), 0));
                let pretty = serde_json::to_string_pretty(&ex).unwrap_or_else(|_| "{}".to_string());
                html.push_str(&render_code_block(
                    &pretty,
                    &format!("json title=\"{status} Response\""),
                ));
            }
        }
    }

    // Multi-language Code Examples
    headings.push(HeadingItem {
        level: 2,
        id: "code-examples".to_string(),
        text: "Code Examples".to_string(),
    });
    html.push_str("<h2 id=\"code-examples\">Code Examples</h2>");
    html.push_str(&render_multilang_snippets(
        server_url,
        &method_upper,
        api_path,
        req_example_json.as_deref(),
    ));
    html.push_str("</div>");

    let sanitized = sanitize_html(&html);
    let plain = strip_html_for_index(&sanitized);
    let chunk = SearchChunk {
        page_path: url_path.clone(),
        anchor: String::new(),
        title: format!("{method_upper} {api_path} — {summary}"),
        heading_path: format!("API Reference > {tag} > {summary}"),
        chunk_type: "openapi_endpoint".to_string(),
        content_text: plain.chars().take(3500).collect(),
    };

    let raw_markdown = format!(
        "# {summary}\n\n`{method_upper} {api_path}`\n\n{description}\n"
    );

    OpenApiEndpointPage {
        slug: slug.to_string(),
        url_path,
        method: method_upper,
        path: api_path.to_string(),
        title: summary.to_string(),
        summary: summary.to_string(),
        description: description.to_string(),
        tag: tag.to_string(),
        html: sanitized,
        raw_markdown,
        headings,
        search_chunks: vec![chunk],
    }
}

fn extract_security_names(root: &Value, op: &Map<String, Value>) -> Vec<String> {
    let mut names = Vec::new();
    let sec_arr = op
        .get("security")
        .and_then(Value::as_array)
        .or_else(|| root.get("security").and_then(Value::as_array));
    if let Some(arr) = sec_arr {
        for item in arr {
            if let Some(obj) = item.as_object() {
                for key in obj.keys() {
                    names.push(key.clone());
                }
            }
        }
    }
    names
}

pub fn resolve_value(
    root: &Value,
    val: &Value,
    visited: &mut HashSet<String>,
    depth: usize,
) -> Value {
    if depth > 8 {
        return json!({ "type": "object", "description": "Max schema depth reached" });
    }
    if let Some(ref_str) = val.get("$ref").and_then(Value::as_str) {
        if !visited.insert(ref_str.to_string()) {
            return json!({ "type": "object", "description": format!("Circular reference to {ref_str}") });
        }
        let resolved = lookup_pointer(root, ref_str)
            .map(|target| resolve_value(root, target, visited, depth + 1))
            .unwrap_or_else(|| json!({ "type": "object" }));
        visited.remove(ref_str);
        return resolved;
    }
    val.clone()
}

fn lookup_pointer<'a>(root: &'a Value, pointer: &str) -> Option<&'a Value> {
    let path = pointer.strip_prefix("#/")?;
    let mut cur = root;
    for seg in path.split('/') {
        let unescaped = seg.replace("~1", "/").replace("~0", "~");
        cur = cur.get(&unescaped)?;
    }
    Some(cur)
}

fn render_schema_table(root: &Value, schema: &Value) -> String {
    let resolved = resolve_value(root, schema, &mut HashSet::new(), 0);
    let props = resolved.get("properties").and_then(Value::as_object);
    let required: HashSet<String> = resolved
        .get("required")
        .and_then(Value::as_array)
        .map(|a| {
            a.iter()
                .filter_map(Value::as_str)
                .map(ToString::to_string)
                .collect()
        })
        .unwrap_or_default();

    let Some(props_map) = props else {
        let stype = resolved.get("type").and_then(Value::as_str).unwrap_or("object");
        return format!("<p>Schema type: <code>{}</code></p>", encode_text(stype));
    };

    let mut out = String::from(
        "<div class=\"pd-schema-tree\"><table><thead><tr><th>Field</th><th>Type</th><th>Required</th><th>Description</th></tr></thead><tbody>",
    );
    for (field, prop_val) in props_map {
        let p_res = resolve_value(root, prop_val, &mut HashSet::new(), 1);
        let ftype = p_res.get("type").and_then(Value::as_str).unwrap_or("object");
        let desc = p_res.get("description").and_then(Value::as_str).unwrap_or("");
        let req = if required.contains(field) { "Yes" } else { "No" };
        out.push_str(&format!(
            "<tr><td><code>{}</code></td><td><code>{}</code></td><td>{}</td><td>{}</td></tr>",
            encode_text(field),
            encode_text(ftype),
            req,
            encode_text(desc)
        ));
    }
    out.push_str("</tbody></table></div>");
    out
}

fn build_example_json(
    root: &Value,
    schema: &Value,
    visited: &mut HashSet<String>,
    depth: usize,
) -> Value {
    if depth > 6 {
        return json!({});
    }
    if let Some(ref_str) = schema.get("$ref").and_then(Value::as_str) {
        if !visited.insert(ref_str.to_string()) {
            return json!("<circular>");
        }
        let res = lookup_pointer(root, ref_str)
            .map(|target| build_example_json(root, target, visited, depth + 1))
            .unwrap_or_else(|| json!({}));
        visited.remove(ref_str);
        return res;
    }

    if let Some(ex) = schema.get("example") {
        return ex.clone();
    }

    match schema.get("type").and_then(Value::as_str).unwrap_or("object") {
        "string" => {
            if let Some(en) = schema.get("enum").and_then(Value::as_array).and_then(|a| a.first()) {
                en.clone()
            } else {
                json!("string")
            }
        }
        "integer" | "number" => json!(42),
        "boolean" => json!(true),
        "array" => {
            let item = schema
                .get("items")
                .map(|it| build_example_json(root, it, visited, depth + 1))
                .unwrap_or_else(|| json!("item"));
            json!([item])
        }
        _ => {
            let mut obj = Map::new();
            if let Some(props) = schema.get("properties").and_then(Value::as_object) {
                for (k, v) in props {
                    obj.insert(k.clone(), build_example_json(root, v, visited, depth + 1));
                }
            }
            Value::Object(obj)
        }
    }
}

fn render_multilang_snippets(
    server_url: &str,
    method: &str,
    path: &str,
    body_json: Option<&str>,
) -> String {
    let full_url = format!("{server_url}{path}");
    let curl = if let Some(b) = body_json {
        format!(
            "curl -X {method} \"{full_url}\" \\\n  -H \"Authorization: Bearer dy_live_xxx\" \\\n  -H \"Content-Type: application/json\" \\\n  -d '{b}'"
        )
    } else {
        format!(
            "curl -X {method} \"{full_url}\" \\\n  -H \"Authorization: Bearer dy_live_xxx\""
        )
    };

    let ts = if let Some(b) = body_json {
        format!(
            "const res = await fetch(\"{full_url}\", {{\n  method: \"{method}\",\n  headers: {{\n    Authorization: \"Bearer dy_live_xxx\",\n    \"Content-Type\": \"application/json\",\n  }},\n  body: JSON.stringify({b}),\n}});\nconst data = await res.json();"
        )
    } else {
        format!(
            "const res = await fetch(\"{full_url}\", {{\n  method: \"{method}\",\n  headers: {{ Authorization: \"Bearer dy_live_xxx\" }},\n}});\nconst data = await res.json();"
        )
    };

    let go = format!(
        "req, _ := http.NewRequest(\"{method}\", \"{full_url}\", nil)\nreq.Header.Set(\"Authorization\", \"Bearer dy_live_xxx\")\nresp, err := http.DefaultClient.Do(req)"
    );

    let py = format!(
        "import requests\n\nresp = requests.request(\n    \"{method}\",\n    \"{full_url}\",\n    headers={{\"Authorization\": \"Bearer dy_live_xxx\"}},\n)\nprint(resp.json())"
    );

    let langs = [
        ("cURL", "bash", curl),
        ("TypeScript", "typescript", ts),
        ("Go", "go", go),
        ("Python", "python", py),
    ];

    let mut buttons = String::new();
    let mut panels = String::new();
    let uid = slugify(&format!("{method}-{path}"));
    for (idx, (label, lang, code)) in langs.iter().enumerate() {
        let tab_id = format!("pd-api-tab-{uid}-{idx}");
        let panel_id = format!("pd-api-panel-{uid}-{idx}");
        let selected = if idx == 0 { "true" } else { "false" };
        let active_cls = if idx == 0 { " is-active" } else { "" };
        let hidden_attr = if idx == 0 { "" } else { " hidden=\"until-found\"" };
        let rendered_code = render_code_block(code, lang);
        buttons.push_str(&format!(
            "<button type=\"button\" role=\"tab\" id=\"{tab_id}\" class=\"pd-tab-btn{active_cls}\" aria-selected=\"{selected}\" aria-controls=\"{panel_id}\" data-tab-id=\"{panel_id}\">{label}</button>"
        ));
        panels.push_str(&format!(
            "<div role=\"tabpanel\" id=\"{panel_id}\" class=\"pd-tab-panel\" aria-labelledby=\"{tab_id}\"{hidden_attr}><div class=\"pd-tab-inner pd-tab-code\">{rendered_code}</div></div>"
        ));
    }
    format!(
        "<div class=\"pd-tabs pd-code-group\" data-pd-tabs=\"true\"><div class=\"pd-tablist\" role=\"tablist\">{buttons}</div><div class=\"pd-tabpanels\">{panels}</div></div>"
    )
}

pub fn group_endpoints_by_tag(pages: &[OpenApiEndpointPage]) -> BTreeMap<String, Vec<&OpenApiEndpointPage>> {
    let mut map: BTreeMap<String, Vec<&OpenApiEndpointPage>> = BTreeMap::new();
    for p in pages {
        map.entry(p.tag.clone()).or_default().push(p);
    }
    map
}
