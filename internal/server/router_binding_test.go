package server

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type testBindReq struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

type testBindResp struct {
	Echo   string `json:"echo"`
	Caller string `json:"caller"`
}

func TestRouterBinderSignaturesAndDirectAllocation(t *testing.T) {
	ctx := context.Background()
	caller := gateway.LocalOwnerContext()
	caller.TraceID = "trace-bind-test"

	type binderCase struct {
		name       string
		hasOut     bool
		usesCaller bool
		wantErr    bool
		install    func(r *Router, id protocol.EndpointId, calls *int, seenCaller *string, seenReq *testBindReq)
	}

	cases := []binderCase{
		{
			name:   "Bind_ok",
			hasOut: true,
			install: func(r *Router, id protocol.EndpointId, calls *int, _ *string, seenReq *testBindReq) {
				desc := protocol.NewDescriptor[testBindReq, testBindResp](id, protocol.Endpoint{Op: "test.bindOk"})
				Bind(r, desc, func(_ context.Context, req testBindReq) (testBindResp, *protocol.ApiError) {
					*calls++
					*seenReq = req
					return testBindResp{Echo: req.Key}, nil
				})
			},
		},
		{
			name:    "Bind_err",
			hasOut:  true,
			wantErr: true,
			install: func(r *Router, id protocol.EndpointId, calls *int, _ *string, seenReq *testBindReq) {
				desc := protocol.NewDescriptor[testBindReq, testBindResp](id, protocol.Endpoint{Op: "test.bindErr"})
				Bind(r, desc, func(_ context.Context, req testBindReq) (testBindResp, *protocol.ApiError) {
					*calls++
					*seenReq = req
					return testBindResp{}, protocol.NewApiError(protocol.BizCodeNotFound, "missing")
				})
			},
		},
		{
			name:   "BindVoid",
			hasOut: false,
			install: func(r *Router, id protocol.EndpointId, calls *int, _ *string, seenReq *testBindReq) {
				desc := protocol.NewDescriptor[testBindReq, protocol.NoOutput](id, protocol.Endpoint{Op: "test.bindVoid"})
				BindVoid(r, desc, func(_ context.Context, req testBindReq) *protocol.ApiError {
					*calls++
					*seenReq = req
					return nil
				})
			},
		},
		{
			name:       "BindCaller",
			hasOut:     true,
			usesCaller: true,
			install: func(r *Router, id protocol.EndpointId, calls *int, seenCaller *string, seenReq *testBindReq) {
				desc := protocol.NewDescriptor[testBindReq, testBindResp](id, protocol.Endpoint{Op: "test.bindCaller"})
				BindCaller(r, desc, func(_ context.Context, c gateway.CallerContext, req testBindReq) (testBindResp, *protocol.ApiError) {
					*calls++
					*seenCaller = c.TraceID
					*seenReq = req
					return testBindResp{Echo: req.Key, Caller: c.TraceID}, nil
				})
			},
		},
		{
			name:       "BindCaller_void",
			hasOut:     false,
			usesCaller: true,
			install: func(r *Router, id protocol.EndpointId, calls *int, seenCaller *string, seenReq *testBindReq) {
				desc := protocol.NewDescriptor[testBindReq, protocol.NoOutput](id, protocol.Endpoint{Op: "test.bindCallerVoid"})
				BindCaller(r, desc, func(_ context.Context, c gateway.CallerContext, req testBindReq) (protocol.NoOutput, *protocol.ApiError) {
					*calls++
					*seenCaller = c.TraceID
					*seenReq = req
					return protocol.NoOutput{}, nil
				})
			},
		},
	}

	directID := protocol.OpAgentList.ID()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &Router{handlers: make([]endpointBinding, len(protocol.AllEndpointIds))}
			id := directID
			var calls int
			var seenCaller string
			var seenReq testBindReq
			tc.install(r, id, &calls, &seenCaller, &seenReq)
			b := r.handlers[id]

			// 1. Corrupt JSON fails decoding without invoking business fn.
			rawOut, apiErr := b.callJSON(ctx, caller, json.RawMessage(`{"key":`))
			if apiErr == nil || apiErr.BizCode != protocol.BizCodeInvalidInput || rawOut != nil || calls != 0 {
				t.Fatalf("corrupt JSON: raw=%s err=%v calls=%d", string(rawOut), apiErr, calls)
			}

			// 2. Wrong direct type returns handled=false without invoking business fn.
			dOut, dErr, handled := b.callDirect(ctx, caller, "wrong-type")
			if handled || dErr != nil || dOut != nil || calls != 0 {
				t.Fatalf("wrong direct type: out=%v err=%v handled=%v calls=%d", dOut, dErr, handled, calls)
			}

			// 3. Valid JSON input.
			rawOut, apiErr = b.callJSON(ctx, caller, json.RawMessage(`{"key":"alpha","count":7}`))
			if calls != 1 || seenReq.Key != "alpha" || seenReq.Count != 7 {
				t.Fatalf("valid JSON call count/req mismatch: calls=%d req=%+v", calls, seenReq)
			}
			if tc.usesCaller && seenCaller != "trace-bind-test" {
				t.Fatalf("expected caller TraceID injected, got %q", seenCaller)
			}
			if tc.wantErr {
				if apiErr == nil || apiErr.BizCode != protocol.BizCodeNotFound || rawOut != nil {
					t.Fatalf("expected BizCodeNotFound with nil rawOut, got raw=%s err=%v", string(rawOut), apiErr)
				}
			} else if !tc.hasOut {
				// Void endpoints must return unencoded nil json.RawMessage (distinct from encoded `null` or `{}`).
				if apiErr != nil || rawOut != nil {
					t.Fatalf("expected nil rawOut and nil err for void binder, got raw=%q err=%v", string(rawOut), apiErr)
				}
			} else {
				if apiErr != nil || len(rawOut) == 0 || string(rawOut) == "null" {
					t.Fatalf("expected encoded JSON object, got raw=%q err=%v", string(rawOut), apiErr)
				}
			}

			// 4. Direct calls: value, pointer, untyped nil, and typed nil pointer.
			directInputs := []struct {
				label string
				arg   any
				want  testBindReq
			}{
				{"value", testBindReq{Key: "val", Count: 1}, testBindReq{Key: "val", Count: 1}},
				{"pointer", &testBindReq{Key: "ptr", Count: 2}, testBindReq{Key: "ptr", Count: 2}},
				{"untyped_nil", nil, testBindReq{}},
				{"typed_nil", (*testBindReq)(nil), testBindReq{}},
			}
			for _, di := range directInputs {
				prevCalls := calls
				dOut, dErr, handled = b.callDirect(ctx, caller, di.arg)
				if !handled || calls != prevCalls+1 || seenReq != di.want {
					t.Fatalf("direct %s: handled=%v calls=%d->%d gotReq=%+v want=%+v", di.label, handled, prevCalls, calls, seenReq, di.want)
				}
				if tc.wantErr {
					if dErr == nil || dErr.BizCode != protocol.BizCodeNotFound {
						t.Fatalf("direct %s expected BizCodeNotFound, got %v", di.label, dErr)
					}
				} else if !tc.hasOut {
					if dErr != nil || dOut != nil {
						t.Fatalf("direct %s void must return nil result, got %#v err=%v", di.label, dOut, dErr)
					}
				} else {
					if dErr != nil || dOut == nil {
						t.Fatalf("direct %s expected non-nil typed output, got %#v err=%v", di.label, dOut, dErr)
					}
				}
			}
		})
	}

	// Verify non-whitelisted endpoints do not allocate a callDirect closure.
	rNonDirect := &Router{handlers: make([]endpointBinding, len(protocol.AllEndpointIds))}
	Bind(rNonDirect, protocol.OpIssueCreate, func(_ context.Context, _ protocol.IssueRequest) (protocol.AppliedIssue, *protocol.ApiError) {
		return protocol.AppliedIssue{}, nil
	})
	if rNonDirect.handlers[protocol.OpIssueCreate.ID()].callDirect != nil {
		t.Fatalf("expected non-direct endpoint %s to leave callDirect nil", protocol.OpIssueCreate.Op())
	}

	// Also verify explicit distinction between nil json.RawMessage (void) and gateway.EncodeResult((*string)(nil)) (`null`).
	encodedNull, encErr := gateway.EncodeResult((*string)(nil))
	if encErr != nil || string(encodedNull) != "null" {
		t.Fatalf("expected EncodeResult[*string](nil) == \"null\", got %q err=%v", string(encodedNull), encErr)
	}
}

func TestAll14DirectEndpointsMatchJSONCallAndRejectNonWhitelisted(t *testing.T) {
	ctx := context.Background()
	cfg := ConfigForTest(t.TempDir())
	cfg.DebugEnabled = true
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(ctx, cfg, TestOverrides{
		Clock:        kitcore.NewManualClock(1765502000000),
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Close(closeCtx)
	})
	owner := gateway.LocalOwnerContext()

	// Seed 1 issue, 1 note, and 1 workspace session so get/list endpoints return populated payloads.
	appliedIss := callServerTyped[protocol.AppliedIssue](t, app, protocol.OpIssueCreate.ID(), protocol.IssueRequest{
		Title: "Direct vs JSON Parity Issue",
	})
	createdNote := callServerTyped[protocol.Note](t, app, protocol.OpNoteCreate.ID(), protocol.NoteRequest{
		Title:    "Direct vs JSON Parity Note",
		NoteType: protocol.NoteTypeDoc,
	})
	ws := callServerTyped[protocol.SessionWorkspace](t, app, protocol.OpSessionOpenWorkspace.ID(), protocol.SessionOpenWorkspaceInput{
		Runtime: "vivian",
	})

	type directCase struct {
		id  protocol.EndpointId
		req any
	}
	directCases := []directCase{
		{protocol.OpSessionEventList.ID(), protocol.SessionEventListInput{Id: ws.Id}},
		{protocol.OpSessionList.ID(), protocol.SessionListInput{}},
		{protocol.OpSessionGet.ID(), protocol.SessionGetInput{Id: ws.Id}},
		{protocol.OpIssueList.ID(), protocol.IssueFilter{}},
		{protocol.OpIssueGet.ID(), protocol.IssueGetInput{Id: appliedIss.Issue.Id}},
		{protocol.OpChannelList.ID(), nil},
		{protocol.OpChannelUnreadList.ID(), nil},
		{protocol.OpChannelMessageList.ID(), protocol.ChannelMessageListInput{Id: "general"}},
		{protocol.OpNoteList.ID(), protocol.NoteListRequest{}},
		{protocol.OpNoteGet.ID(), protocol.NoteGetInput{ID: createdNote.ID}},
		{protocol.OpAgentList.ID(), nil},
		{protocol.OpRuntimeList.ID(), nil},
		{protocol.OpRepoList.ID(), nil},
		{protocol.OpProjectList.ID(), nil},
	}
	if len(directCases) != 14 {
		t.Fatalf("expected 14 direct cases, got %d", len(directCases))
	}

	whitelisted := make(map[protocol.EndpointId]bool, len(directCases))
	for _, tc := range directCases {
		whitelisted[tc.id] = true
		if !isDirectEndpoint(tc.id) {
			t.Fatalf("expected %s to be in isDirectEndpoint whitelist", tc.id.Op())
		}
		rawReq := json.RawMessage(`{}`)
		if tc.req != nil {
			b, err := json.Marshal(tc.req)
			if err != nil {
				t.Fatalf("marshal %s req: %v", tc.id.Op(), err)
			}
			rawReq = b
		}

		env := app.Router().Call(ctx, owner, tc.id.Op(), rawReq)
		directRes, directErr, handled := app.Router().CallDirect(ctx, owner, tc.id.Op(), tc.req)
		if !handled {
			t.Fatalf("expected CallDirect handled=true for %s", tc.id.Op())
		}
		var directCode uint32
		if directErr != nil {
			directCode = directErr.BizCode.Code()
		}
		if env.BizCode != directCode {
			t.Fatalf("%s BizCode mismatch: JSON=%d Direct=%d", tc.id.Op(), env.BizCode, directCode)
		}
		directBytes, err := json.Marshal(directRes)
		if err != nil {
			t.Fatalf("marshal directRes for %s: %v", tc.id.Op(), err)
		}
		if !bytes.Equal(canonicalizeTestJSON(t, env.Data), canonicalizeTestJSON(t, directBytes)) {
			t.Fatalf("%s payload mismatch:\nJSON:   %s\nDirect: %s", tc.id.Op(), string(env.Data), string(directBytes))
		}
	}

	// Verify non-whitelisted endpoints return handled=false without mutating state (no double/unintended execution).
	issuesBefore := len(callServerTyped[[]protocol.Issue](t, app, protocol.OpIssueList.ID(), protocol.IssueFilter{}))
	if res, apiErr, handled := app.Router().CallDirect(ctx, owner, protocol.OpIssueCreate.Op(), protocol.IssueRequest{Title: "Should Not Run"}); handled || res != nil || apiErr != nil {
		t.Fatalf("expected non-whitelisted EndpointIssueCreate handled=false, got handled=%v res=%v err=%v", handled, res, apiErr)
	}
	issuesAfter := len(callServerTyped[[]protocol.Issue](t, app, protocol.OpIssueList.ID(), protocol.IssueFilter{}))
	if issuesAfter != issuesBefore {
		t.Fatalf("non-whitelisted CallDirect executed mutation: issues %d -> %d", issuesBefore, issuesAfter)
	}

	// Verify wrong argument type on whitelisted endpoint returns handled=false cleanly.
	if res, apiErr, handled := app.Router().CallDirect(ctx, owner, protocol.OpIssueGet.Op(), 12345); handled || res != nil || apiErr != nil {
		t.Fatalf("expected wrong-type CallDirect handled=false, got handled=%v res=%v err=%v", handled, res, apiErr)
	}

	// Verify exact total whitelisted count across all EndpointIds is 14, and ONLY those 14 allocate callDirect.
	totalWhitelisted := 0
	totalAllocatedDirect := 0
	for _, id := range protocol.AllEndpointIds {
		if app.Router().handlers[id].callDirect != nil {
			totalAllocatedDirect++
		}
		if isDirectEndpoint(id) {
			totalWhitelisted++
			if !whitelisted[id] {
				t.Fatalf("whitelisted endpoint %s missing from parity test table", id.Op())
			}
			if app.Router().handlers[id].callDirect == nil {
				t.Fatalf("whitelisted endpoint %s missing callDirect closure", id.Op())
			}
		} else if app.Router().handlers[id].callDirect != nil {
			t.Fatalf("non-whitelisted endpoint %s unexpectedly allocated callDirect closure", id.Op())
		}
	}
	if totalWhitelisted != 14 || totalAllocatedDirect != 14 {
		t.Fatalf("expected exactly 14 whitelisted/allocated direct endpoints, got whitelisted=%d allocated=%d", totalWhitelisted, totalAllocatedDirect)
	}
}

func canonicalizeTestJSON(t *testing.T, raw []byte) []byte {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("unmarshal JSON (%s): %v", string(raw), err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("remarshal JSON: %v", err)
	}
	return out
}
