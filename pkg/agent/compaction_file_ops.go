package agent

import (
	"encoding/json"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

// FileOps tracks deduplicated sorted read and modified file paths across a conversation.
type intFileOps struct {
	Read     []string `json:"read"`
	Modified []string `json:"modified"`
}

// AddRead records a read path in sorted deduplicated order.
func (f *intFileOps) AddRead(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	f.Read = insertSortedUnique(f.Read, path)
}

// AddModified records a modified path in sorted deduplicated order.
func (f *intFileOps) AddModified(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	f.Modified = insertSortedUnique(f.Modified, path)
}

// Merge merges another FileOps into f while keeping slices sorted and deduplicated.
func (f *intFileOps) Merge(other intFileOps) {
	for _, p := range other.Read {
		f.AddRead(p)
	}
	for _, p := range other.Modified {
		f.AddModified(p)
	}
}

func insertSortedUnique(list []string, item string) []string {
	idx, found := slices.BinarySearch(list, item)
	if found {
		return list
	}
	list = slices.Insert(list, idx, item)
	return list
}

type compactionEntryPayload struct {
	FileOps *intFileOps `json:"fileOps"`
	Summary string      `json:"summary"`
}

type assistantEntryPayload struct {
	ToolCalls []assistantToolCallPayload `json:"toolCalls"`
}

type assistantToolCallPayload struct {
	ToolName     string          `json:"toolName"`
	Name         string          `json:"name"`
	ArgsJSON     json.RawMessage `json:"argsJson"`
	RawArguments string          `json:"rawArguments"`
	Arguments    string          `json:"arguments"`
}

type pathArg struct {
	Path string `json:"path"`
}

func extractPathFromCall(call assistantToolCallPayload) string {
	if len(call.ArgsJSON) > 0 {
		var p pathArg
		if err := json.Unmarshal(call.ArgsJSON, &p); err == nil && strings.TrimSpace(p.Path) != "" {
			return strings.TrimSpace(p.Path)
		}
	}
	for _, raw := range []string{call.RawArguments, call.Arguments} {
		if raw == "" {
			continue
		}
		var p pathArg
		if err := json.Unmarshal([]byte(raw), &p); err == nil && strings.TrimSpace(p.Path) != "" {
			return strings.TrimSpace(p.Path)
		}
	}
	return ""
}

func parseRenderedFileOps(summary string, ops *intFileOps) {
	const openTag = "<file_ops>"
	const closeTag = "</file_ops>"
	_, after, ok := strings.Cut(summary, openTag)
	if !ok {
		return
	}
	rest := after
	body := rest
	if before, _, ok := strings.Cut(rest, closeTag); ok {
		body = before
	}
	const (
		secNone = iota
		secRead
		secModified
	)
	section := secNone
	for raw := range strings.SplitSeq(body, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "read:":
			section = secRead
		case line == "modified:":
			section = secModified
		case strings.HasPrefix(line, "- "):
			path := strings.TrimSpace(strings.TrimPrefix(line, "- "))
			if path == "" {
				continue
			}
			switch section {
			case secRead:
				ops.AddRead(path)
			case secModified:
				ops.AddModified(path)
			}
		}
	}
}

// ExtractFileOps extracts tracked read (read, grep, find) and modified (write, edit)
// file paths from durable entries, merging prior pi.compaction records.
func extractFileOps(entries []durable.Entry) intFileOps {
	var ops intFileOps
	for _, entry := range entries {
		switch entry.Kind {
		case "pi.compaction":
			var p compactionEntryPayload
			if err := json.Unmarshal(entry.Payload, &p); err == nil {
				if p.FileOps != nil {
					ops.Merge(*p.FileOps)
				}
				if p.Summary != "" {
					parseRenderedFileOps(p.Summary, &ops)
				}
			}
		case "pi.assistant":
			var p assistantEntryPayload
			if err := json.Unmarshal(entry.Payload, &p); err == nil {
				for _, call := range p.ToolCalls {
					name := call.ToolName
					if name == "" {
						name = call.Name
					}
					path := extractPathFromCall(call)
					if path == "" {
						continue
					}
					switch name {
					case "read", "grep", "find":
						ops.AddRead(path)
					case "write", "edit":
						ops.AddModified(path)
					}
				}
			}
		}
	}
	return ops
}

// RenderFileOps renders tracked read and modified paths as a <file_ops> XML block.
func renderFileOps(ops *intFileOps) string {
	if ops == nil || (len(ops.Read) == 0 && len(ops.Modified) == 0) {
		return ""
	}
	var b strings.Builder
	b.WriteString("<file_ops>\n")
	if len(ops.Read) > 0 {
		b.WriteString("read:\n")
		for _, p := range ops.Read {
			b.WriteString("- ")
			b.WriteString(p)
			b.WriteByte('\n')
		}
	}
	if len(ops.Modified) > 0 {
		b.WriteString("modified:\n")
		for _, p := range ops.Modified {
			b.WriteString("- ")
			b.WriteString(p)
			b.WriteByte('\n')
		}
	}
	b.WriteString("</file_ops>")
	return b.String()
}
