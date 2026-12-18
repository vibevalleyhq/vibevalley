package oar

import "testing"

func TestUpgradeDisplayCommand(t *testing.T) {
	cases := []struct {
		id   string
		bin  string
		want string
	}{
		{"claude", "/usr/local/bin/claude", "/usr/local/bin/claude update"},
		{"codex", "", "codex update"},
		{"kimi", "/opt/bin/kimi", "/opt/bin/kimi upgrade -y"},
		{"opencode", "", "opencode upgrade"},
		{"pi", "", "npm install -g --ignore-scripts @earendil-works/pi-coding-agent@latest"},
		{"dsh", "", "npm install -g @deepseek-ai/dsh@latest"},
		{"minimax-code", "", "npm install -g @minimax-ai/code@latest"},
		{"vivian", "", ""},
		{"unknown-rt", "", ""},
	}
	for _, tc := range cases {
		if got := UpgradeDisplayCommand(tc.id, tc.bin); got != tc.want {
			t.Errorf("UpgradeDisplayCommand(%q, %q) = %q, want %q", tc.id, tc.bin, got, tc.want)
		}
	}
}

func TestLastMeaningfulOutputLine(t *testing.T) {
	got := lastMeaningfulOutputLine("line 1\n  actual error detail  \r\n   \n")
	if got != "actual error detail" {
		t.Fatalf("lastMeaningfulOutputLine = %q, want %q", got, "actual error detail")
	}
}
