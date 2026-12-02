//! Reusable conformance suite verifying `StorageBackend` implementations
//! against VibeValley's durable semantics (ACID rollback, ordering, signals,
//! scheduler wakeups, and reopen recovery).

use std::future::Future;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use futures_util::FutureExt as _;
use serde_json::{Value, json};
use tokio::sync::{Barrier, mpsc};
use tokio::task::JoinSet;

use super::{Compaction, Error, QuerySpec, Result, Scheduler, SortDir, Store, SubmissionStatus, Task, TaskStatus, Transition, WaitMode};

const WAIT: Duration = Duration::from_secs(5);

pub async fn run_storage_conformance<F, Fut>(mut make: F) -> Result<()>
where
    F: FnMut() -> Fut,
    Fut: Future<Output = Result<Store>>,
{
    test_conversations_forks_compaction_and_reset(&make().await?).await?;
    test_documents_revs_ordering_and_alert(&make().await?).await?;
    test_atomic_rollback_and_concurrency(&make().await?).await?;
    test_submissions_and_settle_wakeup(&make().await?).await?;
    test_tasks_signals_and_scheduler(&make().await?).await?;
    run_query_spec_conformance(&make().await?).await?;
    Ok(())
}

/// Verifies unified UUID v7 ID generation and `QuerySpec` / `CursorPage` filtering,
/// deterministic sorting, cursor pagination, and error handling on any `Store` backend.
pub async fn run_query_spec_conformance(store: &Store) -> Result<()> {
    let before_ms = vibevalley_kit::time::now_ms();

    let (conv_ids, task_ids, sub_ids, sig_ids) = store
        .write_async(|tx| {
            Box::pin(async move {
                // 1. Auto-generated IDs must be strictly monotonic RFC 9562 UUID v7s.
                let mut conv_ids = Vec::new();
                for provider in ["deepseek-flash", "deepseek-pro", "deepseek-flash"] {
                    let c = tx.create_conversation_async("", provider).await?;
                    conv_ids.push(c.id);
                }
                let fork = tx.fork_conversation_async(&conv_ids[0], "", "owner-1", "", 0).await?;
                conv_ids.push(fork.id);

                // Entries for conv 0.
                for idx in 1..=5 {
                    let kind = if idx % 2 == 0 { "pi.assistant" } else { "pi.user" };
                    tx.append_entry_async(&conv_ids[0], kind, &json!({ "idx": idx })).await?;
                }

                // Documents across scopes and kinds.
                tx.put_document_async("conversation", &conv_ids[0], "alpha", &json!({ "n": 1 })).await?;
                tx.put_document_async("conversation", &conv_ids[0], "beta", &json!({ "n": 2 })).await?;
                tx.put_document_async("conversation", &conv_ids[1], "alpha", &json!({ "n": 3 })).await?;
                tx.put_document_async("conversation", &conv_ids[0], "alpha", &json!({ "n": 4 })).await?;

                // Tasks with intentional timestamp ties (same created_at_ms) and varied statuses/flags.
                let mut task_ids = Vec::new();
                let specs = [
                    ("agent", TaskStatus::Pending, true, 1000_i64, "owner-a"),
                    ("agent", TaskStatus::Running, false, 1000_i64, "owner-a"),
                    ("tool", TaskStatus::Sleeping, false, 2000_i64, "owner-b"),
                    ("agent", TaskStatus::Terminal, true, 2000_i64, "owner-a"),
                    ("tool", TaskStatus::Pending, false, 3000_i64, "owner-b"),
                ];
                for (kind, status, is_model_task, created_at_ms, owner) in specs {
                    let mut t = Task::new(kind, "run");
                    t.id.clear(); // force store-side ID generation
                    t.conversation_id = conv_ids[0].clone();
                    t.owner_task_id = owner.into();
                    t.status = status;
                    t.is_model_task = is_model_task;
                    t.created_at_ms = created_at_ms;
                    let (saved, dup) = tx.create_task_async(t).await?;
                    assert!(!dup);
                    task_ids.push(saved.id);
                }

                // Submissions.
                let mut sub_ids = Vec::new();
                for i in 0..3 {
                    let (sub, dup) = tx.submit_async(&conv_ids[0], &format!("req-{i}"), "prompt", &json!({ "i": i }), None).await?;
                    assert!(!dup);
                    if i == 1 {
                        tx.set_submission_status_async(&sub.id, SubmissionStatus::Placed).await?;
                    }
                    sub_ids.push(sub.id);
                }

                // Signals (one consumed, two pending).
                let mut sig_ids = Vec::new();
                for i in 0..3 {
                    let (sig, dup) = tx.send_signal_async(&task_ids[0], "wake", Some(&format!("k-{i}")), &json!({ "i": i })).await?;
                    assert!(!dup);
                    sig_ids.push(sig.id);
                }
                let consumed = tx.consume_first_signal_async(&task_ids[0], "wake").await?;
                assert_eq!(consumed.as_ref().map(|s| s.id.as_str()), Some(sig_ids[0].as_str()));

                Ok((conv_ids, task_ids, sub_ids, sig_ids))
            })
        })
        .await?;

    let after_ms = vibevalley_kit::time::now_ms();
    for group in [&conv_ids, &task_ids, &sub_ids, &sig_ids] {
        for pair in group.windows(2) {
            assert!(pair[0] < pair[1], "expected strictly monotonic UUID v7s: {} < {}", pair[0], pair[1]);
        }
        for id in group {
            assert_eq!(id.len(), 36);
            assert_eq!(id, &id.to_ascii_lowercase());
            let ts = vibevalley_kit::id::v7_timestamp_ms(id).expect("valid UUID v7 timestamp");
            assert!(ts >= before_ms && ts <= after_ms, "timestamp {ts} not in [{before_ms}, {after_ms}]");
        }
    }

    let c0 = conv_ids[0].clone();
    let expected_task_ids = task_ids.clone();
    let expected_sig_ids = sig_ids.clone();
    let expected_sub_ids = sub_ids.clone();

    store
        .read_async(move |r| {
            Box::pin(async move {
                // 2. Filtering: eq, ne, in, bool, range.
                let model_tasks = r
                    .query_tasks(
                        &QuerySpec::new()
                            .where_eq("conversation_id", c0.as_str())
                            .where_eq("is_model_task", true)
                            .order_by("id", SortDir::Asc),
                    )
                    .await?;
                assert!(!model_tasks.has_more);
                assert_eq!(model_tasks.next_cursor, None);
                assert_eq!(
                    model_tasks.items.iter().map(|t| t.id.as_str()).collect::<Vec<_>>(),
                    vec![expected_task_ids[0].as_str(), expected_task_ids[3].as_str()]
                );

                let in_statuses = r
                    .query_tasks(
                        &QuerySpec::new()
                            .where_in("status", vec!["pending".to_owned(), "sleeping".to_owned()])
                            .where_ne("owner_task_id", "owner-z")
                            .order_by("created_at_ms", SortDir::Asc),
                    )
                    .await?;
                assert_eq!(
                    in_statuses.items.iter().map(|t| t.id.as_str()).collect::<Vec<_>>(),
                    vec![expected_task_ids[0].as_str(), expected_task_ids[2].as_str(), expected_task_ids[4].as_str()]
                );

                // Empty IN list yields empty page on every backend.
                let empty_in = r.query_tasks(&QuerySpec::new().where_in("status", Vec::<String>::new())).await?;
                assert!(empty_in.items.is_empty());
                assert!(!empty_in.has_more);

                // 3. Multi-column cursor pagination with timestamp ties (created_at_ms DESC, id DESC).
                let mut collected_desc = Vec::new();
                let mut cursor: Option<String> = None;
                loop {
                    let mut spec = QuerySpec::new()
                        .where_eq("conversation_id", c0.as_str())
                        .order_by("created_at_ms", SortDir::Desc)
                        .limit(2);
                    if let Some(c) = cursor.take() {
                        spec = spec.cursor(c);
                    }
                    let page = r.query_tasks(&spec).await?;
                    collected_desc.extend(page.items.into_iter().map(|t| t.id));
                    if !page.has_more {
                        assert_eq!(page.next_cursor, None);
                        break;
                    }
                    cursor = page.next_cursor;
                    assert!(cursor.is_some());
                }
                assert_eq!(
                    collected_desc,
                    vec![
                        expected_task_ids[4].clone(),
                        expected_task_ids[3].clone(),
                        expected_task_ids[2].clone(),
                        expected_task_ids[1].clone(),
                        expected_task_ids[0].clone(),
                    ]
                );

                // 4. Single-column cursor pagination on id ASC (fast SQL keyset path).
                let mut collected_asc = Vec::new();
                let mut cursor: Option<String> = None;
                loop {
                    let mut spec = QuerySpec::new().order_by("id", SortDir::Asc).limit(2);
                    if let Some(c) = cursor.take() {
                        spec = spec.cursor(c);
                    }
                    let page = r.query_tasks(&spec).await?;
                    collected_asc.extend(page.items.into_iter().map(|t| t.id));
                    if !page.has_more {
                        assert_eq!(page.next_cursor, None);
                        break;
                    }
                    cursor = page.next_cursor;
                }
                assert_eq!(collected_asc, expected_task_ids);

                // 5. limit(0) and offset (with and without limit).
                let zero = r.query_tasks(&QuerySpec::new().limit(0)).await?;
                assert!(zero.items.is_empty());
                assert!(zero.has_more);
                assert_eq!(zero.next_cursor, None);

                let offset_only = r.query_tasks(&QuerySpec::new().order_by("id", SortDir::Asc).offset(3)).await?;
                assert_eq!(
                    offset_only.items.iter().map(|t| t.id.as_str()).collect::<Vec<_>>(),
                    vec![expected_task_ids[3].as_str(), expected_task_ids[4].as_str()]
                );

                // 6. Entries, documents, submissions, signals, and conversations queries.
                let entry_page = r
                    .query_entries(
                        &QuerySpec::new()
                            .where_eq("conversation_id", c0.as_str())
                            .where_eq("kind", "pi.user")
                            .order_by("seq", SortDir::Desc)
                            .limit(2),
                    )
                    .await?;
                assert_eq!(entry_page.items.iter().map(|e| e.seq).collect::<Vec<_>>(), vec![5, 3]);
                assert!(entry_page.has_more);
                let entry_page_2 = r
                    .query_entries(
                        &QuerySpec::new()
                            .where_eq("conversation_id", c0.as_str())
                            .where_eq("kind", "pi.user")
                            .order_by("seq", SortDir::Desc)
                            .limit(2)
                            .cursor(entry_page.next_cursor.expect("entry cursor")),
                    )
                    .await?;
                assert_eq!(entry_page_2.items.iter().map(|e| e.seq).collect::<Vec<_>>(), vec![1]);
                assert!(!entry_page_2.has_more);

                let docs = r
                    .query_documents(
                        &QuerySpec::new()
                            .where_eq("scope_kind", "conversation")
                            .where_gte("rev", 2_i64)
                            .order_by("rev", SortDir::Desc),
                    )
                    .await?;
                assert_eq!(docs.items.len(), 1);
                assert_eq!(docs.items[0].doc_kind, "alpha");
                assert_eq!(docs.items[0].rev, 2);

                let placed_subs = r
                    .query_submissions(&QuerySpec::new().where_eq("status", SubmissionStatus::Placed.as_str()))
                    .await?;
                assert_eq!(
                    placed_subs.items.iter().map(|s| s.id.as_str()).collect::<Vec<_>>(),
                    vec![expected_sub_ids[1].as_str()]
                );

                let pending_sigs = r
                    .query_signals(
                        &QuerySpec::new()
                            .where_eq("task_id", expected_task_ids[0].as_str())
                            .where_eq("consumed", false)
                            .order_by("insert_seq", SortDir::Asc)
                            .limit(1),
                    )
                    .await?;
                assert_eq!(
                    pending_sigs.items.iter().map(|s| s.id.as_str()).collect::<Vec<_>>(),
                    vec![expected_sig_ids[1].as_str()]
                );
                assert!(pending_sigs.has_more);
                let pending_sigs_2 = r
                    .query_signals(
                        &QuerySpec::new()
                            .where_eq("task_id", expected_task_ids[0].as_str())
                            .where_eq("consumed", false)
                            .order_by("insert_seq", SortDir::Asc)
                            .limit(1)
                            .cursor(pending_sigs.next_cursor.expect("signal cursor")),
                    )
                    .await?;
                assert_eq!(
                    pending_sigs_2.items.iter().map(|s| s.id.as_str()).collect::<Vec<_>>(),
                    vec![expected_sig_ids[2].as_str()]
                );
                assert!(!pending_sigs_2.has_more);

                let flash_convs = r
                    .query_conversations(&QuerySpec::new().where_eq("provider_affinity", "deepseek-flash").order_by("id", SortDir::Asc))
                    .await?;
                assert_eq!(flash_convs.items.len(), 3);

                // 7. Validation errors are identical across all backends.
                assert!(r.query_tasks(&QuerySpec::new().where_eq("nonexistent_col", "x")).await.is_err());
                assert!(r.query_tasks(&QuerySpec::new().order_by("id", SortDir::Asc).cursor("not-json")).await.is_err());
                assert!(
                    r.query_tasks(&QuerySpec::new().order_by("created_at_ms", SortDir::Asc).cursor("[\"only-one\"]"))
                        .await
                        .is_err()
                );
                Ok(())
            })
        })
        .await?;

    store.close().await
}

pub async fn run_reopen_conformance<F, Fut>(mut open: F) -> Result<()>
where
    F: FnMut() -> Fut,
    Fut: Future<Output = Result<Store>>,
{
    let store = open().await?;
    let sub_id = store
        .write_async(|tx| {
            Box::pin(async move {
                tx.create_conversation_async("root", "deepseek-flash").await?;
                for n in 1..=5 {
                    tx.append_entry_async("root", "pi.user", &json!({"n": n})).await?;
                }
                tx.fork_conversation_async("root", "branch", "", "", 3).await?;
                tx.append_entry_async("branch", "pi.user", &json!({"branch": true})).await?;
                tx.put_document_async("conversation", "root", "pi.agent", &json!({"model": "deepseek-flash"}))
                    .await?;
                tx.compact_async(
                    "root",
                    Compaction {
                        level: "hard",
                        base_head: 1,
                        from: 1,
                        cut: 3,
                        summary: "sum 1..3",
                        token_count: 50,
                    },
                )
                .await?;
                let (sub, _) = tx
                    .submit_async("root", "req-reopen", "prompt", &json!({"text": "hi"}), Some("parked-task"))
                    .await?;
                let mut t = Task::new("reopen", "park");
                t.id = "parked-task".into();
                t.conversation_id = "root".into();
                t.status = TaskStatus::Sleeping;
                t.wait_signal_name = "wake".into();
                tx.create_task_async(t).await?;
                Ok(sub.id)
            })
        })
        .await?;
    store.close().await?;
    drop(store);

    let reopened = open().await?;
    reopened
        .read_async(move |r| {
            Box::pin(async move {
                let root_vis = r.visible_entries_async("root").await?;
                assert_eq!(root_vis.iter().map(|e| e.seq).collect::<Vec<_>>(), [6, 4, 5]);
                let branch_vis = r.visible_entries_async("branch").await?;
                assert_eq!(branch_vis.len(), 4);
                assert_eq!(branch_vis[3].payload, json!({"branch": true}));
                assert_eq!(
                    r.document_async("conversation", "root", "pi.agent").await?.unwrap().state,
                    json!({"model": "deepseek-flash"})
                );
                assert_eq!(r.submission_async(&sub_id).await?.request_id, "req-reopen");
                Ok(())
            })
        })
        .await?;

    let sched = Scheduler::new(reopened.clone(), 1);
    sched.register("reopen", "park", |tc| async move {
        let sig = tc.signal.as_ref().expect("wake signal").payload.clone();
        Ok(Transition::Complete(sig))
    });
    sched.recover().await?;
    sched.send_signal("parked-task", "wake", Some("k1"), &json!({"ok": true})).await?;
    let done = sched.wait("parked-task", WAIT).await?;
    assert_eq!(done.result, json!({"ok": true}));
    sched.close().await;
    reopened.close().await?;
    Ok(())
}

async fn test_conversations_forks_compaction_and_reset(store: &Store) -> Result<()> {
    store
        .write_async(|tx| {
            Box::pin(async move {
                tx.create_conversation_async("root", "deepseek-flash").await?;
                assert!(tx.create_conversation_async("root", "deepseek-flash").await.is_err());
                for n in 1..=7 {
                    assert_eq!(tx.append_entry_async("root", "pi.user", &json!(n)).await?.seq, n);
                }
                let child = tx.fork_conversation_async("root", "child", "t-owner", "", 3).await?;
                assert_eq!(child.next_seq, 4);
                assert_eq!(child.provider_affinity, "deepseek-flash");
                tx.append_entry_async("child", "pi.user", &json!("branch")).await?;
                tx.fork_conversation_async("child", "zero", "", "", 0).await?;

                assert_eq!(
                    tx.conversations_by_owner_task_async("t-owner")
                        .await?
                        .into_iter()
                        .map(|c| c.id)
                        .collect::<Vec<_>>(),
                    vec!["child"]
                );

                assert!(
                    tx.compact_async(
                        "root",
                        Compaction {
                            level: "hard",
                            base_head: 1,
                            from: 1,
                            cut: 5,
                            summary: "summary",
                            token_count: 100,
                        }
                    )
                    .await?
                    .is_some()
                );
                assert!(
                    tx.compact_async(
                        "root",
                        Compaction {
                            level: "soft",
                            base_head: 1,
                            from: 1,
                            cut: 4,
                            summary: "stale",
                            token_count: 30,
                        }
                    )
                    .await?
                    .is_none()
                );
                assert_eq!(
                    tx.visible_entries_async("root").await?.into_iter().map(|e| e.seq).collect::<Vec<_>>(),
                    vec![8, 6, 7]
                );
                tx.reset_async("root", &Value::Null).await?;
                assert!(tx.visible_entries_async("root").await?.is_empty());
                Ok(())
            })
        })
        .await?;

    store
        .read_async(|r| {
            Box::pin(async move {
                let convs = r.conversations_async().await?;
                let mut ids: Vec<_> = convs.iter().map(|c| c.id.as_str()).collect();
                ids.sort();
                assert_eq!(ids, vec!["child", "root", "zero"]);
                assert!(convs.windows(2).all(|w| (w[0].created_at_ms, &w[0].id) <= (w[1].created_at_ms, &w[1].id)));
                assert!(r.visible_entries_async("zero").await?.is_empty());
                assert_eq!(
                    r.visible_entries_async("child").await?.into_iter().map(|e| e.payload).collect::<Vec<_>>(),
                    vec![json!(1), json!(2), json!(3), json!("branch")]
                );
                Ok(())
            })
        })
        .await?;
    store.close().await
}

async fn test_documents_revs_ordering_and_alert(store: &Store) -> Result<()> {
    let mut rx = store.subscribe_documents()?;
    store
        .write_async(|tx| {
            Box::pin(async move {
                let d1 = tx.put_document_async("conversation", "b-conv", "z-doc", &json!({"v": 1})).await?;
                assert_eq!(d1.rev, 1);
                let d2 = tx.put_document_async("conversation", "b-conv", "z-doc", &json!({"v": 2})).await?;
                assert_eq!(d2.rev, 2);
                tx.put_document_async("conversation", "a-conv", "z-doc", &json!({"v": 1})).await?;
                tx.put_document_async("conversation", "b-conv", "a-doc", &json!({"v": 1})).await?;
                tx.alert_async(Some("b-conv"), &json!({"kind": "budget_reached"})).await?;

                let by_kind = tx.documents_by_kind_async("conversation", "z-doc").await?;
                assert_eq!(by_kind.iter().map(|d| d.scope_id.as_str()).collect::<Vec<_>>(), ["a-conv", "b-conv"]);
                let by_scope = tx.documents_by_scope_async("conversation", "b-conv").await?;
                assert_eq!(by_scope.iter().map(|d| d.doc_kind.as_str()).collect::<Vec<_>>(), ["a-doc", "pi.inbox", "z-doc"]);

                tx.delete_document_async("conversation", "b-conv", "a-doc").await?;
                assert!(tx.document_async("conversation", "b-conv", "a-doc").await?.is_none());
                Ok(())
            })
        })
        .await?;

    let mut events = Vec::new();
    while let Ok(ev) = rx.try_recv() {
        events.push(ev);
    }
    assert!(events.iter().any(|e| e.retired && e.document.doc_kind == "a-doc"));
    store.close().await
}

async fn test_atomic_rollback_and_concurrency(store: &Store) -> Result<()> {
    let mut rx = store.subscribe_documents()?;
    store
        .write_async(|tx| Box::pin(async move { tx.create_conversation_async("atomic", "deepseek-flash").await }))
        .await?;

    let err_res = store
        .write_async(|tx| {
            Box::pin(async move {
                tx.put_document_async("conversation", "atomic", "pi.test", &json!({"rolledBack": true})).await?;
                tx.append_entry_async("atomic", "pi.user", &json!({"text": "should vanish"})).await?;
                let mut t = Task::new("ephemeral", "run");
                t.id = "rolled-back-task".into();
                tx.create_task_async(t).await?;
                Err::<(), _>(Error::Invalid("intentional abort".into()))
            })
        })
        .await;
    assert!(err_res.is_err());
    assert!(rx.try_recv().is_err());
    store
        .read_async(|r| {
            Box::pin(async move {
                assert!(r.document_async("conversation", "atomic", "pi.test").await?.is_none());
                assert!(r.entries_async("atomic", 1).await?.is_empty());
                assert!(r.task_async("rolled-back-task").await.is_err());
                Ok(())
            })
        })
        .await?;

    let panic_res = std::panic::AssertUnwindSafe(store.write_async::<(), _>(|tx| {
        Box::pin(async move {
            tx.put_document_async("conversation", "atomic", "pi.panic", &json!(1)).await?;
            panic!("simulated panic in tx");
        })
    }))
    .catch_unwind()
    .await;
    assert!(panic_res.is_err());
    assert!(rx.try_recv().is_err());
    assert!(
        store
            .read_async(|r| Box::pin(async move { r.document_async("conversation", "atomic", "pi.panic").await }))
            .await?
            .is_none()
    );

    // Concurrent writers: failing transactions must not publish events or advance rev.
    let barrier = Arc::new(Barrier::new(16));
    let committed_ok = Arc::new(AtomicUsize::new(0));
    let mut tasks = JoinSet::new();
    for i in 0..16usize {
        let s = store.clone();
        let b = barrier.clone();
        let ok_count = committed_ok.clone();
        tasks.spawn(async move {
            b.wait().await;
            let res = s
                .write_async(move |tx| {
                    Box::pin(async move {
                        tx.put_document_async("conversation", "concurrent", "pi.usage", &json!({"ok": i % 4 != 0}))
                            .await?;
                        if i % 4 == 0 {
                            return Err(Error::Invalid("reject".into()));
                        }
                        Ok(())
                    })
                })
                .await;
            if res.is_ok() {
                ok_count.fetch_add(1, Ordering::Relaxed);
            }
        });
    }
    while let Some(res) = tasks.join_next().await {
        res.expect("concurrent writer task panicked");
    }
    assert_eq!(committed_ok.load(Ordering::Relaxed), 12);
    let mut revs = Vec::new();
    while let Ok(e) = rx.try_recv() {
        assert_eq!(e.document.state, json!({"ok": true}));
        assert!(e.durable);
        revs.push(e.document.rev);
    }
    assert_eq!(revs, (1..=12).collect::<Vec<_>>());
    store.close().await
}

async fn test_submissions_and_settle_wakeup(store: &Store) -> Result<()> {
    store
        .write_async(|tx| Box::pin(async move { tx.create_conversation_async("sub-conv", "deepseek-flash").await }))
        .await?;
    let (sub, dup) = store
        .write_async(|tx| Box::pin(async move { tx.submit_async("sub-conv", "req-1", "prompt", &json!("first"), Some("parent-task")).await }))
        .await?;
    assert!(!dup);
    let (again, dup2) = store
        .write_async(|tx| Box::pin(async move { tx.submit_async("sub-conv", "req-1", "prompt", &json!("second"), Some("parent-task")).await }))
        .await?;
    assert!(dup2);
    assert_eq!(again.id, sub.id);
    assert_eq!(again.payload, json!("first"));

    let sub_id = sub.id.clone();
    store
        .write_async(move |tx| Box::pin(async move { tx.set_submission_status_async(&sub_id, SubmissionStatus::Placed).await }))
        .await?;
    let sub_id = sub.id.clone();
    assert_eq!(
        store
            .read_async(move |r| Box::pin(async move { r.submission_async(&sub_id).await }))
            .await?
            .status,
        SubmissionStatus::Placed
    );

    let sched = Scheduler::new(store.clone(), 1);
    let mut parent = Task::new("waiter", "wait");
    parent.id = "parent-task".into();
    parent.status = TaskStatus::Sleeping;
    parent.wait_signal_name = "pi.submission_settled".into();
    sched.register("waiter", "wait", |tc| async move {
        Ok(Transition::Complete(tc.signal.as_ref().expect("settlement signal").payload.clone()))
    });
    sched.start(parent).await?;
    assert_eq!(
        store.read_async(|r| Box::pin(async move { r.task_async("parent-task").await })).await?.status,
        TaskStatus::Sleeping
    );

    let sub_id = sub.id.clone();
    store
        .write_async(move |tx| {
            Box::pin(async move {
                tx.settle_async(&sub_id, SubmissionStatus::Done, &json!({"answer": 42})).await?;
                tx.settle_async(&sub_id, SubmissionStatus::Done, &json!({"answer": 99})).await?;
                Ok(())
            })
        })
        .await?;

    let done = sched.wait("parent-task", WAIT).await?;
    assert_eq!(done.result["status"], json!("done"));
    assert_eq!(done.result["result"], json!({"answer": 42}));
    assert_eq!(
        store
            .read_async(|r| Box::pin(async move { r.signals_async("parent-task", true).await }))
            .await?
            .len(),
        1
    );
    sched.close().await;
    store.close().await
}

async fn test_tasks_signals_and_scheduler(store: &Store) -> Result<()> {
    // Dedup & FIFO signal ordering
    let sched = Scheduler::new(store.clone(), 2);
    let t = Task::new("sig", "wait");
    let tid = t.id.clone();
    sched.register("sig", "wait", |tc| async move {
        Ok(Transition::Complete(tc.signal.as_ref().map_or(Value::Null, |s| s.payload.clone())))
    });
    let tid_write = tid.clone();
    store
        .write_async(move |tx| {
            Box::pin(async move {
                let mut dup1 = Task::new("kind", "phase");
                dup1.dedup_key = "same".into();
                let (first, was_dup1) = tx.create_task_async(dup1.clone()).await?;
                assert!(!was_dup1);
                let (second, was_dup2) = tx.create_task_async(dup1).await?;
                assert!(was_dup2);
                assert_eq!(first.id, second.id);

                // Empty dedup_key must NOT dedup
                let (a, dup_a) = tx.create_task_async(Task::new("kind", "phase")).await?;
                let (b, dup_b) = tx.create_task_async(Task::new("kind", "phase")).await?;
                assert!(!dup_a && !dup_b && a.id != b.id);

                tx.send_signal_async(&tid_write, "ev", Some("k1"), &json!(1)).await?;
                assert!(tx.send_signal_async(&tid_write, "ev", Some("k1"), &json!(99)).await?.1);
                tx.send_signal_async(&tid_write, "ev", Some("k2"), &json!(2)).await?;
                Ok(())
            })
        })
        .await?;

    let mut waiter = t;
    waiter.status = TaskStatus::Sleeping;
    waiter.wait_signal_name = "ev".into();
    sched.start(waiter).await?;
    assert_eq!(sched.wait(&tid, WAIT).await?.result, json!(1));
    let tid_read = tid.clone();
    assert_eq!(
        store
            .read_async(move |r| Box::pin(async move { r.signals_async(&tid_read, false).await }))
            .await?
            .len(),
        1
    );

    // Child wait modes: Any, AllSettled, FailFast
    for mode in [WaitMode::Any, WaitMode::AllSettled, WaitMode::FailFast] {
        let (sent, mut seen) = mpsc::unbounded_channel();
        let parent_kind = format!("fam-{mode:?}");
        sched.register(&parent_kind, "spawn", move |tc| {
            let sent = sent.clone();
            async move {
                let mut kids = Vec::new();
                for phase in ["fast", "park"] {
                    let mut child = Task::new("kid", phase);
                    child.dedup_key = phase.into();
                    let (t, _) = tc.spawn_child(child).await?;
                    kids.push(t.id);
                }
                sent.send(kids[1].clone()).unwrap();
                Ok(Transition::Wait {
                    phase: "join".into(),
                    checkpoint: None,
                    mode,
                    children: kids,
                })
            }
        });
        sched.register(&parent_kind, "join", |tc| async move {
            Ok(Transition::Complete(json!(
                tc.children.iter().filter(|c| c.status == TaskStatus::Terminal).count()
            )))
        });
        sched.register("kid", "fast", move |_| async move {
            if mode == WaitMode::FailFast {
                Ok(Transition::Fail("boom".into()))
            } else {
                Ok(Transition::Complete(Value::Null))
            }
        });
        sched.register("kid", "park", |_| async move {
            Ok(Transition::Sleep {
                phase: "done".into(),
                checkpoint: None,
                signal: Some("go".into()),
                until_ms: None,
            })
        });
        sched.register("kid", "done", |_| async move { Ok(Transition::Complete(Value::Null)) });

        let (p, _) = sched.start(Task::new(&parent_kind, "spawn")).await?;
        let parked_id = vibevalley_kit::task::timeout(WAIT, seen.recv())
            .await
            .expect("parked id timeout")
            .expect("parked id channel");
        if mode == WaitMode::AllSettled {
            sched.send_signal(&parked_id, "go", None, &Value::Null).await?;
        }
        let done = sched.wait(&p.id, WAIT).await?;
        assert_eq!(done.result, json!(if mode == WaitMode::AllSettled { 2 } else { 1 }));
    }

    // Abort tree children-first & circuit breaker on recover
    store
        .write_async(|tx| {
            Box::pin(async move {
                for (id, owner) in [("p", ""), ("c", "p"), ("g", "c")] {
                    let mut t = Task::new("breaker", "run");
                    t.id = id.into();
                    t.owner_task_id = owner.into();
                    t.restart_count = 4;
                    t.status = if owner.is_empty() { TaskStatus::Running } else { TaskStatus::Sleeping };
                    tx.create_task_async(t).await?;
                }
                Ok(())
            })
        })
        .await?;
    sched.register("breaker", "run", |_| async move { Ok(Transition::Complete(Value::Null)) });
    sched.recover().await?;
    let tripped = sched.wait("p", WAIT).await?;
    assert_eq!(tripped.terminal_reason, "restart_limit");
    store
        .read_async(|r| {
            Box::pin(async move {
                assert_eq!(r.task_async("g").await?.status, TaskStatus::Terminal);
                assert_eq!(r.task_async("g").await?.terminal_reason, "aborted");
                assert_eq!(r.task_async("c").await?.status, TaskStatus::Terminal);
                assert_eq!(r.task_async("c").await?.terminal_reason, "aborted");
                assert_eq!(r.task_async("p").await?.status, TaskStatus::Terminal);
                Ok(())
            })
        })
        .await?;

    sched.close().await;
    store.close().await
}

#[cfg(test)]
mod tests {
    use tempfile::tempdir;

    use super::*;
    use crate::durable::{JsonlOptions, new_id, new_prefixed_id};

    #[derive(Clone, Copy, Debug)]
    enum BackendKind {
        Memory,
        Jsonl,
        SeaOrm,
    }

    async fn open_backend(kind: BackendKind, root: &std::path::Path, idx: usize) -> Result<Store> {
        match kind {
            BackendKind::Memory => Ok(Store::memory()),
            BackendKind::Jsonl => Store::jsonl_with_options(
                &root.join(format!("jsonl-{idx}")),
                JsonlOptions {
                    fsync: false,
                    read_only: false,
                },
            ),
            BackendKind::SeaOrm => Store::sqlite_memory().await,
        }
    }

    #[tokio::test]
    async fn unified_contract_suite_all_three_backends() -> Result<()> {
        let tmp = tempdir().expect("tempdir");
        for kind in [BackendKind::Memory, BackendKind::Jsonl, BackendKind::SeaOrm] {
            let mut counter = 0usize;
            let root = tmp.path().to_path_buf();
            run_storage_conformance(|| {
                let idx = counter;
                counter += 1;
                let root = root.clone();
                async move { open_backend(kind, &root, idx).await }
            })
            .await?;
        }
        Ok(())
    }

    #[tokio::test]
    async fn unified_reopen_roundtrip_jsonl_and_sea_orm() -> Result<()> {
        let tmp = tempdir().expect("tempdir");
        let jsonl_dir = tmp.path().join("reopen-jsonl");
        run_reopen_conformance(|| {
            let dir = jsonl_dir.clone();
            async move {
                Store::jsonl_with_options(
                    &dir,
                    JsonlOptions {
                        fsync: false,
                        read_only: false,
                    },
                )
            }
        })
        .await?;

        let sqlite_path = tmp.path().join("reopen.sqlite");
        run_reopen_conformance(|| {
            let path = sqlite_path.clone();
            async move { Store::open(&path).await }
        })
        .await?;
        Ok(())
    }

    #[test]
    fn durable_id_generation_uses_kit_uuid_v7() {
        let before = vibevalley_kit::time::now_ms();
        let mut prev = new_id();
        for _ in 0..64 {
            let next = new_id();
            assert!(prev < next, "expected monotonic UUID v7: {prev} < {next}");
            prev = next;
        }
        let prefixed = new_prefixed_id("run");
        let after = vibevalley_kit::time::now_ms();

        assert!(prefixed.starts_with("run_"));
        let ts = vibevalley_kit::id::v7_timestamp_ms(&prefixed).expect("prefixed v7 timestamp");
        assert!(ts >= before && ts <= after);
    }
}
