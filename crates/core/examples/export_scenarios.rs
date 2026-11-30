//! Writes (or verifies with `--check`) the multi-density scenario fixtures from `vibevalley_core::scenario`:
//! each density's `scenarios/<slug>/state.json` (the slice bundle) and `trajectory/<slug>.json` (its run's
//! `session.event.list` page).
//!
//! Run: `cargo run -p vibevalley-core --features scenarios --example export_scenarios -- apps/mac/ui/fixtures`

use std::path::PathBuf;

use vibevalley_core::scenario::{Density, fixture_files};

fn main() {
    let mut check = false;
    let mut out_root: Option<PathBuf> = None;

    for arg in std::env::args().skip(1) {
        if arg == "--check" {
            check = true;
        } else if out_root.is_none() {
            out_root = Some(PathBuf::from(arg));
        } else {
            eprintln!("unexpected argument: {arg}");
            std::process::exit(2);
        }
    }

    let out_root = out_root.unwrap_or_else(|| PathBuf::from("apps/mac/ui/fixtures"));
    let mut stale: Vec<String> = Vec::new();

    for density in Density::ALL {
        for (name, expected) in fixture_files(density) {
            let target = out_root.join(name);

            if check {
                match std::fs::read_to_string(&target) {
                    Ok(existing) => match serde_json::from_str::<serde_json::Value>(&existing) {
                        Ok(actual) if serde_json::from_str::<serde_json::Value>(&expected).is_ok_and(|want| want == actual) => {}
                        Ok(_) => stale.push(format!("{} (out of date)", target.display())),
                        Err(err) => stale.push(format!("{} (invalid JSON: {err})", target.display())),
                    },
                    Err(err) => stale.push(format!("{} ({err})", target.display())),
                }
                continue;
            }

            std::fs::create_dir_all(target.parent().expect("fixture path has a directory")).expect("create fixture directory");
            std::fs::write(&target, format!("{expected}\n")).expect("write scenario fixture");
            eprintln!("wrote {}", target.display());
        }
    }

    if check && !stale.is_empty() {
        eprintln!(
            "scenario fixtures drifted:\n- {}\nRun: cargo run -p vibevalley-core --features scenarios --example export_scenarios -- {}",
            stale.join("\n- "),
            out_root.display()
        );
        std::process::exit(1);
    }
}
