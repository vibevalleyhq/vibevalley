package updater

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

const (
	swapFailedFile = "swap-failed.txt"
	swapScriptName = "swap.sh"
)

// swapScript runs in a detached process group after the app exits, replacing the
// running .app bundle atomically with rollback on failure and optional relaunch.
const swapScript = `#!/bin/sh
pid="$1"; current="$2"; next="$3"; old="$4"; reopen="$5"; state_dir="$6"; target_version="$7"; page="$8"
fail_file=""
if [ -n "$state_dir" ]; then
  /bin/mkdir -p "$state_dir" 2>/dev/null || true
  fail_file="$state_dir/swap-failed.txt"
  exec >>"$state_dir/swap.log" 2>&1
fi
fail() {
  reason="$1"
  printf 'swap failed (%s): %s\n' "${target_version:-unknown}" "$reason" >&2
  if [ -n "$fail_file" ]; then
    tmp_fail="$fail_file.tmp.$$"
    if printf '%s\n%s\n%s\n' "$target_version" "$reason" "$page" >"$tmp_fail" 2>/dev/null; then
      /bin/mv -f "$tmp_fail" "$fail_file" 2>/dev/null || /bin/rm -f "$tmp_fail" 2>/dev/null || true
    fi
  fi
  exit 1
}
while kill -0 "$pid" 2>/dev/null; do sleep 0.2; done
[ -d "$next" ] || fail "staged bundle is missing"
[ ! -e "$old" ] || fail "previous backup bundle already exists"
mv "$current" "$old" || fail "could not move current app aside"
if ! mv "$next" "$current"; then
  mv "$old" "$current" || true
  fail "could not move updated app into place"
fi
/bin/rm -rf "$old" >/dev/null 2>&1 || true
if [ -n "$fail_file" ]; then /bin/rm -f "$fail_file" >/dev/null 2>&1 || true; fi
if [ "$reopen" = 1 ]; then open "$current"; fi
`

func launchSwapHelper(pid int, parent, stageDir string, staged *stagedBundle, reopen bool) error {
	nextPath := filepath.Join(parent, fmt.Sprintf(".VibeValley-update-%d.app", pid))
	oldPath := filepath.Join(parent, fmt.Sprintf(".VibeValley-previous-%d.app", pid))
	_ = os.RemoveAll(nextPath)
	_ = os.RemoveAll(oldPath)

	if err := placeNextBundle(staged.appPath, nextPath); err != nil {
		_ = os.RemoveAll(nextPath)
		return fmt.Errorf("stage next bundle beside target: %v", err)
	}

	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		_ = os.RemoveAll(nextPath)
		return fmt.Errorf("prepare swap dir: %v", err)
	}
	scriptPath := filepath.Join(stageDir, swapScriptName)
	if err := os.WriteFile(scriptPath, []byte(swapScript), 0o700); err != nil {
		_ = os.RemoveAll(nextPath)
		return fmt.Errorf("write swap script: %v", err)
	}

	reopenFlag := "0"
	if reopen {
		reopenFlag = "1"
	}
	cmd := exec.Command(
		"/bin/sh",
		scriptPath,
		strconv.Itoa(pid),
		staged.bundlePath,
		nextPath,
		oldPath,
		reopenFlag,
		stageDir,
		staged.version,
		staged.page,
	)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	detachProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(nextPath)
		return fmt.Errorf("launch swap helper: %v", err)
	}
	_ = cmd.Process.Release()
	return nil
}

func placeNextBundle(stagedApp, nextPath string) error {
	if err := os.Rename(stagedApp, nextPath); err == nil {
		return nil
	}
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/usr/bin/ditto"); err == nil {
			out, err := exec.Command("/usr/bin/ditto", stagedApp, nextPath).CombinedOutput()
			if err != nil {
				return fmt.Errorf("ditto: %v (%s)", err, strings.TrimSpace(string(out)))
			}
			_ = os.RemoveAll(stagedApp)
			return nil
		}
	}
	if err := copyDirRecursive(stagedApp, nextPath); err != nil {
		return err
	}
	_ = os.RemoveAll(stagedApp)
	return nil
}

func copyDirRecursive(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, target)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
}

func verifyDownloadedArchive(zipPath string, expectedSize int64, expectedSHA512, fileName string) error {
	st, err := os.Stat(zipPath)
	if err != nil {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("%s: %v", fileName, err))
	}
	if st.Size() != expectedSize {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("%s: size mismatch (got %d, want %d)", fileName, st.Size(), expectedSize))
	}
	if err := verifyFileSHA512(zipPath, expectedSHA512); err != nil {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("%s: %v", fileName, err))
	}
	return inspectZipArchive(zipPath)
}

func inspectZipArchive(zipPath string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, fmt.Sprintf("zip: %v", err))
	}
	defer r.Close()

	var rootApp string
	for _, f := range r.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains symbolic links")
		}
		name := f.Name
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "\x00") {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains unsafe path")
		}
		parts := strings.Split(name, "/")
		if slices.Contains(parts, "..") {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains path traversal")
		}
		top := parts[0]
		if top == "__MACOSX" {
			continue
		}
		if !strings.HasSuffix(top, ".app") {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains paths outside its .app bundle")
		}
		if rootApp == "" {
			rootApp = top
		} else if rootApp != top {
			return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains multiple top-level bundles")
		}
	}
	if rootApp == "" {
		return failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains no .app bundle")
	}
	return nil
}

func extractZipBundle(ctx context.Context, zipPath, destDir string) error {
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/usr/bin/ditto"); err == nil {
			out, err := exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", zipPath, destDir).CombinedOutput()
			if err != nil {
				return fmt.Errorf("ditto: %v (%s)", err, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, "__MACOSX/") || f.Name == "__MACOSX" {
			continue
		}
		target := filepath.Join(destDir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), filepath.Clean(destDir)+string(os.PathSeparator)) {
			return errors.New("zip path escapes destination")
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, f.Mode().Perm()|0o700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := f.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func findUnpackedApp(dir, runningBundle string) (string, error) {
	if runningBundle != "" {
		expected := filepath.Join(dir, filepath.Base(runningBundle))
		if st, err := os.Stat(expected); err == nil && st.IsDir() {
			return expected, nil
		}
	}
	for _, name := range channelBundleNames {
		cand := filepath.Join(dir, name)
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand, nil
		}
	}
	return "", failUpdate(hostproto.UpdateFailureKindIntegrity, "update archive contains no VibeValley app bundle")
}

func clearUnpackedApps(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasSuffix(name, ".app") || name == "__MACOSX" {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
	}
}

func verifyCodesign(ctx context.Context, appPath string) (string, error) {
	verifyCmd := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", appPath)
	if out, err := verifyCmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	infoCmd := exec.CommandContext(ctx, "/usr/bin/codesign", "-dv", "--verbose=2", appPath)
	out, err := infoCmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("codesign info: %v", err)
	}
	return string(out), nil
}

func recoverSwapFailure(stageDir, currentVersion string) *UpdateSnapshot {
	marker := filepath.Join(stageDir, swapFailedFile)
	raw, err := os.ReadFile(marker)
	if err != nil {
		return nil
	}
	_ = os.Remove(marker)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) == 0 {
		return nil
	}
	target := strings.TrimSpace(lines[0])
	if target == "" || target == currentVersion {
		return nil
	}
	reason := "could not replace the application bundle"
	if len(lines) > 1 && strings.TrimSpace(lines[1]) != "" {
		reason = strings.TrimSpace(lines[1])
	}
	page := ""
	if len(lines) > 2 {
		page = strings.TrimSpace(lines[2])
	}
	return &UpdateSnapshot{
		Phase:        UpdateError,
		NextVersion:  target,
		Page:         page,
		FailureKind:  hostproto.UpdateFailureKindInstall,
		ErrorMessage: fmt.Sprintf("Failed to install %s: %s", target, reason),
	}
}

func cleanupOldVersionDirs(stageDir, keepVersion string) {
	entries, err := os.ReadDir(stageDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if name != keepVersion && isValidReleaseVersion(name) {
			_ = os.RemoveAll(filepath.Join(stageDir, name))
		}
	}
}

func cleanupStaleBundleLeftovers(bundlePath string) {
	parent := filepath.Dir(bundlePath)
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	ownPID := os.Getpid()
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, ok := leftoverBundlePID(e.Name())
		if !ok || pid == ownPID {
			continue
		}
		if processMissing(pid) {
			_ = os.RemoveAll(filepath.Join(parent, e.Name()))
		}
	}
}

func leftoverBundlePID(name string) (int, bool) {
	var rest string
	switch {
	case strings.HasPrefix(name, ".VibeValley-update-"):
		rest = strings.TrimPrefix(name, ".VibeValley-update-")
	case strings.HasPrefix(name, ".VibeValley-previous-"):
		rest = strings.TrimPrefix(name, ".VibeValley-previous-")
	default:
		return 0, false
	}
	digits, ok := strings.CutSuffix(rest, ".app")
	if !ok || digits == "" {
		return 0, false
	}
	pid, err := strconv.Atoi(digits)
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func dirWritable(dir string) bool {
	probe := filepath.Join(dir, fmt.Sprintf(".vibevalley-update-probe-%d-%d", os.Getpid(), time.Now().UnixNano()))
	f, err := os.OpenFile(probe, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	_ = os.Remove(probe)
	return true
}

// AtomicReplace atomically swaps a file or macOS `.app` bundle directory at targetPath
// with stagedPath while keeping a rollback backup at targetPath+".prev".
// If promoting stagedPath fails, the previous bundle/binary is automatically restored.
func atomicReplaceImpl(targetPath, stagedPath string) (backupPath string, err error) {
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
