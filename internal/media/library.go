package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	libraryListMax         = 500
	libraryDownloadTimeout = 60 * time.Second
	recordedJobsCacheCap   = 512
)

// AddedBy identifies who is adding a file to the media library.
type AddedBy struct {
	IsAgent bool
	Agent   string
	Session *string
	Dir     string
}

// AddedByUser returns an AddedBy representing a direct user upload.
func AddedByUser() AddedBy {
	return AddedBy{IsAgent: false}
}

// AddedByAgent returns an AddedBy representing an agent fetching a URL or workspace file.
func AddedByAgent(agent string, session *string, dir string) AddedBy {
	return AddedBy{IsAgent: true, Agent: agent, Session: session, Dir: dir}
}

func mimeForFilename(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch ext {
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "svg":
		return "image/svg+xml"
	case "mp3":
		return "audio/mpeg"
	case "wav":
		return "audio/wav"
	case "m4a":
		return "audio/mp4"
	case "flac":
		return "audio/flac"
	case "ogg":
		return "audio/ogg"
	case "mp4":
		return "video/mp4"
	case "mov":
		return "video/quicktime"
	case "webm":
		return "video/webm"
	case "pdf":
		return "application/pdf"
	case "txt":
		return "text/plain"
	case "md":
		return "text/markdown"
	case "csv":
		return "text/csv"
	case "json":
		return "application/json"
	case "html":
		return "text/html"
	default:
		return "application/octet-stream"
	}
}

type recordedJobKey struct {
	jobID        string
	attachmentID string
}

// Library indexes attachments from generated media jobs, user uploads, and agent imports.
type Library struct {
	host     MediaHost
	mu       sync.Mutex
	recorded map[recordedJobKey]struct{}
	recOrder []recordedJobKey
	tasks    *core.TaskGroup
}

// OpenLibrary creates a Library service, optionally subscribing to a MediaJob updates channel.
func OpenLibrary(host MediaHost, jobUpdates <-chan []MediaJob) *Library {
	l := &Library{
		host:     host,
		recorded: make(map[recordedJobKey]struct{}),
		tasks:    core.NewTaskGroup(context.Background()),
	}
	if jobUpdates != nil {
		l.tasks.Go("library.media_jobs", func(ctx context.Context) {
			for {
				select {
				case <-ctx.Done():
					return
				case jobs, ok := <-jobUpdates:
					if !ok {
						return
					}
					if err := l.RecordMade(ctx, jobs); err != nil {
						slog.Warn("library recording failed", "error", err)
					}
				}
			}
		})
	}
	return l
}

// Close stops background subscriptions and waits for completion.
func (l *Library) Close() {
	l.tasks.Shutdown(5 * time.Second)
}

func (l *Library) found(ctx context.Context, id string) (LibraryItem, error) {
	item, err := l.host.FindLibraryItem(ctx, id)
	if err != nil {
		return LibraryItem{}, err
	}
	if item == nil {
		return LibraryItem{}, NewApiError(BizCodeLibraryNotFound, fmt.Sprintf("library item %s not found", id))
	}
	return *item, nil
}

func (l *Library) seenRecorded(key recordedJobKey) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.recorded[key]
	return ok
}

func (l *Library) markRecorded(key recordedJobKey) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.recorded[key]; ok {
		return
	}
	if len(l.recOrder) >= recordedJobsCacheCap {
		oldest := l.recOrder[0]
		l.recOrder = l.recOrder[1:]
		delete(l.recorded, oldest)
	}
	l.recorded[key] = struct{}{}
	l.recOrder = append(l.recOrder, key)
}

func readyMade(job MediaJob) (jobID string, kind JobKind, attID string, updatedAt int64, ok bool) {
	switch {
	case job.Image != nil && job.Image.Phase == MediaPhaseReady && job.Image.Attachment != nil:
		return job.Image.ID, JobKindImage, job.Image.Attachment.ID, job.Image.UpdatedAt, true
	case job.Speech != nil && job.Speech.Phase == MediaPhaseReady && job.Speech.Attachment != nil:
		return job.Speech.ID, JobKindSpeech, job.Speech.Attachment.ID, job.Speech.UpdatedAt, true
	case job.Audio != nil && job.Audio.Phase == MediaPhaseReady && job.Audio.Attachment != nil:
		var jk JobKind
		switch job.Audio.Kind {
		case "speakers":
			jk = JobKindSpeakers
		case "voiceDesign":
			jk = JobKindVoiceDesign
		case "clone":
			jk = JobKindClone
		case "transcription":
			jk = JobKindTranscription
		default:
			return "", "", "", 0, false
		}
		return job.Audio.ID, jk, job.Audio.Attachment.ID, job.Audio.UpdatedAt, true
	default:
		return "", "", "", 0, false
	}
}

// RecordMade idempotently indexes ready media job outputs once per (jobID, attachmentID).
func (l *Library) RecordMade(ctx context.Context, jobs []MediaJob) error {
	for _, job := range jobs {
		jobID, kind, attID, updatedAt, ok := readyMade(job)
		if !ok {
			continue
		}
		key := recordedJobKey{jobID: jobID, attachmentID: attID}
		if l.seenRecorded(key) {
			continue
		}
		origin := LibraryOrigin{
			Kind:    LibraryOriginGenerated,
			Job:     jobID,
			JobKind: kind,
		}
		if err := l.host.RecordGeneratedLibraryItem(ctx, attID, jobID, origin, updatedAt); err != nil {
			return err
		}
		l.markRecorded(key)
	}
	return nil
}

// RecordSaid indexes attachments from user chat messages.
func (l *Library) RecordSaid(ctx context.Context, msg ChatMessage) error {
	if !msg.IsUser || !msg.IsChat {
		return nil
	}
	at := msg.At
	if msg.Edited != nil {
		at = *msg.Edited
	}
	ch := msg.Channel
	mid := msg.ID
	origin := LibraryOrigin{
		Kind:    LibraryOriginUploaded,
		Channel: &ch,
		Message: &mid,
	}
	for _, att := range msg.Attachments {
		if err := l.host.KeepLibraryItem(ctx, att.ID, origin, at); err != nil {
			return err
		}
	}
	return nil
}

// List returns library items matching req (bounded to 500).
func (l *Library) List(ctx context.Context, req LibraryListRequest) ([]LibraryItem, error) {
	return l.host.ListLibraryItems(ctx, req, libraryListMax)
}

func nonEmptyPtr(p *string) (string, bool) {
	if p == nil {
		return "", false
	}
	s := strings.TrimSpace(*p)
	return s, s != ""
}

// Add registers an existing attachment (user only), public HTTPS URL (agent only),
// or confined workspace file path (agent only) into the media library.
func (l *Library) Add(ctx context.Context, req LibraryAddRequest, by AddedBy) (LibraryItem, error) {
	attID, hasAtt := nonEmptyPtr(req.Attachment)
	rawURL, hasURL := nonEmptyPtr(req.URL)
	rawPath, hasPath := nonEmptyPtr(req.Path)
	sources := 0
	if hasAtt {
		sources++
	}
	if hasURL {
		sources++
	}
	if hasPath {
		sources++
	}
	if sources != 1 {
		return LibraryItem{}, libraryRefusedErr("specify exactly one of attachment, url, or path")
	}

	name, _ := nonEmptyPtr(req.Name)
	if hasAtt {
		if by.IsAgent {
			return LibraryItem{}, libraryRefusedErr("agents cannot attach existing attachment IDs directly")
		}
		at := l.host.Now()
		if _, err := l.host.RequireAttachment(ctx, attID); err != nil {
			return LibraryItem{}, err
		}
		if err := l.host.KeepLibraryItem(ctx, attID, LibraryOrigin{Kind: LibraryOriginUploaded}, at); err != nil {
			return LibraryItem{}, err
		}
		return l.found(ctx, attID)
	}

	if !by.IsAgent {
		return LibraryItem{}, libraryRefusedErr("users cannot fetch remote URLs or workspace paths")
	}

	var (
		data      []byte
		foundName string
		mediaType string
		from      LibraryOriginFetchedFrom
	)
	if hasURL {
		u, err := ValidatePublicHTTPSURL(rawURL)
		if err != nil {
			return LibraryItem{}, libraryRefusedErr("invalid or disallowed download URL")
		}
		dl := l.host.Download()
		if dl == nil {
			dl = NewSafeDownloadFetcher(libraryDownloadTimeout)
		}
		resp, err := dl.Fetch(ctx, HTTPRequest{
			Method:  "GET",
			URL:     rawURL,
			Timeout: libraryDownloadTimeout,
		})
		if err != nil {
			return LibraryItem{}, libraryRefusedErr(fmt.Sprintf("download failed: %v", err))
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.Status < 200 || resp.Status >= 300 {
			return LibraryItem{}, libraryRefusedErr(fmt.Sprintf("download failed with HTTP %d", resp.Status))
		}
		var verr *VendorError
		data, verr = ReadMax(resp.Body, AttachmentMax, nil)
		if verr != nil {
			if verr.Reason == ReasonTooLarge {
				return LibraryItem{}, libraryRefusedErr(fmt.Sprintf("file exceeds %d MB limit", AttachmentMax/1024/1024))
			}
			return LibraryItem{}, libraryRefusedErr("download failed while reading body")
		}
		mediaType = resp.MediaType()
		seg := ""
		if idx := strings.LastIndexByte(u.Path, '/'); idx >= 0 {
			seg = u.Path[idx+1:]
		}
		if unesc, uerr := url.PathUnescape(seg); uerr == nil && unesc != "" {
			foundName = unesc
		} else if seg != "" {
			foundName = seg
		} else {
			foundName = u.Hostname()
		}
		from = LibraryOriginFetchedFrom{Kind: "url", URL: rawURL}
	} else {
		var err error
		data, foundName, err = readConfinedWorkFile(by.Dir, rawPath)
		if err != nil {
			return LibraryItem{}, err
		}
		from = LibraryOriginFetchedFrom{Kind: "path", Path: rawPath}
	}

	if name == "" {
		name = foundName
	}
	if mediaType == "" {
		mediaType = mimeForFilename(name)
	}
	at := l.host.Now()
	att, err := l.host.KeepAttachment(ctx, data, name, mediaType)
	if err != nil {
		return LibraryItem{}, err
	}
	origin := LibraryOrigin{
		Kind:    LibraryOriginFetched,
		Agent:   by.Agent,
		Session: by.Session,
		From:    &from,
	}
	if err := l.host.KeepLibraryItem(ctx, att.ID, origin, at); err != nil {
		return LibraryItem{}, err
	}
	return l.found(ctx, att.ID)
}

func readConfinedWorkFile(dir, relPath string) ([]byte, string, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, "", libraryRefusedErr("no workspace directory available")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", libraryRefusedErr("workspace directory is unreadable")
	}
	absDir = filepath.Clean(absDir)
	canonRoot, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, "", libraryRefusedErr("workspace directory is unreadable")
	}
	canonRoot = filepath.Clean(canonRoot)

	root, err := os.OpenRoot(canonRoot)
	if err != nil {
		return nil, "", libraryRefusedErr("workspace directory is unreadable")
	}
	defer func() { _ = root.Close() }()

	rel, ok := resolveWorkFileRel(absDir, canonRoot, strings.TrimSpace(relPath))
	if !ok {
		return nil, "", libraryRefusedErr("path escapes workspace directory")
	}

	f, err := root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", libraryRefusedErr("workspace file not found")
		}
		if strings.Contains(err.Error(), "escapes from parent") {
			return nil, "", libraryRefusedErr("path escapes workspace directory")
		}
		return nil, "", libraryRefusedErr("failed to read workspace file")
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, "", libraryRefusedErr("target is not a regular file")
	}
	if info.Size() > AttachmentMax {
		return nil, "", libraryRefusedErr(fmt.Sprintf("file exceeds %d MB limit", AttachmentMax/1024/1024))
	}
	data, err := io.ReadAll(io.LimitReader(f, AttachmentMax+1))
	if err != nil {
		return nil, "", libraryRefusedErr("failed to read workspace file")
	}
	if int64(len(data)) > AttachmentMax {
		return nil, "", libraryRefusedErr(fmt.Sprintf("file exceeds %d MB limit", AttachmentMax/1024/1024))
	}
	return data, filepath.Base(rel), nil
}

func resolveWorkFileRel(absRoot, canonRoot, target string) (string, bool) {
	if target == "" {
		return "", false
	}
	if filepath.IsAbs(target) {
		cleaned := filepath.Clean(target)
		if rel, ok := workRelInside(absRoot, cleaned); ok {
			return rel, true
		}
		if canonRoot != absRoot {
			if rel, ok := workRelInside(canonRoot, cleaned); ok {
				return rel, true
			}
		}
		canonCandidate := canonicalizeWorkPrefix(cleaned)
		return workRelInside(canonRoot, canonCandidate)
	}
	cleaned := filepath.Clean(target)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || filepath.IsAbs(cleaned) {
		return "", false
	}
	return cleaned, true
}

func workRelInside(root, target string) (string, bool) {
	prefix := root + string(filepath.Separator)
	if !strings.HasPrefix(target, prefix) {
		return "", false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func canonicalizeWorkPrefix(p string) string {
	cur := filepath.Clean(p)
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			out := filepath.Clean(resolved)
			for _, seg := range slices.Backward(tail) {
				out = filepath.Join(out, seg)
			}
			return filepath.Clean(out)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

// Remove deletes a library item entry while preserving the underlying CAS attachment bytes.
func (l *Library) Remove(ctx context.Context, id string) error {
	if _, err := l.found(ctx, id); err != nil {
		return err
	}
	return l.host.RemoveLibraryItem(ctx, id, l.host.Now())
}

// PreviewRemove returns a human-readable preview for removing a library item.
func (l *Library) PreviewRemove(ctx context.Context, id string) (Preview, error) {
	item, err := l.found(ctx, id)
	if err != nil {
		return Preview{}, err
	}
	return Preview{Does: []string{fmt.Sprintf("Remove %s from media library (attachment bytes are preserved)", item.Attachment.Name)}}, nil
}
