//! Pure route canonicalization and Markdown projection for Issue and Note detail views.
//!
//! Shared across desktop (`apps/mac`) and future mobile/CLI quick-preview surfaces.

use vibevalley_protocol::{Issue, Note, NotePreview, NoteType};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DetailKind {
    Issue,
    Note,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DetailMarkdown {
    pub title: String,
    pub badge: Option<String>,
    pub markdown: String,
}

/// Parses a workbench detail route (`/issues/<id>` or `/notes/<id>`), stripping query/hash.
pub fn parse_detail_route(route: &str) -> Option<(DetailKind, String)> {
    let trimmed = route.trim();
    let without_query = trimmed.split('?').next().unwrap_or(trimmed).trim_end_matches('/');
    if let Some(rest) = without_query.strip_prefix("/issues/") {
        let rest = rest.trim().trim_start_matches('#');
        let id = rest.split('#').next().unwrap_or(rest).trim().trim_end_matches('/');
        if !id.is_empty() && !id.contains('/') {
            return Some((DetailKind::Issue, id.to_owned()));
        }
    }
    if let Some(rest) = without_query.strip_prefix("/notes/") {
        let id = rest.split('#').next().unwrap_or(rest).trim().trim_end_matches('/');
        if !id.is_empty() && !id.contains('/') {
            return Some((DetailKind::Note, id.to_owned()));
        }
    }
    None
}

/// Normalizes a detail route to its canonical deduplication key (`/issues/<id>` or `/notes/<id>`).
pub fn canonical_detail_route(route: &str) -> Option<String> {
    let (kind, id) = parse_detail_route(route)?;
    Some(match kind {
        DetailKind::Issue => format!("/issues/{id}"),
        DetailKind::Note => format!("/notes/{id}"),
    })
}

/// Renders an [`Issue`] into a Markdown detail document with title and status badge.
pub fn format_issue_markdown(issue: &Issue) -> DetailMarkdown {
    let title = format!("#{} {}", issue.number, issue.title);
    let badge = Some(format!("{:?}", issue.status));
    let mut md = format!("# #{num} {t}\n\n", num = issue.number, t = issue.title);
    let mut meta = vec![format!("Status: `{:?}`", issue.status), format!("Priority: `{:?}`", issue.priority)];
    if let Some(repo) = issue.repo.as_deref().filter(|r| !r.is_empty()) {
        meta.push(format!("Repo: `{repo}`"));
    }
    if let Some(agent) = issue.assigned_agent.as_deref().filter(|a| !a.is_empty()) {
        meta.push(format!("Assignee: `{agent}`"));
    }
    md.push_str(&meta.join(" · "));
    md.push_str("\n\n---\n\n");
    if !issue.description.trim().is_empty() {
        md.push_str(issue.description.trim());
        md.push('\n');
    } else {
        md.push_str("_No description._\n");
    }
    if !issue.questions.is_empty() {
        md.push_str("\n## Questions\n\n");
        for q in &issue.questions {
            md.push_str(&format!("- {}\n", q.question));
        }
    }
    if !issue.findings.is_empty() {
        md.push_str("\n## Findings\n\n");
        for f in &issue.findings {
            md.push_str(&format!("- {}\n", f.text));
        }
    }
    DetailMarkdown { title, badge, markdown: md }
}

/// Renders a [`Note`] into a Markdown detail document.
///
/// For `NoteType::Doc`, callers pass the already-projected doc body in `doc_body`; for other
/// note types, falls back to `note.preview`.
pub fn format_note_markdown(note: &Note, fallback_id: &str, doc_body: Option<&str>) -> DetailMarkdown {
    let badge = Some(match note.note_type {
        NoteType::Doc => "Doc".to_owned(),
        NoteType::Base => "Base".to_owned(),
        NoteType::Canvas => "Canvas".to_owned(),
        NoteType::Media => "Media".to_owned(),
    });
    let body = match note.note_type {
        NoteType::Doc => doc_body.unwrap_or_default().to_owned(),
        _ => match note.preview.as_deref() {
            Some(NotePreview::Doc { excerpt, .. }) if !excerpt.trim().is_empty() => format!("{}\n", excerpt.trim()),
            Some(NotePreview::Base { columns, rows, total_rows, .. }) if !columns.is_empty() => {
                let mut table = format!("| {} |\n| {} |\n", columns.join(" | "), vec!["---"; columns.len()].join(" | "));
                for row in rows.iter().take(20) {
                    let cells: Vec<String> = (0..columns.len())
                        .map(|i| row.get(i).cloned().unwrap_or_default().replace('|', "\\|"))
                        .collect();
                    table.push_str(&format!("| {} |\n", cells.join(" | ")));
                }
                if *total_rows as usize > rows.len() {
                    table.push_str(&format!("\n_{total_rows} total rows. Open in Hub to edit._\n"));
                }
                table
            }
            _ => "Open in Hub for full interactive view.\n".to_owned(),
        },
    };
    let title = if note.title.trim().is_empty() {
        fallback_id.to_owned()
    } else {
        note.title.clone()
    };
    let markdown = if body.trim().is_empty() {
        format!("# {title}\n\n_Empty note._\n")
    } else {
        format!("# {title}\n\n{}\n", body.trim())
    };
    DetailMarkdown { title, badge, markdown }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_and_canonicalizes_issue_and_note_detail_routes() {
        assert_eq!(parse_detail_route("/issues/408"), Some((DetailKind::Issue, "408".into())));
        assert_eq!(parse_detail_route("/issues/#408?tab=comments"), Some((DetailKind::Issue, "408".into())));
        assert_eq!(canonical_detail_route("/issues/iss-77#top"), Some("/issues/iss-77".into()));
        assert_eq!(canonical_detail_route("/notes/note_123/?mode=edit"), Some("/notes/note_123".into()));
        assert_eq!(parse_detail_route("/issues"), None);
        assert_eq!(parse_detail_route("/notes/"), None);
        assert_eq!(parse_detail_route("/dashboard/runs?session=s1"), None);
    }

    #[test]
    fn formats_issue_markdown_with_metadata() {
        let mut issue = Issue::new("iss-1", 42, "Fix layout", 0);
        issue.description = "Some details.".into();
        let doc = format_issue_markdown(&issue);
        assert_eq!(doc.title, "#42 Fix layout");
        assert!(doc.markdown.contains("# #42 Fix layout"));
        assert!(doc.markdown.contains("Some details."));
    }
}
