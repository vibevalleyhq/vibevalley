package oar

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const subagentDepthEnv = "OAR_SUBAGENT_DEPTH"

// ParseDepth parses an OAR_SUBAGENT_DEPTH environment variable string.
func ParseDepth(text string) (int, error) {
	s := strings.TrimSpace(text)
	if s == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, core.RejectedError(fmt.Sprintf("invalid_depth: invalid %s value", subagentDepthEnv))
	}
	return v, nil
}

// SubagentPool bounds subagent nesting depth and concurrency across a Registry.
type SubagentPool struct {
	registry      *Registry
	maxDepth      int
	maxConcurrent int
	currentDepth  *int
	mu            sync.Mutex
	closed        bool
	nextSlot      uint64
	active        map[uint64]core.Session
}

func NewSubagentPool(registry *Registry) *SubagentPool {
	return NewSubagentPoolWithLimits(registry, 1, 4, nil)
}

func NewSubagentPoolWithLimits(registry *Registry, maxDepth, maxConcurrent int, currentDepth *int) *SubagentPool {
	if maxDepth == 0 {
		maxDepth = 1
	} else if maxDepth < 0 {
		maxDepth = 0
	}
	if maxConcurrent <= 0 {
		maxConcurrent = 4
	}
	var cur *int
	if currentDepth != nil {
		v := *currentDepth
		cur = &v
	}
	return &SubagentPool{
		registry:      registry,
		maxDepth:      maxDepth,
		maxConcurrent: maxConcurrent,
		currentDepth:  cur,
		active:        make(map[uint64]core.Session),
	}
}

func (p *SubagentPool) Active() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.active)
}

func (p *SubagentPool) Spawn(ctx context.Context, runtimeID string, opts core.SessionOptions) (core.Session, error) {
	rt, err := p.registry.Require(runtimeID)
	if err != nil {
		return nil, err
	}
	var depth int
	if p.currentDepth != nil {
		depth = *p.currentDepth
	} else {
		var raw string
		found := false
		if opts.HasBaseEnv {
			for _, v := range slices.Backward(opts.BaseEnv) {
				if v.Key == subagentDepthEnv {
					raw = v.Value
					found = true
					break
				}
			}
		}
		if !found {
			raw = os.Getenv(subagentDepthEnv)
		}
		depth, err = ParseDepth(raw)
		if err != nil {
			return nil, err
		}
	}
	if depth >= p.maxDepth {
		return nil, core.RejectedError(fmt.Sprintf("depth_limit: reached nesting level %d", depth))
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, core.RejectedError("pool_closed: child pool closed")
	}
	if len(p.active) >= p.maxConcurrent {
		p.mu.Unlock()
		return nil, core.RejectedError("concurrency_limit: all child slots occupied")
	}
	slot := p.nextSlot
	p.nextSlot++
	p.active[slot] = nil
	p.mu.Unlock()

	filtered := opts.Env[:0]
	for _, kv := range opts.Env {
		if kv.Key != subagentDepthEnv {
			filtered = append(filtered, kv)
		}
	}
	opts.Env = append(filtered, core.EnvVar{Key: subagentDepthEnv, Value: strconv.Itoa(depth + 1)})

	inner, err := rt.Open(ctx, opts)
	if err != nil {
		p.mu.Lock()
		delete(p.active, slot)
		p.mu.Unlock()
		return nil, err
	}

	p.mu.Lock()
	if p.closed {
		delete(p.active, slot)
		p.mu.Unlock()
		inner.Dispose(ctx)
		return nil, core.RejectedError("pool_closed: child pool closed during launch")
	}
	p.active[slot] = inner
	p.mu.Unlock()

	return &pooledChildSession{
		Session: inner,
		pool:    p,
		slot:    slot,
	}, nil
}

func (p *SubagentPool) Close(ctx context.Context) {
	p.mu.Lock()
	p.closed = true
	children := p.active
	p.active = make(map[uint64]core.Session)
	p.mu.Unlock()

	for _, child := range children {
		if child != nil {
			child.Dispose(ctx)
		}
	}
}

type pooledChildSession struct {
	core.Session

	pool *SubagentPool
	slot uint64
}

func (c *pooledChildSession) release() {
	c.pool.mu.Lock()
	delete(c.pool.active, c.slot)
	c.pool.mu.Unlock()
}

func (c *pooledChildSession) Wait(ctx context.Context) error {
	err := c.Session.Wait(ctx)
	c.release()
	return err
}

func (c *pooledChildSession) Dispose(ctx context.Context) {
	c.Session.Dispose(ctx)
	c.release()
}

func (c *pooledChildSession) SignalDispose() {
	c.Session.SignalDispose()
	c.release()
}
