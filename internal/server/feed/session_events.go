package feed

import "sync"

// sessionEventBus provides non-blocking, per-session coalesced wake notifications
// so embedded clients wake immediately when streaming session deltas arrive instead
// of polling on fixed timers.
type sessionEventBus struct {
	mu     sync.Mutex
	subs   map[string]map[chan struct{}]struct{}
	closed bool
}

func (b *sessionEventBus) subscribe(sessionID string) (<-chan struct{}, func(), bool) {
	if sessionID == "" {
		return nil, nil, false
	}
	ch := make(chan struct{}, 1)
	b.mu.Lock()
	if b.closed {
		close(ch)
		b.mu.Unlock()
		return ch, func() {}, false
	}
	if b.subs == nil {
		b.subs = make(map[string]map[chan struct{}]struct{})
	}
	set := b.subs[sessionID]
	if set == nil {
		set = make(map[chan struct{}]struct{})
		b.subs[sessionID] = set
	}
	set[ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			if set := b.subs[sessionID]; set != nil {
				delete(set, ch)
				if len(set) == 0 {
					delete(b.subs, sessionID)
				}
			}
			b.mu.Unlock()
		})
	}, true
}

func (b *sessionEventBus) notify(sessionID string) {
	if sessionID == "" {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	if set := b.subs[sessionID]; len(set) > 0 {
		for ch := range set {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
	b.mu.Unlock()
}

func (b *sessionEventBus) close() {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		for sid, set := range b.subs {
			for ch := range set {
				close(ch)
			}
			delete(b.subs, sid)
		}
	}
	b.mu.Unlock()
}

// NotifySessionEvent wakes subscribers watching sessionID with coalesced, non-blocking delivery.
func (f *StateFeed) NotifySessionEvent(sessionID string) {
	if f == nil || sessionID == "" {
		return
	}
	f.sessionEvents.notify(sessionID)
}

// SubscribeSessionEvents subscribes to coalesced push wakeups for sessionID.
func (f *StateFeed) SubscribeSessionEvents(sessionID string) (<-chan struct{}, func(), bool) {
	if f == nil || sessionID == "" {
		return nil, nil, false
	}
	return f.sessionEvents.subscribe(sessionID)
}
