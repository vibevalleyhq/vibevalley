// Package compaction implements Layer 2 context compaction: file-operation
// extraction, LLM summarization, CJK-aware token estimation, and optimistic
// durable checkpoint commits.
package compaction

import (
	"context"
	"encoding/json"
	"sync"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// Level classifies why context compaction was triggered.
type Level uint8

const (
	LevelManual Level = iota + 1
	LevelSoft
	LevelHard
	LevelOverflow
)

// Name returns the wire/entry label for level.
func (l Level) Name() string {
	switch l {
	case LevelManual:
		return "manual"
	case LevelSoft:
		return "soft"
	case LevelHard:
		return "hard"
	case LevelOverflow:
		return "overflow"
	default:
		return "manual"
	}
}

// EstimateStrTokens estimates token count for a single UTF-8 string
// (~4 ASCII bytes/tok, ~1.5 non-ASCII chars/tok).
func EstimateStrTokens(text string) int {
	asciiBytes := 0
	nonASCIIChars := 0
	for _, r := range text {
		if r < 128 {
			asciiBytes++
		} else {
			nonASCIIChars++
		}
	}
	return (asciiBytes+3)/4 + (nonASCIIChars*2+2)/3
}

// EstimateTokens computes CJK-aware token count estimation over durable entries.
func EstimateTokens(entries []durable.Entry) int {
	total := 0
	for _, entry := range entries {
		total += 16 + EstimateStrTokens(string(entry.Payload))
	}
	return total
}

// Compactor coordinates soft background, hard foreground, overflow, and manual compaction.
type Compactor struct {
	store      *durable.Store
	summarizer Summarizer

	mu       sync.Mutex
	active   map[string]struct{}
	idleCond *sync.Cond
	tasks    *kitcore.TaskGroup

	SoftTokens int
	HardTokens int
	KeepRecent int
}

// NewCompactor constructs a Compactor with default thresholds (88k soft / 120k hard / keep 4).
func NewCompactor(store *durable.Store, summarizer Summarizer) *Compactor {
	c := &Compactor{
		store:      store,
		summarizer: summarizer,
		active:     make(map[string]struct{}),
		tasks:      kitcore.NewTaskGroup(context.Background()),
		SoftTokens: 88_000,
		HardTokens: 120_000,
		KeepRecent: 4,
	}
	c.idleCond = sync.NewCond(&c.mu)
	return c
}

// Deterministic constructs a Compactor backed by DeterministicSummarizer.
func Deterministic(store *durable.Store) *Compactor {
	return NewCompactor(store, DeterministicSummarizer{})
}

// WithLLM constructs a Compactor backed by LlmSummarizer.
func WithLLM(store *durable.Store, client ai.ModelClient, model string) *Compactor {
	return NewCompactor(store, &LlmSummarizer{Client: client, Model: model})
}

// WithSummarizer returns a new Compactor sharing the same store and thresholds with a custom Summarizer.
func (c *Compactor) WithSummarizer(summarizer Summarizer) *Compactor {
	out := NewCompactor(c.store, summarizer)
	out.SoftTokens = c.SoftTokens
	out.HardTokens = c.HardTokens
	out.KeepRecent = c.KeepRecent
	return out
}

// Compact compacts visible entries in conv up to explicit (or len-keep-1 when nil).
func (c *Compactor) Compact(ctx context.Context, conv string, level Level, explicit *int64) (*durable.Entry, error) {
	var current durable.Conversation
	var entries []durable.Entry
	if err := c.store.Read(ctx, func(r *durable.Read) error {
		var err error
		current, err = r.Conversation(conv)
		if err != nil {
			return err
		}
		entries, err = r.VisibleEntries(conv)
		return err
	}); err != nil {
		return nil, err
	}

	keep := c.KeepRecent
	if level == LevelOverflow && keep > 1 {
		keep = 1
	}

	var cut int64
	if explicit != nil {
		cut = *explicit
	} else if len(entries) > keep {
		target := entries[len(entries)-keep-1]
		if target.Kind == "pi.compaction" {
			return nil, nil
		}
		cut = target.Seq
	} else {
		return nil, nil
	}

	selected := make([]durable.Entry, 0, len(entries))
	for _, e := range entries {
		if e.Kind == "pi.compaction" || e.Seq <= cut {
			selected = append(selected, e)
		}
	}
	if len(selected) == 0 {
		return nil, nil
	}
	from := selected[0].Seq
	for _, e := range selected[1:] {
		if e.Seq < from {
			from = e.Seq
		}
	}

	ops := ExtractFileOps(selected)
	summary, err := c.summarizer.Summarize(ctx, level, selected, &ops)
	if err != nil {
		return nil, err
	}
	tokenCount := int64(EstimateStrTokens(summary))
	opsBytes, err := json.Marshal(ops)
	if err != nil {
		return nil, durable.WrapError(durable.ErrJSON, "marshal file ops", err)
	}

	var committed *durable.Entry
	if err := c.store.Write(ctx, func(tx *durable.Tx) error {
		var err error
		committed, err = tx.Compact(conv, durable.Compaction{
			Level:      level.Name(),
			BaseHead:   current.HeadSeq,
			From:       from,
			Cut:        cut,
			Summary:    summary,
			TokenCount: tokenCount,
		})
		if err != nil {
			return err
		}
		if committed != nil {
			if _, err := tx.PutDocument(durable.ConversationScope, conv, "pi.file_ops", opsBytes); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return committed, nil
}

// BeforeRequest checks token thresholds and runs Hard compaction synchronously
// or spawns Soft compaction asynchronously via TaskGroup.
func (c *Compactor) BeforeRequest(ctx context.Context, conv string) error {
	var tokens int
	if err := c.store.Read(ctx, func(r *durable.Read) error {
		entries, err := r.VisibleEntries(conv)
		if err != nil {
			return err
		}
		tokens = EstimateTokens(entries)
		return nil
	}); err != nil {
		return err
	}

	if tokens >= c.HardTokens {
		_, err := c.Compact(ctx, conv, LevelHard, nil)
		return err
	}
	if tokens >= c.SoftTokens {
		c.mu.Lock()
		_, running := c.active[conv]
		if !running {
			c.active[conv] = struct{}{}
		}
		c.mu.Unlock()
		if !running {
			c.tasks.Go("agent.compaction.soft", func(bgCtx context.Context) {
				defer func() {
					c.mu.Lock()
					delete(c.active, conv)
					c.idleCond.Broadcast()
					c.mu.Unlock()
				}()
				_, _ = c.Compact(bgCtx, conv, LevelSoft, nil)
			})
		}
	}
	return nil
}

// Wait blocks until all background soft compaction tasks have completed.
func (c *Compactor) Wait() {
	c.mu.Lock()
	for len(c.active) > 0 {
		c.idleCond.Wait()
	}
	c.mu.Unlock()
}
