package agents

import (
	"fmt"
	"sort"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const memoryScopeEverywhere = "*"

type agentMemoryState struct {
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

func ensureAgentMemoryLoaded(s *state.App, st *Page, agentID string, force, fromRender bool) {
	if s == nil || s.Bridge == nil || agentID == "" {
		return
	}
	m := st.memState()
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
		return
	}
	m.loading = true
	m.listErr = ""

	inSyncCall := true
	s.CallOp(st.ensureTasks(), "agents-memory-list-"+agentID, 10*time.Second, protocol.OpMemoryList, protocol.MemoryListInput{Agent: agentID}, func(res protocol.MemoryList, err error) {
		if m.agentID != agentID {
			return
		}
		m.loading = false
		m.loaded = true
		if err != nil {
			m.listErr = err.Error()
		} else {
			m.memories = res.Memories
			m.sources = res.Sources
			m.listErr = ""
		}
		if !fromRender || !inSyncCall {
			st.bump(s)
		}
	})
	inSyncCall = false
}

func runAgentMemoryQuery(s *state.App, st *Page, agentID string) {
	if s == nil || s.Bridge == nil || agentID == "" {
		return
	}
	m := st.memState()
	q := strings.TrimSpace(m.queryInput.Peek())
	mode := m.queryMode
	if mode == "" {
		mode = "search"
	}
	scope := m.scopeFilter
	m.queryBusy = true
	m.queryErr = ""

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
		s.CallOp(st.ensureTasks(), "agents-memory-recall-"+agentID, 10*time.Second, protocol.OpMemoryRecall, req, func(res protocol.RecallPreview, err error) {
			m.queryBusy = false
			if err != nil {
				m.queryErr = err.Error()
				m.recallResult = nil
			} else {
				r := res
				m.recallResult = &r
				m.searchResult = nil
			}
			st.bump(s)
		})
		return
	}

	ag := agentID
	req := protocol.MemorySearchInput{Agent: &ag, Repo: repoPtr, Text: textPtr}
	s.CallOp(st.ensureTasks(), "agents-memory-search-"+agentID, 10*time.Second, protocol.OpMemorySearch, req, func(res protocol.MemorySearch, err error) {
		m.queryBusy = false
		if err != nil {
			m.queryErr = err.Error()
			m.searchResult = nil
		} else {
			r := res
			m.searchResult = &r
			m.recallResult = nil
		}
		st.bump(s)
	})
}

func createAgentMemory(s *state.App, st *Page, agentID string) {
	if s == nil || s.Bridge == nil || agentID == "" {
		return
	}
	m := st.memState()
	text := strings.TrimSpace(m.noteText.Peek())
	if text == "" {
		return
	}
	repo := strings.TrimSpace(m.noteRepo.Peek())
	if m.createBusy {
		return
	}
	kind := m.noteKind
	if kind == "" {
		kind = protocol.MemoryKindNote
	}
	m.createBusy = true
	m.createErr = ""

	req := protocol.MemoryCreateInput{
		Agent: agentID,
		Text:  text,
		Kind:  &kind,
	}
	if repo != "" && repo != memoryScopeEverywhere {
		req.Repo = &repo
	}

	s.CallOp(st.ensureTasks(), "agents-memory-create-"+agentID, 10*time.Second, protocol.OpMemoryCreate, req, func(created protocol.Memory, err error) {
		m.createBusy = false
		if err != nil {
			m.createErr = err.Error()
			st.bump(s)
			return
		}
		if created.Id != "" {
			m.memories = append([]protocol.Memory{created}, m.memories...)
		}
		m.createErr = ""
		m.noteText.Set("")
		ensureAgentMemoryLoaded(s, st, agentID, true, false)
		st.bump(s)
	})
}

func previewDeleteAgentMemory(s *state.App, st *Page, agentID, memID string) {
	if s == nil || s.Bridge == nil || agentID == "" || memID == "" {
		return
	}
	m := st.memState()
	m.confirmDeleteID = memID
	m.confirmDeletePreview = nil
	m.deleteErr = ""
	m.deleteBusy = true

	req := protocol.MemoryDeleteInput{Agent: agentID, Memory: memID}
	s.CallOp(st.ensureTasks(), "agents-memory-preview-delete-"+memID, 10*time.Second, protocol.OpMemoryPreviewDelete, req, func(prev protocol.Preview, err error) {
		m.deleteBusy = false
		if err != nil {
			m.deleteErr = err.Error()
		} else {
			p := prev
			m.confirmDeletePreview = &p
		}
		st.bump(s)
	})
}

func confirmDeleteAgentMemory(s *state.App, st *Page, agentID, memID string) {
	if s == nil || s.Bridge == nil || agentID == "" || memID == "" {
		return
	}
	m := st.memState()
	m.deleteBusy = true
	m.deleteErr = ""

	req := protocol.MemoryDeleteInput{Agent: agentID, Memory: memID}
	s.CallOpVoid(st.ensureTasks(), "agents-memory-delete-"+memID, 10*time.Second, protocol.OpMemoryDelete, req, func(err error) {
		m.deleteBusy = false
		if err != nil {
			m.deleteErr = err.Error()
			st.bump(s)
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
		st.bump(s)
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
	return design.PickLocale(zh, "全局 (*)", "Everywhere (*)")
}

func memoryKindTone(kind protocol.MemoryKind) design.TagTone {
	switch kind {
	case protocol.MemoryKindIssue:
		return design.TagToneOk
	case protocol.MemoryKindProfile:
		return design.TagToneInfo
	case protocol.MemoryKindEpisode:
		return design.TagToneWait
	default:
		return design.TagToneNeutral
	}
}

func formatMemoryRecallCounter(recalled int64, recalledAt *int64, zh bool) string {
	if recalled <= 0 {
		return design.PickLocale(zh, "从未召回", "never recalled")
	}
	if recalledAt != nil && *recalledAt > 0 {
		ago := formatRelativeMillis(*recalledAt, time.Now().UnixMilli(), zh)
		return fmt.Sprintf(design.PickLocale(zh, "已召回 %d 次 · 最近 %s", "recalled %d times · last %s"), recalled, ago)
	}
	return fmt.Sprintf(design.PickLocale(zh, "已召回 %d 次", "recalled %d times"), recalled)
}

func formatRelativeMillis(atMs, nowMs int64, zh bool) string {
	secs := max(nowMs-atMs, 0) / 1000
	switch {
	case secs < 60:
		return design.PickLocale(zh, "刚刚", "just now")
	case secs < 3600:
		return fmt.Sprintf(design.PickLocale(zh, "%d 分钟前", "%dm ago"), secs/60)
	case secs < 86400:
		return fmt.Sprintf(design.PickLocale(zh, "%d 小时前", "%dh ago"), secs/3600)
	default:
		return fmt.Sprintf(design.PickLocale(zh, "%d 天前", "%dd ago"), secs/86400)
	}
}
