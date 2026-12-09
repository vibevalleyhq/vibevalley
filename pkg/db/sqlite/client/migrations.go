package sqliteclientdb

import _ "embed"

// SchemaVersion is the SQLite PRAGMA user_version for client state.db.
const SchemaVersion int64 = 1

//go:embed migrations/0001_workspace_v1.up.sql
var WorkspaceV1DDL string
