//! Process-global `OnceLock`-cached macOS system font loader for Typst.
//!
//! Scans `/System/Library/Fonts`, `/System/Library/Fonts/Supplemental`, `/Library/Fonts`,
//! and `~/Library/Fonts` once via `ttf-parser` collection indexing, retaining only `FontInfo`
//! metadata upfront and loading `typst::text::Font` payloads lazily per used face.

use std::collections::BTreeSet;
use std::path::{Path, PathBuf};
use std::sync::{Arc, OnceLock};

use typst::foundations::Bytes;
use typst::text::{Font, FontBook, FontInfo};
use typst::utils::LazyHash;

const MAX_SCAN_DEPTH: usize = 2;
const MAX_FONT_FILE_BYTES: u64 = 128 * 1024 * 1024;

struct SharedFontFile {
    path: PathBuf,
    bytes: OnceLock<Option<Bytes>>,
}

impl SharedFontFile {
    fn load(&self) -> Option<&Bytes> {
        self.bytes.get_or_init(|| map_font_file(&self.path).map(Bytes::new)).as_ref()
    }
}

/// Maps a font file read-only instead of reading it into the heap. Indexing touches every system font
/// (hundreds of MB, single files up to 128 MB): read into `Vec`s, those allocations stayed in the process
/// footprint after being freed, and the fonts actually used were held a second time. Mapped pages are
/// file-backed, paged in on demand and reclaimable.
fn map_font_file(path: &std::path::Path) -> Option<memmap2::Mmap> {
    let file = std::fs::File::open(path).ok()?;
    // SAFETY: the mapping is read-only and private to this process; installed font files are replaced
    // by rename, not truncated in place, so the mapped length stays valid while it is held.
    unsafe { memmap2::Mmap::map(&file) }.ok()
}

struct FontSlot {
    file: Arc<SharedFontFile>,
    index: u32,
    font: OnceLock<Option<Font>>,
}

/// Global Typst font registry backed by lazy per-face loading.
pub(crate) struct FontRegistry {
    book: LazyHash<FontBook>,
    slots: Vec<FontSlot>,
}

impl FontRegistry {
    pub(crate) fn book(&self) -> &LazyHash<FontBook> {
        &self.book
    }

    pub(crate) fn font(&self, index: usize) -> Option<Font> {
        let slot = self.slots.get(index)?;
        slot.font
            .get_or_init(|| {
                let data = slot.file.load()?.clone();
                Font::new(data, slot.index)
            })
            .clone()
    }
}

pub(crate) fn global_fonts() -> &'static FontRegistry {
    static REGISTRY: OnceLock<FontRegistry> = OnceLock::new();
    REGISTRY.get_or_init(scan_system_fonts)
}

fn scan_system_fonts() -> FontRegistry {
    let mut book = FontBook::new();
    let mut slots = Vec::new();
    let mut visited_files = BTreeSet::new();

    for dir in font_search_dirs() {
        scan_dir_recursive(&dir, 0, &mut visited_files, &mut book, &mut slots);
    }

    FontRegistry {
        book: LazyHash::new(book),
        slots,
    }
}

fn font_search_dirs() -> Vec<PathBuf> {
    let mut dirs = vec![
        PathBuf::from("/System/Library/Fonts"),
        PathBuf::from("/System/Library/Fonts/Supplemental"),
        PathBuf::from("/Library/Fonts"),
    ];
    if let Some(home) = std::env::var_os("HOME") {
        dirs.push(PathBuf::from(home).join("Library/Fonts"));
    }
    dirs
}

fn is_font_extension(path: &Path) -> bool {
    path.extension()
        .and_then(|ext| ext.to_str())
        .is_some_and(|ext| matches!(ext.to_ascii_lowercase().as_str(), "ttf" | "otf" | "ttc" | "otc"))
}

fn scan_dir_recursive(dir: &Path, depth: usize, visited: &mut BTreeSet<PathBuf>, book: &mut FontBook, slots: &mut Vec<FontSlot>) {
    let Ok(rd) = std::fs::read_dir(dir) else {
        return;
    };

    let mut entries: Vec<PathBuf> = rd.filter_map(|e| e.ok().map(|item| item.path())).collect();
    entries.sort();

    for path in entries {
        let Some(name) = path.file_name().and_then(|s| s.to_str()) else {
            continue;
        };
        if name.starts_with('.') || name.starts_with("LastResort") {
            continue;
        }
        let Ok(meta) = std::fs::metadata(&path) else {
            continue;
        };
        if meta.is_dir() {
            if depth < MAX_SCAN_DEPTH {
                scan_dir_recursive(&path, depth + 1, visited, book, slots);
            }
            continue;
        }
        if !meta.is_file() || meta.len() == 0 || meta.len() > MAX_FONT_FILE_BYTES || !is_font_extension(&path) {
            continue;
        }
        let canonical = std::fs::canonicalize(&path).unwrap_or(path);
        if !visited.insert(canonical.clone()) {
            continue;
        }
        index_font_file(canonical, book, slots);
    }
}

fn index_font_file(path: PathBuf, book: &mut FontBook, slots: &mut Vec<FontSlot>) {
    let Some(raw) = map_font_file(&path) else {
        return;
    };
    let count = ttf_parser::fonts_in_collection(&raw).unwrap_or(1);
    let shared_file = Arc::new(SharedFontFile { path, bytes: OnceLock::new() });

    for index in 0..count {
        if let Some(info) = FontInfo::new(&raw, index) {
            book.push(info);
            slots.push(FontSlot {
                file: Arc::clone(&shared_file),
                index,
                font: OnceLock::new(),
            });
        }
    }
}
