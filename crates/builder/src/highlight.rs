use html_escape::encode_text;
use std::collections::HashSet;

#[derive(Debug, Default)]
pub struct CodeBlockMeta {
    pub lang: String,
    pub title: Option<String>,
    pub highlighted_lines: HashSet<usize>,
}

pub fn parse_info_string(info: &str) -> CodeBlockMeta {
    let mut meta = CodeBlockMeta::default();
    let trimmed = info.trim();
    if trimmed.is_empty() {
        meta.lang = "text".to_string();
        return meta;
    }

    let mut parts = trimmed.split_whitespace();
    if let Some(first) = parts.next() {
        // Handle e.g. ts{1,3-5}
        if let Some((lang_part, brace)) = first.split_once('{') {
            meta.lang = normalize_lang(lang_part);
            parse_line_ranges(brace.trim_end_matches('}'), &mut meta.highlighted_lines);
        } else {
            meta.lang = normalize_lang(first);
        }
    }

    // Parse title="..." or filename="..." and {1,2-4}
    let rest = trimmed;
    for key in ["title=\"", "filename=\""] {
        if let Some(start) = rest.find(key) {
            let after = &rest[start + key.len()..];
            if let Some(end) = after.find('"') {
                meta.title = Some(after[..end].to_string());
                break;
            }
        }
    }
    if let Some(b_start) = rest.find('{') {
        if let Some(b_end) = rest[b_start + 1..].find('}') {
            let range_str = &rest[b_start + 1..b_start + 1 + b_end];
            parse_line_ranges(range_str, &mut meta.highlighted_lines);
        }
    }

    meta
}

fn parse_line_ranges(raw: &str, out: &mut HashSet<usize>) {
    for part in raw.split(',') {
        let p = part.trim();
        if let Some((a, b)) = p.split_once('-') {
            if let (Ok(start), Ok(end)) = (a.trim().parse::<usize>(), b.trim().parse::<usize>()) {
                for n in start..=end.min(start.saturating_add(500)) {
                    out.insert(n);
                }
            }
        } else if let Ok(n) = p.parse::<usize>() {
            out.insert(n);
        }
    }
}

fn normalize_lang(raw: &str) -> String {
    match raw.to_ascii_lowercase().as_str() {
        "ts" | "tsx" | "typescript" => "typescript".to_string(),
        "js" | "jsx" | "javascript" | "mjs" => "javascript".to_string(),
        "py" | "python" => "python".to_string(),
        "rs" | "rust" => "rust".to_string(),
        "go" | "golang" => "go".to_string(),
        "sh" | "bash" | "zsh" | "shell" | "curl" => "bash".to_string(),
        "yml" | "yaml" => "yaml".to_string(),
        "json" | "jsonc" => "json".to_string(),
        "sql" | "postgres" => "sql".to_string(),
        "html" | "xml" | "mdx" => "html".to_string(),
        "css" => "css".to_string(),
        "http" => "http".to_string(),
        "" => "text".to_string(),
        other => other.to_string(),
    }
}

pub fn render_code_block(code: &str, info: &str) -> String {
    let meta = parse_info_string(info);
    let trimmed = code.trim_end_matches('\n');
    let lines: Vec<&str> = if trimmed.is_empty() {
        vec![""]
    } else {
        trimmed.split('\n').collect()
    };

    let mut body = String::new();
    for (idx, line) in lines.iter().enumerate() {
        let line_no = idx + 1;
        let hl_class = if meta.highlighted_lines.contains(&line_no) {
            " pd-line-hl"
        } else {
            ""
        };
        let highlighted = highlight_line(line, &meta.lang);
        body.push_str(&format!(
            "<span class=\"pd-line{hl_class}\"><span class=\"pd-ln\">{line_no}</span><span class=\"pd-lc\">{highlighted}</span></span>\n"
        ));
    }

    let label = meta
        .title
        .as_deref()
        .unwrap_or_else(|| display_lang(&meta.lang));
    let escaped_label = encode_text(label);
    let escaped_lang = encode_text(&meta.lang);
    let escaped_raw = encode_text(trimmed);

    format!(
        "<div class=\"pd-code-block\" data-lang=\"{escaped_lang}\"><div class=\"pd-code-head\"><span class=\"pd-code-title\">{escaped_label}</span><button type=\"button\" class=\"pd-copy-btn\" data-copy=\"{escaped_raw}\" aria-label=\"Copy code\">Copy</button></div><pre class=\"pd-pre\"><code class=\"language-{escaped_lang}\">{body}</code></pre></div>"
    )
}

fn display_lang(lang: &str) -> &str {
    match lang {
        "typescript" => "TypeScript",
        "javascript" => "JavaScript",
        "python" => "Python",
        "rust" => "Rust",
        "go" => "Go",
        "bash" => "Shell",
        "yaml" => "YAML",
        "json" => "JSON",
        "sql" => "SQL",
        "html" => "HTML / MDX",
        "css" => "CSS",
        "http" => "HTTP",
        _ => "Text",
    }
}

pub fn highlight_line(line: &str, lang: &str) -> String {
    if lang == "text" {
        return encode_text(line).to_string();
    }
    let chars: Vec<char> = line.chars().collect();
    let mut out = String::with_capacity(line.len() + 32);
    let mut i = 0;

    while i < chars.len() {
        let ch = chars[i];

        // Comments: // or # (for bash/python/yaml)
        if ch == '/' && i + 1 < chars.len() && chars[i + 1] == '/' {
            let rest: String = chars[i..].iter().collect();
            out.push_str(&format!("<span class=\"tok-com\">{}</span>", encode_text(&rest)));
            break;
        }
        if ch == '#' && matches!(lang, "bash" | "python" | "yaml") {
            let rest: String = chars[i..].iter().collect();
            out.push_str(&format!("<span class=\"tok-com\">{}</span>", encode_text(&rest)));
            break;
        }
        if ch == '-' && i + 1 < chars.len() && chars[i + 1] == '-' && lang == "sql" {
            let rest: String = chars[i..].iter().collect();
            out.push_str(&format!("<span class=\"tok-com\">{}</span>", encode_text(&rest)));
            break;
        }

        // Strings: ", ', `
        if ch == '"' || ch == '\'' || ch == '`' {
            let quote = ch;
            let start = i;
            i += 1;
            while i < chars.len() {
                if chars[i] == '\\' && i + 1 < chars.len() {
                    i += 2;
                    continue;
                }
                if chars[i] == quote {
                    i += 1;
                    break;
                }
                i += 1;
            }
            let s: String = chars[start..i].iter().collect();
            // Detect JSON/YAML key before colon
            let is_key = quote == '"' && chars[i..].iter().find(|c| !c.is_whitespace()) == Some(&':');
            let cls = if is_key { "tok-key" } else { "tok-str" };
            out.push_str(&format!("<span class=\"{cls}\">{}</span>", encode_text(&s)));
            continue;
        }

        // Numbers
        if ch.is_ascii_digit()
            && (i == 0 || (!chars[i - 1].is_ascii_alphanumeric() && chars[i - 1] != '_'))
        {
            let start = i;
            while i < chars.len() && (chars[i].is_ascii_alphanumeric() || chars[i] == '.') {
                i += 1;
            }
            let num: String = chars[start..i].iter().collect();
            out.push_str(&format!("<span class=\"tok-num\">{}</span>", encode_text(&num)));
            continue;
        }

        // Identifiers / Keywords
        if ch.is_ascii_alphabetic() || ch == '_' {
            let start = i;
            while i < chars.len() && (chars[i].is_ascii_alphanumeric() || chars[i] == '_' || chars[i] == '-') {
                if chars[i] == '-' && !matches!(lang, "yaml" | "css" | "bash" | "http") {
                    break;
                }
                i += 1;
            }
            let word: String = chars[start..i].iter().collect();
            let next_non_ws = chars[i..].iter().find(|c| !c.is_whitespace());
            if lang == "yaml" && next_non_ws == Some(&':') {
                out.push_str(&format!("<span class=\"tok-key\">{}</span>", encode_text(&word)));
            } else if is_keyword(&word, lang) {
                out.push_str(&format!("<span class=\"tok-kw\">{}</span>", encode_text(&word)));
            } else if word.chars().next().is_some_and(|c| c.is_ascii_uppercase()) {
                out.push_str(&format!("<span class=\"tok-typ\">{}</span>", encode_text(&word)));
            } else if next_non_ws == Some(&'(') {
                out.push_str(&format!("<span class=\"tok-fn\">{}</span>", encode_text(&word)));
            } else {
                out.push_str(&encode_text(&word));
            }
            continue;
        }

        // Punctuation/other
        let mut buf = [0u8; 4];
        let s = ch.encode_utf8(&mut buf);
        out.push_str(&encode_text(s));
        i += 1;
    }
    out
}

fn is_keyword(word: &str, lang: &str) -> bool {
    match lang {
        "typescript" | "javascript" => matches!(
            word,
            "import"
                | "from"
                | "export"
                | "default"
                | "const"
                | "let"
                | "var"
                | "function"
                | "async"
                | "await"
                | "return"
                | "if"
                | "else"
                | "for"
                | "while"
                | "type"
                | "interface"
                | "true"
                | "false"
                | "null"
                | "new"
                | "try"
                | "catch"
                | "throw"
        ),
        "go" => matches!(
            word,
            "package"
                | "import"
                | "func"
                | "return"
                | "if"
                | "else"
                | "for"
                | "range"
                | "type"
                | "struct"
                | "interface"
                | "var"
                | "const"
                | "defer"
                | "go"
                | "select"
                | "switch"
                | "case"
                | "true"
                | "false"
                | "nil"
                | "err"
        ),
        "rust" => matches!(
            word,
            "use"
                | "mod"
                | "pub"
                | "fn"
                | "let"
                | "mut"
                | "const"
                | "struct"
                | "enum"
                | "impl"
                | "trait"
                | "match"
                | "if"
                | "else"
                | "for"
                | "in"
                | "while"
                | "return"
                | "async"
                | "await"
                | "true"
                | "false"
                | "Some"
                | "None"
                | "Ok"
                | "Err"
        ),
        "python" => matches!(
            word,
            "import"
                | "from"
                | "def"
                | "async"
                | "await"
                | "return"
                | "if"
                | "elif"
                | "else"
                | "for"
                | "in"
                | "with"
                | "as"
                | "class"
                | "True"
                | "False"
                | "None"
                | "try"
                | "except"
        ),
        "sql" => matches!(
            word.to_ascii_uppercase().as_str(),
            "SELECT"
                | "FROM"
                | "WHERE"
                | "INSERT"
                | "INTO"
                | "VALUES"
                | "UPDATE"
                | "SET"
                | "DELETE"
                | "CREATE"
                | "TABLE"
                | "INDEX"
                | "AND"
                | "OR"
                | "NOT"
                | "NULL"
                | "PRIMARY"
                | "KEY"
                | "REFERENCES"
                | "JOIN"
                | "ON"
                | "ORDER"
                | "BY"
                | "LIMIT"
        ),
        "bash" => matches!(
            word,
            "curl" | "export" | "if" | "then" | "fi" | "for" | "do" | "done" | "echo" | "cd" | "pnpm" | "go" | "cargo" | "docker"
        ),
        "json" | "yaml" => matches!(word, "true" | "false" | "null"),
        "http" => matches!(word, "GET" | "POST" | "PUT" | "PATCH" | "DELETE" | "HTTP/1.1" | "HTTP/2"),
        _ => false,
    }
}
