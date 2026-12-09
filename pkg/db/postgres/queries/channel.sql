-- Channel queries (PostgreSQL)

-- Channels, threads, direct messages

-- name: ChannelCreate :exec
INSERT INTO channel (
    id, "type", is_default, root_id, root_number, last_number, reply_count, created_at,
    name, description, repo, parent_id, revision, category, position, archived_at, notify
) VALUES (
    $1, 'channel', $2, NULL, NULL, NULL, 0, $3,
    $4, $5, $6, NULL, 0, NULL, NULL, NULL, 'all'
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
    $1, 'direct', FALSE, NULL, NULL, NULL, 0, $2,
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
WHERE id = $1 AND "type" = 'channel';

-- name: ChannelUpdateMeta :exec
UPDATE channel
SET description = $1, repo = $2
WHERE id = $3 AND "type" = 'channel';

-- name: ChannelCreateThread :exec
INSERT INTO channel (
    id, "type", is_default, root_id, root_number, last_number, reply_count, created_at,
    name, description, repo, parent_id, revision, category, position, archived_at, notify
) VALUES (
    $1, 'thread', FALSE, $2, $3, NULL, 0, $4,
    NULL, NULL, NULL, $5, 0, NULL, NULL, NULL, 'all'
);

-- name: ChannelListAll :many
SELECT
    id, "type", is_default, root_id, root_number, last_number, reply_count, created_at,
    name, description, repo, parent_id, revision, category, position, archived_at, notify
FROM channel
ORDER BY id ASC;

-- name: ChannelGetByID :one
SELECT
    id, "type", is_default, root_id, root_number, last_number, reply_count, created_at,
    name, description, repo, parent_id, revision, category, position, archived_at, notify
FROM channel
WHERE id = $1
LIMIT 1;

-- name: ChannelListAllWithReadCursor :many
SELECT
    c.id, c."type", c.is_default, c.root_id, c.root_number, c.last_number, c.reply_count, c.created_at,
    c.name, c.description, c.repo, c.parent_id, c.revision, c.category, c.position, c.archived_at, c.notify,
    cp.read_number
FROM channel c
LEFT JOIN channel_participant cp
    ON cp.channel_id = c.id AND cp.participant_id = $1
ORDER BY c.id ASC;

-- name: ChannelListRecent :many
SELECT
    id, "type", is_default, root_id, root_number, last_number, reply_count, created_at,
    name, description, repo, parent_id, revision, category, position, archived_at, notify
FROM channel
ORDER BY COALESCE(last_number, 0) DESC, id DESC
LIMIT $1;

-- name: ChannelTouch :exec
UPDATE channel
SET
    last_number = CASE
        WHEN COALESCE(last_number, 0) >= sqlc.arg('number')::bigint THEN COALESCE(last_number, 0)
        ELSE sqlc.arg('number')::bigint
    END,
    reply_count = reply_count + CASE WHEN "type" = 'thread' THEN 1 ELSE 0 END
WHERE id = sqlc.arg('id')::text;

-- name: ChannelBumpRevision :one
UPDATE channel
SET revision = revision + 1
WHERE id = $1
RETURNING revision;

-- name: ChannelRename :exec
UPDATE channel
SET name = $1
WHERE id = $2 AND "type" <> 'direct';

-- name: ChannelSetCategory :exec
UPDATE channel
SET category = $1
WHERE id = $2 AND "type" = 'channel';

-- name: ChannelSetPosition :exec
UPDATE channel
SET position = $1
WHERE id = $2;

-- name: ChannelSetArchived :exec
UPDATE channel
SET archived_at = $1
WHERE id = $2 AND is_default = FALSE;

-- name: ChannelSetNotify :exec
UPDATE channel
SET notify = $1
WHERE id = $2;

-- name: ChannelDeleteInboxForChannelAndThreads :exec
DELETE FROM session_inbox
WHERE channel_id = sqlc.arg('id')::text
   OR channel_id IN (SELECT id FROM channel WHERE parent_id = sqlc.arg('id')::text);

-- name: ChannelDeleteThreadMessages :exec
DELETE FROM channel_message
WHERE channel_id IN (SELECT id FROM channel WHERE parent_id = $1);

-- name: ChannelDeleteParticipantsForChannelAndThreads :exec
DELETE FROM channel_participant
WHERE channel_id = sqlc.arg('id')::text
   OR channel_id IN (SELECT id FROM channel WHERE parent_id = sqlc.arg('id')::text);

-- name: ChannelDeleteThreadsByParent :exec
DELETE FROM channel
WHERE parent_id = $1;

-- name: ChannelDeleteMessagesByChannel :exec
DELETE FROM channel_message
WHERE channel_id = $1;

-- name: ChannelDeleteNonDefault :exec
DELETE FROM channel
WHERE id = $1 AND is_default = FALSE;

-- name: ChannelCountTopicThreads :one
SELECT COUNT(*)
FROM channel
WHERE "type" = 'thread' AND parent_id = $1;

-- name: ChannelListUnreadOf :many
WITH cand AS (
    SELECT
        c.id AS id,
        c."type" AS channel_type,
        c.root_number AS root_number,
        COALESCE(ch.name, c.name, '')::text AS channel_name,
        CASE
            WHEN COALESCE(cp.read_number, 0) >= COALESCE(cp.from_number, 0)
            THEN COALESCE(cp.read_number, 0)
            ELSE COALESCE(cp.from_number, 0)
        END AS floor_number
    FROM channel c
    LEFT JOIN channel ch ON ch.id = c.parent_id
    LEFT JOIN channel_participant cp
        ON cp.channel_id = c.id AND cp.participant_id = sqlc.arg('participant')::text
    WHERE c.id = sqlc.arg('channel_id')::text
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
            WHERE x.message_id = m.id AND x.target_id = sqlc.arg('participant')::text
        ) THEN 1 ELSE 0 END), 0) AS BIGINT) AS mentions_you,
        COALESCE(MAX(m.number), 0) AS latest
    FROM cand
    INNER JOIN channel_message m
        ON m.channel_id = cand.id AND m.number > cand.floor_number
    WHERE m.deleted_at IS NULL
      AND m.sender_id <> sqlc.arg('participant')::text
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
WHERE channel_id = '' AND participant_id = $1
LIMIT 1;

-- name: ChannelUpsertDirectoryParticipant :exec
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
) VALUES (
    '', $1, $2, $3, $4, FALSE,
    NULL, 0, NULL, $5, $6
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
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10, $11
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
    $1, $2, $3, $4, $5, $6,
    $7, 0, NULL, $8, NULL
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
    $1, $2, $3, $4, $5, FALSE,
    NULL, $6, $7, $8, NULL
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
    $1, $2, $3, $4, $5, FALSE,
    NULL, $6, $7, $8, NULL
)
ON CONFLICT (channel_id, participant_id) DO UPDATE SET
    read_number = EXCLUDED.read_number,
    read_at = EXCLUDED.read_at;

-- name: ChannelAddParticipant :exec
INSERT INTO channel_participant (
    channel_id, participant_id, kind, name, agent_id, is_home,
    from_number, read_number, read_at, joined_at, left_at
) VALUES (
    '', $1, $2, $3, NULL, FALSE,
    NULL, 0, NULL, $4, NULL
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
SET left_at = $1
WHERE participant_id = $2 AND left_at IS NULL;

-- name: ChannelRemoveMember :exec
UPDATE channel_participant
SET left_at = $1
WHERE participant_id = $2
  AND from_number IS NOT NULL
  AND left_at IS NULL
  AND channel_id = $3;

-- name: ChannelRemoveMemberFromAll :exec
UPDATE channel_participant
SET left_at = $1
WHERE participant_id = $2
  AND from_number IS NOT NULL
  AND left_at IS NULL
  AND channel_id <> '';

-- name: ChannelInsertMention :exec
INSERT INTO channel_mention (message_id, target_id)
VALUES ($1, $2)
ON CONFLICT (message_id, target_id) DO NOTHING;

-- name: ChannelDeleteMentionsForMessage :exec
DELETE FROM channel_mention
WHERE message_id = $1;

-- name: ChannelGetReadCursor :one
SELECT read_number
FROM channel_participant
WHERE channel_id = $1 AND participant_id = $2
LIMIT 1;

-- Messages, search, receipts

-- name: ChannelLockForMessageInsert :one
SELECT id
FROM channel
WHERE id = $1
FOR UPDATE;

-- name: ChannelInsertMessage :one
INSERT INTO channel_message (
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    has_file, has_image, has_link
) VALUES (
    sqlc.arg('id'),
    sqlc.arg('channel_id'),
    (SELECT COALESCE(MAX(number), 0) + 1 FROM channel_message WHERE channel_id = sqlc.arg('channel_id')::text),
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
WHERE sender_id = $1 AND send_key = $2
LIMIT 1;

-- name: ChannelEditMessage :exec
UPDATE channel_message
SET body = $1, has_link = $2, edited_at = $3, revision = $4
WHERE id = $5;

-- name: ChannelGetActiveMessageChannelID :one
SELECT channel_id
FROM channel_message
WHERE id = $1 AND deleted_at IS NULL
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
    deleted_at = $1,
    revision = $2
WHERE id = $3;

-- name: ChannelDecrementThreadReplyCount :exec
UPDATE channel
SET reply_count = CASE WHEN reply_count > 0 THEN reply_count - 1 ELSE 0 END
WHERE id = $1 AND "type" = 'thread';

-- name: ChannelSetMessageReactions :exec
UPDATE channel_message
SET reactions = $1, revision = $2
WHERE id = $3;

-- name: ChannelSetMessagePinned :exec
UPDATE channel_message
SET pinned_at = $1, revision = $2
WHERE id = $3;

-- name: ChannelSetMessageMeta :exec
UPDATE channel_message
SET meta = $1, has_file = $2, has_image = $3, revision = $4
WHERE id = $5;

-- name: ChannelGetMessageByID :one
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE id = $1
LIMIT 1;

-- name: ChannelGetMessageByNumber :one
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id = $1 AND number = $2
LIMIT 1;

-- name: ChannelListUserMentions :many
SELECT
    m.id, m.channel_id, m.number, m.sender_id, m.sender_kind, m.sender_name, m.sender_agent,
    m.kind, m.body, m.meta, m.system_code, m.send_key, m.created_at, m.revision, m.reply_number,
    m.edited_at, m.deleted_at, m.pinned_at, m.reactions, m.has_file, m.has_image, m.has_link,
    c."type" AS channel_type,
    c.root_number AS root_number,
    COALESCE(c.parent_id, c.id)::text AS top_id,
    COALESCE(ch.name, c.name, '')::text AS channel_name
FROM channel_message m
INNER JOIN channel c ON c.id = m.channel_id
LEFT JOIN channel ch ON ch.id = c.parent_id
INNER JOIN channel_mention cm ON cm.message_id = m.id
LEFT JOIN channel_participant cp
    ON cp.channel_id = m.channel_id AND cp.participant_id = sqlc.arg('viewer')::text
WHERE cm.target_id = sqlc.arg('viewer')::text
  AND m.sender_id <> sqlc.arg('viewer')::text
  AND m.deleted_at IS NULL
  AND m.number > COALESCE(cp.read_number, 0)
  AND NOT EXISTS (
      SELECT 1 FROM channel_message reply
      WHERE reply.channel_id = m.channel_id
        AND reply.sender_id = sqlc.arg('viewer')::text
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
WHERE channel_id = $1 AND number < $2
ORDER BY number DESC
LIMIT $3;

-- name: ChannelListMessagesAfter :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id = $1 AND number > $2
ORDER BY number ASC
LIMIT $3;

-- name: ChannelListMessagesChangedAfter :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id = $1 AND revision > $2
ORDER BY revision ASC
LIMIT $3;

-- name: ChannelListRecentReports :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE kind = 'report'
ORDER BY id DESC
LIMIT $1;

-- name: ChannelListReportsAfter :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE kind = 'report' AND id > $1
ORDER BY id ASC
LIMIT $2;

-- name: ChannelFindRecentDuplicate :one
SELECT id
FROM channel_message
WHERE channel_id = $1 AND sender_id = $2 AND body = $3 AND created_at > $4
ORDER BY id DESC
LIMIT 1;

-- name: ChannelCountUserUnread :one
SELECT COUNT(*)
FROM channel_message
WHERE channel_id = $1
  AND number > $2
  AND sender_id <> $3
  AND kind <> 'notice'
  AND deleted_at IS NULL;

-- name: ChannelListUserUnreadBatch :many
SELECT m.channel_id, COUNT(m.id) AS unread_count
FROM channel_message m
LEFT JOIN channel_participant cp
    ON cp.channel_id = m.channel_id AND cp.participant_id = sqlc.arg('viewer')::text
WHERE m.channel_id IN (SELECT jsonb_array_elements_text(sqlc.arg('channel_ids_json')::jsonb))
  AND m.number > COALESCE(cp.read_number, 0)
  AND m.sender_id <> sqlc.arg('viewer')::text
  AND m.kind <> 'notice'
  AND m.deleted_at IS NULL
GROUP BY m.channel_id;

-- name: ChannelListMessageBodiesByIDs :many
SELECT id, body
FROM channel_message
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: ChannelListMessagesByChannelNumbers :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id IN (SELECT jsonb_array_elements_text(sqlc.arg('channel_ids_json')::jsonb))
  AND (channel_id || ':' || number::text) IN (SELECT jsonb_array_elements_text(sqlc.arg('pair_keys_json')::jsonb));

-- name: ChannelListCallersOf :many
SELECT m.sender_id
FROM channel_message m
INNER JOIN channel_mention cm
    ON cm.message_id = m.id AND cm.target_id = sqlc.arg('speaker')::text
WHERE m.channel_id = sqlc.arg('channel_id')::text
  AND m.sender_id <> sqlc.arg('speaker')::text
  AND m.id < sqlc.arg('before_id')::text
  AND m.id > COALESCE((
      SELECT MAX(s.id) FROM channel_message s
      WHERE s.channel_id = sqlc.arg('channel_id')::text
        AND s.sender_id = sqlc.arg('speaker')::text
        AND s.id < sqlc.arg('before_id')::text
  ), '')
ORDER BY m.id DESC
LIMIT sqlc.arg('limit_n')::bigint;

-- name: ChannelListUnseenIn :many
SELECT m.id
FROM channel_message m
WHERE m.channel_id = sqlc.arg('channel_id')::text
  AND m.sender_id <> sqlc.arg('participant')::text
  AND m.number > COALESCE((
      SELECT read_number FROM channel_participant
      WHERE channel_id = sqlc.arg('channel_id')::text
        AND participant_id = sqlc.arg('participant')::text
  ), 0)
ORDER BY m.number ASC;

-- name: ChannelCountNoticeSinceUser :one
SELECT COUNT(m.id)
FROM channel_message m
WHERE m.channel_id = sqlc.arg('channel_id')::text
  AND m.sender_id = 'system'
  AND m.system_code = sqlc.arg('code')::text
  AND m.id > COALESCE((
      SELECT MAX(u.id) FROM channel_message u
      WHERE u.channel_id = sqlc.arg('channel_id')::text
        AND u.sender_kind = 'user'
  ), '');

-- name: ChannelListPinnedIn :many
SELECT
    id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent,
    kind, body, meta, system_code, send_key, created_at, revision, reply_number,
    edited_at, deleted_at, pinned_at, reactions, has_file, has_image, has_link
FROM channel_message
WHERE channel_id = $1 AND pinned_at IS NOT NULL
ORDER BY pinned_at DESC;

-- name: ChannelSearchMessagesLike :many
SELECT
    m.id, m.channel_id, m.number, m.sender_id, m.sender_kind, m.sender_name, m.sender_agent,
    m.kind, m.body, m.meta, m.system_code, m.send_key, m.created_at, m.revision, m.reply_number,
    m.edited_at, m.deleted_at, m.pinned_at, m.reactions, m.has_file, m.has_image, m.has_link,
    c."type" AS channel_type,
    c.root_number AS root_number,
    COALESCE(c.parent_id, c.id)::text AS top_id,
    COALESCE(ch.name, c.name, '')::text AS channel_name
FROM channel_message m
INNER JOIN channel c ON c.id = m.channel_id
LEFT JOIN channel ch ON ch.id = c.parent_id
WHERE m.deleted_at IS NULL
  AND m.kind <> 'notice'
  AND m.created_at >= sqlc.arg('after_ts')::bigint
  AND m.created_at < sqlc.arg('before_ts')::bigint
  AND (NOT sqlc.arg('filter_text')::bool OR LOWER(m.body) LIKE sqlc.arg('like_pattern')::text ESCAPE '\')
  AND (NOT sqlc.arg('filter_channel')::bool OR m.channel_id = sqlc.arg('channel_id')::text OR c.parent_id = sqlc.arg('channel_id')::text)
  AND (NOT sqlc.arg('filter_sender')::bool OR m.sender_id = sqlc.arg('sender')::text OR LOWER(m.sender_name) = sqlc.arg('sender_lower')::text)
  AND (NOT sqlc.arg('filter_has_file')::bool OR m.has_file = TRUE)
  AND (NOT sqlc.arg('filter_has_image')::bool OR m.has_image = TRUE)
  AND (NOT sqlc.arg('filter_has_link')::bool OR m.has_link = TRUE)
ORDER BY m.id DESC
LIMIT sqlc.arg('limit_n')::bigint;

-- name: ChannelGetNotificationReceipt :one
SELECT
    cp.read_at AS updated_at,
    CAST(CASE WHEN EXISTS (
        SELECT 1 FROM channel_message n
        WHERE n.channel_id = m.channel_id
          AND n.number > m.number
          AND n.deleted_at IS NULL
          AND (
              n.sender_id = sqlc.arg('viewer')::text
              OR (m.kind = 'report' AND n.kind = 'report' AND n.sender_id = m.sender_id)
          )
    ) THEN 1 ELSE 0 END AS BIGINT) AS superseded
FROM channel_message m
LEFT JOIN channel_participant cp
    ON cp.channel_id = m.channel_id
   AND cp.participant_id = sqlc.arg('viewer')::text
   AND cp.read_number >= m.number
WHERE m.id = sqlc.arg('message_id')::text;

-- name: ChannelListMessageLocations :many
SELECT id, channel_id, number
FROM channel_message
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- Channel deliveries (unified in session_inbox)

-- name: ChannelInsertDelivery :one
INSERT INTO session_inbox (
    recipient_kind, recipient_id, idempotency_key, source, channel_id,
    source_message_id, reason, wakes, held_by, payload, status,
    result, created_at, updated_at, locked_until
) VALUES (
    $1, $2, $3, 'channel', $4,
    $5, $6, $7, $8, '', 'pending',
    NULL, $9, $10, NULL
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
  AND recipient_kind = $1
  AND recipient_id = $2
  AND status = 'pending'
  AND id <= $3
ORDER BY id ASC;

-- name: ChannelDeliveryIsPending :one
SELECT 1
FROM session_inbox
WHERE id = $1 AND status = 'pending'
LIMIT 1;

-- name: ChannelCountPendingDeliveriesForMessage :one
SELECT COUNT(*)
FROM session_inbox
WHERE source = 'channel'
  AND source_message_id = $1
  AND status = 'pending';

-- name: ChannelWithdrawDeliveriesForMessage :exec
UPDATE session_inbox
SET status = 'withdrawn', updated_at = $1, locked_until = NULL
WHERE source_message_id = $2 AND status = 'pending';

-- name: ChannelWithdrawDeliveriesForRecipient :exec
UPDATE session_inbox
SET status = 'withdrawn', updated_at = $1, locked_until = NULL
WHERE source = 'channel'
  AND recipient_kind = $2
  AND recipient_id = $3
  AND status = 'pending';

-- name: ChannelGetDeliveryByID :one
SELECT
    id, recipient_kind, recipient_id, idempotency_key, source,
    channel_id, source_message_id, reason, wakes, held_by,
    payload, status, result, created_at, updated_at, locked_until
FROM session_inbox
WHERE id = $1
LIMIT 1;

-- name: ChannelSettlePendingDelivery :execrows
UPDATE session_inbox
SET status = $1, updated_at = $2, locked_until = NULL
WHERE id = $3 AND status = 'pending';

-- name: ChannelGetMessageNumberByID :one
SELECT number
FROM channel_message
WHERE id = $1
LIMIT 1;

-- name: ChannelFindParticipantForDelivery :one
SELECT participant_id
FROM channel_participant
WHERE (channel_id = sqlc.arg('channel_id')::text OR channel_id = '')
  AND (
      participant_id = sqlc.arg('recipient_id')::text
      OR participant_id = sqlc.arg('agent_prefixed')::text
      OR agent_id = sqlc.arg('recipient_id')::text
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
LIMIT $1;
