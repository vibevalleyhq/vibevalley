package durable

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/pkg/db"
)

func TestInsertSignalConcurrentContiguousSeq(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLiteFile(ctx, t.TempDir()+"/durable.db")
	if err != nil {
		t.Fatalf("OpenSQLiteFile: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	const workers = 16
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			err := store.WriteTx(ctx, func(_ StorageRead, w StorageWrite, _ *db.Tx, nowMS int64) (WriteOutcome, error) {
				_, err := w.InsertSignal(ctx, Signal{
					ID:          fmt.Sprintf("sig-%02d", idx),
					TaskID:      "task-conc",
					SignalName:  "wake",
					SignalKey:   fmt.Sprintf("key-%02d", idx),
					Payload:     json.RawMessage(`{"ok":true}`),
					CreatedAtMS: nowMS,
				})
				return WriteOutcome{}, err
			})
			if err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("concurrent InsertSignal errors: %v", errs)
	}

	rows, err := store.Pool().Reader().QueryVal(ctx, `SELECT "insert_seq" FROM "durable_signal" ORDER BY "insert_seq" ASC`)
	if err != nil {
		t.Fatalf("query insert_seq: %v", err)
	}
	defer rows.Close()

	var seqs []int64
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			t.Fatalf("scan insert_seq: %v", err)
		}
		seqs = append(seqs, seq)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err: %v", err)
	}
	if len(seqs) != workers {
		t.Fatalf("got %d signals, want %d", len(seqs), workers)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
	for i, seq := range seqs {
		if want := int64(i + 1); seq != want {
			t.Fatalf("seqs[%d] = %d, want %d (all=%v)", i, seq, want, seqs)
		}
	}
}
