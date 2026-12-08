package acp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/kit/oar/core"
)

func contentText(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", false
	}
	switch trimmed[0] {
	case '[':
		items := decodeJSONArray(trimmed)
		var parts []string
		for _, item := range items {
			if t, ok := contentText(item); ok {
				parts = append(parts, t)
			}
		}
		if len(parts) == 0 {
			return "", false
		}
		return strings.Join(parts, "\n"), true
	case '{':
		obj := decodeJSONObj(trimmed)
		if obj == nil {
			return "", false
		}
		typ, _ := getObjString(obj, "type")
		switch typ {
		case "content":
			return contentText(obj["content"])
		case "diff", "terminal":
			return "", false
		default:
			return getObjString(obj, "text")
		}
	default:
		return "", false
	}
}

type toolDiff struct {
	path    string
	created bool
}

type toolState struct {
	started   bool
	finished  bool
	name      string
	kind      string
	input     json.RawMessage
	diffs     []toolDiff
	locations []string
}

// Projector folds ACP `session/update` payloads into OAR EventKinds.
type Projector struct {
	flavor AcpFlavor
	tools  map[string]*toolState
}

// NewProjector creates a Projector for generic ACP agents.
func NewProjector() *Projector {
	return NewProjectorForFlavor(FlavorGeneric)
}

// NewProjectorForFlavor creates a Projector configured for the given ACP flavor.
func NewProjectorForFlavor(flavor AcpFlavor) *Projector {
	return &Projector{
		flavor: flavor,
		tools:  make(map[string]*toolState),
	}
}

func isEmptyInput(input json.RawMessage) bool {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return true
	}
	if trimmed[0] == '{' {
		obj := decodeJSONObj(trimmed)
		return obj != nil && len(obj) == 0
	}
	return false
}

func (p *Projector) ensureMap() {
	if p.tools == nil {
		p.tools = make(map[string]*toolState)
	}
}

func (p *Projector) absorb(update json.RawMessage) (string, bool) {
	p.ensureMap()
	obj := decodeJSONObj(update)
	if obj == nil {
		return "", false
	}
	id, ok := getObjString(obj, "toolCallId")
	if !ok {
		return "", false
	}
	tool, exists := p.tools[id]
	if !exists {
		tool = &toolState{
			input: json.RawMessage("null"),
		}
		p.tools[id] = tool
	}
	// The opening title names the tool; later titles are progress text.
	if tool.name == "" {
		if title, ok := getObjString(obj, "title"); ok && title != "" {
			tool.name = title
		}
	}
	if kind, ok := getObjString(obj, "kind"); ok {
		tool.kind = kind
	}
	if rawInput, has := obj["rawInput"]; has && !isEmptyInput(rawInput) {
		switch p.flavor {
		case FlavorAntigravity:
			tool.input = normalizeToolInput(rawInput, tool.kind)
		default:
			tool.input = cloneRaw(rawInput)
		}
	}
	for _, item := range decodeJSONArray(obj["content"]) {
		if typ, ok := strOf(item, "type"); ok && typ == "diff" {
			if path, ok := strOf(item, "path"); ok {
				itemObj := decodeJSONObj(item)
				oldText, hasOld := itemObj["oldText"]
				created := !hasOld || isJSONNull(oldText)
				known := false
				for _, d := range tool.diffs {
					if d.path == path {
						known = true
						break
					}
				}
				if !known {
					tool.diffs = append(tool.diffs, toolDiff{path: path, created: created})
				}
			}
		}
	}
	for _, loc := range decodeJSONArray(obj["locations"]) {
		if path, ok := strOf(loc, "path"); ok {
			if !slices.Contains(tool.locations, path) {
				tool.locations = append(tool.locations, path)
			}
		}
	}
	return id, true
}

func (p *Projector) start(id string, out *[]core.EventKind) {
	tool, ok := p.tools[id]
	if !ok || tool.started {
		return
	}
	tool.started = true
	name := "tool"
	if tool.name != "" {
		name = tool.name
	} else if tool.kind != "" {
		name = tool.kind
	}
	var input json.RawMessage
	switch p.flavor {
	case FlavorAntigravity:
		input = normalizeToolInput(tool.input, tool.kind)
	default:
		input = cloneRaw(tool.input)
		if len(input) == 0 {
			input = json.RawMessage("null")
		}
	}
	*out = append(*out, core.EventKind{
		Type:  core.EventToolCallStarted,
		ID:    id,
		Name:  name,
		Input: input,
	})
}

// PermissionTool ensures a tool call the agent asks permission for has been announced.
func (p *Projector) PermissionTool(toolCall json.RawMessage) []core.EventKind {
	var out []core.EventKind
	if id, ok := p.absorb(toolCall); ok {
		p.start(id, &out)
	}
	return out
}

// Update folds one ACP `session/update` update object into OAR events.
func (p *Projector) Update(update json.RawMessage) []core.EventKind {
	var out []core.EventKind
	obj := decodeJSONObj(update)
	if obj == nil {
		return out
	}
	sessionUpdate, _ := getObjString(obj, "sessionUpdate")
	switch sessionUpdate {
	case "agent_message_chunk":
		if text, ok := contentText(obj["content"]); ok && text != "" {
			out = append(out, core.EventKind{
				Type: core.EventTextDelta,
				Text: text,
			})
		}
	case "agent_thought_chunk":
		if text, ok := contentText(obj["content"]); ok && text != "" {
			out = append(out, core.EventKind{
				Type: core.EventThinkingDelta,
				Text: text,
			})
		}
	case "tool_call", "tool_call_update":
		id, ok := p.absorb(update)
		if !ok {
			return out
		}
		status, _ := getObjString(obj, "status")
		terminal := status == "completed" || status == "failed" || status == "cancelled"
		// Agents often open a call before its arguments exist
		// (opencode: `rawInput: {}`); the start waits one update for them.
		tool := p.tools[id]
		hold := sessionUpdate == "tool_call" && !terminal && status != "in_progress" && tool != nil && isEmptyInput(tool.input)
		if !hold {
			p.start(id, &out)
		}
		tool = p.tools[id]
		if tool == nil {
			return out
		}
		if terminal && !tool.finished {
			tool.finished = true
			okStatus := status == "completed"
			var output string
			switch p.flavor {
			case FlavorAntigravity:
				if t, hasText := contentText(obj["content"]); hasText {
					output = normalizeToolText(t, tool.kind)
				} else if rawOut, hasRaw := obj["rawOutput"]; hasRaw {
					if norm, ok := normalizeToolOutput(rawOut, tool.kind); ok {
						output = norm
					} else {
						output = status
					}
				} else {
					output = status
				}
			default:
				if t, hasText := contentText(obj["content"]); hasText {
					output = t
				} else if rawOut, hasRaw := obj["rawOutput"]; hasRaw && !isJSONNull(rawOut) {
					if s, ok := decodeJSONString(rawOut); ok {
						output = s
					} else if s, ok := strOf(rawOut, "output"); ok {
						output = s
					} else {
						output = string(bytes.TrimSpace(rawOut))
					}
				} else {
					output = status
				}
			}
			out = append(out, core.EventKind{
				Type:   core.EventToolCallFinished,
				ID:     id,
				OK:     okStatus,
				Output: output,
			})
			if okStatus {
				if len(tool.diffs) > 0 {
					for _, d := range tool.diffs {
						change := core.FileModified
						if d.created {
							change = core.FileCreated
						}
						out = append(out, core.EventKind{
							Type:   core.EventFileChanged,
							Path:   d.path,
							Change: change,
						})
					}
				} else if tool.kind == "edit" || tool.kind == "delete" {
					change := core.FileModified
					if tool.kind == "delete" {
						change = core.FileDeleted
					}
					for _, loc := range tool.locations {
						out = append(out, core.EventKind{
							Type:   core.EventFileChanged,
							Path:   loc,
							Change: change,
						})
					}
				}
			}
		}
	}
	return out
}

// StopReasonFromReply maps an ACP `session/prompt` result's `stopReason` into an OAR StopReason and optional error message.
func StopReasonFromReply(reply json.RawMessage) (core.StopReason, *string) {
	reason, ok := strOf(reply, "stopReason")
	if !ok {
		msg := "unknown stop reason None"
		return core.StopError, &msg
	}
	switch reason {
	case "end_turn":
		return core.StopCompleted, nil
	case "cancelled":
		return core.StopAborted, nil
	case "max_turn_requests":
		return core.StopMaxTurns, nil
	case "max_tokens":
		msg := "the model ran out of output tokens"
		return core.StopError, &msg
	case "refusal":
		msg := "the model refused to continue"
		return core.StopError, &msg
	default:
		msg := fmt.Sprintf("unknown stop reason Some(%q)", reason)
		return core.StopError, &msg
	}
}

type acpTextBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type acpResourceLinkBlock struct {
	Type string `json:"type"`
	Name string `json:"name"`
	URI  string `json:"uri"`
}

type acpImageBlock struct {
	Type     string `json:"type"`
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

// PromptBlocks projects OAR ContentBlocks into ACP `session/prompt` content blocks.
func PromptBlocks(cwd string, imageInput bool, content []core.ContentBlock) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(content))
	for _, block := range content {
		switch block.Kind {
		case core.ContentText:
			out = append(out, mustMarshalJSON(acpTextBlock{
				Type: "text",
				Text: block.Text,
			}))
		case core.ContentFile:
			if block.Lines == nil {
				full := core.AbsolutePath(cwd, block.Path)
				name := filepath.Base(full)
				if name == "." || name == string(filepath.Separator) {
					name = ""
				}
				out = append(out, mustMarshalJSON(acpResourceLinkBlock{
					Type: "resource_link",
					Name: name,
					URI:  "file://" + full,
				}))
			} else {
				text, err := core.FileAsText(cwd, block.Path, block.Lines)
				if err != nil {
					return nil, err
				}
				out = append(out, mustMarshalJSON(acpTextBlock{
					Type: "text",
					Text: text,
				}))
			}
		case core.ContentImage:
			if !imageInput {
				return nil, core.Rejected(core.RejectionUnsupported, "this agent does not take image input")
			}
			mime, data, err := core.ReadImageBytes(cwd, block.Path, func(full string) string {
				return fmt.Sprintf("%s: unknown image type", full)
			})
			if err != nil {
				return nil, err
			}
			out = append(out, mustMarshalJSON(acpImageBlock{
				Type:     "image",
				MimeType: mime,
				Data:     base64.StdEncoding.EncodeToString(data),
			}))
		default:
			out = append(out, mustMarshalJSON(acpTextBlock{
				Type: "text",
				Text: block.Text,
			}))
		}
	}
	return out, nil
}
