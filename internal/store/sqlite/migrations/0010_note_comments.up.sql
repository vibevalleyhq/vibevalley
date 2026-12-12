-- Multi-person inline text comments and threaded replies anchored to note blocks and CRDT cursors.
CREATE TABLE IF NOT EXISTS note_comment (
    id TEXT NOT NULL PRIMARY KEY,
    note_id TEXT NOT NULL,
    parent_id TEXT,
    block_id TEXT NOT NULL,
    quote TEXT NOT NULL DEFAULT '',
    cursor_start TEXT,
    cursor_end TEXT,
    start_offset INTEGER NOT NULL DEFAULT 0,
    end_offset INTEGER NOT NULL DEFAULT 0,
    author_id TEXT NOT NULL,
    author_name TEXT NOT NULL,
    author_kind TEXT NOT NULL DEFAULT 'user' CHECK (author_kind IN ('user', 'agent')),
    body TEXT NOT NULL,
    mentions_json TEXT NOT NULL DEFAULT '[]',
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    resolved_at INTEGER,
    resolved_by TEXT,
    FOREIGN KEY (note_id) REFERENCES note (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS note_comment_by_note ON note_comment (note_id, created_at, id);
