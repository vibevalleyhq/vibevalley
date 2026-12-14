package oar

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// SdkRuntime drives Claude-compatible stream-json SDK CLIs (Qwen Code, Qoder CLI).
type SdkRuntime string

const (
	SdkQwen  SdkRuntime = "qwen"
	SdkQoder SdkRuntime = "qoder"
)

func (r SdkRuntime) ID() string { return string(r) }

func (r SdkRuntime) DisplayName() string {
	switch r {
	case SdkQwen:
		return "Qwen Code"
	case SdkQoder:
		return "Qoder CLI"
	default:
		return string(r)
	}
}

func (r SdkRuntime) Capabilities() core.Capabilities {
	spec, _ := core.LookupRuntimeSpec(r.ID())
	return spec.Capabilities
}

func (r SdkRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(r.ID())
}

func (r SdkRuntime) ProbesStartAgent() bool { return false }

func (r SdkRuntime) Installation(ctx context.Context) core.Installation {
	return core.ProbeInstallationWith(ctx, r.ID(), nil)
}

func (r SdkRuntime) ListModels(_ context.Context) ([]core.ModelInfo, error) {
	return []core.ModelInfo{}, nil
}

func (r SdkRuntime) AccountUsage(_ context.Context) (core.AccountUsage, error) {
	return core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: "capability_unavailable"}, nil
}

func qwenMcpConfig(servers []core.McpServer) json.RawMessage {
	entries := make(map[string]json.RawMessage, len(servers))
	for _, s := range servers {
		if s.Kind == core.McpServerHttp || (s.Kind == 0 && s.URL != "") {
			hdrs := make(map[string]string, len(s.Headers))
			for _, h := range s.Headers {
				hdrs[h.Key] = h.Value
			}
			type wire struct {
				HTTPURL string            `json:"httpUrl"`
				Headers map[string]string `json:"headers,omitempty"`
			}
			w := wire{HTTPURL: s.URL}
			if len(hdrs) > 0 {
				w.Headers = hdrs
			}
			b, _ := json.Marshal(w)
			entries[s.Name] = b
		} else {
			entries[s.Name] = s.ConfigEntry()
		}
	}
	b, _ := json.Marshal(entries)
	return b
}

func qoderConfig(opts *core.SessionOptions, args *[]string) (string, error) {
	if opts.SystemPrompt == nil && opts.AppendSystemPrompt == nil && len(opts.McpServers) == 0 {
		return "", nil
	}
	dir, err := core.PrivateDir("oar-qoder-")
	if err != nil {
		return "", err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if opts.SystemPrompt != nil {
		p, err := core.WriteSecretFile(dir, "system.txt", []byte(*opts.SystemPrompt))
		if err != nil {
			cleanup()
			return "", err
		}
		*args = append(*args, "--system-prompt-file", p)
	}
	if opts.AppendSystemPrompt != nil {
		p, err := core.WriteSecretFile(dir, "append.txt", []byte(*opts.AppendSystemPrompt))
		if err != nil {
			cleanup()
			return "", err
		}
		*args = append(*args, "--append-system-prompt-file", p)
	}
	if len(opts.McpServers) > 0 {
		p, err := core.WriteSecretFile(dir, "mcp.json", core.McpConfig(opts.McpServers))
		if err != nil {
			cleanup()
			return "", err
		}
		*args = append(*args, "--mcp-config", p)
	}
	return dir, nil
}

func (r SdkRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	if err := opts.Prepare(r.ID()); err != nil {
		return nil, err
	}
	binary, err := opts.ResolveBinary(r.ID())
	if err != nil {
		return nil, err
	}
	args := []string{"--input-format", "stream-json", "--output-format", "stream-json"}
	if opts.Model != nil {
		args = append(args, "--model", *opts.Model)
	}
	if opts.Resume != nil {
		args = append(args, "--resume", *opts.Resume)
	}
	if len(opts.AllowedTools) > 0 {
		args = append(args, "--allowed-tools", strings.Join(opts.AllowedTools, ","))
	}
	if len(opts.AdditionalDirectories) > 0 {
		args = append(args, "--include-directories", strings.Join(opts.AdditionalDirectories, ","))
	}
	if len(opts.DisallowedTools) > 0 {
		args = append(args, "--disallowed-tools", strings.Join(opts.DisallowedTools, ","))
	}

	var initReq json.RawMessage
	var secretsDir string
	switch r {
	case SdkQwen:
		args = append(args, "--channel=SDK")
		if opts.SystemPrompt != nil {
			args = append(args, "--system-prompt", *opts.SystemPrompt)
		}
		if opts.AppendSystemPrompt != nil {
			args = append(args, "--append-system-prompt", *opts.AppendSystemPrompt)
		}
		type qwenInit struct {
			Subtype    string          `json:"subtype"`
			McpServers json.RawMessage `json:"mcpServers,omitempty"`
		}
		qi := qwenInit{Subtype: "initialize"}
		if len(opts.McpServers) > 0 {
			qi.McpServers = qwenMcpConfig(opts.McpServers)
		}
		initReq, _ = json.Marshal(qi)
	case SdkQoder:
		filtered := opts.Env[:0]
		for _, kv := range opts.Env {
			if kv.Key != "QODER_EXPOSE_TOKEN_USAGE" {
				filtered = append(filtered, kv)
			}
		}
		opts.Env = append(filtered, core.EnvVar{Key: "QODER_EXPOSE_TOKEN_USAGE", Value: "1"})
		secretsDir, err = qoderConfig(&opts, &args)
		if err != nil {
			return nil, err
		}
	}
	return openSDKStream(ctx, binary, &opts, r.Capabilities(), streamLaunch{
		runtime:    r.ID(),
		args:       args,
		initialize: initReq,
		secretsDir: secretsDir,
	})
}
