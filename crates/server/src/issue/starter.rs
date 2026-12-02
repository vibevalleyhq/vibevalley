//! First-boot starter guide issues seeded once into a fresh database.
//!
//! Uses a dedicated `seq_counter` key (`starter_issues_seeded`) as an atomic,
//! migration-free once-only guard so starter cards are never duplicated on
//! restart, never resurrected after the user deletes or closes them, and never
//! injected into an existing database that already has issues.

use std::sync::LazyLock;

use serde::Deserialize;
use vibevalley_protocol::{AcceptancePreset, Deliverable, Issue, Landing, Locale, Priority};

use super::board::Board;
use super::store::Result;

const STARTER_SEED_KEY: &str = "starter_issues_seeded";

#[derive(Debug, Deserialize)]
struct StarterSpec {
    title: String,
    description: String,
    acceptance: Vec<String>,
    done: bool,
}

#[derive(Debug, Deserialize)]
struct StarterCatalog {
    zh: Vec<StarterSpec>,
    en: Vec<StarterSpec>,
}

static STARTERS: LazyLock<StarterCatalog> =
    LazyLock::new(|| serde_json::from_str(include_str!("../../assets/issue/starters.json")).expect("valid assets/issue/starters.json"));

fn starter_specs(locale: Locale) -> &'static [StarterSpec] {
    match locale {
        Locale::Zh => &STARTERS.zh,
        Locale::En => &STARTERS.en,
    }
}

impl Board {
    /// Seeds the 3 starter guide issues once on a brand-new database.
    ///
    /// Returns `Ok(true)` if the starter issues were created during this call,
    /// or `Ok(false)` if seeding had already run or the database already
    /// contained issues.
    pub async fn seed_starter_issues_if_fresh_async(&self, locale: Locale) -> Result<bool> {
        let _work = self.work.lock().await;
        let claim = self.state.next_async(STARTER_SEED_KEY, 0).await?;
        if claim > 1 {
            return Ok(false);
        }
        if !self.state.raw_issues_async().await?.is_empty() {
            return Ok(false);
        }

        let base_at = self.ctx.now();
        let specs = starter_specs(locale);
        let mut issues = Vec::with_capacity(specs.len());
        for (idx, spec) in specs.iter().enumerate() {
            let number = self.state.next_async("issue", 0).await?;
            let id = format!("i{number}");
            let at = base_at + idx as i64;
            let notes = self
                .create_issue_notes(&spec.title, &spec.description, AcceptancePreset::General, &spec.acceptance, None, at)
                .await?;
            let mut issue = Issue::new(id, number, spec.title.as_str(), at);
            notes.bind(&mut issue);
            issue.description = spec.description.clone();
            issue.priority = Priority::Medium;
            issue.repo = None;
            issue.assignments = vec![];
            if spec.done {
                issue.deliver = Deliverable::Answer;
                issue.delivered = Some(Landing::None);
                issue.closed_at = Some(at);
            } else {
                issue.deliver = Deliverable::Change;
            }
            issues.push(issue);
        }
        self.state.put_issues_async(&issues).await?;
        Ok(true)
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::time::Duration;

    use vibevalley_oar::Registry;
    use vibevalley_protocol::{IssueStatus, Locale};

    use crate::context::{Context, Http, LiveState, Outbox, StateFeed, TaskGroup};
    use crate::issue::{Board, BoardConfig, NewIssue};
    use crate::service::Service;

    async fn open_test_board() -> (tempfile::TempDir, Arc<Context>, Arc<Board>) {
        let dir = tempfile::tempdir().unwrap();
        let service = Service::open(dir.path()).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()));
        let http: Arc<dyn crate::context::Fetch> = Arc::new(Http);
        let ctx = Arc::new(Context::new(
            service,
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            vibevalley_kit::core::time::system_clock(),
            http.clone(),
            http,
        ));
        let board = Board::open_standalone_async(ctx.clone(), Arc::new(Registry::new()), BoardConfig::under(dir.path()))
            .await
            .unwrap();
        (dir, ctx, board)
    }

    #[tokio::test]
    async fn fresh_db_seeds_three_starter_issues_in_zh_and_en() {
        for (locale, first_title, third_title) in [
            (
                Locale::Zh,
                "快速上手：挂仓库、建任务、派给编码角色",
                "通过 MCP 让本机 Coding Agent 直接读取任务与附件",
            ),
            (
                Locale::En,
                "Quick start: add a repo, create an issue, assign an agent",
                "Read issues and attachments from local coding agents via MCP",
            ),
        ] {
            let (_dir, ctx, board) = open_test_board().await;
            assert!(board.seed_starter_issues_if_fresh_async(locale).await.unwrap());

            // `refresh_queue_async` must never try to dispatch or mutate the starter cards.
            board.refresh_queue_async().await.unwrap();

            let issues = board.issues_async().await.unwrap();
            assert_eq!(issues.len(), 3);
            assert_eq!(issues[0].number, 1);
            assert_eq!(issues[1].number, 2);
            assert_eq!(issues[2].number, 3);
            assert_eq!(issues[0].title, first_title);
            assert_eq!(issues[2].title, third_title);
            assert_eq!(issues[0].status, IssueStatus::Backlog);
            assert_eq!(issues[1].status, IssueStatus::Backlog);
            assert_eq!(issues[2].status, IssueStatus::Done);
            assert!(issues.iter().all(|i| i.repo.is_none() && i.assignments.is_empty() && !i.description.is_empty()));
            assert_eq!(issues[0].acceptance.map(|p| p.total), Some(3));

            // Next user-created issue receives #4 without colliding with seeded cards.
            let next = board
                .create_async(NewIssue {
                    title: "User issue".into(),
                    ..Default::default()
                })
                .await
                .unwrap();
            assert_eq!(next.number, 4);

            board.close_async().await;
            let _ = ctx.shutdown(Duration::from_secs(1)).await;
        }
    }

    #[tokio::test]
    async fn seeding_is_idempotent_and_deleted_starters_do_not_resurrect() {
        let (_dir, ctx, board) = open_test_board().await;
        assert!(board.seed_starter_issues_if_fresh_async(Locale::Zh).await.unwrap());
        assert!(!board.seed_starter_issues_if_fresh_async(Locale::Zh).await.unwrap());
        assert_eq!(board.issues_async().await.unwrap().len(), 3);

        // User deletes all 3 starter cards; restarting/re-seeding must NOT recreate them.
        for issue in board.issues_async().await.unwrap() {
            board.remove_async(&issue.id).await.unwrap();
        }
        assert!(board.issues_async().await.unwrap().is_empty());

        assert!(!board.seed_starter_issues_if_fresh_async(Locale::Zh).await.unwrap());
        assert!(board.issues_async().await.unwrap().is_empty());

        board.close_async().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }

    #[tokio::test]
    async fn existing_database_with_issues_skips_starter_seeding() {
        let (_dir, ctx, board) = open_test_board().await;
        let existing = board
            .create_async(NewIssue {
                title: "Pre-existing ticket".into(),
                ..Default::default()
            })
            .await
            .unwrap();

        assert!(!board.seed_starter_issues_if_fresh_async(Locale::En).await.unwrap());
        let issues = board.issues_async().await.unwrap();
        assert_eq!(issues.len(), 1);
        assert_eq!(issues[0].id, existing.id);

        // Even if the user later removes that ticket, starters still stay absent.
        board.remove_async(&existing.id).await.unwrap();
        assert!(!board.seed_starter_issues_if_fresh_async(Locale::En).await.unwrap());
        assert!(board.issues_async().await.unwrap().is_empty());

        board.close_async().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }
}
