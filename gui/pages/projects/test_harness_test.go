package projects

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type stubProjectsTransport struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	ops    []string
	callFn func(op string, payload json.RawMessage) (bridge.CallReply, error)
}

func (st *stubProjectsTransport) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	st.ops = append(st.ops, op)
	fn := st.callFn
	st.bundle.Seq++
	seq := st.bundle.Seq
	st.mu.Unlock()
	if fn != nil {
		reply, err := fn(op, payload)
		if reply.Seq == 0 {
			reply.Seq = seq
		}
		return reply, err
	}
	return bridge.CallReply{Seq: seq}, nil
}

func (st *stubProjectsTransport) SnapshotBundle() protocol.SliceBundle {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.bundle
}

func (st *stubProjectsTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func newSeededProjectsHarness(t *testing.T) (*Page, *state.App, *stubProjectsTransport) {
	t.Helper()
	stub := &stubProjectsTransport{
		bundle: protocol.SliceBundle{
			Seq:      1,
			Board:    protocol.BoardSlice{Seq: 1},
			Sessions: protocol.SessionsSlice{Seq: 1},
		},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	b.SetStatus(bridge.ConnReady, "")

	s := state.NewApp(b, true)
	b.SetOnWakeSlice(func(mask protocol.SliceMask) {
		s.Store.SyncSignalsFromBridge(mask)
	})
	pg := New()
	pg.BindShellWidths(s.SidebarWidthSig, s.RightPaneWidthSig)
	s.RouteView = func(*myui.Route) {
		pg.Render(s)
	}
	t.Cleanup(func() {
		pg.Close()
		s.Close()
		b.Close()
	})
	return pg, s, stub
}

func initTempGitRepoUX(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ux-repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Tester", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	run("add", "main.go")
	run("commit", "-m", "initial")
	return dir
}
