package acp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	StepTypeErrorMessage   int64 = 17
	StepTypeInvokeSubagent int64 = 127
	MaxInvokedChildren           = 16

	maxCachedConns       = 16
	payloadScanLimit     = 16 * 1024
	errorProtoScanLimit  = 64 * 1024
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
	if slices.Contains(strings.Split(filepath.ToSlash(appDataDir), "/"), "..") {
		return "", false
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
	for attempt := range 3 {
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
	blobs := make([][]byte, 0, 2)
	for _, field := range []nullableBytes{row.errorDetails, row.stepPayload} {
		if !field.valid || len(field.data) == 0 {
			continue
		}
		data := field.data
		if len(data) > errorProtoScanLimit {
			data = data[:errorProtoScanLimit]
		}
		blobs = append(blobs, data)
	}
	parsed := parseErrorBlobs(blobs...)
	return &parsed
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
	for i := range 36 {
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

const (
	FieldTextLimit   = 8 * 1024
	PayloadByteLimit = 64 * 1024
	PayloadNodeLimit = 512
)

// ---- Tool payload normalization & truncation --------------------------------

var dataImageRE = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+(?:;base64)?,[A-Za-z0-9+/=_%-]+`)

func stripInlineDataImages(text string) string {
	if !strings.Contains(text, "data:image/") {
		return text
	}
	return dataImageRE.ReplaceAllString(text, "[inline image omitted]")
}

func truncateUTF8Head(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	const suffix = "\n...[truncated]"
	if maxBytes <= len(suffix) {
		end := maxBytes
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		return text[:end]
	}
	end := maxBytes - len(suffix)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + suffix
}

func truncateUTF8Tail(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	const prefix = "...[truncated]\n"
	if maxBytes <= len(prefix) {
		start := max(len(text)-maxBytes, 0)
		for start < len(text) && !utf8.RuneStart(text[start]) {
			start++
		}
		return text[start:]
	}
	start := len(text) - (maxBytes - len(prefix))
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return prefix + text[start:]
}

func canonicalToolKey(key string) string {
	switch key {
	case "CommandLine", "command_line", "commandLine", "command":
		return "command"
	case "Cwd", "WorkingDirectory", "working_dir", "workingDir", "cwd":
		return "cwd"
	case "combinedOutput", "combined_output":
		return "output"
	case "exitCode", "exit_code":
		return "exitCode"
	default:
		return key
	}
}

func preferTailKey(key string) bool {
	switch key {
	case "output", "stdout", "stderr", "combinedOutput", "combined_output":
		return true
	default:
		return false
	}
}

type payloadBudget struct {
	nodes int
	bytes int
}

func newPayloadBudget() payloadBudget {
	return payloadBudget{
		nodes: PayloadNodeLimit,
		bytes: PayloadByteLimit,
	}
}

func (b *payloadBudget) takeNode() bool {
	if b.nodes <= 0 {
		return false
	}
	b.nodes--
	return true
}

func (b *payloadBudget) takeBytes(amount int) bool {
	if amount > b.bytes {
		return false
	}
	b.bytes -= amount
	return true
}

var truncatedJSONString = json.RawMessage(`"...[truncated]"`)

func normalizeValue(raw json.RawMessage, key string, budget *payloadBudget) json.RawMessage {
	if !budget.takeNode() {
		return truncatedJSONString
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage("null")
	}
	switch trimmed[0] {
	case 't', 'f':
		return cloneRaw(trimmed)
	case '"':
		s, ok := decodeJSONString(trimmed)
		if !ok {
			return json.RawMessage("null")
		}
		cleaned := stripInlineDataImages(s)
		limit := min(budget.bytes, FieldTextLimit)
		var capped string
		if preferTailKey(key) {
			capped = truncateUTF8Tail(cleaned, limit)
		} else {
			capped = truncateUTF8Head(cleaned, limit)
		}
		if len(capped) >= budget.bytes {
			budget.bytes = 0
		} else {
			budget.bytes -= len(capped)
		}
		return mustMarshalJSON(capped)
	case '[':
		items := decodeJSONArray(trimmed)
		capHint := min(budget.nodes, len(items))
		out := make([]json.RawMessage, 0, capHint)
		for _, item := range items {
			if budget.nodes == 0 || budget.bytes == 0 {
				out = append(out, truncatedJSONString)
				break
			}
			out = append(out, normalizeValue(item, "", budget))
		}
		return mustMarshalJSON(out)
	case '{':
		pairs, ok := decodeOrderedJSONObj(trimmed)
		if !ok {
			return json.RawMessage("{}")
		}
		// Canonicalize keys, keeping explicit canonical keys over aliases.
		canonical := make([]orderedKV, 0, len(pairs))
		for _, kv := range pairs {
			target := canonicalToolKey(kv.Key)
			idx := -1
			for i := range canonical {
				if canonical[i].Key == target {
					idx = i
					break
				}
			}
			if idx >= 0 {
				if kv.Key == target {
					canonical[idx].Val = kv.Val
				}
			} else {
				canonical = append(canonical, orderedKV{Key: target, Val: kv.Val})
			}
		}
		var outputVal json.RawMessage
		hasOutput := false
		for _, kv := range canonical {
			if kv.Key == "output" {
				outputVal = kv.Val
				hasOutput = true
				break
			}
		}
		out := make([]orderedKV, 0, len(canonical))
		for _, kv := range canonical {
			if kv.Key == "formatted_output" && hasOutput && jsonCanonicalEqual(kv.Val, outputVal) {
				continue
			}
			if budget.nodes == 0 || budget.bytes == 0 {
				out = append(out, orderedKV{Key: "_truncated", Val: json.RawMessage("true")})
				break
			}
			_ = budget.takeBytes(len(kv.Key) + 4)
			norm := normalizeValue(kv.Val, kv.Key, budget)
			out = append(out, orderedKV{Key: kv.Key, Val: norm})
		}
		return encodeOrderedJSONObj(out)
	default:
		// Number
		_ = budget.takeBytes(16)
		return cloneRaw(trimmed)
	}
}

func normalizeToolInput(raw json.RawMessage, kind string) json.RawMessage {
	budget := newPayloadBudget()
	normalized := normalizeValue(raw, "", &budget)
	if kind != "" {
		if isJSONNull(normalized) {
			return mustMarshalJSON(struct {
				Kind string `json:"kind"`
			}{Kind: kind})
		}
		if pairs, ok := decodeOrderedJSONObj(normalized); ok {
			hasKind := false
			for _, kv := range pairs {
				if kv.Key == "kind" {
					hasKind = true
					break
				}
			}
			if !hasKind {
				pairs = append(pairs, orderedKV{Key: "kind", Val: mustMarshalJSON(kind)})
				return encodeOrderedJSONObj(pairs)
			}
		}
	}
	return normalized
}

func normalizeToolText(text string, kind string) string {
	cleaned := stripInlineDataImages(text)
	if kind == "execute" {
		return truncateUTF8Tail(cleaned, FieldTextLimit)
	}
	return truncateUTF8Head(cleaned, FieldTextLimit)
}

func normalizeToolOutput(raw json.RawMessage, kind string) (string, bool) {
	if isJSONNull(raw) {
		return "", false
	}
	if s, ok := decodeJSONString(raw); ok {
		return normalizeToolText(s, kind), true
	}
	budget := newPayloadBudget()
	normalized := normalizeValue(raw, "", &budget)
	if out, ok := strOf(normalized, "output"); ok {
		return out, true
	}
	serialized := string(normalized)
	if len(serialized) > PayloadByteLimit {
		return truncateUTF8Head(serialized, PayloadByteLimit), true
	}
	return serialized, true
}

// ---- Background / schedule continuation tracking ----------------------------

// BackgroundTracker tracks open non-daemon execute, schedule, and async child tool calls
// so Antigravity turns stay open until detached continuation completes.
type BackgroundTracker struct {
	open map[string]struct{}
}

func isDaemonInput(rawInput json.RawMessage) bool {
	obj := decodeJSONObj(rawInput)
	if obj == nil {
		return false
	}
	for _, k := range []string{"IsDaemon", "isDaemon", "is_daemon"} {
		if b, ok := decodeJSONBool(obj[k]); ok && b {
			return true
		}
	}
	return false
}

func isScheduleTitle(title string) bool {
	lower := strings.ToLower(title)
	return lower == "schedule" || strings.HasPrefix(lower, "run schedule") || strings.HasPrefix(lower, "running schedule")
}

func isAsyncChildTool(title string) bool {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return false
	}
	afterColon := trimmed
	if _, after, ok := strings.CutLast(trimmed, ":"); ok {
		afterColon = after
	}
	bare := afterColon
	if idx := strings.LastIndexByte(afterColon, '.'); idx >= 0 {
		bare = afterColon[idx+1:]
	}
	switch strings.ToLower(strings.TrimSpace(bare)) {
	case "invoke_subagent", "start_subagent", "run_workflow", "swarm_wait":
		return true
	default:
		return false
	}
}

// OnToolUpdate absorbs one tool_call / tool_call_update status transition.
func (t *BackgroundTracker) OnToolUpdate(id, title, kind string, rawInput json.RawMessage, status string) {
	if status == "completed" || status == "failed" || status == "cancelled" {
		if t.open != nil {
			delete(t.open, id)
		}
		return
	}
	daemon := isDaemonInput(rawInput)
	trackable := (!daemon && (kind == "execute" || isScheduleTitle(title))) || isAsyncChildTool(title)
	if trackable {
		if t.open == nil {
			t.open = make(map[string]struct{})
		}
		t.open[id] = struct{}{}
	}
}

// HasOpen reports whether any background continuation tool is currently active.
func (t *BackgroundTracker) HasOpen() bool {
	return len(t.open) > 0
}

// Clear resets all tracked background tools.
func (t *BackgroundTracker) Clear() {
	clear(t.open)
}

// ---- Swarm & subagent ACP tool-call -> EventKind::Subagent* tracker ---------

type childToolKind uint8

const (
	childToolSwarm childToolKind = iota + 1
	childToolInvokeSubagent
	childToolSwarmWait
	childToolPostMessage
	childToolPassiveSignal
)

type childCallState struct {
	tool         childToolKind
	input        json.RawMessage
	emittedStart bool
	emittedEnd   bool
}

// ChildActivityTracker maps Antigravity ACP `tool_call` / `tool_call_update` frames
// for `/swarm` and `invoke_subagent` tools into structured `EventSubagent*` events.
type ChildActivityTracker struct {
	calls map[string]*childCallState
}

func classifyChildTool(title string) (childToolKind, bool) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return 0, false
	}
	afterColon := trimmed
	if _, after, ok := strings.CutLast(trimmed, ":"); ok {
		afterColon = after
	}
	bare := afterColon
	if idx := strings.LastIndexByte(afterColon, '.'); idx >= 0 {
		bare = afterColon[idx+1:]
	}
	switch strings.ToLower(strings.TrimSpace(bare)) {
	case "swarm":
		return childToolSwarm, true
	case "invoke_subagent", "start_subagent":
		return childToolInvokeSubagent, true
	case "swarm_wait":
		return childToolSwarmWait, true
	case "post_message":
		return childToolPostMessage, true
	case "read_board", "define_subagent":
		return childToolPassiveSignal, true
	default:
		return 0, false
	}
}

func firstNonEmptyStr(obj jsonObj, keys ...string) (string, bool) {
	for _, k := range keys {
		if s, ok := getObjString(obj, k); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed, true
			}
		}
	}
	return "", false
}

func childOutputSummary(update json.RawMessage) *string {
	obj := decodeJSONObj(update)
	if obj == nil {
		return nil
	}
	if arr := decodeJSONArray(obj["content"]); arr != nil {
		var texts []string
		for _, item := range arr {
			s, ok := strOf(item, "text")
			if !ok {
				if cRaw, okPtr := jsonPointer(item, "/content/text"); okPtr {
					s, ok = decodeJSONString(cRaw)
				}
			}
			if ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					texts = append(texts, trimmed)
				}
			}
		}
		if len(texts) > 0 {
			res := truncateUTF8Head(stripInlineDataImages(strings.Join(texts, "\n")), 512)
			return &res
		}
	}
	if rawOut, ok := obj["rawOutput"]; ok && !isJSONNull(rawOut) {
		if s, ok := decodeJSONString(rawOut); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				res := truncateUTF8Head(stripInlineDataImages(trimmed), 512)
				return &res
			}
		} else if mObj := decodeJSONObj(rawOut); mObj != nil {
			if s, ok := firstNonEmptyStr(mObj, "output", "message", "summary"); ok {
				res := truncateUTF8Head(stripInlineDataImages(s), 512)
				return &res
			}
		}
	}
	return nil
}

// OnToolUpdate absorbs one `tool_call` / `tool_call_update` frame and returns
// `(matchedChildTool, events)`.
func (t *ChildActivityTracker) OnToolUpdate(parentSessionID string, update json.RawMessage) (bool, []core.EventKind) {
	obj := decodeJSONObj(update)
	if obj == nil {
		return false, nil
	}
	callID, ok := getObjString(obj, "toolCallId")
	if !ok || callID == "" {
		return false, nil
	}
	title, _ := getObjString(obj, "title")
	state := t.lookupOrRegisterChildCall(callID, title)
	if state == nil {
		return false, nil
	}
	if rawInput, has := obj["rawInput"]; has && !isEmptyInput(rawInput) {
		state.input = cloneRaw(rawInput)
	}

	status, _ := getObjString(obj, "status")
	terminal := status == "completed" || status == "failed" || status == "cancelled"
	inObj := decodeJSONObj(state.input)
	events := dispatchChildToolUpdate(state, parentSessionID, callID, status, terminal, inObj, update)

	if terminal {
		delete(t.calls, callID)
	}
	return true, events
}

func (t *ChildActivityTracker) lookupOrRegisterChildCall(callID, title string) *childCallState {
	if t.calls == nil {
		t.calls = make(map[string]*childCallState)
	}
	if state, exists := t.calls[callID]; exists {
		return state
	}
	tool, okTool := classifyChildTool(title)
	if !okTool {
		return nil
	}
	state := &childCallState{
		tool:  tool,
		input: json.RawMessage("null"),
	}
	t.calls[callID] = state
	return state
}

func dispatchChildToolUpdate(
	state *childCallState,
	parentSessionID, callID, status string,
	terminal bool,
	inObj jsonObj,
	update json.RawMessage,
) []core.EventKind {
	switch state.tool {
	case childToolSwarm:
		return onSwarmToolUpdate(state, parentSessionID, callID, inObj)
	case childToolInvokeSubagent:
		return onInvokeSubagentUpdate(state, parentSessionID, callID, status, terminal, inObj, update)
	case childToolSwarmWait:
		return onSwarmWaitUpdate(state, parentSessionID, callID, terminal)
	case childToolPostMessage:
		return onPostMessageUpdate(state, callID, inObj)
	case childToolPassiveSignal:
		// Tracked as matched child activity without emitting synthetic events.
		return nil
	default:
		return nil
	}
}

type spawnedSwarmWorker struct {
	name string
	task *string
}

func onSwarmToolUpdate(state *childCallState, parentSessionID, callID string, inObj jsonObj) []core.EventKind {
	action, hasAction := firstNonEmptyStr(inObj, "action")
	if state.emittedStart || !hasAction {
		return nil
	}
	state.emittedStart = true
	switch action {
	case "add":
		return buildSwarmSpawnEvents(parentSessionID, collectSwarmSpawnedWorkers(inObj, callID))
	case "kill":
		if target, okT := firstNonEmptyStr(inObj, "name"); okT {
			return []core.EventKind{{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: target,
				Status:   core.SubagentShutdown,
			}}
		}
	}
	return nil
}

func collectSwarmSpawnedWorkers(inObj jsonObj, callID string) []spawnedSwarmWorker {
	baseName, okName := firstNonEmptyStr(inObj, "name")
	if !okName {
		baseName = callID
	}
	var brief *string
	if b, okB := firstNonEmptyStr(inObj, "brief"); okB {
		trunc := truncateUTF8Head(stripInlineDataImages(b), 1024)
		brief = &trunc
	}
	tasksArr := decodeJSONArray(inObj["tasks"])
	if len(tasksArr) > 0 {
		spawned := make([]spawnedSwarmWorker, 0, len(tasksArr))
		for idx, item := range tasksArr {
			spawned = append(spawned, spawnedSwarmWorker{
				name: fmt.Sprintf("%s-%d", baseName, idx+1),
				task: buildSwarmSliceTask(item, brief),
			})
		}
		return spawned
	}
	count := uint64(1)
	if nVal, okN := decodeJSONUint64(inObj["n"]); okN {
		count = nVal
	}
	if count <= 1 {
		return []spawnedSwarmWorker{{name: baseName, task: brief}}
	}
	limit := min(count, 16)
	spawned := make([]spawnedSwarmWorker, 0, limit)
	for i := uint64(1); i <= limit; i++ {
		spawned = append(spawned, spawnedSwarmWorker{
			name: fmt.Sprintf("%s-%d", baseName, i),
			task: cloneOptionalString(brief),
		})
	}
	return spawned
}

func buildSwarmSliceTask(item json.RawMessage, brief *string) *string {
	sliceTask := ""
	if s, okS := decodeJSONString(item); okS {
		sliceTask = strings.TrimSpace(s)
	}
	switch {
	case sliceTask != "" && brief != nil:
		v := truncateUTF8Head(sliceTask+": "+*brief, 1024)
		return &v
	case sliceTask != "":
		v := sliceTask
		return &v
	case brief != nil:
		v := *brief
		return &v
	default:
		return nil
	}
}

func cloneOptionalString(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}

func buildSwarmSpawnEvents(parentSessionID string, spawned []spawnedSwarmWorker) []core.EventKind {
	events := make([]core.EventKind, 0, len(spawned)*2)
	for _, w := range spawned {
		agentName := w.name
		events = append(events,
			core.EventKind{
				Type:           core.EventSubagentSpawned,
				ParentThreadID: parentSessionID,
				ThreadID:       w.name,
				Task:           w.task,
				AgentName:      &agentName,
			},
			core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: w.name,
				Status:   core.SubagentRunning,
			},
		)
	}
	return events
}

func onInvokeSubagentUpdate(
	state *childCallState,
	parentSessionID, callID, status string,
	terminal bool,
	inObj jsonObj,
	update json.RawMessage,
) []core.EventKind {
	var events []core.EventKind
	hasInput := !isJSONNull(state.input)
	if !state.emittedStart && (hasInput || status == "in_progress" || terminal) {
		state.emittedStart = true
		events = append(events, buildInvokeSubagentStartEvents(parentSessionID, callID, inObj)...)
	}
	if terminal && !state.emittedEnd {
		state.emittedEnd = true
		events = append(events, core.EventKind{
			Type:       core.EventSubagentStatusChanged,
			ThreadID:   callID,
			Status:     subagentTerminalStatus(status),
			MessageOpt: childOutputSummary(update),
		})
	}
	return events
}

func buildInvokeSubagentStartEvents(parentSessionID, callID string, inObj jsonObj) []core.EventKind {
	var agentName *string
	if n, okN := firstNonEmptyStr(inObj, "agent_type", "agentType", "role", "name", "subagent_type"); okN {
		nn := n
		agentName = &nn
	}
	var task *string
	if s, okS := firstNonEmptyStr(inObj, "prompt", "task", "instructions", "description"); okS {
		tt := truncateUTF8Head(stripInlineDataImages(s), 1024)
		task = &tt
	}
	return []core.EventKind{
		{
			Type:           core.EventSubagentSpawned,
			ParentThreadID: parentSessionID,
			ThreadID:       callID,
			Task:           task,
			AgentName:      agentName,
		},
		{
			Type:     core.EventSubagentStatusChanged,
			ThreadID: callID,
			Status:   core.SubagentRunning,
		},
	}
}

func subagentTerminalStatus(status string) core.SubagentStatus {
	switch status {
	case "completed":
		return core.SubagentCompleted
	case "cancelled":
		return core.SubagentInterrupted
	default:
		return core.SubagentErrored
	}
}

func onSwarmWaitUpdate(state *childCallState, parentSessionID, callID string, terminal bool) []core.EventKind {
	if !terminal && !state.emittedStart {
		state.emittedStart = true
		return []core.EventKind{{
			Type:     core.EventSubagentWait,
			ThreadID: parentSessionID,
			CallID:   callID,
			Targets:  []string{"board"},
			Waiting:  true,
		}}
	}
	if terminal && !state.emittedEnd {
		state.emittedEnd = true
		return []core.EventKind{{
			Type:     core.EventSubagentWait,
			ThreadID: parentSessionID,
			CallID:   callID,
			Targets:  []string{"board"},
			Waiting:  false,
		}}
	}
	return nil
}

func onPostMessageUpdate(state *childCallState, callID string, inObj jsonObj) []core.EventKind {
	if state.emittedStart {
		return nil
	}
	text, okT := firstNonEmptyStr(inObj, "text", "message")
	if !okT {
		return nil
	}
	state.emittedStart = true
	return []core.EventKind{{
		Type:     core.EventSubagentMessage,
		ThreadID: "swarm-board",
		TurnID:   callID,
		Text:     truncateUTF8Head(stripInlineDataImages(text), 1024),
	}}
}
