-- Channel queries (SQLite)

-- Channels, threads, direct messages

-- name: ChannelCreate :exec
INSERT INTO channel (
    id, "type", is_default, root_id, root_number, last_number, reply_count, created_at,
    name, description, repo, parent_id, revision, category, position, archived_at, notify
) VALUES (
    ?, 'channel', ?, NULL, NULL, NULL, 0, ?,
    ?, ?, ?, NULL, 0, NULL, NULL, NULL, 'all'
);

-- name: ChannelDefaultID :one
SELECT id
FROM channel
WHERE is_default = TRUE
LIMIT 1;

-- name: ChannelCreateDirect :exec
INSERT INTO channel (
    id, "type", is_default, root_id, root_number, last_number, reply_count, created_at,
    name, description, repo, parent_id, revision, category, position, archived_at, notify
) VALUES (
    ?, 'direct', FALSE, NULL, NULL, NULL, 0, ?,
    NULL, NULL, NULL, NULL, 0, NULL, NULL, NULL, 'all'
)
ON CONFLICT (id) DO NOTHING;

-- name: ChannelClearDefault :exec
UPDATE channel
SET is_default = FALSE
WHERE is_default = TRUE;

-- name: ChannelMakeDefault :exec
UPDATE channel
SET is_default = TRUE
WHERE id = ? AND "type" = 'channel';

-- name: ChannelUpdateMeta :exec
UPDATE channel
SET description = ?, repo = ?
WHERE id = ? AND "type" <> 'thread';

-- name: ChannelUpsertAgentBinding :exec
INSERT INTO channel_agent_binding (channel_id, agent_id, resident_session_id, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (channel_id) DO UPDATE SET
    agent_id = excluded.agent_id,
    resident_session_id = excluded.resident_session_id,
    updated_at = excluded.updated_at;

-- name: ChannelDeleteAgentBinding :exec
DELETE FROM channel_agent_binding
WHERE channel_id = ?;

-- name: ChannelSetResidentSession :exec
UPDATE channel_agent_binding
SET resident_session_id = ?, updated_at = ?
WHERE channel_id = ?;

-- name: ChannelCreateThread :exec
INSERT INTO channel (
    id, "type", is_default, root_id, root_number, last_number, reply_count, created_at,
    name, description, repo, parent_id, revision, category, position, archived_at, notify
) VALUES (
    ?, 'thread', FALSE, ?, ?, NULL, 0, ?,
    NULL, NULL, NULL, ?, 0, NULL, NULL, NULL, 'all'
);

-- name: ChannelListAll :many
SELECT
    c.id, c."type", c.is_default, c.root_id, c.root_number, c.last_number, c.reply_count, c.created_at,
    c.name, c.description, c.repo, c.parent_id, c.revision, c.category, c.position, c.archived_at, c.notify,
    cab.agent_id AS orchestrator, cab.resident_session_id
FROM channel c
LEFT JOIN channel_agent_binding cab ON cab.channel_id = c.id
ORDER BY c.id ASC;

-- name: ChannelGetByID :one
SELECT
    c.id, c."type", c.is_default, c.root_id, c.root_number, c.last_number, c.reply_count, c.created_at,
    c.name, c.description, c.repo, c.parent_id, c.revision, c.category, c.position, c.archived_at, c.notify,
    cab.agent_id AS orchestrator, cab.resident_session_id
FROM channel c
LEFT JOIN channel_agent_binding cab ON cab.channel_id = c.id
WHERE c.id = ?
LIMIT 1;

-- name: ChannelListAllWithReadCursor :many
SELECT
    c.id, c."type", c.is_default, c.root_id, c.root_number, c.last_number, c.reply_count, c.created_at,
    c.name, c.description, c.repo, c.parent_id, c.revision, c.category, c.position, c.archived_at, c.notify,
    cab.agent_id AS orchestrator, cab.resident_session_id,
    cp.read_number, lm.sender_id AS last_sender_id, lm.sender_name AS last_sender_name,
    CAST(COALESCE(SUBSTR(lm.body, 1, 240), '') AS TEXT) AS last_text, lm.created_at AS last_at
FROM channel c
LEFT JOIN channel_agent_binding cab ON cab.channel_id = c.id
LEFT JOIN channel_participant cp
    ON cp.channel_id = c.id AND cp.participant_id = ?
LEFT JOIN channel_message lm ON lm.id = (
    SELECT m.id FROM channel_message m
    WHERE m.channel_id = c.id AND m.deleted_at IS NULL
    ORDER BY m.number DESC
    LIMIT 1
)
ORDER BY c.id ASC;

-- name: ChannelListRecent :many
SELECT
    c.id, c."type", c.is_default, c.root_id, c.root_number, c.last_number, c.reply_count, c.created_at,
    c.name, c.description, c.repo, c.parent_id, c.revision, c.category, c.position, c.archived_at, c.notify,
    cab.agent_id AS orchestrator, cab.resident_session_id
FROM channel c
LEFT JOIN channel_agent_binding cab ON cab.channel_id = c.id
ORDER BY COALESCE(c.last_number, 0) DESC, c.id DESC
LIMIT ?;

-- name: ChannelTouch :exec
UPDATE channel
SET
    last_number = CASE
        WHEN COALESCE(last_number, 0) >= sqlc.arg('number') THEN COALESCE(last_number, 0)
        ELSE sqlc.arg('number')
    END,
    reply_count = reply_count + CASE WHEN "type" = 'thread' THEN 1 ELSE 0 END
WHERE id = sqlc.arg('id');

-- name: ChannelBumpRevision :one
UPDATE channel
SET revision = revision + 1
WHERE id = ?
RETURNING revision;

-- name: ChannelRename :exec
UPDATE channel
SET name = ?
WHERE id = ? AND "type" <> 'direct';

-- name: ChannelSetCategory :exec
UPDATE channel
SET category = ?
WHERE id = ? AND "type" = 'channel';

-- name: ChannelSetPosition :exec
UPDATE channel
SET position = ?
WHERE id = ?;

-- name: ChannelSetArchived :exec
UPDATE channel
SET archived_at = ?
WHERE id = ? AND is_default = FALSE;

-- name: ChannelSetNotify :exec
UPDATE channel
SET notify = ?
WHERE id = ?;

-- name: ChannelDeleteInboxForChannelAndThreads :exec
DELETE FROM session_inbox
WHERE channel_id = sqlc.arg('id')
   OR channel_id IN (SELECT id FROM channel WHERE parent_id = sqlc.arg('id'));

-- name: ChannelDeleteThreadMessages :exec
DELETE FROM channel_message
WHERE channel_id IN (SELECT id FROM channel WHERE parent_id = ?);

-- name: ChannelDeleteParticipantsForChannelAndThreads :exec
DELETE FROM channel_participant
WHERE channel_id = sqlc.arg('id')
   OR channel_id IN (SELECT id FROM channel WHERE parent_id = sqlc.arg('id'));

-- name: ChannelDeleteThreadsByParent :exec
DELETE FROM channel
WHERE parent_id = ?;

-- name: ChannelDeleteMessagesByChannel :exec
DELETE FROM channel_message
WHERE channel_id = ?;

-- name: ChannelDeleteNonDefault :exec
DELETE FROM channel
WHERE id = ? AND is_default = FALSE;

-- name: ChannelCountTopicThreads :one
SELECT COUNT(*)
FROM channel
WHERE "type" = 'thread' AND parent_id = ?;

-- name: ChannelListUnreadOf :many
WITH cand AS (
    SELECT
        c.id AS id,
        c."type" AS channel_type,
        c.root_number AS root_number,
        CAST(COALESCE(ch.name, c.name, '') AS TEXT) AS channel_name,
        CASE
            WHEN COALESCE(cp.read_number, 0) >= COALESCE(cp.from_number, 0)
            THEN COALESCE(cp.read_number, 0)
            ELSE COALESCE(cp.from_number, 0)
        END AS floor_number
    FROM channel c
    LEFT JOIN channel ch ON ch.id = c.parent_id
    LEFT JOIN channel_participant cp
        ON cp.channel_id = c.id AND cp.participant_id = sqlc.arg('participant')
    WHERE c.id = sqlc.arg('channel_id')
       OR (cp.from_number IS NOT NULL AND cp.left_at IS NULL)
)
SELECT
    u.channel_type,
    u.root_number,
    u.channel_name,
    u.unread,
    u.mentions_you,
    lm.sender_name AS latest_sender_name
FROM (
    SELECT
        cand.id AS id,
        cand.channel_type AS channel_type,
        cand.root_number AS root_number,
        cand.channel_name AS channel_name,
        COUNT(m.id) AS unread,
        CAST(COALESCE(MAX(CASE WHEN EXISTS (
            SELECT 1 FROM channel_mention x
            WHERE x.message_id = m.id AND x.target_id = sqlc.arg('participant')
        ) THEN 1 ELSE 0 END), 0) AS INTEGER) AS mentions_you,
        COALESCE(MAX(m.number), 0) AS latest
    FROM cand
    INNER JOIN channel_message m
        ON m.channel_id = cand.id AND m.number > cand.floor_number
    WHERE m.deleted_at IS NULL
      AND m.sender_id <> sqlc.arg('participant')
      AND m.kind <> 'notice'
    GROUP BY cand.id, cand.channel_type, cand.root_number, cand.channel_name
) u
LEFT JOIN channel_message lm
    ON lm.channel_id = u.id AND lm.number = u.latest
ORDER BY u.latest DESC
LIMIT 20;

-- Participants, mentions, and read cursors

-- name: ChannelGetDirectoryParticipant :one
SELECT
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
FROM channel_participant
WHERE channel_id = '' AND participant_id = ?
LIMIT 1;

-- name: ChannelUpsertDirectoryParticipant :exec
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
) VALUES (
    '', ?, ?, ?, ?, FALSE,
    NULL, 0, NULL, ?, ?
)
ON CONFLICT (channel_id, participant_id) DO UPDATE SET
    kind = EXCLUDED.kind,
    name = EXCLUDED.name,
    agent_id = EXCLUDED.agent_id,
    left_at = EXCLUDED.left_at;

-- name: ChannelUpsertRoomParticipant :exec
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?
)
ON CONFLICT (channel_id, participant_id) DO UPDATE SET
    kind = EXCLUDED.kind,
    name = EXCLUDED.name,
    agent_id = EXCLUDED.agent_id,
    is_home = channel_participant.is_home OR EXCLUDED.is_home,
    from_number = COALESCE(channel_participant.from_number, EXCLUDED.from_number),
    read_number = CASE
        WHEN channel_participant.read_number >= EXCLUDED.read_number THEN channel_participant.read_number
        ELSE EXCLUDED.read_number
    END,
    read_at = COALESCE(EXCLUDED.read_at, channel_participant.read_at),
    left_at = EXCLUDED.left_at;

-- name: ChannelAddMember :exec
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, 0, NULL, ?, NULL
)
ON CONFLICT (channel_id, participant_id) DO UPDATE SET
    from_number = COALESCE(channel_participant.from_number, EXCLUDED.from_number),
    is_home = channel_participant.is_home OR EXCLUDED.is_home,
    left_at = NULL;

-- name: ChannelSetReadCursor :exec
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
) VALUES (
    ?, ?, ?, ?, ?, FALSE,
    NULL, ?, ?, ?, NULL
)
ON CONFLICT (channel_id, participant_id) DO UPDATE SET
    read_number = CASE
        WHEN channel_participant.read_number >= EXCLUDED.read_number THEN channel_participant.read_number
        ELSE EXCLUDED.read_number
    END,
    read_at = EXCLUDED.read_at;

-- name: ChannelMarkUnread :exec
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
) VALUES (
    ?, ?, ?, ?, ?, FALSE,
    NULL, ?, ?, ?, NULL
)
ON CONFLICT (channel_id, participant_id) DO UPDATE SET
    read_number = EXCLUDED.read_number,
    read_at = EXCLUDED.read_at;

-- name: ChannelAddParticipant :exec
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
) VALUES (
    '', ?, ?, ?, NULL, FALSE,
    NULL, 0, NULL, ?, NULL
)
ON CONFLICT (channel_id, participant_id) DO NOTHING;

-- name: ChannelListParticipants :many
SELECT
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
FROM channel_participant
ORDER BY joined_at ASC, channel_id ASC, participant_id ASC;

-- name: ChannelMarkParticipantLeft :exec
UPDATE channel_participant
SET left_at = ?
WHERE participant_id = ? AND left_at IS NULL;

-- name: ChannelRemoveMember :exec
UPDATE channel_participant
SET left_at = ?
WHERE participant_id = ?
  AND from_number IS NOT NULL
  AND left_at IS NULL
  AND channel_id = ?;

-- name: ChannelRemoveMemberFromAll :exec
UPDATE channel_participant
SET left_at = ?
WHERE participant_id = ?
  AND from_number IS NOT NULL
  AND left_at IS NULL
  AND channel_id <> '';

-- name: ChannelInsertMention :exec
INSERT INTO channel_mention (message_id, target_id)
VALUES (?, ?)
ON CONFLICT (message_id, target_id) DO NOTHING;

-- name: ChannelDeleteMentionsForMessage :exec
DELETE FROM channel_mention
WHERE message_id = ?;

-- name: ChannelGetReadCursor :one
SELECT read_number
FROM channel_participant
WHERE channel_id = ? AND participant_id = ?
LIMIT 1;

-- Messages, search, receipts

-- name: ChannelLockForMessageInsert :one
SELECT id
FROM channel
WHERE id = ?
LIMIT 1;

-- name: ChannelInsertMessage :one
INSERT INTO channel_message (
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    has_file, has_image, has_link
) VALUES (
    sqlc.arg('id'),
    sqlc.arg('channel_id'),
    (SELECT COALESCE(MAX(number), 0) + 1 FROM channel_message WHERE channel_id = sqlc.arg('channel_id')),
    sqlc.arg('sender_id'),
    sqlc.arg('sender_kind'),
    sqlc.arg('sender_name'),
    sqlc.arg('sender_agent'),
    sqlc.arg('kind'),
    sqlc.arg('body'),
    sqlc.arg('meta'),
    sqlc.arg('system_code'),
    sqlc.arg('send_key'),
    sqlc.arg('created_at'),
    sqlc.arg('revision'),
    sqlc.arg('reply_number'),
    sqlc.arg('has_file'),
    sqlc.arg('has_image'),
    sqlc.arg('has_link')
)
RETURNING number;

-- name: ChannelGetMessageBySendKey :one
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE sender_id = ? AND send_key = ?
LIMIT 1;

-- name: ChannelEditMessage :exec
UPDATE channel_message
SET body = ?, has_link = ?, edited_at = ?, revision = ?
WHERE id = ?;

-- name: ChannelGetActiveMessageChannelID :one
SELECT channel_id
FROM channel_message
WHERE id = ? AND deleted_at IS NULL
LIMIT 1;

-- name: ChannelSoftDeleteMessage :exec
UPDATE channel_message
SET
    body = '',
    meta = NULL,
    system_code = NULL,
    reactions = NULL,
    has_file = FALSE,
    has_image = FALSE,
    has_link = FALSE,
    deleted_at = ?,
    revision = ?
WHERE id = ?;

-- name: ChannelDecrementThreadReplyCount :exec
UPDATE channel
SET reply_count = CASE WHEN reply_count > 0 THEN reply_count - 1 ELSE 0 END
WHERE id = ? AND "type" = 'thread';

-- name: ChannelSetMessageReactions :exec
UPDATE channel_message
SET reactions = ?, revision = ?
WHERE id = ?;

-- name: ChannelSetMessagePinned :exec
UPDATE channel_message
SET pinned_at = ?, revision = ?
WHERE id = ?;

-- name: ChannelSetMessageMeta :exec
UPDATE channel_message
SET meta = ?, has_file = ?, has_image = ?, revision = ?
WHERE id = ?;

-- name: ChannelGetMessageByID :one
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE id = ?
LIMIT 1;

-- name: ChannelGetMessageByNumber :one
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id = ? AND number = ?
LIMIT 1;

-- name: ChannelListUserMentions :many
SELECT
    m.id, m.channel_id, m.number, m.sender_id, m.sender_kind, m.sender_name, m.sender_agent,
    m.kind, m.body, m.meta, m.system_code, m.send_key, m.created_at, m.revision, m.reply_number,
    m.edited_at, m.deleted_at, m.pinned_at, m.reactions, m.has_file, m.has_image, m.has_link,
    c."type" AS channel_type,
    c.root_number AS root_number,
    CAST(COALESCE(c.parent_id, c.id) AS TEXT) AS top_id,
    CAST(COALESCE(ch.name, c.name, '') AS TEXT) AS channel_name
FROM channel_message m
INNER JOIN channel c ON c.id = m.channel_id
LEFT JOIN channel ch ON ch.id = c.parent_id
INNER JOIN channel_mention cm ON cm.message_id = m.id
LEFT JOIN channel_participant cp
    ON cp.channel_id = m.channel_id AND cp.participant_id = sqlc.arg('viewer')
WHERE cm.target_id = sqlc.arg('viewer')
  AND m.sender_id <> sqlc.arg('viewer')
  AND m.deleted_at IS NULL
  AND m.number > COALESCE(cp.read_number, 0)
  AND NOT EXISTS (
      SELECT 1 FROM channel_message reply
      WHERE reply.channel_id = m.channel_id
        AND reply.sender_id = sqlc.arg('viewer')
        AND reply.deleted_at IS NULL
        AND reply.number > m.number
  )
ORDER BY m.id ASC;

-- name: ChannelListMessagesBefore :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id = ? AND number < ?
ORDER BY number DESC
LIMIT ?;

-- name: ChannelListMessagesAfter :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id = ? AND number > ?
ORDER BY number ASC
LIMIT ?;

-- name: ChannelListMessagesChangedAfter :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id = ? AND revision > ?
ORDER BY revision ASC
LIMIT ?;

-- name: ChannelListRecentReports :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE kind = 'report'
ORDER BY id DESC
LIMIT ?;

-- name: ChannelListReportsAfter :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE kind = 'report' AND id > ?
ORDER BY id ASC
LIMIT ?;

-- name: ChannelFindRecentDuplicate :one
SELECT id
FROM channel_message
WHERE channel_id = ? AND sender_id = ? AND body = ? AND created_at > ?
ORDER BY id DESC
LIMIT 1;

-- name: ChannelCountUserUnread :one
SELECT COUNT(*)
FROM channel_message
WHERE channel_id = ?
  AND number > ?
  AND sender_id <> ?
  AND kind <> 'notice'
  AND deleted_at IS NULL;

-- name: ChannelListUserUnreadBatch :many
SELECT m.channel_id, COUNT(m.id) AS unread_count
FROM channel_message m
LEFT JOIN channel_participant cp
    ON cp.channel_id = m.channel_id AND cp.participant_id = sqlc.arg('viewer')
WHERE m.channel_id IN (sqlc.slice('channel_ids'))
  AND m.number > COALESCE(cp.read_number, 0)
  AND m.sender_id <> sqlc.arg('viewer')
  AND m.kind <> 'notice'
  AND m.deleted_at IS NULL
GROUP BY m.channel_id;

-- name: ChannelListMessageBodiesByIDs :many
SELECT id, body
FROM channel_message
WHERE id IN (sqlc.slice('ids'));

-- name: ChannelListMessagesByChannelNumbers :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id IN (sqlc.slice('channel_ids'))
  AND (channel_id || ':' || CAST(number AS TEXT)) IN (sqlc.slice('pair_keys'));

-- name: ChannelListCallersOf :many
SELECT m.sender_id
FROM channel_message m
INNER JOIN channel_mention cm
    ON cm.message_id = m.id AND cm.target_id = sqlc.arg('speaker')
WHERE m.channel_id = sqlc.arg('channel_id')
  AND m.sender_id <> sqlc.arg('speaker')
  AND m.id < sqlc.arg('before_id')
  AND m.id > COALESCE((
      SELECT MAX(s.id) FROM channel_message s
      WHERE s.channel_id = sqlc.arg('channel_id')
        AND s.sender_id = sqlc.arg('speaker')
        AND s.id < sqlc.arg('before_id')
  ), '')
ORDER BY m.id DESC
LIMIT sqlc.arg('limit_n');

-- name: ChannelListUnseenIn :many
SELECT m.id
FROM channel_message m
WHERE m.channel_id = sqlc.arg('channel_id')
  AND m.sender_id <> sqlc.arg('participant')
  AND m.number > COALESCE((
      SELECT read_number FROM channel_participant
      WHERE channel_id = sqlc.arg('channel_id')
        AND participant_id = sqlc.arg('participant')
  ), 0)
ORDER BY m.number ASC;

-- name: ChannelCountNoticeSinceUser :one
SELECT COUNT(m.id)
FROM channel_message m
WHERE m.channel_id = sqlc.arg('channel_id')
  AND m.sender_id = 'system'
  AND m.system_code = sqlc.arg('code')
  AND m.id > COALESCE((
      SELECT MAX(u.id) FROM channel_message u
      WHERE u.channel_id = sqlc.arg('channel_id')
        AND u.sender_kind = 'user'
  ), '');

-- name: ChannelListPinnedIn :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id = ? AND pinned_at IS NOT NULL
ORDER BY pinned_at DESC;

-- name: ChannelSearchMessagesFTS :many
SELECT
    m.id, m.channel_id, m.number, m.sender_id, m.sender_kind, m.sender_name, m.sender_agent,
    m.kind, m.body, m.meta, m.system_code, m.send_key, m.created_at, m.revision, m.reply_number,
    m.edited_at, m.deleted_at, m.pinned_at, m.reactions, m.has_file, m.has_image, m.has_link,
    c."type" AS channel_type,
    c.root_number AS root_number,
    CAST(COALESCE(c.parent_id, c.id) AS TEXT) AS top_id,
    CAST(COALESCE(ch.name, c.name, '') AS TEXT) AS channel_name
FROM channel_message m
INNER JOIN channel c ON c.id = m.channel_id
LEFT JOIN channel ch ON ch.id = c.parent_id
INNER JOIN channel_message_fts ON channel_message_fts.rowid = m.rowid
WHERE m.deleted_at IS NULL
  AND m.kind <> 'notice'
  AND m.created_at >= sqlc.arg('after_ts')
  AND m.created_at < sqlc.arg('before_ts')
  AND channel_message_fts.body MATCH sqlc.arg('fts_query')
  AND (sqlc.arg('filter_channel') = 0 OR m.channel_id = sqlc.arg('channel_id') OR c.parent_id = sqlc.arg('channel_id'))
  AND (sqlc.arg('filter_sender') = 0 OR m.sender_id = sqlc.arg('sender') OR LOWER(m.sender_name) = sqlc.arg('sender_lower'))
  AND (sqlc.arg('filter_has_file') = 0 OR m.has_file = TRUE)
  AND (sqlc.arg('filter_has_image') = 0 OR m.has_image = TRUE)
  AND (sqlc.arg('filter_has_link') = 0 OR m.has_link = TRUE)
ORDER BY m.id DESC
LIMIT sqlc.arg('limit_n');

-- name: ChannelSearchMessagesLike :many
SELECT
    m.id, m.channel_id, m.number, m.sender_id, m.sender_kind, m.sender_name, m.sender_agent,
    m.kind, m.body, m.meta, m.system_code, m.send_key, m.created_at, m.revision, m.reply_number,
    m.edited_at, m.deleted_at, m.pinned_at, m.reactions, m.has_file, m.has_image, m.has_link,
    c."type" AS channel_type,
    c.root_number AS root_number,
    CAST(COALESCE(c.parent_id, c.id) AS TEXT) AS top_id,
    CAST(COALESCE(ch.name, c.name, '') AS TEXT) AS channel_name
FROM channel_message m
INNER JOIN channel c ON c.id = m.channel_id
LEFT JOIN channel ch ON ch.id = c.parent_id
WHERE m.deleted_at IS NULL
  AND m.kind <> 'notice'
  AND m.created_at >= sqlc.arg('after_ts')
  AND m.created_at < sqlc.arg('before_ts')
  AND (sqlc.arg('filter_text') = 0 OR INSTR(LOWER(m.body), sqlc.arg('like_pattern')) > 0)
  AND (sqlc.arg('filter_channel') = 0 OR m.channel_id = sqlc.arg('channel_id') OR c.parent_id = sqlc.arg('channel_id'))
  AND (sqlc.arg('filter_sender') = 0 OR m.sender_id = sqlc.arg('sender') OR LOWER(m.sender_name) = sqlc.arg('sender_lower'))
  AND (sqlc.arg('filter_has_file') = 0 OR m.has_file = TRUE)
  AND (sqlc.arg('filter_has_image') = 0 OR m.has_image = TRUE)
  AND (sqlc.arg('filter_has_link') = 0 OR m.has_link = TRUE)
ORDER BY m.id DESC
LIMIT sqlc.arg('limit_n');

-- name: ChannelGetNotificationReceipt :one
SELECT
    cp.read_at AS updated_at,
    CAST(CASE WHEN EXISTS (
        SELECT 1 FROM channel_message n
        WHERE n.channel_id = m.channel_id
          AND n.number > m.number
          AND n.deleted_at IS NULL
          AND (
              n.sender_id = sqlc.arg('viewer')
              OR (m.kind = 'report' AND n.kind = 'report' AND n.sender_id = m.sender_id)
          )
    ) THEN 1 ELSE 0 END AS INTEGER) AS superseded
FROM channel_message m
LEFT JOIN channel_participant cp
    ON cp.channel_id = m.channel_id
   AND cp.participant_id = sqlc.arg('viewer')
   AND cp.read_number >= m.number
WHERE m.id = sqlc.arg('message_id');

-- name: ChannelListMessageLocations :many
SELECT id, channel_id, number
FROM channel_message
WHERE id IN (sqlc.slice('ids'));

-- Channel deliveries (unified in session_inbox)

-- name: ChannelInsertDelivery :one
INSERT INTO session_inbox (
    recipient_kind, recipient_id, idempotency_key, source, channel_id,
    source_message_id, reason, wakes, held_by, payload, status,
    result, created_at, updated_at, locked_until
) VALUES (
    ?, ?, ?, 'channel', ?,
    ?, ?, ?, ?, '', 'pending',
    NULL, ?, ?, NULL
)
RETURNING id;

-- name: ChannelListPendingDeliveriesAll :many
SELECT
    id, recipient_kind, recipient_id, idempotency_key, source,
    channel_id, source_message_id, reason, wakes, held_by,
    payload, status, result, created_at, updated_at, locked_until
FROM session_inbox
WHERE source = 'channel' AND status = 'pending'
ORDER BY id ASC;

-- name: ChannelListPendingDeliveriesForRecipient :many
SELECT
    id, recipient_kind, recipient_id, idempotency_key, source,
    channel_id, source_message_id, reason, wakes, held_by,
    payload, status, result, created_at, updated_at, locked_until
FROM session_inbox
WHERE source = 'channel'
  AND recipient_kind = ?
  AND recipient_id = ?
  AND status = 'pending'
  AND id <= ?
ORDER BY id ASC;

-- name: ChannelDeliveryIsPending :one
SELECT 1
FROM session_inbox
WHERE id = ? AND status = 'pending'
LIMIT 1;

-- name: ChannelCountPendingDeliveriesForMessage :one
SELECT COUNT(*)
FROM session_inbox
WHERE source = 'channel'
  AND source_message_id = ?
  AND status = 'pending';

-- name: ChannelWithdrawDeliveriesForMessage :exec
UPDATE session_inbox
SET status = 'withdrawn', updated_at = ?, locked_until = NULL
WHERE source_message_id = ? AND status = 'pending';

-- name: ChannelWithdrawDeliveriesForRecipient :exec
UPDATE session_inbox
SET status = 'withdrawn', updated_at = ?, locked_until = NULL
WHERE source = 'channel'
  AND recipient_kind = ?
  AND recipient_id = ?
  AND status = 'pending';

-- name: ChannelGetDeliveryByID :one
SELECT
    id, recipient_kind, recipient_id, idempotency_key, source,
    channel_id, source_message_id, reason, wakes, held_by,
    payload, status, result, created_at, updated_at, locked_until
FROM session_inbox
WHERE id = ?
LIMIT 1;

-- name: ChannelSettlePendingDelivery :execrows
UPDATE session_inbox
SET status = ?, updated_at = ?, locked_until = NULL
WHERE id = ? AND status = 'pending';

-- name: ChannelGetMessageNumberByID :one
SELECT number
FROM channel_message
WHERE id = ?
LIMIT 1;

-- name: ChannelFindParticipantForDelivery :one
SELECT participant_id
FROM channel_participant
WHERE (channel_id = sqlc.arg('channel_id') OR channel_id = '')
  AND (
      participant_id = sqlc.arg('recipient_id')
      OR participant_id = sqlc.arg('agent_prefixed')
      OR agent_id = sqlc.arg('recipient_id')
  )
ORDER BY channel_id DESC
LIMIT 1;

-- name: ChannelListRecentAgentWakesSinceUser :many
SELECT d.channel_id, d.recipient_kind, d.recipient_id, d.created_at
FROM session_inbox d
INNER JOIN channel_message m ON m.id = d.source_message_id
WHERE d.source = 'channel'
  AND d.channel_id IS NOT NULL
  AND d.wakes = TRUE
  AND d.held_by IS NULL
  AND m.sender_kind = 'agent'
  AND d.recipient_kind IN ('agent', 'session')
  AND m.number > COALESCE((
      SELECT MAX(u.number) FROM channel_message u
      WHERE u.channel_id = d.channel_id AND u.sender_kind = 'user'
  ), 0)
ORDER BY d.id DESC
LIMIT ?;
