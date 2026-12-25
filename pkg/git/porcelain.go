package git

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	maxUntrackedLineCountFiles = 32
	maxUntrackedLineCountBytes = 1 << 20 // 1 MiB cap
)

func parseGitChange(code byte) ChangeKind {
	switch code {
	case 'M':
		return Modified
	case 'A':
		return Added
	case 'D':
		return Deleted
	case 'R':
		return Renamed
	case 'C':
		return Copied
	case 'T':
		return TypeChanged
	case 'U':
		return Conflicted
	default:
		return Unmodified
	}
}

func gitChangeCode(ch ChangeKind) string {
	switch ch {
	case Modified:
		return "M"
	case Added:
		return "A"
	case Deleted:
		return "D"
	case Renamed:
		return "R"
	case Copied:
		return "C"
	case TypeChanged:
		return "T"
	case Conflicted:
		return "U"
	default:
		return ""
	}
}

func nthSpaceField(record []byte, fields int) (string, error) {
	parts := bytes.SplitN(record, []byte{' '}, fields)
	if len(parts) < fields {
		return "", fmt.Errorf("malformed git status record: %q", string(record))
	}
	return string(parts[fields-1]), nil
}

func parsePorcelainV2Z(output []byte) (Status, error) {
	var st Status
	records := bytes.Split(output, []byte{0})
	for i := 0; i < len(records); i++ {
		rec := records[i]
		if len(rec) == 0 {
			continue
		}
		if rec[0] == '#' {
			applyPorcelainHeader(&st, rec)
			continue
		}
		entry, consumed, err := parsePorcelainEntry(records, i)
		if err != nil {
			return st, err
		}
		i += consumed
		if entry.Path != "" || entry.Worktree != Unmodified || entry.Index != Unmodified {
			st.Entries = append(st.Entries, entry)
		}
	}
	return st, nil
}

func applyPorcelainHeader(st *Status, rec []byte) {
	parts := strings.SplitN(string(rec), " ", 3)
	if len(parts) < 3 {
		return
	}
	key, val := parts[1], parts[2]
	switch key {
	case "branch.oid":
		if val != "(initial)" {
			st.Head = val
		}
	case "branch.head":
		if val != "(detached)" {
			st.Branch = val
		}
	case "branch.upstream":
		st.Upstream = val
	case "branch.ab":
		parseAheadBehind(st, val)
	}
}

func parseAheadBehind(st *Status, val string) {
	for p := range strings.SplitSeq(val, " ") {
		if after, ok := strings.CutPrefix(p, "+"); ok {
			if n, err := strconv.Atoi(after); err == nil {
				st.Ahead = n
			}
			continue
		}
		if after, ok := strings.CutPrefix(p, "-"); ok {
			if n, err := strconv.Atoi(after); err == nil {
				st.Behind = n
			}
		}
	}
}

func parsePorcelainEntry(records [][]byte, idx int) (StatusEntry, int, error) {
	rec := records[idx]
	switch rec[0] {
	case '1':
		if len(rec) < 5 || rec[1] != ' ' || rec[4] != ' ' {
			return StatusEntry{}, 0, fmt.Errorf("malformed git status 1-record: %q", string(rec))
		}
		p, err := nthSpaceField(rec, 9)
		if err != nil {
			return StatusEntry{}, 0, err
		}
		return StatusEntry{Path: p, Index: parseGitChange(rec[2]), Worktree: parseGitChange(rec[3])}, 0, nil
	case '2':
		if len(rec) < 5 || rec[1] != ' ' || rec[4] != ' ' {
			return StatusEntry{}, 0, fmt.Errorf("malformed git status 2-record: %q", string(rec))
		}
		p, err := nthSpaceField(rec, 10)
		if err != nil {
			return StatusEntry{}, 0, err
		}
		if idx+1 >= len(records) {
			return StatusEntry{}, 0, fmt.Errorf("rename record without origin path")
		}
		return StatusEntry{
			Path: p, OrigPath: string(records[idx+1]),
			Index: parseGitChange(rec[2]), Worktree: parseGitChange(rec[3]),
		}, 1, nil
	case 'u':
		p, err := nthSpaceField(rec, 11)
		if err != nil {
			return StatusEntry{}, 0, err
		}
		return StatusEntry{Path: p, Index: Conflicted, Worktree: Conflicted}, 0, nil
	case '?', '!':
		path := ""
		if len(rec) >= 2 {
			path = string(rec[2:])
		}
		wt := Untracked
		if rec[0] == '!' {
			wt = Ignored
		}
		return StatusEntry{Path: path, Index: Unmodified, Worktree: wt}, 0, nil
	default:
		return StatusEntry{}, 0, nil
	}
}

func (r Repo) buildChanges(entries []StatusEntry) []Change {
	if len(entries) == 0 {
		return nil
	}
	hasStaged, hasUnstaged := hasStagedOrUnstaged(entries)
	var unstagedStats, stagedStats map[string][2]int
	var wg sync.WaitGroup
	if hasUnstaged {
		wg.Go(func() { unstagedStats = r.parseNumstat(false) })
	}
	if hasStaged {
		wg.Go(func() { stagedStats = r.parseNumstat(true) })
	}
	wg.Wait()

	untrackedCounted := 0
	changes := make([]Change, 0, len(entries))
	for _, e := range entries {
		if e.Worktree == Ignored {
			continue
		}
		if e.Worktree == Untracked {
			added := 0
			if !strings.HasSuffix(e.Path, "/") && untrackedCounted < maxUntrackedLineCountFiles {
				added = countFileLines(filepath.Join(r.dir, filepath.FromSlash(e.Path)))
				untrackedCounted++
			}
			changes = append(changes, Change{Path: e.Path, Status: "A", Added: added, Staged: false})
			continue
		}
		changes = appendTrackedEntry(changes, e, stagedStats, unstagedStats)
	}
	return changes
}

func hasStagedOrUnstaged(entries []StatusEntry) (hasStaged, hasUnstaged bool) {
	for _, e := range entries {
		if e.Index != Unmodified {
			hasStaged = true
		}
		if e.Worktree != Unmodified && e.Worktree != Untracked && e.Worktree != Ignored {
			hasUnstaged = true
		}
	}
	return hasStaged, hasUnstaged
}

func appendTrackedEntry(changes []Change, e StatusEntry, stagedStats, unstagedStats map[string][2]int) []Change {
	if code := gitChangeCode(e.Index); code != "" {
		st := stagedStats[e.Path]
		changes = append(changes, Change{Path: e.Path, Status: code, Added: st[0], Removed: st[1], Staged: true})
	}
	if code := gitChangeCode(e.Worktree); code != "" {
		st := unstagedStats[e.Path]
		changes = append(changes, Change{Path: e.Path, Status: code, Added: st[0], Removed: st[1], Staged: false})
	}
	return changes
}

func (r Repo) parseNumstat(staged bool) map[string][2]int {
	args := []string{"diff", "--numstat"}
	if staged {
		args = []string{"diff", "--cached", "--numstat"}
	}
	out, err := r.runText(args...)
	if err != nil {
		return nil
	}
	res := make(map[string][2]int)
	for line := range strings.SplitSeq(out, "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		a, _ := strconv.Atoi(parts[0])
		d, _ := strconv.Atoi(parts[1])
		res[parts[2]] = [2]int{a, d}
	}
	return res
}

func countFileLines(fullPath string) int {
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxUntrackedLineCountBytes {
		return 0
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	return countStreamLines(f)
}

func countStreamLines(r io.Reader) int {
	buf := make([]byte, 32*1024)
	lines := 0
	checkedBinary := false
	hasData := false
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if !checkedBinary {
				checkedBinary = true
				if bytes.IndexByte(chunk[:min(len(chunk), 8192)], 0) >= 0 {
					return 0
				}
			}
			hasData = true
			lines += bytes.Count(chunk, []byte{'\n'})
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return 0
		}
	}
	if !hasData {
		return 0
	}
	return lines + 1
}
