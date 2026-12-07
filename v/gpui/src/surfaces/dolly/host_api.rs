//! Non-blocking `dolly.*` RPC handlers connecting the full Dolly Studio UI inside `/video`
//! to `PlaybackEngine`, `DollyEngine`, and the workspace catalog (using `v_core` executors).

use std::fs;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::Arc;

use nsh_engine::{HostCall, HostChannel};
use serde_json::{Value, json};
use v_core::sync::Mutex;
use v_dolly::engine::catalog::scan_workspace;

use super::DollyStudioRuntime;
use super::timeline::{TimelineData, TimelineLook, TimelineProblem};

fn spawn_reply(call: HostCall, work: impl FnOnce() -> Result<Value, String> + Send + 'static) {
    v_core::rt::current_or_global_handle().spawn_blocking(move || match work() {
        Ok(val) => call.resolve(val),
        Err(err) => call.reject(err),
    });
}

fn project_matches(a: &str, b: &str, repo_root: &Path) -> bool {
    if a == b {
        return true;
    }
    let norm = |s: &str| -> String {
        let p = Path::new(s);
        if let Ok(rel) = p.strip_prefix(repo_root) {
            rel.to_string_lossy().replace('\\', "/")
        } else {
            s.trim_start_matches("./").replace('\\', "/")
        }
    };
    let na = norm(a);
    let nb = norm(b);
    na == nb || na.ends_with(&nb) || nb.ends_with(&na)
}

fn resolve_abs_path(repo_root: &Path, raw: &str) -> PathBuf {
    let p = PathBuf::from(raw);
    if p.is_absolute() { p } else { repo_root.join(p) }
}

fn sync_timeline_activity(activity: &Value, active_project: Option<&str>, fps: u32, repo_root: &Path, timeline: &Arc<Mutex<TimelineData>>) {
    let Some(project) = active_project else {
        return;
    };

    let mut frames = Vec::new();
    let mut parsed_looks = Vec::new();
    if let Some(looks) = activity.get("looks").and_then(Value::as_array) {
        for look in looks {
            let Some(look_proj) = look.get("project").and_then(Value::as_str) else {
                continue;
            };
            if !project_matches(look_proj, project, repo_root) {
                continue;
            }
            if let Some(at) = look.get("at").and_then(Value::as_f64)
                && at.is_finite()
            {
                frames.push((at * f64::from(fps.max(1))).round() as i64);
                parsed_looks.push(TimelineLook {
                    id: look.get("id").and_then(Value::as_i64).unwrap_or(0),
                    tool: look.get("tool").and_then(Value::as_str).unwrap_or("tool").to_owned(),
                    at,
                    to: look.get("to").and_then(Value::as_f64).filter(|v| v.is_finite()),
                    failed: look.get("failure").and_then(Value::as_str).is_some_and(|s| !s.is_empty()),
                });
            }
        }
    }
    frames.sort_unstable();
    frames.dedup();

    let mut parsed_problems = Vec::new();
    if let Some(logs) = activity.get("logs").and_then(Value::as_array) {
        for (idx, log) in logs.iter().enumerate() {
            let level = log.get("level").and_then(Value::as_str).unwrap_or("");
            if level != "error" && level != "warn" {
                continue;
            }
            if let Some(at) = log.get("t").and_then(Value::as_f64)
                && at.is_finite()
            {
                parsed_problems.push(TimelineProblem {
                    seq: log.get("seq").and_then(Value::as_i64).unwrap_or((idx + 1) as i64),
                    at,
                    is_error: level == "error",
                });
            }
        }
    }

    let changed = {
        let mut t = timeline.lock();
        let same_markers = t.ai_markers == frames;
        let same_looks = t.looks.len() == parsed_looks.len() && t.looks.last().map(|l| l.id) == parsed_looks.last().map(|l| l.id);
        let same_problems = t.problems.len() == parsed_problems.len() && t.problems.last().map(|p| p.seq) == parsed_problems.last().map(|p| p.seq);
        if same_markers && same_looks && same_problems {
            false
        } else {
            t.ai_markers = frames;
            t.looks = parsed_looks;
            t.problems = parsed_problems;
            true
        }
    };
    if changed {
        TimelineData::redraw_all(timeline);
    }
}

/// Installs all `dolly.*` Studio RPC handlers onto the workbench `HostChannel`.
///
/// Engine initialization (`libDollyEngine.dylib`) is deferred until the first `dolly.*` call so
/// VibeValley startup remains completely unaffected.
pub fn install_dolly_host_handlers(host: &HostChannel, runtime: Arc<DollyStudioRuntime>) {
    {
        let rt = Arc::clone(&runtime);
        let catalog_cache: Arc<Mutex<Option<(std::time::Instant, Value)>>> = Arc::new(Mutex::new(None));
        host.handle("dolly.catalog", move |call| {
            let force_refresh = call.data().get("refresh").and_then(Value::as_bool).unwrap_or(false);
            if !force_refresh
                && let Some((at, cached)) = catalog_cache.lock().as_ref()
                && at.elapsed() < std::time::Duration::from_secs(10)
            {
                call.resolve(cached.clone());
                return;
            }
            let rt = Arc::clone(&rt);
            let cache_ref = Arc::clone(&catalog_cache);
            spawn_reply(call, move || {
                let mut projects: Vec<Value> = Vec::new();
                let mut repo_root_str = String::new();
                let mut engine_available = false;

                if let Some(repo_root) = v_dolly::engine::find_dolly_repo_root(None) {
                    repo_root_str = repo_root.display().to_string();
                    engine_available = repo_root.join(".build/libDollyEngine.dylib").is_file();
                    let mut entries = scan_workspace(&repo_root);
                    // Pin `P932-asset-code` first so it is immediately accessible in the gallery.
                    if let Some(pos) = entries.iter().position(|e| e.name == "P932-asset-code") {
                        let p932 = entries.remove(pos);
                        entries.insert(0, p932);
                    }
                    for e in entries {
                        projects.push(json!({
                            "name": e.name,
                            "project": e.project,
                            "root": e.entry_path.parent().unwrap_or(&e.entry_path).display().to_string(),
                            "entryPath": e.entry_path.display().to_string(),
                            "engineKind": "dollyTsx",
                            "width": e.width,
                            "height": e.height,
                            "fps": e.fps,
                            "built": e.built,
                            "stale": e.stale,
                            "isMain": e.is_main,
                            "blurb": e.blurb,
                            "aspect": e.aspect,
                            "posterPath": e.poster_path.map(|p| p.display().to_string()),
                            "atlasPath": e.atlas_path.map(|p| p.display().to_string()),
                            "duration": e.duration,
                            "thumbsColumns": e.thumbs_columns,
                            "thumbsRows": e.thumbs_rows,
                            "thumbsTimes": e.thumbs_times,
                            "renderedBytes": e.rendered_bytes,
                            "renderedDay": e.rendered_day,
                            "modifiedEpoch": e.modified_epoch,
                        }));
                    }
                }

                // Also list standalone local projects from `<work_root>/videos`.
                let videos_root = rt.dolly_host.videos_root();
                for p in v_dolly::list_projects_in_dir(&videos_root) {
                    projects.push(json!({
                        "name": p.name,
                        "project": p.root,
                        "root": p.root,
                        "entryPath": format!("{}/dolly.json", p.root),
                        "engineKind": "standalone",
                        "width": 960,
                        "height": 540,
                        "fps": 30,
                        "built": true,
                        "stale": false,
                        "isMain": false,
                        "blurb": "Local VibeValley Dolly project",
                        "aspect": "16:9",
                        "posterPath": null,
                        "atlasPath": null,
                        "duration": 6.0,
                        "thumbsColumns": null,
                        "thumbsRows": null,
                        "thumbsTimes": [],
                        "renderedBytes": null,
                        "renderedDay": null,
                        "modifiedEpoch": p.modified_ms / 1000,
                    }));
                }

                let _ = rt;
                let payload = json!({
                    "ok": true,
                    "repoRoot": repo_root_str,
                    "videosRoot": videos_root.display().to_string(),
                    "engineAvailable": engine_available,
                    "projects": projects,
                });
                *cache_ref.lock() = Some((std::time::Instant::now(), payload.clone()));
                Ok(payload)
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.openProject", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let project = data
                    .get("project")
                    .and_then(Value::as_str)
                    .ok_or_else(|| "missing project".to_owned())?
                    .to_owned();
                let width = data.get("width").and_then(Value::as_u64).unwrap_or(1920) as u32;
                let at = data.get("at").cloned().filter(|v| !v.is_null());
                let fps = data.get("fps").and_then(Value::as_u64).map(|v| v as u32);
                let query_params: Vec<String> = data
                    .get("params")
                    .and_then(Value::as_array)
                    .map(|arr| arr.iter().filter_map(Value::as_str).map(str::to_owned).collect())
                    .unwrap_or_default();
                let (_, engine) = rt.ensure_engine(Some(Path::new(&project)))?;
                engine.open_project_with_opts(project, width, at, fps, query_params)
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.seek", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                let frame = data.get("frame").and_then(Value::as_i64);
                let at = data.get("at").and_then(Value::as_f64);
                let width = data.get("width").and_then(Value::as_u64).map(|w| w as u32);
                let fetch_outline = data.get("fetchOutline").and_then(Value::as_bool).unwrap_or(true);

                if let Some(w) = width {
                    let target = match (frame, at) {
                        (Some(f), _) => Some(f),
                        (None, Some(secs)) => {
                            let (_, fps) = engine.current_project_info();
                            Some((secs * f64::from(fps.max(1))).round() as i64)
                        }
                        (None, None) => None,
                    };
                    engine.set_width_and_seek(w, target, fetch_outline)
                } else if let Some(f) = frame {
                    engine.seek(f, fetch_outline)
                } else if let Some(secs) = at {
                    engine.seek_seconds(secs, fetch_outline)
                } else {
                    Err("dolly.seek requires frame, at, or width".to_owned())
                }
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.scrubStart", move |call| {
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                engine.scrub_start()
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.scrubEnd", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                let frame = data.get("frame").and_then(Value::as_i64);
                engine.scrub_end(frame)
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.play", move |call| {
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                engine.play()
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.pause", move |call| {
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                engine.pause()
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.setLoop", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                let enabled = data.get("enabled").and_then(Value::as_bool).unwrap_or(false);
                let start = data.get("start").and_then(Value::as_i64);
                let end = data.get("end").and_then(Value::as_i64);
                let clear_range = data.get("clearRange").and_then(Value::as_bool).unwrap_or(false);
                engine.set_loop(enabled, start, end, clear_range)
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.setMuted", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                let muted = data.get("muted").and_then(Value::as_bool).unwrap_or(false);
                Ok(engine.set_muted(muted))
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.setOverrides", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                let overrides: Vec<String> = data
                    .get("overrides")
                    .and_then(Value::as_array)
                    .map(|arr| arr.iter().filter_map(Value::as_str).map(str::to_owned).collect())
                    .unwrap_or_default();
                engine.set_overrides(overrides)
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.outline", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                let frame = data.get("frame").and_then(Value::as_i64);
                engine.outline(frame)
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.activity", move |call| {
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (backend, engine) = rt.ensure_engine(None)?;
                let activity = backend.preview_activity()?;
                let (active_project, fps) = engine.current_project_info();
                sync_timeline_activity(&activity, active_project.as_deref(), fps, &backend.repo_root, &rt.timeline);
                Ok(activity)
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.renderVideo", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (backend, _) = rt.ensure_engine(None)?;
                let project = data
                    .get("project")
                    .and_then(Value::as_str)
                    .ok_or_else(|| "missing project".to_owned())?
                    .to_owned();
                let out = data.get("out").and_then(Value::as_str).unwrap_or("out/studio/dolly-export.mp4").to_owned();
                let width = data.get("width").and_then(Value::as_u64).map(|v| v as u32);
                let fps = data.get("fps").and_then(Value::as_u64).map(|v| v as u32);
                let start = data.get("start").and_then(Value::as_i64);
                let frames = data.get("frames").and_then(Value::as_i64);
                let codec = data.get("codec").and_then(Value::as_str).map(str::to_owned);
                backend.start_render(&project, &out, width, fps, start, frames, codec.as_deref())
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.renderStatus", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (backend, _) = rt.ensure_engine(None)?;
                let job = data.get("job").and_then(Value::as_i64).ok_or_else(|| "missing job id".to_owned())?;
                backend.render_status(job)
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.cancelRender", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (backend, _) = rt.ensure_engine(None)?;
                let job = data.get("job").and_then(Value::as_i64).ok_or_else(|| "missing job id".to_owned())?;
                backend.cancel_render(job)
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.reload", move |call| {
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                engine.reload()
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.saveFramePng", move |call| {
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                engine.save_frame_png()
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.copyFramePng", move |call| {
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let (_, engine) = rt.ensure_engine(None)?;
                engine.copy_frame_png()
            });
        });
    }

    {
        host.handle("dolly.copyText", move |call| {
            let data = call.data().clone();
            spawn_reply(call, move || {
                let text = data.get("text").and_then(Value::as_str).ok_or_else(|| "missing text".to_owned())?;
                let mut child = Command::new("pbcopy")
                    .stdin(Stdio::piped())
                    .stdout(Stdio::null())
                    .stderr(Stdio::null())
                    .spawn()
                    .map_err(|e| format!("spawn pbcopy: {e}"))?;
                if let Some(mut stdin) = child.stdin.take() {
                    stdin.write_all(text.as_bytes()).map_err(|e| format!("write pbcopy stdin: {e}"))?;
                }
                let status = child.wait().map_err(|e| format!("wait pbcopy: {e}"))?;
                if !status.success() {
                    return Err(format!("pbcopy exited with {status}"));
                }
                Ok(json!({ "ok": true }))
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.revealInFinder", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let raw = data.get("path").and_then(Value::as_str).ok_or_else(|| "missing path".to_owned())?;
                let base = rt.repo_root().unwrap_or_else(|| rt.dolly_host.videos_root());
                let abs = resolve_abs_path(&base, raw);
                Command::new("open")
                    .arg("-R")
                    .arg(&abs)
                    .stdin(Stdio::null())
                    .stdout(Stdio::null())
                    .stderr(Stdio::null())
                    .spawn()
                    .map_err(|e| format!("open -R {}: {e}", abs.display()))?;
                Ok(json!({ "ok": true, "path": abs.display().to_string() }))
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.quickLook", move |call| {
            let data = call.data().clone();
            let rt = Arc::clone(&rt);
            spawn_reply(call, move || {
                let raw = data.get("path").and_then(Value::as_str).ok_or_else(|| "missing path".to_owned())?;
                let base = rt.repo_root().unwrap_or_else(|| rt.dolly_host.videos_root());
                let abs = resolve_abs_path(&base, raw);
                Command::new("qlmanage")
                    .arg("-p")
                    .arg(&abs)
                    .stdin(Stdio::null())
                    .stdout(Stdio::null())
                    .stderr(Stdio::null())
                    .spawn()
                    .map_err(|e| format!("qlmanage -p {}: {e}", abs.display()))?;
                Ok(json!({ "ok": true, "path": abs.display().to_string() }))
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.perfSnapshot", move |call| {
            call.resolve(rt.dolly_host.perf_snapshot());
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.loadPrefs", move |call| {
            let prefs_path = rt.dolly_host.videos_root().join(".dolly-studio-prefs.json");
            spawn_reply(call, move || {
                if !prefs_path.is_file() {
                    return Ok(json!({}));
                }
                let raw = fs::read_to_string(&prefs_path).unwrap_or_default();
                Ok(serde_json::from_str::<Value>(&raw).unwrap_or_else(|_| json!({})))
            });
        });
    }

    {
        let rt = Arc::clone(&runtime);
        host.handle("dolly.savePrefs", move |call| {
            let data = call.data().clone();
            let prefs_path = rt.dolly_host.videos_root().join(".dolly-studio-prefs.json");
            spawn_reply(call, move || {
                let prefs = data.get("prefs").cloned().unwrap_or(data);
                if let Some(parent) = prefs_path.parent() {
                    let _ = fs::create_dir_all(parent);
                }
                let pretty = serde_json::to_string_pretty(&prefs).map_err(|e| format!("encode prefs: {e}"))?;
                fs::write(&prefs_path, format!("{pretty}\n")).map_err(|e| format!("write {}: {e}", prefs_path.display()))?;
                Ok(json!({ "ok": true }))
            });
        });
    }
}
