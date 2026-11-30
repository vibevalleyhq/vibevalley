//! Repository references the user types.

/// A GitHub repository home URL as `(name, clone_url)`. Only `https://github.com/<owner>/<name>`:
/// never credentials, other git transports or command-line options.
pub fn github_repository(input: &str) -> Option<(String, String)> {
    let rest = input.trim().strip_prefix("https://github.com/")?;
    let rest = rest.strip_suffix('/').unwrap_or(rest);
    let (owner, name) = rest.split_once('/')?;
    let owner_ok = !owner.is_empty() && owner.chars().all(|c| c.is_ascii_alphanumeric() || c == '-');
    let name_ok = !name.is_empty() && name.chars().all(|c| c.is_ascii_alphanumeric() || matches!(c, '_' | '.' | '-'));
    if !owner_ok || !name_ok {
        return None;
    }
    let name = name.strip_suffix(".git").unwrap_or(name);
    if name.is_empty() || name == "." || name == ".." {
        return None;
    }
    Some((name.into(), format!("https://github.com/{owner}/{name}.git")))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn github_repository_reads_home_urls_only() {
        assert_eq!(
            github_repository("https://github.com/botiverse/oar/"),
            Some(("oar".into(), "https://github.com/botiverse/oar.git".into()))
        );
        assert_eq!(
            github_repository(" https://github.com/a/b.git "),
            Some(("b".into(), "https://github.com/a/b.git".into()))
        );
        assert_eq!(
            github_repository(" https://github.com/botiverse/raft-source.git/ "),
            Some(("raft-source".into(), "https://github.com/botiverse/raft-source.git".into()))
        );
        for input in [
            "file:///tmp/repo",
            "git@github.com:a/b.git",
            "https://github.com.evil/x/y",
            "https://u:secret@github.com/x/y",
            "https://github.com/x/y/tree/main",
            "--upload-pack=bad",
            "https://github.com/x/..",
        ] {
            assert!(github_repository(input).is_none(), "{input}");
        }
    }
}
