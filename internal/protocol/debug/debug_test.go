package debug

import (
	"encoding/json"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestDebugExternalDescriptorsBindIDAndCheckResult(t *testing.T) {
	cases := []struct {
		name  string
		gotID protocol.EndpointId
		gotOp string
		base  protocol.Descriptor[json.RawMessage, json.RawMessage]
	}{
		{"snapshot", OpDebugSnapshot.ID(), OpDebugSnapshot.Op(), protocol.OpDebugSnapshot},
		{"trajectory.list", OpDebugTrajectoryList.ID(), OpDebugTrajectoryList.Op(), protocol.OpDebugTrajectoryList},
		{"trajectory.get", OpDebugTrajectoryGet.ID(), OpDebugTrajectoryGet.Op(), protocol.OpDebugTrajectoryGet},
		{"trajectory.export", OpDebugTrajectoryExport.ID(), OpDebugTrajectoryExport.Op(), protocol.OpDebugTrajectoryExport},
		{"override.set", OpDebugOverrideSet.ID(), OpDebugOverrideSet.Op(), protocol.OpDebugOverrideSet},
		{"bundle.export", OpDebugBundleExport.ID(), OpDebugBundleExport.Op(), protocol.OpDebugBundleExport},
	}
	for _, tc := range cases {
		if tc.gotID != tc.base.ID() || tc.gotOp != tc.base.Op() {
			t.Fatalf("%s: got (%d, %q), want (%d, %q)", tc.name, tc.gotID, tc.gotOp, tc.base.ID(), tc.base.Op())
		}
		if err := protocol.CheckResult(tc.gotOp, json.RawMessage(`"not-valid-for-debug-payload"`)); err == nil {
			t.Fatalf("%s: expected CheckResult to reject string payload", tc.name)
		}
	}
	if err := protocol.CheckResult(OpDebugTrajectoryList.Op(), json.RawMessage(`[]`)); err != nil {
		t.Fatalf("expected valid [] for debug.trajectory.list, got %v", err)
	}
}
