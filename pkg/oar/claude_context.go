package oar

import (
	"context"
	"encoding/json"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const qwenContextReadbackTimeout = 1 * time.Second

// ContextCategoryKind classifies a runtime-reported context category.
type contextCategoryKind string

const (
	contextCategoryUsed     contextCategoryKind = "used"
	contextCategoryDeferred contextCategoryKind = "deferred"
	contextCategoryReserved contextCategoryKind = "reserved"
	contextCategoryFree     contextCategoryKind = "free"
	contextCategoryUnknown  contextCategoryKind = "unknown"
)

// ContextItem is one itemized entry inside a ContextCategory (e.g. a skill, MCP tool, or memory file).
type contextItem struct {
	Name   string `json:"name"`
	Tokens uint64 `json:"tokens"`
}

// ContextCategory is one category in a session's ContextBreakdown.
type contextCategory struct {
	Name   string              `json:"name"`
	Tokens uint64              `json:"tokens"`
	Kind   contextCategoryKind `json:"kind"`
	Items  []contextItem       `json:"items,omitempty"`
}

// ContextBreakdown reports what fills a live session's context window by native categories.
type contextBreakdown struct {
	Tokens        uint64            `json:"tokens"`
	ContextWindow uint64            `json:"contextWindow"`
	Categories    []contextCategory `json:"categories"`
}

// ParseClaudeContextBreakdown projects Claude's `get_context_usage` (`detail: "full"`) response payload.
func parseClaudeContextBreakdown(payload json.RawMessage) (*contextBreakdown, error) {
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

	itemsByCat := make(map[string][]contextItem, 5)
	for _, mf := range wire.MemoryFiles {
		if mf.Path != "" && mf.Tokens != nil {
			itemsByCat["Memory files"] = append(itemsByCat["Memory files"], contextItem{Name: mf.Path, Tokens: *mf.Tokens})
		}
	}
	if wire.Skills != nil {
		for _, sk := range wire.Skills.SkillFrontmatter {
			if sk.Name != "" && sk.Tokens != nil {
				itemsByCat["Skills"] = append(itemsByCat["Skills"], contextItem{Name: sk.Name, Tokens: *sk.Tokens})
			}
		}
	}
	for _, ag := range wire.Agents {
		if ag.AgentType != "" && ag.Tokens != nil {
			itemsByCat["Custom agents"] = append(itemsByCat["Custom agents"], contextItem{Name: ag.AgentType, Tokens: *ag.Tokens})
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
		item := contextItem{Name: tool.Name, Tokens: *tool.Tokens}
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

	cats := make([]contextCategory, 0, len(wire.Categories))
	for _, c := range wire.Categories {
		if c.Name == "" || c.Tokens == nil {
			continue
		}
		var kind contextCategoryKind
		switch c.Kind {
		case "used":
			kind = contextCategoryUsed
		case "deferred":
			kind = contextCategoryDeferred
		case "buffer":
			kind = contextCategoryReserved
		case "free":
			kind = contextCategoryFree
		default:
			kind = contextCategoryUnknown
		}
		cats = append(cats, contextCategory{
			Name:   c.Name,
			Tokens: *c.Tokens,
			Kind:   kind,
			Items:  itemsByCat[c.Name],
		})
	}
	return &contextBreakdown{
		Tokens:        *wire.TotalTokens,
		ContextWindow: *wire.MaxTokens,
		Categories:    cats,
	}, nil
}

// ParseQwenContextUsage parses Qwen's `get_context_usage` (`show_details: false`) control response payload.
// Estimated counts (`isEstimated: true`) are ignored for tokens, matching upstream `qwenContextUsage`.
func parseQwenContextUsage(payload json.RawMessage) (tokens uint64, window uint64, ok bool) {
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
			if used, win, ok := parseQwenContextUsage(res.Value); ok {
				s.core.UpdateContextWindow(used, win)
			}
		}
	case <-ctx.Done():
	}
}
