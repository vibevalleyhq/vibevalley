package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/core"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

func TestMetricsRegistry(t *testing.T) {
	reg := NewMetricsRegistry()
	reg.RecordRPC(500, false)
	reg.RecordRPC(15_000, true)
	reg.RecordRPC(3_000_000, false)
	reg.RecordProjection(2_500)
	reg.RecordLatency(HistUIInputToPaint, 14_200)
	reg.AddCounter(CounterUIHitches, 2)
	reg.SetGauge(GaugeUILiveHostedViews, 1)

	snap := reg.Snapshot()
	if snap.RPCTotal != 3 || snap.RPCErrors != 1 || snap.RPCLatency.Count != 3 || snap.RPCLatency.MaxUS != 3_000_000 {
		t.Fatalf("unexpected RPC metrics: %+v", snap)
	}
	if snap.RPCLatency.Buckets[0] != 1 || snap.RPCLatency.Buckets[6] != 1 {
		t.Fatalf("unexpected buckets: %+v", snap.RPCLatency.Buckets)
	}
	if snap.Latencies["ui.input_to_paint"].MaxUS != 14_200 {
		t.Fatalf("unexpected ui latency: %+v", snap.Latencies)
	}
	if snap.Counters["ui.hitches"] != 2 || snap.Gauges["ui.live_hosted_views"] != 1 {
		t.Fatalf("unexpected extra counters/gauges: %+v %+v", snap.Counters, snap.Gauges)
	}
}

func TestRotatingLogSinkSizeAndDayRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs", "server.log")
	day1 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	clk := core.NewManualClock(day1.UnixMilli())

	sink := OpenRotatingLogSink(RotatingLogConfig{
		Path:       path,
		MaxBytes:   32,
		MaxFiles:   2,
		MaxAgeDays: 7,
		Clock:      clk,
	})
	defer sink.Close()

	for i := range 6 {
		sink.PushLine(fmt.Sprintf("entry-%02d-padding-0123456789", i))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("active log missing: %v", err)
	}
	if _, err := os.Stat(rotatedPath(path, 1)); err != nil {
		t.Fatalf(".1.log missing: %v", err)
	}
	if _, err := os.Stat(rotatedPath(path, 2)); err != nil {
		t.Fatalf(".2.log missing: %v", err)
	}
	if _, err := os.Stat(rotatedPath(path, 3)); err == nil {
		t.Fatalf(".3.log must be pruned beyond MaxFiles=2")
	}

	// Day rotation.
	dayPath := filepath.Join(dir, "logs", "desktop.log")
	sink2 := OpenRotatingLogSink(RotatingLogConfig{
		Path:       dayPath,
		MaxBytes:   1024 * 1024,
		MaxFiles:   3,
		MaxAgeDays: 7,
		Clock:      clk,
	})
	defer sink2.Close()
	sink2.PushLine("day-one")
	clk.Advance(24 * time.Hour)
	sink2.PushLine("day-two")
	prev, err := os.ReadFile(rotatedPath(dayPath, 1))
	if err != nil || string(prev) != "day-one\n" {
		t.Fatalf("expected day-one in rotated file, got %q %v", string(prev), err)
	}
	cur, err := os.ReadFile(dayPath)
	if err != nil || string(cur) != "day-two\n" {
		t.Fatalf("expected day-two in active file, got %q %v", string(cur), err)
	}
}

func TestRedactingHandlerAndTimelineHandler(t *testing.T) {
	core.SetGlobalSecrets([]string{"live-secret-987654"})
	defer core.SetGlobalSecrets(nil)

	var buf bytes.Buffer
	tl := NewTimeline(32, false)
	rh := NewRedactingHandler(RedactingHandlerOptions{
		Level:  slog.LevelDebug,
		Writer: &buf,
	})
	th := NewTimelineHandler(tl, "app")
	logger := slog.New(NewMultiHandler(rh, th))

	ctx := xid.WithTrace(context.Background(), "tr-42")
	logger.InfoContext(ctx, "auth check with live-secret-987654",
		slog.String("api_key", "sk-secretvalue123"),
		slog.Int("inputTokens", 500),
	)
	if tl.EventCount() != 0 {
		t.Fatalf("disabled timeline must record nothing")
	}
	line := buf.String()
	if strings.Contains(line, "live-secret-987654") || strings.Contains(line, "sk-secretvalue123") {
		t.Fatalf("secret leaked in log output: %s", line)
	}
	if !strings.Contains(line, "trace_id=tr-42") || !strings.Contains(line, "inputTokens=500") {
		t.Fatalf("missing expected log fields: %s", line)
	}

	tl.SetEnabled(true)
	logger.InfoContext(ctx, "server.op",
		slog.String("op", "issue.list"),
		slog.String("api_key", "sk-secretvalue123"),
		slog.Int64("duration_us", 1200),
	)
	g := tl.Span("boot", "shell_new", slog.String("route", "/issues"))
	g.End()
	tl.Counter("mem", "live_vms", 1.0)

	if tl.EventCount() != 3 {
		t.Fatalf("expected 3 timeline events, got %d", tl.EventCount())
	}
	raw := tl.ToPerfettoJSON()
	if strings.Contains(string(raw), "sk-secretvalue123") {
		t.Fatalf("secret leaked into Perfetto JSON: %s", string(raw))
	}
	var parsed struct {
		TraceEvents []struct {
			Name string `json:"name"`
			Ph   string `json:"ph"`
		} `json:"traceEvents"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid perfetto JSON: %v", err)
	}
	if len(parsed.TraceEvents) < 4 {
		t.Fatalf("expected metadata + 3 trace events, got %d", len(parsed.TraceEvents))
	}
}

func TestHitchRecorderAndBaseline(t *testing.T) {
	rec := NewHitchRecorder(2, core.NewManualClock(1000))
	if rec.RecordIfSlow("ui", "fast", 4.0, 50.0, nil) {
		t.Fatalf("fast op must not record")
	}
	if !rec.RecordIfSlow("ui", "nav1", 120.5, 50.0, func() json.RawMessage { return json.RawMessage(`{"vms":3}`) }) {
		t.Fatalf("slow op should record")
	}
	rec.RecordIfSlow("boot", "first", 200.0, 100.0, nil)
	rec.RecordIfSlow("ui", "nav2", 300.0, 50.0, nil)

	snap := rec.Snapshot()
	if len(snap) != 2 || snap[0].Name != "first" || snap[1].Name != "nav2" {
		t.Fatalf("unexpected hitch ring: %+v", snap)
	}
	if len(rec.Since(2)) != 1 {
		t.Fatalf("unexpected since(2): %+v", rec.Since(2))
	}

	summary := SummarizeMS([]float64{5, 10, 15, 20, 100}, 50)
	if summary.Count != 5 || summary.P50MS != 15 || summary.MaxMS != 100 || summary.HitchRatio != 0.2 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}
