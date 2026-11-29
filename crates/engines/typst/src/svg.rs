//! Interactive `BlockKind::Typst` compiler to SVG with VibeValley Light/Dark styling & LRU cache.

use std::collections::BTreeMap;
use std::hash::{Hash, Hasher};
use std::num::NonZeroUsize;
use std::path::Path;
use std::sync::{Mutex, OnceLock};
use std::time::UNIX_EPOCH;

use sha2::{Digest, Sha256};
use typst::foundations::{Label, Output, Selector};
use typst::layout::Abs;
use typst_svg::SvgOptions;
use vibevalley_kit::cache::LruCache;

use crate::world::{SandboxedNoteWorld, extract_diagnostics};
use crate::{RenderedTypstSvg, TypstDiagnostic};

const SVG_CACHE_CAPACITY: NonZeroUsize = NonZeroUsize::new(128).unwrap();

#[derive(Clone, PartialEq, Eq, Hash)]
struct SvgCacheKey {
    source_hash: [u8; 32],
    assets_hash: [u8; 32],
    dark: bool,
    width_bucket: u32,
}

type SvgCacheResult = Result<RenderedTypstSvg, Vec<TypstDiagnostic>>;

fn svg_cache() -> &'static Mutex<LruCache<SvgCacheKey, SvgCacheResult>> {
    static CACHE: OnceLock<Mutex<LruCache<SvgCacheKey, SvgCacheResult>>> = OnceLock::new();
    CACHE.get_or_init(|| Mutex::new(LruCache::new(SVG_CACHE_CAPACITY)))
}

fn hash_key(key: &SvgCacheKey) -> u64 {
    let mut hasher = std::collections::hash_map::DefaultHasher::new();
    key.hash(&mut hasher);
    hasher.finish()
}

fn digest_str(s: &str) -> [u8; 32] {
    Sha256::digest(s.as_bytes()).into()
}

fn compute_assets_hash(note_dir: Option<&Path>) -> [u8; 32] {
    let mut hasher = Sha256::new();
    let Some(asset_dir) = note_dir.map(|d| d.join("asset")) else {
        return hasher.finalize().into();
    };
    let Ok(rd) = std::fs::read_dir(&asset_dir) else {
        return hasher.finalize().into();
    };

    let mut entries: Vec<_> = rd.filter_map(|e| e.ok()).collect();
    entries.sort_by_key(|e| e.file_name());
    for entry in entries {
        hasher.update(entry.file_name().to_string_lossy().as_bytes());
        if let Ok(meta) = entry.metadata() {
            hasher.update(meta.len().to_le_bytes());
            let mtime = meta
                .modified()
                .ok()
                .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
                .map_or(0u128, |d| d.as_nanos());
            hasher.update(mtime.to_le_bytes());
        }
    }
    hasher.finalize().into()
}

fn build_snippet_preamble(dark: bool, width_pt: f64) -> String {
    let (bg, ink, muted, border) = if dark {
        ("#1E1A16", "#F4EDE0", "#B5A999", "#3B332A")
    } else {
        ("#FCF7EC", "#2C1F15", "#6E6054", "#DDD3C2")
    };
    format!(
        concat!(
            "#set page(width: {width:.1}pt, height: auto, margin: (x: 16pt, y: 14pt), fill: rgb(\"{bg}\"))\n",
            "#set text(font: (\"PingFang SC\", \"Hiragino Sans GB\", \"STHeiti\", \"Songti SC\", \"SF Pro Text\", \"Helvetica Neue\", \"Arial\"), size: 10.5pt, fill: rgb(\"{ink}\"))\n",
            "#show raw: set text(font: (\"Menlo\", \"SF Mono\", \"Courier New\"), size: 9pt)\n",
            "#show math.equation: set text(font: (\"STIX Two Math\", \"New Computer Modern Math\", \"Apple Symbols\"))\n",
            "#set line(stroke: 0.6pt + rgb(\"{border}\"))\n",
            "#show heading: set text(fill: rgb(\"{ink}\"), weight: \"bold\")\n",
            "#show footnote.entry: set text(fill: rgb(\"{muted}\"), size: 8.5pt)\n",
        ),
        width = width_pt,
        bg = bg,
        ink = ink,
        muted = muted,
        border = border,
    )
}

pub(crate) fn compile_typst_svg(source: &str, note_dir: Option<&Path>, dark: bool, max_width: Option<f64>) -> Result<RenderedTypstSvg, Vec<TypstDiagnostic>> {
    let width_pt = max_width.filter(|w| w.is_finite() && *w > 0.0).unwrap_or(560.0).clamp(240.0, 1400.0);
    let width_bucket = (width_pt / 16.0).round() as u32;
    let key = SvgCacheKey {
        source_hash: digest_str(source),
        assets_hash: compute_assets_hash(note_dir),
        dark,
        width_bucket,
    };
    let hash = hash_key(&key);

    if let Some(cached) = svg_cache().lock().unwrap_or_else(|p| p.into_inner()).get_by(hash, |k| k == &key) {
        return cached;
    }

    let result = compile_uncached(source, note_dir, dark, width_pt);
    svg_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .insert_by(hash, key.clone(), result.clone(), |k| k == &key);
    result
}

fn compile_uncached(source: &str, note_dir: Option<&Path>, dark: bool, width_pt: f64) -> Result<RenderedTypstSvg, Vec<TypstDiagnostic>> {
    let preamble = build_snippet_preamble(dark, width_pt);
    let preamble_lines = preamble.bytes().filter(|&b| b == b'\n').count() as u32;
    let user_lines = source.lines().count().max(1) as u32;
    let full_source = format!("{preamble}{source}\n#metadata(none) <__vv_end>");

    let world = SandboxedNoteWorld::new(full_source, note_dir, BTreeMap::new());
    let warned = typst::compile(&world);
    let doc = match warned.output {
        Ok(doc) => doc,
        Err(errors) => {
            return Err(extract_diagnostics(&world, &errors, preamble_lines, user_lines));
        }
    };

    let svg = typst_svg::svg_merged(&doc, &SvgOptions::default(), Abs::pt(8.0));
    let (width, height) = parse_svg_viewbox(&svg).unwrap_or((width_pt, 120.0));
    let page_count = query_page_count(&doc);

    Ok(RenderedTypstSvg {
        svg,
        width: width.max(1.0),
        height: height.max(1.0),
        page_count,
    })
}

fn query_page_count<D: Output>(doc: &D) -> u32 {
    let Ok(label) = Label::construct("__vv_end".into()) else {
        return 1;
    };
    let matches = doc.introspector().query(&Selector::Label(label));
    matches
        .first()
        .and_then(|item| item.location())
        .and_then(|loc| doc.introspector().pages(loc))
        .map_or(1, |n| n.get() as u32)
}

fn parse_svg_viewbox(svg: &str) -> Option<(f64, f64)> {
    let marker = "viewBox=\"";
    let start = svg.find(marker)? + marker.len();
    let end = svg[start..].find('"')?;
    let parts: Vec<f64> = svg[start..start + end].split_whitespace().filter_map(|p| p.parse::<f64>().ok()).collect();
    if parts.len() == 4 { Some((parts[2], parts[3])) } else { None }
}
