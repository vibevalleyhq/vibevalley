//! Domain-agnostic projection of durable `pi.inbox` documents into typed runtime alerts.

use std::collections::BTreeMap;

use serde::Deserialize;

use crate::durable;

/// Durable document kind for runtime inbox alerts.
pub const INBOX_DOC_KIND: &str = "pi.inbox";

#[derive(Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
struct RuntimeInboxDoc {
    #[serde(default)]
    items: Vec<RuntimeInboxAlertRaw>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
struct RuntimeInboxAlertRaw {
    #[serde(default)]
    kind: String,
    #[serde(default)]
    task_id: String,
    #[serde(default)]
    conversation_id: String,
    #[serde(default)]
    created_at_ms: i64,
    #[serde(default)]
    title: String,
    #[serde(default)]
    message: String,
}

/// Normalized alert category decoded from a `pi.inbox` document.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum InboxAlertKind {
    BudgetReached,
    Mention,
}

/// Decoded runtime inbox alert ready for host-side projection (e.g. `SliceMask::INBOX`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct InboxAlert {
    pub id: String,
    pub kind: InboxAlertKind,
    pub raw_kind: String,
    pub task_id: String,
    pub session_id: Option<String>,
    pub created_at_ms: i64,
    pub title: String,
    pub message: String,
}

/// Stateful revision-deduplicated projection of `pi.inbox` durable documents.
#[derive(Debug, Default)]
pub struct InboxProjection {
    alerts: BTreeMap<(String, String), Vec<InboxAlert>>,
    revisions: BTreeMap<(String, String, String), i64>,
}

impl InboxProjection {
    /// Returns all currently projected runtime inbox alerts across all scopes.
    pub fn alerts(&self) -> Vec<InboxAlert> {
        self.alerts.values().flatten().cloned().collect()
    }

    /// Applies a durable `pi.inbox` document update or retirement.
    /// Returns `true` when the projection changed.
    pub fn apply_doc(&mut self, doc: &durable::Document, retired: bool) -> bool {
        if doc.doc_kind != INBOX_DOC_KIND {
            return false;
        }
        let rev_key = (doc.scope_kind.clone(), doc.scope_id.clone(), doc.doc_kind.clone());
        if retired {
            if self.revisions.remove(&rev_key).is_none() {
                return false;
            }
        } else {
            if self.revisions.get(&rev_key).is_some_and(|prev| *prev >= doc.rev) {
                return false;
            }
            self.revisions.insert(rev_key, doc.rev);
        }

        let scope_key = (doc.scope_kind.clone(), doc.scope_id.clone());
        if retired {
            self.alerts.remove(&scope_key);
            return true;
        }

        let parsed: RuntimeInboxDoc = serde_json::from_value(doc.state.clone()).unwrap_or_else(|err| {
            tracing::error!(
                scope_kind = %doc.scope_kind,
                scope_id = %doc.scope_id,
                error = %err,
                "failed to decode RuntimeInboxDoc"
            );
            RuntimeInboxDoc::default()
        });

        let mut items = Vec::new();
        for (n, alert) in parsed.items.into_iter().enumerate() {
            if alert.kind == "permission_park" {
                continue;
            }
            let kind = if alert.kind == "budget_reached" {
                InboxAlertKind::BudgetReached
            } else {
                InboxAlertKind::Mention
            };
            let id = format!("durable:{}:{}:{}:{n}", alert.kind, alert.task_id, alert.created_at_ms);
            let session_id = (!alert.conversation_id.is_empty()).then_some(alert.conversation_id);
            items.push(InboxAlert {
                id,
                kind,
                raw_kind: alert.kind,
                task_id: alert.task_id,
                session_id,
                created_at_ms: alert.created_at_ms,
                title: alert.title,
                message: alert.message,
            });
        }
        self.alerts.insert(scope_key, items);
        true
    }
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

    fn doc(scope_id: &str, rev: i64, state: serde_json::Value) -> durable::Document {
        durable::Document {
            scope_kind: "conversation".into(),
            scope_id: scope_id.into(),
            doc_kind: INBOX_DOC_KIND.into(),
            rev,
            state,
            updated_at_ms: 0,
        }
    }

    #[test]
    fn projects_deduplicates_filters_and_retires_inbox_docs() {
        let mut proj = InboxProjection::default();
        let d1 = doc(
            "conv-1",
            1,
            json!({
                "items": [
                    { "kind": "permission_park", "taskId": "t0", "createdAtMs": 10 },
                    { "kind": "budget_reached", "taskId": "t1", "conversationId": "conv-1", "createdAtMs": 20, "title": "Budget", "message": "Hit cap" },
                    { "kind": "mention", "taskId": "t2", "createdAtMs": 30, "title": "Ping", "message": "Check this" }
                ]
            }),
        );
        assert!(proj.apply_doc(&d1, false));
        // Duplicate revision is ignored.
        assert!(!proj.apply_doc(&d1, false));

        let alerts = proj.alerts();
        assert_eq!(alerts.len(), 2);
        assert_eq!(alerts[0].kind, InboxAlertKind::BudgetReached);
        assert_eq!(alerts[0].id, "durable:budget_reached:t1:20:1");
        assert_eq!(alerts[0].session_id.as_deref(), Some("conv-1"));
        assert_eq!(alerts[1].kind, InboxAlertKind::Mention);
        assert_eq!(alerts[1].session_id, None);

        // Retiring removes alerts and returns true once.
        assert!(proj.apply_doc(&d1, true));
        assert!(proj.alerts().is_empty());
        assert!(!proj.apply_doc(&d1, true));
    }
}
