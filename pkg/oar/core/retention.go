package core

import (
	"encoding/json"
)

// ContextWindowUsage summarizes the latest known context window occupancy for a session.
type ContextWindowUsage struct {
	Tokens        uint64  `json:"tokens"`
	ContextWindow uint64  `json:"contextWindow"`
	Percent       float64 `json:"percent"`
}

// ReadContextWindow returns the latest context-window reading for sess, or nil if unknown.
func ReadContextWindow(sess Session) *ContextWindowUsage {
	if sess == nil {
		return nil
	}
	if cs, ok := sess.(*CoreSession); ok {
		cs.core.mu.Lock()
		pair := cs.core.state.Billing.Meter.LastContextPair
		cs.core.mu.Unlock()
		if pair != nil && pair[1] > 0 {
			return &ContextWindowUsage{
				Tokens:        pair[0],
				ContextWindow: pair[1],
				Percent:       float64(pair[0]) / float64(pair[1]) * 100.0,
			}
		}
	}
	return nil
}

// SetRetainedBytes configures the in-memory payload byte cap for retained records and events.
// A limit of 0 leaves the ring buffers untrimmed; live subscribers and disk RecordTo files always
// receive full un-elided payloads before older in-memory frames are elided.
func (c *SessionCore) SetRetainedBytes(limit uint64) {
	c.mu.Lock()
	c.state.Recording.RetainedBytes = limit
	if limit > 0 {
		c.state.Recording.elideToLimit()
		elideEventRing(&c.state.EventHub, limit)
	}
	c.mu.Unlock()
}

// UpdateContextWindow records a fresh native context-window reading (usedTokens, windowTokens)
// onto the root session billing meter and emits a voyage usage record so ContextUsage() reflects it.
func (c *SessionCore) UpdateContextWindow(usedTokens, windowTokens uint64) {
	if windowTokens == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Lifecycle.Ended {
		return
	}
	pair := [2]uint64{usedTokens, windowTokens}
	c.state.Billing.Meter.LastContextPair = &pair

	pct := float64(usedTokens) / float64(windowTokens) * 100.0
	rec := NewVoyageRecord(VoyageFrame, c.SessionID(), NowMs())
	rec.FrameType = "context_readback"
	rec.Events = append(rec.Events, mustJSON(struct {
		Kind  string `json:"kind"`
		Usage struct {
			Context struct {
				Tokens        uint64  `json:"tokens"`
				ContextWindow uint64  `json:"contextWindow"`
				Percent       float64 `json:"percent"`
			} `json:"context"`
		} `json:"usage"`
	}{
		Kind: "usage",
		Usage: struct {
			Context struct {
				Tokens        uint64  `json:"tokens"`
				ContextWindow uint64  `json:"contextWindow"`
				Percent       float64 `json:"percent"`
			} `json:"context"`
		}{
			Context: struct {
				Tokens        uint64  `json:"tokens"`
				ContextWindow uint64  `json:"contextWindow"`
				Percent       float64 `json:"percent"`
			}{
				Tokens:        usedTokens,
				ContextWindow: windowTokens,
				Percent:       pct,
			},
		},
	}))
	c.recordLocked(rec)
}

func (rs *RecordState) pushRetainedRecord(rec VoyageRecord) {
	rs.RecordHub.push(rec)
	if rs.RetainedBytes > 0 {
		rs.elideToLimit()
	}
}

func (c *SessionCore) pushRetainedEventLocked(ev Event) {
	c.state.EventHub.push(ev)
	if c.state.Recording.RetainedBytes > 0 {
		elideEventRing(&c.state.EventHub, c.state.Recording.RetainedBytes)
	}
}

func recordPayloadBytes(rec *VoyageRecord) uint64 {
	if rec.Elided {
		return 0
	}
	size := uint64(len(rec.Raw))
	for _, ev := range rec.Events {
		obj := decodeJSONObj(ev)
		if obj == nil {
			continue
		}
		k, _ := getStringField(obj, "kind")
		switch k {
		case "tool_call_started", "tool_call_input", "tool_call_input_delta", "tool_call_progress", "tool_call_ended":
			size += uint64(len(ev))
		}
	}
	for i := range rec.NativeEvents {
		size += eventPayloadBytes(&rec.NativeEvents[i])
	}
	return size
}

func elideVoyageEvent(raw json.RawMessage) json.RawMessage {
	obj := decodeJSONObj(raw)
	if obj == nil {
		return raw
	}
	k, _ := getStringField(obj, "kind")
	switch k {
	case "tool_call_started":
		delete(obj, "input")
		return mustJSON(obj)
	case "tool_call_input":
		obj["input"] = json.RawMessage(`""`)
		return mustJSON(obj)
	case "tool_call_input_delta":
		obj["delta"] = json.RawMessage(`""`)
		return mustJSON(obj)
	case "tool_call_progress":
		delete(obj, "output")
		delete(obj, "outputDelta")
		return mustJSON(obj)
	case "tool_call_ended":
		delete(obj, "content")
		return mustJSON(obj)
	default:
		return raw
	}
}

func elideEventInPlace(ev *Event) {
	if ev.Elided {
		return
	}
	switch ev.Kind.Type {
	case EventToolCallStarted, EventToolCallInput:
		ev.Kind.Input = nil
		ev.Elided = true
	case EventToolCallInputDelta:
		ev.Kind.Delta = ""
		ev.Elided = true
	case EventToolCallFinished:
		ev.Kind.Output = ""
		ev.Elided = true
	case EventToolImages:
		ev.Kind.Images = nil
		ev.Elided = true
	}
}

func eventPayloadBytes(ev *Event) uint64 {
	if ev.Elided {
		return 0
	}
	switch ev.Kind.Type {
	case EventToolCallStarted, EventToolCallInput:
		return uint64(len(ev.Kind.Input))
	case EventToolCallInputDelta:
		return uint64(len(ev.Kind.Delta))
	case EventToolCallFinished:
		return uint64(len(ev.Kind.Output))
	case EventToolImages:
		var n uint64
		for _, img := range ev.Kind.Images {
			n += uint64(len(img.Data))
		}
		return n
	default:
		return 0
	}
}

func (rs *RecordState) elideToLimit() {
	items := rs.RecordHub.items
	if len(items) <= 1 {
		return
	}
	newestFrame := -1
	var held uint64
	sizes := make([]uint64, len(items))
	for i := range items {
		if items[i].Kind == VoyageFrame {
			newestFrame = i
			sz := recordPayloadBytes(&items[i])
			sizes[i] = sz
			held += sz
		}
	}
	if newestFrame <= 0 || held <= rs.RetainedBytes {
		return
	}
	for i := 0; i < newestFrame && held > rs.RetainedBytes; i++ {
		if items[i].Kind != VoyageFrame || items[i].Elided {
			continue
		}
		items[i].Raw = nil
		items[i].Elided = true
		for j := range items[i].Events {
			items[i].Events[j] = elideVoyageEvent(items[i].Events[j])
		}
		for j := range items[i].NativeEvents {
			elideEventInPlace(&items[i].NativeEvents[j])
		}
		if held >= sizes[i] {
			held -= sizes[i]
		} else {
			held = 0
		}
	}
}

func elideEventRing(ring *ringBuffer[Event], limit uint64) {
	items := ring.items
	if len(items) <= 1 {
		return
	}
	var held uint64
	sizes := make([]uint64, len(items))
	newest := -1
	for i := range items {
		sz := eventPayloadBytes(&items[i])
		if sz > 0 {
			newest = i
			sizes[i] = sz
			held += sz
		}
	}
	if newest <= 0 || held <= limit {
		return
	}
	for i := 0; i < newest && held > limit; i++ {
		if sizes[i] == 0 {
			continue
		}
		elideEventInPlace(&items[i])
		if held >= sizes[i] {
			held -= sizes[i]
		} else {
			held = 0
		}
	}
}
