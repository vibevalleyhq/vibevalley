//! Resource-pattern metadata (`reads` / `writes`) for every RPC [`EndpointId`],
//! connecting the endpoint table (#256) to typed `vv://` [`ResourcePattern`]s (#257).

use super::EndpointId;
use crate::resource::{ResourcePattern, ResourceUri};

/// Whether an endpoint reads state or mutates state.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum EndpointKind {
    Read,
    Write,
}

/// Declared `vv://` resource patterns read or invalidated by an [`EndpointId`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct EndpointResources {
    pub kind: EndpointKind,
    /// `vv://` patterns this read op depends on (empty for write ops).
    pub reads: &'static [&'static str],
    /// `vv://` patterns invalidated when this write op commits (empty for read ops).
    pub writes: &'static [&'static str],
}

impl EndpointId {
    /// Returns the `vv://` resource patterns read or invalidated by this endpoint.
    pub fn resources(self) -> EndpointResources {
        let spec = self.spec();
        let op = spec.op;
        let module = spec.module;
        let is_read = is_read_op(op);
        let patterns = resource_patterns_for(module, op);
        if is_read {
            EndpointResources {
                kind: EndpointKind::Read,
                reads: patterns,
                writes: &[],
            }
        } else {
            EndpointResources {
                kind: EndpointKind::Write,
                reads: &[],
                writes: patterns,
            }
        }
    }

    /// Returns `true` if a query backed by this read endpoint depends on `uri`.
    pub fn reads_uri(self, uri: &ResourceUri) -> bool {
        self.resources()
            .reads
            .iter()
            .any(|pat| ResourcePattern::parse(pat).is_ok_and(|p| p.matches(uri)))
    }

    /// Returns `true` if committing this write endpoint invalidates `uri`.
    pub fn invalidates_uri(self, uri: &ResourceUri) -> bool {
        self.resources()
            .writes
            .iter()
            .any(|pat| ResourcePattern::parse(pat).is_ok_and(|p| p.matches(uri)))
    }
}

fn is_read_op(op: &str) -> bool {
    let tail = op.rsplit('.').next().unwrap_or(op);
    matches!(
        tail,
        "list"
            | "get"
            | "view"
            | "search"
            | "history"
            | "preview"
            | "previewDelete"
            | "check"
            | "status"
            | "health"
            | "state"
            | "slice"
            | "read"
            | "diff"
            | "files"
            | "tree"
            | "outline"
            | "summary"
            | "stats"
            | "doctor"
            | "verify"
            | "capabilities"
            | "childTranscript"
            | "conversation"
            | "events"
            | "export"
            | "snapshot"
            | "templates"
            | "models"
            | "quota"
            | "available"
            | "probe"
    ) || op.ends_with(".list")
        || op.ends_with(".get")
        || op.ends_with(".view")
        || op.ends_with(".search")
        || op.ends_with(".read")
        || op.ends_with(".previewDelete")
}

fn resource_patterns_for(module: &str, op: &str) -> &'static [&'static str] {
    if op.starts_with("entity.link.") || op.starts_with("note.link.") {
        return &["vv://note/**", "vv://issue/**"];
    }
    if op.starts_with("note.doc.") || op.starts_with("note.patch") || op.starts_with("note.file.") {
        return &["vv://note/**"];
    }
    if op.starts_with("repo.pr.") {
        return &["vv://repo/**", "vv://github/**", "vv://issue/**"];
    }
    match module {
        "agent" => &["vv://agent/**"],
        "runtime" => &["vv://runtime/**", "vv://machine/**"],
        "memory" => &["vv://user/memories/*", "vv://agent/*/memories/*", "vv://repo/*/memories/*"],
        "repo" => &["vv://repo/**"],
        "session" => &["vv://session/**", "vv://issue/**"],
        "issue" => &["vv://issues", "vv://issue/**"],
        "cron" => &["vv://cron/*"],
        "channel" => &["vv://channel/**"],
        "connector" => &["vv://connector/*"],
        "media" => &["vv://attachment/*", "vv://note/**"],
        "voice" => &["vv://setting/*"],
        "note" => &["vv://note/**"],
        "provider" => &["vv://provider/*"],
        "setting" => &["vv://setting/*"],
        "machine" => &["vv://machine/**"],
        "attachment" => &["vv://attachment/*"],
        "mcp" => &["vv://mcp/*"],
        _ => &[],
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_endpoint_has_valid_resource_patterns_and_consistent_read_write_kind() {
        for &id in EndpointId::ALL {
            let res = id.resources();
            for pat in res.reads.iter().chain(res.writes.iter()) {
                ResourcePattern::parse(pat).unwrap_or_else(|e| panic!("invalid pattern `{pat}` on {}: {e}", id.as_op()));
            }
            match res.kind {
                EndpointKind::Read => assert!(res.writes.is_empty(), "read op {} must not declare writes", id.as_op()),
                EndpointKind::Write => assert!(res.reads.is_empty(), "write op {} must not declare reads", id.as_op()),
            }
        }
    }

    #[test]
    fn note_and_issue_writes_invalidate_expected_uris() {
        let note_uri = ResourceUri::parse("vv://note/n1").unwrap();
        let note_links_uri = ResourceUri::parse("vv://note/n1/links").unwrap();
        let issue_uri = ResourceUri::parse("vv://issue/i42").unwrap();
        let issues_uri = ResourceUri::parse("vv://issues").unwrap();

        assert!(EndpointId::NoteCreate.invalidates_uri(&note_uri));
        assert!(EndpointId::NoteDocApplyOps.invalidates_uri(&note_uri));
        assert!(EndpointId::NoteDocApplyOps.invalidates_uri(&note_links_uri));
        assert!(EndpointId::NoteList.reads_uri(&note_uri));
        assert!(!EndpointId::NoteList.invalidates_uri(&note_uri));

        assert!(EndpointId::IssueCreate.invalidates_uri(&issue_uri));
        assert!(EndpointId::IssueCreate.invalidates_uri(&issues_uri));
        assert!(EndpointId::IssueList.reads_uri(&issue_uri));
        assert!(!EndpointId::IssueList.invalidates_uri(&issue_uri));

        let att_uri = ResourceUri::parse("vv://attachment/att_1").unwrap();
        let asset_uri = ResourceUri::parse("vv://note/n1/asset/hero.png").unwrap();
        assert!(EndpointId::AttachmentCreate.invalidates_uri(&att_uri));
        assert!(!EndpointId::AttachmentCreate.reads_uri(&att_uri));
        assert!(EndpointId::NoteFileGet.reads_uri(&asset_uri));
        assert!(EndpointId::NoteFileWrite.invalidates_uri(&asset_uri));
    }
}
