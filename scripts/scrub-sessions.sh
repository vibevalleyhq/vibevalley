#!/usr/bin/env bash
set -euo pipefail

MODE="dry-run"
DBS=()

for arg in "$@"; do
  case "$arg" in
    --dry-run) MODE="dry-run" ;;
    --apply) MODE="apply" ;;
    -h|--help)
      echo "Usage: $0 [--dry-run|--apply] [path/to/server.db ...]"
      exit 0
      ;;
    *) DBS+=("$arg") ;;
  esac
done

if [ "${#DBS[@]}" -eq 0 ]; then
  for cand in \
    "${HOME}/.vibevalley-alpha/server.db" \
    "${HOME}/.vibevalley-dev/server.db" \
    "${HOME}/.vibevalley/server.db"; do
    if [ -f "$cand" ]; then
      DBS+=("$cand")
    fi
  done
fi

if [ "${#DBS[@]}" -eq 0 ]; then
  echo "No SQLite server.db files found."
  exit 0
fi

if ! command -v sqlite3 >/dev/null 2>&1; then
  echo "sqlite3 is required." >&2
  exit 1
fi

ro_uri() {
  local db="$1"
  if [ ! -e "${db}-wal" ] && [ ! -e "${db}-shm" ]; then
    printf 'file:%s?immutable=1' "$db"
  else
    printf '%s' "$db"
  fi
}

print_counts() {
  local db="$1"
  local label="$2"
  local target
  target="$(ro_uri "$db")"
  sqlite3 -readonly -tabs -noheader "$target" "
    SELECT 'orchestrator_rows', COUNT(*)
      FROM session
     WHERE id = 'orchestrator' OR lower(coalesce(profile, '')) = 'orchestrator';
    SELECT 'orphan_profiles', COUNT(*)
      FROM session s
     WHERE s.profile IS NOT NULL
       AND NOT EXISTS (SELECT 1 FROM bot b WHERE lower(b.id) = lower(s.profile));
    SELECT 'runtime_drifted_bots', COUNT(*)
      FROM session s
      JOIN bot b ON lower(b.id) = lower(s.profile)
     WHERE lower(b.runtime) != lower(s.runtime);
    SELECT 'dead_run_ptrs', COUNT(*)
      FROM session
     WHERE run IS NOT NULL;
    SELECT 'perm_mode_drift', COUNT(*)
      FROM session
     WHERE (permission_mode IS NOT NULL AND permission_mode != '' AND coalesce(json_extract(policy, '$.permissionMode'), '') != permission_mode)
        OR ((permission_mode IS NULL OR permission_mode = '') AND coalesce(json_extract(policy, '$.permissionMode'), '') != '');
    SELECT 'bot_plan_mode_sessions', COUNT(*)
      FROM session
     WHERE profile IS NOT NULL
       AND (owner_type = 'channel' OR controller = 'channel')
       AND permission_mode = 'plan';
  " | awk -v lbl="$label" -F'\t' '{printf "  [%s] %s: %s\n", lbl, $1, $2}'
}

for db in "${DBS[@]}"; do
  echo "==> ${db} (${MODE})"
  if [ ! -f "$db" ]; then
    echo "  skip: file not found"
    continue
  fi
  has_tables="$(sqlite3 -readonly -noheader "$(ro_uri "$db")" "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('session','bot');")"
  if [ "$has_tables" != "2" ]; then
    echo "  skip: missing session or bot table (found ${has_tables}/2)"
    continue
  fi

  print_counts "$db" "before"
  if [ "$MODE" != "apply" ]; then
    continue
  fi

  ts="$(date +%Y%m%d%H%M%S)"
  backup="${db}.bak-pre-session-scrub-${ts}"
  sqlite3 "$db" ".backup '${backup}'"
  echo "  backup: ${backup}"

  sqlite3 "$db" <<'SQL'
BEGIN IMMEDIATE;

-- 1. Remove retired orchestrator daemon rows and their events.
DELETE FROM session_event
 WHERE session_id IN (
   SELECT id FROM session
    WHERE id = 'orchestrator' OR lower(coalesce(profile, '')) = 'orchestrator'
 );
DELETE FROM session
 WHERE id = 'orchestrator' OR lower(coalesce(profile, '')) = 'orchestrator';

-- 2. Detach orphan profile pointers while leaving runtime, agent_session, and phase intact.
UPDATE session
   SET profile = NULL
 WHERE profile IS NOT NULL
   AND NOT EXISTS (SELECT 1 FROM bot b WHERE lower(b.id) = lower(session.profile));

-- 3. Rebind Bot-bound sessions whose runtime drifted from the bot table.
UPDATE inbox
   SET status = 'cancelled',
       settled_at = CAST(strftime('%s', 'now') AS INTEGER) * 1000
 WHERE recipient_kind = 'bot'
   AND status = 'working'
   AND EXISTS (
     SELECT 1
       FROM session s
       JOIN bot b ON lower(b.id) = lower(s.profile)
      WHERE lower(b.runtime) != lower(s.runtime)
        AND lower(inbox.recipient_id) = lower(s.profile)
   );

UPDATE session
   SET runtime = (SELECT lower(b.runtime) FROM bot b WHERE lower(b.id) = lower(session.profile)),
       agent_session = NULL,
       run = NULL,
       model = (SELECT NULLIF(b.model, '') FROM bot b WHERE lower(b.id) = lower(session.profile)),
       effort = (SELECT NULLIF(b.effort, '') FROM bot b WHERE lower(b.id) = lower(session.profile)),
       phase = CASE
                 WHEN json_extract(phase, '$._tag') = 'working' THEN '{"_tag":"resting"}'
                 ELSE phase
               END,
       pending_action = CASE
                          WHEN json_extract(phase, '$._tag') = 'working' THEN NULL
                          ELSE pending_action
                        END,
       pending_request_id = CASE
                              WHEN json_extract(phase, '$._tag') = 'working' THEN NULL
                              ELSE pending_request_id
                            END
 WHERE profile IS NOT NULL
   AND EXISTS (
     SELECT 1 FROM bot b
      WHERE lower(b.id) = lower(session.profile)
        AND lower(b.runtime) != lower(session.runtime)
   );

-- 4. Clear retired run pointer and reconcile permission_mode <-> policy.permissionMode.
UPDATE session
   SET run = NULL
 WHERE run IS NOT NULL;

UPDATE session
   SET policy = json_set(policy, '$.permissionMode', permission_mode)
 WHERE permission_mode IS NOT NULL
   AND permission_mode != ''
   AND coalesce(json_extract(policy, '$.permissionMode'), '') != permission_mode;

UPDATE session
   SET permission_mode = json_extract(policy, '$.permissionMode')
 WHERE (permission_mode IS NULL OR permission_mode = '')
   AND coalesce(json_extract(policy, '$.permissionMode'), '') != '';

-- 5. Upgrade Bot-bound channel sessions stuck on legacy plan default to acceptEdits.
UPDATE session
   SET permission_mode = 'acceptEdits',
       policy = json_set(policy, '$.permissionMode', 'acceptEdits')
 WHERE profile IS NOT NULL
   AND (owner_type = 'channel' OR controller = 'channel')
   AND permission_mode = 'plan';

COMMIT;
SQL

  print_counts "$db" "after"
done
