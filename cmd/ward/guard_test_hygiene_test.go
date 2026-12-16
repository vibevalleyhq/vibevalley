package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGuardNoLeakedMyGoTester(t *testing.T) {
	root := t.TempDir()
	guiDir := filepath.Join(root, "gui", "sample")
	if err := os.MkdirAll(guiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package sample

import (
	"testing"
	myui "github.com/egoist/mygo/ui"
)

func TestLeaked(t *testing.T) {
	tt := myui.NewTester(func() {}, 320, 240)
	tt.Frame()
}

func TestClosedWithDefer(t *testing.T) {
	tt := myui.NewTester(func() {}, 320, 240)
	defer tt.Close()
	tt.Frame()
}

func TestClosedWithCleanup(t *testing.T) {
	tt := myui.NewTesterWith(func() {}, 320, 240, myui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
}

func TestSubtestLeaked(t *testing.T) {
	t.Run("sub", func(t *testing.T) {
		sub := myui.NewTester(func() {}, 320, 240)
		sub.Frame()
	})
}

func helperReturnsTester() *myui.Tester {
	return myui.NewTester(func() {}, 320, 240)
}
`
	if err := os.WriteFile(filepath.Join(guiDir, "sample_test.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	var report GuardReport
	if err := scanLeakedMyGoTesters(root, []string{"./..."}, &report); err != nil {
		t.Fatalf("scanLeakedMyGoTesters: %v", err)
	}
	if len(report.Violations) != 2 {
		t.Fatalf("expected 2 no-leaked-tester violations, got %d: %+v", len(report.Violations), report.Violations)
	}
	for _, v := range report.Violations {
		if v.Rule != "no-leaked-tester" {
			t.Fatalf("unexpected rule %q", v.Rule)
		}
	}
}
