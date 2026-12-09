CREATE INDEX IF NOT EXISTS connector_inbound_created_at ON connector_inbound (created_at);
CREATE INDEX IF NOT EXISTS connector_outbox_created_at ON connector_outbox (created_at);
CREATE INDEX IF NOT EXISTS media_input_expires_at ON media_input (expires_at);
CREATE INDEX IF NOT EXISTS media_input_phase ON media_input (phase);
CREATE INDEX IF NOT EXISTS media_input_pin_holder ON media_input_pin (holder);
CREATE INDEX IF NOT EXISTS issue_parent_closed_number ON issue (parent, closed_at, number);
CREATE INDEX IF NOT EXISTS issue_acceptance_note_id ON issue (acceptance_note_id);
CREATE INDEX IF NOT EXISTS session_inbox_channel_id ON session_inbox (channel_id);

CREATE TABLE IF NOT EXISTS domain_kv (
    namespace TEXT NOT NULL,
    key TEXT NOT NULL,
    value_json TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (namespace, key)
);
