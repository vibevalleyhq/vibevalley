//! Sandboxed `typst::World` implementation and diagnostic span mapping.
//!
//! Only exposes `/main.typ`, in-memory `/__vv/*` virtual assets, and canonical files
//! strictly under `<note_dir>/asset/`. External packages (`@preview/...`), `..` escapes,
//! absolute filesystem reads (`/etc/passwd`), sibling note directories (`../structure/*`),
//! and symlinks escaping `<note_dir>/asset/` fail with `FileError::AccessDenied`.

use std::collections::BTreeMap;
use std::io::ErrorKind;
use std::path::{Path, PathBuf};
use std::time::{SystemTime, UNIX_EPOCH};

use typst::diag::{FileError, FileResult, SourceDiagnostic};
use typst::foundations::{Bytes, Datetime, Duration};
use typst::syntax::{FileId, RootedPath, Source, VirtualPath, VirtualRoot};
use typst::text::{Font, FontBook};
use typst::utils::LazyHash;
use typst::{Library, LibraryExt};
use typst::{World, WorldExt};

use crate::TypstDiagnostic;
use crate::fonts::{FontRegistry, global_fonts};

/// Isolated Typst compilation world for a single note or snippet.
pub(crate) struct SandboxedNoteWorld {
    library: LazyHash<Library>,
    fonts: &'static FontRegistry,
    main_id: FileId,
    main_source: Source,
    virtual_files: BTreeMap<String, Bytes>,
    canonical_asset_dir: Option<PathBuf>,
    today: Datetime,
}

impl SandboxedNoteWorld {
    pub(crate) fn new(source_text: String, note_dir: Option<&Path>, virtual_files: BTreeMap<String, Vec<u8>>) -> Self {
        let main_id = FileId::new(RootedPath::new(
            VirtualRoot::Project,
            VirtualPath::new("main.typ").expect("valid main.typ virtual path"),
        ));
        let main_source = Source::new(main_id, source_text);
        let canonical_asset_dir = note_dir
            .map(|dir| dir.join("asset"))
            .and_then(|asset_dir| std::fs::canonicalize(asset_dir).ok());
        let virtual_map = virtual_files
            .into_iter()
            .map(|(k, v)| {
                let normalized = if k.starts_with('/') { k } else { format!("/{k}") };
                (normalized, Bytes::new(v))
            })
            .collect();

        Self {
            library: LazyHash::new(Library::default()),
            fonts: global_fonts(),
            main_id,
            main_source,
            virtual_files: virtual_map,
            canonical_asset_dir,
            today: current_utc_date(),
        }
    }

    pub(crate) fn main_id(&self) -> FileId {
        self.main_id
    }

    pub(crate) fn main_source(&self) -> &Source {
        &self.main_source
    }

    fn resolve_note_asset(&self, vpath: &VirtualPath) -> FileResult<Bytes> {
        if !matches!(vpath.get_without_slash().split('/').next(), Some("asset")) {
            return Err(FileError::AccessDenied);
        }
        let rel_under_asset = vpath.get_without_slash().strip_prefix("asset/").ok_or(FileError::AccessDenied)?;
        if rel_under_asset.is_empty() || rel_under_asset.contains('\\') {
            return Err(FileError::AccessDenied);
        }

        let Some(asset_root) = &self.canonical_asset_dir else {
            return Err(FileError::AccessDenied);
        };

        let candidate = asset_root.join(rel_under_asset);
        match std::fs::canonicalize(&candidate) {
            Ok(canonical) => {
                if !canonical.starts_with(asset_root) {
                    return Err(FileError::AccessDenied);
                }
                let bytes = std::fs::read(&canonical).map_err(|err| FileError::from_io(err, &candidate))?;
                Ok(Bytes::new(bytes))
            }
            Err(err) if err.kind() == ErrorKind::NotFound => Err(FileError::NotFound(PathBuf::from(vpath.get_without_slash()))),
            Err(_) => Err(FileError::AccessDenied),
        }
    }
}

impl World for SandboxedNoteWorld {
    fn library(&self) -> &LazyHash<Library> {
        &self.library
    }

    fn book(&self) -> &LazyHash<FontBook> {
        self.fonts.book()
    }

    fn main(&self) -> FileId {
        self.main_id
    }

    fn source(&self, id: FileId) -> FileResult<Source> {
        if id == self.main_id {
            Ok(self.main_source.clone())
        } else {
            Err(FileError::AccessDenied)
        }
    }

    fn file(&self, id: FileId) -> FileResult<Bytes> {
        if id == self.main_id {
            return Ok(Bytes::from_string(self.main_source.text().to_owned()));
        }
        if !matches!(id.root(), VirtualRoot::Project) {
            return Err(FileError::AccessDenied);
        }
        let with_slash = id.vpath().get_with_slash();
        if let Some(bytes) = self.virtual_files.get(with_slash) {
            return Ok(bytes.clone());
        }
        self.resolve_note_asset(id.vpath())
    }

    fn font(&self, index: usize) -> Option<Font> {
        self.fonts.font(index)
    }

    fn today(&self, _offset: Option<Duration>) -> Option<Datetime> {
        Some(self.today)
    }
}

/// Converts Typst `SourceDiagnostic` entries into 1-based user-relative diagnostics.
pub(crate) fn extract_diagnostics(world: &SandboxedNoteWorld, errors: &[SourceDiagnostic], preamble_lines: u32, user_line_count: u32) -> Vec<TypstDiagnostic> {
    let max_user_line = user_line_count.max(1);
    errors
        .iter()
        .map(|diag| {
            let (line, column) = locate_diag_span(world, diag, preamble_lines, max_user_line);
            let hints = diag.hints.iter().map(|h| h.v.to_string()).collect();
            TypstDiagnostic {
                line,
                column,
                message: diag.message.to_string(),
                hints,
            }
        })
        .collect()
}

fn locate_diag_span(world: &SandboxedNoteWorld, diag: &SourceDiagnostic, preamble_lines: u32, max_user_line: u32) -> (u32, u32) {
    let main_id = world.main_id();
    let candidate_span = if diag.span.id() == Some(main_id) {
        Some(diag.span)
    } else {
        diag.trace
            .iter()
            .find(|item| item.span.id() == Some(main_id))
            .map(|item| typst::syntax::DiagSpan::from(item.span))
    };

    if let Some(span) = candidate_span
        && let Some(range) = world.range(span)
        && let Some((line0, col0)) = world.main_source().lines().byte_to_line_column(range.start)
    {
        let raw_line = (line0 as u32).saturating_add(1);
        let mapped_line = raw_line.saturating_sub(preamble_lines).clamp(1, max_user_line);
        let mapped_col = (col0 as u32).saturating_add(1);
        return (mapped_line, mapped_col);
    }

    (1, 1)
}

fn current_utc_date() -> Datetime {
    let secs = SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_secs() as i64);
    let days = secs.div_euclid(86_400);
    let (year, month, day) = civil_from_days(days);
    Datetime::from_ymd(year, month, day).unwrap_or_else(|| Datetime::from_ymd(2026, 1, 1).expect("valid fallback date"))
}

/// Howard Hinnant's civil-from-days algorithm mapping Unix epoch days to `(year, month, day)`.
fn civil_from_days(z: i64) -> (i32, u8, u8) {
    let z = z + 719_468;
    let era = if z >= 0 { z } else { z - 146_096 } / 146_097;
    let doe = (z - era * 146_097) as u64;
    let yoe = (doe - doe / 1_460 + doe / 36_524 - doe / 146_096) / 365;
    let y = (yoe as i64) + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    let year = (y + if m <= 2 { 1 } else { 0 }) as i32;
    (year, m as u8, d as u8)
}
