package vfs

import (
	"bytes"
	"context"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/kit/core"
)

const maxSearchLineBytes = 2000

func compileSearchRegexp(pattern string, opts SearchOptions) (*regexp.Regexp, error) {
	expr := pattern
	if !opts.Regex {
		expr = regexp.QuoteMeta(pattern)
	}
	if opts.WholeWord {
		expr = `\b(?:` + expr + `)\b`
	}
	if !opts.CaseSensitive {
		expr = `(?i)` + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, patternErr(err)
	}
	return re, nil
}

func truncateLineUTF8(line string) string {
	if len(line) <= maxSearchLineBytes {
		return line
	}
	cut := maxSearchLineBytes
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return line[:cut]
}

func searchOneFile(re *regexp.Regexp, path string, beforeCtx, afterCtx int, stop *atomic.Bool) []SearchHit {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil
	}

	rawLines := bytes.Split(data, []byte{'\n'})
	// Drop trailing empty split element after final newline.
	if len(rawLines) > 0 && len(rawLines[len(rawLines)-1]) == 0 {
		rawLines = rawLines[:len(rawLines)-1]
	}

	var hits []SearchHit
	for idx, raw := range rawLines {
		if stop.Load() {
			break
		}
		if len(raw) > 0 && raw[len(raw)-1] == '\r' {
			raw = raw[:len(raw)-1]
		}
		if !re.Match(raw) {
			continue
		}
		lineStr := truncateLineUTF8(strings.ToValidUTF8(string(raw), "\uFFFD"))
		all := re.FindAllStringIndex(lineStr, -1)
		ranges := make([]ByteRange, 0, len(all))
		for _, pair := range all {
			if pair[1] > pair[0] {
				ranges = append(ranges, ByteRange{Start: pair[0], End: pair[1]})
			}
		}

		var before []ContextLine
		if beforeCtx > 0 {
			start := max(idx-beforeCtx, 0)
			before = make([]ContextLine, 0, idx-start)
			for j := start; j < idx; j++ {
				bLine := rawLines[j]
				if len(bLine) > 0 && bLine[len(bLine)-1] == '\r' {
					bLine = bLine[:len(bLine)-1]
				}
				before = append(before, ContextLine{
					LineNo: uint32(j + 1),
					Line:   truncateLineUTF8(strings.ToValidUTF8(string(bLine), "\uFFFD")),
				})
			}
		}

		var after []ContextLine
		if afterCtx > 0 {
			end := min(idx+1+afterCtx, len(rawLines))
			after = make([]ContextLine, 0, end-(idx+1))
			for j := idx + 1; j < end; j++ {
				aLine := rawLines[j]
				if len(aLine) > 0 && aLine[len(aLine)-1] == '\r' {
					aLine = aLine[:len(aLine)-1]
				}
				after = append(after, ContextLine{
					LineNo: uint32(j + 1),
					Line:   truncateLineUTF8(strings.ToValidUTF8(string(aLine), "\uFFFD")),
				})
			}
		}

		hits = append(hits, SearchHit{
			Path:   path,
			LineNo: uint32(idx + 1),
			Line:   lineStr,
			Ranges: ranges,
			Before: before,
			After:  after,
		})
	}
	return hits
}

// Search searches file contents under root in parallel, honoring .gitignore and
// skipping binary files. Calls onHit serially as file batches arrive; returning
// false stops search early.
func Search(root, pattern string, opts SearchOptions, onHit func(SearchHit) bool) error {
	st, err := os.Stat(root)
	if err != nil {
		return ioErr(root, err)
	}
	if !st.IsDir() {
		return ioErr(root, "not a directory")
	}
	if pattern == "" {
		return nil
	}
	re, err := compileSearchRegexp(pattern, opts)
	if err != nil {
		return err
	}

	beforeCtx := opts.BeforeContext
	afterCtx := opts.AfterContext
	if opts.ContextLines > 0 {
		if beforeCtx == 0 {
			beforeCtx = opts.ContextLines
		}
		if afterCtx == 0 {
			afterCtx = opts.ContextLines
		}
	}

	var stop atomic.Bool
	hitCh := make(chan []SearchHit, 64)
	doneConsumer := make(chan struct{})

	var walkErr error
	var wg sync.WaitGroup
	tasks := core.NewTaskGroup(context.Background())
	wg.Add(1)
	tasks.Go("vfs-search", func(context.Context) {
		defer wg.Done()
		defer close(hitCh)
		walkErr = Walk(root, WalkOptions{
			MaxDepth:    opts.MaxDepth,
			MaxFileSize: opts.MaxFileSize,
		}, func(entry WalkEntry) bool {
			if stop.Load() {
				return false
			}
			if entry.Kind != EntryFile {
				return true
			}
			hits := searchOneFile(re, entry.Path, beforeCtx, afterCtx, &stop)
			if len(hits) == 0 {
				return true
			}
			select {
			case hitCh <- hits:
				return true
			case <-doneConsumer:
				return false
			}
		})
	})

	delivered := 0
consumerLoop:
	for batch := range hitCh {
		for _, hit := range batch {
			delivered++
			wantsMore := onHit == nil || onHit(hit)
			if !wantsMore || (opts.MaxResults > 0 && delivered >= opts.MaxResults) {
				stop.Store(true)
				close(doneConsumer)
				break consumerLoop
			}
		}
	}

	// Drain remaining buffered sends if producer hasn't observed stop yet.
	if !stop.Load() {
		close(doneConsumer)
	}
	wg.Wait()
	return walkErr
}
