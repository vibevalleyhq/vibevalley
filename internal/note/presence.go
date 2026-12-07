package note

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/core"
)

// DefaultPresenceTTLMS is the default presence inactivity TTL in milliseconds (30 seconds).
const DefaultPresenceTTLMS int64 = 30_000

var presenceMagic = [4]byte{'V', 'V', 'P', 'R'}

const presenceWireVersion byte = 1

type presenceRecord struct {
	timestampMS int64
	deleted     bool
	payload     []byte // JSON-encoded protocol.NotePresence when !deleted
}

// PresenceHub is a pure in-memory real-time presence store with configurable TTL eviction
// (default 30s), monotonic per-key timestamp bumping, and binary incremental encode/apply sync.
// Never writes to SQLite and never bumps note.seq.
type PresenceHub struct {
	mu      sync.Mutex
	clock   core.Clock
	ttlMS   int64
	records map[string]presenceRecord
}

// NewPresenceHub creates a PresenceHub with ttlMS (clamped to >= 1ms) and optional clock.
func NewPresenceHub(ttlMS int64, clock core.Clock) *PresenceHub {
	if ttlMS < 1 {
		ttlMS = 1
	}
	if clock == nil {
		clock = core.DefaultClock()
	}
	return &PresenceHub{
		clock:   clock,
		ttlMS:   ttlMS,
		records: make(map[string]presenceRecord),
	}
}

// NewDefaultPresenceHub creates a PresenceHub with the default 30s TTL and optional clock.
func NewDefaultPresenceHub(clock core.Clock) *PresenceHub {
	return NewPresenceHub(DefaultPresenceTTLMS, clock)
}

// TTLMS returns the configured inactivity TTL in milliseconds.
func (h *PresenceHub) TTLMS() int64 {
	return h.ttlMS
}

// Upsert inserts or updates a participant's presence (including CanvasGuidance) and returns
// the incremental binary payload to broadcast to peers.
func (h *PresenceHub) Upsert(payload protocol.NotePresence) ([]byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, internalErr("encode presence payload", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.clock.NowMS()
	ts := now
	if prev, ok := h.records[payload.ID]; ok && ts <= prev.timestampMS {
		ts = prev.timestampMS + 1
	}
	rec := presenceRecord{
		timestampMS: ts,
		deleted:     false,
		payload:     encoded,
	}
	h.records[payload.ID] = rec
	return encodePresenceRecords([]namedPresenceRecord{{key: payload.ID, rec: rec}}), nil
}

// Remove deletes a participant's presence and returns the encoded tombstone update.
func (h *PresenceHub) Remove(id string) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.clock.NowMS()
	ts := now
	if prev, ok := h.records[id]; ok && ts <= prev.timestampMS {
		ts = prev.timestampMS + 1
	}
	rec := presenceRecord{
		timestampMS: ts,
		deleted:     true,
	}
	h.records[id] = rec
	return encodePresenceRecords([]namedPresenceRecord{{key: id, rec: rec}})
}

// EncodeKey encodes the latest state for a single participant (empty if missing or expired).
func (h *PresenceHub) EncodeKey(id string) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	rec, ok := h.records[id]
	if !ok {
		return nil
	}
	return encodePresenceRecords([]namedPresenceRecord{{key: id, rec: rec}})
}

// EncodeAll evicts expired entries and encodes all active participants.
func (h *PresenceHub) EncodeAll() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	if len(h.records) == 0 {
		return nil
	}
	items := make([]namedPresenceRecord, 0, len(h.records))
	for k, rec := range h.records {
		if !rec.deleted {
			items = append(items, namedPresenceRecord{key: k, rec: rec})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].key < items[j].key })
	if len(items) == 0 {
		return nil
	}
	return encodePresenceRecords(items)
}

// Apply merges a binary delta produced by Upsert, Remove, or EncodeAll using per-key LWW timestamps.
func (h *PresenceHub) Apply(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	items, err := decodePresenceRecords(data)
	if err != nil {
		return invalidInputErr("decode presence update", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.clock.NowMS()
	for _, item := range items {
		if now-item.rec.timestampMS > h.ttlMS {
			continue
		}
		if prev, ok := h.records[item.key]; ok && item.rec.timestampMS <= prev.timestampMS {
			continue
		}
		h.records[item.key] = item.rec
	}
	return nil
}

// EvictExpired evicts entries past the configured wall-clock TTL and returns removed peer IDs.
func (h *PresenceHub) EvictExpired() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.evictExpiredLocked(h.clock.NowMS())
}

// EvictStale evicts entries past wall-clock TTL AND entries whose payload UpdatedAt is older
// than nowMS - ttlMS (deterministic clock-driven eviction).
func (h *PresenceHub) EvictStale(nowMS int64) []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	evictedSet := make(map[string]struct{})
	for _, id := range h.evictExpiredLocked(nowMS) {
		evictedSet[id] = struct{}{}
	}
	for id, rec := range h.records {
		if rec.deleted {
			continue
		}
		var p protocol.NotePresence
		expired := json.Unmarshal(rec.payload, &p) != nil || (p.UpdatedAt > 0 && nowMS-p.UpdatedAt > h.ttlMS)
		if expired {
			ts := nowMS
			if ts <= rec.timestampMS {
				ts = rec.timestampMS + 1
			}
			h.records[id] = presenceRecord{timestampMS: ts, deleted: true}
			evictedSet[id] = struct{}{}
		}
	}
	out := make([]string, 0, len(evictedSet))
	for id := range evictedSet {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (h *PresenceHub) evictExpiredLocked(nowMS int64) []string {
	var evicted []string
	for id, rec := range h.records {
		if nowMS-rec.timestampMS > h.ttlMS {
			if !rec.deleted {
				evicted = append(evicted, id)
			}
			delete(h.records, id)
		}
	}
	sort.Strings(evicted)
	return evicted
}

// Get returns the active presence for id, or (zero, false) if absent, deleted, or expired.
func (h *PresenceHub) Get(id string) (protocol.NotePresence, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	rec, ok := h.records[id]
	if !ok || rec.deleted {
		return protocol.NotePresence{}, false
	}
	var p protocol.NotePresence
	if err := json.Unmarshal(rec.payload, &p); err != nil {
		return protocol.NotePresence{}, false
	}
	return p, true
}

// Snapshot returns all active non-expired presence payloads sorted deterministically by ID.
func (h *PresenceHub) Snapshot() []protocol.NotePresence {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	out := make([]protocol.NotePresence, 0, len(h.records))
	for _, rec := range h.records {
		if rec.deleted {
			continue
		}
		var p protocol.NotePresence
		if json.Unmarshal(rec.payload, &p) == nil {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Len returns the number of active non-expired participants.
func (h *PresenceHub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	count := 0
	for _, rec := range h.records {
		if !rec.deleted {
			count++
		}
	}
	return count
}

// IsEmpty reports whether there are zero active participants.
func (h *PresenceHub) IsEmpty() bool {
	return h.Len() == 0
}

type namedPresenceRecord struct {
	key string
	rec presenceRecord
}

func encodePresenceRecords(items []namedPresenceRecord) []byte {
	var buf bytes.Buffer
	buf.Write(presenceMagic[:])
	buf.WriteByte(presenceWireVersion)
	writeUvarint(&buf, uint64(len(items)))
	for _, item := range items {
		writeUvarint(&buf, uint64(len(item.key)))
		buf.WriteString(item.key)
		writeVarint(&buf, item.rec.timestampMS)
		if item.rec.deleted {
			buf.WriteByte(1)
		} else {
			buf.WriteByte(0)
			writeUvarint(&buf, uint64(len(item.rec.payload)))
			buf.Write(item.rec.payload)
		}
	}
	return buf.Bytes()
}

func decodePresenceRecords(data []byte) ([]namedPresenceRecord, error) {
	if len(data) < 5 || !bytes.Equal(data[:4], presenceMagic[:]) {
		return nil, fmt.Errorf("invalid presence frame magic")
	}
	if data[4] != presenceWireVersion {
		return nil, fmt.Errorf("unsupported presence wire version %d", data[4])
	}
	r := bytes.NewReader(data[5:])
	count, err := binary.ReadUvarint(r)
	if err != nil {
		return nil, fmt.Errorf("read record count: %w", err)
	}
	if count > 100_000 {
		return nil, fmt.Errorf("presence record count %d exceeds limit", count)
	}
	items := make([]namedPresenceRecord, 0, count)
	for i := uint64(0); i < count; i++ {
		keyLen, err := binary.ReadUvarint(r)
		if err != nil || keyLen > uint64(r.Len()) {
			return nil, fmt.Errorf("read key len: %w", err)
		}
		keyBuf := make([]byte, keyLen)
		if _, err := r.Read(keyBuf); err != nil {
			return nil, fmt.Errorf("read key: %w", err)
		}
		ts, err := binary.ReadVarint(r)
		if err != nil {
			return nil, fmt.Errorf("read timestamp: %w", err)
		}
		flag, err := r.ReadByte()
		if err != nil {
			return nil, fmt.Errorf("read deleted flag: %w", err)
		}
		rec := presenceRecord{timestampMS: ts, deleted: flag != 0}
		if !rec.deleted {
			pLen, err := binary.ReadUvarint(r)
			if err != nil || pLen > uint64(r.Len()) {
				return nil, fmt.Errorf("read payload len: %w", err)
			}
			pBuf := make([]byte, pLen)
			if _, err := r.Read(pBuf); err != nil {
				return nil, fmt.Errorf("read payload: %w", err)
			}
			rec.payload = pBuf
		}
		items = append(items, namedPresenceRecord{key: string(keyBuf), rec: rec})
	}
	return items, nil
}

func writeUvarint(buf *bytes.Buffer, v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	buf.Write(tmp[:n])
}

func writeVarint(buf *bytes.Buffer, v int64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutVarint(tmp[:], v)
	buf.Write(tmp[:n])
}
