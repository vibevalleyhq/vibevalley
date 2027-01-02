package store

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func openBenchService(b *testing.B) *Store {
	b.Helper()
	svc, err := OpenStore(context.Background(), b.TempDir())
	if err != nil {
		b.Fatalf("OpenStore: %v", err)
	}
	b.Cleanup(func() {
		if err := svc.Close(); err != nil {
			b.Errorf("Service.Close: %v", err)
		}
	})
	return svc
}

func BenchmarkReaderPoolConcurrentBurst(b *testing.B) {
	ctx := context.Background()
	svc := openBenchService(b)

	issues := make([]protocol.Issue, 200)
	for i := range issues {
		issues[i] = makeTestIssue(fmt.Sprintf("iss-pool-%03d", i+1), int64(i+1), fmt.Sprintf("Pool issue %d", i+1), int64(1_700_000_000_000+i*100))
		seedTestIssue(b, svc, &issues[i])
	}
	if err := svc.Issue.PutBatch(ctx, issues); err != nil {
		b.Fatalf("Issue.PutBatch: %v", err)
	}

	roleWorker := protocol.AgentRoleWorker
	for i := range 40 {
		sessID := fmt.Sprintf("sess-pool-%02d", i+1)
		sess := makeTestSession(sessID, protocol.SessionControllerUser, &roleWorker, int64(1_700_000_000_000+i*50))
		if err := svc.Session.Put(ctx, &sess, false); err != nil {
			b.Fatalf("Session.Put: %v", err)
		}
		events := make([]protocol.SessionEvent, 50)
		for j := range events {
			events[j] = protocol.NewSessionEvent(int64(j), 1, int64(1_700_000_000_000+j), protocol.SessionEventTypeAssistantMessage, fmt.Sprintf("msg-%d-%d", i, j))
		}
		if err := svc.Session.UpsertEventsBatch(ctx, []SessionEventBatch{{SessionID: sessID, Events: events}}); err != nil {
			b.Fatalf("UpsertEventsBatch: %v", err)
		}
	}

	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		var wg sync.WaitGroup
		wg.Add(6)
		for g := range 6 {
			go func(worker int) {
				defer wg.Done()
				switch worker % 3 {
				case 0:
					if _, err := svc.Issue.ListBoardWindow(ctx, 20, nil); err != nil {
						b.Errorf("ListBoardWindow: %v", err)
					}
				case 1:
					if _, err := svc.Session.All(ctx); err != nil {
						b.Errorf("Session.All: %v", err)
					}
				default:
					if _, err := svc.Session.ListEventsTail(ctx, "sess-pool-01", "", 50); err != nil {
						b.Errorf("ListEventsTail: %v", err)
					}
				}
			}(g)
		}
		wg.Wait()
	}
}

func BenchmarkIssueAllVsBoardWindow1500Closed(b *testing.B) {
	ctx := context.Background()
	svc := openBenchService(b)

	issues := make([]protocol.Issue, 0, 1540)
	for i := 1; i <= 1500; i++ {
		iss := makeTestIssue(fmt.Sprintf("iss-closed-%04d", i), int64(i), fmt.Sprintf("Closed issue %d", i), int64(1_700_000_000_000+i*100))
		iss.Status = protocol.IssueStatusDone
		closedAt := int64(1_700_100_000_000 + i*100)
		iss.ClosedAt = &closedAt
		seedTestIssue(b, svc, &iss)
		issues = append(issues, iss)
	}
	for i := 1; i <= 40; i++ {
		num := int64(1500 + i)
		iss := makeTestIssue(fmt.Sprintf("iss-open-%04d", i), num, fmt.Sprintf("Open issue %d", i), int64(1_700_200_000_000+i*100))
		iss.Status = protocol.IssueStatusInProgress
		seedTestIssue(b, svc, &iss)
		issues = append(issues, iss)
	}
	if err := svc.Issue.PutBatch(ctx, issues); err != nil {
		b.Fatalf("Issue.PutBatch: %v", err)
	}

	b.Run("IssueAll", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			got, err := svc.Issue.All(ctx)
			if err != nil || len(got) != 1540 {
				b.Fatalf("Issue.All = (%d, %v)", len(got), err)
			}
		}
	})

	b.Run("ListBoardWindow", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			got, err := svc.Issue.ListBoardWindow(ctx, 20, nil)
			if err != nil || len(got) != 60 {
				b.Fatalf("ListBoardWindow = (%d, %v)", len(got), err)
			}
		}
	})
}
