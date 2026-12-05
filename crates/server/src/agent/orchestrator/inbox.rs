//! Thin server adapter projecting [`v_agent::orchestrator::InboxProjection`]
//! alerts into [`crate::context::LiveState`] and dirtying `SliceMask::INBOX`.

use v_agent::durable;
use v_agent::orchestrator::{INBOX_DOC_KIND, InboxAlert, InboxAlertKind, InboxProjection};
use vibevalley_core::SliceMask;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{InboxFrom, InboxFromRuntime, InboxItem, InboxKind, InboxTarget, InboxTargetRuntime, InboxWords};

use crate::context::Context;

pub struct RuntimeInboxObserver;

impl RuntimeInboxObserver {
    pub async fn start(store: &durable::Store, ctx: &Context) -> durable::Result<()> {
        let mut events = store.subscribe_documents()?;
        let initial = store
            .read(|tx| {
                Box::pin(async move {
                    let mut docs = tx.documents_by_kind("conversation", INBOX_DOC_KIND).await?;
                    docs.extend(tx.documents_by_kind("global", INBOX_DOC_KIND).await?);
                    Ok(docs)
                })
            })
            .await?;
        let mut projection = InboxProjection::default();
        for doc in initial {
            projection.apply_doc(&doc, false);
        }
        let initial_items = to_protocol_items(&projection);
        if !initial_items.is_empty() {
            ctx.live.set_runtime_inbox(initial_items);
            ctx.mark_dirty(SliceMask::INBOX);
        }
        let cancel = ctx.task.child_token();
        let live = ctx.live.clone();
        let feed = ctx.feed.clone();
        ctx.spawn("orchestrator.inbox", async move {
            loop {
                let event = tokio::select! {
                    biased;
                    _ = cancel.cancelled() => return,
                    res = events.recv() => match res {
                        Some(event) => event,
                        None => return,
                    },
                };
                if event.document.doc_kind != INBOX_DOC_KIND {
                    continue;
                }
                if projection.apply_doc(&event.document, event.retired) {
                    live.set_runtime_inbox(to_protocol_items(&projection));
                    feed.mark_dirty(SliceMask::INBOX);
                }
            }
        });
        Ok(())
    }
}

fn to_protocol_items(projection: &InboxProjection) -> Vec<InboxItem> {
    projection.alerts().into_iter().map(alert_to_item).collect()
}

fn alert_to_item(alert: InboxAlert) -> InboxItem {
    let body_text = if !alert.message.is_empty() { alert.message } else { alert.title.clone() };
    let who = "runtime".to_string();
    let (kind, words) = match alert.kind {
        InboxAlertKind::BudgetReached => {
            let title = if alert.title.is_empty() {
                "Session budget reached".to_string()
            } else {
                alert.title
            };
            let tray = if body_text.is_empty() { title.clone() } else { body_text.clone() };
            (
                InboxKind::BudgetReached,
                InboxWords {
                    label: "budget_reached".to_string(),
                    title,
                    body: body_text.clone(),
                    tray,
                },
            )
        }
        InboxAlertKind::Mention => {
            let title = if alert.title.is_empty() {
                t("server.inbox.item.mention.title", &[("who", who.clone().into())])
            } else {
                alert.title
            };
            (
                InboxKind::Mention,
                InboxWords {
                    label: t("server.inbox.item.mention.label", &[]),
                    title,
                    body: body_text.clone(),
                    tray: String::new(),
                },
            )
        }
    };
    InboxItem {
        id: alert.id,
        kind,
        from: InboxFrom::Runtime(InboxFromRuntime {}),
        who,
        text: body_text,
        at: alert.created_at_ms,
        target: InboxTarget::Runtime(InboxTargetRuntime {
            task_id: alert.task_id,
            session_id: alert.session_id,
        }),
        words,
    }
}
