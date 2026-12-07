package memory

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"

	"vibevalley.dev/vibevalley/internal/agent/storetypes"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcache "vibevalley.dev/vibevalley/kit/cache"
)

const (
	fadingSoon              = 10
	requestKeyCacheCapacity = 1024
	scopeAgent              = "agent"
	scopeRepo               = "repo"
	scopeFarm               = "farm"
	defaultOrchestratorID   = "orchestrator"
)

// MemoryStoreError is a typed storage error returned by MemoryHost implementations.
type MemoryStoreError struct {
	Msg string
}

func (e *MemoryStoreError) Error() string {
	return "memory storage error: " + e.Msg
}

// NewMemoryStoreError wraps a storage failure message.
func NewMemoryStoreError(err error) *MemoryStoreError {
	if err == nil {
		return nil
	}
	return &MemoryStoreError{Msg: err.Error()}
}

// ForgetSelector picks IDs to evict given the current active memory list.
type ForgetSelector func(all []protocol.Memory) []string

// MemoryHost decouples Memory from persistence/store-sql.
type MemoryHost interface {
	Now() int64
	MemoryGet(ctx context.Context, id string) (*protocol.Memory, error)
	MemoryList(ctx context.Context, agent string) ([]protocol.Memory, error)
	MemoryListAll(ctx context.Context, agent string) ([]protocol.Memory, error)
	MemoryListAllActive(ctx context.Context) ([]protocol.Memory, error)
	MemoryListFarmProfiles(ctx context.Context) ([]protocol.Memory, error)
	// Optional FTS5/trigram candidate prefilter; returning (nil, nil) falls back to MemoryList.
	MemorySearch(ctx context.Context, agent, text string, limit uint64) ([]protocol.Memory, error)
	MemoryInsertSuperseding(ctx context.Context, entry *storetypes.NewMemory, isSimilar func(existing *protocol.Memory) bool) error
	MemoryRewriteAgentNotes(ctx context.Context, agent string, entries []storetypes.NewMemory) (int, error)
	MemoryDelete(ctx context.Context, agent, id string) error
	MemoryRecordRecalled(ctx context.Context, ids []string, at int64) error
	MemoryKeepIssueRun(ctx context.Context, agent string, entry *storetypes.NewMemory, nextForgotten ForgetSelector) error
	IssueIDForSession(ctx context.Context, sessionID string) (*string, error)
}

// ByKind identifies who authored a memory write.
type ByKind string

const (
	ByUser         ByKind = "user"
	ByOrchestrator ByKind = "orchestrator"
	BySession      ByKind = "session"
)

// By specifies authorship for memory writes.
type By struct {
	Kind      ByKind
	SessionID string
}

func ByUserAuthor() By              { return By{Kind: ByUser} }
func ByOrchestratorAuthor() By      { return By{Kind: ByOrchestrator} }
func BySessionAuthor(sid string) By { return By{Kind: BySession, SessionID: sid} }

// Note is a quick note write outside a run.
type Note struct {
	Agent string
	Text  string
	Repo  string
	By    By
}

// WriteMemory is a structured memory write supporting note, profile, and episode entries.
type WriteMemory struct {
	Agent      string
	Kind       protocol.MemoryKind
	Scope      *string
	Title      *string
	Text       string
	Repo       string
	By         By
	Importance int64
}

// FinishedRun captures one finished run for issue memory retention.
type FinishedRun struct {
	Agent   string
	Session string
	Issue   *string
	Repo    string
	Brief   string
	Outcome protocol.Outcome
	Summary string
}

type promptCacheSlot struct {
	agent string
	slot  *atomic.Pointer[string]
}

// Service implements agent memory persistence, recall, search, and carried prompt caching.
type Service struct {
	host       MemoryHost
	createMu   sync.Mutex
	createKeys *kitcache.LRU[string, protocol.Memory]

	promptMu    sync.Mutex
	promptSlots []promptCacheSlot
}

// Open creates a Memory Service backed by host.
func Open(host MemoryHost) *Service {
	return &Service{
		host:       host,
		createKeys: kitcache.NewLRU[string, protocol.Memory](requestKeyCacheCapacity),
	}
}

func toRulesRow(x protocol.Memory) MemoryRow {
	var sess *string
	if x.Session != nil {
		s := string(*x.Session)
		sess = &s
	}
	return MemoryRow{
		ID:         x.Id,
		Agent:      x.Agent,
		Kind:       MemoryKind(x.Kind),
		Text:       x.Text,
		Author:     ActorKind(x.Author),
		Repo:       x.Repo,
		Session:    sess,
		At:         x.At,
		Recalled:   x.Recalled,
		RecalledAt: x.RecalledAt,
		Fading:     x.Fading,
		Source:     x.Source,
		Scope:      x.Scope,
		Title:      x.Title,
		Importance: x.Importance,
		ReplacedBy: x.ReplacedBy,
	}
}

func toWireRow(x MemoryRow) protocol.Memory {
	var sess *protocol.SessionId
	if x.Session != nil {
		s := protocol.SessionId(*x.Session)
		sess = &s
	}
	return protocol.Memory{
		Id:         x.ID,
		Agent:      x.Agent,
		Kind:       protocol.MemoryKind(x.Kind),
		Text:       x.Text,
		Author:     protocol.ActorKind(x.Author),
		Repo:       x.Repo,
		Session:    sess,
		At:         x.At,
		Recalled:   x.Recalled,
		RecalledAt: x.RecalledAt,
		Fading:     x.Fading,
		Source:     x.Source,
		Scope:      x.Scope,
		Title:      x.Title,
		Importance: x.Importance,
		ReplacedBy: x.ReplacedBy,
	}
}

func dbFailed(err error) *protocol.ApiError {
	return protocol.NewApiError(protocol.BizCodeMemoryRefused, fmt.Sprintf("memory database failed: %v", err))
}

func memoryRefused(msg string) *protocol.ApiError {
	return protocol.NewApiError(protocol.BizCodeMemoryRefused, msg)
}

func maxCharsFor(kind protocol.MemoryKind) int {
	switch kind {
	case protocol.MemoryKindProfile:
		return ProfileMaxChars
	case protocol.MemoryKindEpisode:
		return EpisodeMaxChars
	default:
		return NoteMaxChars
	}
}

func resolveScope(kind protocol.MemoryKind, repo *string, rawScope *string) (string, *protocol.ApiError) {
	if rawScope != nil {
		trimmed := strings.TrimSpace(*rawScope)
		if trimmed != "" {
			switch trimmed {
			case scopeAgent, scopeRepo, scopeFarm:
				return trimmed, nil
			default:
				return "", memoryRefused(fmt.Sprintf("invalid memory scope %q", trimmed))
			}
		}
	}
	if kind == protocol.MemoryKindProfile {
		return scopeFarm, nil
	}
	if repo != nil {
		return scopeRepo, nil
	}
	return scopeAgent, nil
}

func buildMemoryEntry(w *WriteMemory, at int64) (storetypes.NewMemory, protocol.Memory, *protocol.ApiError) {
	raw := w.Text
	if w.By.Kind != ByUser {
		raw = Redact(raw)
	}
	body := Clip(raw, maxCharsFor(w.Kind))
	if body == "" {
		return storetypes.NewMemory{}, protocol.Memory{}, memoryRefused("memory text cannot be empty")
	}
	var repo *string
	if trimmed := strings.TrimSpace(w.Repo); trimmed != "" {
		repo = &trimmed
	}
	scope, apiErr := resolveScope(w.Kind, repo, w.Scope)
	if apiErr != nil {
		return storetypes.NewMemory{}, protocol.Memory{}, apiErr
	}
	var title *string
	if w.Title != nil {
		if t := strings.TrimSpace(*w.Title); t != "" {
			title = &t
		}
	}
	author := protocol.ActorKindAgent
	var session *string
	switch w.By.Kind {
	case ByUser:
		author = protocol.ActorKindUser
	case BySession:
		if s := strings.TrimSpace(w.By.SessionID); s != "" {
			session = &s
		}
	}
	idObj, _ := uuid.NewV7()
	id := idObj.String()
	imp := w.Importance
	scopeCopy := scope

	entry := storetypes.NewMemory{
		ID:         id,
		Agent:      w.Agent,
		Kind:       w.Kind,
		Scope:      scope,
		Title:      title,
		Body:       body,
		Repo:       repo,
		Session:    session,
		Author:     author,
		Importance: imp,
		CreatedAt:  at,
	}
	var wireSess *protocol.SessionId
	if session != nil {
		s := protocol.SessionId(*session)
		wireSess = &s
	}
	wire := protocol.Memory{
		Id:         id,
		Agent:      w.Agent,
		Kind:       w.Kind,
		Text:       body,
		Author:     author,
		Repo:       repo,
		Session:    wireSess,
		At:         at,
		Recalled:   0,
		Fading:     false,
		Scope:      &scopeCopy,
		Title:      title,
		Importance: &imp,
	}
	return entry, wire, nil
}

func (s *Service) registerPromptCache(agent string, slot *atomic.Pointer[string]) func() {
	s.promptMu.Lock()
	s.promptSlots = append(s.promptSlots, promptCacheSlot{agent: agent, slot: slot})
	s.promptMu.Unlock()
	return func() {
		s.promptMu.Lock()
		defer s.promptMu.Unlock()
		kept := s.promptSlots[:0]
		for _, item := range s.promptSlots {
			if item.slot != slot {
				kept = append(kept, item)
			}
		}
		s.promptSlots = kept
	}
}

func (s *Service) refreshPromptCaches(ctx context.Context, affectedAgent *string) {
	s.promptMu.Lock()
	targets := make([]promptCacheSlot, 0, len(s.promptSlots))
	for _, item := range s.promptSlots {
		if affectedAgent != nil && *affectedAgent != item.agent {
			continue
		}
		targets = append(targets, item)
	}
	s.promptMu.Unlock()

	if len(targets) == 0 {
		return
	}
	rendered := make(map[string]string, len(targets))
	for _, target := range targets {
		text, ok := rendered[target.agent]
		if !ok {
			text = s.RenderPrompt(ctx, target.agent)
			rendered[target.agent] = text
		}
		cp := text
		target.slot.Store(&cp)
	}
}

func (s *Service) Get(ctx context.Context, id string) (*MemoryRow, *protocol.ApiError) {
	row, err := s.host.MemoryGet(ctx, id)
	if err != nil {
		return nil, dbFailed(err)
	}
	if row == nil {
		return nil, nil
	}
	r := toRulesRow(*row)
	return &r, nil
}

func (s *Service) ListMemories(ctx context.Context, agent string) ([]MemoryRow, *protocol.ApiError) {
	rows, err := s.host.MemoryList(ctx, agent)
	if err != nil {
		return nil, dbFailed(err)
	}
	out := make([]MemoryRow, len(rows))
	for i, r := range rows {
		out[i] = toRulesRow(r)
	}
	return out, nil
}

func (s *Service) ListAll(ctx context.Context, agent string) ([]MemoryRow, *protocol.ApiError) {
	rows, err := s.host.MemoryListAll(ctx, agent)
	if err != nil {
		return nil, dbFailed(err)
	}
	out := make([]MemoryRow, len(rows))
	for i, r := range rows {
		out[i] = toRulesRow(r)
	}
	return out, nil
}

func (s *Service) ListFarmProfiles(ctx context.Context) ([]MemoryRow, *protocol.ApiError) {
	rows, err := s.host.MemoryListFarmProfiles(ctx)
	if err != nil {
		return nil, dbFailed(err)
	}
	out := make([]MemoryRow, len(rows))
	for i, r := range rows {
		out[i] = toRulesRow(r)
	}
	return out, nil
}

// Listed returns active memories with those scheduled for eviction marked fading.
func (s *Service) Listed(ctx context.Context, agent string) []MemoryRow {
	all, apiErr := s.ListMemories(ctx, agent)
	if apiErr != nil {
		return nil
	}
	fadingIDs := NextForgotten(all, fadingSoon)
	fadingSet := make(map[string]struct{}, len(fadingIDs))
	for _, id := range fadingIDs {
		fadingSet[id] = struct{}{}
	}
	for i := range all {
		_, all[i].Fading = fadingSet[all[i].ID]
	}
	return all
}

func computeMatches(memories []MemoryRow, text string) map[string]float64 {
	words := TermsOf(text)
	if len(words) == 0 {
		return nil
	}
	out := make(map[string]float64)
	for i := range memories {
		docTerms := TermsOf(memories[i].Text)
		if memories[i].Title != nil {
			for k := range TermsOf(*memories[i].Title) {
				docTerms[k] = struct{}{}
			}
		}
		shared := inCommon(docTerms, words)
		if shared > 0 {
			out[memories[i].ID] = 0.1 * float64(shared) / float64(len(words))
		}
	}
	return out
}

// WriteEntry inserts a new memory, superseding any similar active entry.
func (s *Service) WriteEntry(ctx context.Context, w *WriteMemory) (protocol.Memory, *protocol.ApiError) {
	entry, wire, apiErr := buildMemoryEntry(w, s.host.Now())
	if apiErr != nil {
		return protocol.Memory{}, apiErr
	}
	candBody := entry.Body
	candTerms := TermsOf(candBody)
	if err := s.host.MemoryInsertSuperseding(ctx, &entry, func(existing *protocol.Memory) bool {
		return IsSimilarWithTerms(existing.Text, candBody, candTerms)
	}); err != nil {
		return protocol.Memory{}, dbFailed(err)
	}
	switch w.Kind {
	case protocol.MemoryKindProfile:
		s.refreshPromptCaches(ctx, nil)
	case protocol.MemoryKindNote:
		ag := w.Agent
		s.refreshPromptCaches(ctx, &ag)
	}
	return wire, nil
}

// WriteEntryIdempotent deduplicates writes by optional requestKey.
func (s *Service) WriteEntryIdempotent(ctx context.Context, requestKey *string, w *WriteMemory) (protocol.Memory, *protocol.ApiError) {
	key := ""
	if requestKey != nil {
		key = strings.TrimSpace(*requestKey)
	}
	if key != "" {
		s.createMu.Lock()
		cached, ok := s.createKeys.Get(key)
		s.createMu.Unlock()
		if ok {
			return cached, nil
		}
	}
	item, apiErr := s.WriteEntry(ctx, w)
	if apiErr != nil {
		return protocol.Memory{}, apiErr
	}
	if key != "" {
		s.createMu.Lock()
		s.createKeys.Insert(key, item)
		s.createMu.Unlock()
	}
	return item, nil
}

// Write writes a standard agent note memory.
func (s *Service) Write(ctx context.Context, n Note) (protocol.Memory, *protocol.ApiError) {
	return s.WriteEntry(ctx, &WriteMemory{
		Agent: n.Agent,
		Kind:  protocol.MemoryKindNote,
		Text:  n.Text,
		Repo:  n.Repo,
		By:    n.By,
	})
}

// WriteProfile writes a farm-wide profile memory.
func (s *Service) WriteProfile(ctx context.Context, title *string, text string, importance int64, by By) (protocol.Memory, *protocol.ApiError) {
	agent := ""
	switch by.Kind {
	case ByOrchestrator:
		agent = defaultOrchestratorID
	case BySession:
		agent = by.SessionID
	}
	sc := scopeFarm
	return s.WriteEntry(ctx, &WriteMemory{
		Agent:      agent,
		Kind:       protocol.MemoryKindProfile,
		Scope:      &sc,
		Title:      title,
		Text:       text,
		By:         by,
		Importance: importance,
	})
}

// RecordEpisode records an episodic memory entry.
func (s *Service) RecordEpisode(ctx context.Context, agent string, title *string, text string, repo, session *string, author protocol.ActorKind) (*protocol.Memory, *protocol.ApiError) {
	sanitized := text
	if author != protocol.ActorKindUser {
		sanitized = Redact(text)
	}
	body := Clip(sanitized, EpisodeMaxChars)
	if body == "" {
		return nil, nil
	}
	var cleanRepo, cleanTitle, cleanSession *string
	scope := scopeAgent
	if repo != nil {
		if r := strings.TrimSpace(*repo); r != "" {
			cleanRepo = &r
			scope = scopeRepo
		}
	}
	if title != nil {
		if t := strings.TrimSpace(*title); t != "" {
			cleanTitle = &t
		}
	}
	if session != nil {
		if sid := strings.TrimSpace(*session); sid != "" {
			cleanSession = &sid
		}
	}
	at := s.host.Now()
	idObj, _ := uuid.NewV7()
	id := idObj.String()
	entry := storetypes.NewMemory{
		ID:         id,
		Agent:      agent,
		Kind:       protocol.MemoryKindEpisode,
		Scope:      scope,
		Title:      cleanTitle,
		Body:       body,
		Repo:       cleanRepo,
		Session:    cleanSession,
		Author:     author,
		Importance: 0,
		CreatedAt:  at,
	}
	candBody := entry.Body
	candTerms := TermsOf(candBody)
	if err := s.host.MemoryInsertSuperseding(ctx, &entry, func(existing *protocol.Memory) bool {
		return IsSimilarWithTerms(existing.Text, candBody, candTerms)
	}); err != nil {
		return nil, dbFailed(err)
	}
	zero := int64(0)
	scopeCopy := scope
	var wireSess *protocol.SessionId
	if cleanSession != nil {
		sid := protocol.SessionId(*cleanSession)
		wireSess = &sid
	}
	out := protocol.Memory{
		Id:         id,
		Agent:      agent,
		Kind:       protocol.MemoryKindEpisode,
		Text:       body,
		Author:     author,
		Repo:       cleanRepo,
		Session:    wireSess,
		At:         at,
		Scope:      &scopeCopy,
		Title:      cleanTitle,
		Importance: &zero,
	}
	return &out, nil
}

// RecordCompactionEpisode records a compaction summary as a system episode memory.
func (s *Service) RecordCompactionEpisode(ctx context.Context, agent, sessionOrRun, level, summary string, repo *string) {
	if strings.TrimSpace(summary) == "" {
		return
	}
	title := fmt.Sprintf("对话压缩（%s）", level)
	sid := sessionOrRun
	if _, apiErr := s.RecordEpisode(ctx, agent, &title, summary, repo, &sid, protocol.ActorKindSystem); apiErr != nil {
		slog.Warn("could not record compaction episode",
			slog.String("agent", agent),
			slog.String("session_or_run", sessionOrRun),
			slog.String("error", apiErr.Message),
		)
	}
}

// Rewrite atomically replaces an agent's own notes while preserving user-written notes.
func (s *Service) Rewrite(ctx context.Context, agent string, texts []string, by By) (int, *protocol.ApiError) {
	entries := make([]storetypes.NewMemory, 0, len(texts))
	now := s.host.Now()
	for _, txt := range texts {
		entry, _, apiErr := buildMemoryEntry(&WriteMemory{
			Agent: agent,
			Kind:  protocol.MemoryKindNote,
			Text:  txt,
			By:    by,
		}, now)
		if apiErr != nil {
			return 0, apiErr
		}
		entries = append(entries, entry)
	}
	count, err := s.host.MemoryRewriteAgentNotes(ctx, agent, entries)
	if err != nil {
		return 0, dbFailed(err)
	}
	ag := agent
	s.refreshPromptCaches(ctx, &ag)
	return count, nil
}

func (s *Service) forgettable(ctx context.Context, agent, id string) (MemoryRow, *protocol.ApiError) {
	all, apiErr := s.ListMemories(ctx, agent)
	if apiErr != nil {
		return MemoryRow{}, apiErr
	}
	for _, x := range all {
		if x.ID == id {
			return x, nil
		}
	}
	run := []string{"memory", "list", agent}
	return MemoryRow{}, protocol.NewApiError(
		protocol.BizCodeMemoryNotFound,
		fmt.Sprintf("memory %s not found for agent %s", id, agent),
	).WithNext([]protocol.Next{{Say: "list memories", Run: &run}})
}

// Forget removes a memory entry by agent and id.
func (s *Service) Forget(ctx context.Context, agent, id string) *protocol.ApiError {
	removed, apiErr := s.forgettable(ctx, agent, id)
	if apiErr != nil {
		return apiErr
	}
	if err := s.host.MemoryDelete(ctx, agent, id); err != nil {
		return dbFailed(err)
	}
	switch removed.Kind {
	case MemoryKindProfile:
		s.refreshPromptCaches(ctx, nil)
	case MemoryKindNote:
		ag := agent
		s.refreshPromptCaches(ctx, &ag)
	}
	return nil
}

// RecalledPair pairs a recalled memory's ID with its formatted prompt line.
type RecalledPair struct {
	ID   string
	Line string
}

// Recall returns farm-wide profile memories plus cue-picked agent memories.
func (s *Service) Recall(ctx context.Context, agent string, session *string, repo, text string, peek bool) []RecalledPair {
	if peek && repo == "" {
		return nil
	}
	profiles, _ := s.ListFarmProfiles(ctx)
	var all []MemoryRow
	if agent != "" {
		all, _ = s.ListMemories(ctx, agent)
	}
	var sessArg *string
	if !peek {
		sessArg = session
	}
	cue := &Cue{
		Session: sessArg,
		Repo:    repo,
		Text:    text,
		Now:     s.host.Now(),
		Matches: computeMatches(all, text),
	}
	picked := Pick(all, cue)
	out := make([]RecalledPair, 0, len(profiles)+len(picked))
	seen := make(map[string]struct{}, len(profiles)+len(picked))
	for i := range profiles {
		if _, dup := seen[profiles[i].ID]; !dup {
			seen[profiles[i].ID] = struct{}{}
			out = append(out, RecalledPair{ID: profiles[i].ID, Line: LineOf(&profiles[i], repo)})
		}
	}
	for i := range picked {
		if _, dup := seen[picked[i].ID]; !dup {
			seen[picked[i].ID] = struct{}{}
			out = append(out, RecalledPair{ID: picked[i].ID, Line: LineOf(&picked[i], repo)})
		}
	}
	if !peek && len(out) > 0 {
		ids := make([]string, len(out))
		for i, p := range out {
			ids[i] = p.ID
		}
		_ = s.host.MemoryRecordRecalled(ctx, ids, s.host.Now())
	}
	return out
}

// RecalledText formats recalled memories into newline-separated prompt text.
func (s *Service) RecalledText(ctx context.Context, agent string, session *string, repo, text string) string {
	pairs := s.Recall(ctx, agent, session, repo, text, false)
	if len(pairs) == 0 {
		return ""
	}
	lines := make([]string, len(pairs))
	for i, p := range pairs {
		lines[i] = p.Line
	}
	return strings.Join(lines, "\n")
}

// Keep records a finished issue round's summary memory and evicts oldest entries past MemoryKeep.
func (s *Service) Keep(ctx context.Context, run *FinishedRun) {
	if run.Outcome == protocol.OutcomeInterrupted {
		return
	}
	var entry *storetypes.NewMemory
	if run.Issue != nil {
		var repo *string
		scope := scopeAgent
		if r := strings.TrimSpace(run.Repo); r != "" {
			repo = &r
			scope = scopeRepo
		}
		sess := run.Session
		idObj, _ := uuid.NewV7()
		entry = &storetypes.NewMemory{
			ID:         idObj.String(),
			Agent:      run.Agent,
			Kind:       protocol.MemoryKindIssue,
			Scope:      scope,
			Body:       IssueMemoryText(run.Brief, run.Summary, run.Outcome == protocol.OutcomeFailed),
			Repo:       repo,
			Session:    &sess,
			Author:     protocol.ActorKindSystem,
			Importance: 0,
			CreatedAt:  s.host.Now(),
		}
	}
	err := s.host.MemoryKeepIssueRun(ctx, run.Agent, entry, func(all []protocol.Memory) []string {
		rules := make([]MemoryRow, len(all))
		for i, item := range all {
			rules[i] = toRulesRow(item)
		}
		return NextForgotten(rules, 0)
	})
	if err != nil {
		slog.Warn("could not keep completed run memory",
			slog.String("session_id", run.Session),
			slog.String("error", err.Error()),
		)
	}
}

// SearchMemories searches one agent's memories (plus farm profiles), or all active memories when agent is empty.
func (s *Service) SearchMemories(ctx context.Context, agent, repo, text string, limit int) protocol.MemorySearch {
	trimmed := strings.TrimSpace(text)
	var all []MemoryRow
	if agent == "" {
		rows, _ := s.host.MemoryListAllActive(ctx)
		all = make([]MemoryRow, len(rows))
		for i, r := range rows {
			all[i] = toRulesRow(r)
		}
	} else {
		var ftsRows []protocol.Memory
		if trimmed != "" && !strings.ContainsAny(trimmed, " \t\n\r") && len([]rune(trimmed)) >= 3 {
			preLimit := uint64(limit)
			if preLimit < 64 {
				preLimit = 64
			}
			if rows, err := s.host.MemorySearch(ctx, agent, trimmed, preLimit); err == nil && len(rows) > 0 {
				ftsRows = rows
			}
		}
		if len(ftsRows) > 0 {
			all = make([]MemoryRow, len(ftsRows))
			for i, r := range ftsRows {
				all[i] = toRulesRow(r)
			}
		} else {
			all, _ = s.ListMemories(ctx, agent)
		}
		seen := make(map[string]struct{}, len(all))
		for _, m := range all {
			seen[m.ID] = struct{}{}
		}
		profiles, _ := s.ListFarmProfiles(ctx)
		for _, p := range profiles {
			if _, ok := seen[p.ID]; !ok {
				seen[p.ID] = struct{}{}
				all = append(all, p)
			}
		}
	}

	matches := computeMatches(all, text)
	scored := Search(all, repo, text, nil, limit, matches)
	found := make([]protocol.MemoryFound, 0, len(scored))
	for _, item := range scored {
		var scope protocol.MemoryScope
		if item.Memory.Scope != nil && *item.Memory.Scope == scopeFarm {
			scope = protocol.MemoryScopeFarm()
		} else if item.Memory.Repo != nil {
			scope = protocol.MemoryScopeRepo(*item.Memory.Repo)
		} else {
			scope = protocol.MemoryScopeGlobal()
		}
		w := toWireRow(item.Memory)
		found = append(found, protocol.MemoryFound{
			Id:         w.Id,
			Agent:      w.Agent,
			Kind:       w.Kind,
			Text:       w.Text,
			Author:     w.Author,
			Repo:       w.Repo,
			Session:    w.Session,
			At:         w.At,
			Recalled:   w.Recalled,
			RecalledAt: w.RecalledAt,
			Fading:     w.Fading,
			Source:     LocalSource,
			Score:      protocol.JsNumber(item.Score),
			Scope:      scope,
			Title:      w.Title,
			Importance: w.Importance,
			ReplacedBy: w.ReplacedBy,
		})
	}
	return protocol.MemorySearch{Found: found, Coverage: []string{}}
}

// Sources returns the local memory source descriptor.
func (s *Service) Sources() []protocol.MemorySourceInfo {
	return []protocol.MemorySourceInfo{{
		Name:        LocalSource,
		Label:       LocalSource,
		On:          true,
		Off:         "",
		CanList:     true,
		CanForget:   true,
		Transcripts: false,
	}}
}

// List returns the wire MemoryList response for agent.
func (s *Service) List(ctx context.Context, agent string) protocol.MemoryList {
	listed := s.Listed(ctx, agent)
	memories := make([]protocol.Memory, len(listed))
	for i, r := range listed {
		memories[i] = toWireRow(r)
	}
	return protocol.MemoryList{
		Memories: memories,
		Sources:  s.Sources(),
	}
}
