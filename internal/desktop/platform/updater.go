package platform

import (
	"context"
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// UpdatePhase tracks the lifecycle of the pure-Go atomic desktop updater.
type UpdatePhase string

const (
	UpdateIdle        UpdatePhase = "idle"
	UpdateChecking    UpdatePhase = "checking"
	UpdateAvailable   UpdatePhase = "available"
	UpdateDownloading UpdatePhase = "downloading"
	UpdateReady       UpdatePhase = "ready"
	UpdateError       UpdatePhase = "error"
)

// ReleaseManifest describes one signed release artifact in release.json.
type ReleaseManifest struct {
	Version   string `json:"version"`
	Channel   string `json:"channel"`
	URL       string `json:"url"`
	SHA512    string `json:"sha512"`    // hex-encoded SHA-512 of artifact bytes
	Signature string `json:"signature"` // base64-encoded Ed25519 signature over SHA-512 hex
	Notes     string `json:"notes,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
}

// UpdateSnapshot reports current updater state to UI views and host.updateState.
type UpdateSnapshot struct {
	Phase           UpdatePhase      `json:"phase"`
	CurrentVersion  string           `json:"currentVersion"`
	Available       *ReleaseManifest `json:"available,omitempty"`
	DownloadedBytes int64            `json:"downloadedBytes"`
	TotalBytes      int64            `json:"totalBytes"`
	StagedPath      string           `json:"stagedPath,omitempty"`
	ErrorMessage    string           `json:"errorMessage,omitempty"`
}

// Updater performs resumable HTTP Range downloads, SHA-512 + Ed25519 verification,
// atomic binary/bundle replacement with rollback backup, and full FSM state transitions.
type Updater struct {
	Client         *http.Client
	PublicKey      ed25519.PublicKey // optional; when non-empty, signature verification is mandatory
	CurrentVersion string
	StageDir       string

	mu        sync.RWMutex
	snapshot  UpdateSnapshot
	listeners []func(UpdateSnapshot)
}

// Snapshot returns the current updater FSM snapshot.
func (u *Updater) Snapshot() UpdateSnapshot {
	u.mu.RLock()
	defer u.mu.RUnlock()
	snap := u.snapshot
	if snap.Phase == "" {
		snap.Phase = UpdateIdle
	}
	if snap.CurrentVersion == "" {
		snap.CurrentVersion = u.CurrentVersion
	}
	return snap
}

// OnChange registers a state-change listener invoked whenever the updater FSM transitions.
func (u *Updater) OnChange(fn func(UpdateSnapshot)) {
	if fn == nil {
		return
	}
	u.mu.Lock()
	u.listeners = append(u.listeners, fn)
	u.mu.Unlock()
}

func (u *Updater) setSnapshot(next UpdateSnapshot) UpdateSnapshot {
	if next.CurrentVersion == "" {
		next.CurrentVersion = u.CurrentVersion
	}
	u.mu.Lock()
	u.snapshot = next
	ls := append([]func(UpdateSnapshot){}, u.listeners...)
	u.mu.Unlock()
	for _, fn := range ls {
		fn(next)
	}
	return next
}

// CheckForUpdate executes the checking -> available|idle|error FSM transition.
func (u *Updater) CheckForUpdate(ctx context.Context, manifestURL string) (UpdateSnapshot, error) {
	u.setSnapshot(UpdateSnapshot{Phase: UpdateChecking, CurrentVersion: u.CurrentVersion})
	m, err := u.CheckRelease(ctx, manifestURL)
	if err != nil {
		snap := u.setSnapshot(UpdateSnapshot{
			Phase:          UpdateError,
			CurrentVersion: u.CurrentVersion,
			ErrorMessage:   err.Error(),
		})
		return snap, err
	}
	if m.Version == u.CurrentVersion {
		snap := u.setSnapshot(UpdateSnapshot{
			Phase:          UpdateIdle,
			CurrentVersion: u.CurrentVersion,
		})
		return snap, nil
	}
	snap := u.setSnapshot(UpdateSnapshot{
		Phase:          UpdateAvailable,
		CurrentVersion: u.CurrentVersion,
		Available:      m,
		TotalBytes:     m.SizeBytes,
	})
	return snap, nil
}

// DownloadUpdate downloads and verifies the available release, driving downloading -> ready|error.
func (u *Updater) DownloadUpdate(ctx context.Context, manifest *ReleaseManifest) (UpdateSnapshot, error) {
	if manifest == nil {
		cur := u.Snapshot()
		manifest = cur.Available
	}
	if manifest == nil {
		err := errors.New("updater: no available release manifest")
		return u.setSnapshot(UpdateSnapshot{Phase: UpdateError, ErrorMessage: err.Error()}), err
	}
	u.setSnapshot(UpdateSnapshot{
		Phase:          UpdateDownloading,
		CurrentVersion: u.CurrentVersion,
		Available:      manifest,
		TotalBytes:     manifest.SizeBytes,
	})
	staged, err := u.DownloadResumable(ctx, manifest, func(done, total int64) {
		u.setSnapshot(UpdateSnapshot{
			Phase:           UpdateDownloading,
			CurrentVersion:  u.CurrentVersion,
			Available:       manifest,
			DownloadedBytes: done,
			TotalBytes:      total,
		})
	})
	if err != nil {
		snap := u.setSnapshot(UpdateSnapshot{
			Phase:          UpdateError,
			CurrentVersion: u.CurrentVersion,
			Available:      manifest,
			ErrorMessage:   err.Error(),
		})
		return snap, err
	}
	snap := u.setSnapshot(UpdateSnapshot{
		Phase:           UpdateReady,
		CurrentVersion:  u.CurrentVersion,
		Available:       manifest,
		DownloadedBytes: manifest.SizeBytes,
		TotalBytes:      manifest.SizeBytes,
		StagedPath:      staged,
	})
	return snap, nil
}

// ApplyUpdate atomically replaces targetPath (binary or macOS .app bundle directory)
// with the staged update, preserving a rollback backup at targetPath+".prev".
func (u *Updater) ApplyUpdate(targetPath string) (backupPath string, err error) {
	snap := u.Snapshot()
	if snap.Phase != UpdateReady || snap.StagedPath == "" {
		return "", errors.New("updater: no staged update ready to apply")
	}
	backup, err := AtomicReplace(targetPath, snap.StagedPath)
	if err != nil {
		u.setSnapshot(UpdateSnapshot{
			Phase:          UpdateError,
			CurrentVersion: u.CurrentVersion,
			Available:      snap.Available,
			StagedPath:     snap.StagedPath,
			ErrorMessage:   err.Error(),
		})
		return "", err
	}
	u.setSnapshot(UpdateSnapshot{
		Phase:          UpdateIdle,
		CurrentVersion: snap.Available.Version,
	})
	return backup, nil
}

// CheckRelease fetches and decodes a release.json manifest.
func (u *Updater) CheckRelease(ctx context.Context, manifestURL string) (*ReleaseManifest, error) {
	client := u.httpClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, fmt.Errorf("updater: build manifest request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("updater: fetch manifest: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("updater: manifest HTTP %d", resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, 1<<20)
	var m ReleaseManifest
	if err := json.NewDecoder(limited).Decode(&m); err != nil {
		return nil, fmt.Errorf("updater: decode manifest: %w", err)
	}
	if m.Version == "" || m.URL == "" || m.SHA512 == "" {
		return nil, errors.New("updater: incomplete release manifest")
	}
	return &m, nil
}

// DownloadResumable downloads manifest.URL into a .part file using HTTP Range resume when
// partial bytes already exist, verifies SHA-512 and Ed25519 signature, and atomically moves
// the verified payload into its final staged path.
func (u *Updater) DownloadResumable(ctx context.Context, manifest *ReleaseManifest, onProgress func(downloaded, total int64)) (string, error) {
	if manifest == nil {
		return "", errors.New("updater: nil manifest")
	}
	if err := u.VerifySignature(manifest); err != nil {
		return "", err
	}
	stageDir := u.StageDir
	if stageDir == "" {
		stageDir = os.TempDir()
	}
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		return "", fmt.Errorf("updater: create stage dir: %w", err)
	}

	safeVer := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(manifest.Version)
	partPath := filepath.Join(stageDir, "vibevalley-"+safeVer+".part")
	finalPath := filepath.Join(stageDir, "vibevalley-"+safeVer+".pkg")

	var existingSize int64
	if st, err := os.Stat(partPath); err == nil && !st.IsDir() {
		existingSize = st.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifest.URL, nil)
	if err != nil {
		return "", fmt.Errorf("updater: build download request: %w", err)
	}
	if existingSize > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existingSize))
	}

	resp, err := u.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("updater: download request: %w", err)
	}
	defer resp.Body.Close()

	var f *os.File
	var totalBytes int64 = manifest.SizeBytes
	switch resp.StatusCode {
	case http.StatusPartialContent:
		f, err = os.OpenFile(partPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
		if resp.ContentLength > 0 {
			totalBytes = existingSize + resp.ContentLength
		}
	case http.StatusOK:
		existingSize = 0
		f, err = os.OpenFile(partPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if resp.ContentLength > 0 {
			totalBytes = resp.ContentLength
		}
	default:
		return "", fmt.Errorf("updater: download HTTP %d", resp.StatusCode)
	}
	if err != nil {
		return "", fmt.Errorf("updater: open part file: %w", err)
	}

	downloaded := existingSize
	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return "", fmt.Errorf("updater: write part file: %w", werr)
			}
			downloaded += int64(n)
			if onProgress != nil {
				onProgress(downloaded, totalBytes)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			return "", fmt.Errorf("updater: stream body: %w", readErr)
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("updater: sync part file: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("updater: close part file: %w", err)
	}

	if err := VerifyFileSHA512(partPath, manifest.SHA512); err != nil {
		_ = os.Remove(partPath)
		return "", err
	}
	if err := os.Rename(partPath, finalPath); err != nil {
		return "", fmt.Errorf("updater: finalize staged artifact: %w", err)
	}
	return finalPath, nil
}

// VerifySignature checks manifest.Signature against u.PublicKey when a PublicKey is configured.
func (u *Updater) VerifySignature(manifest *ReleaseManifest) error {
	if len(u.PublicKey) == 0 {
		return nil
	}
	if manifest.Signature == "" {
		return errors.New("updater: missing Ed25519 signature")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(manifest.Signature)
	if err != nil {
		return fmt.Errorf("updater: decode signature: %w", err)
	}
	msg := []byte(strings.ToLower(strings.TrimSpace(manifest.SHA512)))
	if !ed25519.Verify(u.PublicKey, msg, sigBytes) {
		return errors.New("updater: invalid Ed25519 signature")
	}
	return nil
}

// VerifyFileSHA512 hashes path and verifies it equals expectedHex (case-insensitive).
func VerifyFileSHA512(path, expectedHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("updater: open for sha512: %w", err)
	}
	defer f.Close()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("updater: hash file: %w", err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if got != want {
		return fmt.Errorf("updater: sha512 mismatch (got %s, want %s)", got, want)
	}
	return nil
}

// AtomicReplace atomically swaps a file or macOS `.app` bundle directory at targetPath
// with stagedPath while keeping a rollback backup at targetPath+".prev".
// If promoting stagedPath fails, the previous bundle/binary is automatically restored.
func AtomicReplace(targetPath, stagedPath string) (backupPath string, err error) {
	if strings.TrimSpace(targetPath) == "" || strings.TrimSpace(stagedPath) == "" {
		return "", errors.New("updater: targetPath and stagedPath are required")
	}
	if _, err := os.Stat(stagedPath); err != nil {
		return "", fmt.Errorf("updater: staged path missing: %w", err)
	}
	backupPath = targetPath + ".prev"
	_ = os.RemoveAll(backupPath)

	hadTarget := false
	if _, statErr := os.Stat(targetPath); statErr == nil {
		hadTarget = true
		if err := os.Rename(targetPath, backupPath); err != nil {
			return "", fmt.Errorf("updater: move current target to backup: %w", err)
		}
	}
	if err := os.Rename(stagedPath, targetPath); err != nil {
		if hadTarget {
			_ = os.Rename(backupPath, targetPath)
		}
		return "", fmt.Errorf("updater: promote staged update: %w", err)
	}
	return backupPath, nil
}

// AtomicSwap is an alias for AtomicReplace preserved for existing callers.
func AtomicSwap(targetPath, stagedPath string) (backupPath string, err error) {
	return AtomicReplace(targetPath, stagedPath)
}

// ExtractLoginPath extracts the shell PATH wrapped between __VV_PATH__ and __VV_END__,
// matching apps/mac/src/platform/update/bundle.rs.
func ExtractLoginPath(output string) (string, bool) {
	_, rest, ok := strings.Cut(output, "__VV_PATH__")
	if !ok {
		return "", false
	}
	p, _, ok := strings.Cut(rest, "__VV_END__")
	if !ok || p == "" {
		return "", false
	}
	return p, true
}

// MergePathEntries merges existing PATH entries with login-shell PATH entries without duplicates,
// keeping unique existing entries first, then login entries, matching bundle.rs.
func MergePathEntries(existing, login string) string {
	sep := string(os.PathListSeparator)
	splitClean := func(raw string) []string {
		var out []string
		for part := range strings.SplitSeq(raw, sep) {
			if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	existingParts := splitClean(existing)
	loginParts := splitClean(login)
	loginSet := make(map[string]bool, len(loginParts))
	for _, p := range loginParts {
		loginSet[p] = true
	}

	seen := make(map[string]bool, len(existingParts)+len(loginParts))
	merged := make([]string, 0, len(existingParts)+len(loginParts))
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			merged = append(merged, p)
		}
	}
	for _, p := range existingParts {
		if !loginSet[p] {
			add(p)
		}
	}
	for _, p := range loginParts {
		add(p)
	}
	for _, p := range existingParts {
		add(p)
	}
	return strings.Join(merged, sep)
}

func (u *Updater) httpClient() *http.Client {
	if u.Client != nil {
		return u.Client
	}
	return http.DefaultClient
}
