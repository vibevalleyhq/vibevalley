//! Directory-backed note storage (`<home>/note/<id>/`) managed by [`Storage`].
//!
//! Each note owns a concrete directory containing `manifest.json`,
//! `structure/`, and `asset/`, plus immutable version snapshots under
//! `<home>/note_snapshot/<id>/<storage_id>/`.

use std::collections::{BTreeMap, BTreeSet};
use std::path::{Path, PathBuf};
use std::sync::Arc;

use base64::Engine as _;
use serde::{Deserialize, Serialize};
use vibevalley_core::error::internal;
use vibevalley_i18n::t;
use vibevalley_kit::cache::Cache;
use vibevalley_kit::core::OptionStrExt as _;
use vibevalley_kit::core::time::SharedClock;
use vibevalley_kit::crypt::sha256_hex;
use vibevalley_kit::storage::{LocalFsStorage as LocalFsBackend, StorageBackend, StorageKind};
use vibevalley_protocol::{
    ApiError, BizCode, JsNumber, NoteCover, NoteCoverSetRequest, NoteFileContent, NoteFileEncoding, NoteFileMeta, NoteFileWriteItem, NotePreview, NoteType,
};

use crate::{
    ASSET_FILE_MAX_BYTES, FILE_MAX_COUNT, MANIFEST_FILE, NotePathZone, STRUCTURE_DIR, canonical_json, default_manifest, extract_note_preview, infer_encoding,
    infer_mime, is_text_mime, parse_manifest, preview_frame_asset, serialize_manifest, set_preview_frame_path, starter_directory, type_spec,
    validate_deletable_path, validate_manifest, validate_note_path, validate_prefix,
};

const COVER_META_FILE: &str = ".cover.json";
const COVER_HASH_CHARS: usize = 12;
const PREVIEW_CACHE_FILE: &str = ".preview.json";
const PREVIEW_CACHE_VERSION: u32 = 1;
const COVER_MAX_BYTES: usize = 2 * 1024 * 1024;
const PREVIEW_STRUCTURE_MAX_BYTES: u64 = 512 * 1024;
const NOTE_METADATA_CACHE_CAP: usize = 256;
const FILE_HASH_CACHE_CAP: usize = 1024;

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct StoredCoverMeta {
    file: String,
    mime: String,
    seq: i64,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    width: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    height: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    asset_path: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    focal_y: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    source: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    prompt: Option<String>,
    updated_at: i64,
}

/// Result of a directory-aware cover mutation (`set_cover` or `clear_cover`).
#[derive(Debug, Clone)]
pub struct CoverMutation {
    pub cover: Option<NoteCover>,
    pub written_files: Vec<NoteFileMeta>,
    pub deleted_files: Vec<String>,
    pub touched_directory: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct StoredPreviewCache {
    schema_version: u32,
    seq: i64,
    preview: NotePreview,
}

fn cover_ext_for_mime(mime: &str) -> Option<(&'static str, &'static str)> {
    match mime.trim().to_ascii_lowercase().as_str() {
        "image/png" => Some(("image/png", "png")),
        "image/jpeg" | "image/jpg" => Some(("image/jpeg", "jpg")),
        "image/webp" => Some(("image/webp", "webp")),
        _ => None,
    }
}

/// Detects validated image format `(mime, ext, width, height)` via magic bytes and `imagesize`.
pub fn validate_image_bytes(bytes: &[u8], allow_gif: bool) -> Result<(&'static str, &'static str, u32, u32), ApiError> {
    if bytes.is_empty() {
        return Err(refused("image data is empty"));
    }
    let detected = if bytes.len() >= 8 && bytes.starts_with(&[0x89, b'P', b'N', b'G', 0x0d, 0x0a, 0x1a, 0x0a]) {
        ("image/png", "png")
    } else if bytes.len() >= 3 && bytes.starts_with(&[0xff, 0xd8, 0xff]) {
        ("image/jpeg", "jpg")
    } else if bytes.len() >= 12 && &bytes[0..4] == b"RIFF" && &bytes[8..12] == b"WEBP" {
        ("image/webp", "webp")
    } else if allow_gif && bytes.len() >= 6 && (&bytes[0..6] == b"GIF87a" || &bytes[0..6] == b"GIF89a") {
        ("image/gif", "gif")
    } else {
        return Err(refused("unsupported or invalid image bytes (expected png, jpeg, webp, or gif)"));
    };
    let size = imagesize::blob_size(bytes).map_err(|e| refused(format!("invalid image header: {e}")))?;
    let w = u32::try_from(size.width)
        .ok()
        .filter(|&v| v > 0)
        .ok_or_else(|| refused("invalid image width"))?;
    let h = u32::try_from(size.height)
        .ok()
        .filter(|&v| v > 0)
        .ok_or_else(|| refused("invalid image height"))?;
    Ok((detected.0, detected.1, w, h))
}

/// Maps Papertrails cover preset names (`preset:morning|day|evening|night|paper`) to repository `assets/`-relative paths.
pub fn resolve_preset_asset_subpath(preset: &str) -> Option<&'static str> {
    match preset.trim() {
        "preset:morning" => Some("site/hero-morning-960.webp"),
        "preset:day" => Some("site/hero-day-960.webp"),
        "preset:evening" => Some("site/hero-evening-960.webp"),
        "preset:night" => Some("site/hero-night-960.webp"),
        "preset:paper" => Some("diorama/stock/card_fibre.png"),
        _ => None,
    }
}

fn find_preset_asset_file(sub: &str) -> Option<PathBuf> {
    let mut candidates: Vec<PathBuf> = Vec::new();
    if let Some(dir) = vibevalley_protocol::env::var_path("VIBEVALLEY_ASSETS") {
        candidates.push(dir);
    }
    candidates.push(Path::new(env!("CARGO_MANIFEST_DIR")).join("../../assets"));
    if let Ok(cwd) = std::env::current_dir() {
        candidates.push(cwd.join("assets"));
    }
    if let Ok(exe) = std::env::current_exe() {
        for ancestor in exe.ancestors() {
            candidates.push(ancestor.join("assets"));
            candidates.push(ancestor.join("Resources/assets"));
        }
    }
    candidates.into_iter().map(|dir| dir.join(sub)).find(|p| p.is_file())
}

/// Reads a Papertrails preset asset (`preset:morning|day|evening|night|paper`) as `(bytes, mime, ext)`.
pub async fn read_preset_asset_async(preset: &str) -> Result<(Vec<u8>, &'static str, &'static str), ApiError> {
    let sub = resolve_preset_asset_subpath(preset).ok_or_else(|| refused(format!("unknown cover preset: {preset}")))?;
    let abs = find_preset_asset_file(sub).ok_or_else(|| internal(format!("preset cover asset '{sub}' not found in assets directory")))?;
    let bytes = tokio::fs::read(&abs)
        .await
        .map_err(|e| internal(format!("failed to read preset asset {}: {e}", abs.display())))?;
    let (mime, ext, _, _) = validate_image_bytes(&bytes, false)?;
    Ok((bytes, mime, ext))
}

fn clamp_focal_y(raw: Option<JsNumber>) -> Result<Option<f64>, ApiError> {
    match raw {
        None => Ok(None),
        Some(JsNumber(v)) if v.is_finite() => Ok(Some(v.clamp(0.0, 1.0))),
        Some(_) => Err(refused("cover focalY must be a finite number")),
    }
}

fn cover_wire(note_id: &str, canonical_path: &Path, meta: &StoredCoverMeta) -> NoteCover {
    NoteCover {
        path: canonical_path.to_string_lossy().into_owned(),
        url: format!("/api/v1/note/{note_id}/cover?v={}", meta.updated_at),
        mime: meta.mime.clone(),
        seq: meta.seq,
        width: meta.width,
        height: meta.height,
        asset_path: meta.asset_path.clone(),
        focal_y: meta.focal_y.map(JsNumber),
        source: meta.source.clone(),
        prompt: meta.prompt.clone(),
        updated_at: meta.updated_at,
    }
}

fn is_safe_cover_file(file: &str) -> bool {
    if file.is_empty() || file.contains('\\') {
        return false;
    }
    if !file.contains('/') && file.starts_with(".cover-") {
        return true;
    }
    file.starts_with("asset/cover.") && validate_note_path(file) == Ok(NotePathZone::Asset)
}

fn refused(text: impl Into<String>) -> ApiError {
    vibevalley_core::error::refused(BizCode::NoteRefused, text)
}

fn missing_note_or_file(title: &str, path: &str) -> ApiError {
    ApiError::new(
        BizCode::NoteNotFound,
        t("server.note.file.missing", &[("title", title.into()), ("path", path.into())]),
    )
}

fn mtime_ms(modified: std::io::Result<std::time::SystemTime>, fallback: i64) -> i64 {
    modified
        .ok()
        .and_then(|t| t.duration_since(std::time::UNIX_EPOCH).ok())
        .map_or(fallback, |d| i64::try_from(d.as_millis()).unwrap_or(fallback))
}

async fn collect_relative_files_async(root: &Path) -> std::io::Result<BTreeMap<String, PathBuf>> {
    let mut out = BTreeMap::new();
    if !tokio::fs::try_exists(root).await? {
        return Ok(out);
    }
    let mut stack = vec![root.to_path_buf()];
    while let Some(dir) = stack.pop() {
        let mut rd = tokio::fs::read_dir(&dir).await?;
        while let Some(entry) = rd.next_entry().await? {
            let name = entry.file_name();
            let name_str = name.to_string_lossy();
            if name_str.starts_with('.') {
                continue;
            }
            let path = entry.path();
            let ft = entry.file_type().await?;
            if ft.is_dir() {
                stack.push(path);
            } else if ft.is_file() {
                let rel = path.strip_prefix(root).map_err(std::io::Error::other)?.to_string_lossy().replace('\\', "/");
                if validate_note_path(&rel).is_ok() {
                    out.insert(rel, path);
                }
            }
        }
    }
    Ok(out)
}

type FileHashCache = Cache<(PathBuf, u64, i64), String>;

async fn list_dir_files_async(hash_cache: Option<&FileHashCache>, root: &Path, prefix: Option<&str>, fallback_at: i64) -> Result<Vec<NoteFileMeta>, ApiError> {
    if !tokio::fs::try_exists(root).await.map_err(internal)? {
        return Ok(Vec::new());
    }
    let paths = collect_relative_files_async(root).await.map_err(internal)?;
    let mut out = Vec::with_capacity(paths.len());
    for (rel, abs) in paths {
        if let Some(pref) = prefix
            && !pref.is_empty()
            && !rel.starts_with(pref)
        {
            continue;
        }
        let meta = tokio::fs::metadata(&abs).await.map_err(internal)?;
        let len = meta.len();
        let updated_at = mtime_ms(meta.modified(), fallback_at);
        let cache_key = (abs.clone(), len, updated_at);
        let hash = if let Some(cached) = hash_cache.and_then(|c| c.get(&cache_key)) {
            cached
        } else {
            let bytes = tokio::fs::read(&abs).await.map_err(internal)?;
            let computed = sha256_hex(&bytes);
            if let Some(cache) = hash_cache {
                cache.put((abs, len, updated_at), computed.clone());
            }
            computed
        };
        out.push(NoteFileMeta {
            mime: infer_mime(&rel).to_owned(),
            size: len as i64,
            hash,
            updated_at,
            path: rel,
        });
    }
    Ok(out)
}

fn decode_write_bytes(item: &NoteFileWriteItem, zone: NotePathZone) -> Result<Vec<u8>, ApiError> {
    let encoding = item.encoding.unwrap_or_else(|| infer_encoding(&item.path));
    let bytes = match encoding {
        NoteFileEncoding::Utf8 => item.content.as_bytes().to_vec(),
        NoteFileEncoding::Base64 => base64::engine::general_purpose::STANDARD
            .decode(item.content.trim())
            .map_err(|e| refused(format!("{}: invalid base64 content: {e}", item.path)))?,
    };
    let max_bytes = zone.max_bytes();
    if bytes.len() > max_bytes {
        return Err(refused(format!("{} exceeds {max_bytes} byte limit", item.path)));
    }
    if item.path.ends_with(".json") || zone == NotePathZone::Manifest {
        let text = std::str::from_utf8(&bytes).map_err(|e| refused(format!("{}: invalid UTF-8 JSON: {e}", item.path)))?;
        canonical_json(text).map_err(|e| refused(format!("{}: invalid JSON: {e}", item.path)))?;
    }
    Ok(bytes)
}

async fn refresh_manifest_files_async(root: &Path, note_id: &str, note_type: NoteType, title: &str) -> Result<(), ApiError> {
    let manifest_abs = root.join(MANIFEST_FILE);
    let mut manifest = if tokio::fs::try_exists(&manifest_abs).await.map_err(internal)? {
        let raw = tokio::fs::read_to_string(&manifest_abs).await.map_err(internal)?;
        parse_manifest(&raw).unwrap_or_else(|_| default_manifest(note_id, note_type, title))
    } else {
        default_manifest(note_id, note_type, title)
    };
    manifest.id = note_id.to_owned();
    manifest.note_type = note_type;
    manifest.title = title.to_owned();
    if manifest.entry.trim().is_empty() {
        manifest.entry = type_spec(note_type).entry_path.to_owned();
    }
    let files_map = collect_relative_files_async(root).await.map_err(internal)?;
    manifest.files = files_map.into_keys().filter(|p| p != MANIFEST_FILE).collect();
    let encoded = serialize_manifest(&manifest).map_err(refused)?;
    vibevalley_kit::fs::write(&manifest_abs, encoded.as_bytes()).await.map_err(internal)?;
    Ok(())
}

/// Manages `<home>/note/<id>/` directories and immutable `<home>/note_snapshot/<id>/<storage_id>/` copies,
/// optionally mirroring objects to a pluggable [`StorageBackend`] when running with a non-local backend.
pub struct NoteStorage {
    live_root: PathBuf,
    snapshot_root: PathBuf,
    backend: Arc<dyn StorageBackend>,
    clock: SharedClock,
    preview_cache: Cache<String, (i64, NotePreview)>,
    cover_cache: Cache<String, Option<NoteCover>>,
    file_hash_cache: FileHashCache,
}

/// Initialized note directory metadata and raw file map returned by [`NoteStorage::init_directory_async`].
pub type InitDirectoryResult = (Vec<NoteFileMeta>, BTreeMap<String, Vec<u8>>);

impl NoteStorage {
    pub fn open(home: &Path, clock: SharedClock) -> Arc<Self> {
        let backend: Arc<dyn StorageBackend> = Arc::new(LocalFsBackend::new(home));
        Self::open_with_backend(home, backend, clock)
    }

    pub fn open_with_backend(home: &Path, backend: Arc<dyn StorageBackend>, clock: SharedClock) -> Arc<Self> {
        Arc::new(Self {
            live_root: home.join("note"),
            snapshot_root: home.join("note_snapshot"),
            backend,
            clock,
            preview_cache: Cache::new(NOTE_METADATA_CACHE_CAP),
            cover_cache: Cache::new(NOTE_METADATA_CACHE_CAP),
            file_hash_cache: Cache::new(FILE_HASH_CACHE_CAP),
        })
    }

    pub fn backend(&self) -> &Arc<dyn StorageBackend> {
        &self.backend
    }

    pub fn object_key(note_id: &str, rel_path: &str) -> String {
        format!("note/{note_id}/{rel_path}")
    }

    pub fn snapshot_object_key(note_id: &str, storage_id: &str, rel_path: &str) -> String {
        format!("note_snapshot/{note_id}/{storage_id}/{rel_path}")
    }

    pub fn signed_file_url(&self, note_id: &str, rel_path: &str, expires_secs: u64) -> Option<String> {
        validate_note_path(rel_path).ok()?;
        self.backend.signed_url(&Self::object_key(note_id, rel_path), expires_secs)
    }

    fn mirrors_to_remote(&self) -> bool {
        self.backend.kind() != StorageKind::LocalFs
    }

    async fn mirror_live_file_async(&self, note_id: &str, rel_path: &str, bytes: &[u8]) -> Result<(), ApiError> {
        if !self.mirrors_to_remote() {
            return Ok(());
        }
        let key = Self::object_key(note_id, rel_path);
        self.backend.put(&key, bytes.to_vec(), Some(infer_mime(rel_path))).await.map_err(internal)?;
        Ok(())
    }

    async fn mirror_manifest_from_disk_async(&self, note_id: &str) -> Result<(), ApiError> {
        if !self.mirrors_to_remote() {
            return Ok(());
        }
        let manifest_abs = self.note_dir(note_id).join(MANIFEST_FILE);
        if let Ok(bytes) = tokio::fs::read(&manifest_abs).await {
            self.mirror_live_file_async(note_id, MANIFEST_FILE, &bytes).await?;
        }
        Ok(())
    }

    /// Hydrates a local note directory (or snapshot) from the configured remote/memory [`StorageBackend`].
    /// Returns the number of files written to disk.
    pub async fn restore_from_backend_async(&self, note_id: &str, storage_id: Option<&str>) -> Result<usize, ApiError> {
        if !self.mirrors_to_remote() {
            return Ok(0);
        }
        let (prefix, target_root) = match storage_id {
            Some(sid) => (format!("note_snapshot/{note_id}/{sid}/"), self.snapshot_dir(note_id, sid)),
            None => (format!("note/{note_id}/"), self.note_dir(note_id)),
        };
        let objects = self.backend.list(&prefix).await.map_err(internal)?;
        let mut restored = 0usize;
        for obj in objects {
            let Some(rel) = obj.key.strip_prefix(&prefix) else {
                continue;
            };
            if validate_note_path(rel).is_err() {
                continue;
            }
            if let Some(bytes) = self.backend.get(&obj.key).await.map_err(internal)? {
                vibevalley_kit::fs::write(&target_root.join(rel), &bytes).await.map_err(internal)?;
                restored += 1;
            }
        }
        Ok(restored)
    }

    pub fn note_dir(&self, id: &str) -> PathBuf {
        self.rooted_note_dir(id)
            .map(vibevalley_kit::fs::RootedPath::into_path_buf)
            .unwrap_or_else(|_| self.live_root.join(id))
    }

    pub fn rooted_note_dir(&self, id: &str) -> Result<vibevalley_kit::fs::RootedPath, ApiError> {
        let note_id = vibevalley_kit::fs::NoteId::parse(id).map_err(|e| refused(format!("invalid note id '{id}': {e}")))?;
        let root = vibevalley_kit::fs::RootedPath::new(&self.live_root).map_err(internal)?;
        root.join(&note_id.as_rel_path()).map_err(|e| refused(format!("invalid note path '{id}': {e}")))
    }

    pub fn snapshot_dir(&self, note_id: &str, storage_id: &str) -> PathBuf {
        self.rooted_snapshot_dir(note_id, storage_id)
            .map(vibevalley_kit::fs::RootedPath::into_path_buf)
            .unwrap_or_else(|_| self.snapshot_root.join(note_id).join(storage_id))
    }

    pub fn rooted_snapshot_dir(&self, note_id: &str, storage_id: &str) -> Result<vibevalley_kit::fs::RootedPath, ApiError> {
        let nid = vibevalley_kit::fs::NoteId::parse(note_id).map_err(|e| refused(format!("invalid note id '{note_id}': {e}")))?;
        let sid = vibevalley_kit::fs::RelPath::segment(storage_id).map_err(|e| refused(format!("invalid snapshot id '{storage_id}': {e}")))?;
        let root = vibevalley_kit::fs::RootedPath::new(&self.snapshot_root).map_err(internal)?;
        root.join(&nid.as_rel_path())
            .and_then(|dir| dir.join(&sid))
            .map_err(|e| refused(format!("invalid snapshot path '{note_id}/{storage_id}': {e}")))
    }

    /// Initializes `<home>/note/<id>/` with starter files for `note_type` plus any caller overrides.
    pub async fn init_directory_async(
        &self,
        id: &str,
        note_type: NoteType,
        title: &str,
        entry_override: Option<&str>,
        initial_files: &[NoteFileWriteItem],
    ) -> Result<InitDirectoryResult, ApiError> {
        let root = self.rooted_note_dir(id)?.into_path_buf();
        let now_at = self.clock.now_ms();
        let starter = starter_directory(id, note_type, title);
        for rel_dir in &starter.dirs {
            tokio::fs::create_dir_all(root.join(rel_dir)).await.map_err(internal)?;
        }
        for f in &starter.files {
            vibevalley_kit::fs::write(&root.join(&f.path), f.content.as_bytes()).await.map_err(internal)?;
        }
        if let Some(content) = entry_override {
            let entry_path = type_spec(note_type).entry_path;
            let item = NoteFileWriteItem {
                path: entry_path.to_owned(),
                content: content.to_owned(),
                encoding: Some(NoteFileEncoding::Utf8),
                mime: None,
                expected_hash: None,
            };
            let zone = validate_note_path(&item.path).map_err(refused)?;
            let bytes = decode_write_bytes(&item, zone)?;
            vibevalley_kit::fs::write(&root.join(&item.path), &bytes).await.map_err(internal)?;
        }
        for item in initial_files {
            let zone = validate_note_path(&item.path).map_err(refused)?;
            let bytes = decode_write_bytes(item, zone)?;
            if zone == NotePathZone::Manifest {
                let text = std::str::from_utf8(&bytes).map_err(|e| refused(format!("manifest.json: {e}")))?;
                let parsed = parse_manifest(text).map_err(refused)?;
                validate_manifest(&parsed).map_err(refused)?;
            }
            vibevalley_kit::fs::write(&root.join(&item.path), &bytes).await.map_err(internal)?;
        }
        if !tokio::fs::try_exists(root.join(MANIFEST_FILE)).await.map_err(internal)? {
            let encoded = serialize_manifest(&starter.manifest).map_err(refused)?;
            vibevalley_kit::fs::write(&root.join(MANIFEST_FILE), encoded.as_bytes())
                .await
                .map_err(internal)?;
        }
        refresh_manifest_files_async(&root, id, note_type, title).await?;

        let metas = list_dir_files_async(Some(&self.file_hash_cache), &root, None, now_at).await?;
        if metas.len() > FILE_MAX_COUNT {
            return Err(refused(format!("note exceeds {FILE_MAX_COUNT} file limit")));
        }
        let mut raw = BTreeMap::new();
        for m in &metas {
            let bytes = tokio::fs::read(root.join(&m.path)).await.map_err(internal)?;
            self.mirror_live_file_async(id, &m.path, &bytes).await?;
            raw.insert(m.path.clone(), bytes);
        }
        Ok((metas, raw))
    }

    /// Lists all files inside `<home>/note/<id>/` matching optional `prefix`.
    pub async fn list_files_async(&self, id: &str, prefix: Option<&str>) -> Result<Vec<NoteFileMeta>, ApiError> {
        let prefix_owned = prefix.unwrap_or("").trim().to_owned();
        if !prefix_owned.is_empty() {
            validate_prefix(&prefix_owned).map_err(refused)?;
        }
        let root = self.note_dir(id);
        let now_at = self.clock.now_ms();
        list_dir_files_async(
            Some(&self.file_hash_cache),
            &root,
            (!prefix_owned.is_empty()).then_some(prefix_owned.as_str()),
            now_at,
        )
        .await
    }

    /// Reads one file from live directory or from immutable version snapshot `storage_id`.
    pub async fn read_file_async(&self, note_id: &str, title: &str, path: &str, storage_id: Option<&str>) -> Result<NoteFileContent, ApiError> {
        validate_note_path(path).map_err(refused)?;
        let root = match storage_id {
            Some(sid) => self.snapshot_dir(note_id, sid),
            None => self.note_dir(note_id),
        };
        let now_at = self.clock.now_ms();
        let abs = root.join(path);
        let Ok(meta) = tokio::fs::metadata(&abs).await else {
            return Err(missing_note_or_file(title, path));
        };
        if !meta.is_file() {
            return Err(missing_note_or_file(title, path));
        }
        let bytes = tokio::fs::read(&abs).await.map_err(internal)?;
        let mime = infer_mime(path).to_owned();
        let hash = sha256_hex(&bytes);
        let (encoding, content) = if is_text_mime(&mime) {
            match String::from_utf8(bytes) {
                Ok(text) => (NoteFileEncoding::Utf8, text),
                Err(e) => (NoteFileEncoding::Base64, base64::engine::general_purpose::STANDARD.encode(e.into_bytes())),
            }
        } else {
            (NoteFileEncoding::Base64, base64::engine::general_purpose::STANDARD.encode(&bytes))
        };
        Ok(NoteFileContent {
            note_id: note_id.to_owned(),
            path: path.to_owned(),
            mime,
            encoding,
            size: meta.len() as i64,
            content,
            hash,
            updated_at: mtime_ms(meta.modified(), now_at),
        })
    }

    /// Reads every file from either the live directory or an immutable snapshot as `(path -> bytes)`.
    pub async fn read_all_raw_async(&self, note_id: &str, storage_id: Option<&str>) -> Result<BTreeMap<String, Vec<u8>>, ApiError> {
        let root = match storage_id {
            Some(sid) => self.snapshot_dir(note_id, sid),
            None => self.note_dir(note_id),
        };
        if !tokio::fs::try_exists(&root).await.map_err(internal)? {
            return Ok(BTreeMap::new());
        }
        let paths = collect_relative_files_async(&root).await.map_err(internal)?;
        let mut out = BTreeMap::new();
        for (rel, abs) in paths {
            out.insert(rel, tokio::fs::read(&abs).await.map_err(internal)?);
        }
        Ok(out)
    }

    /// Reads one raw entry from live `<home>/note/<id>/<rel_path>` without scanning or reading sibling asset files.
    pub async fn read_raw_entry_async(&self, note_id: &str, rel_path: &str) -> Result<Option<Vec<u8>>, ApiError> {
        validate_note_path(rel_path).map_err(refused)?;
        let abs = self.note_dir(note_id).join(rel_path);
        match tokio::fs::read(&abs).await {
            Ok(bytes) => Ok(Some(bytes)),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(None),
            Err(e) => Err(internal(e)),
        }
    }

    /// Reads all files as [`NoteFileContent`] (used for directory summary and version snapshots).
    pub async fn read_all_contents_async(&self, note_id: &str, title: &str, storage_id: Option<&str>) -> Result<Vec<NoteFileContent>, ApiError> {
        let metas = match storage_id {
            Some(sid) => list_dir_files_async(Some(&self.file_hash_cache), &self.snapshot_dir(note_id, sid), None, self.clock.now_ms()).await?,
            None => self.list_files_async(note_id, None).await?,
        };
        let mut out = Vec::with_capacity(metas.len());
        for m in metas {
            out.push(self.read_file_async(note_id, title, &m.path, storage_id).await?);
        }
        Ok(out)
    }

    /// Validates, checks optimistic `expected_hash`, writes files atomically, and returns updated [`NoteFileMeta`].
    pub async fn write_files_async(&self, note_id: &str, note_type: NoteType, title: &str, items: &[NoteFileWriteItem]) -> Result<Vec<NoteFileMeta>, ApiError> {
        let root = self.note_dir(note_id);
        let now_at = self.clock.now_ms();
        tokio::fs::create_dir_all(root.join(STRUCTURE_DIR)).await.map_err(internal)?;
        let mut decoded: Vec<(String, NotePathZone, Vec<u8>)> = Vec::with_capacity(items.len());
        let existing_map = collect_relative_files_async(&root).await.map_err(internal)?;

        let mut projected_paths: BTreeSet<String> = existing_map.keys().cloned().collect();
        for item in items {
            let zone = validate_note_path(&item.path).map_err(refused)?;
            if let Some(expected) = &item.expected_hash {
                let abs = root.join(&item.path);
                let is_file = tokio::fs::metadata(&abs).await.is_ok_and(|m| m.is_file());
                let current = if is_file {
                    sha256_hex(&tokio::fs::read(&abs).await.map_err(internal)?)
                } else {
                    String::new()
                };
                if current != *expected {
                    return Err(refused(format!(
                        "file {} changed concurrently (expected hash {expected}, current {current})",
                        item.path
                    )));
                }
            }
            let bytes = decode_write_bytes(item, zone)?;
            if zone == NotePathZone::Manifest {
                let text = std::str::from_utf8(&bytes).map_err(|e| refused(format!("manifest.json: {e}")))?;
                let parsed = parse_manifest(text).map_err(refused)?;
                validate_manifest(&parsed).map_err(refused)?;
            }
            projected_paths.insert(item.path.clone());
            decoded.push((item.path.clone(), zone, bytes));
        }
        if projected_paths.len() > FILE_MAX_COUNT {
            return Err(refused(format!("note exceeds {FILE_MAX_COUNT} file limit")));
        }

        let mut changed = Vec::with_capacity(decoded.len());
        let mut wrote_manifest = false;
        for (rel, zone, bytes) in decoded {
            if zone == NotePathZone::Manifest {
                wrote_manifest = true;
            }
            let abs = root.join(&rel);
            vibevalley_kit::fs::write(&abs, &bytes).await.map_err(internal)?;
            self.mirror_live_file_async(note_id, &rel, &bytes).await?;
            let meta = tokio::fs::metadata(&abs).await.map_err(internal)?;
            let hash = sha256_hex(&bytes);
            let updated_at = mtime_ms(meta.modified(), now_at);
            self.file_hash_cache.put((abs, meta.len(), updated_at), hash.clone());
            changed.push(NoteFileMeta {
                mime: infer_mime(&rel).to_owned(),
                size: bytes.len() as i64,
                hash,
                updated_at,
                path: rel,
            });
        }
        if !wrote_manifest {
            refresh_manifest_files_async(&root, note_id, note_type, title).await?;
            self.mirror_manifest_from_disk_async(note_id).await?;
        }
        Ok(changed)
    }

    /// Deletes one file under `structure/` or `asset/` (`manifest.json` cannot be deleted).
    pub async fn delete_file_async(&self, note_id: &str, note_type: NoteType, title: &str, path: &str) -> Result<(), ApiError> {
        validate_deletable_path(path).map_err(refused)?;
        let root = self.note_dir(note_id);
        let abs = root.join(path);
        if !tokio::fs::metadata(&abs).await.is_ok_and(|m| m.is_file()) {
            return Err(missing_note_or_file(title, path));
        }
        tokio::fs::remove_file(&abs).await.map_err(internal)?;
        if self.mirrors_to_remote() {
            let _ = self.backend.delete(&Self::object_key(note_id, path)).await.map_err(internal)?;
        }
        refresh_manifest_files_async(&root, note_id, note_type, title).await?;
        self.mirror_manifest_from_disk_async(note_id).await?;
        Ok(())
    }

    /// Updates `title` inside `manifest.json` after `note.update`.
    pub async fn sync_manifest_title_async(&self, note_id: &str, note_type: NoteType, title: &str) -> Result<(), ApiError> {
        let root = self.note_dir(note_id);
        if tokio::fs::try_exists(&root).await.map_err(internal)? {
            refresh_manifest_files_async(&root, note_id, note_type, title).await?;
            self.mirror_manifest_from_disk_async(note_id).await?;
        }
        Ok(())
    }

    /// Reads optional `in_tree` visibility flag from `manifest.json` (`None` treated as visible).
    pub async fn in_tree_async(&self, note_id: &str) -> Option<bool> {
        let manifest_abs = self.note_dir(note_id).join(MANIFEST_FILE);
        let raw = tokio::fs::read_to_string(&manifest_abs).await.ok()?;
        let manifest = parse_manifest(&raw).ok()?;
        manifest.in_tree
    }

    /// Updates `in_tree` visibility flag inside `manifest.json`.
    pub async fn set_manifest_in_tree_async(&self, note_id: &str, note_type: NoteType, title: &str, in_tree: Option<bool>) -> Result<(), ApiError> {
        let root = self.note_dir(note_id);
        let manifest_abs = root.join(MANIFEST_FILE);
        if tokio::fs::try_exists(&root).await.map_err(internal)? {
            let mut manifest = if tokio::fs::try_exists(&manifest_abs).await.map_err(internal)? {
                let raw = tokio::fs::read_to_string(&manifest_abs).await.map_err(internal)?;
                parse_manifest(&raw).unwrap_or_else(|_| default_manifest(note_id, note_type, title))
            } else {
                default_manifest(note_id, note_type, title)
            };
            manifest.in_tree = in_tree;
            let encoded = serialize_manifest(&manifest).map_err(refused)?;
            vibevalley_kit::fs::write(&manifest_abs, encoded.as_bytes()).await.map_err(internal)?;
            refresh_manifest_files_async(&root, note_id, note_type, title).await?;
            self.mirror_manifest_from_disk_async(note_id).await?;
        }
        Ok(())
    }

    /// Reconciles live `<home>/note/<id>/` to the exact `files` map (atomic file writes + deletes).
    pub async fn materialize_directory_async(
        &self,
        note_id: &str,
        note_type: NoteType,
        title: &str,
        files: &BTreeMap<String, Vec<u8>>,
    ) -> Result<(Vec<NoteFileMeta>, Vec<String>), ApiError> {
        let root = self.note_dir(note_id);
        let now_at = self.clock.now_ms();
        for rel_dir in type_spec(note_type).default_dirs {
            tokio::fs::create_dir_all(root.join(rel_dir)).await.map_err(internal)?;
        }
        let current = collect_relative_files_async(&root).await.map_err(internal)?;
        let mut deleted = Vec::new();
        for old_rel in current.keys() {
            if old_rel != MANIFEST_FILE && !files.contains_key(old_rel) {
                let _ = tokio::fs::remove_file(root.join(old_rel)).await;
                if self.mirrors_to_remote() {
                    let _ = self.backend.delete(&Self::object_key(note_id, old_rel)).await;
                }
                deleted.push(old_rel.clone());
            }
        }
        let mut updated_metas = Vec::new();
        for (rel, bytes) in files {
            let abs = root.join(rel);
            let hash = sha256_hex(bytes);
            let unchanged = if current.contains_key(rel)
                && let Ok(meta) = tokio::fs::metadata(&abs).await
                && meta.len() == bytes.len() as u64
            {
                let mtime = mtime_ms(meta.modified(), now_at);
                let cache_key = (abs.clone(), meta.len(), mtime);
                let existing_hash = self.file_hash_cache.get(&cache_key);
                let existing_hash = match existing_hash {
                    Some(h) => Some(h),
                    None => tokio::fs::read(&abs).await.ok().map(|disk| {
                        let h = sha256_hex(&disk);
                        self.file_hash_cache.put(cache_key, h.clone());
                        h
                    }),
                };
                if existing_hash.as_deref() == Some(hash.as_str()) { Some(mtime) } else { None }
            } else {
                None
            };

            let updated_at = if let Some(existing_mtime) = unchanged {
                existing_mtime
            } else {
                vibevalley_kit::fs::write(&abs, bytes).await.map_err(internal)?;
                self.mirror_live_file_async(note_id, rel, bytes).await?;
                let meta = tokio::fs::metadata(&abs).await.map_err(internal)?;
                let mtime = mtime_ms(meta.modified(), now_at);
                self.file_hash_cache.put((abs, meta.len(), mtime), hash.clone());
                mtime
            };
            updated_metas.push(NoteFileMeta {
                path: rel.clone(),
                mime: infer_mime(rel).to_owned(),
                size: bytes.len() as i64,
                hash,
                updated_at,
            });
        }
        if !files.contains_key(MANIFEST_FILE) {
            refresh_manifest_files_async(&root, note_id, note_type, title).await?;
            self.mirror_manifest_from_disk_async(note_id).await?;
        }
        Ok((updated_metas, deleted))
    }

    /// Creates an immutable snapshot under `<home>/note_snapshot/<id>/<storage_id>/` and returns `(storage_id, total_bytes)`.
    pub async fn snapshot_version_async(&self, note_id: &str) -> Result<(String, i64), ApiError> {
        let src_root = self.note_dir(note_id);
        let storage_id = uuid::Uuid::now_v7().to_string();
        let dst_root = self.snapshot_dir(note_id, &storage_id);
        if !tokio::fs::try_exists(&src_root).await.map_err(internal)? {
            return Err(internal("note directory does not exist for snapshotting"));
        }
        let files = collect_relative_files_async(&src_root).await.map_err(internal)?;
        let mut total_bytes: i64 = 0;
        for (rel, abs) in files {
            let bytes = tokio::fs::read(&abs).await.map_err(internal)?;
            total_bytes += bytes.len() as i64;
            vibevalley_kit::fs::write(&dst_root.join(&rel), &bytes).await.map_err(internal)?;
            if self.mirrors_to_remote() {
                let key = Self::snapshot_object_key(note_id, &storage_id, &rel);
                self.backend.put(&key, bytes, Some(infer_mime(&rel))).await.map_err(internal)?;
            }
        }
        Ok((storage_id, total_bytes))
    }

    /// Deletes `<home>/note/<id>/` and any version snapshots under `<home>/note_snapshot/<id>/`.
    pub async fn delete_directory_async(&self, note_id: &str) -> Result<(), ApiError> {
        self.preview_cache.forget(note_id);
        self.cover_cache.forget(note_id);
        let live = self.rooted_note_dir(note_id)?.into_path_buf();
        let nid = vibevalley_kit::fs::NoteId::parse(note_id).map_err(|e| refused(format!("invalid note id '{note_id}': {e}")))?;
        let snap = vibevalley_kit::fs::RootedPath::new(&self.snapshot_root)
            .and_then(|r| r.join(&nid.as_rel_path()))
            .map_err(|e| refused(format!("invalid snapshot path '{note_id}': {e}")))?
            .into_path_buf();
        if tokio::fs::try_exists(&live).await.map_err(internal)? {
            tokio::fs::remove_dir_all(&live).await.map_err(internal)?;
        }
        if tokio::fs::try_exists(&snap).await.map_err(internal)? {
            tokio::fs::remove_dir_all(&snap).await.map_err(internal)?;
        }
        if self.mirrors_to_remote() {
            for prefix in [format!("note/{note_id}/"), format!("note_snapshot/{note_id}/")] {
                if let Ok(objs) = self.backend.list(&prefix).await {
                    for obj in objs {
                        let _ = self.backend.delete(&obj.key).await;
                    }
                }
            }
        }
        Ok(())
    }

    async fn resolve_frame_path_async(&self, root: &Path, preview: &mut NotePreview) {
        let resolved = match preview_frame_asset(preview) {
            Some(rel) if validate_note_path(rel).ok() == Some(NotePathZone::Asset) => {
                match vibevalley_kit::fs::RootedPath::new(root).and_then(|r| r.join_str(rel)) {
                    Ok(confined) if tokio::fs::metadata(confined.as_path()).await.is_ok_and(|m| m.is_file()) => {
                        Some(confined.as_path().to_string_lossy().into_owned())
                    }
                    _ => None,
                }
            }
            _ => None,
        };
        set_preview_frame_path(preview, resolved);
    }

    /// Hydrates a cached `NotePreview` with live local paths (e.g. `Media.frame_path`).
    pub async fn hydrate_preview_async(&self, note_id: &str, preview: &mut NotePreview) {
        let root = self.note_dir(note_id);
        self.resolve_frame_path_async(&root, preview).await;
    }

    /// Extracts (or serves from cache) a lightweight structured [`NotePreview`] keyed by `(note_id, seq)`.
    pub async fn preview_async(&self, note_id: &str, note_type: NoteType, seq: i64) -> NotePreview {
        if let Some((cached_seq, cached)) = self.preview_cache.get(note_id)
            && cached_seq == seq
        {
            return cached;
        }

        let root = self.note_dir(note_id);
        let cache_file = root.join(PREVIEW_CACHE_FILE);
        if let Ok(mut disk) = vibevalley_kit::fs::read_json::<StoredPreviewCache>(&cache_file).await
            && disk.schema_version == PREVIEW_CACHE_VERSION
            && disk.seq == seq
        {
            self.resolve_frame_path_async(&root, &mut disk.preview).await;
            self.preview_cache.put(note_id.to_owned(), (seq, disk.preview.clone()));
            return disk.preview;
        }

        let mut files = BTreeMap::new();
        if let Ok(paths) = collect_relative_files_async(&root).await {
            for (rel, abs) in paths {
                if rel.starts_with("structure/") {
                    let within_cap = tokio::fs::metadata(&abs)
                        .await
                        .is_ok_and(|m| m.is_file() && m.len() <= PREVIEW_STRUCTURE_MAX_BYTES);
                    if within_cap && let Ok(bytes) = tokio::fs::read(&abs).await {
                        files.insert(rel, bytes);
                    }
                } else if rel.starts_with("asset/") {
                    files.insert(rel, Vec::new());
                }
            }
        }

        let mut preview = extract_note_preview(note_type, &files);
        self.resolve_frame_path_async(&root, &mut preview).await;

        if tokio::fs::try_exists(&root).await.unwrap_or(false) {
            let _ = vibevalley_kit::fs::write_json(
                &cache_file,
                &StoredPreviewCache {
                    schema_version: PREVIEW_CACHE_VERSION,
                    seq,
                    preview: preview.clone(),
                },
            )
            .await;
        }

        self.preview_cache.put(note_id.to_owned(), (seq, preview.clone()));
        preview
    }

    async fn read_cover_from_disk_async(&self, note_id: &str) -> Option<NoteCover> {
        let root = self.note_dir(note_id);
        if let Ok(meta) = vibevalley_kit::fs::read_json::<StoredCoverMeta>(root.join(COVER_META_FILE)).await
            && is_safe_cover_file(&meta.file)
        {
            let abs = root.join(&meta.file);
            if tokio::fs::metadata(&abs).await.is_ok_and(|m| m.is_file()) {
                let canonical = tokio::fs::canonicalize(&abs).await.unwrap_or(abs);
                return Some(cover_wire(note_id, &canonical, &meta));
            }
        }
        // Fallback: hydrate from manifest.json `meta["cover"]` when `.cover.json` is absent.
        let manifest_raw = tokio::fs::read_to_string(root.join(MANIFEST_FILE)).await.ok()?;
        let manifest = parse_manifest(&manifest_raw).ok()?;
        let cover_val = manifest.meta.get("cover")?;
        let mc = serde_json::from_value::<ManifestCoverMeta>(cover_val.clone()).ok()?;
        if !is_safe_cover_file(&mc.asset_path) {
            return None;
        }
        let abs = root.join(&mc.asset_path);
        if !tokio::fs::metadata(&abs).await.is_ok_and(|m| m.is_file()) {
            return None;
        }
        let canonical = tokio::fs::canonicalize(&abs).await.unwrap_or(abs);
        let stored = StoredCoverMeta {
            file: mc.asset_path.clone(),
            mime: mc.mime,
            seq: 0,
            width: mc.width,
            height: mc.height,
            asset_path: Some(mc.asset_path),
            focal_y: mc.focal_y,
            source: mc.source,
            prompt: mc.prompt,
            updated_at: mc.updated_at,
        };
        Some(cover_wire(note_id, &canonical, &stored))
    }

    /// Reads the cover metadata for `note_id` if present (cached in memory).
    pub async fn cover_async(&self, note_id: &str) -> Option<NoteCover> {
        let Ok(cover) = self
            .cover_cache
            .remember(note_id.to_owned(), || async {
                Ok::<_, std::convert::Infallible>(self.read_cover_from_disk_async(note_id).await)
            })
            .await;
        cover
    }

    async fn cleanup_dot_cover_files_async(root: &Path, keep: Option<&str>) {
        if let Ok(mut rd) = tokio::fs::read_dir(root).await {
            while let Ok(Some(entry)) = rd.next_entry().await {
                let name = entry.file_name();
                let name_str = name.to_string_lossy();
                if name_str.starts_with(".cover") && name_str != COVER_META_FILE && keep != Some(name_str.as_ref()) {
                    let _ = tokio::fs::remove_file(entry.path()).await;
                }
            }
        }
    }

    async fn cleanup_asset_cover_files_async(&self, note_id: &str, root: &Path, keep_rel: Option<&str>) -> Result<Vec<String>, ApiError> {
        let mut deleted = Vec::new();
        let asset_dir = root.join("asset");
        if let Ok(mut rd) = tokio::fs::read_dir(&asset_dir).await {
            while let Ok(Some(entry)) = rd.next_entry().await {
                let name = entry.file_name();
                let name_str = name.to_string_lossy();
                if name_str.starts_with("cover.") {
                    let rel = format!("asset/{name_str}");
                    if keep_rel != Some(rel.as_str()) {
                        let _ = tokio::fs::remove_file(entry.path()).await;
                        if self.mirrors_to_remote() {
                            let _ = self.backend.delete(&Self::object_key(note_id, &rel)).await;
                        }
                        deleted.push(rel);
                    }
                }
            }
        }
        Ok(deleted)
    }

    async fn update_manifest_cover_async(
        &self,
        root: &Path,
        note_id: &str,
        note_type: NoteType,
        title: &str,
        cover_meta: Option<&ManifestCoverMeta>,
    ) -> Result<bool, ApiError> {
        let manifest_abs = root.join(MANIFEST_FILE);
        let exists = tokio::fs::try_exists(&manifest_abs).await.map_err(internal)?;
        if !exists && cover_meta.is_none() {
            return Ok(false);
        }
        let mut manifest = if exists {
            let raw = tokio::fs::read_to_string(&manifest_abs).await.map_err(internal)?;
            parse_manifest(&raw).unwrap_or_else(|_| default_manifest(note_id, note_type, title))
        } else {
            default_manifest(note_id, note_type, title)
        };
        manifest.id = note_id.to_owned();
        manifest.note_type = note_type;
        manifest.title = title.to_owned();
        if manifest.entry.trim().is_empty() {
            manifest.entry = type_spec(note_type).entry_path.to_owned();
        }
        let had_cover = manifest.meta.contains_key("cover");
        match cover_meta {
            Some(cm) => {
                manifest.meta.insert("cover".to_owned(), serde_json::to_value(cm).map_err(internal)?);
            }
            None => {
                manifest.meta.remove("cover");
            }
        }
        let files_map = collect_relative_files_async(root).await.map_err(internal)?;
        manifest.files = files_map.into_keys().filter(|p| p != MANIFEST_FILE).collect();
        let encoded = serialize_manifest(&manifest).map_err(refused)?;
        vibevalley_kit::fs::write(&manifest_abs, encoded.as_bytes()).await.map_err(internal)?;
        self.mirror_live_file_async(note_id, MANIFEST_FILE, encoded.as_bytes()).await?;
        Ok(cover_meta.is_some() || had_cover)
    }

    async fn file_meta_for_async(&self, root: &Path, rel: &str, fallback_at: i64) -> Result<NoteFileMeta, ApiError> {
        let abs = root.join(rel);
        let bytes = tokio::fs::read(&abs).await.map_err(internal)?;
        let meta = tokio::fs::metadata(&abs).await.map_err(internal)?;
        Ok(NoteFileMeta {
            mime: infer_mime(rel).to_owned(),
            size: bytes.len() as i64,
            hash: sha256_hex(&bytes),
            updated_at: mtime_ms(meta.modified(), fallback_at),
            path: rel.to_owned(),
        })
    }

    async fn clear_cover_async(&self, note_id: &str, note_type: NoteType, title: &str) -> Result<CoverMutation, ApiError> {
        let root = self.note_dir(note_id);
        let now_at = self.clock.now_ms();
        let _ = tokio::fs::remove_file(root.join(COVER_META_FILE)).await;
        Self::cleanup_dot_cover_files_async(&root, None).await;
        let deleted_files = self.cleanup_asset_cover_files_async(note_id, &root, None).await?;
        let manifest_changed = self.update_manifest_cover_async(&root, note_id, note_type, title, None).await?;
        let touched_directory = !deleted_files.is_empty() || manifest_changed;
        let written_files = if manifest_changed && tokio::fs::try_exists(root.join(MANIFEST_FILE)).await.unwrap_or(false) {
            vec![self.file_meta_for_async(&root, MANIFEST_FILE, now_at).await?]
        } else {
            Vec::new()
        };
        self.cover_cache.put(note_id.to_owned(), None);
        Ok(CoverMutation {
            cover: None,
            written_files,
            deleted_files,
            touched_directory,
        })
    }

    async fn update_cover_focal_only_async(
        &self,
        note_id: &str,
        note_type: NoteType,
        title: &str,
        focal_y: Option<JsNumber>,
    ) -> Result<CoverMutation, ApiError> {
        let clamped = clamp_focal_y(focal_y)?.ok_or_else(|| refused("note.cover.set requires clear, focalY, assetPath, or data/mime"))?;
        let root = self.note_dir(note_id);
        let existing = self.cover_async(note_id).await.ok_or_else(|| refused("no existing cover to reposition"))?;
        let now_at = self.clock.now_ms();
        let mut stored = if let Ok(parsed) = vibevalley_kit::fs::read_json::<StoredCoverMeta>(root.join(COVER_META_FILE)).await {
            parsed
        } else {
            let file_rel = existing.asset_path.clone().unwrap_or_else(|| {
                Path::new(&existing.path)
                    .file_name()
                    .map(|n| n.to_string_lossy().into_owned())
                    .unwrap_or_default()
            });
            StoredCoverMeta {
                file: file_rel,
                mime: existing.mime.clone(),
                seq: existing.seq,
                width: existing.width,
                height: existing.height,
                asset_path: existing.asset_path.clone(),
                focal_y: existing.focal_y.map(|n| n.0),
                source: existing.source.clone(),
                prompt: existing.prompt.clone(),
                updated_at: existing.updated_at,
            }
        };
        stored.focal_y = Some(clamped);
        stored.updated_at = now_at;
        vibevalley_kit::fs::write_json(&root.join(COVER_META_FILE), &stored).await.map_err(internal)?;

        let mut written_files = Vec::new();
        let mut touched_directory = false;
        if let Some(ref asset_path) = stored.asset_path {
            let mc = ManifestCoverMeta {
                asset_path: asset_path.clone(),
                mime: stored.mime.clone(),
                width: stored.width,
                height: stored.height,
                focal_y: stored.focal_y,
                source: stored.source.clone(),
                prompt: stored.prompt.clone(),
                updated_at: now_at,
            };
            if self.update_manifest_cover_async(&root, note_id, note_type, title, Some(&mc)).await? {
                touched_directory = true;
                written_files.push(self.file_meta_for_async(&root, MANIFEST_FILE, now_at).await?);
            }
        }
        let abs = root.join(&stored.file);
        let canonical = tokio::fs::canonicalize(&abs).await.unwrap_or(abs);
        let wire = cover_wire(note_id, &canonical, &stored);
        self.cover_cache.put(note_id.to_owned(), Some(wire.clone()));
        Ok(CoverMutation {
            cover: Some(wire),
            written_files,
            deleted_files: Vec::new(),
            touched_directory,
        })
    }

    async fn persist_directory_cover_async(&self, input: DirectoryCoverInput<'_>) -> Result<CoverMutation, ApiError> {
        let DirectoryCoverInput {
            note_id,
            note_type,
            title,
            next_seq,
            bytes,
            canonical_mime,
            ext,
            width,
            height,
            focal_y,
            source,
            prompt,
        } = input;
        let root = self.note_dir(note_id);
        tokio::fs::create_dir_all(root.join("asset")).await.map_err(internal)?;
        let now_at = self.clock.now_ms();
        // The name carries the content hash: the desktop image layer keys decoded pixels by file path, so a
        // replaced cover under an unchanged name would keep showing the old picture.
        let rel = format!("asset/cover.{}.{ext}", &sha256_hex(bytes)[..COVER_HASH_CHARS]);
        let abs = root.join(&rel);

        let files_map = collect_relative_files_async(&root).await.map_err(internal)?;
        if !files_map.contains_key(&rel) && files_map.len() >= FILE_MAX_COUNT {
            return Err(refused(format!("note exceeds {FILE_MAX_COUNT} file limit")));
        }

        vibevalley_kit::fs::write(&abs, bytes).await.map_err(internal)?;
        self.mirror_live_file_async(note_id, &rel, bytes).await?;
        let deleted_files = self.cleanup_asset_cover_files_async(note_id, &root, Some(&rel)).await?;
        Self::cleanup_dot_cover_files_async(&root, None).await;

        let mc = ManifestCoverMeta {
            asset_path: rel.clone(),
            mime: canonical_mime.to_owned(),
            width,
            height,
            focal_y,
            source: source.clone(),
            prompt: prompt.clone(),
            updated_at: now_at,
        };
        let _ = self.update_manifest_cover_async(&root, note_id, note_type, title, Some(&mc)).await?;

        let stored = StoredCoverMeta {
            file: rel.clone(),
            mime: canonical_mime.to_owned(),
            seq: next_seq,
            width,
            height,
            asset_path: Some(rel.clone()),
            focal_y,
            source,
            prompt,
            updated_at: now_at,
        };
        vibevalley_kit::fs::write_json(&root.join(COVER_META_FILE), &stored).await.map_err(internal)?;

        let canonical = tokio::fs::canonicalize(&abs).await.unwrap_or(abs);
        let wire = cover_wire(note_id, &canonical, &stored);
        self.cover_cache.put(note_id.to_owned(), Some(wire.clone()));

        let written_files = vec![
            self.file_meta_for_async(&root, &rel, now_at).await?,
            self.file_meta_for_async(&root, MANIFEST_FILE, now_at).await?,
        ];
        Ok(CoverMutation {
            cover: Some(wire),
            written_files,
            deleted_files,
            touched_directory: true,
        })
    }

    /// Sets, repositions, or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture).
    pub async fn mutate_cover_async(
        &self,
        note_id: &str,
        note_type: NoteType,
        title: &str,
        current_seq: i64,
        req: &NoteCoverSetRequest,
    ) -> Result<CoverMutation, ApiError> {
        if req.clear == Some(true) {
            return self.clear_cover_async(note_id, note_type, title).await;
        }
        let source = req.source.trimmed_non_empty().map(str::to_owned);
        let prompt = req.prompt.trimmed_non_empty().map(str::to_owned);
        let focal_y = clamp_focal_y(req.focal_y)?;

        if req.asset_path.is_none() && req.data.is_none() && req.mime.is_none() {
            return self.update_cover_focal_only_async(note_id, note_type, title, req.focal_y).await;
        }

        if let Some(raw_ap) = req.asset_path.trimmed_non_empty() {
            let (bytes, canonical_mime, ext, w, h, default_source) = if raw_ap.starts_with("preset:") {
                let (bytes, mime, ext) = read_preset_asset_async(raw_ap).await?;
                let (_, _, w, h) = validate_image_bytes(&bytes, false)?;
                (bytes, mime, ext, w, h, "preset")
            } else {
                let zone = validate_note_path(raw_ap).map_err(refused)?;
                if zone != NotePathZone::Asset {
                    return Err(refused("cover assetPath must reside under asset/ or be a preset:*"));
                }
                let abs = self.note_dir(note_id).join(raw_ap);
                let bytes = tokio::fs::read(&abs).await.map_err(|_| missing_note_or_file(title, raw_ap))?;
                if bytes.len() > ASSET_FILE_MAX_BYTES {
                    return Err(refused(format!("cover exceeds {ASSET_FILE_MAX_BYTES} byte limit")));
                }
                let (mime, ext, w, h) = validate_image_bytes(&bytes, false)?;
                (bytes, mime, ext, w, h, "asset")
            };
            return self
                .persist_directory_cover_async(DirectoryCoverInput {
                    note_id,
                    note_type,
                    title,
                    next_seq: current_seq + 1,
                    bytes: &bytes,
                    canonical_mime,
                    ext,
                    width: Some(req.width.unwrap_or(w)),
                    height: Some(req.height.unwrap_or(h)),
                    focal_y,
                    source: source.or_else(|| Some(default_source.to_owned())),
                    prompt,
                })
                .await;
        }

        let mime_raw = req.mime.as_deref().unwrap_or("");
        let Some((canonical_mime, ext)) = cover_ext_for_mime(mime_raw) else {
            return Err(refused("cover mime must be image/png, image/jpeg, or image/webp"));
        };
        let bytes = base64::engine::general_purpose::STANDARD
            .decode(req.data.as_deref().unwrap_or("").trim())
            .map_err(|e| refused(format!("cover: invalid base64 content: {e}")))?;
        if bytes.is_empty() {
            return Err(refused("cover image data is empty"));
        }
        if bytes.len() > COVER_MAX_BYTES {
            return Err(refused(format!("cover exceeds {COVER_MAX_BYTES} byte limit")));
        }
        let (detected_mime, _, inferred_w, inferred_h) = validate_image_bytes(&bytes, false)?;
        if detected_mime != canonical_mime {
            return Err(refused(format!("cover bytes do not match {canonical_mime}")));
        }

        let width = req.width.or(Some(inferred_w));
        let height = req.height.or(Some(inferred_h));
        let is_capture = req.seq.is_some() && matches!(source.as_deref(), None | Some("capture"));
        if !is_capture {
            return self
                .persist_directory_cover_async(DirectoryCoverInput {
                    note_id,
                    note_type,
                    title,
                    next_seq: current_seq + 1,
                    bytes: &bytes,
                    canonical_mime,
                    ext,
                    width,
                    height,
                    focal_y,
                    source: source.or_else(|| Some("upload".to_owned())),
                    prompt,
                })
                .await;
        }

        let seq = req.seq.unwrap_or(0);
        if let Some(existing) = self.cover_async(note_id).await
            && existing.seq > seq
        {
            return Ok(CoverMutation {
                cover: Some(existing),
                written_files: Vec::new(),
                deleted_files: Vec::new(),
                touched_directory: false,
            });
        }

        let root = self.note_dir(note_id);
        tokio::fs::create_dir_all(&root).await.map_err(internal)?;
        let updated_at = self.clock.now_ms();
        let filename = format!(".cover-{seq}-{updated_at}.{ext}");
        let stored = StoredCoverMeta {
            file: filename.clone(),
            mime: canonical_mime.to_owned(),
            seq,
            width,
            height,
            asset_path: None,
            focal_y,
            source,
            prompt,
            updated_at,
        };
        let cover_abs = root.join(&filename);
        vibevalley_kit::fs::write(&cover_abs, &bytes).await.map_err(internal)?;
        vibevalley_kit::fs::write_json(&root.join(COVER_META_FILE), &stored).await.map_err(internal)?;
        Self::cleanup_dot_cover_files_async(&root, Some(&filename)).await;

        let canonical = tokio::fs::canonicalize(&cover_abs).await.unwrap_or(cover_abs);
        let wire = cover_wire(note_id, &canonical, &stored);
        self.cover_cache.put(note_id.to_owned(), Some(wire.clone()));
        Ok(CoverMutation {
            cover: Some(wire),
            written_files: Vec::new(),
            deleted_files: Vec::new(),
            touched_directory: false,
        })
    }

    /// Stores a derived auto-captured cover image under `<home>/note/<id>/.cover-<seq>-<ts>.<ext>` + `.cover.json`.
    pub async fn write_cover_async(&self, note_id: &str, req: &NoteCoverSetRequest) -> Result<NoteCover, ApiError> {
        let mutation = self.mutate_cover_async(note_id, NoteType::Doc, "note", 0, req).await?;
        mutation.cover.ok_or_else(|| refused("cover was cleared"))
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ManifestCoverMeta {
    asset_path: String,
    mime: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    width: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    height: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    focal_y: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    source: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    prompt: Option<String>,
    updated_at: i64,
}

struct DirectoryCoverInput<'a> {
    note_id: &'a str,
    note_type: NoteType,
    title: &'a str,
    next_seq: i64,
    bytes: &'a [u8],
    canonical_mime: &'a str,
    ext: &'a str,
    width: Option<u32>,
    height: Option<u32>,
    focal_y: Option<f64>,
    source: Option<String>,
    prompt: Option<String>,
}

#[cfg(test)]
mod tests {
    use std::collections::BTreeMap;
    #[cfg(unix)]
    use std::os::unix::fs::MetadataExt as _;

    use super::*;

    #[tokio::test]
    async fn materialize_directory_skips_rewriting_unchanged_files() {
        let dir = tempfile::tempdir().expect("tempdir");
        let storage = NoteStorage::open(dir.path(), vibevalley_kit::core::system_clock());
        let mut files = BTreeMap::new();
        files.insert("structure/doc.json".to_owned(), b"{\"blocks\":[]}".to_vec());
        files.insert("asset/hero.bin".to_owned(), vec![42u8; 4096]);

        storage
            .materialize_directory_async("n1", NoteType::Doc, "Title", &files)
            .await
            .expect("initial materialize");

        let asset_path = dir.path().join("note/n1/asset/hero.bin");
        let doc_path = dir.path().join("note/n1/structure/doc.json");
        #[cfg(unix)]
        let asset_ino_before = std::fs::metadata(&asset_path).expect("asset meta").ino();
        #[cfg(unix)]
        let doc_ino_before = std::fs::metadata(&doc_path).expect("doc meta").ino();

        // Update only structure/doc.json; asset/hero.bin is untouched and must not be atomically rewritten.
        files.insert("structure/doc.json".to_owned(), b"{\"blocks\":[{\"id\":\"1\"}]}".to_vec());
        storage
            .materialize_directory_async("n1", NoteType::Doc, "Title", &files)
            .await
            .expect("second materialize");

        #[cfg(unix)]
        {
            let asset_ino_after = std::fs::metadata(&asset_path).expect("asset meta after").ino();
            let doc_ino_after = std::fs::metadata(&doc_path).expect("doc meta after").ino();
            assert_eq!(asset_ino_before, asset_ino_after, "unchanged asset must not be rewritten");
            assert_ne!(doc_ino_before, doc_ino_after, "changed doc must be atomically rewritten");
        }
        assert_eq!(std::fs::read(&doc_path).expect("read doc"), b"{\"blocks\":[{\"id\":\"1\"}]}");
    }
}
