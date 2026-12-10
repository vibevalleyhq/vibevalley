package durable

import (
	"context"
	"database/sql"
	"fmt"

	"vibevalley.dev/vibevalley/pkg/db"
)

// MigrationVersion is the exact version identifier of the initial durable schema migration.
const MigrationVersion = "m20261124_000001_create_durable_tables"

// MigrationHistoryTable preserves the legacy SeaORM migration history table name
// so existing databases upgrade seamlessly.
const MigrationHistoryTable = "seaql_migrations"

// DurableTablesDDL is the exact verbatim SQLite DDL for all 6 durable SQL tables and their indexes
// (ported 1:1 from v/agent/src/durable/migration/m20261124_000001_create_durable_tables.rs).
const DurableTablesDDL = `
CREATE TABLE IF NOT EXISTS "durable_conversation" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "owner_task_id" TEXT NOT NULL DEFAULT '',
    "parent_id" TEXT NOT NULL DEFAULT '',
    "fork_entry_seq" BIGINT NOT NULL DEFAULT 0,
    "head_seq" BIGINT NOT NULL DEFAULT 1,
    "next_seq" BIGINT NOT NULL DEFAULT 1,
    "provider_affinity" TEXT NOT NULL DEFAULT '',
    "metadata_json" TEXT NOT NULL DEFAULT '{}',
    "created_at_ms" BIGINT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS "durable_conversation_owner_idx"
    ON "durable_conversation" ("owner_task_id");

CREATE TABLE IF NOT EXISTS "durable_entry" (
    "conversation_id" TEXT NOT NULL,
    "seq" BIGINT NOT NULL,
    "kind" TEXT NOT NULL,
    "payload_json" TEXT NOT NULL,
    "created_at_ms" BIGINT NOT NULL,
    PRIMARY KEY ("conversation_id", "seq")
);

CREATE TABLE IF NOT EXISTS "durable_document" (
    "scope_kind" TEXT NOT NULL,
    "scope_id" TEXT NOT NULL,
    "doc_kind" TEXT NOT NULL,
    "rev" BIGINT NOT NULL,
    "state_json" TEXT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL,
    PRIMARY KEY ("scope_kind", "scope_id", "doc_kind")
);

CREATE TABLE IF NOT EXISTS "durable_submission" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "conversation_id" TEXT NOT NULL,
    "request_id" TEXT NOT NULL,
    "kind" TEXT NOT NULL,
    "status" TEXT NOT NULL,
    "payload_json" TEXT NOT NULL,
    "notify_task_id" TEXT NOT NULL DEFAULT '',
    "result_json" TEXT NOT NULL DEFAULT '{}',
    "created_at_ms" BIGINT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "durable_submission_conv_req_uidx"
    ON "durable_submission" ("conversation_id", "request_id");

CREATE TABLE IF NOT EXISTS "durable_task" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "conversation_id" TEXT NOT NULL DEFAULT '',
    "owner_task_id" TEXT NOT NULL DEFAULT '',
    "dedup_key" TEXT NOT NULL DEFAULT '',
    "kind" TEXT NOT NULL,
    "is_model_task" BOOLEAN NOT NULL DEFAULT FALSE,
    "status" TEXT NOT NULL,
    "terminal_reason" TEXT NOT NULL DEFAULT '',
    "restart_count" INTEGER NOT NULL DEFAULT 0,
    "restart_limit" INTEGER NOT NULL DEFAULT 5,
    "phase_name" TEXT NOT NULL DEFAULT '',
    "checkpoint_json" TEXT NOT NULL DEFAULT '{}',
    "wake_until_ms" BIGINT NOT NULL DEFAULT 0,
    "wait_mode" TEXT NOT NULL DEFAULT '',
    "wait_task_ids_json" TEXT NOT NULL DEFAULT '[]',
    "wait_signal_name" TEXT NOT NULL DEFAULT '',
    "memo_json" TEXT NOT NULL DEFAULT '{}',
    "result_json" TEXT NOT NULL DEFAULT '{}',
    "error_text" TEXT NOT NULL DEFAULT '',
    "created_at_ms" BIGINT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "durable_task_owner_dedup"
    ON "durable_task" ("owner_task_id", "dedup_key")
    WHERE "dedup_key" <> '';

CREATE INDEX IF NOT EXISTS "durable_task_owner_idx"
    ON "durable_task" ("owner_task_id");

CREATE INDEX IF NOT EXISTS "durable_task_status_idx"
    ON "durable_task" ("status");

CREATE INDEX IF NOT EXISTS "durable_task_conv_idx"
    ON "durable_task" ("conversation_id");

CREATE TABLE IF NOT EXISTS "durable_signal" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "insert_seq" BIGINT NOT NULL,
    "task_id" TEXT NOT NULL,
    "signal_name" TEXT NOT NULL,
    "signal_key" TEXT NOT NULL DEFAULT '',
    "payload_json" TEXT NOT NULL DEFAULT '{}',
    "consumed" BOOLEAN NOT NULL DEFAULT FALSE,
    "consumed_at_ms" BIGINT NOT NULL DEFAULT 0,
    "created_at_ms" BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "durable_signal_task_key"
    ON "durable_signal" ("task_id", "signal_name", "signal_key")
    WHERE "signal_key" <> '';

CREATE INDEX IF NOT EXISTS "durable_signal_task_pending_idx"
    ON "durable_signal" ("task_id", "signal_name", "consumed");

CREATE UNIQUE INDEX IF NOT EXISTS "durable_signal_order"
    ON "durable_signal" ("insert_seq");
`

const postgresDurableTablesDDL = `CREATE TABLE IF NOT EXISTS "durable_conversation" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "owner_task_id" TEXT NOT NULL DEFAULT '',
    "parent_id" TEXT NOT NULL DEFAULT '',
    "fork_entry_seq" BIGINT NOT NULL DEFAULT 0,
    "head_seq" BIGINT NOT NULL DEFAULT 1,
    "next_seq" BIGINT NOT NULL DEFAULT 1,
    "provider_affinity" TEXT NOT NULL DEFAULT '',
    "metadata_json" TEXT NOT NULL DEFAULT '{}',
    "created_at_ms" BIGINT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS "durable_conversation_owner_idx"
    ON "durable_conversation" ("owner_task_id");

CREATE TABLE IF NOT EXISTS "durable_entry" (
    "conversation_id" TEXT NOT NULL,
    "seq" BIGINT NOT NULL,
    "kind" TEXT NOT NULL,
    "payload_json" TEXT NOT NULL,
    "created_at_ms" BIGINT NOT NULL,
    PRIMARY KEY ("conversation_id", "seq")
);

CREATE TABLE IF NOT EXISTS "durable_document" (
    "scope_kind" TEXT NOT NULL,
    "scope_id" TEXT NOT NULL,
    "doc_kind" TEXT NOT NULL,
    "rev" BIGINT NOT NULL,
    "state_json" TEXT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL,
    PRIMARY KEY ("scope_kind", "scope_id", "doc_kind")
);

CREATE TABLE IF NOT EXISTS "durable_submission" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "conversation_id" TEXT NOT NULL,
    "request_id" TEXT NOT NULL,
    "kind" TEXT NOT NULL,
    "status" TEXT NOT NULL,
    "payload_json" TEXT NOT NULL,
    "notify_task_id" TEXT NOT NULL DEFAULT '',
    "result_json" TEXT NOT NULL DEFAULT '{}',
    "created_at_ms" BIGINT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "durable_submission_conv_req_uidx"
    ON "durable_submission" ("conversation_id", "request_id");

CREATE TABLE IF NOT EXISTS "durable_task" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "conversation_id" TEXT NOT NULL DEFAULT '',
    "owner_task_id" TEXT NOT NULL DEFAULT '',
    "dedup_key" TEXT NOT NULL DEFAULT '',
    "kind" TEXT NOT NULL,
    "is_model_task" BOOLEAN NOT NULL DEFAULT FALSE,
    "status" TEXT NOT NULL,
    "terminal_reason" TEXT NOT NULL DEFAULT '',
    "restart_count" INTEGER NOT NULL DEFAULT 0,
    "restart_limit" INTEGER NOT NULL DEFAULT 5,
    "phase_name" TEXT NOT NULL DEFAULT '',
    "checkpoint_json" TEXT NOT NULL DEFAULT '{}',
    "wake_until_ms" BIGINT NOT NULL DEFAULT 0,
    "wait_mode" TEXT NOT NULL DEFAULT '',
    "wait_task_ids_json" TEXT NOT NULL DEFAULT '[]',
    "wait_signal_name" TEXT NOT NULL DEFAULT '',
    "memo_json" TEXT NOT NULL DEFAULT '{}',
    "result_json" TEXT NOT NULL DEFAULT '{}',
    "error_text" TEXT NOT NULL DEFAULT '',
    "created_at_ms" BIGINT NOT NULL,
    "updated_at_ms" BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "durable_task_owner_dedup"
    ON "durable_task" ("owner_task_id", "dedup_key")
    WHERE "dedup_key" <> '';

CREATE INDEX IF NOT EXISTS "durable_task_owner_idx"
    ON "durable_task" ("owner_task_id");

CREATE INDEX IF NOT EXISTS "durable_task_status_idx"
    ON "durable_task" ("status");

CREATE INDEX IF NOT EXISTS "durable_task_conv_idx"
    ON "durable_task" ("conversation_id");

CREATE TABLE IF NOT EXISTS "durable_signal" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "insert_seq" BIGINT NOT NULL,
    "task_id" TEXT NOT NULL,
    "signal_name" TEXT NOT NULL,
    "signal_key" TEXT NOT NULL DEFAULT '',
    "payload_json" TEXT NOT NULL DEFAULT '{}',
    "consumed" BOOLEAN NOT NULL DEFAULT FALSE,
    "consumed_at_ms" BIGINT NOT NULL DEFAULT 0,
    "created_at_ms" BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "durable_signal_task_key"
    ON "durable_signal" ("task_id", "signal_name", "signal_key")
    WHERE "signal_key" <> '';

CREATE INDEX IF NOT EXISTS "durable_signal_task_pending_idx"
    ON "durable_signal" ("task_id", "signal_name", "consumed");

CREATE UNIQUE INDEX IF NOT EXISTS "durable_signal_order"
    ON "durable_signal" ("insert_seq");
`

// TableDef describes a durable SQL table and its ordered column list.
type TableDef struct {
	Name    string
	Columns []string
}

// Expected converts TableDef into a kit/db.ExpectedTable for schema drift checks.
func (t TableDef) Expected() db.ExpectedTable {
	return db.ExpectedTable{Name: t.Name, Columns: t.Columns}
}

// Table definitions matching the exact 6 durable tables and their ordered column lists.
var (
	ConversationTableDef = TableDef{
		Name: "durable_conversation",
		Columns: []string{
			"id",
			"owner_task_id",
			"parent_id",
			"fork_entry_seq",
			"head_seq",
			"next_seq",
			"provider_affinity",
			"metadata_json",
			"created_at_ms",
			"updated_at_ms",
		},
	}
	EntryTableDef = TableDef{
		Name: "durable_entry",
		Columns: []string{
			"conversation_id",
			"seq",
			"kind",
			"payload_json",
			"created_at_ms",
		},
	}
	DocumentTableDef = TableDef{
		Name: "durable_document",
		Columns: []string{
			"scope_kind",
			"scope_id",
			"doc_kind",
			"rev",
			"state_json",
			"updated_at_ms",
		},
	}
	SubmissionTableDef = TableDef{
		Name: "durable_submission",
		Columns: []string{
			"id",
			"conversation_id",
			"request_id",
			"kind",
			"status",
			"payload_json",
			"notify_task_id",
			"result_json",
			"created_at_ms",
			"updated_at_ms",
		},
	}
	TaskTableDef = TableDef{
		Name: "durable_task",
		Columns: []string{
			"id",
			"conversation_id",
			"owner_task_id",
			"dedup_key",
			"kind",
			"is_model_task",
			"status",
			"terminal_reason",
			"restart_count",
			"restart_limit",
			"phase_name",
			"checkpoint_json",
			"wake_until_ms",
			"wait_mode",
			"wait_task_ids_json",
			"wait_signal_name",
			"memo_json",
			"result_json",
			"error_text",
			"created_at_ms",
			"updated_at_ms",
		},
	}
	SignalTableDef = TableDef{
		Name: "durable_signal",
		Columns: []string{
			"id",
			"insert_seq",
			"task_id",
			"signal_name",
			"signal_key",
			"payload_json",
			"consumed",
			"consumed_at_ms",
			"created_at_ms",
		},
	}
)

// Migrations returns the ordered list of durable schema migrations.
func Migrations() []db.Migration {
	return []db.Migration{
		db.DialectMigration(MigrationVersion, DurableTablesDDL, postgresDurableTablesDDL),
	}
}

// MigratePool applies all pending durable migrations to pool using MigrationHistoryTable.
func MigratePool(ctx context.Context, pool *db.SqlPool) error {
	if pool == nil {
		return NewError(ErrInvalid, "sql pool is nil")
	}
	nowSec := NowMS() / 1000
	if _, err := db.RunMigrations(ctx, pool, MigrationHistoryTable, Migrations(), nowSec); err != nil {
		return WrapError(ErrSQL, "apply durable migrations", err)
	}
	return nil
}

// HasPendingMigrations reports whether at least one durable migration has not been recorded yet.
func HasPendingMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	if pool == nil {
		return false, NewError(ErrInvalid, "sql pool is nil")
	}
	pending, err := db.HasPendingMigrations(ctx, pool, MigrationHistoryTable, Migrations())
	if err != nil {
		return false, WrapError(ErrSQL, "check pending durable migrations", err)
	}
	return pending, nil
}

// MigrateDB applies durable migrations directly to a raw *sql.DB (SQLite dialect).
func MigrateDB(ctx context.Context, sqlDB *sql.DB) error {
	if sqlDB == nil {
		return NewError(ErrInvalid, "sql.DB is nil")
	}
	createHistory := fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS "%s" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" BIGINT NOT NULL)`,
		MigrationHistoryTable,
	)
	if _, err := sqlDB.ExecContext(ctx, createHistory); err != nil {
		return WrapError(ErrSQL, "create migration history table", err)
	}
	var existing string
	err := sqlDB.QueryRowContext(
		ctx,
		fmt.Sprintf(`SELECT "version" FROM "%s" WHERE "version" = ?`, MigrationHistoryTable),
		MigrationVersion,
	).Scan(&existing)
	if err == nil {
		return nil
	}
	if err != sql.ErrNoRows {
		return WrapError(ErrSQL, "check migration history", err)
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return WrapError(ErrSQL, "begin durable migration tx", err)
	}
	if _, err := tx.ExecContext(ctx, DurableTablesDDL); err != nil {
		_ = tx.Rollback()
		return WrapError(ErrSQL, "execute durable DDL", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		fmt.Sprintf(`INSERT INTO "%s" ("version", "applied_at") VALUES (?, ?)`, MigrationHistoryTable),
		MigrationVersion,
		NowMS()/1000,
	); err != nil {
		_ = tx.Rollback()
		return WrapError(ErrSQL, "record durable migration version", err)
	}
	if err := tx.Commit(); err != nil {
		return WrapError(ErrSQL, "commit durable migration", err)
	}
	return nil
}
