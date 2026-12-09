package agents

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

const memoryScopeEverywhere = "*"

type agentMemoryState struct {
	mu                   sync.Mutex
	agentID              string
	loaded               bool
	loading              bool
	listErr              string
	memories             []protocol.Memory
	sources              []protocol.MemorySourceInfo
	scopeFilter          string // "" = All, "*" = Everywhere/Global, or repo name
	queryMode            string // "search" | "recall"
	queryInput           *myui.Signal[string]
	searchResult         *protocol.MemorySearch
	recallResult         *protocol.RecallPreview
	queryErr             string
	queryBusy            bool
	noteText             *myui.Signal[string]
	noteRepo             *myui.Signal[string]
	noteKind             protocol.MemoryKind
	createErr            string
	createBusy           bool
	confirmDeleteID      string
	confirmDeletePreview *protocol.Preview
	deleteErr            string
	deleteBusy           bool
}

func newAgentMemoryState() *agentMemoryState {
	return &agentMemoryState{
		queryMode:  "search",
		queryInput: myui.NewSignal(""),
		noteText:   myui.NewSignal(""),
		noteRepo:   myui.NewSignal(""),
		noteKind:   protocol.MemoryKindNote,
	}
}

func (st *Page) memState() *agentMemoryState {
	if st.memory == nil {
		st.memory = newAgentMemoryState()
	}
	return st.memory
}

// MemoryQueryInput returns the query text signal for tests and callers.
func (st *Page) MemoryQueryInput() *myui.Signal[string] { return st.memState().queryInput }

// MemoryNoteInput returns the add-memory text signal for tests and callers.
func (st *Page) MemoryNoteInput() *myui.Signal[string] { return st.memState().noteText }

// MemoryNoteRepoInput returns the add-memory scope/repo signal for tests and callers.
func (st *Page) MemoryNoteRepoInput() *myui.Signal[string] { return st.memState().noteRepo }

func ensureAgentMemoryLoaded(s *shell.Shell, st *Page, agentID string, force, fromRender bool) {
	if s == nil || s.Bridge == nil || agentID == "" {
		return
	}
	m := st.memState()
	m.mu.Lock()
	if m.agentID != agentID {
		m.agentID = agentID
		m.loaded = false
		m.loading = false
		m.listErr = ""
		m.memories = nil
		m.sources = nil
		m.scopeFilter = ""
		m.searchResult = nil
		m.recallResult = nil
		m.queryErr = ""
		m.confirmDeleteID = ""
		m.confirmDeletePreview = nil
		m.deleteErr = ""
		m.createErr = ""
	}
	if (m.loaded && !force) || m.loading {
		m.mu.Unlock()
		return
	}
	m.loading = true
	m.listErr = ""
	m.mu.Unlock()

	inSyncCall := true
	s.RunRPCAsync("memory-list-"+agentID, 10*time.Second, protocol.EndpointMemoryList.Op(), protocol.MemoryListInput{Agent: agentID}, func(reply bridge.CallReply, err error) {
		m.mu.Lock()
		if m.agentID != agentID {
			m.mu.Unlock()
			return
		}
		m.loading = false
		m.loaded = true
		if err != nil {
			m.listErr = err.Error()
		} else if len(reply.Payload) > 0 {
			var res protocol.MemoryList
			if uErr := json.Unmarshal(reply.Payload, &res); uErr != nil {
				m.listErr = uErr.Error()
			} else {
				m.memories = res.Memories
				m.sources = res.Sources
				m.listErr = ""
			}
		} else {
			m.memories = nil
			m.sources = nil
			m.listErr = ""
		}
		m.mu.Unlock()
		if !fromRender || !inSyncCall {
			s.Bump()
		}
	})
	inSyncCall = false
}

func runAgentMemoryQuery(s *shell.Shell, st *Page, agentID string) {
	if s == nil || s.Bridge == nil || agentID == "" {
		return
	}
	m := st.memState()
	q := strings.TrimSpace(m.queryInput.Peek())
	m.mu.Lock()
	mode := m.queryMode
	if mode == "" {
		mode = "search"
	}
	scope := m.scopeFilter
	m.queryBusy = true
	m.queryErr = ""
	m.mu.Unlock()

	var repoPtr *string
	if scope != "" && scope != memoryScopeEverywhere {
		repo := scope
		repoPtr = &repo
	}
	var textPtr *string
	if q != "" {
		text := q
		textPtr = &text
	}

	if mode == "recall" {
		req := protocol.MemoryRecallInput{Agent: agentID, Repo: repoPtr, Text: textPtr}
		s.RunRPCAsync("memory-recall-"+agentID, 10*time.Second, protocol.EndpointMemoryRecall.Op(), req, func(reply bridge.CallReply, err error) {
			m.mu.Lock()
			m.queryBusy = false
			if err != nil {
				m.queryErr = err.Error()
				m.recallResult = nil
			} else if len(reply.Payload) > 0 {
				var res protocol.RecallPreview
				if uErr := json.Unmarshal(reply.Payload, &res); uErr != nil {
					m.queryErr = uErr.Error()
				} else {
					m.recallResult = &res
					m.searchResult = nil
				}
			}
			m.mu.Unlock()
			s.Bump()
		})
		return
	}

	ag := agentID
	req := protocol.MemorySearchInput{Agent: &ag, Repo: repoPtr, Text: textPtr}
	s.RunRPCAsync("memory-search-"+agentID, 10*time.Second, protocol.EndpointMemorySearch.Op(), req, func(reply bridge.CallReply, err error) {
		m.mu.Lock()
		m.queryBusy = false
		if err != nil {
			m.queryErr = err.Error()
			m.searchResult = nil
		} else if len(reply.Payload) > 0 {
			var res protocol.MemorySearch
			if uErr := json.Unmarshal(reply.Payload, &res); uErr != nil {
				m.queryErr = uErr.Error()
			} else {
				m.searchResult = &res
				m.recallResult = nil
			}
		}
		m.mu.Unlock()
		s.Bump()
	})
}

func createAgentMemory(s *shell.Shell, st *Page, agentID string) {
	if s == nil || s.Bridge == nil || agentID == "" {
		return
	}
	m := st.memState()
	text := strings.TrimSpace(m.noteText.Peek())
	if text == "" {
		return
	}
	repo := strings.TrimSpace(m.noteRepo.Peek())
	m.mu.Lock()
	if m.createBusy {
		m.mu.Unlock()
		return
	}
	kind := m.noteKind
	if kind == "" {
		kind = protocol.MemoryKindNote
	}
	m.createBusy = true
	m.createErr = ""
	m.mu.Unlock()

	req := protocol.MemoryCreateInput{
		Agent: agentID,
		Text:  text,
		Kind:  &kind,
	}
	if repo != "" && repo != memoryScopeEverywhere {
		req.Repo = &repo
	}

	s.RunRPCAsync("memory-create-"+agentID, 10*time.Second, protocol.EndpointMemoryCreate.Op(), req, func(reply bridge.CallReply, err error) {
		m.mu.Lock()
		m.createBusy = false
		if err != nil {
			m.createErr = err.Error()
			m.mu.Unlock()
			s.Bump()
			return
		}
		var created protocol.Memory
		if len(reply.Payload) > 0 && json.Unmarshal(reply.Payload, &created) == nil && created.Id != "" {
			m.memories = append([]protocol.Memory{created}, m.memories...)
		}
		m.createErr = ""
		m.mu.Unlock()
		m.noteText.Set("")
		ensureAgentMemoryLoaded(s, st, agentID, true, false)
		s.Bump()
	})
}

func previewDeleteAgentMemory(s *shell.Shell, st *Page, agentID, memID string) {
	if s == nil || s.Bridge == nil || agentID == "" || memID == "" {
		return
	}
	m := st.memState()
	m.mu.Lock()
	m.confirmDeleteID = memID
	m.confirmDeletePreview = nil
	m.deleteErr = ""
	m.deleteBusy = true
	m.mu.Unlock()

	req := protocol.MemoryDeleteInput{Agent: agentID, Memory: memID}
	s.RunRPCAsync("memory-preview-delete-"+memID, 10*time.Second, protocol.EndpointMemoryPreviewDelete.Op(), req, func(reply bridge.CallReply, err error) {
		m.mu.Lock()
		m.deleteBusy = false
		if err != nil {
			m.deleteErr = err.Error()
		} else {
			var prev protocol.Preview
			if len(reply.Payload) > 0 && json.Unmarshal(reply.Payload, &prev) == nil {
				m.confirmDeletePreview = &prev
			} else {
				m.confirmDeletePreview = &protocol.Preview{}
			}
		}
		m.mu.Unlock()
		s.Bump()
	})
}

func confirmDeleteAgentMemory(s *shell.Shell, st *Page, agentID, memID string) {
	if s == nil || s.Bridge == nil || agentID == "" || memID == "" {
		return
	}
	m := st.memState()
	m.mu.Lock()
	m.deleteBusy = true
	m.deleteErr = ""
	m.mu.Unlock()

	req := protocol.MemoryDeleteInput{Agent: agentID, Memory: memID}
	s.RunRPCAsync("memory-delete-"+memID, 10*time.Second, protocol.EndpointMemoryDelete.Op(), req, func(_ bridge.CallReply, err error) {
		m.mu.Lock()
		m.deleteBusy = false
		if err != nil {
			m.deleteErr = err.Error()
			m.mu.Unlock()
			s.Bump()
			return
		}
		filtered := make([]protocol.Memory, 0, len(m.memories))
		for _, item := range m.memories {
			if item.Id != memID {
				filtered = append(filtered, item)
			}
		}
		m.memories = filtered
		m.confirmDeleteID = ""
		m.confirmDeletePreview = nil
		m.deleteErr = ""
		m.mu.Unlock()
		s.Bump()
	})
}

func collectMemoryRepos(memories []protocol.Memory) []string {
	seen := make(map[string]struct{})
	var repos []string
	for _, mem := range memories {
		if mem.Repo != nil && *mem.Repo != "" {
			if _, ok := seen[*mem.Repo]; !ok {
				seen[*mem.Repo] = struct{}{}
				repos = append(repos, *mem.Repo)
			}
		}
	}
	sort.Strings(repos)
	return repos
}

func filterMemoriesByScope(memories []protocol.Memory, scope string) []protocol.Memory {
	if scope == "" {
		return memories
	}
	out := make([]protocol.Memory, 0, len(memories))
	for _, mem := range memories {
		if scope == memoryScopeEverywhere {
			if mem.Repo == nil || *mem.Repo == "" {
				out = append(out, mem)
			}
		} else if mem.Repo != nil && *mem.Repo == scope {
			out = append(out, mem)
		}
	}
	return out
}

func memoryScopeLabel(mem protocol.Memory, zh bool) string {
	if mem.Repo != nil && *mem.Repo != "" {
		return *mem.Repo
	}
	if mem.Scope != nil && *mem.Scope != "" {
		return *mem.Scope
	}
	return zhOr(zh, "全局 (*)", "Everywhere (*)")
}

func memoryKindTone(kind protocol.MemoryKind) components.TagTone {
	switch kind {
	case protocol.MemoryKindIssue:
		return components.TagToneOk
	case protocol.MemoryKindProfile:
		return components.TagToneInfo
	case protocol.MemoryKindEpisode:
		return components.TagToneWait
	default:
		return components.TagToneNeutral
	}
}

func formatMemoryRecallCounter(recalled int64, recalledAt *int64, zh bool) string {
	if recalled <= 0 {
		return zhOr(zh, "从未召回", "never recalled")
	}
	if recalledAt != nil && *recalledAt > 0 {
		ago := formatRelativeMillis(*recalledAt, time.Now().UnixMilli(), zh)
		return fmt.Sprintf(zhOr(zh, "已召回 %d 次 · 最近 %s", "recalled %d times · last %s"), recalled, ago)
	}
	return fmt.Sprintf(zhOr(zh, "已召回 %d 次", "recalled %d times"), recalled)
}

func formatRelativeMillis(atMs, nowMs int64, zh bool) string {
	secs := max(nowMs-atMs, 0) / 1000
	switch {
	case secs < 60:
		return zhOr(zh, "刚刚", "just now")
	case secs < 3600:
		return fmt.Sprintf(zhOr(zh, "%d 分钟前", "%dm ago"), secs/60)
	case secs < 86400:
		return fmt.Sprintf(zhOr(zh, "%d 小时前", "%dh ago"), secs/3600)
	default:
		return fmt.Sprintf(zhOr(zh, "%d 天前", "%dd ago"), secs/86400)
	}
}
