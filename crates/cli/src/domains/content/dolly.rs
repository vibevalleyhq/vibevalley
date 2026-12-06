//! `dolly inspect|render` — pure local Dolly motion scene inspection and SVG frame rendering via `v-dolly`.

use std::io::Write;
use std::path::{Path, PathBuf};

use clap::Subcommand;
use serde::Serialize;

use crate::client::{Client, Done, Failure, exit};
use crate::output::{line, read_file_bytes, subcommand_group, write_file_bytes};

subcommand_group!(DollyCmd => DollyAction);

#[derive(Debug, Subcommand)]
pub enum DollyAction {
    /// Inspect a Dolly JSON spec or QuickJS-JIT motion script and print metadata + deterministic SHA-256
    #[command(after_help = "Examples:\n  vibevalley dolly inspect ./scene.json --at 0.5\n  vibevalley dolly inspect ./motion.js --at 1.0 --dark --json")]
    Inspect {
        /// Path to a Dolly `.json` spec or `.js` motion script
        file: PathBuf,
        /// Timestamp in seconds to evaluate
        #[arg(long, default_value_t = 0.0)]
        at: f64,
        /// Evaluate with dark theme defaults
        #[arg(long)]
        dark: bool,
    },
    /// Render a deterministic SVG frame from a Dolly JSON spec or QuickJS-JIT motion script
    #[command(
        after_help = "Examples:\n  vibevalley dolly render ./scene.json --at 0.5 --out ./poster.svg\n  vibevalley dolly render ./motion.js --at 1.0 --json"
    )]
    Render {
        /// Path to a Dolly `.json` spec or `.js` motion script
        file: PathBuf,
        /// Timestamp in seconds to evaluate
        #[arg(long, default_value_t = 0.0)]
        at: f64,
        /// Evaluate with dark theme defaults
        #[arg(long)]
        dark: bool,
        /// Output SVG file path (writes SVG to stdout when omitted in text mode)
        #[arg(long)]
        out: Option<PathBuf>,
    },
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct RenderedFrameMeta {
    file: String,
    time_secs: f64,
    bytes: usize,
    sha256: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    out: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    svg: Option<String>,
}

fn read_source(file: &Path) -> Result<String, Failure> {
    let bytes = read_file_bytes(file)?;
    String::from_utf8(bytes).map_err(|e| Failure::new(exit::USAGE, "invalid_utf8", format!("dolly source is not valid UTF-8: {e}")))
}

pub async fn run(client: &Client, cmd: DollyCmd) -> Done {
    match cmd.action {
        DollyAction::Inspect { file, at, dark } => {
            let source = read_source(&file)?;
            let info = v_dolly::inspect_dolly_source(&source, Some(at), dark).map_err(|e| Failure::new(exit::USAGE, "dolly_invalid_source", e))?;
            client.output.show(&info, |i| {
                line(&[
                    &i.source_kind,
                    &format!("{:.0}x{:.0}", i.width, i.height),
                    &format!("{:.2}s", i.duration_secs),
                    &format!("{} nodes", i.node_count),
                    &i.poster_sha256[..12.min(i.poster_sha256.len())],
                ])
            });
            Ok(())
        }
        DollyAction::Render { file, at, dark, out } => {
            let source = read_source(&file)?;
            let svg = v_dolly::render_dolly_poster_svg(&source, Some(at), dark).map_err(|e| Failure::new(exit::USAGE, "dolly_render_failed", e))?;
            let sha256 = v_dolly::gfx::raster::image_io::sha256_hex(svg.as_bytes());
            if let Some(path) = out {
                write_file_bytes(&path, svg.as_bytes())?;
                let out_str = path.display().to_string();
                let meta = RenderedFrameMeta {
                    file: file.display().to_string(),
                    time_secs: at,
                    bytes: svg.len(),
                    sha256: sha256.clone(),
                    out: Some(out_str.clone()),
                    svg: None,
                };
                client.output.show(&meta, |m| {
                    line(&[&format!("{}B", m.bytes), &m.sha256[..12.min(m.sha256.len())], &format!("-> {out_str}")])
                });
            } else if client.output.json {
                let meta = RenderedFrameMeta {
                    file: file.display().to_string(),
                    time_secs: at,
                    bytes: svg.len(),
                    sha256,
                    out: None,
                    svg: Some(svg),
                };
                client.output.show(&meta, |_| String::new());
            } else {
                std::io::stdout()
                    .write_all(svg.as_bytes())
                    .map_err(|e| Failure::new(exit::OTHER, "stdout_write", e.to_string()))?;
            }
            Ok(())
        }
    }
}
