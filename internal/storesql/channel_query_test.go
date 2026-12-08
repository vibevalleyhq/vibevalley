package storesql

import (
	"context"
	"fmt"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChannelAllWithReadCursorAndGetChannel(t *testing.T) {
	ctx := context.Background()
	st := openTestService(t)

	const total = 100
	for i := range total {
		id := fmt.Sprintf("ch-%03d", i)
		name := fmt.Sprintf("Channel %03d", i)
		if err := st.Channel.CreateChannel(ctx, NewChannel{
			ID:   id,
			Name: name,
			At:   1000 + int64(i),
		}); err != nil {
			t.Fatalf("CreateChannel %s: %v", id, err)
		}
		if i%2 == 0 {
			if err := st.Channel.SetReadCursor(ctx, "user:local", id, int64(i+1), 2000); err != nil {
				t.Fatalf("SetReadCursor %s: %v", id, err)
			}
		}
	}

	rows, err := st.Channel.AllChannelsWithReadCursor(ctx, "user:local")
	if err != nil {
		t.Fatalf("AllChannelsWithReadCursor: %v", err)
	}
	if len(rows) < total {
		t.Fatalf("expected at least %d channels, got %d", total, len(rows))
	}

	byID := make(map[string]ChannelWithReadRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	for i := range total {
		id := fmt.Sprintf("ch-%03d", i)
		r, ok := byID[id]
		if !ok {
			t.Fatalf("missing channel %s", id)
		}
		if i%2 == 0 {
			if r.ReadNumber == nil || *r.ReadNumber != int64(i+1) {
				t.Fatalf("channel %s: expected read_number=%d, got %v", id, i+1, r.ReadNumber)
			}
		} else {
			if r.ReadNumber != nil {
				t.Fatalf("channel %s: expected nil read_number, got %d", id, *r.ReadNumber)
			}
		}
	}

	// Primary-key GetChannel lookup.
	got, err := st.Channel.GetChannel(ctx, "ch-042")
	if err != nil || got == nil || got.ID != "ch-042" || got.Name == nil || *got.Name != "Channel 042" {
		t.Fatalf("GetChannel(ch-042) = %+v, err=%v", got, err)
	}
	if got.Notify != protocol.NotifyAll {
		t.Fatalf("expected NotifyAll, got %q", got.Notify)
	}
	missing, err := st.Channel.GetChannel(ctx, "ch-does-not-exist")
	if err != nil || missing != nil {
		t.Fatalf("expected (nil, nil) for missing channel, got (%+v, %v)", missing, err)
	}
}
