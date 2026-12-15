package main

import (
	"testing"
)

func TestGuardSSOTEnvAndSecretRules(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/ssot\n\ngo 1.24\n")
	writeTestFile(t, dir, "internal/protocol/settings.go", `package protocol
type Settings struct { DeepseekApiKey *string }
type ProviderConnection struct { ApiKey *string }
type MediaAccount struct { ApiKey *string }
type Issue struct { AssignedAgent *string }
`)
	writeTestFile(t, dir, "internal/env/env.go", `package env
import "os"
func Good() string { return os.Getenv("VIBEVALLEY_HOME") }
`)
	writeTestFile(t, dir, "internal/server/svc/setting/service.go", `package setting
import "example.com/ssot/internal/protocol"
func Good(s protocol.Settings, c protocol.ProviderConnection) *string {
	if c.ApiKey != nil { return c.ApiKey }
	return s.DeepseekApiKey
}
`)
	writeTestFile(t, dir, "internal/server/svc/demo/bad.go", `package demo
import (
	"os"
	"example.com/ssot/internal/protocol"
)
func Bad(s protocol.Settings, c protocol.ProviderConnection, m protocol.MediaAccount, iss protocol.Issue) string {
	_ = os.Getenv("VIBEVALLEY_DEBUG")
	_ = os.Getenv("DEEPSEEK_API_KEY")
	_, _ = os.LookupEnv("VIBEVALLEY_PORT")
	_ = os.Getenv("HOME") // clean: not VIBEVALLEY_* or DEEPSEEK_*
	_ = s.DeepseekApiKey
	_ = c.ApiKey
	_ = m.ApiKey
	_ = iss.AssignedAgent
	return ""
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/ssot"
	report, err := RunGuard(dir, []string{"./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	var envCount, secretCount, assignedCount int
	for _, v := range report.Violations {
		switch v.Rule {
		case "no-raw-vibevalley-env":
			envCount++
		case "no-raw-settings-secret":
			secretCount++
		case "no-assigned-agent-ui":
			assignedCount++
		default:
			t.Errorf("unexpected violation: %+v", v)
		}
	}
	if envCount != 3 {
		t.Errorf("expected 3 no-raw-vibevalley-env violations, got %d (%+v)", envCount, report.Violations)
	}
	if secretCount != 3 {
		t.Errorf("expected 3 no-raw-settings-secret violations, got %d (%+v)", secretCount, report.Violations)
	}
	if assignedCount != 1 {
		t.Errorf("expected 1 no-assigned-agent-ui violation, got %d (%+v)", assignedCount, report.Violations)
	}
}
