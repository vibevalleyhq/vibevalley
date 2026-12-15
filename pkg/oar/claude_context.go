package oar

import (
	"context"
	"encoding/json"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	claudeContextBreakdownTimeout = 10 * time.Second
	qwenContextReadbackTimeout    = 1 * time.Second
)

// ContextCategoryKind classifies a runtime-reported context category.
type ContextCategoryKind string

const (
	ContextCategoryUsed     ContextCategoryKind = "used"
	ContextCategoryDeferred ContextCategoryKind = "deferred"
	ContextCategoryReserved ContextCategoryKind = "reserved"
	ContextCategoryFree     ContextCategoryKind = "free"
	ContextCategoryUnknown  ContextCategoryKind = "unknown"
)

// ContextItem is one itemized entry inside a ContextCategory (e.g. a skill, MCP tool, or memory file).
type ContextItem struct {
	Name   string `json:"name"`
	Tokens uint64 `json:"tokens"`
}

// ContextCategory is one category in a session's ContextBreakdown.
type ContextCategory struct {
	Name   string              `json:"name"`
	Tokens uint64              `json:"tokens"`
	Kind   ContextCategoryKind `json:"kind"`
	Items  []ContextItem       `json:"items,omitempty"`
}

// ContextBreakdown reports what fills a live session's context window by native categories.
type ContextBreakdown struct {
	Tokens        uint64            `json:"tokens"`
	ContextWindow uint64            `json:"contextWindow"`
	Categories    []ContextCategory `json:"categories"`
}

// ModelRequest captures one attributed provider request built by the root agent's main loop.
type ModelRequest struct {
	At       string          `json:"at"`
	Format   string          `json:"format"`
	Body     json.RawMessage `json:"body,omitempty"`
	Withheld []string        `json:"withheld,omitempty"`
	Provider string          `json:"provider,omitempty"`
	Model    string          `json:"model,omitempty"`
}

// ContextBreakdownProvider may be implemented by a Session or CoreSession Driver that supports live context breakdown.
type ContextBreakdownProvider interface {
	ContextBreakdown(ctx context.Context) (*ContextBreakdown, error)
}

// ModelRequestProvider may be implemented by a Session or CoreSession Driver that captures attributed root model requests.
type ModelRequestProvider interface {
	LastModelRequest(ctx context.Context) (*ModelRequest, error)
}

// ReadContextBreakdown queries the live context window breakdown for sess without recording a prompt turn.
func ReadContextBreakdown(ctx context.Context, sess core.Session) (*ContextBreakdown, error) {
	if sess == nil {
		return nil, core.UnsupportedError("context_breakdown", "session is nil")
	}
	if p, ok := sess.(ContextBreakdownProvider); ok {
		return p.ContextBreakdown(ctx)
	}
	if cs, ok := sess.(*core.CoreSession); ok {
		if p, ok := cs.Driver().(ContextBreakdownProvider); ok {
			return p.ContextBreakdown(ctx)
		}
	}
	return nil, core.UnsupportedError("context_breakdown", sess.RuntimeID()+" does not expose live context breakdown")
}

// ReadLastModelRequest reads the latest attributed root model request captured for sess, if supported.
func ReadLastModelRequest(ctx context.Context, sess core.Session) (*ModelRequest, error) {
	if sess == nil {
		return nil, core.UnsupportedError("last_model_request", "session is nil")
	}
	if p, ok := sess.(ModelRequestProvider); ok {
		return p.LastModelRequest(ctx)
	}
	if cs, ok := sess.(*core.CoreSession); ok {
		if p, ok := cs.Driver().(ModelRequestProvider); ok {
			return p.LastModelRequest(ctx)
		}
	}
	return nil, core.UnsupportedError("last_model_request", sess.RuntimeID()+" does not expose root model request capture")
}

// ParseClaudeContextBreakdown projects Claude's `get_context_usage` (`detail: "full"`) response payload.
func ParseClaudeContextBreakdown(payload json.RawMessage) (*ContextBreakdown, error) {
	var wire struct {
		TotalTokens *uint64 `json:"totalTokens"`
		MaxTokens   *uint64 `json:"maxTokens"`
		Categories  []struct {
			Name   string  `json:"name"`
			Tokens *uint64 `json:"tokens"`
			Kind   string  `json:"kind"`
		} `json:"categories"`
		MemoryFiles []struct {
			Path   string  `json:"path"`
			Tokens *uint64 `json:"tokens"`
		} `json:"memoryFiles"`
		Skills *struct {
			SkillFrontmatter []struct {
				Name   string  `json:"name"`
				Tokens *uint64 `json:"tokens"`
			} `json:"skillFrontmatter"`
		} `json:"skills"`
		Agents []struct {
			AgentType string  `json:"agentType"`
			Tokens    *uint64 `json:"tokens"`
		} `json:"agents"`
		McpTools []struct {
			Name     string  `json:"name"`
			Tokens   *uint64 `json:"tokens"`
			IsLoaded bool    `json:"isLoaded"`
		} `json:"mcpTools"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		return nil, core.ProtocolError("decode claude context breakdown: " + err.Error())
	}
	if wire.TotalTokens == nil || wire.MaxTokens == nil {
		return nil, core.ProtocolError("claude get_context_usage answer has no totalTokens or maxTokens")
	}

	categorySet := make(map[string]bool, len(wire.Categories))
	for _, c := range wire.Categories {
		if c.Name != "" {
			categorySet[c.Name] = true
		}
	}

	itemsByCat := make(map[string][]ContextItem, 5)
	for _, mf := range wire.MemoryFiles {
		if mf.Path != "" && mf.Tokens != nil {
			itemsByCat["Memory files"] = append(itemsByCat["Memory files"], ContextItem{Name: mf.Path, Tokens: *mf.Tokens})
		}
	}
	if wire.Skills != nil {
		for _, sk := range wire.Skills.SkillFrontmatter {
			if sk.Name != "" && sk.Tokens != nil {
				itemsByCat["Skills"] = append(itemsByCat["Skills"], ContextItem{Name: sk.Name, Tokens: *sk.Tokens})
			}
		}
	}
	for _, ag := range wire.Agents {
		if ag.AgentType != "" && ag.Tokens != nil {
			itemsByCat["Custom agents"] = append(itemsByCat["Custom agents"], ContextItem{Name: ag.AgentType, Tokens: *ag.Tokens})
		}
	}
	const (
		mcpLoaded   = "MCP tools"
		mcpDeferred = "MCP tools (deferred)"
	)
	bothMCP := categorySet[mcpLoaded] && categorySet[mcpDeferred]
	for _, tool := range wire.McpTools {
		if tool.Name == "" || tool.Tokens == nil {
			continue
		}
		item := ContextItem{Name: tool.Name, Tokens: *tool.Tokens}
		switch {
		case bothMCP && tool.IsLoaded:
			itemsByCat[mcpLoaded] = append(itemsByCat[mcpLoaded], item)
		case bothMCP && !tool.IsLoaded:
			itemsByCat[mcpDeferred] = append(itemsByCat[mcpDeferred], item)
		case categorySet[mcpLoaded]:
			itemsByCat[mcpLoaded] = append(itemsByCat[mcpLoaded], item)
		default:
			itemsByCat[mcpDeferred] = append(itemsByCat[mcpDeferred], item)
		}
	}

	cats := make([]ContextCategory, 0, len(wire.Categories))
	for _, c := range wire.Categories {
		if c.Name == "" || c.Tokens == nil {
			continue
		}
		var kind ContextCategoryKind
		switch c.Kind {
		case "used":
			kind = ContextCategoryUsed
		case "deferred":
			kind = ContextCategoryDeferred
		case "buffer":
			kind = ContextCategoryReserved
		case "free":
			kind = ContextCategoryFree
		default:
			kind = ContextCategoryUnknown
		}
		cats = append(cats, ContextCategory{
			Name:   c.Name,
			Tokens: *c.Tokens,
			Kind:   kind,
			Items:  itemsByCat[c.Name],
		})
	}
	return &ContextBreakdown{
		Tokens:        *wire.TotalTokens,
		ContextWindow: *wire.MaxTokens,
		Categories:    cats,
	}, nil
}

// ContextBreakdown queries Claude's control channel (`get_context_usage`, `detail: "full"`).
func (d *claudeDriver) ContextBreakdown(ctx context.Context) (*ContextBreakdown, error) {
	if d.shared.core.RuntimeID() != claudeID {
		return nil, core.UnsupportedError("context_breakdown", d.shared.core.RuntimeID()+" does not support full context breakdown")
	}
	if d.shared.core.IsDisposed() {
		return nil, nil
	}
	tCtx, cancel := context.WithTimeout(ctx, claudeContextBreakdownTimeout)
	defer cancel()
	resp, err := d.shared.call(tCtx, "context_breakdown_failed", struct {
		Subtype string `json:"subtype"`
		Detail  string `json:"detail"`
	}{Subtype: "get_context_usage", Detail: "full"})
	if err != nil {
		return nil, err
	}
	return ParseClaudeContextBreakdown(resp)
}

// ParseQwenContextUsage parses Qwen's `get_context_usage` (`show_details: false`) control response payload.
// Estimated counts (`isEstimated: true`) are ignored for tokens, matching upstream `qwenContextUsage`.
func ParseQwenContextUsage(payload json.RawMessage) (tokens uint64, window uint64, ok bool) {
	var wire struct {
		Subtype           string  `json:"subtype"`
		TotalTokens       *uint64 `json:"totalTokens"`
		ContextWindowSize *uint64 `json:"contextWindowSize"`
		IsEstimated       *bool   `json:"isEstimated"`
	}
	if json.Unmarshal(payload, &wire) != nil {
		return 0, 0, false
	}
	if wire.Subtype != "" && wire.Subtype != "get_context_usage" {
		return 0, 0, false
	}
	if wire.ContextWindowSize != nil && *wire.ContextWindowSize > 0 {
		window = *wire.ContextWindowSize
	}
	if wire.IsEstimated != nil && !*wire.IsEstimated && wire.TotalTokens != nil {
		tokens = *wire.TotalTokens
	}
	if tokens == 0 && window == 0 {
		return 0, 0, false
	}
	return tokens, window, window > 0
}

func (s *claudeShared) readbackQwenContextUsage() {
	if s.core.IsDisposed() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), qwenContextReadbackTimeout)
	defer cancel()
	ch, cleanup, err := s.sendControlRequest(struct {
		Subtype     string `json:"subtype"`
		ShowDetails bool   `json:"show_details"`
	}{Subtype: "get_context_usage", ShowDetails: false})
	if err != nil {
		return
	}
	defer cleanup()
	select {
	case res := <-ch:
		if res.OK {
			if used, win, ok := ParseQwenContextUsage(res.Value); ok {
				s.core.UpdateContextWindow(used, win)
			}
		}
	case <-ctx.Done():
	}
}
