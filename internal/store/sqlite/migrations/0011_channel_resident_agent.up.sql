-- Companion table persisting a channel's bound resident agent profile ID and persistent session ID
-- without altering the frozen baseline `channel` column layout.
CREATE TABLE IF NOT EXISTS channel_agent_binding (
    channel_id TEXT NOT NULL PRIMARY KEY REFERENCES channel (id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL,
    resident_session_id TEXT,
    updated_at INTEGER NOT NULL
);
