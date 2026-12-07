package core

import (
	"bytes"
	"encoding/json"
	"strings"
)

type partialInputKey struct {
	path  string
	index uint64
}

type partialInputState struct {
	id      string
	content strings.Builder
}

// Frames extracts supplemental voyage events from raw wire frames.
type Frames struct {
	partialInputs map[partialInputKey]*partialInputState
}

func (f *Frames) Extras(kind string, path []string, raw json.RawMessage) []json.RawMessage {
	obj := decodeJSONObj(raw)
	if obj == nil {
		return nil
	}
	var events []json.RawMessage
	switch kind {
	case "system/init":
		if model, ok := getStringField(obj, "model"); ok {
			events = append(events, mustJSON(struct {
				Kind  string `json:"kind"`
				Model string `json:"model"`
			}{Kind: "model", Model: model}))
		}
	case "assistant":
		if msg := decodeJSONObj(obj["message"]); msg != nil {
			if model, ok := getStringField(msg, "model"); ok {
				events = append(events, mustJSON(struct {
					Kind  string `json:"kind"`
					Model string `json:"model"`
				}{Kind: "model", Model: model}))
			}
		}
	case "system/task_started":
		taskType := obj["task_type"]
		if s, ok := getStringField(obj, "task_type"); ok && s == "local_agent" {
			taskType = json.RawMessage(`"agent"`)
		}
		events = append(events, mustJSON(struct {
			Kind     string          `json:"kind"`
			TaskID   json.RawMessage `json:"taskId"`
			TaskKind json.RawMessage `json:"taskKind"`
			Label    json.RawMessage `json:"label"`
		}{
			Kind:     "task_started",
			TaskID:   rawOrNull(obj["task_id"]),
			TaskKind: rawOrNull(taskType),
			Label:    rawOrNull(obj["description"]),
		}))
	case "system/task_progress":
		events = append(events, mustJSON(struct {
			Kind    string          `json:"kind"`
			TaskID  json.RawMessage `json:"taskId"`
			Status  string          `json:"status"`
			Summary json.RawMessage `json:"summary"`
		}{
			Kind:    "task_updated",
			TaskID:  rawOrNull(obj["task_id"]),
			Status:  "running",
			Summary: rawOrNull(obj["description"]),
		}))
	case "system/task_notification":
		status := obj["status"]
		if s, ok := getStringField(obj, "status"); ok && s == "killed" {
			status = json.RawMessage(`"stopped"`)
		}
		events = append(events, mustJSON(struct {
			Kind    string          `json:"kind"`
			TaskID  json.RawMessage `json:"taskId"`
			Status  json.RawMessage `json:"status"`
			Summary json.RawMessage `json:"summary"`
		}{
			Kind:    "task_ended",
			TaskID:  rawOrNull(obj["task_id"]),
			Status:  rawOrNull(status),
			Summary: rawOrNull(obj["summary"]),
		}))
	case "session/update/tool_call_update":
		if u := decodeJSONObj(obj["update"]); u != nil {
			if input, ok := u["rawInput"]; ok && !isJSONNull(input) {
				events = append(events, mustJSON(struct {
					Kind   string          `json:"kind"`
					CallID json.RawMessage `json:"callId"`
					Input  string          `json:"input"`
				}{
					Kind:   "tool_call_input",
					CallID: rawOrNull(u["toolCallId"]),
					Input:  compactJSON(input),
				}))
			}
		}
	case "stream_event":
		ev := decodeJSONObj(obj["event"])
		if ev == nil {
			return nil
		}
		idx, _ := getUint64Field(ev, "index")
		key := partialInputKey{path: strings.Join(path, "\x00"), index: idx}
		evType, _ := getStringField(ev, "type")
		switch evType {
		case "content_block_start":
			block := decodeJSONObj(ev["content_block"])
			if bt, _ := getStringField(block, "type"); bt == "tool_use" {
				if id, ok := getStringField(block, "id"); ok {
					if f.partialInputs == nil {
						f.partialInputs = make(map[partialInputKey]*partialInputState)
					}
					f.partialInputs[key] = &partialInputState{id: id}
					events = append(events, mustJSON(struct {
						Kind   string          `json:"kind"`
						CallID string          `json:"callId"`
						Tool   json.RawMessage `json:"tool"`
					}{
						Kind:   "tool_call_started",
						CallID: id,
						Tool:   rawOrNull(block["name"]),
					}))
				}
			}
		case "content_block_delta":
			if st, ok := f.partialInputs[key]; ok {
				if delta := decodeJSONObj(ev["delta"]); delta != nil {
					if chunk, ok := getStringField(delta, "partial_json"); ok {
						st.content.WriteString(chunk)
					}
				}
			}
		case "content_block_stop":
			if st, ok := f.partialInputs[key]; ok {
				delete(f.partialInputs, key)
				if st.content.Len() > 0 {
					events = append(events, mustJSON(struct {
						Kind   string `json:"kind"`
						CallID string `json:"callId"`
						Input  string `json:"input"`
					}{
						Kind:   "tool_call_input",
						CallID: st.id,
						Input:  st.content.String(),
					}))
				}
			}
		}
	}
	return events
}

// ClassifyFailure maps an error/failure reason string into a coarse failure class.
func ClassifyFailure(reason string) string {
	s := strings.ToLower(reason)
	classes := []struct {
		class string
		terms []string
	}{
		{"auth", []string{"unauthorized", "invalid api key", "reauth", "authentication"}},
		{"billing", []string{"insufficient balance", "billing", "payment"}},
		{"quota", []string{"quota", "usage limit"}},
		{"rate_limit", []string{"rate limit", "429"}},
		{"overloaded", []string{"overloaded", "capacity"}},
		{"context_length", []string{"context length", "too many tokens", "maximum context"}},
		{"model_unavailable", []string{"model not found", "model_unavailable"}},
		{"timeout", []string{"timeout", "timed out"}},
		{"cancelled", []string{"cancel", "abort", "interrupt"}},
		{"network", []string{"network", "connection"}},
	}
	for _, entry := range classes {
		for _, term := range entry.terms {
			if strings.Contains(s, term) {
				return entry.class
			}
		}
	}
	return "unknown"
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func rawOrNull(r json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(r)) == 0 {
		return json.RawMessage("null")
	}
	return r
}

func isJSONNull(r json.RawMessage) bool {
	t := bytes.TrimSpace(r)
	return len(t) == 0 || bytes.Equal(t, []byte("null"))
}

func compactJSON(r json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, r); err != nil {
		return string(r)
	}
	return buf.String()
}
