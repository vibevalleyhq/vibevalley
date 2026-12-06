//! Configurable periodic retention housekeeping across all append-only database
//! tables (`outbox_item`, `channel_delivery`, `session_mailbox`, `note_change`,
//! `session_event`, `durable_*`), host disk artifact directories
//! (`debug-bundles/`, `records/`, `issues/talk/`), orphan attachment GC, and
//! orphan note directory GC, backed by an exhaustive compile-time retention
//! catalog ([`RetentionTarget`] -> [`RetentionStrategy`]).

use std::collections::HashSet;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{Duration, SystemTime};

use serde::{Deserialize, Serialize};
use v_agent::durable::{DurableTable, PruneReport as DurablePruneReport};
use v_core::app::service;
use v_core::storage::{OrphanSweeper, extract_sha256_tokens, is_cas_blob_id};
use v_core::sync::{CancellationToken, Mutex as SyncMutex};
use vibevalley_env::home::{HomeSubdir, debug_bundles_dir, records_dir, talk_dir};
use vibevalley_protocol::ApiError;
use vibevalley_store_sql::SchemaTable;

use super::attachment::AttachmentStorage;
use super::backend::StorageBackend;
use crate::context::{ApiResultExt, Context, internal};

const DAY_SECS: u64 = 86_400;
const HOUR_SECS: u64 = 3_600;
const MIB: u64 = 1024 * 1024;

/// Retention policy classification assigned to every database table and `<home>` subdirectory.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RetentionStrategy {
    /// Pruned by TTL (and optional size cap) during [`Housekeeper::run_once`].
    Ttl,
    /// Bounded by per-parent row count or max file/size cap during [`Housekeeper::run_once`].
    BoundedCap,
    /// Reclaimed by orphan/grace GC against DB references during [`Housekeeper::run_once`].
    OrphanGc,
    /// Lifecycle bound to a parent entity (deleted on parent delete or cascade/state transition).
    FollowParent,
    /// Managed by its own dedicated sweeper or rotation (e.g. `MediaInputStorage`, log rotation).
    DedicatedSweeper,
    /// Durable user/system state kept until explicitly deleted.
    Permanent,
}

/// Exhaustive union of every persisted table and `<home>` subdirectory.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum RetentionTarget {
    StoreTable(SchemaTable),
    DurableTable(DurableTable),
    HomeSubdir(HomeSubdir),
}

/// Compile-time exhaustive retention classification for every table and `<home>` subdirectory.
///
/// Adding a new entity in `vibevalley-store-sql`, `vibevalley-agent::durable`, or a new
/// subdirectory in [`HomeSubdir`] causes a compile error here until its strategy is declared.
pub const fn retention_strategy(target: RetentionTarget) -> RetentionStrategy {
    match target {
        RetentionTarget::StoreTable(table) => match table {
            SchemaTable::Attachment => RetentionStrategy::OrphanGc,
            SchemaTable::Channel => RetentionStrategy::Permanent,
            SchemaTable::ChannelDelivery => RetentionStrategy::Ttl,
            SchemaTable::ChannelMention => RetentionStrategy::FollowParent,
            SchemaTable::ChannelMessage => RetentionStrategy::FollowParent,
            SchemaTable::ChannelParticipant => RetentionStrategy::Permanent,
            SchemaTable::ConnectorAccount => RetentionStrategy::Permanent,
            SchemaTable::ConnectorInbound => RetentionStrategy::FollowParent,
            SchemaTable::ConnectorOutbox => RetentionStrategy::FollowParent,
            SchemaTable::Cron => RetentionStrategy::Permanent,
            SchemaTable::EntityLink => RetentionStrategy::FollowParent,
            SchemaTable::Issue => RetentionStrategy::Permanent,
            SchemaTable::IssueActivity => RetentionStrategy::FollowParent,
            SchemaTable::IssueComment => RetentionStrategy::FollowParent,
            SchemaTable::MediaInput => RetentionStrategy::DedicatedSweeper,
            SchemaTable::MediaInputPin => RetentionStrategy::FollowParent,
            SchemaTable::MediaJob => RetentionStrategy::Permanent,
            SchemaTable::MediaLibraryItem => RetentionStrategy::Permanent,
            SchemaTable::Memory => RetentionStrategy::Permanent,
            SchemaTable::Note => RetentionStrategy::Permanent,
            SchemaTable::NoteChange => RetentionStrategy::BoundedCap,
            SchemaTable::NoteCollab => RetentionStrategy::FollowParent,
            SchemaTable::NoteSuggestion => RetentionStrategy::FollowParent,
            SchemaTable::NoteVersion => RetentionStrategy::FollowParent,
            SchemaTable::OutboxItem => RetentionStrategy::Ttl,
            SchemaTable::Pull => RetentionStrategy::Permanent,
            SchemaTable::RemoteDevice => RetentionStrategy::Permanent,
            SchemaTable::SeqCounter => RetentionStrategy::Permanent,
            SchemaTable::Session => RetentionStrategy::Permanent,
            SchemaTable::SessionEvent => RetentionStrategy::Ttl,
            SchemaTable::SessionMailbox => RetentionStrategy::Ttl,
            SchemaTable::SessionRun => RetentionStrategy::FollowParent,
        },
        RetentionTarget::DurableTable(table) => match table {
            DurableTable::Conversation => RetentionStrategy::Ttl,
            DurableTable::Document => RetentionStrategy::Permanent,
            DurableTable::Entry => RetentionStrategy::Ttl,
            DurableTable::Signal => RetentionStrategy::Ttl,
            DurableTable::Submission => RetentionStrategy::Ttl,
            DurableTable::Task => RetentionStrategy::Ttl,
        },
        RetentionTarget::HomeSubdir(subdir) => match subdir {
            HomeSubdir::Records => RetentionStrategy::Ttl,
            HomeSubdir::Backup => RetentionStrategy::BoundedCap,
            HomeSubdir::DebugBundles => RetentionStrategy::BoundedCap,
            HomeSubdir::Attachments => RetentionStrategy::OrphanGc,
            HomeSubdir::MediaStaging => RetentionStrategy::DedicatedSweeper,
            HomeSubdir::AttachmentCache => RetentionStrategy::OrphanGc,
            HomeSubdir::Note => RetentionStrategy::OrphanGc,
            HomeSubdir::NoteSnapshot => RetentionStrategy::OrphanGc,
            HomeSubdir::Issues => RetentionStrategy::Permanent,
            HomeSubdir::IssuesTalk => RetentionStrategy::Ttl,
            HomeSubdir::IssuesReports => RetentionStrategy::FollowParent,
            HomeSubdir::Agent => RetentionStrategy::Permanent,
            HomeSubdir::AgentTemplates => RetentionStrategy::Permanent,
            HomeSubdir::Skills => RetentionStrategy::Permanent,
            HomeSubdir::Conversations => RetentionStrategy::Permanent,
            HomeSubdir::Evals => RetentionStrategy::Permanent,
            HomeSubdir::Logs => RetentionStrategy::DedicatedSweeper,
        },
    }
}

/// Configurable retention windows, batch ceilings, and disk quotas for [`Housekeeper`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RetentionPolicy {
    /// Periodic housekeeping interval (`Duration::ZERO` disables background ticks).
    pub interval: Duration,
    /// Maximum rows deleted per SQLite/PostgreSQL batch statement to avoid long write locks.
    pub batch_size: u64,
    /// Upper bound on batches per table per housekeeping tick.
    pub max_batches_per_tick: usize,
    /// Retention window for completed (`done`) `outbox_item` rows.
    pub outbox_done_ttl: Duration,
    /// Retention window for settled (`status != 'pending'`) `channel_delivery` rows.
    pub channel_delivery_ttl: Duration,
    /// Retention window for settled (`status NOT IN ('pending', 'claimed')`) `session_mailbox` rows.
    pub session_mailbox_ttl: Duration,
    /// Maximum newest `note_change` rows retained per note (0 disables pruning).
    pub note_changes_keep_per_note: u64,
    /// Retention window for historical `session_event` rows belonging to `departed = true` sessions.
    pub departed_session_events_ttl: Duration,
    /// Maximum newest `session_event` rows retained per long-lived session (0 disables capping).
    pub active_session_events_keep_per_session: u64,
    /// Retention window for settled/terminal `durable_*` rows (`task`, `submission`, `signal`, compacted `entry`, stale `conversation`).
    pub durable_ttl: Duration,
    /// Number of newest diagnostic ZIP archives to retain under `<home>/debug-bundles/`.
    pub debug_bundles_keep: usize,
    /// Retention window for `oar-voyage/3` JSONL files under `<home>/records/`.
    pub records_ttl: Duration,
    /// Maximum total bytes retained under `<home>/records/` after TTL pruning.
    pub records_max_bytes: u64,
    /// Retention window for departed/orphan direct-talk sandboxes under `<home>/issues/talk/`.
    pub talk_dirs_ttl: Duration,
    /// Grace window protecting recently created attachments from orphan GC.
    pub orphan_attachment_grace: Duration,
    /// Grace window protecting recently created note directories from orphan GC.
    pub orphan_note_dir_grace: Duration,
}

impl Default for RetentionPolicy {
    fn default() -> Self {
        Self {
            interval: Duration::from_secs(HOUR_SECS),
            batch_size: 200,
            max_batches_per_tick: 20,
            outbox_done_ttl: Duration::from_secs(7 * DAY_SECS),
            channel_delivery_ttl: Duration::from_secs(30 * DAY_SECS),
            session_mailbox_ttl: Duration::from_secs(30 * DAY_SECS),
            note_changes_keep_per_note: 256,
            departed_session_events_ttl: Duration::from_secs(14 * DAY_SECS),
            active_session_events_keep_per_session: 2_000,
            durable_ttl: Duration::from_secs(30 * DAY_SECS),
            debug_bundles_keep: 10,
            records_ttl: Duration::from_secs(14 * DAY_SECS),
            records_max_bytes: 256 * MIB,
            talk_dirs_ttl: Duration::from_secs(30 * DAY_SECS),
            orphan_attachment_grace: Duration::from_secs(24 * HOUR_SECS),
            orphan_note_dir_grace: Duration::from_secs(24 * HOUR_SECS),
        }
    }
}

impl RetentionPolicy {
    /// Loads [`RetentionPolicy`] with optional `VIBEVALLEY_RETENTION_*` environment overrides.
    pub fn from_env() -> Self {
        let mut p = Self::default();
        let days = |name: &str| env_u64(name).map(|d| Duration::from_secs(d.saturating_mul(DAY_SECS)));
        let hours = |name: &str| env_u64(name).map(|h| Duration::from_secs(h.saturating_mul(HOUR_SECS)));
        if let Some(secs) = env_u64("VIBEVALLEY_RETENTION_INTERVAL_SECS") {
            p.interval = Duration::from_secs(secs);
        }
        if let Some(batch) = env_u64("VIBEVALLEY_RETENTION_BATCH_SIZE").filter(|&b| b > 0) {
            p.batch_size = batch;
        }
        if let Some(ttl) = days("VIBEVALLEY_RETENTION_OUTBOX_DAYS") {
            p.outbox_done_ttl = ttl;
        }
        if let Some(ttl) = days("VIBEVALLEY_RETENTION_DELIVERY_DAYS") {
            p.channel_delivery_ttl = ttl;
            p.session_mailbox_ttl = ttl;
        }
        if let Some(keep) = env_u64("VIBEVALLEY_RETENTION_NOTE_CHANGES_KEEP") {
            p.note_changes_keep_per_note = keep;
        }
        if let Some(ttl) = days("VIBEVALLEY_RETENTION_SESSION_EVENTS_DAYS") {
            p.departed_session_events_ttl = ttl;
        }
        if let Some(keep) = env_u64("VIBEVALLEY_RETENTION_SESSION_EVENTS_KEEP") {
            p.active_session_events_keep_per_session = keep;
        }
        if let Some(ttl) = days("VIBEVALLEY_RETENTION_DURABLE_DAYS") {
            p.durable_ttl = ttl;
        }
        if let Some(keep) = env_u64("VIBEVALLEY_RETENTION_DEBUG_BUNDLES_KEEP") {
            p.debug_bundles_keep = keep as usize;
        }
        if let Some(ttl) = days("VIBEVALLEY_RETENTION_RECORDS_DAYS") {
            p.records_ttl = ttl;
        }
        if let Some(mb) = env_u64("VIBEVALLEY_RETENTION_RECORDS_MAX_MB") {
            p.records_max_bytes = mb.saturating_mul(MIB);
        }
        if let Some(ttl) = days("VIBEVALLEY_RETENTION_TALK_DAYS") {
            p.talk_dirs_ttl = ttl;
        }
        if let Some(ttl) = hours("VIBEVALLEY_RETENTION_ORPHAN_GRACE_HOURS") {
            p.orphan_attachment_grace = ttl;
        }
        if let Some(ttl) = hours("VIBEVALLEY_RETENTION_ORPHAN_NOTE_GRACE_HOURS") {
            p.orphan_note_dir_grace = ttl;
        }
        p
    }
}

fn env_u64(name: &str) -> Option<u64> {
    std::env::var(name).ok().and_then(|v| v.trim().parse::<u64>().ok())
}

/// Summary produced by a single [`Housekeeper::run_once`] pass.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct RetentionReport {
    pub outbox_done: u64,
    pub channel_deliveries: u64,
    pub session_mailbox: u64,
    pub note_changes: u64,
    pub departed_session_events: u64,
    pub active_session_events: u64,
    pub durable_tasks: u64,
    pub durable_submissions: u64,
    pub durable_signals: u64,
    pub durable_entries: u64,
    pub durable_documents: u64,
    pub durable_conversations: u64,
    pub debug_bundles_removed: u64,
    pub debug_bundles_bytes: u64,
    pub records_removed: u64,
    pub records_bytes: u64,
    pub talk_dirs_removed: u64,
    pub talk_dirs_bytes: u64,
    pub orphan_attachments_removed: u64,
    pub orphan_attachments_bytes: u64,
    pub orphan_note_dirs_removed: u64,
    pub orphan_note_dirs_bytes: u64,
}

impl RetentionReport {
    pub fn total_removed(&self) -> u64 {
        self.outbox_done
            + self.channel_deliveries
            + self.session_mailbox
            + self.note_changes
            + self.departed_session_events
            + self.active_session_events
            + self.durable_tasks
            + self.durable_submissions
            + self.durable_signals
            + self.durable_entries
            + self.durable_documents
            + self.durable_conversations
            + self.debug_bundles_removed
            + self.records_removed
            + self.talk_dirs_removed
            + self.orphan_attachments_removed
            + self.orphan_note_dirs_removed
    }
}

/// Generic result of an orphan GC pass (supports `dry_run = true` preview).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct OrphanGcReport<T> {
    pub dry_run: bool,
    pub candidates: Vec<T>,
    pub total_bytes: u64,
    pub removed_count: u64,
    pub removed_bytes: u64,
}

/// One unreferenced note directory eligible for orphan GC.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct OrphanNoteDirCandidate {
    pub note_id: String,
    pub is_snapshot: bool,
    pub bytes: u64,
}

/// Result of [`Housekeeper::gc_orphan_note_dirs`] (supports `dry_run = true` preview).
pub type OrphanNoteDirReport = OrphanGcReport<OrphanNoteDirCandidate>;

/// One unreferenced attachment eligible for orphan GC.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct OrphanAttachmentCandidate {
    pub id: String,
    pub size: u64,
    /// `true` when the blob exists in storage without a matching row in the `attachment` table.
    pub unindexed_blob: bool,
}

/// Result of [`Housekeeper::gc_orphan_attachments`] (supports `dry_run = true` preview).
pub type OrphanAttachmentReport = OrphanGcReport<OrphanAttachmentCandidate>;

/// Periodic maintenance worker owned by [`super::Storage`].
pub struct Housekeeper {
    home: PathBuf,
    backend: Arc<dyn StorageBackend>,
    attachment: Arc<AttachmentStorage>,
    ctx: Arc<Context>,
    policy: RetentionPolicy,
    stop: CancellationToken,
}

impl Housekeeper {
    /// Creates a [`Housekeeper`] and registers its retention service on `ctx.supervisor`
    /// when `policy.interval > 0`.
    pub fn open_and_start(
        home: &Path,
        backend: Arc<dyn StorageBackend>,
        attachment: Arc<AttachmentStorage>,
        ctx: Arc<Context>,
        policy: RetentionPolicy,
    ) -> Arc<Self> {
        let housekeeper = Arc::new(Self {
            home: home.to_path_buf(),
            backend,
            attachment,
            ctx,
            policy,
            stop: CancellationToken::new(),
        });
        housekeeper.register_service();
        housekeeper
    }

    pub fn policy(&self) -> &RetentionPolicy {
        &self.policy
    }

    fn register_service(self: &Arc<Self>) {
        if self.policy.interval.is_zero() {
            return;
        }
        let housekeeper = Arc::downgrade(self);
        let interval = self.policy.interval;
        let stop = self.stop.clone();
        self.ctx.supervisor.register(service("storage.retention", move |cancel| async move {
            loop {
                tokio::select! {
                    biased;
                    () = cancel.cancelled() => break,
                    () = stop.cancelled() => break,
                    () = v_core::task::sleep(interval) => {
                        let Some(hk) = housekeeper.upgrade() else { break };
                        if let Err(err) = hk.run_once().await {
                            tracing::warn!(error = %err.message, "storage.retention pass failed");
                        }
                    }
                }
            }
        }));
    }

    /// Signals the supervised periodic housekeeping loop to stop cleanly.
    pub async fn close(&self) {
        self.stop.cancel();
    }

    /// Executes one bounded, batched retention sweep across append-only DB tables and host disk artifacts.
    pub async fn run_once(&self) -> Result<RetentionReport, ApiError> {
        let now_ms = self.ctx.now();
        let batch = self.policy.batch_size.max(1);
        let max_batches = self.policy.max_batches_per_tick.max(1);

        let outbox_cutoff = cutoff_ms(now_ms, self.policy.outbox_done_ttl);
        let outbox_done = prune_in_batches(batch, max_batches, |limit| async move {
            self.ctx.service.outbox.prune_done_batch(outbox_cutoff, limit).await.map_internal()
        })
        .await?;

        let delivery_cutoff = cutoff_ms(now_ms, self.policy.channel_delivery_ttl);
        let channel_deliveries = prune_in_batches(batch, max_batches, |limit| async move {
            self.ctx
                .service
                .channel
                .prune_settled_deliveries_batch(delivery_cutoff, limit)
                .await
                .map_internal()
        })
        .await?;

        let mailbox_cutoff = cutoff_ms(now_ms, self.policy.session_mailbox_ttl);
        let session_mailbox = prune_in_batches(batch, max_batches, |limit| async move {
            self.ctx.service.session.prune_settled_mailbox_batch(mailbox_cutoff, limit).await.map_internal()
        })
        .await?;

        let note_changes = if self.policy.note_changes_keep_per_note > 0 {
            let keep = self.policy.note_changes_keep_per_note;
            prune_in_batches(batch, max_batches, |limit| async move {
                self.ctx.service.note.prune_excess_note_changes_batch(keep, limit).await.map_internal()
            })
            .await?
        } else {
            0
        };

        let session_events_cutoff = cutoff_ms(now_ms, self.policy.departed_session_events_ttl);
        let departed_session_events = prune_in_batches(batch, max_batches, |limit| async move {
            self.ctx
                .service
                .session
                .prune_departed_events_batch(session_events_cutoff, limit)
                .await
                .map_internal()
        })
        .await?;

        let active_session_events = if self.policy.active_session_events_keep_per_session > 0 {
            let keep = self.policy.active_session_events_keep_per_session;
            prune_in_batches(batch, max_batches, |limit| async move {
                self.ctx.service.session.prune_excess_active_events_batch(keep, limit).await.map_internal()
            })
            .await?
        } else {
            0
        };

        let durable_cutoff = cutoff_ms(now_ms, self.policy.durable_ttl);
        let durable_store = self.ctx.service.durable();
        let mut durable_pruned = DurablePruneReport::default();
        for _ in 0..max_batches {
            let step = durable_store.prune_expired_batch(durable_cutoff, batch).await.map_internal()?;
            durable_pruned.add_assign(step);
            if step.total() == 0 {
                break;
            }
            tokio::task::yield_now().await;
        }

        let (debug_bundles_removed, debug_bundles_bytes) = prune_disk_entries(
            &debug_bundles_dir(&self.home),
            DiskPrunePolicy::files(".zip").keep_newest(self.policy.debug_bundles_keep),
        )
        .await?;
        let (records_removed, records_bytes) = prune_disk_entries(
            &records_dir(&self.home),
            DiskPrunePolicy::files(".jsonl")
                .cutoff(cutoff_ms(now_ms, self.policy.records_ttl))
                .max_bytes(self.policy.records_max_bytes),
        )
        .await?;

        let talk_cutoff = cutoff_ms(now_ms, self.policy.talk_dirs_ttl);
        let live_or_recent_sessions = self.ctx.service.session.list_live_or_recent_session_ids(talk_cutoff).await.map_internal()?;
        let (talk_dirs_removed, talk_dirs_bytes) = prune_disk_entries(
            &talk_dir(&self.home),
            DiskPrunePolicy::dirs().cutoff(talk_cutoff).protected(&live_or_recent_sessions),
        )
        .await?;

        let orphan_attachments = self.gc_orphan_attachments(false).await?;
        let orphan_note_dirs = self.gc_orphan_note_dirs(false).await?;

        let report = RetentionReport {
            outbox_done,
            channel_deliveries,
            session_mailbox,
            note_changes,
            departed_session_events,
            active_session_events,
            durable_tasks: durable_pruned.tasks,
            durable_submissions: durable_pruned.submissions,
            durable_signals: durable_pruned.signals,
            durable_entries: durable_pruned.entries,
            durable_documents: durable_pruned.documents,
            durable_conversations: durable_pruned.conversations,
            debug_bundles_removed,
            debug_bundles_bytes,
            records_removed,
            records_bytes,
            talk_dirs_removed,
            talk_dirs_bytes,
            orphan_attachments_removed: orphan_attachments.removed_count,
            orphan_attachments_bytes: orphan_attachments.removed_bytes,
            orphan_note_dirs_removed: orphan_note_dirs.removed_count,
            orphan_note_dirs_bytes: orphan_note_dirs.removed_bytes,
        };
        if report.total_removed() > 0 {
            tracing::info!(
                outbox_done = report.outbox_done,
                channel_deliveries = report.channel_deliveries,
                session_mailbox = report.session_mailbox,
                note_changes = report.note_changes,
                departed_session_events = report.departed_session_events,
                active_session_events = report.active_session_events,
                durable_tasks = report.durable_tasks,
                durable_submissions = report.durable_submissions,
                durable_signals = report.durable_signals,
                durable_entries = report.durable_entries,
                durable_conversations = report.durable_conversations,
                debug_bundles_removed = report.debug_bundles_removed,
                records_removed = report.records_removed,
                talk_dirs_removed = report.talk_dirs_removed,
                orphan_attachments_removed = report.orphan_attachments_removed,
                orphan_note_dirs_removed = report.orphan_note_dirs_removed,
                "storage.retention pass pruned stale entries"
            );
        }
        Ok(report)
    }

    /// Scans for unreferenced note directories under `<home>/note/` and `<home>/note_snapshot/`
    /// (and matching object-storage prefixes) whose note ID no longer exists in the `note` table
    /// and whose modification time is older than `policy.orphan_note_dir_grace`.
    pub async fn gc_orphan_note_dirs(&self, dry_run: bool) -> Result<OrphanNoteDirReport, ApiError> {
        let cutoff = cutoff_ms(self.ctx.now(), self.policy.orphan_note_dir_grace);
        let live_note_ids = self.ctx.service.note.list_all_note_ids().await.map_internal()?;

        let mut candidates = Vec::new();
        let mut seen = HashSet::new();
        for (subdir, is_snapshot) in [(HomeSubdir::Note, false), (HomeSubdir::NoteSnapshot, true)] {
            for entry in list_disk_entries(&subdir.path_under(&self.home), true, None).await? {
                if live_note_ids.contains(&entry.name) || entry.modified_ms >= cutoff {
                    continue;
                }
                let bytes = dir_size_bytes(&entry.path).await;
                seen.insert((is_snapshot, entry.name.clone()));
                candidates.push(OrphanNoteDirCandidate {
                    note_id: entry.name,
                    is_snapshot,
                    bytes,
                });
            }
        }

        // For non-local backends (S3/Memory), also scan backend prefixes `note/` and `note_snapshot/`.
        let mut backend_orphan_keys: std::collections::HashMap<(bool, String), Vec<String>> = std::collections::HashMap::new();
        let empty_active = HashSet::new();
        for (prefix, is_snapshot) in [("note/", false), ("note_snapshot/", true)] {
            if self.backend.local_path(prefix).is_some() {
                continue;
            }
            let scan = OrphanSweeper::sweep_prefix(self.backend.as_ref(), prefix, &empty_active, i64::MAX, true, |meta| {
                meta.key
                    .strip_prefix(prefix)
                    .and_then(|rest| rest.split('/').next())
                    .is_some_and(|nid| !nid.is_empty() && !live_note_ids.contains(nid))
            })
            .await
            .map_internal()?;
            let mut by_note: std::collections::HashMap<String, (i64, u64, Vec<String>)> = std::collections::HashMap::new();
            for obj in scan.candidates {
                let Some(note_id) = obj.key.strip_prefix(prefix).and_then(|r| r.split('/').next()) else {
                    continue;
                };
                let slot = by_note.entry(note_id.to_owned()).or_insert((0, 0, Vec::new()));
                slot.0 = slot.0.max(obj.last_modified_ms.unwrap_or(0));
                slot.1 = slot.1.saturating_add(obj.size);
                slot.2.push(obj.key);
            }
            for (note_id, (latest_ms, bytes, keys)) in by_note {
                if latest_ms >= cutoff {
                    continue;
                }
                if seen.insert((is_snapshot, note_id.clone())) {
                    candidates.push(OrphanNoteDirCandidate {
                        note_id: note_id.clone(),
                        is_snapshot,
                        bytes,
                    });
                }
                backend_orphan_keys.entry((is_snapshot, note_id)).or_default().extend(keys);
            }
        }

        let backend_orphan_keys = &backend_orphan_keys;
        let report = run_orphan_gc(dry_run, candidates, |c| c.bytes, |candidate| async move {
            let keys = backend_orphan_keys
                .get(&(candidate.is_snapshot, candidate.note_id.clone()))
                .cloned()
                .unwrap_or_default();
            let subdir = if candidate.is_snapshot { HomeSubdir::NoteSnapshot } else { HomeSubdir::Note };
            let local_dir = subdir.path_under(&self.home).join(&candidate.note_id);
            let mut removed_any = false;
            if tokio::fs::try_exists(&local_dir).await.unwrap_or(false) {
                if let Err(err) = tokio::fs::remove_dir_all(&local_dir).await {
                    tracing::warn!(note_id = %candidate.note_id, path = %local_dir.display(), error = %err, "storage.orphan_note_gc failed to remove directory");
                    return false;
                }
                removed_any = true;
            }
            for key in &keys {
                match self.backend.delete(key).await {
                    Ok(_) => removed_any = true,
                    Err(err) => {
                        tracing::warn!(note_id = %candidate.note_id, key = %key, error = %err, "storage.orphan_note_gc failed to delete backend object");
                    }
                }
            }
            removed_any
        })
        .await;

        if report.removed_count > 0 {
            tracing::info!(
                removed_count = report.removed_count,
                removed_bytes = report.removed_bytes,
                "storage.orphan_note_gc reclaimed unreferenced note directories"
            );
        }
        Ok(report)
    }

    /// Scans for unreferenced attachments older than `policy.orphan_attachment_grace`.
    ///
    /// When `dry_run` is `true`, no blobs or database rows are deleted and the returned
    /// report lists every candidate that would be reclaimed.
    pub async fn gc_orphan_attachments(&self, dry_run: bool) -> Result<OrphanAttachmentReport, ApiError> {
        let cutoff = cutoff_ms(self.ctx.now(), self.policy.orphan_attachment_grace);

        let db_candidates = self.ctx.service.storage.list_attachments_older_than(cutoff).await.map_internal()?;
        let all_db_ids = self.ctx.service.storage.list_all_attachment_ids().await.map_internal()?;
        let mut referenced = self.ctx.service.storage.list_referenced_attachment_ids().await.map_internal()?;
        referenced.extend(collect_note_attachment_refs(&self.backend).await?);

        let mut candidates = Vec::new();
        let mut active_blob_keys: HashSet<String> = all_db_ids.iter().chain(referenced.iter()).map(|id| format!("attachments/{id}")).collect();
        for (id, size, _created_at) in db_candidates {
            if referenced.contains(&id) {
                continue;
            }
            active_blob_keys.insert(format!("attachments/{id}"));
            candidates.push(OrphanAttachmentCandidate {
                id,
                size: size.max(0) as u64,
                unindexed_blob: false,
            });
        }

        let unindexed_scan = OrphanSweeper::sweep_prefix(self.backend.as_ref(), "attachments/", &active_blob_keys, cutoff, true, |meta| {
            meta.key
                .strip_prefix("attachments/")
                .is_some_and(|name| !name.contains('/') && is_cas_blob_id(name))
        })
        .await
        .map_internal()?;
        for orphan in unindexed_scan.candidates {
            if let Some(name) = orphan.key.strip_prefix("attachments/") {
                candidates.push(OrphanAttachmentCandidate {
                    id: name.to_owned(),
                    size: orphan.size,
                    unindexed_blob: true,
                });
            }
        }

        let db_ids_to_delete = SyncMutex::new(Vec::new());
        let db_ids_ref = &db_ids_to_delete;
        let report = run_orphan_gc(
            dry_run,
            candidates,
            |c| c.size,
            |candidate| async move {
                let key = format!("attachments/{}", candidate.id);
                match self.backend.delete(&key).await {
                    Ok(_) => {
                        // Best-effort eviction of any local read-through cache copy for remote/memory backends.
                        if self.backend.local_path(&key).is_none() {
                            let _ = tokio::fs::remove_file(self.attachment.path_of(&candidate.id)).await;
                        }
                        if !candidate.unindexed_blob {
                            db_ids_ref.lock().push(candidate.id.clone());
                        }
                        true
                    }
                    Err(err) => {
                        tracing::warn!(attachment_id = %candidate.id, error = %err, "storage.orphan_gc failed to delete blob");
                        false
                    }
                }
            },
        )
        .await;

        let db_ids_to_delete = db_ids_to_delete.into_inner();
        if !db_ids_to_delete.is_empty() {
            self.ctx.service.storage.delete_attachments_batch(&db_ids_to_delete).await.map_internal()?;
        }

        if report.removed_count > 0 {
            tracing::info!(
                removed_count = report.removed_count,
                removed_bytes = report.removed_bytes,
                "storage.orphan_gc reclaimed unreferenced attachments"
            );
        }
        Ok(report)
    }
}

async fn run_orphan_gc<T, F, Fut>(dry_run: bool, candidates: Vec<T>, size_of: impl Fn(&T) -> u64, mut delete: F) -> OrphanGcReport<T>
where
    T: Clone,
    F: FnMut(T) -> Fut,
    Fut: std::future::Future<Output = bool>,
{
    let total_bytes: u64 = candidates.iter().map(&size_of).sum();
    if dry_run || candidates.is_empty() {
        return OrphanGcReport {
            dry_run,
            candidates,
            total_bytes,
            removed_count: 0,
            removed_bytes: 0,
        };
    }
    let mut removed_count = 0u64;
    let mut removed_bytes = 0u64;
    for candidate in &candidates {
        if delete(candidate.clone()).await {
            removed_count += 1;
            removed_bytes = removed_bytes.saturating_add(size_of(candidate));
        }
    }
    OrphanGcReport {
        dry_run: false,
        candidates,
        total_bytes,
        removed_count,
        removed_bytes,
    }
}

fn cutoff_ms(now_ms: i64, ttl: Duration) -> i64 {
    let ttl_ms = ttl.as_millis().min(i64::MAX as u128) as i64;
    now_ms.saturating_sub(ttl_ms)
}

async fn prune_in_batches<F, Fut>(batch_size: u64, max_batches: usize, mut step: F) -> Result<u64, ApiError>
where
    F: FnMut(u64) -> Fut,
    Fut: std::future::Future<Output = Result<u64, ApiError>>,
{
    let mut total = 0u64;
    for _ in 0..max_batches {
        let deleted = step(batch_size).await?;
        total = total.saturating_add(deleted);
        if deleted < batch_size {
            break;
        }
        tokio::task::yield_now().await;
    }
    Ok(total)
}

#[derive(Debug)]
struct DiskEntry {
    path: PathBuf,
    name: String,
    size: u64,
    modified_ms: i64,
}

fn system_time_ms(res: std::io::Result<SystemTime>) -> i64 {
    res.ok()
        .and_then(|t| t.duration_since(SystemTime::UNIX_EPOCH).ok())
        .and_then(|d| i64::try_from(d.as_millis()).ok())
        .unwrap_or(0)
}

async fn list_disk_entries(dir: &Path, is_dir: bool, file_suffix: Option<&str>) -> Result<Vec<DiskEntry>, ApiError> {
    let mut rd = match tokio::fs::read_dir(dir).await {
        Ok(rd) => rd,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Ok(Vec::new()),
        Err(e) => return Err(internal(format!("read_dir {}: {e}", dir.display()))),
    };
    let mut entries = Vec::new();
    while let Some(entry) = rd.next_entry().await.map_internal()? {
        let name = entry.file_name().to_string_lossy().into_owned();
        if let Some(suffix) = file_suffix
            && !name.ends_with(suffix)
        {
            continue;
        }
        let Ok(ft) = entry.file_type().await else {
            continue;
        };
        if (is_dir && !ft.is_dir()) || (!is_dir && !ft.is_file()) {
            continue;
        }
        let Ok(meta) = entry.metadata().await else {
            continue;
        };
        entries.push(DiskEntry {
            path: entry.path(),
            name,
            size: if is_dir { 0 } else { meta.len() },
            modified_ms: system_time_ms(meta.modified()),
        });
    }
    Ok(entries)
}

async fn dir_size_bytes(root: &Path) -> u64 {
    let mut total = 0u64;
    let mut stack = vec![root.to_path_buf()];
    while let Some(dir) = stack.pop() {
        let Ok(mut rd) = tokio::fs::read_dir(&dir).await else {
            continue;
        };
        while let Ok(Some(entry)) = rd.next_entry().await {
            let Ok(ft) = entry.file_type().await else {
                continue;
            };
            if ft.is_dir() {
                stack.push(entry.path());
            } else if ft.is_file()
                && let Ok(meta) = entry.metadata().await
            {
                total = total.saturating_add(meta.len());
            }
        }
    }
    total
}

struct DiskPrunePolicy<'a> {
    is_dir: bool,
    file_suffix: Option<&'a str>,
    cutoff_ms: Option<i64>,
    keep_newest: Option<usize>,
    max_bytes: Option<u64>,
    protected_names: Option<&'a HashSet<String>>,
}

impl<'a> DiskPrunePolicy<'a> {
    fn files(suffix: &'a str) -> Self {
        Self {
            is_dir: false,
            file_suffix: Some(suffix),
            cutoff_ms: None,
            keep_newest: None,
            max_bytes: None,
            protected_names: None,
        }
    }

    fn dirs() -> Self {
        Self {
            is_dir: true,
            file_suffix: None,
            cutoff_ms: None,
            keep_newest: None,
            max_bytes: None,
            protected_names: None,
        }
    }

    fn cutoff(mut self, cutoff_ms: i64) -> Self {
        self.cutoff_ms = Some(cutoff_ms);
        self
    }

    fn keep_newest(mut self, keep: usize) -> Self {
        self.keep_newest = Some(keep);
        self
    }

    fn max_bytes(mut self, max_bytes: u64) -> Self {
        self.max_bytes = Some(max_bytes);
        self
    }

    fn protected(mut self, names: &'a HashSet<String>) -> Self {
        self.protected_names = Some(names);
        self
    }
}

async fn prune_disk_entries(dir: &Path, policy: DiskPrunePolicy<'_>) -> Result<(u64, u64), ApiError> {
    let entries = list_disk_entries(dir, policy.is_dir, policy.file_suffix).await?;
    if entries.is_empty() {
        return Ok((0, 0));
    }

    let mut to_remove = Vec::new();
    let mut survivors = Vec::new();
    for entry in entries {
        if policy.protected_names.is_some_and(|set| set.contains(&entry.name)) {
            continue;
        }
        if policy.cutoff_ms.is_some_and(|cutoff| entry.modified_ms < cutoff) {
            to_remove.push(entry);
        } else {
            survivors.push(entry);
        }
    }

    if let Some(keep) = policy.keep_newest
        && survivors.len() > keep
    {
        // Newest first (tie-break by lexicographical filename descending, which encodes timestamp).
        survivors.sort_by(|a, b| b.modified_ms.cmp(&a.modified_ms).then_with(|| b.name.cmp(&a.name)));
        to_remove.extend(survivors.drain(keep..));
    }

    if let Some(max_bytes) = policy.max_bytes {
        let mut total_bytes: u64 = survivors.iter().map(|e| e.size).sum();
        if total_bytes > max_bytes {
            // Evict oldest survivors first until total size fits within `max_bytes`.
            survivors.sort_by(|a, b| a.modified_ms.cmp(&b.modified_ms).then_with(|| a.name.cmp(&b.name)));
            for entry in survivors {
                if total_bytes <= max_bytes {
                    break;
                }
                total_bytes = total_bytes.saturating_sub(entry.size);
                to_remove.push(entry);
            }
        }
    }

    let mut removed = 0u64;
    let mut bytes_removed = 0u64;
    for entry in to_remove {
        let size = if policy.is_dir { dir_size_bytes(&entry.path).await } else { entry.size };
        let ok = if policy.is_dir {
            tokio::fs::remove_dir_all(&entry.path).await.is_ok()
        } else {
            tokio::fs::remove_file(&entry.path).await.is_ok()
        };
        if ok {
            removed += 1;
            bytes_removed = bytes_removed.saturating_add(size);
        }
    }
    Ok((removed, bytes_removed))
}

const NOTE_SCAN_MAX_BYTES: u64 = 4 * MIB;

async fn collect_note_attachment_refs(backend: &Arc<dyn StorageBackend>) -> Result<HashSet<String>, ApiError> {
    let mut refs = HashSet::new();
    for prefix in ["note/", "note_snapshot/"] {
        let objects = backend.list(prefix).await.map_internal()?;
        for meta in objects {
            if meta.size == 0 || meta.size > NOTE_SCAN_MAX_BYTES {
                continue;
            }
            let is_text = meta.key.ends_with(".json")
                || meta.key.ends_with(".md")
                || meta.key.ends_with(".html")
                || meta.key.ends_with(".txt")
                || meta.key.ends_with(".csv");
            if !is_text {
                continue;
            }
            if let Ok(Some(bytes)) = backend.get(&meta.key).await
                && let Ok(text) = std::str::from_utf8(&bytes)
            {
                extract_sha256_tokens(text, &mut refs);
            }
        }
    }
    Ok(refs)
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use v_core::core::time::ManualClock;
    use vibevalley_protocol::{Attachment, Issue, MediaInputKind, MediaInputRequest};

    use super::*;
    use crate::context::Context;
    use crate::service::Service;
    use crate::storage::Storage;

    async fn open_test_ctx(home: &Path, clock: Arc<ManualClock>) -> Arc<Context> {
        Context::test_with_clock(Service::open(home).await.unwrap(), clock)
    }

    #[test]
    fn extract_sha256_tokens_matches_only_64_lower_hex_ids() {
        let valid = "a".repeat(64);
        let too_short = "b".repeat(63);
        let too_long = "c".repeat(65);
        let upper = "A".repeat(64);
        let text = format!("![img](/api/v1/attachment/{valid}) short={too_short} long={too_long} upper={upper}");
        let mut out = HashSet::new();
        extract_sha256_tokens(&text, &mut out);
        assert_eq!(out, HashSet::from([valid]));
    }

    #[tokio::test]
    async fn prune_debug_bundles_keeps_newest_n_zip_files() {
        let dir = tempfile::tempdir().unwrap();
        let bundles = dir.path().join("debug-bundles");
        tokio::fs::create_dir_all(&bundles).await.unwrap();

        for i in 1..=5 {
            tokio::fs::write(bundles.join(format!("debug-bundle-2026-01-0{i}.zip")), vec![b'z'; 100])
                .await
                .unwrap();
        }
        // Non-zip file should be left untouched.
        tokio::fs::write(bundles.join("README.txt"), b"keep").await.unwrap();

        let (removed, bytes) = prune_disk_entries(&bundles, DiskPrunePolicy::files(".zip").keep_newest(2)).await.unwrap();
        assert_eq!(removed, 3);
        assert_eq!(bytes, 300);
        assert!(bundles.join("README.txt").exists());
        assert!(bundles.join("debug-bundle-2026-01-05.zip").exists());
        assert!(bundles.join("debug-bundle-2026-01-04.zip").exists());
        assert!(!bundles.join("debug-bundle-2026-01-01.zip").exists());
    }

    #[tokio::test]
    async fn prune_records_enforces_ttl_and_byte_quota() {
        let dir = tempfile::tempdir().unwrap();
        let records = dir.path().join("records");
        tokio::fs::create_dir_all(&records).await.unwrap();

        for i in 1..=4 {
            tokio::fs::write(records.join(format!("rec-0{i}.jsonl")), vec![b'x'; 500]).await.unwrap();
        }
        // With `now_ms` set far in the future of file mtimes and a 1-day TTL, all 4 files expire by TTL.
        let far_future = system_time_ms(Ok(SystemTime::now())) + 10 * 86_400_000;
        let (removed_ttl, bytes_ttl) = prune_disk_entries(
            &records,
            DiskPrunePolicy::files(".jsonl")
                .cutoff(cutoff_ms(far_future, Duration::from_secs(86_400)))
                .max_bytes(10_000),
        )
        .await
        .unwrap();
        assert_eq!(removed_ttl, 4);
        assert_eq!(bytes_ttl, 2_000);

        // Recreate 4 fresh files (500 bytes each = 2000 bytes) and enforce 1100-byte quota -> evicts 2 oldest.
        for i in 1..=4 {
            tokio::fs::write(records.join(format!("fresh-0{i}.jsonl")), vec![b'y'; 500]).await.unwrap();
        }
        let now = system_time_ms(Ok(SystemTime::now()));
        let (removed_quota, bytes_quota) = prune_disk_entries(
            &records,
            DiskPrunePolicy::files(".jsonl")
                .cutoff(cutoff_ms(now, Duration::from_secs(7 * 86_400)))
                .max_bytes(1_100),
        )
        .await
        .unwrap();
        assert_eq!(removed_quota, 2);
        assert_eq!(bytes_quota, 1_000);
        assert!(records.join("fresh-04.jsonl").exists());
        assert!(records.join("fresh-03.jsonl").exists());
    }

    #[tokio::test]
    async fn housekeeper_prunes_append_tables_in_batches_and_runs_periodically_on_manual_clock() {
        let dir = tempfile::tempdir().unwrap();
        let base_ms: i64 = 1_700_000_000_000;
        let clock = Arc::new(ManualClock::new(base_ms));
        let ctx = open_test_ctx(dir.path(), clock.clone()).await;

        let policy = RetentionPolicy {
            interval: Duration::from_millis(20),
            batch_size: 2,
            max_batches_per_tick: 10,
            outbox_done_ttl: Duration::from_secs(7 * DAY_SECS),
            channel_delivery_ttl: Duration::from_secs(30 * DAY_SECS),
            session_mailbox_ttl: Duration::from_secs(30 * DAY_SECS),
            note_changes_keep_per_note: 256,
            departed_session_events_ttl: Duration::from_secs(14 * DAY_SECS),
            debug_bundles_keep: 2,
            records_ttl: Duration::from_secs(14 * DAY_SECS),
            records_max_bytes: 10 * MIB,
            orphan_attachment_grace: Duration::from_secs(24 * HOUR_SECS),
            ..Default::default()
        };

        // Seed 5 done outbox rows (exceeding batch_size = 2), 1 pending, and 1 failed at `base_ms`.
        for i in 0..5 {
            let id = ctx.service.outbox.enqueue("test.done", &format!(r#"{{"i":{i}}}"#), base_ms).await.unwrap();
            ctx.service.outbox.complete(id).await.unwrap();
        }
        let pending_id = ctx.service.outbox.enqueue("test.pending", r#"{"p":1}"#, base_ms).await.unwrap();
        let failed_id = ctx.service.outbox.enqueue("test.failed", r#"{"f":1}"#, base_ms).await.unwrap();
        ctx.service.outbox.fail(failed_id, "boom").await.unwrap();

        let backend: Arc<dyn StorageBackend> = Arc::new(crate::storage::LocalFsBackend::new(dir.path()));
        let attachment = AttachmentStorage::open_with_backend(dir.path(), backend.clone(), ctx.clone());
        let housekeeper = Housekeeper::open_and_start(dir.path(), backend, attachment, ctx.clone(), policy);
        ctx.supervisor.start_all().await.unwrap();
        assert!(ctx.supervisor.is_running("storage.retention"));

        // Before TTL expires, nothing is pruned.
        clock.set(base_ms + 3 * (DAY_SECS as i64) * 1000);
        let early = housekeeper.run_once().await.unwrap();
        assert_eq!(early.outbox_done, 0);

        // Advance ManualClock past 7-day outbox TTL and wait for the periodic ticker to drain all 5 done rows in batches of 2.
        clock.set(base_ms + 8 * (DAY_SECS as i64) * 1000);
        v_core::task::timeout(Duration::from_secs(2), async {
            loop {
                if ctx.service.outbox.list().await.unwrap().len() == 2 {
                    break;
                }
                v_core::task::sleep(Duration::from_millis(10)).await;
            }
        })
        .await
        .expect("periodic housekeeper should prune expired done rows");

        // Verify a follow-up manual pass sees 0 remaining expired done rows and pending/failed survive intact.
        let after = housekeeper.run_once().await.unwrap();
        assert_eq!(after.outbox_done, 0);
        assert_eq!(ctx.service.outbox.count_failed().await.unwrap(), 1);
        let remaining = ctx.service.outbox.list().await.unwrap();
        let remaining_ids: Vec<i64> = remaining.iter().map(|r| r.id).collect();
        assert_eq!(remaining_ids, vec![pending_id, failed_id]);

        housekeeper.close().await;
        let _ = ctx.shutdown(Duration::from_secs(2)).await;
        ctx.service.close().await;
    }

    #[tokio::test]
    async fn orphan_attachment_gc_honors_grace_period_references_and_dry_run() {
        let dir = tempfile::tempdir().unwrap();
        let t0: i64 = 1_700_000_000_000;
        let clock = Arc::new(ManualClock::new(t0));
        let ctx = open_test_ctx(dir.path(), clock.clone()).await;

        let policy = RetentionPolicy {
            interval: Duration::ZERO,
            orphan_attachment_grace: Duration::from_secs(24 * HOUR_SECS),
            ..Default::default()
        };
        let storage = Storage::open_with(
            dir.path(),
            ctx.clone(),
            crate::storage::StorageOpenOptions {
                backend: Some(Arc::new(crate::storage::LocalFsBackend::new(dir.path()))),
                policy: Some(policy),
                ..Default::default()
            },
        )
        .await
        .unwrap();

        // 1. Old unreferenced attachment (should be reclaimed after grace period).
        let old_orphan = storage
            .keep(b"old-orphan-bytes".to_vec(), "orphan.bin".into(), "application/octet-stream".into())
            .await
            .unwrap();
        // 2. Old attachment referenced by an Issue (must be protected).
        let issue_ref = storage.keep(b"issue-ref-bytes".to_vec(), "issue.png".into(), "image/png".into()).await.unwrap();
        // 3. Old attachment referenced inside a Note file (must be protected).
        let note_ref = storage.keep(b"note-ref-bytes".to_vec(), "note.png".into(), "image/png".into()).await.unwrap();
        storage
            .backend
            .put(
                "note/n1/structure/main.md",
                format!("Embedded ![pic](/api/v1/attachment/{})", note_ref.id).into_bytes(),
                Some("text/markdown"),
            )
            .await
            .unwrap();
        // 4. Old attachment referenced by an active media_input hash (must be protected).
        let media_ref = storage.keep(b"media-ref-bytes".to_vec(), "clip.mp4".into(), "video/mp4".into()).await.unwrap();
        let _ = ctx
            .service
            .storage
            .reserve_media_input(
                "mi-1",
                &MediaInputRequest {
                    kind: MediaInputKind::Video,
                    name: "clip.mp4".into(),
                    mime: "video/mp4".into(),
                    size: media_ref.size,
                },
                t0,
                t0 + 100_000_000,
                256,
                1024 * 1024,
            )
            .await
            .unwrap();
        ctx.service.storage.set_media_input_hash("mi-1", &media_ref.id).await.unwrap();
        ctx.service.storage.mark_media_input_ready("mi-1", t0 + 100_000_000).await.unwrap();

        // Attach `issue_ref` to an Issue row.
        let mut issue = Issue::new("iss-1", 1, "Keep attachment", t0);
        issue.attachments = vec![Attachment {
            id: issue_ref.id.clone(),
            name: issue_ref.name.clone(),
            r#type: issue_ref.r#type.clone(),
            size: issue_ref.size,
            width: None,
            height: None,
        }];
        let ctx_issue = ctx.clone();
        ctx.service
            .tx()
            .once(move |tx| async move {
                ctx_issue.service.issue.put_in_tx(tx.conn(), &issue).await.map_internal()?;
                Ok::<_, ApiError>(())
            })
            .await
            .unwrap();

        // Advance clock by 25 hours so `old_orphan` is past grace, then upload a brand-new unreferenced attachment.
        clock.set(t0 + 25 * (HOUR_SECS as i64) * 1000);
        let fresh_orphan = storage
            .keep(b"fresh-orphan-bytes".to_vec(), "fresh.bin".into(), "application/octet-stream".into())
            .await
            .unwrap();

        // Dry-run preview: identifies ONLY `old_orphan` and deletes nothing.
        let preview = storage.gc_orphan_attachments(true).await.unwrap();
        assert!(preview.dry_run);
        assert_eq!(preview.removed_count, 0);
        assert_eq!(preview.candidates.len(), 1);
        assert_eq!(preview.candidates[0].id, old_orphan.id);
        assert!(storage.attachment.exists_blob(&old_orphan.id).await);

        // Actual GC run: removes `old_orphan`, preserves `fresh_orphan`, `issue_ref`, `note_ref`, and `media_ref`.
        let report = storage.gc_orphan_attachments(false).await.unwrap();
        assert!(!report.dry_run);
        assert_eq!(report.removed_count, 1);
        assert_eq!(report.removed_bytes, old_orphan.size as u64);
        assert!(!storage.attachment.exists_blob(&old_orphan.id).await);
        assert!(storage.by_id(&old_orphan.id).await.unwrap().is_none());

        for protected in [&fresh_orphan.id, &issue_ref.id, &note_ref.id, &media_ref.id] {
            assert!(storage.attachment.exists_blob(protected).await, "expected {protected} to survive GC");
            assert!(storage.by_id(protected).await.unwrap().is_some());
        }

        // Also test unindexed dangling blob on disk (not in `attachment` table) once past grace window.
        let dangling_id = "d".repeat(64);
        storage
            .backend
            .put(&format!("attachments/{dangling_id}"), b"dangling-blob".to_vec(), None)
            .await
            .unwrap();
        // Set clock far past file mtime + 24h grace.
        clock.set(system_time_ms(Ok(SystemTime::now())) + 48 * (HOUR_SECS as i64) * 1000);
        let preview_dangling = storage.gc_orphan_attachments(true).await.unwrap();
        assert!(preview_dangling.candidates.iter().any(|c| c.id == dangling_id && c.unindexed_blob));
        let cleaned_dangling = storage.gc_orphan_attachments(false).await.unwrap();
        assert!(cleaned_dangling.removed_count >= 1);
        assert!(!storage.attachment.exists_blob(&dangling_id).await);

        storage.close().await;
        let _ = ctx.shutdown(Duration::from_secs(2)).await;
        ctx.service.close().await;
    }

    #[tokio::test]
    async fn housekeeper_prunes_channel_deliveries_session_mailbox_note_changes_and_departed_events() {
        use vibevalley_protocol::{
            ActorKind, ExecutionPolicy, MessageKind, ParticipantId, PublishPlatform, PullRequestState, Session, SessionController, SessionEvent,
        };

        use crate::service::channel::{DeliveryStatus, NewDelivery, NewMessage};
        use crate::service::note::NewNote;
        use crate::service::pull::UpsertPullInput;
        use crate::service::session::MailboxSource;

        let dir = tempfile::tempdir().unwrap();
        let t0: i64 = 1_700_000_000_000;
        let clock = Arc::new(ManualClock::new(t0));
        let ctx = open_test_ctx(dir.path(), clock.clone()).await;

        let policy = RetentionPolicy {
            interval: Duration::ZERO,
            batch_size: 2,
            max_batches_per_tick: 10,
            channel_delivery_ttl: Duration::from_secs(30 * DAY_SECS),
            session_mailbox_ttl: Duration::from_secs(30 * DAY_SECS),
            note_changes_keep_per_note: 2,
            departed_session_events_ttl: Duration::from_secs(14 * DAY_SECS),
            ..Default::default()
        };
        let storage = Storage::open_with(
            dir.path(),
            ctx.clone(),
            crate::storage::StorageOpenOptions {
                backend: Some(Arc::new(crate::storage::LocalFsBackend::new(dir.path()))),
                policy: Some(policy),
                ..Default::default()
            },
        )
        .await
        .unwrap();

        // 1. Seed participants + channel + messages + 3 settled + 1 pending channel_delivery rows.
        ctx.service.channel.add_participant("user", ActorKind::User, "User", t0).await.unwrap();
        ctx.service.channel.add_participant("laozhou", ActorKind::Agent, "Laozhou", t0).await.unwrap();
        ctx.service.channel.create_channel("ch-1", false, "general", None, None, t0).await.unwrap();
        let ctx_c = ctx.clone();
        let recipient = ParticipantId::agent("laozhou");
        let delivery_ids: Vec<i64> = ctx
            .service
            .tx()
            .once(move |tx| async move {
                let tx = tx.conn();
                let mut ids = Vec::new();
                for i in 0..4 {
                    let msg_id = format!("msg-{i}");
                    ctx_c
                        .service
                        .channel
                        .insert_message_in_tx(
                            tx,
                            &NewMessage {
                                id: &msg_id,
                                channel_id: "ch-1",
                                sender: "user",
                                sender_kind: ActorKind::User,
                                sender_name: "User",
                                sender_agent: None,
                                kind: MessageKind::Chat,
                                body: "hello",
                                meta: None,
                                system_code: None,
                                send_key: None,
                                at: t0,
                                revision: (i + 1) as i64,
                                reply_number: None,
                            },
                        )
                        .await
                        .map_internal()?;
                    let id = ctx_c
                        .service
                        .channel
                        .insert_delivery_in_tx(
                            tx,
                            &NewDelivery {
                                message_id: &msg_id,
                                channel_id: "ch-1",
                                recipient: &recipient,
                                reason: "mention",
                                wakes: true,
                                held_by: None,
                                at: t0,
                            },
                        )
                        .await
                        .map_internal()?;
                    ids.push(id);
                }
                Ok::<_, ApiError>(ids)
            })
            .await
            .unwrap();
        for &id in &delivery_ids[0..3] {
            ctx.service.channel.settle_delivery(id, DeliveryStatus::Delivered, t0).await.unwrap();
        }

        // 2. Seed 3 settled + 1 pending session_mailbox rows.
        for i in 0..3 {
            let entry = ctx
                .service
                .session
                .enqueue_mailbox("sess-1", &format!("k-done-{i}"), MailboxSource::ChannelDirect, None, "hi", t0)
                .await
                .unwrap();
            ctx.service.session.settle_mailbox(entry.id, true, Some("ok"), t0).await.unwrap();
        }
        let pending_mb = ctx
            .service
            .session
            .enqueue_mailbox("sess-1", "k-pending", MailboxSource::ChannelDirect, None, "stay", t0)
            .await
            .unwrap();

        // 3. Seed 5 note_change rows for note-1 (keep_per_note = 2 -> prune oldest 3), plus an expired departed session
        //    with 3 events and an active session with 2 events.
        let ctx_n = ctx.clone();
        ctx.service
            .tx()
            .once(move |tx| async move {
                let tx = tx.conn();
                ctx_n
                    .service
                    .note
                    .add_in_tx(
                        tx,
                        NewNote {
                            id: "note-ret".into(),
                            title: "Ret Note".into(),
                            note_type: vibevalley_protocol::NoteType::Doc,
                            parent_id: None,
                            sort_order: 0,
                            in_tree: true,
                            preview: None,
                            by_id: "user".into(),
                            by_name: "User".into(),
                            version: 1,
                            created_at: t0,
                        },
                    )
                    .await
                    .map_internal()?;
                for seq in 1..=5 {
                    ctx_n
                        .service
                        .note
                        .add_file_change_in_tx(tx, "note-ret", seq, "user", None, &["structure/main.md".into()], &[], t0 + seq)
                        .await
                        .map_internal()?;
                }
                Ok::<_, ApiError>(())
            })
            .await
            .unwrap();

        let make_session = |id: &str| Session::new(id, SessionController::IssueBoard, id, "scripted", ExecutionPolicy::SandboxDir, t0);
        let make_ev = |seq: i64| {
            SessionEvent::new(
                seq,
                1,
                t0 + seq,
                vibevalley_protocol::SessionEventKind::AssistantMessage { text: format!("ev-{seq}") },
            )
        };
        ctx.service.session.put(&make_session("sess-departed"), true).await.unwrap();
        ctx.service.session.put(&make_session("sess-active"), false).await.unwrap();
        ctx.service
            .session
            .upsert_events_batch(&[
                ("sess-departed".into(), vec![make_ev(1), make_ev(2), make_ev(3)]),
                ("sess-active".into(), vec![make_ev(1), make_ev(2)]),
            ])
            .await
            .unwrap();

        // 4. Verify known_events are automatically cleared when a pull transitions to Merged.
        let open_pull = ctx
            .service
            .pull
            .upsert(UpsertPullInput {
                platform: PublishPlatform::Github,
                repo: "vibevalley".into(),
                number: 2,
                url: "https://example.test/pr/2".into(),
                branch: "feat/b".into(),
                base: "main".into(),
                state: PullRequestState::Open,
                issue_id: None,
                at: t0,
            })
            .await
            .unwrap();
        ctx.service.pull.keep_event(&open_pull.id, "ev-open", None, None).await.unwrap();
        assert_eq!(ctx.service.pull.known_events(&open_pull.id).await.unwrap().len(), 1);

        // Advance ManualClock by 31 days -> expired deliveries, mailboxes, excess note_changes, and departed session events prune cleanly.
        clock.set(t0 + 31 * (DAY_SECS as i64) * 1000);
        let report = storage.run_housekeeping().await.unwrap();
        assert_eq!(report.channel_deliveries, 3);
        assert_eq!(report.session_mailbox, 3);
        assert_eq!(report.note_changes, 3);
        assert_eq!(report.departed_session_events, 3);

        assert!(ctx.service.channel.delivery_is_pending(delivery_ids[3]).await.unwrap());
        let mb_left = ctx.service.session.list_mailbox("sess-1").await.unwrap();
        assert_eq!(mb_left.len(), 1);
        assert_eq!(mb_left[0].id, pending_mb.id);
        let kept_changes = ctx.service.note.file_changes_after("note-ret", 0, 10).await.unwrap();
        let kept_seqs: Vec<i64> = kept_changes.into_iter().map(|c| c.seq).collect();
        assert_eq!(kept_seqs, vec![4, 5]);
        assert!(ctx.service.session.list_events_after("sess-departed", "", 0, 10).await.unwrap().is_empty());
        assert_eq!(ctx.service.session.list_events_after("sess-active", "", 0, 10).await.unwrap().len(), 2);

        ctx.service.pull.set_state(&open_pull.id, PullRequestState::Merged, t0 + 1).await.unwrap();
        assert!(ctx.service.pull.known_events(&open_pull.id).await.unwrap().is_empty());

        storage.close().await;
        let _ = ctx.shutdown(Duration::from_secs(2)).await;
        ctx.service.close().await;
    }

    #[tokio::test]
    async fn debug_snapshot_exposes_outbox_dead_letters_and_debug_kit_replays() {
        let dir = tempfile::tempdir().unwrap();
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
        let app = crate::app::create_app_with_overrides(
            crate::Config {
                debug_enabled: true,
                ..crate::Config::for_test(dir.path())
            },
            crate::app::TestOverrides::new().with_registry(Arc::new(registry)),
        )
        .await
        .expect("server starts");

        let internals = app.test_internals();
        let dead_id = internals.service.outbox.enqueue("debug.test.dlq", r#"{"x":1}"#, 1_000).await.unwrap();
        internals.service.outbox.fail(dead_id, "forced dlq error").await.unwrap();

        let snap = internals.debug.snapshot().await.unwrap();
        let dlq_stat = snap
            .state_cache
            .caches
            .iter()
            .find(|c| c.name == "outbox.failed")
            .expect("debug.snapshot must include outbox.failed metric");
        assert_eq!(dlq_stat.entries, 1);

        let failed = internals.debug.outbox_failed_list(10).await.unwrap();
        assert_eq!(failed.len(), 1);
        assert_eq!(failed[0].id, dead_id);
        assert_eq!(failed[0].last_error.as_deref(), Some("forced dlq error"));

        internals.ctx.outbox.register("debug.test.dlq", |_| async move { Ok::<(), String>(()) });
        let replayed = internals.debug.outbox_replay(Some(dead_id)).await.unwrap();
        assert_eq!(replayed, 1);
        assert_eq!(internals.ctx.outbox.failed_count().await.unwrap(), 0);

        app.close().await;
    }

    #[test]
    fn retention_catalog_exhaustively_covers_every_table_and_home_subdir() {
        let mut store_names = HashSet::new();
        for &table in SchemaTable::ALL {
            assert!(store_names.insert(table.table_name()), "duplicate SchemaTable: {}", table.table_name());
            let strategy = retention_strategy(RetentionTarget::StoreTable(table));
            assert!(matches!(
                strategy,
                RetentionStrategy::Ttl
                    | RetentionStrategy::BoundedCap
                    | RetentionStrategy::OrphanGc
                    | RetentionStrategy::FollowParent
                    | RetentionStrategy::DedicatedSweeper
                    | RetentionStrategy::Permanent
            ));
        }

        let mut durable_names = HashSet::new();
        for &table in DurableTable::ALL {
            assert!(durable_names.insert(table.table_name()), "duplicate DurableTable: {}", table.table_name());
            let strategy = retention_strategy(RetentionTarget::DurableTable(table));
            assert!(matches!(
                strategy,
                RetentionStrategy::Ttl
                    | RetentionStrategy::BoundedCap
                    | RetentionStrategy::OrphanGc
                    | RetentionStrategy::FollowParent
                    | RetentionStrategy::DedicatedSweeper
                    | RetentionStrategy::Permanent
            ));
        }

        let mut subdir_paths = HashSet::new();
        for &subdir in HomeSubdir::ALL {
            assert!(subdir_paths.insert(subdir.rel_path()), "duplicate HomeSubdir: {}", subdir.rel_path());
            let strategy = retention_strategy(RetentionTarget::HomeSubdir(subdir));
            assert!(matches!(
                strategy,
                RetentionStrategy::Ttl
                    | RetentionStrategy::BoundedCap
                    | RetentionStrategy::OrphanGc
                    | RetentionStrategy::FollowParent
                    | RetentionStrategy::DedicatedSweeper
                    | RetentionStrategy::Permanent
            ));
        }
    }

    #[tokio::test]
    async fn execution_session_record_path_matches_housekeeper_records_dir() {
        let dir = tempfile::tempdir().unwrap();
        let cfg = crate::agent::runtime::RuntimeConfig::under(dir.path());
        assert_eq!(cfg.records_dir, records_dir(dir.path()));

        tokio::fs::create_dir_all(&cfg.records_dir).await.unwrap();
        let session_record = cfg.records_dir.join("w42.jsonl");
        tokio::fs::write(&session_record, b"{\"seq\":1}\n").await.unwrap();

        let far_future = system_time_ms(Ok(SystemTime::now())) + 30 * 86_400_000;
        let (removed, _) = prune_disk_entries(
            &cfg.records_dir,
            DiskPrunePolicy::files(".jsonl")
                .cutoff(cutoff_ms(far_future, Duration::from_secs(14 * DAY_SECS)))
                .max_bytes(256 * MIB),
        )
        .await
        .unwrap();
        assert_eq!(removed, 1);
        assert!(!session_record.exists());
    }

    #[tokio::test]
    async fn housekeeper_prunes_active_events_talk_dirs_durable_tables_orphan_attachments_and_note_dirs() {
        use v_agent::durable::{SubmissionStatus, Task, TaskStatus};
        use vibevalley_protocol::{ExecutionPolicy, Session, SessionController};

        use crate::service::note::NewNote;

        let dir = tempfile::tempdir().unwrap();
        let now_real = system_time_ms(Ok(SystemTime::now()));
        let t0 = now_real;
        let clock = Arc::new(ManualClock::new(t0));
        let ctx = open_test_ctx(dir.path(), clock.clone()).await;

        let policy = RetentionPolicy {
            interval: Duration::ZERO,
            batch_size: 10,
            max_batches_per_tick: 10,
            active_session_events_keep_per_session: 3,
            durable_ttl: Duration::from_secs(7 * DAY_SECS),
            talk_dirs_ttl: Duration::from_secs(7 * DAY_SECS),
            orphan_attachment_grace: Duration::from_secs(24 * HOUR_SECS),
            orphan_note_dir_grace: Duration::from_secs(24 * HOUR_SECS),
            ..Default::default()
        };
        let storage = Storage::open_with(
            dir.path(),
            ctx.clone(),
            crate::storage::StorageOpenOptions {
                backend: Some(Arc::new(crate::storage::LocalFsBackend::new(dir.path()))),
                policy: Some(policy),
                ..Default::default()
            },
        )
        .await
        .unwrap();

        // 1. Long-lived active session with 6 events -> capped to newest 3 (seqs 4, 5, 6).
        let active_session = Session::new("orch-live", SessionController::Channel, "orch", "scripted", ExecutionPolicy::SandboxDir, t0);
        ctx.service.session.put(&active_session, false).await.unwrap();
        let make_ev = |seq: i64| {
            vibevalley_protocol::SessionEvent::new(
                seq,
                1,
                t0 + seq,
                vibevalley_protocol::SessionEventKind::AssistantMessage { text: format!("ev-{seq}") },
            )
        };
        ctx.service
            .session
            .upsert_events_batch(&[("orch-live".into(), (1..=6).map(make_ev).collect())])
            .await
            .unwrap();

        // 2. Talk dirs: one for live session (protected), one for departed/orphan session (pruned).
        let live_talk = talk_dir(dir.path()).join("orch-live");
        let stale_talk = talk_dir(dir.path()).join("w-stale");
        tokio::fs::create_dir_all(&live_talk).await.unwrap();
        tokio::fs::create_dir_all(&stale_talk).await.unwrap();
        tokio::fs::write(live_talk.join("keep.txt"), b"live").await.unwrap();
        tokio::fs::write(stale_talk.join("old.txt"), b"stale-talk-bytes").await.unwrap();

        // 3. Orphan attachment uploaded at t0 (reclaimed automatically by run_housekeeping after grace).
        let orphan_att = storage
            .keep(b"orphan-periodic-bytes".to_vec(), "orphan.bin".into(), "application/octet-stream".into())
            .await
            .unwrap();

        // 4. Live note dir (protected) + orphan note dir & snapshot dir (reclaimed after grace).
        let ctx_n = ctx.clone();
        ctx.service
            .tx()
            .once(move |tx| async move {
                ctx_n
                    .service
                    .note
                    .add_in_tx(
                        tx.conn(),
                        NewNote {
                            id: "note-live".into(),
                            title: "Live Note".into(),
                            note_type: vibevalley_protocol::NoteType::Doc,
                            parent_id: None,
                            sort_order: 0,
                            in_tree: true,
                            preview: None,
                            by_id: "user".into(),
                            by_name: "User".into(),
                            version: 1,
                            created_at: t0,
                        },
                    )
                    .await
                    .map_internal()?;
                Ok::<_, ApiError>(())
            })
            .await
            .unwrap();
        let live_note_dir = HomeSubdir::Note.path_under(dir.path()).join("note-live");
        let orphan_note_dir = HomeSubdir::Note.path_under(dir.path()).join("note-orphan");
        let orphan_snap_dir = HomeSubdir::NoteSnapshot.path_under(dir.path()).join("note-orphan");
        tokio::fs::create_dir_all(&live_note_dir).await.unwrap();
        tokio::fs::create_dir_all(&orphan_note_dir).await.unwrap();
        tokio::fs::create_dir_all(&orphan_snap_dir).await.unwrap();
        tokio::fs::write(live_note_dir.join("manifest.json"), b"{}").await.unwrap();
        tokio::fs::write(orphan_note_dir.join("manifest.json"), b"{}").await.unwrap();
        tokio::fs::write(orphan_snap_dir.join("snap.json"), b"{}").await.unwrap();

        // 5. Durable tables: expired terminal task, settled submission, consumed signal, stale conversation + entries,
        //    plus an active conversation with a document & pending task (must survive).
        let durable = ctx.service.durable();
        durable
            .write(move |tx| {
                Box::pin(async move {
                    tx.create_conversation("conv-stale", "").await?;
                    tx.append_entry("conv-stale", "message", &serde_json::json!({"text":"old"})).await?;
                    tx.create_task(Task {
                        id: "task-done".into(),
                        conversation_id: "conv-stale".into(),
                        owner_task_id: String::new(),
                        dedup_key: String::new(),
                        kind: "turn".into(),
                        is_model_task: true,
                        status: TaskStatus::Terminal,
                        terminal_reason: "done".into(),
                        restart_count: 0,
                        restart_limit: 3,
                        phase_name: String::new(),
                        checkpoint: serde_json::json!(null),
                        wake_until_ms: 0,
                        wait_mode: None,
                        wait_task_ids: vec![],
                        wait_signal_name: String::new(),
                        memo: serde_json::json!(null),
                        result: serde_json::json!(null),
                        error_text: String::new(),
                        created_at_ms: t0,
                        updated_at_ms: t0,
                    })
                    .await?;
                    // Stale conversation WITH a stale conversation-scoped document (e.g. `pi.route`),
                    // verifying that stale docs no longer deadlock conversation reclamation.
                    tx.put_document("conversation", "conv-stale", "pi.route", &serde_json::json!({"stale":true}))
                        .await?;
                    let (sub, _) = tx.submit("conv-stale", "req-1", "prompt", &serde_json::json!({}), None).await?;
                    tx.settle(&sub.id, SubmissionStatus::Done, &serde_json::json!({})).await?;
                    tx.send_signal("task-done", "ping", None, &serde_json::json!({})).await?;
                    tx.consume_first_signal("task-done", "ping").await?;

                    // Protected active conversation with document + pending task.
                    tx.create_conversation("conv-active", "").await?;
                    tx.put_document("conversation", "conv-active", "pi.route", &serde_json::json!({"ok":true}))
                        .await?;
                    tx.create_task(Task {
                        id: "task-active".into(),
                        conversation_id: "conv-active".into(),
                        owner_task_id: String::new(),
                        dedup_key: String::new(),
                        kind: "turn".into(),
                        is_model_task: true,
                        status: TaskStatus::Running,
                        terminal_reason: String::new(),
                        restart_count: 0,
                        restart_limit: 3,
                        phase_name: String::new(),
                        checkpoint: serde_json::json!(null),
                        wake_until_ms: 0,
                        wait_mode: None,
                        wait_task_ids: vec![],
                        wait_signal_name: String::new(),
                        memo: serde_json::json!(null),
                        result: serde_json::json!(null),
                        error_text: String::new(),
                        created_at_ms: t0,
                        updated_at_ms: t0,
                    })
                    .await?;
                    Ok(())
                })
            })
            .await
            .unwrap();

        // Advance clock by 15 days so all TTLs & grace windows have expired.
        clock.set(t0 + 15 * (DAY_SECS as i64) * 1000);
        let report = storage.run_housekeeping().await.unwrap();

        assert_eq!(report.active_session_events, 3);
        let remaining_evs = ctx.service.session.list_events_after("orch-live", "", 0, 10).await.unwrap();
        let remaining_seqs: Vec<i64> = remaining_evs.into_iter().map(|e| e.seq).collect();
        assert_eq!(remaining_seqs, vec![4, 5, 6]);

        assert_eq!(report.talk_dirs_removed, 1);
        assert!(live_talk.exists());
        assert!(!stale_talk.exists());

        assert_eq!(report.orphan_attachments_removed, 1);
        assert!(!storage.attachment.exists_blob(&orphan_att.id).await);

        assert_eq!(report.orphan_note_dirs_removed, 2);
        assert!(live_note_dir.exists());
        assert!(!orphan_note_dir.exists());
        assert!(!orphan_snap_dir.exists());

        assert_eq!(report.durable_signals, 1);
        assert_eq!(report.durable_submissions, 1);
        assert_eq!(report.durable_tasks, 1);
        assert_eq!(report.durable_entries, 1);
        assert_eq!(report.durable_documents, 1);
        assert_eq!(report.durable_conversations, 1);

        // Verify protected active durable rows survived.
        let (active_conv, active_task) = durable
            .read(|r| Box::pin(async move { Ok((r.conversation("conv-active").await?, r.task("task-active").await?)) }))
            .await
            .unwrap();
        assert_eq!(active_conv.id, "conv-active");
        assert_eq!(active_task.id, "task-active");

        storage.close().await;
        let _ = ctx.shutdown(Duration::from_secs(2)).await;
        ctx.service.close().await;
    }

    #[tokio::test]
    async fn gc_orphan_attachments_protects_comments_media_jobs_and_note_snapshots() {
        let dir = tempfile::tempdir().unwrap();
        let t0 = 2_000_000_000_000i64;
        let clock = Arc::new(ManualClock::new(t0));
        let ctx = open_test_ctx(dir.path(), clock.clone()).await;
        let storage = Storage::open(dir.path(), ctx.clone()).await.unwrap();

        let att_comment = storage
            .attachment
            .keep(b"comment-att-bytes".to_vec(), "comment.png".into(), "image/png".into())
            .await
            .unwrap();
        let att_job = storage
            .attachment
            .keep(b"media-job-bytes".to_vec(), "gen.png".into(), "image/png".into())
            .await
            .unwrap();
        let att_snapshot = storage
            .attachment
            .keep(b"snapshot-att-bytes".to_vec(), "snap.png".into(), "image/png".into())
            .await
            .unwrap();
        let att_orphan = storage
            .attachment
            .keep(b"true-orphan-bytes".to_vec(), "orphan.png".into(), "image/png".into())
            .await
            .unwrap();

        // 1. Referenced only by `issue_comment`.
        let issue = Issue::new("iss-gc-1", 1, "Comment ref test", t0);
        ctx.service.issue.put(&issue).await.unwrap();
        ctx.service
            .issue
            .create_comment(crate::service::issue::NewIssueComment {
                id: "cmt-gc-1".into(),
                issue_id: issue.id.clone(),
                author: vibevalley_protocol::ActorRef::User { id: "user:self".into() },
                body: "See attached".into(),
                attachments: vec![att_comment.clone()],
                send_key: None,
                created_at: t0,
            })
            .await
            .unwrap();

        // 2. Referenced only by `media_job.data`.
        let tx = ctx.service.begin_tx().await.unwrap();
        ctx.service
            .media
            .save_job_in_tx(
                &tx,
                &vibevalley_protocol::MediaJobRow {
                    id: "mj-gc-1".into(),
                    kind: "image".into(),
                    phase: "ready".into(),
                    data: format!(r#"{{"attachment":{{"id":"{}"}}}}"#, att_job.id),
                    created_at: t0,
                    updated_at: t0,
                },
            )
            .await
            .unwrap();
        crate::db::commit_tx(tx).await.unwrap();

        // 3. Referenced only by a `note_snapshot/` JSON file.
        let snap_dir = dir.path().join("note_snapshot/note-gc-1/v1/structure");
        std::fs::create_dir_all(&snap_dir).unwrap();
        std::fs::write(snap_dir.join("doc.json"), format!(r#"{{"ref":"{}"}}"#, att_snapshot.id)).unwrap();

        // Advance past orphan grace window (24h -> 3 days).
        clock.set(t0 + 3 * (DAY_SECS as i64) * 1000);
        let report = storage.gc_orphan_attachments(false).await.unwrap();

        assert_eq!(report.removed_count, 1, "only the truly unreferenced attachment should be deleted");
        assert!(
            storage.attachment.exists_blob(&att_comment.id).await,
            "issue_comment attachment must survive GC"
        );
        assert!(storage.attachment.exists_blob(&att_job.id).await, "media_job attachment must survive GC");
        assert!(
            storage.attachment.exists_blob(&att_snapshot.id).await,
            "note_snapshot attachment must survive GC"
        );
        assert!(
            !storage.attachment.exists_blob(&att_orphan.id).await,
            "true orphan attachment must be reclaimed"
        );

        storage.close().await;
        let _ = ctx.shutdown(Duration::from_secs(2)).await;
        ctx.service.close().await;
    }
}
