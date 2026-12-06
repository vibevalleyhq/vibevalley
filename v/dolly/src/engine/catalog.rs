use std::{
    collections::{BTreeMap, HashSet},
    fs,
    path::{Path, PathBuf},
    time::{SystemTime, UNIX_EPOCH},
};

use serde::{Deserialize, Serialize};
use serde_json::Value;

const DEFAULT_WIDTH: u32 = 1920;
const DEFAULT_HEIGHT: u32 = 1080;
const DEFAULT_FPS: u32 = 60;
const MAX_SCAN_DEPTH: usize = 4;

const SKIPPED_DIRS: &[&str] = &[
    "node_modules",
    ".build",
    ".git",
    ".dolly",
    ".swiftpm",
    "out",
    "dist",
    "vendor",
    "lib",
    "Packages",
    "Sources",
    "experiments",
    "target",
    "frames",
    ".types",
];

const SKIPPED_ROOT_SUBPATHS: &[&str] = &["src/templates", "tools", "apps"];

/// Discovery metadata for a single Dolly project in the workspace.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ProjectEntry {
    pub name: String,
    pub project: String,
    pub entry_path: PathBuf,
    pub width: u32,
    pub height: u32,
    pub fps: u32,
    pub built: bool,
    pub stale: bool,
    pub poster_path: Option<PathBuf>,
    pub modified_epoch: u64,
    pub is_main: bool,
    pub blurb: String,
    pub atlas_path: Option<PathBuf>,
    pub thumbs_manifest_path: Option<PathBuf>,
    pub duration: Option<f64>,
    pub thumbs_columns: Option<u32>,
    pub thumbs_rows: Option<u32>,
    pub thumbs_times: Vec<f64>,
    pub aspect: String,
    pub rendered_bytes: Option<u64>,
    pub rendered_day: Option<String>,
}

/// Scans `repo_root` for Dolly projects under `src/projects/` (or `projects/` if present)
/// as well as `Tests/Projects/` (with `is_main = false`), falling back to `repo_root` itself
/// when neither main projects directory exists.
pub fn scan_workspace(repo_root: &Path) -> Vec<ProjectEntry> {
    let mut entries = Vec::new();
    let main_roots: Vec<PathBuf> = ["src/projects", "projects"]
        .iter()
        .map(|sub| repo_root.join(sub))
        .filter(|path| path.is_dir())
        .collect();
    let test_root = repo_root.join("Tests/Projects");
    let has_test_root = test_root.is_dir();

    if main_roots.is_empty() && !has_test_root {
        visit_dir(repo_root, repo_root, 0, true, &mut entries);
    } else {
        for root in main_roots {
            visit_dir(&root, repo_root, 0, true, &mut entries);
        }
        if has_test_root {
            visit_dir(&test_root, repo_root, 0, false, &mut entries);
        }
    }

    entries.sort_by(|a, b| a.name.cmp(&b.name).then_with(|| a.project.cmp(&b.project)));
    entries
}

/// Reduced aspect ratio string (e.g. `"16:9"`, `"9:16"`, `"4:5"`), matching `LibraryRules.libraryAspect`.
pub fn aspect_ratio(width: u32, height: u32) -> String {
    let g = gcd(width, height);
    if g == 0 {
        return "0:0".to_owned();
    }
    format!("{}:{}", width / g, height / g)
}

/// Parses a project README's title line blurb, matching `LibraryRules.libraryBlurb` (`# <name>: <blurb>`)
/// as well as `# <name> — <blurb>` and `# <name> - <blurb>`.
pub fn parse_blurb_line(line: &str) -> String {
    let Some(rest) = line.strip_prefix("# ") else {
        return String::new();
    };
    let mut best: Option<(usize, usize)> = None;
    for sep in [": ", " — ", " - "] {
        if let Some(pos) = rest.find(sep) {
            match best {
                Some((best_pos, _)) if best_pos <= pos => {}
                _ => best = Some((pos, sep.len())),
            }
        }
    }
    match best {
        Some((pos, len)) => rest[pos + len..].trim().to_owned(),
        None => String::new(),
    }
}

fn gcd(mut a: u32, mut b: u32) -> u32 {
    while b != 0 {
        let r = a % b;
        a = b;
        b = r;
    }
    a
}

fn read_project_blurb(dir: &Path) -> String {
    let Ok(text) = fs::read_to_string(dir.join("README.md")) else {
        return String::new();
    };
    let Some(first_line) = text.lines().next() else {
        return String::new();
    };
    parse_blurb_line(first_line)
}

#[derive(Default)]
struct ThumbsManifestSummary {
    duration: Option<f64>,
    columns: Option<u32>,
    rows: Option<u32>,
    times: Vec<f64>,
}

fn parse_thumbs_manifest(path: &Path) -> ThumbsManifestSummary {
    let Ok(text) = fs::read_to_string(path) else {
        return ThumbsManifestSummary::default();
    };
    let Ok(value) = serde_json::from_str::<Value>(&text) else {
        return ThumbsManifestSummary::default();
    };

    let duration = value.get("duration").and_then(Value::as_f64).filter(|v| v.is_finite() && *v >= 0.0);
    let columns = value.get("columns").and_then(json_positive_u32);
    let rows = value.get("rows").and_then(json_positive_u32);
    let times = value
        .get("times")
        .and_then(Value::as_array)
        .map(|arr| arr.iter().filter_map(Value::as_f64).filter(|v| v.is_finite()).collect())
        .unwrap_or_default();

    ThumbsManifestSummary {
        duration,
        columns,
        rows,
        times,
    }
}

fn find_rendered_output(repo_root: &Path, project_name: &str, folder_name: &str, stem: &str) -> (Option<u64>, Option<String>) {
    let out_dir = repo_root.join("out");
    let mut candidates = Vec::with_capacity(3);
    if !project_name.is_empty() {
        candidates.push(out_dir.join(format!("{project_name}.mp4")));
    }
    if !folder_name.is_empty() && folder_name != project_name {
        candidates.push(out_dir.join(format!("{folder_name}.mp4")));
    }
    if !stem.is_empty() && stem != project_name && stem != folder_name {
        candidates.push(out_dir.join(format!("{stem}.mp4")));
    }

    for candidate in candidates {
        if let Ok(meta) = fs::metadata(&candidate)
            && meta.is_file()
        {
            let bytes = Some(meta.len());
            let day = meta.modified().ok().and_then(format_month_day);
            return (bytes, day);
        }
    }
    (None, None)
}

fn format_month_day(time: SystemTime) -> Option<String> {
    let secs = time.duration_since(UNIX_EPOCH).ok()?.as_secs() as i64;
    let (month, day) = local_month_day(secs)?;
    Some(format!("{month:02}-{day:02}"))
}

#[cfg(target_os = "macos")]
fn local_month_day(epoch_secs: i64) -> Option<(u32, u32)> {
    #[repr(C)]
    struct Tm {
        tm_sec: i32,
        tm_min: i32,
        tm_hour: i32,
        tm_mday: i32,
        tm_mon: i32,
        tm_year: i32,
        tm_wday: i32,
        tm_yday: i32,
        tm_isdst: i32,
        tm_gmtoff: isize,
        tm_zone: *const i8,
    }

    unsafe extern "C" {
        fn localtime_r(timep: *const i64, result: *mut Tm) -> *mut Tm;
    }

    let mut tm = Tm {
        tm_sec: 0,
        tm_min: 0,
        tm_hour: 0,
        tm_mday: 0,
        tm_mon: 0,
        tm_year: 0,
        tm_wday: 0,
        tm_yday: 0,
        tm_isdst: 0,
        tm_gmtoff: 0,
        tm_zone: std::ptr::null(),
    };
    let res = unsafe { localtime_r(&epoch_secs, &mut tm) };
    if res.is_null() {
        return utc_month_day(epoch_secs);
    }
    let month = u32::try_from(tm.tm_mon + 1).ok()?;
    let day = u32::try_from(tm.tm_mday).ok()?;
    Some((month, day))
}

#[cfg(not(target_os = "macos"))]
fn local_month_day(epoch_secs: i64) -> Option<(u32, u32)> {
    utc_month_day(epoch_secs)
}

/// Howard Hinnant's civil-from-days conversion (UTC fallback).
fn utc_month_day(epoch_secs: i64) -> Option<(u32, u32)> {
    let days = epoch_secs.div_euclid(86_400);
    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let doe = (z - era * 146_097) as u64;
    let yoe = (doe - doe / 1460 + doe / 36524 - doe / 146_096) / 365;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let day = (doy - (153 * mp + 2) / 5 + 1) as u32;
    let month = (if mp < 10 { mp + 3 } else { mp - 9 }) as u32;
    Some((month, day))
}

fn visit_dir(dir: &Path, repo_root: &Path, depth: usize, is_main: bool, out: &mut Vec<ProjectEntry>) {
    if depth > MAX_SCAN_DEPTH {
        return;
    }

    let found = find_projects_in_dir(dir);
    if !found.is_empty() {
        let alone = found.len() == 1;
        let folder_name = dir.file_name().and_then(|s| s.to_str()).unwrap_or("").to_owned();
        let latest_source_mtime = max_project_source_mtime(dir);
        let modified_epoch = latest_source_mtime
            .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
            .map(|d| d.as_secs())
            .unwrap_or(0);
        let blurb = read_project_blurb(dir);

        for (stem, entry_path, meta_path) in found {
            let name = if alone && !folder_name.is_empty() {
                folder_name.clone()
            } else if folder_name.is_empty() {
                stem.clone()
            } else {
                format!("{folder_name}/{stem}")
            };

            let project_target = if alone { dir } else { entry_path.as_path() };
            let project = relative_string(project_target, repo_root);
            let (width, height, fps) = parse_meta_dimensions(&meta_path);
            let aspect = aspect_ratio(width, height);

            let dolly_dir = dir.join(".dolly");
            let build_json = dolly_dir.join(format!("{stem}.build.json"));
            let poster_jpg = dolly_dir.join(format!("{stem}.poster.jpg"));
            let atlas_jpg = dolly_dir.join(format!("{stem}.thumbs.jpg"));
            let thumbs_json = dolly_dir.join(format!("{stem}.thumbs.json"));

            let build_mtime = fs::metadata(&build_json).and_then(|m| m.modified()).ok();
            let built = build_json.is_file();
            let stale = match (built, latest_source_mtime, build_mtime) {
                (true, Some(src_t), Some(build_t)) => src_t > build_t,
                _ => false,
            };
            let poster_path = poster_jpg.is_file().then_some(poster_jpg);
            let atlas_path = atlas_jpg.is_file().then_some(atlas_jpg);
            let thumbs_manifest_path = thumbs_json.is_file().then_some(thumbs_json);
            let manifest = thumbs_manifest_path.as_deref().map(parse_thumbs_manifest).unwrap_or_default();
            let (rendered_bytes, rendered_day) = find_rendered_output(repo_root, &name, &folder_name, &stem);

            out.push(ProjectEntry {
                name,
                project,
                entry_path,
                width,
                height,
                fps,
                built,
                stale,
                poster_path,
                modified_epoch,
                is_main,
                blurb: blurb.clone(),
                atlas_path,
                thumbs_manifest_path,
                duration: manifest.duration,
                thumbs_columns: manifest.columns,
                thumbs_rows: manifest.rows,
                thumbs_times: manifest.times,
                aspect,
                rendered_bytes,
                rendered_day,
            });
        }
        return;
    }

    let Ok(read_dir) = fs::read_dir(dir) else {
        return;
    };
    let mut subdirs: Vec<PathBuf> = read_dir
        .filter_map(|res| res.ok())
        .map(|entry| entry.path())
        .filter(|path| path.is_dir())
        .collect();
    subdirs.sort();

    for subdir in subdirs {
        let Some(name) = subdir.file_name().and_then(|s| s.to_str()) else {
            continue;
        };
        if name.starts_with('.') || SKIPPED_DIRS.contains(&name) {
            continue;
        }
        let rel = relative_string(&subdir, repo_root);
        if SKIPPED_ROOT_SUBPATHS.contains(&rel.as_str()) {
            continue;
        }
        visit_dir(&subdir, repo_root, depth + 1, is_main, out);
    }
}

/// Finds `<stem>.tsx`/`.ts` files paired with `<stem>.meta` in `dir`, preferring `.tsx` on duplicate stems.
fn find_projects_in_dir(dir: &Path) -> Vec<(String, PathBuf, PathBuf)> {
    let Ok(read_dir) = fs::read_dir(dir) else {
        return Vec::new();
    };

    let mut by_stem: BTreeMap<String, (PathBuf, PathBuf, bool)> = BTreeMap::new();
    for entry in read_dir.flatten() {
        let path = entry.path();
        if !path.is_file() {
            continue;
        }
        let Some(file_name) = path.file_name().and_then(|s| s.to_str()) else {
            continue;
        };
        if file_name.ends_with(".d.ts") {
            continue;
        }
        let ext = path.extension().and_then(|s| s.to_str());
        let is_tsx = match ext {
            Some("tsx") => true,
            Some("ts") => false,
            _ => continue,
        };
        let Some(stem) = path.file_stem().and_then(|s| s.to_str()) else {
            continue;
        };
        let meta_path = dir.join(format!("{stem}.meta"));
        if !meta_path.is_file() {
            continue;
        }

        match by_stem.get(stem) {
            Some((_, _, existing_tsx)) if *existing_tsx && !is_tsx => {}
            _ => {
                by_stem.insert(stem.to_owned(), (path, meta_path, is_tsx));
            }
        }
    }

    by_stem.into_iter().map(|(stem, (entry, meta, _))| (stem, entry, meta)).collect()
}

fn parse_meta_dimensions(meta_path: &Path) -> (u32, u32, u32) {
    let Ok(text) = fs::read_to_string(meta_path) else {
        return (DEFAULT_WIDTH, DEFAULT_HEIGHT, DEFAULT_FPS);
    };
    let Ok(value) = serde_json::from_str::<Value>(&text) else {
        return (DEFAULT_WIDTH, DEFAULT_HEIGHT, DEFAULT_FPS);
    };

    let (width, height) = value
        .get("shared")
        .and_then(|s| s.get("size"))
        .and_then(Value::as_array)
        .and_then(|arr| {
            if arr.len() != 2 {
                return None;
            }
            let w = json_positive_u32(&arr[0])?;
            let h = json_positive_u32(&arr[1])?;
            Some((w, h))
        })
        .unwrap_or((DEFAULT_WIDTH, DEFAULT_HEIGHT));

    let fps = value
        .get("rendering")
        .and_then(|r| r.get("fps"))
        .and_then(json_positive_u32)
        .unwrap_or(DEFAULT_FPS);

    (width, height, fps)
}

fn json_positive_u32(val: &Value) -> Option<u32> {
    if let Some(n) = val.as_u64() {
        return u32::try_from(n).ok().filter(|&v| v > 0);
    }
    if let Some(f) = val.as_f64()
        && f.is_finite()
        && f >= 1.0
        && f.fract() == 0.0
    {
        return u32::try_from(f as u64).ok().filter(|&v| v > 0);
    }
    None
}

fn max_project_source_mtime(root: &Path) -> Option<SystemTime> {
    let skip: HashSet<&str> = SKIPPED_DIRS.iter().copied().collect();
    let mut stack = vec![root.to_path_buf()];
    let mut latest: Option<SystemTime> = None;

    while let Some(dir) = stack.pop() {
        let Ok(read_dir) = fs::read_dir(&dir) else {
            continue;
        };
        for item in read_dir.flatten() {
            let path = item.path();
            let Some(name) = path.file_name().and_then(|s| s.to_str()) else {
                continue;
            };
            if name.starts_with('.') || skip.contains(name) {
                continue;
            }
            let Ok(meta) = item.metadata() else {
                continue;
            };
            if meta.is_dir() {
                stack.push(path);
            } else if meta.is_file()
                && let Ok(mtime) = meta.modified()
            {
                latest = Some(match latest {
                    Some(prev) => prev.max(mtime),
                    None => mtime,
                });
            }
        }
    }

    latest
}

fn relative_string(target: &Path, base: &Path) -> String {
    match target.strip_prefix(base) {
        Ok(rel) if !rel.as_os_str().is_empty() => rel.to_string_lossy().replace('\\', "/"),
        Ok(_) => ".".to_owned(),
        Err(_) => target.to_string_lossy().replace('\\', "/"),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::thread;
    use std::time::Duration;

    fn make_temp_dir(label: &str) -> PathBuf {
        let nanos = SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_nanos();
        let dir = std::env::temp_dir().join(format!("dolly-core-rs-catalog-{label}-{}-{nanos}", std::process::id()));
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    #[test]
    fn parses_readme_blurbs_and_aspect_ratios() {
        assert_eq!(parse_blurb_line("# P001-basic: the purple stage, B-roll"), "the purple stage, B-roll");
        assert_eq!(parse_blurb_line("# P002-demo — em-dash blurb: with colon"), "em-dash blurb: with colon");
        assert_eq!(parse_blurb_line("# P003-demo - hyphen blurb"), "hyphen blurb");
        assert_eq!(parse_blurb_line("# Test fonts"), "");
        assert_eq!(parse_blurb_line("Not a heading: ignored"), "");

        assert_eq!(aspect_ratio(1920, 1080), "16:9");
        assert_eq!(aspect_ratio(1080, 1920), "9:16");
        assert_eq!(aspect_ratio(1080, 1350), "4:5");
        assert_eq!(aspect_ratio(0, 1080), "0:1");
        assert_eq!(aspect_ratio(0, 0), "0:0");
    }

    #[test]
    fn scans_tempdir_defaults_meta_poster_thumbs_blurb_renders_and_tests() {
        let root = make_temp_dir("scan");
        let p1 = root.join("src/projects/P002-beta");
        let p2 = root.join("src/projects/P001-alpha");
        let p3 = root.join("src/projects/P003-multi");
        let t1 = root.join("Tests/Projects/T001-unit");
        let out_dir = root.join("out");
        fs::create_dir_all(p1.join(".dolly")).unwrap();
        fs::create_dir_all(p2.join(".dolly")).unwrap();
        fs::create_dir_all(&p3).unwrap();
        fs::create_dir_all(&t1).unwrap();
        fs::create_dir_all(&out_dir).unwrap();

        // P001-alpha: default meta, built, fresh, with poster, atlas, thumbs.json, README, and rendered mp4.
        fs::write(p2.join("project.tsx"), "export default {};\n").unwrap();
        fs::write(p2.join("project.meta"), r#"{"version": 1}"#).unwrap();
        fs::write(p2.join("README.md"), "# P001-alpha: opening showcase\nMore details\n").unwrap();
        thread::sleep(Duration::from_millis(20));
        fs::write(p2.join(".dolly/project.build.json"), "{}").unwrap();
        fs::write(p2.join(".dolly/project.poster.jpg"), "jpg").unwrap();
        fs::write(p2.join(".dolly/project.thumbs.jpg"), "atlas").unwrap();
        fs::write(
            p2.join(".dolly/project.thumbs.json"),
            r#"{"columns":8,"rows":6,"duration":12.5,"times":[0.5,2.5,6.0]}"#,
        )
        .unwrap();
        fs::write(out_dir.join("P001-alpha.mp4"), vec![0u8; 4096]).unwrap();

        // P002-beta: custom 1080x1920 @ 30fps, built, then source modified -> stale.
        fs::write(p1.join("project.ts"), "export default {};\n").unwrap();
        fs::write(p1.join("project.meta"), r#"{"version":1,"shared":{"size":[1080,1920]},"rendering":{"fps":30}}"#).unwrap();
        fs::write(p1.join("README.md"), "# P002-beta — vertical cut\n").unwrap();
        fs::write(p1.join(".dolly/project.build.json"), "{}").unwrap();
        thread::sleep(Duration::from_millis(30));
        fs::write(p1.join("project.ts"), "export default { changed: true };\n").unwrap();

        // P003-multi: two projects sharing one folder; .d.ts should be ignored.
        fs::write(p3.join("project.tsx"), "export default {};\n").unwrap();
        fs::write(p3.join("project.meta"), r#"{"version":1}"#).unwrap();
        fs::write(p3.join("alt.ts"), "export default {};\n").unwrap();
        fs::write(p3.join("alt.meta"), r#"{"version":1,"shared":{"size":[1080,1350]}}"#).unwrap();
        fs::write(p3.join("extra.d.ts"), "export {};\n").unwrap();
        fs::write(p3.join("extra.meta"), r#"{"version":1}"#).unwrap();

        // Tests/Projects/T001-unit: test project -> is_main == false.
        fs::write(t1.join("project.ts"), "export default {};\n").unwrap();
        fs::write(t1.join("project.meta"), r#"{"version":1}"#).unwrap();
        fs::write(t1.join("README.md"), "# T001-unit - fixture check\n").unwrap();

        let entries = scan_workspace(&root);
        let names: Vec<&str> = entries.iter().map(|e| e.name.as_str()).collect();
        assert_eq!(names, vec!["P001-alpha", "P002-beta", "P003-multi/alt", "P003-multi/project", "T001-unit",]);

        let alpha = &entries[0];
        assert_eq!(alpha.project, "src/projects/P001-alpha");
        assert_eq!((alpha.width, alpha.height, alpha.fps), (1920, 1080, 60));
        assert!(alpha.built);
        assert!(!alpha.stale);
        assert!(alpha.is_main);
        assert_eq!(alpha.blurb, "opening showcase");
        assert_eq!(alpha.aspect, "16:9");
        assert!(alpha.poster_path.is_some());
        assert!(alpha.atlas_path.is_some());
        assert!(alpha.thumbs_manifest_path.is_some());
        assert_eq!(alpha.duration, Some(12.5));
        assert_eq!(alpha.thumbs_columns, Some(8));
        assert_eq!(alpha.thumbs_rows, Some(6));
        assert_eq!(alpha.thumbs_times, vec![0.5, 2.5, 6.0]);
        assert_eq!(alpha.rendered_bytes, Some(4096));
        let day = alpha.rendered_day.as_deref().expect("rendered_day present");
        assert_eq!(day.len(), 5);
        assert_eq!(&day[2..3], "-");
        assert!(alpha.modified_epoch > 0);

        let beta = &entries[1];
        assert_eq!(beta.project, "src/projects/P002-beta");
        assert_eq!((beta.width, beta.height, beta.fps), (1080, 1920, 30));
        assert_eq!(beta.aspect, "9:16");
        assert_eq!(beta.blurb, "vertical cut");
        assert!(beta.is_main);
        assert!(beta.built);
        assert!(beta.stale);
        assert!(beta.poster_path.is_none());
        assert!(beta.atlas_path.is_none());
        assert!(beta.rendered_bytes.is_none());

        assert_eq!(entries[2].project, "src/projects/P003-multi/alt.ts");
        assert_eq!(entries[2].aspect, "4:5");
        assert_eq!(entries[3].project, "src/projects/P003-multi/project.tsx");

        let test_proj = &entries[4];
        assert_eq!(test_proj.project, "Tests/Projects/T001-unit");
        assert!(!test_proj.is_main);
        assert_eq!(test_proj.blurb, "fixture check");

        let _ = fs::remove_dir_all(&root);
    }

    #[test]
    fn scans_real_repo_projects_if_present() {
        let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
        let Some(repo_root) = manifest_dir.ancestors().find(|dir| dir.join("src/projects/P001-basic/project.meta").is_file()) else {
            return;
        };

        let entries = scan_workspace(repo_root);
        assert!(!entries.is_empty());
        assert!(entries.windows(2).all(|w| w[0].name <= w[1].name));
        let p001 = entries.iter().find(|e| e.name == "P001-basic").expect("P001-basic must be discovered");
        assert_eq!(p001.project, "src/projects/P001-basic");
        assert!(p001.is_main);
        assert_eq!((p001.width, p001.height, p001.fps), (1920, 1080, 60));
        assert_eq!(p001.aspect, "16:9");
        assert!(!p001.blurb.is_empty());

        if repo_root.join("Tests/Projects").is_dir() {
            assert!(
                entries.iter().any(|e| !e.is_main),
                "Tests/Projects entries should be discovered with is_main = false"
            );
        }
    }
}
