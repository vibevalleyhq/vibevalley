package store_test

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestSecondaryIndexesUsedByQueryPlanner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, err := store.OpenService(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("OpenService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	cases := []struct {
		name      string
		query     string
		wantIndex string
	}{
		{
			name:      "connector_inbound_prune",
			query:     `DELETE FROM connector_inbound WHERE delivered = 1 AND created_at < 1000`,
			wantIndex: "connector_inbound_created_at",
		},
		{
			name:      "connector_outbox_prune",
			query:     `DELETE FROM connector_outbox WHERE NOT (state IN ('pending', 'processing')) AND created_at < 1000`,
			wantIndex: "connector_outbox_created_at",
		},
		{
			name:      "media_input_expires_at",
			query:     `SELECT id FROM media_input WHERE expires_at <= 1000`,
			wantIndex: "media_input_expires_at",
		},
		{
			name:      "media_input_phase",
			query:     `UPDATE media_input SET phase = 'failed' WHERE phase = 'uploading'`,
			wantIndex: "media_input_phase",
		},
		{
			name:      "media_input_sweepable_multi_index_or",
			query:     `SELECT id FROM media_input WHERE (expires_at <= 1000 OR phase = 'deleting') AND NOT EXISTS (SELECT 1 FROM media_input_pin WHERE media_input_pin.input_id = media_input.id)`,
			wantIndex: "media_input_expires_at",
		},
		{
			name:      "media_input_pin_release_by_holder",
			query:     `DELETE FROM media_input_pin WHERE holder = 'holder-1'`,
			wantIndex: "media_input_pin_holder",
		},
		{
			name:      "issue_board_window_closed",
			query:     `SELECT id FROM issue WHERE parent IS NULL AND closed_at IS NOT NULL ORDER BY closed_at DESC, number DESC LIMIT 20`,
			wantIndex: "issue_parent_closed_number",
		},
		{
			name:      "issue_by_acceptance_note_id",
			query:     `SELECT id FROM issue WHERE acceptance_note_id = 'note-1' LIMIT 1`,
			wantIndex: "issue_acceptance_note_id",
		},
		{
			name:      "session_inbox_by_channel_id",
			query:     `DELETE FROM session_inbox WHERE channel_id = 'ch-1'`,
			wantIndex: "session_inbox_channel_id",
		},
	}

	pool := svc.Pool()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := pool.Reader().QueryVal(ctx, "EXPLAIN QUERY PLAN "+tc.query)
			if err != nil {
				t.Fatalf("EXPLAIN QUERY PLAN: %v", err)
			}
			defer rows.Close()

			var details []string
			for rows.Next() {
				var id, parent, notused int
				var detail string
				if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
					t.Fatalf("scan plan: %v", err)
				}
				details = append(details, detail)
			}
			if err := rows.Err(); err != nil {
				t.Fatalf("rows.Err: %v", err)
			}
			plan := strings.Join(details, " | ")
			if strings.Contains(plan, "SCAN ") {
				t.Errorf("query plan contains full table SCAN: %s", plan)
			}
			if !strings.Contains(plan, tc.wantIndex) {
				t.Errorf("query plan does not use expected index %q: %s", tc.wantIndex, plan)
			}
		})
	}
}

func TestInsertMessageInTxConcurrentContiguousNumbers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, err := store.OpenService(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("OpenService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	_, _, err = db.RunTx(ctx, svc.Pool(), func(tx *db.Tx) (struct{}, error) {
		return struct{}{}, svc.Channel.CreateChannelInTx(ctx, tx, store.NewChannel{
			ID:   "ch-conc",
			Name: "conc",
			At:   1000,
		})
	})
	if err != nil {
		t.Fatalf("CreateChannelInTx: %v", err)
	}

	const workers = 16
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		nums = make([]int64, 0, workers)
		errs = make([]error, 0)
	)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			num, _, err := db.RunTxRetry(ctx, svc.Pool(), db.TxOptions{MaxAttempts: 10}, func(tx *db.Tx) (int64, error) {
				return svc.Channel.InsertMessageInTx(ctx, tx, store.NewMessage{
					ID:         fmt.Sprintf("msg-%02d", idx),
					ChannelID:  "ch-conc",
					Sender:     "user:self",
					SenderKind: protocol.ActorKindUser,
					SenderName: "Self",
					Kind:       protocol.MessageKindChat,
					Body:       fmt.Sprintf("hello %d", idx),
					At:         int64(2000 + idx),
					Revision:   int64(idx + 1),
				})
			})
			mu.Lock()
			if err != nil {
				errs = append(errs, err)
			} else {
				nums = append(nums, num)
			}
			mu.Unlock()
		}(i)
	}
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("concurrent InsertMessageInTx errors: %v", errs)
	}
	if len(nums) != workers {
		t.Fatalf("got %d message numbers, want %d", len(nums), workers)
	}
	sort.Slice(nums, func(i, j int) bool { return nums[i] < nums[j] })
	for i, n := range nums {
		if want := int64(i + 1); n != want {
			t.Fatalf("nums[%d] = %d, want %d (all=%v)", i, n, want, nums)
		}
	}
}
