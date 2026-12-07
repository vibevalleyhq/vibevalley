#![forbid(unsafe_code)]

use std::cell::RefCell;
use std::collections::HashSet;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use gpui::App;
use vibevalley_core::i18n::t;
use vibevalley_env::home::{ReleaseChannel, current_channel};
pub use vibevalley_protocol::HostTrayPayload as Summary;
use vibevalley_protocol::{AgentRole, BoardSlice, CallState, CollabSlice, InboxItem, InboxSlice, PhaseView, SessionsSlice};

use crate::platform::tray_ffi::{NativeTray, TrayEvent};

#[derive(Clone)]
struct FeedSnapshot {
    sessions: Option<Arc<SessionsSlice>>,
    collab: Option<Arc<CollabSlice>>,
    inbox: Arc<InboxSlice>,
}

struct TrayFeedUpdate {
    snapshot: FeedSnapshot,
    notifications: Vec<(String, String)>,
}

struct InstalledTray {
    native: NativeTray,
    channel: ReleaseChannel,
    summary: Summary,
    feed: Option<FeedSnapshot>,
}

thread_local! { static TRAY: RefCell<Option<InstalledTray>> = const { RefCell::new(None) }; }

const FALLBACK_ICON_REL: &str = "brand/tray-release.png";

const fn channel_icon_rel(channel: ReleaseChannel) -> &'static str {
    match channel {
        ReleaseChannel::Release => FALLBACK_ICON_REL,
        ReleaseChannel::Beta => "brand/tray-beta.png",
        ReleaseChannel::Alpha => "brand/tray-alpha.png",
        ReleaseChannel::Dev => "brand/tray-dev.png",
    }
}

fn tray_icon_candidates(assets_dir: &Path, channel: ReleaseChannel) -> Vec<PathBuf> {
    let primary = assets_dir.join(channel_icon_rel(channel));
    let fallback = assets_dir.join(FALLBACK_ICON_REL);
    if primary == fallback { vec![fallback] } else { vec![primary, fallback] }
}

const fn channel_app_name(channel: ReleaseChannel) -> &'static str {
    match channel {
        ReleaseChannel::Release => "VibeValley",
        ReleaseChannel::Beta => "VibeValley Beta",
        ReleaseChannel::Alpha => "VibeValley Alpha",
        ReleaseChannel::Dev => "VibeValley Dev",
    }
}

const fn channel_menu_header(channel: ReleaseChannel) -> Option<&'static str> {
    match channel {
        ReleaseChannel::Release => None,
        ReleaseChannel::Beta | ReleaseChannel::Alpha | ReleaseChannel::Dev => Some(channel_app_name(channel)),
    }
}

fn format_tooltip(channel: ReleaseChannel, summary_title: &str) -> String {
    let trimmed = summary_title.trim();
    match channel {
        ReleaseChannel::Release => trimmed.to_string(),
        ReleaseChannel::Beta | ReleaseChannel::Alpha | ReleaseChannel::Dev => {
            let prefix = channel_app_name(channel);
            if trimmed.is_empty() {
                prefix.to_string()
            } else if trimmed.starts_with(prefix) {
                trimmed.to_string()
            } else {
                format!("{prefix} — {trimmed}")
            }
        }
    }
}

pub fn install(cx: &mut App) {
    let channel = current_channel();
    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel();
    let Some(native) = NativeTray::install(
        tray_icon_candidates(&crate::platform::assets::assets_dir(), channel),
        channel_app_name(channel),
        tx,
    ) else {
        return;
    };
    cx.spawn(async move |cx| {
        while let Some(event) = rx.recv().await {
            cx.update(|cx| match event {
                TrayEvent::Open => {
                    tracing::info!("tray menu: open requested");
                    crate::ensure_main_window(cx);
                    cx.activate(true);
                }
                TrayEvent::Quit => {
                    tracing::info!("tray menu: quit requested");
                    cx.quit();
                }
            });
        }
    })
    .detach();
    TRAY.with(|slot| {
        *slot.borrow_mut() = Some(InstalledTray {
            native,
            channel,
            summary: Summary::default(),
            feed: None,
        });
    });
    refresh();
}

/// Computes the tray title and menu lines directly from typed `StateFeed` slices.
pub(crate) fn build_tray_summary(sessions: Option<&SessionsSlice>, collab: Option<&CollabSlice>, inbox: &InboxSlice) -> Summary {
    let working = sessions
        .map(|s| {
            s.sessions
                .iter()
                .filter(|h| h.role == Some(AgentRole::Worker) && !h.free_user && matches!(h.phase, PhaseView::Working(_)))
                .count()
        })
        .unwrap_or(0);
    let waiting: Vec<String> = inbox
        .items
        .iter()
        .filter(|item| !item.words.tray.is_empty())
        .map(|item| item.words.tray.clone())
        .collect();
    let unread = collab.map(|c| c.channel_summary.unread_total).unwrap_or(0);

    let mut lines = Vec::with_capacity(2 + waiting.len());
    let status_line = if inbox.call == CallState::Live {
        if working > 0 {
            t("web.inbox.tray.working", &[("n", (working as i64).into())])
        } else {
            t("web.inbox.tray.idle", &[])
        }
    } else {
        t("web.inbox.tray.off", &[])
    };
    lines.push(status_line);
    lines.extend(waiting.iter().cloned());
    if unread > 0 {
        lines.push(t("web.inbox.tray.unread", &[("n", unread.into())]));
    }

    let mut title_parts = Vec::with_capacity(2);
    if working > 0 {
        title_parts.push(working.to_string());
    }
    if !waiting.is_empty() {
        title_parts.push(format!("{}!", waiting.len()));
    }
    Summary {
        title: title_parts.join(" · "),
        lines,
    }
}

/// Returns newly appeared inbox items' `(title, body)` pairs.
/// The first observation seeds `known` without firing notifications so existing items do not spam on boot.
pub(crate) fn collect_fresh_notifications(known: &mut Option<HashSet<String>>, items: &[InboxItem]) -> Vec<(String, String)> {
    let Some(seen) = known.as_mut() else {
        *known = Some(items.iter().map(|i| i.id.clone()).collect());
        return Vec::new();
    };
    let mut fresh = Vec::new();
    for item in items {
        if seen.insert(item.id.clone()) {
            fresh.push((item.words.title.clone(), item.words.body.clone()));
        }
    }
    fresh
}

/// Drives the native tray menu and background desktop notifications directly from `StateFeed`
/// without waiting for a mounted JS workbench view (works in `--background` mode too).
pub fn start_feed(cx: &mut App) {
    let server = cx.global::<crate::hosted::BridgeHub>().0.server().clone();
    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<TrayFeedUpdate>();
    v_core::rt::current_or_global_handle().spawn(async move {
        if let Some(ready) = server.ready() {
            ready.await;
        }
        let mut board_rx = crate::hosted::watch_typed_slice::<BoardSlice>(&*server);
        let mut sessions_rx = crate::hosted::watch_typed_slice::<SessionsSlice>(&*server);
        let mut collab_rx = crate::hosted::watch_typed_slice::<CollabSlice>(&*server);
        let mut inbox_rx = crate::hosted::watch_typed_slice::<InboxSlice>(&*server);
        if let Some(board) = board_rx.as_mut().map(|r| r.borrow_and_update().clone()) {
            vibevalley_rich::issue_chip::set_directory(&board.issues);
        }
        let mut sessions = sessions_rx.as_mut().map(|r| r.borrow_and_update().clone());
        let mut collab = collab_rx.as_mut().map(|r| r.borrow_and_update().clone());
        let mut inbox = inbox_rx.as_mut().map(|r| r.borrow_and_update().clone());
        let mut known: Option<HashSet<String>> = None;

        let push =
            |sessions: &Option<Arc<SessionsSlice>>, collab: &Option<Arc<CollabSlice>>, inbox: &Option<Arc<InboxSlice>>, known: &mut Option<HashSet<String>>| {
                let Some(inbox) = inbox.as_ref() else { return };
                let notifications = collect_fresh_notifications(known, &inbox.items);
                let _ = tx.send(TrayFeedUpdate {
                    snapshot: FeedSnapshot {
                        sessions: sessions.clone(),
                        collab: collab.clone(),
                        inbox: inbox.clone(),
                    },
                    notifications,
                });
            };
        push(&sessions, &collab, &inbox, &mut known);

        loop {
            let changed = tokio::select! {
                b = crate::hosted::next_watch(&mut board_rx) => {
                    if let Some(board) = b {
                        vibevalley_rich::issue_chip::set_directory(&board.issues);
                    }
                    false
                },
                s = crate::hosted::next_watch(&mut sessions_rx) => match s {
                    Some(v) => { sessions = Some(v); true }
                    None => false,
                },
                c = crate::hosted::next_watch(&mut collab_rx) => match c {
                    Some(v) => { collab = Some(v); true }
                    None => false,
                },
                i = crate::hosted::next_watch(&mut inbox_rx) => match i {
                    Some(v) => { inbox = Some(v); true }
                    None => false,
                },
            };
            if board_rx.is_none() && sessions_rx.is_none() && collab_rx.is_none() && inbox_rx.is_none() {
                break;
            }
            if changed {
                push(&sessions, &collab, &inbox, &mut known);
            }
        }
    });
    cx.spawn(async move |cx| {
        while let Some(update) = rx.recv().await {
            cx.update(|_cx| {
                apply_feed_snapshot(update.snapshot);
                if !update.notifications.is_empty() && !crate::platform::host::is_app_active() {
                    for (title, body) in update.notifications {
                        if let Err(err) = crate::platform::host::notify(&title, &body) {
                            tracing::debug!(error = %err, "tray notification skipped");
                        }
                    }
                }
            });
        }
    })
    .detach();
}

fn apply_feed_snapshot(snapshot: FeedSnapshot) {
    let summary = build_tray_summary(snapshot.sessions.as_deref(), snapshot.collab.as_deref(), &snapshot.inbox);
    let changed = TRAY.with(|slot| {
        let mut borrow = slot.borrow_mut();
        let Some(tray) = borrow.as_mut() else {
            return false;
        };
        tray.feed = Some(snapshot);
        if tray.summary == summary {
            return false;
        }
        tray.summary = summary;
        true
    });
    if changed {
        refresh();
    }
}

pub fn update(summary: &Summary) {
    TRAY.with(|slot| {
        if let Some(tray) = slot.borrow_mut().as_mut() {
            tray.feed = None;
            tray.summary = summary.clone();
        }
    });
    refresh();
}

pub fn refresh() {
    TRAY.with(|slot| {
        let mut borrow = slot.borrow_mut();
        let Some(tray) = borrow.as_mut() else { return };
        if let Some(feed) = tray.feed.as_ref() {
            tray.summary = build_tray_summary(feed.sessions.as_deref(), feed.collab.as_deref(), &feed.inbox);
        }
        let tooltip = format_tooltip(tray.channel, &tray.summary.title);
        tray.native.update_menu(
            channel_app_name(tray.channel),
            &tooltip,
            channel_menu_header(tray.channel),
            &tray.summary.lines,
            &t("desktop.open", &[]),
            &t("desktop.quit", &[]),
        );
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tray_icon_candidates_pick_channel_brand_icon_with_release_fallback() {
        let assets = Path::new("/repo/assets");
        assert_eq!(
            tray_icon_candidates(assets, ReleaseChannel::Release),
            vec![PathBuf::from("/repo/assets/brand/tray-release.png")]
        );
        assert_eq!(
            tray_icon_candidates(assets, ReleaseChannel::Beta),
            vec![
                PathBuf::from("/repo/assets/brand/tray-beta.png"),
                PathBuf::from("/repo/assets/brand/tray-release.png"),
            ]
        );
        assert_eq!(
            tray_icon_candidates(assets, ReleaseChannel::Alpha),
            vec![
                PathBuf::from("/repo/assets/brand/tray-alpha.png"),
                PathBuf::from("/repo/assets/brand/tray-release.png"),
            ]
        );
        assert_eq!(
            tray_icon_candidates(assets, ReleaseChannel::Dev),
            vec![
                PathBuf::from("/repo/assets/brand/tray-dev.png"),
                PathBuf::from("/repo/assets/brand/tray-release.png"),
            ]
        );
    }

    #[test]
    fn tooltip_and_menu_header_prefix_non_release_channels() {
        assert_eq!(channel_app_name(ReleaseChannel::Release), "VibeValley");
        assert_eq!(channel_app_name(ReleaseChannel::Beta), "VibeValley Beta");
        assert_eq!(channel_app_name(ReleaseChannel::Alpha), "VibeValley Alpha");
        assert_eq!(channel_app_name(ReleaseChannel::Dev), "VibeValley Dev");

        assert_eq!(channel_menu_header(ReleaseChannel::Release), None);
        assert_eq!(channel_menu_header(ReleaseChannel::Beta), Some("VibeValley Beta"));
        assert_eq!(channel_menu_header(ReleaseChannel::Alpha), Some("VibeValley Alpha"));
        assert_eq!(channel_menu_header(ReleaseChannel::Dev), Some("VibeValley Dev"));

        assert_eq!(format_tooltip(ReleaseChannel::Release, ""), "");
        assert_eq!(format_tooltip(ReleaseChannel::Release, "2 · 1!"), "2 · 1!");
        assert_eq!(format_tooltip(ReleaseChannel::Beta, ""), "VibeValley Beta");
        assert_eq!(format_tooltip(ReleaseChannel::Beta, "2"), "VibeValley Beta — 2");
        assert_eq!(format_tooltip(ReleaseChannel::Alpha, " 1! "), "VibeValley Alpha — 1!");
        assert_eq!(format_tooltip(ReleaseChannel::Dev, ""), "VibeValley Dev");
        assert_eq!(format_tooltip(ReleaseChannel::Dev, "VibeValley Dev — 3"), "VibeValley Dev — 3");
    }

    #[test]
    fn tray_summary_and_fresh_notifications_match_feed_state() {
        use vibevalley_protocol::{
            ChannelSummary, DoingView, ExecutionPolicy, InboxFrom, InboxFromOrchestrator, InboxKind, InboxTarget, InboxTargetIssue, InboxWords, IssueId,
            PhaseWorkingView, SessionAction, SessionController, SessionId, SessionView,
        };

        let make_item = |id: &str, tray: &str| InboxItem {
            id: id.into(),
            kind: InboxKind::Review,
            from: InboxFrom::Orchestrator(InboxFromOrchestrator {}),
            who: "w1".into(),
            text: "ready".into(),
            at: 1,
            target: InboxTarget::Issue(InboxTargetIssue { id: IssueId::from("i-1") }),
            words: InboxWords {
                label: "review".into(),
                title: format!("title-{id}"),
                body: format!("body-{id}"),
                tray: tray.into(),
            },
        };
        let working_worker = SessionView {
            id: SessionId::from("s-1"),
            controller: SessionController::IssueBoard,
            role: Some(AgentRole::Worker),
            subject: None,
            mode: None,
            name: "w1".into(),
            profile: None,
            runtime: "codex".into(),
            brief: String::new(),
            cwd: None,
            policy: ExecutionPolicy::SandboxDir,
            bindings: vec![],
            hired_at: 1,
            runs: 1,
            last_run: None,
            spent: None,
            subagents: None,
            tool_connections: None,
            telemetry: None,
            machine: None,
            phase: PhaseView::Working(PhaseWorkingView {
                since: 1,
                quiet_since: None,
                retry: None,
                doing: DoingView {
                    action: SessionAction::EditFile,
                    label: String::new(),
                    action_text: String::new(),
                },
            }),
            phase_text: String::new(),
            issue: None,
            channel: None,
            repo: None,
            orchestrator: false,
            free_user: false,
        };
        let free_worker = SessionView {
            id: SessionId::from("s-2"),
            free_user: true,
            ..working_worker.clone()
        };
        let sessions = SessionsSlice {
            seq: 1,
            sessions: vec![working_worker, free_worker],
            machines: vec![],
        };
        let collab = CollabSlice {
            seq: 1,
            chat: None,
            channel_summary: ChannelSummary {
                unread_total: 3,
                unread_under: Default::default(),
            },
            connectors: vec![],
        };
        let inbox = InboxSlice {
            seq: 1,
            items: vec![make_item("a", "w1 is done"), make_item("b", "")],
            call: CallState::Live,
            call_reason: String::new(),
        };

        let summary = build_tray_summary(Some(&sessions), Some(&collab), &inbox);
        assert_eq!(summary.title, "1 · 1!");
        assert_eq!(summary.lines.len(), 3);
        assert_eq!(summary.lines[1], "w1 is done");

        let mut known = None;
        assert!(collect_fresh_notifications(&mut known, &inbox.items).is_empty());
        let next_items = vec![make_item("a", "w1 is done"), make_item("c", "w2 failed")];
        assert_eq!(
            collect_fresh_notifications(&mut known, &next_items),
            vec![("title-c".to_string(), "body-c".to_string())]
        );
        assert!(collect_fresh_notifications(&mut known, &next_items).is_empty());
    }
}
