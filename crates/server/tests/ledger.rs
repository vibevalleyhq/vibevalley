use crate::support::{execute_sql, inspect_db};
use vibevalley_protocol::Issue;
use vibevalley_server::db::DatabaseConfig;
use vibevalley_server::issue::IssueState;
use vibevalley_server::service::Service;

#[test]
fn regression_failed_batch_changes_neither_database_nor_core() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("server.db");
        let service = (Service::open_config(&DatabaseConfig::Sqlite { path: path.clone() })).await.unwrap();
        let mut db = inspect_db(&path);
        execute_sql(
            &mut db,
            "create trigger refuse_second before insert on issue when new.id = 'second' begin select raise(abort, 'refused'); end;",
        );
        let result = (service.seed_for_test(&[Issue::new("first", 1, "First", 1), Issue::new("second", 2, "Second", 1)], &[])).await;
        assert!(result.is_err());
        assert!(IssueState::snapshot(&path).await.unwrap().board.issues.is_empty());
        assert_eq!(
            (sqlx::query_scalar::<_, i64>("select count(*) from issue").fetch_one(&mut db)).await.unwrap(),
            0
        );
        service.close().await;
    });
}

#[test]
fn regression_invalid_stored_enum_fails_open_instead_of_losing_the_issue() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("server.db");
        let service = (Service::open_config(&DatabaseConfig::Sqlite { path: path.clone() })).await.unwrap();
        (service.seed_for_test(&[Issue::new("first", 1, "First", 1)], &[])).await.unwrap();
        let mut db = inspect_db(&path);
        execute_sql(&mut db, "update issue set priority = 'unknown'");
        assert!(IssueState::snapshot(&path).await.is_err());
        service.close().await;
    });
}
