package durable

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/db"
)

const (
	jsonlCommitsFile      = "commits.jsonl"
	jsonlMetaFile         = "meta.jsonl"
	jsonlDocsFile         = "docs.jsonl"
	jsonlTasksFile        = "tasks.jsonl"
	jsonlLockFile         = ".lock"
	jsonlConversationsDir = "conversations"
)

// JsonlOptions configures JSONLStorage durability and access mode.
type JsonlOptions struct {
	Fsync    bool
	ReadOnly bool
}

// DefaultJsonlOptions returns default writable fsync-enabled JSONL options.
func DefaultJsonlOptions() JsonlOptions {
	return JsonlOptions{Fsync: true, ReadOnly: false}
}

type commitRecord struct {
	Tx      uint64 `json:"tx"`
	AtMS    int64  `json:"atMs"`
	OpCount int    `json:"opCount"`
}

type sidecarLine struct {
	Tx    uint64 `json:"tx"`
	OpSeq int    `json:"opSeq"`
	journalOp
}

type diskStamp struct {
	commitsLen      int64
	commitsModified time.Time
	exists          bool
}

// JSONLStorage is a crash-safe JSONL directory StorageBackend with commit markers,
// typed sidecars, torn-line truncation/rollback on recovery, and read-only snapshot tracking.
type JSONLStorage struct {
	dir       string
	opts      JsonlOptions
	mu        sync.Mutex
	mem       *memoryState
	nextTxID  uint64
	stamp     diskStamp
	openFiles map[string]*os.File
	lease     *dirLease
	hub       *LiveHub
}

// OpenJSONLStorage opens (or creates) a writable JSONLStorage directory with default options.
func OpenJSONLStorage(dir string) (*JSONLStorage, error) {
	return OpenJSONLStorageWithClock(dir, DefaultJsonlOptions(), NowMS)
}

// OpenJSONLStorageReadOnly opens an existing JSONLStorage directory in read-only mode.
func OpenJSONLStorageReadOnly(dir string) (*JSONLStorage, error) {
	return OpenJSONLStorageWithClock(dir, JsonlOptions{Fsync: false, ReadOnly: true}, NowMS)
}

// OpenJSONLStorageWithOptions opens a JSONLStorage directory with explicit options.
func OpenJSONLStorageWithOptions(dir string, opts JsonlOptions) (*JSONLStorage, error) {
	return OpenJSONLStorageWithClock(dir, opts, NowMS)
}

// OpenJSONLStorageWithClock opens a JSONLStorage directory with explicit options and clock.
func OpenJSONLStorageWithClock(dir string, opts JsonlOptions, clock func() int64) (*JSONLStorage, error) {
	var lease *dirLease
	if opts.ReadOnly {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return nil, NewError(ErrInvalid, fmt.Sprintf("jsonl storage directory does not exist: %s", dir))
		}
	} else {
		if err := os.MkdirAll(filepath.Join(dir, jsonlConversationsDir), 0o755); err != nil {
			return nil, WrapError(ErrInvalid, "create jsonl dir", err)
		}
		var err error
		lease, err = acquireDirLease(dir, jsonlLockFile)
		if err != nil {
			return nil, err
		}
	}

	mem, nextTxID, stamp, err := loadAndMaybeRepairJSONL(dir, opts)
	if err != nil {
		lease.Release()
		return nil, err
	}

	return &JSONLStorage{
		dir:       dir,
		opts:      opts,
		mem:       mem,
		nextTxID:  nextTxID,
		stamp:     stamp,
		openFiles: make(map[string]*os.File),
		lease:     lease,
		hub:       NewLiveHub(clock),
	}, nil
}

// encodeConvID matches Rust's percent-encoding of NON_ALPHANUMERIC excluding '-', '_', '.'.
func encodeConvID(id string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(id))
	for i := 0; i < len(id); i++ {
		c := id[i]
		isUnreserved := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.'
		if isUnreserved {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0f])
		}
	}
	return b.String()
}

func targetSidecarPath(dir string, op journalOp) string {
	switch op.Op {
	case "insertEntry":
		convID := ""
		if op.Entry != nil {
			convID = op.Entry.ConversationID
		}
		return filepath.Join(dir, jsonlConversationsDir, encodeConvID(convID)+".jsonl")
	case "putDocument", "deleteDocument":
		return filepath.Join(dir, jsonlDocsFile)
	case "insertTask", "updateTask", "insertSignal", "consumeSignal":
		return filepath.Join(dir, jsonlTasksFile)
	default:
		return filepath.Join(dir, jsonlMetaFile)
	}
}

func readDiskStamp(dir string) diskStamp {
	info, err := os.Stat(filepath.Join(dir, jsonlCommitsFile))
	if err != nil {
		return diskStamp{}
	}
	return diskStamp{
		commitsLen:      info.Size(),
		commitsModified: info.ModTime(),
		exists:          true,
	}
}

type parsedLine[T any] struct {
	item      T
	endOffset int64
	raw       string
}

type parsedJSONLFile[T any] struct {
	items       []parsedLine[T]
	hadTornTail bool
}

func parseJSONLFile[T any](path string) (parsedJSONLFile[T], error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return parsedJSONLFile[T]{}, nil
		}
		return parsedJSONLFile[T]{}, WrapError(ErrInvalid, fmt.Sprintf("stat %s", path), err)
	}
	if info.IsDir() {
		return parsedJSONLFile[T]{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return parsedJSONLFile[T]{}, WrapError(ErrInvalid, fmt.Sprintf("read %s", path), err)
	}

	var result parsedJSONLFile[T]
	var pos int64
	for _, chunk := range splitInclusiveNewline(data) {
		if !bytes.HasSuffix(chunk, []byte{'\n'}) {
			result.hadTornTail = true
			break
		}
		if !utf8.Valid(chunk) {
			result.hadTornTail = true
			break
		}
		trimmed := strings.TrimSpace(string(chunk))
		if trimmed == "" {
			pos += int64(len(chunk))
			continue
		}
		var item T
		if err := json.Unmarshal([]byte(trimmed), &item); err != nil {
			result.hadTornTail = true
			break
		}
		pos += int64(len(chunk))
		result.items = append(result.items, parsedLine[T]{
			item:      item,
			endOffset: pos,
			raw:       trimmed,
		})
	}
	return result, nil
}

func collectSidecarPaths(dir string) ([]string, error) {
	files := []string{
		filepath.Join(dir, jsonlMetaFile),
		filepath.Join(dir, jsonlDocsFile),
		filepath.Join(dir, jsonlTasksFile),
	}
	convDir := filepath.Join(dir, jsonlConversationsDir)
	entries, err := os.ReadDir(convDir)
	if err != nil {
		if os.IsNotExist(err) {
			return files, nil
		}
		return nil, WrapError(ErrInvalid, fmt.Sprintf("read %s", convDir), err)
	}
	var convFiles []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if filepath.Ext(entry.Name()) == ".jsonl" {
			convFiles = append(convFiles, filepath.Join(convDir, entry.Name()))
		}
	}
	sort.Strings(convFiles)
	files = append(files, convFiles...)
	return files, nil
}

func writeLinesAtomic(path string, lines []string) error {
	var buf bytes.Buffer
	for _, line := range lines {
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	if err := core.WriteAtomic(path, buf.Bytes()); err != nil {
		return WrapError(ErrInvalid, fmt.Sprintf("write %s", path), err)
	}
	return nil
}

func loadAndMaybeRepairJSONL(dir string, opts JsonlOptions) (*memoryState, uint64, diskStamp, error) {
	commitsPath := filepath.Join(dir, jsonlCommitsFile)
	parsedCommits, err := parseJSONLFile[commitRecord](commitsPath)
	if err != nil {
		return nil, 0, diskStamp{}, err
	}

	sidecarPaths, err := collectSidecarPaths(dir)
	if err != nil {
		return nil, 0, diskStamp{}, err
	}

	type loadedSidecar struct {
		path   string
		parsed parsedJSONLFile[sidecarLine]
	}
	sidecars := make([]loadedSidecar, 0, len(sidecarPaths))
	counts := make(map[uint64]int)
	for _, p := range sidecarPaths {
		parsed, err := parseJSONLFile[sidecarLine](p)
		if err != nil {
			return nil, 0, diskStamp{}, err
		}
		for _, pl := range parsed.items {
			counts[pl.item.Tx]++
		}
		sidecars = append(sidecars, loadedSidecar{path: p, parsed: parsed})
	}

	committed := make(map[uint64]commitRecord)
	var maxTxID uint64
	var commitValidBytes int64
	commitNeedsTruncate := parsedCommits.hadTornTail
	for _, pl := range parsedCommits.items {
		rec := pl.item
		if counts[rec.Tx] == rec.OpCount {
			committed[rec.Tx] = rec
			if rec.Tx > maxTxID {
				maxTxID = rec.Tx
			}
			commitValidBytes = pl.endOffset
		} else {
			commitNeedsTruncate = true
			break
		}
	}

	if !opts.ReadOnly {
		if commitNeedsTruncate {
			if info, err := os.Stat(commitsPath); err == nil && !info.IsDir() {
				f, err := os.OpenFile(commitsPath, os.O_WRONLY, 0o644)
				if err != nil {
					return nil, 0, diskStamp{}, WrapError(ErrInvalid, fmt.Sprintf("open %s for repair", commitsPath), err)
				}
				if err := f.Truncate(commitValidBytes); err != nil {
					_ = f.Close()
					return nil, 0, diskStamp{}, WrapError(ErrInvalid, fmt.Sprintf("truncate %s", commitsPath), err)
				}
				if opts.Fsync {
					if err := f.Sync(); err != nil {
						_ = f.Close()
						return nil, 0, diskStamp{}, WrapError(ErrInvalid, "sync commits file", err)
					}
				}
				_ = f.Close()
			}
		}

		for _, sc := range sidecars {
			hasUncommitted := false
			for _, pl := range sc.parsed.items {
				if _, ok := committed[pl.item.Tx]; !ok {
					hasUncommitted = true
					break
				}
			}
			if sc.parsed.hadTornTail || hasUncommitted {
				if info, err := os.Stat(sc.path); err == nil && !info.IsDir() {
					var kept []string
					for _, pl := range sc.parsed.items {
						if _, ok := committed[pl.item.Tx]; ok {
							kept = append(kept, pl.raw)
						}
					}
					if err := writeLinesAtomic(sc.path, kept); err != nil {
						return nil, 0, diskStamp{}, err
					}
				}
			}
		}
	}

	var opsToReplay []sidecarLine
	for _, sc := range sidecars {
		for _, pl := range sc.parsed.items {
			if _, ok := committed[pl.item.Tx]; ok {
				opsToReplay = append(opsToReplay, pl.item)
			}
		}
	}
	sort.Slice(opsToReplay, func(i, j int) bool {
		if opsToReplay[i].Tx != opsToReplay[j].Tx {
			return opsToReplay[i].Tx < opsToReplay[j].Tx
		}
		return opsToReplay[i].OpSeq < opsToReplay[j].OpSeq
	})

	mem := newMemoryState()
	for _, line := range opsToReplay {
		if err := mem.applyOp(line.journalOp); err != nil {
			return nil, 0, diskStamp{}, err
		}
	}
	nextTxID := maxTxID + 1
	stamp := readDiskStamp(dir)
	return mem, nextTxID, stamp, nil
}

func openCachedAppend(openFiles map[string]*os.File, path string) (*os.File, error) {
	if f, ok := openFiles[path]; ok {
		return f, nil
	}
	if parent := filepath.Dir(path); parent != "" && parent != "." {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return nil, WrapError(ErrCommit, "create sidecar parent dir", err)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, WrapError(ErrCommit, fmt.Sprintf("open %s", path), err)
	}
	openFiles[path] = f
	return f, nil
}

func persistJournalOps(dir string, txID uint64, nowMS int64, ops []journalOp, fsync bool, openFiles map[string]*os.File) error {
	if len(ops) == 0 {
		return nil
	}
	byFile := make(map[string][]byte)
	var fileOrder []string
	for opSeq, op := range ops {
		p := targetSidecarPath(dir, op)
		line, err := json.Marshal(sidecarLine{
			Tx:        txID,
			OpSeq:     opSeq,
			journalOp: op,
		})
		if err != nil {
			return WrapError(ErrJSON, "marshal journal op", err)
		}
		if _, exists := byFile[p]; !exists {
			fileOrder = append(fileOrder, p)
		}
		byFile[p] = append(byFile[p], line...)
		byFile[p] = append(byFile[p], '\n')
	}
	sort.Strings(fileOrder)

	for _, p := range fileOrder {
		f, err := openCachedAppend(openFiles, p)
		if err != nil {
			return err
		}
		if _, err := f.Write(byFile[p]); err != nil {
			return WrapError(ErrCommit, fmt.Sprintf("write %s", p), err)
		}
		if fsync {
			if err := f.Sync(); err != nil {
				return WrapError(ErrCommit, fmt.Sprintf("sync %s", p), err)
			}
		}
	}

	marker, err := json.Marshal(commitRecord{
		Tx:      txID,
		AtMS:    nowMS,
		OpCount: len(ops),
	})
	if err != nil {
		return WrapError(ErrJSON, "marshal commit marker", err)
	}
	marker = append(marker, '\n')
	commitsPath := filepath.Join(dir, jsonlCommitsFile)
	mf, err := openCachedAppend(openFiles, commitsPath)
	if err != nil {
		return err
	}
	if _, err := mf.Write(marker); err != nil {
		return WrapError(ErrCommit, "write commits.jsonl", err)
	}
	if fsync {
		if err := mf.Sync(); err != nil {
			return WrapError(ErrCommit, "sync commits.jsonl", err)
		}
	}
	return nil
}

func (j *JSONLStorage) Kind() string     { return "jsonl" }
func (j *JSONLStorage) IsReadOnly() bool { return j.opts.ReadOnly }
func (j *JSONLStorage) NowMS() int64     { return j.hub.NowMS() }

func (j *JSONLStorage) refreshReadOnlyLocked() error {
	if !j.opts.ReadOnly {
		return nil
	}
	current := readDiskStamp(j.dir)
	if current != j.stamp {
		mem, nextTxID, newStamp, err := loadAndMaybeRepairJSONL(j.dir, j.opts)
		if err != nil {
			return err
		}
		j.mem = mem
		j.nextTxID = nextTxID
		j.stamp = newStamp
	}
	return nil
}

func (j *JSONLStorage) ReadTx(ctx context.Context, fn func(r StorageRead) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.hub.IsClosed() {
		return NewError(ErrClosed, "")
	}
	if err := j.refreshReadOnlyLocked(); err != nil {
		return err
	}
	return fn(&memoryRead{state: j.mem})
}

func (j *JSONLStorage) WriteTx(ctx context.Context, fn func(r StorageRead, w StorageWrite, dbTx *db.Tx, nowMS int64) (WriteOutcome, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if j.opts.ReadOnly {
		return NewError(ErrInvalid, "jsonl storage is open read-only")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.hub.IsClosed() {
		return NewError(ErrClosed, "")
	}
	j.hub.RecordRequest()
	now := j.hub.NowMS()
	tx := newMemoryTx(j.mem, true)

	var (
		outcome WriteOutcome
		err     error
	)
	panicked := true
	func() {
		defer func() {
			if panicked {
				tx.rollback()
				j.hub.RecordFailure()
			}
		}()
		outcome, err = fn(tx, tx, nil, now)
		panicked = false
	}()
	if err != nil {
		tx.rollback()
		j.hub.RecordFailure()
		return err
	}
	if len(tx.ops) > 0 {
		txID := j.nextTxID
		if err := persistJournalOps(j.dir, txID, now, tx.ops, j.opts.Fsync, j.openFiles); err != nil {
			tx.rollback()
			j.hub.RecordFailure()
			return err
		}
		j.nextTxID = txID + 1
	}
	j.hub.RecordCommitAndPublish(outcome.Events, outcome.TasksChanged)
	return nil
}

func (j *JSONLStorage) Stats() CommitStats { return j.hub.Stats() }

func (j *JSONLStorage) SubscribeDocuments() (<-chan DocumentEvent, func(), error) {
	return j.hub.SubscribeDocuments()
}

func (j *JSONLStorage) SubscribeTasks() (<-chan struct{}, func(), error) {
	return j.hub.SubscribeTasks()
}

func (j *JSONLStorage) PruneExpiredBatch(ctx context.Context, _ int64, _ uint64) (PruneReport, error) {
	if err := ctx.Err(); err != nil {
		return PruneReport{}, err
	}
	return PruneReport{}, nil
}

func (j *JSONLStorage) Close(_ context.Context) error {
	if j.hub.IsClosed() {
		return nil
	}
	j.hub.MarkClosed()
	j.mu.Lock()
	defer j.mu.Unlock()
	for p, f := range j.openFiles {
		_ = f.Close()
		delete(j.openFiles, p)
	}
	if j.lease != nil {
		j.lease.Release()
		j.lease = nil
	}
	return nil
}
