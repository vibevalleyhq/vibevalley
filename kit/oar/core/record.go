package core

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
)

const (
	tailReadBytes     int64 = 64 * 1024
	writerBufCapacity       = 16 * 1024
	recorderVersion         = "vibevalley-oar/0.1.0"
)

// RecordHeader summarizes metadata from an oar-voyage/3 file header.
type RecordHeader struct {
	Format    string  `json:"format"`
	Runtime   string  `json:"runtime"`
	Model     *string `json:"model"`
	Cwd       string  `json:"cwd"`
	SessionID string  `json:"sessionId"`
	StartedAt uint64  `json:"startedAt"`
	Recorder  string  `json:"recorder"`
}

// RecordFile is an opened append-only JSONL voyage file ready for Recorder.
type RecordFile struct {
	Path      string
	file      *os.File
	Last      *uint64
	HasHeader bool
}

func recoverLastSeq(file *os.File, size int64) (*uint64, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, IoError(err.Error())
	}
	if _, err := NewVoyageReader(file); err != nil {
		return nil, err
	}
	start := size - tailReadBytes
	if start < 0 {
		start = 0
	}
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return nil, IoError(err.Error())
	}
	buf, err := io.ReadAll(file)
	if err != nil {
		return nil, IoError(err.Error())
	}
	trimmed := bytes.TrimRight(buf, "\n\r \t")
	if len(trimmed) == 0 {
		return nil, nil
	}
	idx := bytes.LastIndexByte(trimmed, '\n')
	if idx >= 0 {
		lastLine := trimmed[idx+1:]
		var rec VoyageRecord
		if err := json.Unmarshal(lastLine, &rec); err == nil && rec.Seq <= math.MaxInt64 && len(bytes.TrimSpace([]byte(rec.SessionID))) > 0 {
			seq := rec.Seq
			return &seq, nil
		}
	} else if start == 0 {
		// Entire file is a single non-empty line, already validated as header.
		return nil, nil
	}

	// Fallback when the trailing line exceeds tailReadBytes or tail parse fails.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, IoError(err.Error())
	}
	reader, err := NewVoyageReader(file)
	if err != nil {
		return nil, err
	}
	var last *uint64
	for {
		rec, err := reader.Read()
		if err != nil {
			return nil, err
		}
		if rec == nil {
			break
		}
		seq := rec.Seq
		last = &seq
	}
	return last, nil
}

// OpenRecordFile opens or creates a 0600 oar-voyage/3 file for appending.
func OpenRecordFile(path string) (*RecordFile, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, IoError(fmt.Sprintf("%s: %v", path, err))
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, IoError(err.Error())
	}
	size := info.Size()
	hasHeader := size != 0
	var last *uint64
	if hasHeader {
		last, err = recoverLastSeq(f, size)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if _, err := f.Seek(0, io.SeekEnd); err != nil {
			_ = f.Close()
			return nil, IoError(err.Error())
		}
	}
	return &RecordFile{
		Path:      path,
		file:      f,
		Last:      last,
		HasHeader: hasHeader,
	}, nil
}

type syncBufWriter struct {
	mu  sync.Mutex
	buf *bufio.Writer
	f   *os.File
}

func (w *syncBufWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *syncBufWriter) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Flush()
}

func (w *syncBufWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	flushErr := w.buf.Flush()
	closeErr := w.f.Close()
	if flushErr != nil {
		return flushErr
	}
	return closeErr
}

func shouldFlushRecord(rec *VoyageRecord) bool {
	if rec.Kind == VoyageControl {
		return true
	}
	if rec.FrameType == "turn_ended" || rec.FrameType == "exited" {
		return true
	}
	for _, ev := range rec.Events {
		if k, ok := getStringField(decodeJSONObj(ev), "kind"); ok && (k == "turn_ended" || k == "exited") {
			return true
		}
	}
	for i := range rec.NativeEvents {
		t := rec.NativeEvents[i].Kind.Type
		if t == EventTurnFinished || t == EventSessionEnded {
			return true
		}
	}
	return false
}

// Recorder buffers and appends VoyageRecords to a RecordFile.
type Recorder struct {
	path   string
	file   *RecordFile
	buf    *syncBufWriter
	writer *VoyageWriter
	header VoyageHeader
	base   uint64
}

func StartRecorder(file *RecordFile, runtime, sessionID, cwd string, model *string) *Recorder {
	if file == nil {
		return nil
	}
	var base uint64
	if file.Last != nil {
		base = *file.Last + 1
	}
	hdr := NewVoyageHeader(runtime, sessionID, NowMs())
	hdr.Metadata["cwd"] = cwd
	if model != nil {
		hdr.Metadata["model"] = *model
	}
	hdr.Metadata["recorder"] = recorderVersion
	return &Recorder{
		path:   file.Path,
		file:   file,
		header: hdr,
		base:   base,
	}
}

func (r *Recorder) Path() string { return r.path }
func (r *Recorder) Base() uint64 { return r.base }

func (r *Recorder) Flush() error {
	if r.buf != nil {
		if err := r.buf.Flush(); err != nil {
			return IoError(err.Error())
		}
	}
	return nil
}

func (r *Recorder) Close() error {
	if r.buf != nil {
		err := r.buf.Close()
		r.buf = nil
		r.writer = nil
		if err != nil {
			return IoError(err.Error())
		}
		return nil
	}
	if r.file != nil && r.file.file != nil {
		err := r.file.file.Close()
		r.file = nil
		if err != nil {
			return IoError(err.Error())
		}
	}
	return nil
}

func (r *Recorder) Write(rec *VoyageRecord) error {
	if r.file != nil {
		rf := r.file
		r.file = nil
		sb := &syncBufWriter{
			buf: bufio.NewWriterSize(rf.file, writerBufCapacity),
			f:   rf.file,
		}
		var w *VoyageWriter
		if rf.HasHeader {
			w = newVoyageWriterExisting(sb, rf.Last)
		} else {
			var err error
			w, err = NewVoyageWriter(sb, r.header)
			if err != nil {
				_ = sb.Close()
				return err
			}
		}
		r.buf = sb
		r.writer = w
	}
	persisted := rec.Clone()
	persisted.Seq += r.base
	persisted.TraceID = NormalizeTraceID(persisted.TraceID)
	if err := r.writer.Write(&persisted); err != nil {
		return err
	}
	if shouldFlushRecord(rec) {
		return r.Flush()
	}
	return nil
}

// ReadSessionRecords reads records in [base, base+count) from path and rebases their seq to 0.
func ReadSessionRecords(path string, base, count uint64) []VoyageRecord {
	if count == 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	reader, err := NewVoyageReader(f)
	if err != nil {
		return nil
	}
	end := satAdd(base, count)
	var out []VoyageRecord
	for {
		rec, err := reader.Read()
		if err != nil || rec == nil {
			break
		}
		if rec.Seq >= base && rec.Seq < end {
			rec.Seq -= base
			out = append(out, *rec)
		}
	}
	return out
}

// ReadRecordWithHeader reads a JSONL record file written via SessionOptions.RecordTo.
func ReadRecordWithHeader(path string) (*RecordHeader, []Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, IoError(err.Error())
	}
	defer func() { _ = f.Close() }()
	reader, err := NewVoyageReader(f)
	if err != nil {
		return nil, nil, err
	}
	var events []Event
	for {
		row, err := reader.Read()
		if err != nil {
			return nil, nil, err
		}
		if row == nil {
			break
		}
		events = append(events, row.NativeEvents...)
	}
	h := reader.Header
	var model *string
	if m, ok := h.Metadata["model"]; ok {
		model = &m
	}
	hdr := &RecordHeader{
		Format:    h.Format,
		Runtime:   h.Runtime,
		Model:     model,
		Cwd:       h.Metadata["cwd"],
		SessionID: h.SessionID,
		StartedAt: h.CreatedAt,
		Recorder:  h.Metadata["recorder"],
	}
	return hdr, events, nil
}

// ReadRecord reads only the native events from a JSONL record file.
func ReadRecord(path string) ([]Event, error) {
	_, events, err := ReadRecordWithHeader(path)
	return events, err
}
