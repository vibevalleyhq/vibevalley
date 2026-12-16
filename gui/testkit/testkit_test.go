package testkit

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

func TestNewTesterHygieneBudgetAndBounds(t *testing.T) {
	count := myui.NewSignal(0)
	tt := NewTester(t, func() {
		myui.Column().Style(style.Width(320), style.Height(200), style.Padding(8), style.Gap(8)).Children(func() {
			myui.Textf("Count: %d", count).Label("counter-text")
			myui.Button("Increment").Label("increment-btn").OnClick(func() {
				count.Update(func(n int) int { return n + 1 })
			})
		})
	}, 320, 200)
	tt.Frame()

	AssertVisibleBounds(t, tt, 320, 200, "counter-text", "increment-btn")
	AssertNoRemakes(t, tt, func() {
		if err := tt.Click("increment-btn"); err != nil {
			t.Fatalf("click increment: %v", err)
		}
	})
	AssertFrameBudget(t, tt, 0, 20, func() {
		count.Set(2)
	})
	if !tt.HasText("Count: 2") {
		t.Fatalf("expected Count: 2, got %v", tt.Texts())
	}
	AssertSettled(t, tt)
}

func TestUntrackedReadDetectedByTester(t *testing.T) {
	sig := myui.NewSignal("hello")
	tt := NewTester(t, func() {
		// Intentional untracked read inside view body.
		myui.Text(sig.Get())
	}, 200, 100, HygieneOptions{AllowUntracked: true})
	tt.Frame()

	if len(tt.Untracked()) == 0 {
		t.Fatal("expected untracked read to be reported by myui.Tester")
	}
}

func TestAutomationClientRoundTripAndErrors(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer serverConn.Close()

	done := make(chan struct{})
	go func() { //ward:allow bare-go
		defer close(done)
		r := bufio.NewReader(serverConn)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var req struct {
				ID     int64           `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if err := json.Unmarshal(line, &req); err != nil {
				return
			}
			var resp map[string]any
			switch req.Method {
			case "windows":
				resp = map[string]any{
					"id": req.ID,
					"result": map[string]any{
						"windows": []map[string]any{
							{"id": 1, "title": "VibeValley", "kind": "content", "focused": true, "visible": true},
						},
					},
				}
			case "tree":
				resp = map[string]any{
					"id": req.ID,
					"result": map[string]any{
						"window": 1,
						"nodes": []map[string]any{
							{"id": "10", "role": "button", "key": "rail-/board", "label": "Board", "bounds": map[string]any{"x": 4, "y": 80, "width": 64, "height": 50}},
						},
					},
				}
			case "act", "idle", "input":
				resp = map[string]any{"id": req.ID, "result": map[string]any{}}
			case "capture":
				resp = map[string]any{
					"id": req.ID,
					"result": map[string]any{
						"png":    base64.StdEncoding.EncodeToString([]byte("fakepng")),
						"width":  1280,
						"height": 800,
					},
				}
			default:
				resp = map[string]any{
					"id":    req.ID,
					"error": map[string]any{"code": "unknown_method", "message": "unknown"},
				}
			}
			out, _ := json.Marshal(resp)
			_, _ = serverConn.Write(append(out, '\n'))
		}
	}()

	cli := NewAutomationClientConn(clientConn)
	defer func() {
		_ = cli.Close()
		<-done
	}()

	wins, err := cli.Windows()
	if err != nil || len(wins) != 1 || wins[0].ID != 1 {
		t.Fatalf("Windows() = %+v, err=%v", wins, err)
	}
	tree, err := cli.Tree(1)
	if err != nil {
		t.Fatalf("Tree() err=%v", err)
	}
	node, ok := FindNodeByKey(tree, "rail-/board")
	if !ok || node.Role != "button" || node.Bounds.Width != 64 {
		t.Fatalf("FindNodeByKey failed: ok=%v node=%+v", ok, node)
	}
	if _, ok := FindNodeByRoleAndLabel(tree, "button", "Board"); !ok {
		t.Fatal("FindNodeByRoleAndLabel failed")
	}
	if err := cli.ActByKey(1, "rail-/board", "press"); err != nil {
		t.Fatalf("ActByKey err=%v", err)
	}
	if err := cli.InputKey(1, "Escape"); err != nil {
		t.Fatalf("InputKey err=%v", err)
	}
	if err := cli.Idle(1, 2000); err != nil {
		t.Fatalf("Idle err=%v", err)
	}
	pngBytes, w, h, err := cli.CapturePNG(1)
	if err != nil || string(pngBytes) != "fakepng" || w != 1280 || h != 800 {
		t.Fatalf("CapturePNG = (%q, %d, %d, %v)", string(pngBytes), w, h, err)
	}
	if err := cli.call("bogus", nil, nil); err == nil || !strings.Contains(err.Error(), "unknown_method") {
		t.Fatalf("expected unknown_method error, got %v", err)
	}
}
