//! `packages/protocol/src/*/shapes.gen.ts` and `endpoints.gen.ts` are what `contract/` renders to.
//! With `VIBEVALLEY_WRITE_TS=1` (`just gen-protocol`) the test writes them instead.

use std::path::Path;

#[test]
fn typescript_matches_the_contract() {
    let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..");
    let files = vibevalley_protocol::typescript::files();
    let write = std::env::var_os("VIBEVALLEY_WRITE_TS").is_some();
    let src = root.join("packages/protocol/src");
    let mut stale = Vec::new();
    for entry in std::fs::read_dir(&src).unwrap() {
        let dir = entry.unwrap().path();
        let Some(mod_name) = dir.file_name().map(|n| n.to_string_lossy().into_owned()) else {
            continue;
        };
        for gen_name in ["shapes.gen.ts", "schema.gen.ts"] {
            let gen_file = dir.join(gen_name);
            let rel = format!("packages/protocol/src/{mod_name}/{gen_name}");
            if gen_file.exists() && !files.iter().any(|(p, _)| *p == rel) {
                if write {
                    std::fs::remove_file(&gen_file).unwrap();
                } else {
                    stale.push(rel);
                }
            }
        }
    }
    for (rel, text) in &files {
        let path = root.join(rel);
        if write {
            if let Some(parent) = path.parent() {
                std::fs::create_dir_all(parent).unwrap();
            }
            std::fs::write(&path, text).unwrap();
        } else if std::fs::read_to_string(&path).ok().as_deref() != Some(text.as_str()) {
            stale.push(rel.clone());
        }
    }
    assert!(
        stale.is_empty(),
        "these differ from crates/protocol/src/contract: {stale:?}\nFix: just gen-protocol\nSee crates/protocol/src/typescript.rs"
    );
}

/// A field holding an id is branded in TypeScript only when it says so (`#[ts(as = …)]`).
#[test]
fn every_id_field_is_branded_in_typescript() {
    const IDS: &[&str] = &["IssueId", "SessionId", "NoteId", "SuggestionId", "MessageId"];
    let dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("src/contract");
    let mut bare = Vec::new();
    for entry in std::fs::read_dir(&dir).unwrap() {
        let path = entry.unwrap().path();
        if !path.is_file() {
            continue;
        }
        let text = std::fs::read_to_string(&path).unwrap();
        let lines: Vec<&str> = text.lines().collect();
        for (i, line) in lines.iter().enumerate() {
            let t = line.trim_start();
            let Some((_, ty)) = t.split_once(": ") else { continue };
            let is_field = !t.starts_with("//") && !t.starts_with("pub type") && !t.starts_with('"') && t.ends_with(',');
            let names_id = ty.split(|c: char| !c.is_alphanumeric()).any(|w| IDS.contains(&w));
            if is_field && names_id && !(i > 0 && lines[i - 1].contains("ts(as = \"")) {
                bare.push(format!("{}:{}: {t}", path.file_name().unwrap().to_string_lossy(), i + 1));
            }
        }
    }
    assert!(
        bare.is_empty(),
        "these fields hold an id but are a plain string in TypeScript:\n{}\nFix: put #[cfg_attr(feature = \"ts-gen\", ts(as = \"crate::typescript::<Id>\"))] (with the field's Option/Vec) above each.",
        bare.join("\n")
    );
}

/// The model's doc format guide lists each closed block vocabulary from the enums themselves
/// (`doc_vocabulary_markdown`); `VIBEVALLEY_WRITE_TS=1` (`just gen-protocol`) rewrites the block between its markers.
#[test]
fn doc_format_guide_lists_the_contract_vocabularies() {
    const BEGIN: &str = "<!-- vocabulary:begin -->\n";
    const END: &str = "<!-- vocabulary:end -->";
    let path = Path::new(env!("CARGO_MANIFEST_DIR")).join("../server/assets/note/types/doc/references/format.md");
    let text = std::fs::read_to_string(&path).unwrap();
    let start = text.find(BEGIN).expect("format.md lost its `<!-- vocabulary:begin -->` marker") + BEGIN.len();
    let end = start + text[start..].find(END).expect("format.md lost its `<!-- vocabulary:end -->` marker");
    let want = vibevalley_protocol::contract::note::doc_vocabulary_markdown();
    if text[start..end] == want {
        return;
    }
    assert!(
        std::env::var_os("VIBEVALLEY_WRITE_TS").is_some(),
        "crates/server/assets/note/types/doc/references/format.md lists stale block vocabularies.\nFix: just gen-protocol"
    );
    std::fs::write(&path, format!("{}{want}{}", &text[..start], &text[end..])).unwrap();
}
