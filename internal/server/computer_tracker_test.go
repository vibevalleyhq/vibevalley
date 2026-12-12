package server

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/computer"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestDesktopControlExpiryReprojectsAndNeverClearsStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tasks := kitcore.NewTaskGroup(t.Context())
		defer tasks.Shutdown(time.Second)
		engine := computer.NewEngine(computer.Options{})
		var tracker *computerTakeoverTracker
		var published atomic.Pointer[protocol.ComputerTakeoverStatus]
		tracker = newComputerTakeoverTracker(engine, kitcore.SystemClock{}, func(ctx context.Context, mask protocol.SliceMask) {
			if mask != protocol.SliceMaskInbox {
				t.Errorf("unexpected invalidation %v", mask)
			}
			published.Store(tracker.Status())
		})
		tasks.Go("desktop-expiry", tracker.runExpiry)
		tracker.record(true, "scroll")
		time.Sleep(14 * time.Second)
		tracker.record(true, "type")
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if st := published.Load(); st == nil || !st.Active {
			t.Fatal("a stale timer expired the latest request")
		}
		time.Sleep(13 * time.Second)
		synctest.Wait()
		if published.Load() != nil {
			t.Fatal("idle desktop did not publish an empty status")
		}
		tracker.record(true, "type")
		engine.TripKillSwitch("owner")
		time.Sleep(16 * time.Second)
		synctest.Wait()
		if st := published.Load(); st == nil || !st.Tripped || st.Active {
			t.Fatal("stop cleared after TTL")
		}
	})
}
