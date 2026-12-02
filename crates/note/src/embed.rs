//! Pure URL recognition, canonicalization, and OpenGraph parsing for `BlockKind::Embed`.

use std::sync::LazyLock;

use regex::Regex;
use vibevalley_protocol::{EmbedKind, EmbedMeta};

static META_TAG: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?is)<meta\s+[^>]*>").expect("meta tag regex"));
static LINK_TAG: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?is)<link\s+[^>]*>").expect("link tag regex"));
static ATTR_PAIR: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r#"(?is)([a-zA-Z0-9_:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+))"#).expect("html attr regex"));
static TITLE_TAG: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?is)<title[^>]*>(.*?)</title>").expect("title tag regex"));
static ENTITY_DEC: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"&(amp|lt|gt|quot|#39|apos|nbsp);").expect("entity regex"));
static ENTITY_NUM: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"&#(x[0-9a-fA-F]+|[0-9]+);").expect("numeric entity regex"));
static BVID_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\b(BV[0-9A-Za-z]{8,16})\b").expect("bvid regex"));

const GITHUB_RESERVED: &[&str] = &[
    "about",
    "account",
    "collections",
    "contact",
    "explore",
    "features",
    "issues",
    "login",
    "marketplace",
    "new",
    "notifications",
    "orgs",
    "pricing",
    "pulls",
    "search",
    "security",
    "settings",
    "signup",
    "sponsors",
    "topics",
    "trending",
];

/// Parses a URL string and returns normalized offline metadata (`YouTube`, `Bilibili`, `Twitter`, `GitHub`, `Figma`, or `Web`).
pub fn parse_embed_url(raw_url: &str) -> Result<EmbedMeta, String> {
    let parsed = url::Url::parse(raw_url.trim()).map_err(|e| format!("invalid embed url: {e}"))?;
    if !matches!(parsed.scheme(), "http" | "https") {
        return Err("embed url must use http or https".to_owned());
    }
    let host = parsed
        .host_str()
        .map(str::to_ascii_lowercase)
        .filter(|h| !h.is_empty())
        .ok_or_else(|| "embed url must include a host".to_owned())?;

    if is_youtube_host(&host) {
        return Ok(parse_youtube(&parsed, &host));
    }
    if is_bilibili_host(&host) {
        return Ok(parse_bilibili(&parsed, &host));
    }
    if is_twitter_host(&host) {
        return Ok(parse_twitter(&parsed, &host));
    }
    if is_github_host(&host) {
        return Ok(parse_github(&parsed, &host));
    }
    if is_figma_host(&host) {
        return Ok(parse_figma(&parsed, &host));
    }

    Ok(EmbedMeta {
        provider: EmbedKind::Web,
        canonical_url: parsed.to_string(),
        embed_url: None,
        title: None,
        description: None,
        author_name: None,
        author_handle: None,
        avatar_url: None,
        site_name: Some(host.clone()),
        thumbnail_url: None,
        favicon_url: Some(format!("{}://{}/favicon.ico", parsed.scheme(), host)),
        published_at: None,
        duration_secs: None,
        start_secs: None,
        page_num: None,
        bvid: None,
        stats_label: None,
    })
}

/// Parses OpenGraph / Twitter Card / HTML metadata from an HTML document, resolving relative URLs against `base_url`.
pub fn parse_opengraph_html(base_url: &str, html: &str) -> Result<EmbedMeta, String> {
    let mut meta = parse_embed_url(base_url)?;
    enrich_embed_from_html(&mut meta, base_url, html);
    Ok(meta)
}

/// Enriches an existing [`EmbedMeta`] with OpenGraph, Twitter Card, `<title>`, and `<link rel="icon">` fields from `html`.
pub fn enrich_embed_from_html(meta: &mut EmbedMeta, base_url: &str, html: &str) {
    let base = url::Url::parse(base_url).ok().or_else(|| url::Url::parse(&meta.canonical_url).ok());

    let mut meta_map: Vec<(String, String)> = Vec::new();
    for tag_match in META_TAG.find_iter(html) {
        let mut key: Option<String> = None;
        let mut content: Option<String> = None;
        for cap in ATTR_PAIR.captures_iter(tag_match.as_str()) {
            let attr_name = cap[1].to_ascii_lowercase();
            let val = cap.get(2).or_else(|| cap.get(3)).or_else(|| cap.get(4)).map(|m| m.as_str()).unwrap_or("");
            if attr_name == "property" || attr_name == "name" {
                key = Some(val.trim().to_ascii_lowercase());
            } else if attr_name == "content" {
                content = Some(decode_entities(val));
            }
        }
        if let (Some(k), Some(v)) = (key, content)
            && !v.trim().is_empty()
        {
            meta_map.push((k, v));
        }
    }

    let find_meta = |keys: &[&str]| -> Option<String> {
        for &k in keys {
            if let Some((_, v)) = meta_map.iter().find(|(mk, _)| mk == k) {
                return Some(v.clone());
            }
        }
        None
    };

    let html_title = TITLE_TAG
        .captures(html)
        .and_then(|c| c.get(1))
        .map(|m| decode_entities(m.as_str()))
        .filter(|s| !s.is_empty());

    if let Some(title) = find_meta(&["og:title", "twitter:title"]).or(html_title) {
        meta.title = Some(truncate_clean(&title, 240));
    }
    if let Some(desc) = find_meta(&["og:description", "twitter:description", "description"]) {
        meta.description = Some(truncate_clean(&desc, 500));
    }
    if let Some(site) = find_meta(&["og:site_name"]) {
        meta.site_name = Some(truncate_clean(&site, 80));
    }
    if let Some(author) = find_meta(&["author", "article:author", "twitter:creator"]) {
        if author.starts_with('@') && meta.author_handle.is_none() {
            meta.author_handle = Some(truncate_clean(&author, 80));
        } else if meta.author_name.is_none() {
            meta.author_name = Some(truncate_clean(&author, 120));
        }
    }
    if let Some(published) = find_meta(&["article:published_time", "og:updated_time", "pubdate", "date"])
        && meta.published_at.is_none()
    {
        meta.published_at = Some(truncate_clean(&published, 64));
    }
    if let Some(raw_img) = find_meta(&["og:image", "og:image:secure_url", "twitter:image", "twitter:image:src"])
        && let Some(resolved) = resolve_http_url(base.as_ref(), &raw_img)
    {
        meta.thumbnail_url = Some(resolved);
    }

    let mut favicon: Option<String> = None;
    let mut canonical_link: Option<String> = None;
    for tag_match in LINK_TAG.find_iter(html) {
        let mut rel: Option<String> = None;
        let mut href: Option<String> = None;
        for cap in ATTR_PAIR.captures_iter(tag_match.as_str()) {
            let attr_name = cap[1].to_ascii_lowercase();
            let val = cap.get(2).or_else(|| cap.get(3)).or_else(|| cap.get(4)).map(|m| m.as_str()).unwrap_or("");
            if attr_name == "rel" {
                rel = Some(val.trim().to_ascii_lowercase());
            } else if attr_name == "href" {
                href = Some(decode_entities(val));
            }
        }
        if let (Some(r), Some(h)) = (rel, href)
            && !h.is_empty()
        {
            let tokens: Vec<&str> = r.split_whitespace().collect();
            if tokens.contains(&"icon") || r == "shortcut icon" || tokens.contains(&"apple-touch-icon") {
                if favicon.is_none() || tokens.contains(&"icon") {
                    favicon = resolve_http_url(base.as_ref(), &h);
                }
            } else if tokens.contains(&"canonical") && canonical_link.is_none() {
                canonical_link = resolve_http_url(base.as_ref(), &h);
            }
        }
    }
    if let Some(icon_url) = favicon {
        meta.favicon_url = Some(icon_url);
    }

    if meta.provider == EmbedKind::Bilibili && meta.bvid.is_none() {
        let candidate = find_meta(&["og:url"]).or(canonical_link);
        if let Some(url_str) = candidate
            && let Some(cap) = BVID_RE.captures(&url_str)
        {
            let bvid = cap[1].to_owned();
            let page = meta.page_num.unwrap_or(1);
            let start = meta.start_secs.unwrap_or(0);
            meta.embed_url = Some(format!(
                "https://player.bilibili.com/player.html?bvid={bvid}&page={page}&t={start}&high_quality=1&autoplay=0"
            ));
            meta.bvid = Some(bvid);
        }
    }
}

fn is_youtube_host(host: &str) -> bool {
    host == "youtu.be" || host == "youtube.com" || host.ends_with(".youtube.com") || host == "youtube-nocookie.com" || host.ends_with(".youtube-nocookie.com")
}

fn is_bilibili_host(host: &str) -> bool {
    host == "bilibili.com" || host.ends_with(".bilibili.com") || host == "b23.tv"
}

fn is_twitter_host(host: &str) -> bool {
    host == "x.com" || host.ends_with(".x.com") || host == "twitter.com" || host.ends_with(".twitter.com")
}

fn is_github_host(host: &str) -> bool {
    host == "github.com" || host.ends_with(".github.com")
}

fn is_figma_host(host: &str) -> bool {
    host == "figma.com" || host.ends_with(".figma.com")
}

fn parse_youtube(parsed: &url::Url, host: &str) -> EmbedMeta {
    let segs: Vec<&str> = parsed.path_segments().map(|s| s.filter(|p| !p.is_empty()).collect()).unwrap_or_default();
    let video_id = if host == "youtu.be" {
        segs.first().copied()
    } else if segs.first() == Some(&"watch") {
        None
    } else if matches!(segs.first(), Some(&"shorts" | &"embed" | &"live" | &"v")) {
        segs.get(1).copied()
    } else {
        None
    }
    .map(str::to_owned)
    .or_else(|| query_param(parsed, "v"));

    let video_id = video_id.filter(|id| is_valid_youtube_id(id));
    let start_secs = query_param(parsed, "t")
        .or_else(|| query_param(parsed, "start"))
        .and_then(|raw| parse_time_offset_secs(&raw));

    let (canonical_url, embed_url, thumbnail_url) = match &video_id {
        Some(id) => {
            let canonical = match start_secs {
                Some(s) if s > 0 => format!("https://www.youtube.com/watch?v={id}&t={s}s"),
                _ => format!("https://www.youtube.com/watch?v={id}"),
            };
            let embed = match start_secs {
                Some(s) if s > 0 => format!("https://www.youtube-nocookie.com/embed/{id}?start={s}"),
                _ => format!("https://www.youtube-nocookie.com/embed/{id}"),
            };
            let thumb = format!("https://i.ytimg.com/vi/{id}/hqdefault.jpg");
            (canonical, Some(embed), Some(thumb))
        }
        None => (parsed.to_string(), None, None),
    };

    EmbedMeta {
        provider: EmbedKind::Youtube,
        canonical_url,
        embed_url,
        title: None,
        description: None,
        author_name: None,
        author_handle: None,
        avatar_url: None,
        site_name: Some("YouTube".to_owned()),
        thumbnail_url,
        favicon_url: Some("https://www.youtube.com/favicon.ico".to_owned()),
        published_at: None,
        duration_secs: None,
        start_secs,
        page_num: None,
        bvid: None,
        stats_label: None,
    }
}

fn parse_bilibili(parsed: &url::Url, _host: &str) -> EmbedMeta {
    let segs: Vec<&str> = parsed.path_segments().map(|s| s.filter(|p| !p.is_empty()).collect()).unwrap_or_default();
    let mut bvid: Option<String> = None;
    let mut aid: Option<String> = None;

    for (idx, seg) in segs.iter().enumerate() {
        if *seg == "video"
            && let Some(id) = segs.get(idx + 1)
        {
            if let Some(cap) = BVID_RE.captures(id) {
                bvid = Some(cap[1].to_owned());
            } else if let Some(rest) = id.strip_prefix("av").or_else(|| id.strip_prefix("AV"))
                && !rest.is_empty()
                && rest.chars().all(|c| c.is_ascii_digit())
            {
                aid = Some(rest.to_owned());
            }
        } else if let Some(cap) = BVID_RE.captures(seg)
            && bvid.is_none()
        {
            bvid = Some(cap[1].to_owned());
        }
    }

    if bvid.is_none()
        && let Some(q_bvid) = query_param(parsed, "bvid")
        && let Some(cap) = BVID_RE.captures(&q_bvid)
    {
        bvid = Some(cap[1].to_owned());
    }
    if aid.is_none()
        && let Some(q_aid) = query_param(parsed, "aid")
        && !q_aid.is_empty()
        && q_aid.chars().all(|c| c.is_ascii_digit())
    {
        aid = Some(q_aid);
    }

    let page_num = query_param(parsed, "p")
        .or_else(|| query_param(parsed, "page"))
        .and_then(|v| v.parse::<u32>().ok())
        .filter(|&p| p >= 1);
    let start_secs = query_param(parsed, "t").and_then(|raw| parse_time_offset_secs(&raw));

    let page = page_num.unwrap_or(1);
    let start = start_secs.unwrap_or(0);

    let (canonical_url, embed_url) = if let Some(bv) = &bvid {
        let mut canon = format!("https://www.bilibili.com/video/{bv}");
        if page_num.is_some_and(|p| p > 1) {
            canon.push_str(&format!("?p={page}"));
        }
        let embed = format!("https://player.bilibili.com/player.html?bvid={bv}&page={page}&t={start}&high_quality=1&autoplay=0");
        (canon, Some(embed))
    } else if let Some(av) = &aid {
        let canon = format!("https://www.bilibili.com/video/av{av}");
        let embed = format!("https://player.bilibili.com/player.html?aid={av}&page={page}&t={start}&high_quality=1&autoplay=0");
        (canon, Some(embed))
    } else {
        (parsed.to_string(), None)
    };

    EmbedMeta {
        provider: EmbedKind::Bilibili,
        canonical_url,
        embed_url,
        title: None,
        description: None,
        author_name: None,
        author_handle: None,
        avatar_url: None,
        site_name: Some("Bilibili".to_owned()),
        thumbnail_url: None,
        favicon_url: Some("https://www.bilibili.com/favicon.ico".to_owned()),
        published_at: None,
        duration_secs: None,
        start_secs,
        page_num,
        bvid,
        stats_label: None,
    }
}

fn parse_twitter(parsed: &url::Url, _host: &str) -> EmbedMeta {
    let segs: Vec<&str> = parsed.path_segments().map(|s| s.filter(|p| !p.is_empty()).collect()).unwrap_or_default();
    let (author_handle, canonical_url) = if segs.len() >= 3 && segs[1] == "status" && segs[2].chars().all(|c| c.is_ascii_digit()) {
        let user = segs[0];
        let id = segs[2];
        let handle = if user == "i" { None } else { Some(format!("@{user}")) };
        (handle, format!("https://x.com/{user}/status/{id}"))
    } else if segs.len() >= 4 && segs[0] == "i" && segs[1] == "web" && segs[2] == "status" && segs[3].chars().all(|c| c.is_ascii_digit()) {
        (None, format!("https://x.com/i/web/status/{}", segs[3]))
    } else {
        (None, parsed.to_string())
    };

    EmbedMeta {
        provider: EmbedKind::Twitter,
        canonical_url,
        embed_url: None,
        title: None,
        description: None,
        author_name: None,
        author_handle,
        avatar_url: None,
        site_name: Some("X".to_owned()),
        thumbnail_url: None,
        favicon_url: Some("https://x.com/favicon.ico".to_owned()),
        published_at: None,
        duration_secs: None,
        start_secs: None,
        page_num: None,
        bvid: None,
        stats_label: None,
    }
}

fn parse_github(parsed: &url::Url, _host: &str) -> EmbedMeta {
    let segs: Vec<&str> = parsed.path_segments().map(|s| s.filter(|p| !p.is_empty()).collect()).unwrap_or_default();
    let title = if segs.len() >= 2 && !GITHUB_RESERVED.contains(&segs[0].to_ascii_lowercase().as_str()) {
        let repo = segs[1].strip_suffix(".git").unwrap_or(segs[1]);
        Some(format!("{}/{repo}", segs[0]))
    } else {
        None
    };

    EmbedMeta {
        provider: EmbedKind::Github,
        canonical_url: parsed.to_string(),
        embed_url: None,
        title,
        description: None,
        author_name: None,
        author_handle: None,
        avatar_url: None,
        site_name: Some("GitHub".to_owned()),
        thumbnail_url: None,
        favicon_url: Some("https://github.com/favicon.ico".to_owned()),
        published_at: None,
        duration_secs: None,
        start_secs: None,
        page_num: None,
        bvid: None,
        stats_label: None,
    }
}

fn parse_figma(parsed: &url::Url, _host: &str) -> EmbedMeta {
    let segs: Vec<&str> = parsed.path_segments().map(|s| s.filter(|p| !p.is_empty()).collect()).unwrap_or_default();
    let title = if segs.len() >= 3 && matches!(segs[0], "file" | "design" | "board" | "proto") {
        let slug = segs[2].replace('-', " ").trim().to_owned();
        (!slug.is_empty()).then_some(slug)
    } else {
        None
    };

    EmbedMeta {
        provider: EmbedKind::Figma,
        canonical_url: parsed.to_string(),
        embed_url: None,
        title,
        description: None,
        author_name: None,
        author_handle: None,
        avatar_url: None,
        site_name: Some("Figma".to_owned()),
        thumbnail_url: None,
        favicon_url: Some("https://static.figma.com/app/icon/1/favicon.png".to_owned()),
        published_at: None,
        duration_secs: None,
        start_secs: None,
        page_num: None,
        bvid: None,
        stats_label: None,
    }
}

fn is_valid_youtube_id(id: &str) -> bool {
    !id.is_empty() && id.len() <= 32 && id.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_')
}

fn query_param(parsed: &url::Url, key: &str) -> Option<String> {
    parsed
        .query_pairs()
        .find(|(k, v)| k == key && !v.trim().is_empty())
        .map(|(_, v)| v.trim().to_owned())
}

/// Parses YouTube/Bilibili timestamp offsets (`"90"`, `"90s"`, `"1m30s"`, `"1h2m3s"`) into seconds.
pub fn parse_time_offset_secs(raw: &str) -> Option<u32> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return None;
    }
    if let Ok(plain) = trimmed.parse::<u32>() {
        return Some(plain);
    }
    let mut total: u64 = 0;
    let mut cur = String::new();
    let mut matched = false;
    for ch in trimmed.chars() {
        if ch.is_ascii_digit() {
            cur.push(ch);
        } else {
            let val: u64 = cur.parse().ok()?;
            cur.clear();
            let mult = match ch {
                'h' | 'H' => 3600,
                'm' | 'M' => 60,
                's' | 'S' => 1,
                _ => return None,
            };
            total = total.saturating_add(val.saturating_mul(mult));
            matched = true;
        }
    }
    if !cur.is_empty() {
        let trailing: u64 = cur.parse().ok()?;
        total = total.saturating_add(trailing);
        matched = true;
    }
    if matched { u32::try_from(total).ok() } else { None }
}

fn resolve_http_url(base: Option<&url::Url>, raw: &str) -> Option<String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return None;
    }
    let resolved = match base {
        Some(b) => b.join(trimmed).ok()?,
        None => url::Url::parse(trimmed).ok()?,
    };
    matches!(resolved.scheme(), "http" | "https").then(|| resolved.to_string())
}

fn decode_entities(raw: &str) -> String {
    let named = ENTITY_DEC.replace_all(raw, |caps: &regex::Captures| match &caps[1] {
        "amp" => "&",
        "lt" => "<",
        "gt" => ">",
        "quot" => "\"",
        "#39" | "apos" => "'",
        _ => " ",
    });
    let numeric = ENTITY_NUM.replace_all(&named, |caps: &regex::Captures| {
        let code_str = &caps[1];
        let code = if let Some(hex) = code_str.strip_prefix('x').or_else(|| code_str.strip_prefix('X')) {
            u32::from_str_radix(hex, 16).ok()
        } else {
            code_str.parse::<u32>().ok()
        };
        code.and_then(char::from_u32).map(|c| c.to_string()).unwrap_or_default()
    });
    numeric.split_whitespace().collect::<Vec<_>>().join(" ")
}

fn truncate_clean(s: &str, max_chars: usize) -> String {
    let trimmed = s.trim();
    let units: Vec<u16> = trimmed.encode_utf16().collect();
    if units.len() > max_chars {
        let prefix: String = char::decode_utf16(units[..max_chars].iter().copied())
            .map(|r| r.unwrap_or('\u{FFFD}'))
            .collect();
        format!("{prefix}…")
    } else {
        trimmed.to_owned()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn youtube_urls_normalize_to_nocookie_embed_with_start_secs_and_thumbnail() {
        let watch = parse_embed_url("https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=1m30s").unwrap();
        assert_eq!(watch.provider, EmbedKind::Youtube);
        assert_eq!(watch.embed_url.as_deref(), Some("https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?start=90"));
        assert_eq!(watch.start_secs, Some(90));
        assert_eq!(watch.thumbnail_url.as_deref(), Some("https://i.ytimg.com/vi/dQw4w9WgXcQ/hqdefault.jpg"));

        let short = parse_embed_url("https://youtu.be/dQw4w9WgXcQ?t=45").unwrap();
        assert_eq!(short.embed_url.as_deref(), Some("https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?start=45"));
        assert_eq!(short.start_secs, Some(45));

        let shorts = parse_embed_url("https://youtube.com/shorts/abc123XYZ_-").unwrap();
        assert_eq!(shorts.embed_url.as_deref(), Some("https://www.youtube-nocookie.com/embed/abc123XYZ_-"));
        assert_eq!(shorts.start_secs, None);
    }

    #[test]
    fn bilibili_urls_extract_bvid_page_and_start_secs() {
        let bili = parse_embed_url("https://www.bilibili.com/video/BV1xx411c7mD/?p=2&t=42").unwrap();
        assert_eq!(bili.provider, EmbedKind::Bilibili);
        assert_eq!(bili.bvid.as_deref(), Some("BV1xx411c7mD"));
        assert_eq!(bili.page_num, Some(2));
        assert_eq!(bili.start_secs, Some(42));
        assert_eq!(
            bili.embed_url.as_deref(),
            Some("https://player.bilibili.com/player.html?bvid=BV1xx411c7mD&page=2&t=42&high_quality=1&autoplay=0")
        );
    }

    #[test]
    fn twitter_github_figma_and_opengraph_html_parse_cleanly() {
        let tw = parse_embed_url("https://twitter.com/vibevalley/status/1899999999999999").unwrap();
        assert_eq!(tw.provider, EmbedKind::Twitter);
        assert_eq!(tw.author_handle.as_deref(), Some("@vibevalley"));
        assert_eq!(tw.canonical_url, "https://x.com/vibevalley/status/1899999999999999");
        assert_eq!(tw.embed_url, None);

        let gh = parse_embed_url("https://github.com/rust-lang/rust").unwrap();
        assert_eq!(gh.provider, EmbedKind::Github);
        assert_eq!(gh.title.as_deref(), Some("rust-lang/rust"));

        let fig = parse_embed_url("https://www.figma.com/design/abc123/Papertrails-System-Tokens").unwrap();
        assert_eq!(fig.provider, EmbedKind::Figma);
        assert_eq!(fig.title.as_deref(), Some("Papertrails System Tokens"));

        let html = r#"<!doctype html><html><head>
            <title>Fallback Title</title>
            <meta property="og:title" content="Papertrails &amp; Rust" />
            <meta name="description" content="A &quot;native&quot; workbench" />
            <meta property="og:site_name" content="VibeValley Docs" />
            <meta property="og:image" content="/assets/cover.png" />
            <link rel="icon" href="../favicon.svg" />
        </head></html>"#;
        let web = parse_opengraph_html("https://docs.example.com/guide/intro", html).unwrap();
        assert_eq!(web.provider, EmbedKind::Web);
        assert_eq!(web.title.as_deref(), Some("Papertrails & Rust"));
        assert_eq!(web.description.as_deref(), Some("A \"native\" workbench"));
        assert_eq!(web.site_name.as_deref(), Some("VibeValley Docs"));
        assert_eq!(web.thumbnail_url.as_deref(), Some("https://docs.example.com/assets/cover.png"));
        assert_eq!(web.favicon_url.as_deref(), Some("https://docs.example.com/favicon.svg"));
    }

    #[test]
    fn non_http_schemes_are_rejected() {
        assert!(parse_embed_url("javascript:alert(1)").is_err());
        assert!(parse_embed_url("file:///etc/passwd").is_err());
    }
}
