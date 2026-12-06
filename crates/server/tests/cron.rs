//! `cron.*` and the ticker over the whole server (VibeValley
//! `cron.test.ts`, the parts that are not `vibevalley-cron`'s rules).

use std::sync::Arc;
use std::time::Duration;

use serde_json::json;
use v_core::core::time::{Clock, ManualClock, SharedClock};
use v_core::testing::async_test;
use vibevalley_protocol::{BizCode, Caller};
use vibevalley_server::{App, Config};

async fn server(dir: &std::path::Path, clock: SharedClock) -> App {
    let mut registry = v_oar::Registry::new();
    registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
    vibevalley_server::app::create_app_with_overrides(
        Config::for_test(dir),
        vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)).with_clock(clock),
    )
    .await
    .unwrap()
}

#[test]
fn crons_are_kept_refused_and_run_when_due() {
    async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let dir = tempfile::tempdir().unwrap();
        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let app = server(dir.path(), clock.clone()).await;
        let crons = app.test_internals().cron;
        let router = app.router();
        let mut helper = app.test_internals().agent.profile.store.install_template("reviewer").await.unwrap();
        helper.runtime = "scripted".into();
        helper.name = "lab".into();
        let helper = app.test_internals().agent.profile.store.save(helper).await.unwrap();
        router.call_as(Caller::User, "repo.create", json!({ "name": "farm" })).await.data.unwrap();

        let past = router
            .call_as(
                Caller::User,
                "cron.create",
                json!({ "name": "x", "text": "y", "when": { "kind": "once", "at": 1 } }),
            )
            .await;
        assert_eq!(past.biz_code, BizCode::CronRefused.code());
        let nobody = router
            .call_as(
                Caller::User,
                "cron.create",
                json!({ "name": "x", "text": "y", "agent": "ghost", "when": { "kind": "daily", "time": "09:00" } }),
            )
            .await;
        assert_eq!(nobody.biz_code, BizCode::CronRefused.code());
        let no_repo = router
            .call_as(
                Caller::User,
                "cron.create",
                json!({ "name": "x", "text": "y", "agent": "lab", "when": { "kind": "daily", "time": "09:00" } }),
            )
            .await;
        assert_eq!(no_repo.biz_code, BizCode::CronRefused.code(), "{}", no_repo.message);

        let daily = router
            .call_as(
                Caller::User,
                "cron.create",
                json!({ "name": "早报", "text": "写早报", "when": { "kind": "daily", "time": "09:00" }, "tz": "Asia/Shanghai" }),
            )
            .await;
        let daily = daily.data.unwrap_or_else(|| panic!("{}", daily.message));
        let general = app.test_internals().channel.default_channel();
        assert_eq!(
            (daily["enabled"].as_bool(), daily["pending"].as_bool(), daily["channel"].as_str()),
            (Some(true), Some(false), Some(general.as_str()))
        );
        let nowhere = router
            .call_as(
                Caller::User,
                "cron.create",
                json!({ "name": "x", "text": "y", "channel": "#nowhere", "when": { "kind": "daily", "time": "09:00" } }),
            )
            .await;
        assert_eq!(nowhere.biz_code, BizCode::ChannelNotFound.code(), "{}", nowhere.message);
        let id = daily["id"].as_str().unwrap().to_string();
        router
            .call_as(Caller::User, "cron.update", json!({ "id": id, "enabled": false }))
            .await
            .data
            .unwrap_or_default();
        assert!(!crons.list().await.unwrap()[0].enabled);
        let preview = router.call_as(Caller::User, "cron.previewDelete", json!({ "id": id })).await.data.unwrap();
        assert!(preview["does"][0].as_str().unwrap().contains("早报"));
        assert_eq!(
            router.call_as(Caller::User, "cron.delete", json!({ "id": "nope" })).await.biz_code,
            BizCode::CronNotFound.code()
        );

        let at = clock.now_ms() + 60_000;
        let once = router
            .call_as(
                Caller::User,
                "cron.create",
                json!({ "name": "say hi", "text": "say hi in notes", "agent": "lab", "repo": "farm", "when": { "kind": "once", "at": at } }),
            )
            .await;
        let once = once.data.unwrap_or_else(|| panic!("{}", once.message));
        assert_eq!(once["agent"], helper.id.as_str());
        app.test_internals().orchestration.cron.tick().await;
        assert_eq!(
            app.test_internals()
                .orchestration
                .issue
                .enrich_issues(crate::support::board_issues(app.test_internals().board))
                .await
                .iter()
                .filter(|i| i.cron.is_some())
                .count(),
            0
        );
        clock.advance(Duration::from_secs(60));
        app.test_internals().orchestration.cron.tick().await;
        let made = app
            .test_internals()
            .orchestration
            .issue
            .enrich_issues(crate::support::board_issues(app.test_internals().board))
            .await
            .into_iter()
            .find(|i| i.cron.as_deref() == once["id"].as_str())
            .unwrap();
        assert_eq!(made.title, "say hi");
        assert!(made.was_sent() || made.status == vibevalley_protocol::IssueStatus::Todo, "{:?}", made.status);
        let after = crons.list().await.unwrap().into_iter().find(|c| c.id == once["id"].as_str().unwrap()).unwrap();
        assert!(!after.enabled && after.last_run == Some(at));
        // Run once: the next tick makes nothing new.
        clock.advance(Duration::from_secs(60));
        app.test_internals().orchestration.cron.tick().await;
        assert_eq!(
            app.test_internals()
                .orchestration
                .issue
                .enrich_issues(crate::support::board_issues(app.test_internals().board))
                .await
                .iter()
                .filter(|i| i.cron.is_some())
                .count(),
            1
        );
        assert!(!dir.path().join("crons.json").exists(), "crons must live in server.db, not crons.json");

        // Updating the issue preserves cron.issue_id (PutIssue ON CONFLICT DO UPDATE, not INSERT OR REPLACE).
        app.test_internals()
            .board
            .edit(
                &made.id,
                &vibevalley_protocol::IssueUpdate {
                    title: Some("say hi updated".into()),
                    ..Default::default()
                },
            )
            .await
            .unwrap();
        assert_eq!(crons.issue_of(once["id"].as_str().unwrap()).await.as_deref(), Some(made.id.as_str()));

        router.call_as(Caller::User, "cron.delete", json!({ "id": id })).await.data.unwrap_or_default();
        app.close().await;
        drop(app);

        // Kept through a restart, including Issue.cron projected from cron.issue_id.
        let again = server(dir.path(), clock).await;
        let reloaded_crons = again.test_internals().cron.list().await.unwrap();
        assert_eq!(reloaded_crons.len(), 1);
        assert_eq!(reloaded_crons[0].name, "say hi");
        let reloaded = again
            .test_internals()
            .orchestration
            .issue
            .enrich_issue(crate::support::board_issue(again.test_internals().board, &made.id).unwrap())
            .await;
        assert_eq!(reloaded.cron.as_deref(), once["id"].as_str());
        // Deleting the cron clears Issue.cron on the linked issue.
        again.test_internals().cron.remove(once["id"].as_str().unwrap()).await.unwrap();
        let after_del = again
            .test_internals()
            .orchestration
            .issue
            .enrich_issue(crate::support::board_issue(again.test_internals().board, &made.id).unwrap())
            .await;
        assert_eq!(after_del.cron, None);
        again.close().await;
    });
}
