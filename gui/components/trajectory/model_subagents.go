package trajectory

import (
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// SubagentSummary is the per-run subagent progress the server settles.
type SubagentSummary = protocol.SessionSubagents

// maxThreadDepth caps nesting so a malformed parent cycle cannot recurse the indent.
const maxThreadDepth = 4

// ThreadStatus is a subagent status with an "unknown" fallback for threads that report none.
type ThreadStatus string

const (
	ThreadPendingInit ThreadStatus = "pendingInit"
	ThreadRunning     ThreadStatus = "running"
	ThreadInterrupted ThreadStatus = "interrupted"
	ThreadCompleted   ThreadStatus = "completed"
	ThreadErrored     ThreadStatus = "errored"
	ThreadShutdown    ThreadStatus = "shutdown"
	ThreadNotFound    ThreadStatus = "notFound"
	ThreadUnknown     ThreadStatus = "unknown"
)

// ThreadView is one subagent thread with its derived display facts.
type ThreadView struct {
	Thread     protocol.SubagentThread
	Name       string
	Depth      int
	Status     ThreadStatus
	Activity   string
	Parent     string
	StepsDone  int
	StepsTotal int
}

// Key identifies a thread within a session+run for expand state.
func (t ThreadView) Key(session, run string) string {
	return session + ":" + run + ":" + t.Thread.ThreadId
}

// WaitLine is one "who waits on whom" banner line.
type WaitLine struct {
	Key  string
	Text string
}

// SubagentView is the derived model of a SubagentSummary.
type SubagentView struct {
	Threads []ThreadView
	Waits   []WaitLine
	names   map[string]string
	root    string
}

// Name resolves a thread id to its display name ("Root" for the root thread).
func (v SubagentView) Name(id string) string {
	if id == v.root {
		return lblSubagentRoot()
	}
	if n, ok := v.names[id]; ok {
		return n
	}
	return id
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// DescribeSubagents derives names, nesting depth, status and wait banners.
func DescribeSubagents(s SubagentSummary) SubagentView {
	v := SubagentView{names: make(map[string]string, len(s.Threads)), root: s.RootThreadId}
	parentOf := make(map[string]string, len(s.Threads))
	for _, th := range s.Threads {
		name := deref(th.Task)
		if name == "" {
			name = deref(th.AgentName)
		}
		if name == "" {
			name = th.ThreadId
		}
		v.names[th.ThreadId] = name
		parentOf[th.ThreadId] = deref(th.ParentThreadId)
	}
	for _, th := range s.Threads {
		tv := ThreadView{Thread: th, Name: v.names[th.ThreadId], Status: ThreadUnknown, Parent: parentOf[th.ThreadId]}
		if th.Status != nil {
			tv.Status = ThreadStatus(*th.Status)
		}
		tv.Depth = threadDepth(th.ThreadId, parentOf)
		tv.Activity = deref(th.LastActivity)
		if tv.Activity == "" && th.LastAction != nil {
			tv.Activity = string(*th.LastAction)
		}
		if th.Steps != nil {
			tv.StepsTotal = len(*th.Steps)
			for _, st := range *th.Steps {
				if st.Status == protocol.SubagentStepStatusCompleted {
					tv.StepsDone++
				}
			}
		}
		v.Threads = append(v.Threads, tv)
	}
	disconnected := s.DisconnectedAt != nil
	for _, w := range s.Waits {
		who := v.Name(w.ThreadId)
		targets := make([]string, len(w.Targets))
		for i, t := range w.Targets {
			targets[i] = v.Name(t)
		}
		v.Waits = append(v.Waits, WaitLine{
			Key:  w.ThreadId + "/" + w.CallId,
			Text: waitText(who, targets, disconnected),
		})
	}
	return v
}

func threadDepth(id string, parentOf map[string]string) int {
	seen := map[string]bool{id: true}
	d := 0
	cur := parentOf[id]
	for cur != "" && !seen[cur] && d < maxThreadDepth {
		seen[cur] = true
		d++
		cur = parentOf[cur]
	}
	return d
}

func waitText(who string, targets []string, disconnected bool) string {
	switch {
	case len(targets) == 0 && disconnected:
		return fmt.Sprintf("%s was last waiting for a message", who)
	case len(targets) == 0:
		return fmt.Sprintf("%s is waiting for a message", who)
	case disconnected:
		return fmt.Sprintf("%s was last waiting for %s", who, strings.Join(targets, ", "))
	}
	return fmt.Sprintf("%s is waiting for %s", who, strings.Join(targets, ", "))
}

// StatusLabel is the English status pill text.
func (s ThreadStatus) Label() string {
	switch s {
	case ThreadPendingInit:
		return "Starting"
	case ThreadRunning:
		return "Running"
	case ThreadInterrupted:
		return "Interrupted"
	case ThreadCompleted:
		return "Completed"
	case ThreadErrored:
		return "Failed"
	case ThreadShutdown:
		return "Shut down"
	case ThreadNotFound:
		return "Not found"
	}
	return "Unknown"
}

// ContextSaturation is the context-window fill of a session.
type ContextSaturation struct {
	Used       int64
	Window     int64
	Pct        int
	HasContext bool
}

// SaturationLevel buckets Pct: ok (<65), warn (>=65), bad (>=85).
type SaturationLevel int

const (
	SaturationOK SaturationLevel = iota
	SaturationWarn
	SaturationBad
)

// ContextSaturationOf derives saturation from settled telemetry.
func ContextSaturationOf(t protocol.SessionTelemetry) ContextSaturation {
	var c ContextSaturation
	if t.ContextUsed != nil {
		c.Used = *t.ContextUsed
	}
	if t.ContextWindow != nil {
		c.Window = *t.ContextWindow
	}
	c.HasContext = c.Window > 0
	if c.HasContext {
		pct := (float64(c.Used)/float64(c.Window))*100 + 0.5
		c.Pct = int(min(100, max(0, pct)))
	}
	return c
}

// Level returns the warning bucket of the saturation.
func (c ContextSaturation) Level() SaturationLevel {
	switch {
	case c.Pct >= 85:
		return SaturationBad
	case c.Pct >= 65:
		return SaturationWarn
	}
	return SaturationOK
}
