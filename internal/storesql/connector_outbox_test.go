package storesql

import (
	"context"
	"fmt"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestConnectorDropPendingAndStaleOutgoing(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)
	id := protocol.ConnectorIDWeixin

	base := int64(1_700_000_000_000)
	for i := range 5 {
		msgID := fmt.Sprintf("msg-%d", i+1)
		if err := svc.Connector.AddOutgoing(ctx, id, msgID, []string{"body-" + msgID}, base+int64(i)*3_600_000); err != nil {
			t.Fatalf("AddOutgoing %d: %v", i, err)
		}
	}
	n, err := svc.Connector.CountPending(ctx, id)
	if err != nil || n != 5 {
		t.Fatalf("expected 5 pending, got %d (err=%v)", n, err)
	}

	// Drop rows older than base + 1.5h -> drops msg-1 and msg-2 (2 rows), leaving 3.
	droppedStale, err := svc.Connector.DropStalePendingOutgoing(ctx, id, base+5_400_000, "expired")
	if err != nil || droppedStale != 2 {
		t.Fatalf("expected 2 stale dropped, got %d (err=%v)", droppedStale, err)
	}

	// Keep only latest 2 -> drops msg-3 (1 row), leaving msg-4 and msg-5.
	droppedExcess, err := svc.Connector.DropPendingOutgoing(ctx, id, 2, "excess")
	if err != nil || droppedExcess != 1 {
		t.Fatalf("expected 1 excess dropped, got %d (err=%v)", droppedExcess, err)
	}
	remaining, err := svc.Connector.PendingOutgoing(ctx, id)
	if err != nil || len(remaining) != 2 || remaining[0].Message != "msg-4" || remaining[1].Message != "msg-5" {
		t.Fatalf("expected msg-4 and msg-5 remaining, got %+v (err=%v)", remaining, err)
	}

	// KeepLatest=0 -> drops all remaining pending rows.
	droppedAll, err := svc.Connector.DropPendingOutgoing(ctx, id, 0, "cleared")
	if err != nil || droppedAll != 2 {
		t.Fatalf("expected 2 cleared, got %d (err=%v)", droppedAll, err)
	}
	n, err = svc.Connector.CountPending(ctx, id)
	if err != nil || n != 0 {
		t.Fatalf("expected 0 pending after clear, got %d (err=%v)", n, err)
	}
}
