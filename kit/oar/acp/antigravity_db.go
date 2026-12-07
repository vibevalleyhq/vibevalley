package acp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

const (
	StepTypeErrorMessage   int64 = 17
	StepTypeInvokeSubagent int64 = 127
	MaxInvokedChildren           = 16

	maxCachedConns       = 16
	payloadScanLimit     = 16 * 1024
	subagentPayloadLimit = 32 * 1024
	subagentTextCap      = 4_000
	sqliteBusyTimeoutMs  = 100
)

// SilentError describes an upstream error written only to Antigravity's SQLite
// conversation sidecar (`step_type = 17`) while stdout returned `end_turn`.
type SilentError struct {
	Message                  string
	StatusCode               *uint16
	QuotaExhausted           bool
	RetryHint                *string
	InvalidThinkingSignature bool
}

// InvokedSubagent describes a `step_type = 127` (`INVOKE_SUBAGENT`) record from the DB.
type InvokedSubagent struct {
	StepIdx        int64
	Status         int64
	Role           *string
	Prompt         *string
	ConversationID *string
	LogURI         *string
}

// IsSafeSegment validates that a single filesystem path segment contains no traversal or separators.
func IsSafeSegment(segment string) bool {
	return segment != "" &&
		segment != "." &&
		!strings.Contains(segment, "/") &&
		!strings.Contains(segment, "\\") &&
		!strings.ContainsRune(segment, 0) &&
		!strings.Contains(segment, "..")
}

// BaseDataDir resolves `<geminiDir>/<appDataDir>` while rejecting NUL bytes and `..` components.
func BaseDataDir(geminiDir, appDataDir string) (string, bool) {
	if appDataDir == "" || strings.ContainsRune(appDataDir, 0) {
		return "", false
	}
	for _, part := range strings.Split(filepath.ToSlash(appDataDir), "/") {
		if part == ".." {
			return "", false
		}
	}
	if filepath.IsAbs(appDataDir) {
		return filepath.Clean(appDataDir), true
	}
	return filepath.Join(geminiDir, appDataDir), true
}

// CheckNonSymlinkChain walks every path segment under base, verifying each segment is
// traversal-safe and is a real non-symlink filesystem entry via os.Lstat.
func CheckNonSymlinkChain(base string, segments []string, expectFile bool) (string, bool) {
	current := base
	for idx, seg := range segments {
		if !IsSafeSegment(seg) {
			return "", false
		}
		current = filepath.Join(current, seg)
		info, err := os.Lstat(current)
		if err != nil {
			return "", false
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", false
		}
		isLast := idx+1 == len(segments)
		if isLast && expectFile {
			if !info.Mode().IsRegular() {
				return "", false
			}
		} else if !info.IsDir() {
			return "", false
		}
	}
	return current, true
}

// ConversationDBPath resolves `<geminiDir>/<appDataDir>/conversations/<sessionID>.db`.
func ConversationDBPath(sessionID, geminiDir, appDataDir string) (string, bool) {
	if !IsSafeSegment(sessionID) {
		return "", false
	}
	base, ok := BaseDataDir(geminiDir, appDataDir)
	if !ok {
		return "", false
	}
	return filepath.Join(base, "conversations", sessionID+".db"), true
}

// safeDBIdentity returns fileIdentity only when the DB file and its parent directory
// are real non-symlink filesystem entries.
func safeDBIdentity(path string) (fileIdentity, bool) {
	parent := filepath.Dir(path)
	pInfo, err := os.Lstat(parent)
	if err != nil || pInfo.Mode()&os.ModeSymlink != 0 || !pInfo.IsDir() {
		return fileIdentity{}, false
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fileIdentity{}, false
	}
	return identityFromFileInfo(info)
}

type cachedSQLiteConn struct {
	identity fileIdentity
	db       *sql.DB
	lastUsed uint64
}

type sqliteConnCache struct {
	mu      sync.Mutex
	entries map[string]cachedSQLiteConn
	clock   uint64
}

var (
	globalDBCache = &sqliteConnCache{
		entries: make(map[string]cachedSQLiteConn),
	}
	readonlyOpenMu     sync.Mutex
	readonlyOpenCounts = make(map[string]int)
)

func recordReadonlyOpen(path string) {
	readonlyOpenMu.Lock()
	readonlyOpenCounts[path]++
	readonlyOpenMu.Unlock()
}

func readonlyOpenCount(path string) int {
	readonlyOpenMu.Lock()
	defer readonlyOpenMu.Unlock()
	return readonlyOpenCounts[path]
}

func (c *sqliteConnCache) take(path string, id fileIdentity) (*sql.DB, bool) {
	c.mu.Lock()
	entry, ok := c.entries[path]
	if ok {
		delete(c.entries, path)
	}
	c.mu.Unlock()
	if !ok {
		return nil, false
	}
	if entry.identity != id {
		_ = entry.db.Close()
		return nil, false
	}
	return entry.db, true
}

func (c *sqliteConnCache) put(path string, id fileIdentity, db *sql.DB) {
	var evicted *sql.DB
	c.mu.Lock()
	c.clock++
	stamp := c.clock
	if existing, ok := c.entries[path]; ok {
		evicted = existing.db
	} else if len(c.entries) >= maxCachedConns {
		oldestKey := ""
		var oldestStamp uint64
		first := true
		for k, v := range c.entries {
			if first || v.lastUsed < oldestStamp {
				oldestKey = k
				oldestStamp = v.lastUsed
				first = false
			}
		}
		if oldestKey != "" {
			evicted = c.entries[oldestKey].db
			delete(c.entries, oldestKey)
		}
	}
	c.entries[path] = cachedSQLiteConn{
		identity: id,
		db:       db,
		lastUsed: stamp,
	}
	c.mu.Unlock()
	if evicted != nil {
		_ = evicted.Close()
	}
}

func buildReadonlySQLiteDSN(path string) string {
	clean := filepath.ToSlash(path)
	u := &url.URL{
		Scheme: "file",
		Path:   clean,
	}
	return fmt.Sprintf("%s?mode=ro&_pragma=busy_timeout(%d)&_pragma=query_only(ON)", u.String(), sqliteBusyTimeoutMs)
}

func openReadonlyDB(ctx context.Context, path string) (*sql.DB, fileIdentity, bool) {
	before, ok := safeDBIdentity(path)
	if !ok {
		return nil, fileIdentity{}, false
	}
	recordReadonlyOpen(path)
	db, err := sql.Open("sqlite", buildReadonlySQLiteDSN(path))
	if err != nil {
		return nil, fileIdentity{}, false
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fileIdentity{}, false
	}
	after, ok := safeDBIdentity(path)
	if !ok || before != after {
		_ = db.Close()
		return nil, fileIdentity{}, false
	}
	return db, before, true
}

func withReadonlyConn[T any](ctx context.Context, path string, query func(db *sql.DB) (T, error)) (T, bool) {
	var zero T
	id, ok := safeDBIdentity(path)
	if !ok {
		return zero, false
	}
	db, fromCache := globalDBCache.take(path, id)
	if !fromCache {
		var opened bool
		db, id, opened = openReadonlyDB(ctx, path)
		if !opened {
			return zero, false
		}
	}
	val, err := query(db)
	if err == nil {
		after, okAfter := safeDBIdentity(path)
		if !okAfter || after != id {
			_ = db.Close()
			return zero, false
		}
		globalDBCache.put(path, id, db)
		return val, true
	}
	_ = db.Close()
	if !fromCache {
		return zero, false
	}
	fresh, freshID, opened := openReadonlyDB(ctx, path)
	if !opened {
		return zero, false
	}
	val, err = query(fresh)
	if err != nil {
		_ = fresh.Close()
		return zero, false
	}
	after, okAfter := safeDBIdentity(path)
	if !okAfter || after != freshID {
		_ = fresh.Close()
		return zero, false
	}
	globalDBCache.put(path, freshID, fresh)
	return val, true
}

// nullableBytes scans SQLite BLOB or TEXT columns into a typed byte slice.
type nullableBytes struct {
	data  []byte
	valid bool
}

func (n *nullableBytes) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		n.data = nil
		n.valid = false
		return nil
	case []byte:
		cp := make([]byte, len(v))
		copy(cp, v)
		n.data = cp
		n.valid = true
		return nil
	case string:
		n.data = []byte(v)
		n.valid = true
		return nil
	default:
		n.data = nil
		n.valid = false
		return nil
	}
}

// LatestStepIndex returns `COALESCE(MAX(idx), -1)` from the `steps` table, or ok=false on error.
func LatestStepIndex(ctx context.Context, path string) (int64, bool) {
	return withReadonlyConn(ctx, path, func(db *sql.DB) (int64, error) {
		var idx int64
		err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(idx), -1) FROM steps").Scan(&idx)
		return idx, err
	})
}

type silentStepRow struct {
	found        bool
	stepType     int64
	stepPayload  nullableBytes
	errorDetails nullableBytes
}

// DetectSilentError inspects the latest step with `idx > afterIdx` and returns a SilentError
// if that step is `step_type = 17` (`CORTEX_STEP_TYPE_ERROR_MESSAGE`).
func DetectSilentError(ctx context.Context, path string, afterIdx int64) *SilentError {
	var row silentStepRow
	for attempt := 0; attempt < 3; attempt++ {
		queried, ok := withReadonlyConn(ctx, path, func(db *sql.DB) (silentStepRow, error) {
			var r silentStepRow
			err := db.QueryRowContext(
				ctx,
				"SELECT step_type, step_payload, error_details FROM steps WHERE idx > ?1 ORDER BY idx DESC LIMIT 1",
				afterIdx,
			).Scan(&r.stepType, &r.stepPayload, &r.errorDetails)
			if errors.Is(err, sql.ErrNoRows) {
				return silentStepRow{found: false}, nil
			}
			if err != nil {
				return silentStepRow{}, err
			}
			r.found = true
			return r, nil
		})
		if !ok {
			return nil
		}
		if queried.found {
			row = queried
			break
		}
		if attempt < 2 {
			timer := time.NewTimer(25 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
		}
	}
	if !row.found || row.stepType != StepTypeErrorMessage {
		return nil
	}
	combined := make([]byte, 0, 512)
	for _, field := range []nullableBytes{row.errorDetails, row.stepPayload} {
		if len(combined) >= payloadScanLimit {
			break
		}
		if field.valid && len(field.data) > 0 {
			rem := payloadScanLimit - len(combined)
			take := len(field.data)
			if take > rem {
				take = rem
			}
			if len(combined) > 0 && take > 0 {
				combined = append(combined, '\n')
			}
			combined = append(combined, field.data[:take]...)
		}
	}
	parsed := ParseErrorPayload(combined)
	return &parsed
}

func sanitizePayload(data []byte) string {
	if len(data) > payloadScanLimit {
		data = data[:payloadScanLimit]
	}
	var out strings.Builder
	out.Grow(len(data))
	lastSpace := false
	lastNewline := false
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		data = data[size:]
		if r == '\n' || r == '\r' {
			if !lastNewline {
				out.WriteByte('\n')
				lastNewline = true
			}
			lastSpace = false
		} else if r == '\t' || r == ' ' || unicode.IsControl(r) || r == utf8.RuneError {
			if !lastSpace && !lastNewline {
				out.WriteByte(' ')
				lastSpace = true
			}
		} else {
			out.WriteRune(r)
			lastSpace = false
			lastNewline = false
		}
	}
	return out.String()
}

var (
	reErrorTuple = regexp.MustCompile(`Error\s+(\d{3})\s*,\s*Message:\s*([^\n]+?)(?:,\s*Status:\s*([A-Z0-9_]+))?(?:\n|$)`)
	reStatusCode = regexp.MustCompile(`STATUS\s*\(\s*code\s+(\d{3})\s*\)\s*:\s*([^\n]+)`)
	reRetryHint  = regexp.MustCompile(`(?:quotaResetTimeStamp|quotaResetDelay|retryDelay)["':=\s]+([0-9A-Za-z:\-.+]+)`)
)

// ParseErrorPayload extracts structured HTTP status, quota exhaustion, thinking-signature,
// and retry-hint metadata from raw `step_type = 17` SQLite bytes.
func ParseErrorPayload(data []byte) SilentError {
	text := sanitizePayload(data)
	var statusCode *uint16
	extractedMsg := ""
	extractedStatus := ""

	if m := reErrorTuple.FindStringSubmatch(text); m != nil {
		if code, err := strconv.ParseUint(m[1], 10, 16); err == nil {
			c := uint16(code)
			statusCode = &c
		}
		extractedMsg = strings.TrimSpace(m[2])
		if len(m) > 3 {
			extractedStatus = strings.TrimSpace(m[3])
		}
	} else if m := reStatusCode.FindStringSubmatch(text); m != nil {
		if code, err := strconv.ParseUint(m[1], 10, 16); err == nil {
			c := uint16(code)
			statusCode = &c
		}
		extractedMsg = strings.TrimSpace(m[2])
	}

	quotaExhausted := strings.Contains(text, "QUOTA_EXHAUSTED") || strings.Contains(text, "reason:QUOTA_EXHAUSTED")
	invalidThinkingSig := strings.Contains(text, "INVALID_THINKING_SIGNATURE") || strings.Contains(strings.ToLower(text), "invalid thinking signature")

	var retryHint *string
	if m := reRetryHint.FindStringSubmatch(text); m != nil {
		if h := strings.TrimSpace(m[1]); h != "" {
			retryHint = &h
		}
	}

	message := extractedMsg
	if message == "" {
		switch {
		case invalidThinkingSig:
			message = "INVALID_THINKING_SIGNATURE: upstream rejected thinking signature"
		case quotaExhausted:
			message = "QUOTA_EXHAUSTED: model quota exhausted"
		default:
			for _, line := range strings.Split(text, "\n") {
				trimmed := strings.TrimSpace(line)
				if len(trimmed) >= 8 {
					runes := []rune(trimmed)
					if len(runes) > 240 {
						runes = runes[:240]
					}
					message = string(runes)
					break
				}
			}
			if message == "" {
				message = "Antigravity reported an upstream error"
			}
		}
	}

	if statusCode != nil {
		codeStr := strconv.FormatUint(uint64(*statusCode), 10)
		if !strings.Contains(message, codeStr) {
			message = fmt.Sprintf("HTTP %d: %s", *statusCode, message)
		}
	}
	if extractedStatus != "" && !strings.Contains(message, extractedStatus) {
		message += fmt.Sprintf(" (%s)", extractedStatus)
	}
	if quotaExhausted && !strings.Contains(message, "QUOTA_EXHAUSTED") {
		message += " [QUOTA_EXHAUSTED]"
	}
	if invalidThinkingSig && !strings.Contains(message, "INVALID_THINKING_SIGNATURE") {
		message += " [INVALID_THINKING_SIGNATURE]"
	}
	if retryHint != nil && !strings.Contains(message, *retryHint) {
		message += fmt.Sprintf(" (retry: %s)", *retryHint)
	}

	return SilentError{
		Message:                  message,
		StatusCode:               statusCode,
		QuotaExhausted:           quotaExhausted,
		RetryHint:                retryHint,
		InvalidThinkingSignature: invalidThinkingSig,
	}
}

// ---- `step_type = 127` (`INVOKE_SUBAGENT`) sidecar inspection ---------------

func decodeVarint(data []byte, pos *int) (uint64, bool) {
	var out uint64
	var shift uint
	for *pos < len(data) && shift < 64 {
		b := data[*pos]
		*pos++
		out |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return out, true
		}
		shift += 7
	}
	return 0, false
}

type wireField struct {
	fieldNumber uint32
	slice       []byte
}

func parseWireFields(data []byte) ([]wireField, bool) {
	pos := 0
	var lenFields []wireField
	for pos < len(data) {
		tag, ok := decodeVarint(data, &pos)
		if !ok {
			return nil, false
		}
		fieldNum64 := tag >> 3
		if fieldNum64 == 0 || fieldNum64 > uint64(^uint32(0)) {
			return nil, false
		}
		fieldNumber := uint32(fieldNum64)
		wireType := tag & 0x07
		switch wireType {
		case 0:
			if _, ok := decodeVarint(data, &pos); !ok {
				return nil, false
			}
		case 1:
			if pos+8 > len(data) {
				return nil, false
			}
			pos += 8
		case 2:
			length64, ok := decodeVarint(data, &pos)
			if !ok || length64 > uint64(len(data)-pos) {
				return nil, false
			}
			end := pos + int(length64)
			lenFields = append(lenFields, wireField{fieldNumber: fieldNumber, slice: data[pos:end]})
			pos = end
		case 5:
			if pos+4 > len(data) {
				return nil, false
			}
			pos += 4
		default:
			return nil, false
		}
	}
	return lenFields, true
}

func isPrintableUTF8(data []byte) (string, bool) {
	if len(data) == 0 || !utf8.Valid(data) {
		return "", false
	}
	s := string(data)
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return "", false
		}
	}
	return s, true
}

type protoStringField struct {
	fieldNumber uint32
	text        string
}

func collectProtoStrings(data []byte, depth int, out *[]protoStringField, nodes *int) bool {
	if depth > 4 || *nodes >= 256 {
		return false
	}
	fields, ok := parseWireFields(data)
	if !ok {
		return false
	}
	startLen := len(*out)
	for _, f := range fields {
		if *nodes >= 256 {
			break
		}
		*nodes++
		if len(f.slice) == 0 {
			continue
		}
		_, printable := isPrintableUTF8(f.slice)
		if depth < 4 && (f.slice[0] == 0x0a || !printable) {
			before := len(*out)
			if collectProtoStrings(f.slice, depth+1, out, nodes) && len(*out) > before {
				continue
			}
			*out = (*out)[:before]
		}
		if text, ok := isPrintableUTF8(f.slice); ok {
			trimmed := strings.TrimSpace(text)
			if trimmed != "" {
				*out = append(*out, protoStringField{fieldNumber: f.fieldNumber, text: trimmed})
			}
		}
	}
	return len(*out) > startLen
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		b := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if b != '-' {
				return false
			}
		} else if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')) {
			return false
		}
	}
	return true
}

func looksLikeLogURI(s string) bool {
	return strings.Contains(s, "/.system_generated/logs/") || strings.HasSuffix(s, "/transcript.jsonl") || strings.HasSuffix(s, "transcript.jsonl")
}

func conversationIDFromLogURI(uri string) (string, bool) {
	cleaned := strings.TrimPrefix(uri, "file://")
	_, afterBrain, ok := strings.Cut(cleaned, "/brain/")
	if !ok {
		return "", false
	}
	id, _, _ := strings.Cut(afterBrain, "/")
	if !IsSafeSegment(id) {
		return "", false
	}
	return id, true
}

func clampRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "…"
}

// ParseSubagentPayload decodes a JSON or protobuf `step_type = 127` payload into InvokedSubagent.
func ParseSubagentPayload(stepIdx, status int64, payload []byte) *InvokedSubagent {
	if len(payload) > subagentPayloadLimit {
		payload = payload[:subagentPayloadLimit]
	}
	if len(payload) == 0 {
		return nil
	}
	// JSON fallback in case a payload is stored in JSON format.
	if obj := decodeJSONObj(json.RawMessage(payload)); obj != nil {
		pick := func(keys ...string) *string {
			if s, ok := firstNonEmptyStr(obj, keys...); ok {
				return &s
			}
			return nil
		}
		logURI := pick("logUri", "log_uri", "transcriptPath", "transcript_path")
		convID := pick("conversationId", "conversation_id", "sessionId", "session_id")
		if convID != nil && !IsSafeSegment(*convID) {
			convID = nil
		}
		if convID == nil && logURI != nil {
			if id, ok := conversationIDFromLogURI(*logURI); ok {
				convID = &id
			}
		}
		role := pick("role", "agentType", "agent_type", "name", "subagentType")
		var prompt *string
		if p := pick("prompt", "task", "instructions", "description"); p != nil {
			clamped := clampRunes(*p, subagentTextCap)
			prompt = &clamped
		}
		if role == nil && prompt == nil && convID == nil && logURI == nil {
			return nil
		}
		return &InvokedSubagent{
			StepIdx:        stepIdx,
			Status:         status,
			Role:           role,
			Prompt:         prompt,
			ConversationID: convID,
			LogURI:         logURI,
		}
	}

	var stringsList []protoStringField
	nodes := 0
	if !collectProtoStrings(payload, 0, &stringsList, &nodes) {
		return nil
	}

	var logURI *string
	var convID *string
	var candidates []protoStringField
	for _, sf := range stringsList {
		if logURI == nil && looksLikeLogURI(sf.text) {
			t := sf.text
			logURI = &t
		} else if convID == nil && looksLikeUUID(sf.text) {
			t := sf.text
			convID = &t
		} else if !strings.HasPrefix(sf.text, "file://") && !strings.HasPrefix(sf.text, "/") {
			candidates = append(candidates, sf)
		}
	}
	if convID == nil && logURI != nil {
		if id, ok := conversationIDFromLogURI(*logURI); ok {
			convID = &id
		}
	}

	var role *string
	var prompt *string
	if len(candidates) >= 2 {
		roleIdx := -1
		roleLen := 0
		for i, c := range candidates {
			if !strings.ContainsRune(c.text, '\n') {
				cnt := utf8.RuneCountInString(c.text)
				if cnt <= 80 && (roleIdx == -1 || cnt < roleLen) {
					roleIdx = i
					roleLen = cnt
				}
			}
		}
		if roleIdx >= 0 {
			r := candidates[roleIdx].text
			role = &r
		}
		promptIdx := -1
		promptLen := -1
		for i, c := range candidates {
			if i == roleIdx {
				continue
			}
			cnt := utf8.RuneCountInString(c.text)
			if promptIdx == -1 || cnt > promptLen {
				promptIdx = i
				promptLen = cnt
			}
		}
		if promptIdx >= 0 {
			p := clampRunes(candidates[promptIdx].text, subagentTextCap)
			prompt = &p
		}
	} else if len(candidates) == 1 {
		single := candidates[0].text
		if !strings.ContainsRune(single, '\n') && !strings.ContainsRune(single, ' ') && utf8.RuneCountInString(single) <= 64 {
			role = &single
		} else {
			p := clampRunes(single, subagentTextCap)
			prompt = &p
		}
	}

	if role == nil && prompt == nil && convID == nil && logURI == nil {
		return nil
	}
	return &InvokedSubagent{
		StepIdx:        stepIdx,
		Status:         status,
		Role:           role,
		Prompt:         prompt,
		ConversationID: convID,
		LogURI:         logURI,
	}
}

type rawSubagentRow struct {
	idx     int64
	status  int64
	payload nullableBytes
}

// ListInvokedSubagents reads recent `step_type = 127` entries from a conversation DB read-only.
func ListInvokedSubagents(ctx context.Context, path string, limit int) []InvokedSubagent {
	capVal := limit
	if capVal <= 0 || capVal > MaxInvokedChildren {
		capVal = MaxInvokedChildren
	}
	rows, ok := withReadonlyConn(ctx, path, func(db *sql.DB) ([]rawSubagentRow, error) {
		sqlRows, err := db.QueryContext(
			ctx,
			"SELECT idx, status, step_payload FROM steps WHERE step_type = ?1 ORDER BY idx DESC LIMIT ?2",
			StepTypeInvokeSubagent,
			int64(capVal),
		)
		if err != nil {
			return nil, err
		}
		defer sqlRows.Close()
		var list []rawSubagentRow
		for sqlRows.Next() {
			var r rawSubagentRow
			if err := sqlRows.Scan(&r.idx, &r.status, &r.payload); err != nil {
				continue
			}
			list = append(list, r)
		}
		if err := sqlRows.Err(); err != nil {
			return nil, err
		}
		return list, nil
	})
	if !ok {
		return nil
	}
	out := make([]InvokedSubagent, 0, len(rows))
	for _, r := range rows {
		if !r.payload.valid {
			continue
		}
		if entry := ParseSubagentPayload(r.idx, r.status, r.payload.data); entry != nil {
			out = append(out, *entry)
		}
	}
	return out
}
