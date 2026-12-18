package oar

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/acp"
	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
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

// Registry holds registered coding-agent Runtime implementations and MCP host helpers.
type Registry struct {
	runtimes []core.Runtime
}

func NewRegistry() *Registry {
	return &Registry{}
}

func (r *Registry) Register(runtime core.Runtime) {
	for i, existing := range r.runtimes {
		if existing.ID() == runtime.ID() {
			r.runtimes[i] = runtime
			return
		}
	}
	r.runtimes = append(r.runtimes, runtime)
}

func (r *Registry) List() []core.Runtime {
	return r.runtimes
}

func (r *Registry) Get(id string) core.Runtime {
	return core.FindRuntime(r.runtimes, id)
}

func (r *Registry) Require(id string) (core.Runtime, error) {
	if rt := r.Get(id); rt != nil {
		return rt, nil
	}
	return nil, core.UnknownRuntimeError(id)
}

func (r *Registry) ListMcpHosts(desired *mcp.McpServerConfig) []McpHostReport {
	return ListMcpHosts(desired)
}

func (r *Registry) McpStatus(host McpHostId, desired *mcp.McpServerConfig) McpHostReport {
	return McpStatus(host, desired)
}

func (r *Registry) InstallMcpHost(host McpHostId, cfg *mcp.McpServerConfig) (McpHostReport, error) {
	return InstallMcpHost(host, cfg)
}

func (r *Registry) UninstallMcpHost(host McpHostId, serverName string) (McpHostReport, error) {
	return UninstallMcpHost(host, serverName)
}

func (r *Registry) ListHostMcpServers(host McpHostId) ([]HostMcpServer, error) {
	return ListHostMcpServers(host)
}

func (r *Registry) UpsertHostMcpServer(host McpHostId, previousName *string, cfg *mcp.McpServerConfig, enabled bool) (HostMcpServer, error) {
	return UpsertHostMcpServer(host, previousName, cfg, enabled)
}

func (r *Registry) SetHostMcpServerEnabled(host McpHostId, serverName string, enabled bool) (HostMcpServer, error) {
	return SetHostMcpServerEnabled(host, serverName, enabled)
}

func (r *Registry) RemoveHostMcpServer(host McpHostId, serverName string) error {
	return RemoveHostMcpServer(host, serverName)
}

// DefaultRuntimes returns a Registry populated with every built-in runtime:
// antigravity (#1), pi (#2), claude, codex, remaining acp:* runtimes, qwen, qoder, and scripted.
func DefaultRuntimes() *Registry {
	reg := NewRegistry()
	for _, spec := range acp.BuiltinAgents() {
		if spec.ID == "antigravity" {
			reg.Register(acp.NewAcpRuntime(spec))
		}
	}
	reg.Register(NewPiRuntime())
	reg.Register(NewClaudeRuntime())
	reg.Register(NewCodexRuntime())
	for _, spec := range acp.BuiltinAgents() {
		if spec.ID != "antigravity" {
			reg.Register(acp.NewAcpRuntime(spec))
		}
	}
	reg.Register(NewKimiRuntime())
	reg.Register(NewMiniMaxCodeRuntime())
	reg.Register(SdkQwen)
	reg.Register(SdkQoder)
	reg.Register(DemoScriptedRuntime())
	return reg
}

// BrandThemes holds theme-specific SVG data URIs for light and dark host backgrounds.
type BrandThemes struct {
	Light string `json:"light,omitempty"`
	Dark  string `json:"dark,omitempty"`
}

// RuntimeBrand carries offline, browser-safe runtime branding metadata and inline SVG data URIs.
type RuntimeBrand struct {
	Name  string       `json:"name"`
	Icon  string       `json:"icon"`
	Icons *BrandThemes `json:"icons,omitempty"`
}

// RuntimeBrandIcon selects the icon data URI for the active host theme ("light" or "dark"),
// falling back to brand.Icon when no theme-specific override is present.
func RuntimeBrandIcon(brand RuntimeBrand, theme string) string {
	if brand.Icons != nil {
		switch strings.ToLower(strings.TrimSpace(theme)) {
		case "light":
			if brand.Icons.Light != "" {
				return brand.Icons.Light
			}
		case "dark":
			if brand.Icons.Dark != "" {
				return brand.Icons.Dark
			}
		}
	}
	return brand.Icon
}

// BrandForRuntime looks up offline RuntimeBrand metadata for a supported runtime ID.
func BrandForRuntime(runtimeID string) (RuntimeBrand, bool) {
	b, ok := runtimeBrandsRegistry[strings.TrimSpace(runtimeID)]
	return b, ok
}

// AllRuntimeBrands returns a copy of all registered runtime brands keyed by runtime ID.
func AllRuntimeBrands() map[string]RuntimeBrand {
	return maps.Clone(runtimeBrandsRegistry)
}

func encodeURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s) * 2)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '!' || c == '~' || c == '*' || c == '\'' || c == '(' || c == ')' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0F])
	}
	return b.String()
}

func svgURI(svg string) string {
	return "data:image/svg+xml," + encodeURIComponent(svg)
}

func monochromeBrand(name, currentColorSVG, lightHex, darkHex string) RuntimeBrand {
	return RuntimeBrand{
		Name: name,
		Icon: svgURI(currentColorSVG),
		Icons: &BrandThemes{
			Light: svgURI(strings.ReplaceAll(currentColorSVG, `fill="currentColor"`, `fill="`+lightHex+`"`)),
			Dark:  svgURI(strings.ReplaceAll(currentColorSVG, `fill="currentColor"`, `fill="`+darkHex+`"`)),
		},
	}
}

const (
	qoderSVG = `<svg fill="currentColor" fill-rule="evenodd" height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>Qoder</title><path d="M23.376 14.458v-4.056c0-2.304-1.003-4.154-2.748-5.075L11.612.574l-.046.086-.045.086c1.68.886 2.644 2.673 2.644 4.902v4.056a7.928 7.928 0 01-.014.454l-.005.061c-.005.081-.01.164-.018.245a4.897 4.897 0 01-.011.1l-.01.076c-.008.068-.015.135-.025.203l-.018.113-.01.058a9.99 9.99 0 01-.098.513l-.007.03a7.209 7.209 0 01-.074.294l-.024.086c-.027.099-.056.197-.087.296l-.027.085a9.592 9.592 0 01-.111.323l-.033.085-.018.046c-.032.082-.064.166-.098.248-.019.048-.04.096-.061.145l-.007.017a6 6 0 01-.084.187c-.024.056-.05.11-.077.165-.03.061-.058.122-.089.182a9.423 9.423 0 01-.176.332c-.03.056-.062.111-.094.167-.031.053-.062.108-.095.16-.033.055-.066.11-.101.164-.033.053-.065.104-.1.155-.034.055-.07.107-.111.169l-.099.144a15.193 15.193 0 01-.34.457c-.04.05-.08.102-.121.151l-.107.128-.007.008a6.987 6.987 0 01-.262.298l-.149.16-.116.12a9.562 9.562 0 01-.204.198l-.03.03-.072.069a9.05 9.05 0 01-.263.235l-.025.022-.029.026-.042.035a11.7 11.7 0 01-.22.18l-.07.055-.018.013a8.904 8.904 0 01-.194.146c-.029.02-.057.042-.086.063a7.7 7.7 0 01-.22.152l-.057.04a8.865 8.865 0 01-.293.185l-.062.037a10.424 10.424 0 01-.307.173l-.037.02-.196.103-.108.052-.012.006a6.196 6.196 0 01-.315.143c-.065.028-.13.054-.196.08l-.035.014-.086.034c-.07.026-.143.05-.215.075l-.039.014-.064.023a8.056 8.056 0 01-.323.097l-.63.173a7.285 7.285 0 01-.33.08l-.07.015c-.053.012-.104.023-.157.032l-.065.011-.085.015a2.332 2.332 0 01-.194.027l-.085.01a4.715 4.715 0 01-.16.018l-.034.003a4.861 4.861 0 01-.246.016h-.033a2.714 2.714 0 01-.155.005h-.106a3.384 3.384 0 01-.225-.007H4.86l-.15-.012-.066-.006a5.586 5.586 0 01-.187-.02l-.04-.005a5.14 5.14 0 01-.219-.035l-.054-.01a6.943 6.943 0 01-.347-.082l-.03-.008-.038-.01a5.034 5.034 0 01-.269-.086l-.063-.023a4.216 4.216 0 01-.188-.073l-.071-.031-.016-.007a4.959 4.959 0 01-.16-.074l-.026-.013a.164.164 0 00-.014-.007l-.671-.351.486.486h.016l8.995 4.742.093.048.03.014.02.01c.056.026.111.052.169.076l.016.008.073.032.195.076.022.008a.718.718 0 01.03.012l.014.004a4.693 4.693 0 00.323.1l.027.007c.073.02.147.038.22.055l.018.004.027.006.066.013.088.016c.075.014.15.026.226.038l.042.004c.064.009.128.016.193.022l.126.012.06.003.05.002.098.005c.046.002.094.002.14.003h.12c.05 0 .1-.002.161-.005h.033l.07-.004a6.17 6.17 0 00.184-.014l.033-.003a.753.753 0 00.058-.005l.108-.012.081-.01.08-.01.129-.021.082-.014.071-.012c.054-.01.107-.021.16-.033l.066-.013.059-.013c.096-.022.192-.046.287-.073l.63-.172a7.354 7.354 0 00.397-.122l.04-.015c.075-.025.149-.051.222-.078.032-.011.062-.024.093-.037l.03-.012c.067-.027.135-.054.2-.082l.128-.056.195-.09.021-.01.102-.05c.068-.034.135-.069.202-.105l.037-.02.073-.038c.08-.044.16-.092.24-.139l.026-.015a8.086 8.086 0 00.322-.2l.065-.045 1.98.902a1.748 1.748 0 002.472-1.59v-7.33l.004.004z" opacity=".5"></path><path d="M11.617.576a3.904 3.904 0 00-.093-.047c-.016-.009-.033-.016-.05-.024a5.854 5.854 0 00-.166-.077l-.09-.04a4.094 4.094 0 00-.194-.074c-.017-.006-.035-.015-.053-.02l-.013-.005a5.18 5.18 0 00-.277-.088l-.07-.019a4.034 4.034 0 00-.219-.053c-.015-.003-.03-.008-.044-.012L10.253.1l-.057-.011a5.177 5.177 0 00-.225-.036L9.928.047a5.972 5.972 0 00-.191-.022L9.669.02a1.33 1.33 0 00-.058-.005L9.515.009a4.058 4.058 0 00-.111-.005C9.354 0 9.304 0 9.254 0h-.109c-.052 0-.106.004-.16.004L8.884.01A5.32 5.32 0 008.7.022l-.083.006h-.008c-.05.005-.1.013-.15.019l-.12.014c-.056.008-.112.018-.169.028-.037.006-.074.011-.11.018a7.054 7.054 0 00-.572.133l-.63.172c-.111.031-.22.064-.33.1-.037.011-.072.025-.108.037a12.91 12.91 0 00-.345.126c-.067.027-.133.054-.2.083l-.128.055a11.916 11.916 0 00-.318.15 7.376 7.376 0 00-.311.163c-.082.045-.16.092-.24.14a9.424 9.424 0 00-.35.218l-.016.01-.06.04a9.242 9.242 0 00-.51.37 12.54 12.54 0 00-.315.254l-.043.034-.01.007-.045.041c-.09.078-.18.158-.268.24l-.106.101c-.07.067-.139.135-.207.204l-.056.054-.063.067-.153.164-.12.133-.148.17c-.024.03-.049.057-.073.086l-.043.053a5.96 5.96 0 00-.123.155l-.118.151c-.04.053-.08.106-.118.16l-.075.101-.038.056-.107.155-.11.164a9.91 9.91 0 00-.168.265c-.012.02-.023.043-.037.063a12.43 12.43 0 00-.192.335l-.09.168c-.019.034-.04.07-.057.105-.011.022-.02.043-.032.065l-.092.188-.08.167a19.15 19.15 0 00-.083.192c-.017.038-.035.076-.05.115-.008.016-.014.034-.021.051-.035.083-.067.167-.1.253l-.051.134c-.04.11-.077.22-.113.33l-.02.057c0 .002 0 .005-.002.007l-.008.026c-.032.1-.06.2-.09.301l-.023.089c-.027.1-.052.2-.075.301l-.007.03a7.63 7.63 0 00-.057.267l-.008.048c-.015.074-.026.148-.038.223L.082 8.4c-.011.078-.02.156-.029.234-.006.051-.013.103-.017.154a6.57 6.57 0 00-.02.26c-.003.044-.007.086-.009.13-.004.128-.007.257-.007.386v4.056c0 1.478.42 2.741 1.138 3.692A4.75 4.75 0 002.73 18.67l9.015 4.753c-1.656-.874-2.728-2.685-2.73-5.051v-4.056c0-.13.004-.26.01-.39.002-.043.006-.085.01-.128.005-.088.01-.174.019-.261l.017-.155c.01-.077.018-.155.029-.234l.026-.164c.013-.074.025-.15.039-.223.02-.105.04-.21.064-.313l.008-.031c.023-.1.048-.201.075-.301l.023-.088c.028-.1.058-.202.09-.302l.008-.025.021-.063c.036-.11.073-.22.113-.33l.052-.134c.031-.085.065-.169.1-.253.022-.056.047-.111.07-.166a13.856 13.856 0 01.164-.358c.03-.063.06-.126.092-.188l.088-.172a9.22 9.22 0 01.187-.338l.096-.164c.034-.057.069-.112.104-.168l.1-.159a10.49 10.49 0 01.567-.786l.123-.155.116-.139c.05-.057.098-.115.148-.171a14.092 14.092 0 01.272-.297 9.706 9.706 0 01.432-.425c.088-.083.177-.163.268-.241l.054-.048a10.08 10.08 0 01.553-.435l.092-.068c.075-.053.15-.105.226-.156.019-.013.038-.028.06-.04a9.18 9.18 0 01.362-.227c.08-.047.16-.094.241-.139l.11-.058a7.643 7.643 0 01.521-.256l.126-.056a7.509 7.509 0 01.546-.208l.107-.037c.11-.036.22-.069.33-.1l.63-.172c.095-.026.191-.05.287-.072l.097-.02c.062-.014.125-.029.187-.04l.114-.018c.055-.01.11-.02.166-.028.04-.006.08-.01.12-.014.053-.007.105-.014.157-.019l.083-.006c.061-.005.123-.01.184-.013.034-.003.067-.003.101-.004l.16-.006h.11a3.187 3.187 0 01.261.008l.153.01.067.007c.064.006.128.013.192.022l.043.005a5.232 5.232 0 01.281.047l.141.03c.073.016.146.035.218.053l.07.019c.094.026.187.055.278.087l.067.025a4.326 4.326 0 01.449.19l.143.072L11.617.576z"></path></svg>`

	qwenSVG = "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 141.38 140\">\n  <path\n    fill=\"currentColor\"\n    d=\"m140.93 85-16.35-28.33-1.93-3.34 8.66-15a3.323 3.323 0 0 0 0-3.34l-9.62-16.67c-.3-.51-.72-.93-1.22-1.22s-1.07-.45-1.67-.45H82.23l-8.66-15a3.33 3.33 0 0 0-2.89-1.67H51.43c-.59 0-1.17.16-1.66.45-.5.29-.92.71-1.22 1.22L32.19 29.98l-1.92 3.33H12.96c-.59 0-1.17.16-1.66.45-.5.29-.93.71-1.22 1.22L.45 51.66a3.323 3.323 0 0 0 0 3.34l18.28 31.67-8.66 15a3.32 3.32 0 0 0 0 3.34l9.62 16.67c.3.51.72.93 1.22 1.22s1.07.45 1.67.45h36.56l8.66 15a3.35 3.35 0 0 0 2.89 1.67h19.25a3.34 3.34 0 0 0 2.89-1.67l18.28-31.67h17.32c.6 0 1.17-.16 1.67-.45s.92-.71 1.22-1.22l9.62-16.67a3.323 3.323 0 0 0 0-3.34ZM51.44 3.33 61.07 20l-9.63 16.66h76.98l-9.62 16.66H45.67l-11.54-20zM57.21 120H22.58l9.63-16.67h19.25l-38.5-66.67h19.25l9.62 16.67L68.78 100l-11.55 20Zm61.59-33.34-9.62-16.67-38.49 66.67-9.63-16.67 9.63-16.66 26.94-46.67h23.1l17.32 30z\"\n  />\n</svg>\n"

	dshSVG = `<svg fill="currentColor" fill-rule="evenodd" height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>DeepSeek</title><path d="M23.748 4.482c-.254-.124-.364.113-.512.234-.051.039-.094.09-.137.136-.372.397-.806.657-1.373.626-.829-.046-1.537.214-2.163.848-.133-.782-.575-1.248-1.247-1.548-.352-.156-.708-.311-.955-.65-.172-.241-.219-.51-.305-.774-.055-.16-.11-.323-.293-.35-.2-.031-.278.136-.356.276-.313.572-.434 1.202-.422 1.84.027 1.436.633 2.58 1.838 3.393.137.093.172.187.129.323-.082.28-.18.552-.266.833-.055.179-.137.217-.329.14a5.526 5.526 0 01-1.736-1.18c-.857-.828-1.631-1.742-2.597-2.458a11.365 11.365 0 00-.689-.471c-.985-.957.13-1.743.388-1.836.27-.098.093-.432-.779-.428-.872.004-1.67.295-2.687.684a3.055 3.055 0 01-.465.137 9.597 9.597 0 00-2.883-.102c-1.885.21-3.39 1.102-4.497 2.623C.082 8.606-.231 10.684.152 12.85c.403 2.284 1.569 4.175 3.36 5.653 1.858 1.533 3.997 2.284 6.438 2.14 1.482-.085 3.133-.284 4.994-1.86.47.234.962.327 1.78.397.63.059 1.236-.03 1.705-.128.735-.156.684-.837.419-.961-2.155-1.004-1.682-.595-2.113-.926 1.096-1.296 2.746-2.642 3.392-7.003.05-.347.007-.565 0-.845-.004-.17.035-.237.23-.256a4.173 4.173 0 001.545-.475c1.396-.763 1.96-2.015 2.093-3.517.02-.23-.004-.467-.247-.588zM11.581 18c-2.089-1.642-3.102-2.183-3.52-2.16-.392.024-.321.471-.235.763.09.288.207.486.371.739.114.167.192.416-.113.603-.673.416-1.842-.14-1.897-.167-1.361-.802-2.5-1.86-3.301-3.307-.774-1.393-1.224-2.887-1.298-4.482-.02-.386.093-.522.477-.592a4.696 4.696 0 011.529-.039c2.132.312 3.946 1.265 5.468 2.774.868.86 1.525 1.887 2.202 2.891.72 1.066 1.494 2.082 2.48 2.914.348.292.625.514.891.677-.802.09-2.14.11-3.054-.614zm1-6.44a.306.306 0 01.415-.287.302.302 0 01.2.288.306.306 0 01-.31.307.303.303 0 01-.304-.308zm3.11 1.596c-.2.081-.399.151-.59.16a1.245 1.245 0 01-.798-.254c-.274-.23-.47-.358-.552-.758a1.73 1.73 0 01.016-.588c.07-.327-.008-.537-.239-.727-.187-.156-.426-.199-.688-.199a.559.559 0 01-.254-.078c-.11-.054-.2-.19-.114-.358.028-.054.16-.186.192-.21.356-.202.767-.136 1.146.016.352.144.618.408 1.001.782.391.451.462.576.685.914.176.265.336.537.445.848.067.195-.019.354-.25.452z"></path></svg>`

	claudeSVG = `<svg height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>Claude Code</title><path clip-rule="evenodd" d="M20.998 10.949H24v3.102h-3v3.028h-1.487V20H18v-2.921h-1.487V20H15v-2.921H9V20H7.488v-2.921H6V20H4.487v-2.921H3V14.05H0V10.95h3V5h17.998v5.949zM6 10.949h1.488V8.102H6v2.847zm10.51 0H18V8.102h-1.49v2.847z" fill="#D97757" fill-rule="evenodd"></path></svg>`

	codebuddySVG = `<svg fill="currentColor" fill-rule="evenodd" height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>CodeBuddy</title><path d="M18.777 1.647c.28-.02.536.114.972.51 1.018.926 2.437 2.828 3.318 4.452l.34.631.482.24.11.06v3.638a5.206 5.206 0 00-5.32-1.23c-.491.166-1.021.471-2.08 1.082l-6.09 3.516c-1.057.61-1.586.916-1.975 1.259a5.208 5.208 0 00-1.493 5.572c.165.49.471 1.02 1.082 2.08l.315.543h-3.26c-.685 0-1.34-.135-1.939-.377-.169-.956-.009-1.789.469-2.335.158-.18.164-.189.13-.493a11.846 11.846 0 01-.057-1.711l.02-.444-.667-1.18C2.1 15.622 1.445 14.078 1.192 12.9c-.133-.647-.125-.934.04-1.146.1-.128.427-.261.822-.334.994-.175 3.162-.017 5.575.41l.25.043.551-.487c.915-.81 1.522-1.264 2.641-1.962 1.167-.73 2.484-1.331 3.967-1.807l.476-.152.261-.688c.937-2.471 1.896-4.293 2.58-4.9.235-.21.25-.22.422-.23z"></path><path d="M12.139 18.2a1.203 1.203 0 011.642.44l1.296 2.243a1.204 1.204 0 01-2.083 1.203l-1.296-2.243a1.203 1.203 0 01.44-1.644zM18.629 14.452a1.203 1.203 0 011.642.44l1.295 2.244a1.203 1.203 0 11-2.083 1.203l-1.295-2.243a1.203 1.203 0 01.44-1.644z"></path></svg>`

	codexSVG = `<svg fill="currentColor" fill-rule="evenodd" height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>Codex</title><path clip-rule="evenodd" d="M8.086.457a6.105 6.105 0 013.046-.415c1.333.153 2.521.72 3.564 1.7a.117.117 0 00.107.029c1.408-.346 2.762-.224 4.061.366l.063.03.154.076c1.357.703 2.33 1.77 2.918 3.198.278.679.418 1.388.421 2.126a5.655 5.655 0 01-.18 1.631.167.167 0 00.04.155 5.982 5.982 0 011.578 2.891c.385 1.901-.01 3.615-1.183 5.14l-.182.22a6.063 6.063 0 01-2.934 1.851.162.162 0 00-.108.102c-.255.736-.511 1.364-.987 1.992-1.199 1.582-2.962 2.462-4.948 2.451-1.583-.008-2.986-.587-4.21-1.736a.145.145 0 00-.14-.032c-.518.167-1.04.191-1.604.185a5.924 5.924 0 01-2.595-.622 6.058 6.058 0 01-2.146-1.781c-.203-.269-.404-.522-.551-.821a7.74 7.74 0 01-.495-1.283 6.11 6.11 0 01-.017-3.064.166.166 0 00.008-.074.115.115 0 00-.037-.064 5.958 5.958 0 01-1.38-2.202 5.196 5.196 0 01-.333-1.589 6.915 6.915 0 01.188-2.132c.45-1.484 1.309-2.648 2.577-3.493.282-.188.55-.334.802-.438.286-.12.573-.22.861-.304a.129.129 0 00.087-.087A6.016 6.016 0 015.635 2.31C6.315 1.464 7.132.846 8.086.457zm-.804 7.85a.848.848 0 00-1.473.842l1.694 2.965-1.688 2.848a.849.849 0 001.46.864l1.94-3.272a.849.849 0 00.007-.854l-1.94-3.393zm5.446 6.24a.849.849 0 000 1.695h4.848a.849.849 0 000-1.696h-4.848z"></path></svg>`

	kimiDarkSVG  = `<svg height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>Kimi</title><path d="M21.846 0a1.923 1.923 0 110 3.846H20.15a.226.226 0 01-.227-.226V1.923C19.923.861 20.784 0 21.846 0z" fill="#1783FF"></path><path d="M11.065 11.199l7.257-7.2c.137-.136.06-.41-.116-.41H14.3a.164.164 0 00-.117.051l-7.82 7.756c-.122.12-.302.013-.302-.179V3.82c0-.127-.083-.23-.185-.23H3.186c-.103 0-.186.103-.186.23V19.77c0 .128.083.23.186.23h2.69c.103 0 .186-.102.186-.23v-3.25c0-.069.025-.135.069-.178l2.424-2.406a.158.158 0 01.205-.023l6.484 4.772a7.677 7.677 0 003.453 1.283c.108.012.2-.095.2-.23v-3.06c0-.117-.07-.212-.164-.227a5.028 5.028 0 01-2.027-.807l-5.613-4.064c-.117-.078-.132-.279-.028-.381z" fill="#fff"></path></svg>`
	kimiLightSVG = `<svg height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>Kimi</title><path d="M21.846 0a1.923 1.923 0 110 3.846H20.15a.226.226 0 01-.227-.226V1.923C19.923.861 20.784 0 21.846 0z" fill="#1783FF"></path><path d="M11.065 11.199l7.257-7.2c.137-.136.06-.41-.116-.41H14.3a.164.164 0 00-.117.051l-7.82 7.756c-.122.12-.302.013-.302-.179V3.82c0-.127-.083-.23-.185-.23H3.186c-.103 0-.186.103-.186.23V19.77c0 .128.083.23.186.23h2.69c.103 0 .186-.102.186-.23v-3.25c0-.069.025-.135.069-.178l2.424-2.406a.158.158 0 01.205-.023l6.484 4.772a7.677 7.677 0 003.453 1.283c.108.012.2-.095.2-.23v-3.06c0-.117-.07-.212-.164-.227a5.028 5.028 0 01-2.027-.807l-5.613-4.064c-.117-.078-.132-.279-.028-.381z" fill="#000"></path></svg>`

	piSVG = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 800 800\">\n  <path fill=\"#F09082\" d=\"M165.29 165.29H517.36V400H400V282.65H165.29Z\"/>\n  <path fill=\"#4D9ABF\" d=\"M165.29 282.65H282.65V400H400V517.36H282.65V634.72H165.29Z\"/>\n  <path fill=\"#F1BE58\" d=\"M517.36 400H634.72V634.72H517.36Z\"/>\n</svg>\n"

	grokSVG = `<svg fill="currentColor" fill-rule="evenodd" height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>Grok</title><path d="M9.27 15.29l7.978-5.897c.391-.29.95-.177 1.137.272.98 2.369.542 5.215-1.41 7.169-1.951 1.954-4.667 2.382-7.149 1.406l-2.711 1.257c3.889 2.661 8.611 2.003 11.562-.953 2.341-2.344 3.066-5.539 2.388-8.42l.006.007c-.983-4.232.242-5.924 2.75-9.383.06-.082.12-.164.179-.248l-3.301 3.305v-.01L9.267 15.292M7.623 16.723c-2.792-2.67-2.31-6.801.071-9.184 1.761-1.763 4.647-2.483 7.166-1.425l2.705-1.25a7.808 7.808 0 00-1.829-1A8.975 8.975 0 005.984 5.83c-2.533 2.536-3.33 6.436-1.962 9.764 1.022 2.487-.653 4.246-2.34 6.022-.599.63-1.199 1.259-1.682 1.925l7.62-6.815"></path></svg>`

	cursorSVG = `<svg fill="currentColor" fill-rule="evenodd" height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>Cursor</title><path d="M22.106 5.68L12.5.135a.998.998 0 00-.998 0L1.893 5.68a.84.84 0 00-.419.726v11.186c0 .3.16.577.42.727l9.607 5.547a.999.999 0 00.998 0l9.608-5.547a.84.84 0 00.42-.727V6.407a.84.84 0 00-.42-.726zm-.603 1.176L12.228 22.92c-.063.108-.228.064-.228-.061V12.34a.59.59 0 00-.295-.51l-9.11-5.26c-.107-.062-.063-.228.062-.228h18.55c.264 0 .428.286.296.514z"></path></svg>`

	opencodeSVG = `<svg fill="currentColor" fill-rule="evenodd" height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>opencode</title><path d="M16 6H8v12h8V6zm4 16H4V2h16v20z"></path></svg>`

	antigravitySVG = `<svg height="1em" style="flex:none;line-height:1" viewBox="0 0 24 24" width="1em" xmlns="http://www.w3.org/2000/svg"><title>Antigravity</title><mask height="23" id="lobe-icons-antigravity-0-_R_0_" maskUnits="userSpaceOnUse" width="24" x="0" y="1"><path d="M21.751 22.607c1.34 1.005 3.35.335 1.508-1.508C17.73 15.74 18.904 1 12.037 1 5.17 1 6.342 15.74.815 21.1c-2.01 2.009.167 2.511 1.507 1.506 5.192-3.517 4.857-9.714 9.715-9.714 4.857 0 4.522 6.197 9.714 9.715z" fill="#fff"></path></mask><g mask="url(#lobe-icons-antigravity-0-_R_0_)"><g filter="url(#lobe-icons-antigravity-1-_R_0_)"><path d="M-1.018-3.992c-.408 3.591 2.686 6.89 6.91 7.37 4.225.48 7.98-2.043 8.387-5.633.408-3.59-2.686-6.89-6.91-7.37-4.225-.479-7.98 2.043-8.387 5.633z" fill="#FFE432"></path></g><g filter="url(#lobe-icons-antigravity-2-_R_0_)"><path d="M15.269 7.747c1.058 4.557 5.691 7.374 10.348 6.293 4.657-1.082 7.575-5.653 6.516-10.21-1.058-4.556-5.691-7.374-10.348-6.292-4.657 1.082-7.575 5.653-6.516 10.21z" fill="#FC413D"></path></g><g filter="url(#lobe-icons-antigravity-3-_R_0_)"><path d="M-12.443 10.804c1.338 4.703 7.36 7.11 13.453 5.378 6.092-1.733 9.947-6.95 8.61-11.652C8.282-.173 2.26-2.58-3.833-.848-9.925.884-13.78 6.1-12.443 10.804z" fill="#00B95C"></path></g><g filter="url(#lobe-icons-antigravity-4-_R_0_)"><path d="M-12.443 10.804c1.338 4.703 7.36 7.11 13.453 5.378 6.092-1.733 9.947-6.95 8.61-11.652C8.282-.173 2.26-2.58-3.833-.848-9.925.884-13.78 6.1-12.443 10.804z" fill="#00B95C"></path></g><g filter="url(#lobe-icons-antigravity-5-_R_0_)"><path d="M-7.608 14.703c3.352 3.424 9.126 3.208 12.896-.483 3.77-3.69 4.108-9.459.756-12.883C2.69-2.087-3.083-1.871-6.853 1.82c-3.77 3.69-4.108 9.458-.755 12.883z" fill="#00B95C"></path></g><g filter="url(#lobe-icons-antigravity-6-_R_0_)"><path d="M9.932 27.617c1.04 4.482 5.384 7.303 9.7 6.3 4.316-1.002 6.971-5.448 5.93-9.93-1.04-4.483-5.384-7.304-9.7-6.301-4.316 1.002-6.971 5.448-5.93 9.93z" fill="#3186FF"></path></g><g filter="url(#lobe-icons-antigravity-7-_R_0_)"><path d="M2.572-8.185C.392-3.329 2.778 2.472 7.9 4.771c5.122 2.3 11.042.227 13.222-4.63 2.18-4.855-.205-10.656-5.327-12.955-5.122-2.3-11.042-.227-13.222 4.63z" fill="#FBBC04"></path></g><g filter="url(#lobe-icons-antigravity-8-_R_0_)"><path d="M-3.267 38.686c-5.277-2.072 3.742-19.117 5.984-24.83 2.243-5.712 8.34-8.664 13.616-6.592 5.278 2.071 11.533 13.482 9.29 19.195-2.242 5.713-23.613 14.298-28.89 12.227z" fill="#3186FF"></path></g><g filter="url(#lobe-icons-antigravity-9-_R_0_)"><path d="M28.71 17.471c-1.413 1.649-5.1.808-8.236-1.878-3.135-2.687-4.531-6.201-3.118-7.85 1.412-1.649 5.1-.808 8.235 1.878s4.532 6.2 3.119 7.85z" fill="#749BFF"></path></g><g filter="url(#lobe-icons-antigravity-10-_R_0_)"><path d="M18.163 9.077c5.81 3.93 12.502 4.19 14.946.577 2.443-3.612-.287-9.727-6.098-13.658-5.81-3.931-12.502-4.19-14.946-.577-2.443 3.612.287 9.727 6.098 13.658z" fill="#FC413D"></path></g><g filter="url(#lobe-icons-antigravity-11-_R_0_)"><path d="M-.915 2.684c-1.44 3.473-.97 6.967 1.05 7.804 2.02.837 4.824-1.3 6.264-4.772 1.44-3.473.97-6.967-1.05-7.804-2.02-.837-4.824 1.3-6.264 4.772z" fill="#FFEE48"></path></g></g><defs><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="17.587" id="lobe-icons-antigravity-1-_R_0_" width="19.838" x="-3.288" y="-11.917"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="1.117"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="38.565" id="lobe-icons-antigravity-2-_R_0_" width="38.9" x="4.251" y="-13.493"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="5.4"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="36.517" id="lobe-icons-antigravity-3-_R_0_" width="40.955" x="-21.889" y="-10.592"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="4.591"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="36.517" id="lobe-icons-antigravity-4-_R_0_" width="40.955" x="-21.889" y="-10.592"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="4.591"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="36.595" id="lobe-icons-antigravity-5-_R_0_" width="36.632" x="-19.099" y="-10.278"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="4.591"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="34.087" id="lobe-icons-antigravity-6-_R_0_" width="33.533" x=".981" y="8.758"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="4.363"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="35.276" id="lobe-icons-antigravity-7-_R_0_" width="35.978" x="-6.143" y="-21.659"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="3.954"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="46.523" id="lobe-icons-antigravity-8-_R_0_" width="45.114" x="-11.96" y="-.46"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="3.531"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="24.054" id="lobe-icons-antigravity-9-_R_0_" width="25.094" x="10.485" y=".58"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="3.159"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="30.007" id="lobe-icons-antigravity-10-_R_0_" width="33.508" x="5.833" y="-12.467"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="2.669"></feGaussianBlur></filter><filter color-interpolation-filters="sRGB" filterUnits="userSpaceOnUse" height="26.151" id="lobe-icons-antigravity-11-_R_0_" width="22.194" x="-8.355" y="-8.876"><feFlood flood-opacity="0" result="BackgroundImageFix"></feFlood><feBlend in="SourceGraphic" in2="BackgroundImageFix" result="shape"></feBlend><feGaussianBlur result="effect1_foregroundBlur_977_115" stdDeviation="3.303"></feGaussianBlur></filter></defs></svg>`

	minimaxCodeSVG = "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"6 6 52 52\">\n  <!-- MiniMax Code's symbol from agent.minimax.io (content-symbol.webp), traced to one path; its gradient redrawn as three fills. -->\n  <defs>\n    <clipPath id=\"minimax-code-mark\">\n      <path d=\"M31.8 7.76C31.17 7.77 30.67 7.8 30 7.87C29.33 7.94 28.45 8.06 27.8 8.17C27.15 8.29 26.72 8.39 26.1 8.56C25.48 8.72 24.75 8.93 24.1 9.17C23.45 9.4 22.82 9.67 22.2 9.95C21.58 10.23 21.02 10.51 20.4 10.87C19.78 11.22 19.08 11.67 18.5 12.07C17.92 12.48 17.37 13.22 16.9 13.3C16.43 13.38 16.12 12.77 15.7 12.58C15.28 12.39 14.82 12.25 14.4 12.17C13.98 12.09 13.63 12.07 13.2 12.1C12.77 12.13 12.27 12.21 11.8 12.35C11.33 12.5 10.83 12.73 10.4 12.97C9.97 13.21 9.51 13.54 9.22 13.8C8.94 14.06 8.8 14.25 8.68 14.5C8.56 14.75 8.54 15.1 8.52 15.3C8.5 15.5 8.53 15.57 8.57 15.7C8.61 15.83 8.66 15.96 8.77 16.1C8.87 16.24 9.04 16.41 9.2 16.52C9.36 16.63 9.52 16.7 9.7 16.73C9.88 16.77 9.9 16.85 10.3 16.74C10.7 16.63 11.67 16.21 12.1 16.07C12.53 15.92 12.65 15.91 12.9 15.87C13.15 15.84 13.4 15.83 13.6 15.87C13.8 15.9 14.26 15.71 14.09 16.1C13.92 16.49 12.91 17.68 12.56 18.2C12.2 18.72 12.22 18.7 11.96 19.2C11.7 19.7 11.25 20.58 10.98 21.2C10.71 21.82 10.53 22.38 10.36 22.9C10.19 23.42 10.09 23.82 9.97 24.3C9.86 24.78 9.76 25.25 9.67 25.8C9.59 26.35 9.5 26.88 9.47 27.6C9.43 28.32 9.44 29.48 9.46 30.1C9.47 30.72 9.5 30.85 9.56 31.3C9.61 31.75 9.69 32.28 9.79 32.8C9.89 33.32 10 33.83 10.17 34.4C10.33 34.97 10.53 35.6 10.77 36.2C11 36.8 11.28 37.43 11.57 38C11.85 38.57 12.11 39.03 12.47 39.6C12.84 40.17 13.54 41.07 13.75 41.4C13.95 41.73 13.91 41.35 13.7 41.55C13.49 41.75 12.79 42.31 12.5 42.6C12.21 42.89 12.14 43 11.96 43.3C11.77 43.6 11.52 44.05 11.38 44.4C11.24 44.75 11.16 45.05 11.09 45.4C11.02 45.75 10.97 46.13 10.97 46.5C10.96 46.87 10.99 47.23 11.06 47.6C11.13 47.97 11.23 48.35 11.37 48.7C11.5 49.05 11.62 49.33 11.87 49.7C12.11 50.07 12.48 50.55 12.85 50.9C13.22 51.25 13.64 51.57 14.1 51.82C14.56 52.07 15.05 52.29 15.6 52.42C16.15 52.55 16.88 52.62 17.4 52.62C17.92 52.62 18.33 52.52 18.7 52.44C19.07 52.36 19.23 52.32 19.6 52.15C19.97 51.98 20.12 51.97 20.9 51.43C21.68 50.88 23.65 49.31 24.3 48.87C24.95 48.42 24.62 48.76 24.8 48.76C24.98 48.76 25.23 48.81 25.4 48.88C25.57 48.95 25.69 49.08 25.8 49.18C25.91 49.28 25.96 49.15 26.03 49.5C26.11 49.85 26.19 50.88 26.27 51.3C26.34 51.72 26.37 51.73 26.47 52C26.57 52.27 26.67 52.57 26.87 52.9C27.07 53.23 27.37 53.67 27.66 54C27.95 54.33 28.28 54.61 28.6 54.85C28.92 55.09 29.27 55.29 29.6 55.45C29.93 55.61 30.22 55.74 30.6 55.84C30.98 55.94 31.48 56.02 31.9 56.06C32.32 56.09 32.68 56.09 33.1 56.04C33.52 55.99 33.99 55.89 34.4 55.75C34.81 55.61 35.23 55.41 35.59 55.2C35.95 54.99 36.28 54.73 36.55 54.5C36.82 54.27 37.01 54.07 37.23 53.8C37.44 53.53 37.64 53.3 37.84 52.9C38.04 52.5 38.28 51.97 38.42 51.4C38.56 50.83 38.58 49.88 38.68 49.5C38.78 49.12 38.88 49.21 39 49.1C39.12 48.99 39.25 48.91 39.4 48.85C39.55 48.8 39.72 48.75 39.9 48.76C40.08 48.77 39.83 48.47 40.47 48.9C41.1 49.33 42.98 50.82 43.7 51.34C44.42 51.86 44.43 51.83 44.8 52.01C45.17 52.19 45.48 52.31 45.9 52.41C46.32 52.51 46.77 52.62 47.3 52.62C47.83 52.62 48.55 52.55 49.1 52.42C49.65 52.29 50.18 52.05 50.6 51.83C51.02 51.62 51.33 51.36 51.6 51.14C51.87 50.92 52.01 50.79 52.25 50.5C52.49 50.21 52.81 49.78 53.02 49.4C53.23 49.02 53.39 48.6 53.51 48.2C53.63 47.8 53.7 47.33 53.73 47C53.77 46.67 53.77 46.53 53.73 46.2C53.7 45.87 53.62 45.35 53.53 45C53.44 44.65 53.36 44.43 53.2 44.1C53.04 43.77 52.76 43.3 52.55 43C52.33 42.7 52.17 42.53 51.9 42.28C51.63 42.03 51.11 41.65 50.95 41.5C50.8 41.35 50.77 41.67 50.96 41.4C51.14 41.13 51.72 40.4 52.05 39.9C52.38 39.4 52.65 38.97 52.94 38.4C53.24 37.83 53.58 37.1 53.83 36.5C54.08 35.9 54.25 35.42 54.43 34.8C54.62 34.18 54.8 33.48 54.93 32.8C55.07 32.12 55.18 31.62 55.23 30.7C55.28 29.78 55.26 28.13 55.23 27.3C55.2 26.47 55.12 26.22 55.04 25.7C54.95 25.18 54.84 24.68 54.73 24.2C54.61 23.72 54.5 23.3 54.33 22.8C54.17 22.3 53.95 21.72 53.73 21.2C53.52 20.68 53.28 20.18 53.03 19.7C52.78 19.22 52.66 18.93 52.23 18.3C51.8 17.67 50.67 16.31 50.46 15.9C50.26 15.49 50.83 15.85 51 15.87C51.17 15.88 51.08 15.83 51.5 15.97C51.92 16.11 53.05 16.58 53.5 16.71C53.95 16.84 54 16.77 54.2 16.74C54.4 16.71 54.54 16.64 54.7 16.53C54.86 16.43 55.04 16.24 55.14 16.1C55.25 15.96 55.29 15.85 55.33 15.7C55.37 15.55 55.4 15.4 55.38 15.2C55.36 15 55.32 14.73 55.2 14.5C55.08 14.27 54.95 14.05 54.68 13.8C54.41 13.55 53.95 13.22 53.57 13C53.19 12.78 52.76 12.6 52.4 12.48C52.04 12.36 51.78 12.3 51.4 12.27C51.02 12.23 50.53 12.21 50.1 12.26C49.67 12.31 49.22 12.42 48.8 12.55C48.38 12.69 48.13 13.23 47.6 13.08C47.07 12.93 46.27 12.09 45.6 11.66C44.93 11.22 44.22 10.81 43.6 10.48C42.98 10.15 42.45 9.92 41.9 9.68C41.35 9.44 40.9 9.27 40.3 9.07C39.7 8.87 38.97 8.64 38.3 8.47C37.63 8.31 37.05 8.18 36.3 8.07C35.55 7.95 34.55 7.85 33.8 7.8C33.05 7.75 32.43 7.75 31.8 7.76Z\"/>\n    </clipPath>\n    <linearGradient id=\"minimax-code-base\" x1=\"0.8\" y1=\"0.2\" x2=\"0.15\" y2=\"0.85\">\n      <stop offset=\"0\" stop-color=\"#00A8FF\"/>\n      <stop offset=\"0.55\" stop-color=\"#00B8FF\"/>\n      <stop offset=\"1\" stop-color=\"#00E2FF\"/>\n    </linearGradient>\n    <radialGradient id=\"minimax-code-deep\" cx=\"29\" cy=\"17\" r=\"25\" gradientUnits=\"userSpaceOnUse\">\n      <stop offset=\"0\" stop-color=\"#006CFF\"/>\n      <stop offset=\"0.35\" stop-color=\"#0074FF\" stop-opacity=\"0.85\"/>\n      <stop offset=\"1\" stop-color=\"#006EFF\" stop-opacity=\"0\"/>\n    </radialGradient>\n    <radialGradient id=\"minimax-code-glow\" cx=\"0\" cy=\"0\" r=\"1\" gradientUnits=\"userSpaceOnUse\" gradientTransform=\"translate(36 48) rotate(24) scale(31 11)\">\n      <stop offset=\"0\" stop-color=\"#BCFCFF\"/>\n      <stop offset=\"0.5\" stop-color=\"#9AF2FF\" stop-opacity=\"0.8\"/>\n      <stop offset=\"1\" stop-color=\"#9AF2FF\" stop-opacity=\"0\"/>\n    </radialGradient>\n  </defs>\n  <g clip-path=\"url(#minimax-code-mark)\">\n    <rect x=\"6\" y=\"6\" width=\"52\" height=\"52\" fill=\"url(#minimax-code-base)\"/>\n    <rect x=\"6\" y=\"6\" width=\"52\" height=\"52\" fill=\"url(#minimax-code-deep)\"/>\n    <rect x=\"6\" y=\"6\" width=\"52\" height=\"52\" fill=\"url(#minimax-code-glow)\"/>\n  </g>\n</svg>\n"
)

var runtimeBrandsRegistry = map[string]RuntimeBrand{
	"antigravity": {
		Name: "Antigravity",
		Icon: svgURI(antigravitySVG),
	},
	"claude": {
		Name: "Claude Code",
		Icon: svgURI(claudeSVG),
	},
	"codex":     monochromeBrand("Codex", codexSVG, "#000", "#fff"),
	"codebuddy": monochromeBrand("CodeBuddy Code", codebuddySVG, "#000", "#fff"),
	"cursor":    monochromeBrand("Cursor", cursorSVG, "#000", "#fff"),
	"dsh":       monochromeBrand("DeepSeek Harness", dshSVG, "#000", "#fff"),
	"grok":      monochromeBrand("Grok Build", grokSVG, "#000", "#fff"),
	"kimi": {
		Name: "Kimi Code",
		Icon: svgURI(kimiDarkSVG),
		Icons: &BrandThemes{
			Light: svgURI(kimiLightSVG),
			Dark:  svgURI(kimiDarkSVG),
		},
	},
	"minimax-code": {
		Name: "MiniMax Code",
		Icon: svgURI(minimaxCodeSVG),
	},
	"opencode": monochromeBrand("OpenCode", opencodeSVG, "#000", "#fff"),
	"pi": {
		Name: "Pi",
		Icon: svgURI(piSVG),
		Icons: &BrandThemes{
			Light: svgURI(piSVG),
			Dark:  svgURI(piSVG),
		},
	},
	"pi-durable": {
		Name: "Pi Durable",
		Icon: svgURI(piSVG),
		Icons: &BrandThemes{
			Light: svgURI(piSVG),
			Dark:  svgURI(piSVG),
		},
	},
	"qoder": monochromeBrand("Qoder", qoderSVG, "#111111", "#ffffff"),
	"qwen":  monochromeBrand("Qwen Code", qwenSVG, "#000", "#fff"),
}

// RuntimeDescriptor is the single-source metadata table for a runtime's vendor install spec,
// non-interactive native upgrade command, and zero-turn skill/command discovery directories.
type RuntimeDescriptor struct {
	ID                 string
	Install            *vendorInstallSpec
	UpgradeSubcmd      []string // appended to binary path when non-empty; npm specs upgrade via npm @latest
	HasSkillCatalog    bool
	ProjectSkillDirs   []string
	UserSkillDirs      []string
	HasCommandCatalog  bool
	ProjectCommandDirs []string
	UserCommandDirs    []string
}

var builtinRuntimeDescriptors = []RuntimeDescriptor{
	{
		ID: "antigravity",
		Install: &vendorInstallSpec{
			kind:      "script",
			source:    "https://antigravity.google/docs/cli",
			scriptURL: "https://antigravity.google/cli/install.sh",
			shell:     "bash",
			display:   "curl -fsSL https://antigravity.google/cli/install.sh | bash",
			tools:     []string{"curl", "bash"},
			writeDirs: func(h string) []string {
				return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".cache", "antigravity")}
			},
			windowsDetail: "Google documents, in PowerShell: irm https://antigravity.google/cli/install.ps1 | iex",
		},
		UpgradeSubcmd:    []string{"update"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".agents/skills", ".gemini/skills"},
		UserSkillDirs:    []string{".gemini/config/skills", ".gemini/antigravity-cli/builtin/skills"},
	},
	{
		ID: "claude",
		Install: &vendorInstallSpec{
			kind:      "script",
			source:    "https://code.claude.com/docs/en/setup",
			scriptURL: "https://claude.ai/install.sh",
			shell:     "bash",
			display:   "curl -fsSL https://claude.ai/install.sh | bash",
			tools:     []string{"curl", "bash"},
			writeDirs: func(h string) []string {
				return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".local", "share", "claude")}
			},
			windowsDetail: "Anthropic documents, in PowerShell: irm https://claude.ai/install.ps1 | iex",
		},
		UpgradeSubcmd:      []string{"update"},
		HasSkillCatalog:    true,
		ProjectSkillDirs:   []string{".claude/skills", ".agents/skills"},
		UserSkillDirs:      []string{".claude/skills"},
		HasCommandCatalog:  true,
		ProjectCommandDirs: []string{".claude/commands"},
		UserCommandDirs:    []string{".claude/commands"},
	},
	{
		ID: "codex",
		Install: &vendorInstallSpec{
			kind:      "script",
			source:    "https://github.com/openai/codex#installing-and-running-codex-cli",
			scriptURL: "https://chatgpt.com/codex/install.sh",
			shell:     "sh",
			shellEnv:  []string{"CODEX_NON_INTERACTIVE=1"},
			display:   "curl -fsSL https://chatgpt.com/codex/install.sh | CODEX_NON_INTERACTIVE=1 sh",
			tools:     []string{"curl", "sh"},
			writeDirs: func(h string) []string {
				return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".codex")}
			},
			windowsDetail: `OpenAI documents: powershell -ExecutionPolicy ByPass -c "irm https://chatgpt.com/codex/install.ps1 | iex"`,
		},
		UpgradeSubcmd:    []string{"update"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".codex/skills", ".agents/skills"},
		UserSkillDirs:    []string{".codex/skills"},
	},
	{
		ID: "opencode",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://opencode.ai/v2/docs/",
			scriptURL:     "https://opencode.ai/v2/install",
			shell:         "bash",
			display:       "curl -fsSL https://opencode.ai/v2/install | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".opencode", "bin")} },
			windowsDetail: "OpenCode 2 packages (npm install -g @opencode/cli) are documented on https://opencode.ai/v2/docs/",
		},
		UpgradeSubcmd:      []string{"upgrade"},
		HasSkillCatalog:    true,
		ProjectSkillDirs:   []string{".opencode/skills", ".agents/skills"},
		UserSkillDirs:      []string{".config/opencode/skills", ".opencode/skills"},
		HasCommandCatalog:  true,
		ProjectCommandDirs: []string{".opencode/commands"},
		UserCommandDirs:    []string{".config/opencode/commands", ".opencode/commands"},
	},
	{
		ID: "kimi",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://github.com/MoonshotAI/kimi-code#install",
			scriptURL:     "https://code.kimi.com/kimi-code/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://code.kimi.com/kimi-code/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".kimi-code")} },
			windowsDetail: "Moonshot documents, in PowerShell: irm https://code.kimi.com/kimi-code/install.ps1 | iex",
		},
		UpgradeSubcmd:    []string{"upgrade", "-y"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".kimi/skills", ".agents/skills"},
		UserSkillDirs:    []string{".kimi-code/skills", ".kimi/skills"},
	},
	{
		ID: "grok",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://docs.x.ai/build/overview",
			scriptURL:     "https://x.ai/cli/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://x.ai/cli/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".grok", "bin"), filepath.Join(h, ".grok")} },
			windowsDetail: "xAI documents, in PowerShell: irm https://x.ai/cli/install.ps1 | iex",
		},
		UpgradeSubcmd:    []string{"update"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".grok/skills", ".agents/skills"},
		UserSkillDirs:    []string{".grok/skills"},
	},
	{
		ID: "qwen",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://qwenlm.github.io/qwen-code-docs/en/users/quickstart/",
			scriptURL:     "https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.sh",
			shell:         "bash",
			shellArgs:     []string{"-s", "--", "--method", "standalone", "--no-modify-path"},
			display:       "curl -fsSL https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.sh | bash -s -- --method standalone --no-modify-path",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".qwen")} },
			windowsDetail: "Follow the official PowerShell installer at https://qwenlm.github.io/qwen-code-docs/en/users/quickstart/",
		},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".qwen/skills", ".agents/skills"},
		UserSkillDirs:    []string{".qwen/skills"},
	},
	{
		ID: "qoder",
		Install: &vendorInstallSpec{
			kind:      "script",
			source:    "https://docs.qoder.com/cli/troubleshoot-install",
			scriptURL: "https://qoder.com/install",
			shell:     "bash",
			shellArgs: []string{"-s", "--", "--skip-path"},
			display:   "curl -fsSL https://qoder.com/install | bash -s -- --skip-path",
			tools:     []string{"curl", "bash"},
			writeDirs: func(h string) []string {
				return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".qoder")}
			},
			windowsDetail: "Follow Qoder's official Windows installation instructions at https://docs.qoder.com/cli/troubleshoot-install",
		},
	},
	{
		ID: "pi",
		Install: &vendorInstallSpec{
			kind:          "npm",
			source:        "https://github.com/earendil-works/pi#getting-started",
			npmPackage:    "@earendil-works/pi-coding-agent",
			ignoreScripts: true,
		},
		HasSkillCatalog:    true,
		ProjectSkillDirs:   []string{".pi/skills", ".agents/skills"},
		UserSkillDirs:      []string{".pi/agent/skills", ".pi/skills"},
		HasCommandCatalog:  true,
		ProjectCommandDirs: []string{".pi/prompts"},
		UserCommandDirs:    []string{".pi/agent/prompts", ".pi/prompts"},
	},
	{
		ID: "dsh",
		Install: &vendorInstallSpec{
			kind:       "npm",
			source:     "https://www.npmjs.com/package/@deepseek-ai/dsh",
			npmPackage: "@deepseek-ai/dsh",
		},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".dsh/skills", ".agents/skills"},
		UserSkillDirs:    []string{".dsh/skills"},
	},
	{
		ID: "codebuddy",
		Install: &vendorInstallSpec{
			kind:       "npm",
			source:     "https://www.codebuddy.ai/docs/cli/installation",
			npmPackage: "@tencent-ai/codebuddy-code",
		},
	},
	{
		ID: "minimax-code",
		Install: &vendorInstallSpec{
			kind:       "npm",
			source:     "https://agent.minimax.io/docs/cli/quick-start",
			npmPackage: "@minimax-ai/code",
		},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".minimax/skills", ".agents/skills"},
		UserSkillDirs:    []string{".minimax/skills"},
	},
	{
		ID:               "vivian",
		Install:          &vendorInstallSpec{kind: "bundled"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".agents/skills"},
	},
	{
		ID:      "scripted",
		Install: &vendorInstallSpec{kind: "bundled"},
	},
}

// LookupRuntimeDescriptor looks up static lifecycle and inventory metadata for runtimeID (stripping an optional "acp:" prefix).
func LookupRuntimeDescriptor(runtimeID string) (*RuntimeDescriptor, bool) {
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")
	for i := range builtinRuntimeDescriptors {
		if builtinRuntimeDescriptors[i].ID == bare {
			return &builtinRuntimeDescriptors[i], true
		}
	}
	return nil, false
}

// AllRuntimeDescriptors returns a copy of all registered RuntimeDescriptors.
func AllRuntimeDescriptors() []RuntimeDescriptor {
	return slices.Clone(builtinRuntimeDescriptors)
}

const defaultOrientTimeout = 15 * time.Second

// OrientDepth selects the cost depth of an Orient probe sweep.
type OrientDepth string

const (
	// OrientLocal probes local binary installation and suggested versions only (no network or model startups).
	OrientLocal OrientDepth = "local"
	// OrientAccount adds account usage / quota snapshots on available runtimes.
	OrientAccount OrientDepth = "account"
	// OrientModels adds live model list discovery on available runtimes.
	OrientModels OrientDepth = "models"
)

// OrientOptions configures a bounded Orient sweep across a Registry.
type OrientOptions struct {
	Depth                OrientDepth
	Runtimes             []string
	Cwd                  string
	HomeDir              string
	Timeout              time.Duration
	IncludeCustomization bool
}

// CustomizationSummary holds optional counts of discovered native skills, commands, and MCP servers.
type CustomizationSummary struct {
	Skills     *int          `json:"skills,omitempty"`
	Commands   *int          `json:"commands,omitempty"`
	McpServers *int          `json:"mcpServers,omitempty"`
	Tools      *int          `json:"tools,omitempty"`
	ToolsView  InventoryView `json:"toolsView,omitempty"`
	Partial    bool          `json:"partial,omitempty"`
}

// RuntimeOrientation captures timestamped probe evidence for one runtime without imposing host readiness policy.
type RuntimeOrientation struct {
	RuntimeID        string                      `json:"runtimeId"`
	DisplayName      string                      `json:"displayName"`
	Capabilities     core.Capabilities           `json:"capabilities"`
	ObservedAt       uint64                      `json:"observedAt"`
	Installation     core.Installation           `json:"installation"`
	SuggestedVersion core.SuggestedVersionReport `json:"suggestedVersion"`
	InstallTimedOut  bool                        `json:"installTimedOut,omitempty"`
	AccountUsage     *core.AccountUsage          `json:"accountUsage,omitempty"`
	AccountError     string                      `json:"accountError,omitempty"`
	AccountTimedOut  bool                        `json:"accountTimedOut,omitempty"`
	Models           []core.ModelInfo            `json:"models,omitempty"`
	ModelsError      string                      `json:"modelsError,omitempty"`
	ModelsTimedOut   bool                        `json:"modelsTimedOut,omitempty"`
	ModelsSkipped    bool                        `json:"modelsSkipped,omitempty"`
	Customization    *CustomizationSummary       `json:"customization,omitempty"`
}

// OrientationSnapshot aggregates bounded probes across all selected runtimes.
type OrientationSnapshot struct {
	Depth      OrientDepth          `json:"depth"`
	ObservedAt uint64               `json:"observedAt"`
	Runtimes   []RuntimeOrientation `json:"runtimes"`
}

// Orient probes every selected runtime concurrently within one shared time budget,
// preserving partial, unsupported, and timed-out evidence.
func Orient(ctx context.Context, reg *Registry, opts OrientOptions) OrientationSnapshot {
	if reg == nil {
		reg = DefaultRuntimes()
	}
	depth := opts.Depth
	if depth == "" {
		depth = OrientLocal
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultOrientTimeout
	}
	bCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var targets []core.Runtime
	if len(opts.Runtimes) == 0 {
		targets = slices.Clone(reg.List())
	} else {
		for _, id := range opts.Runtimes {
			if rt := reg.Get(strings.TrimSpace(id)); rt != nil {
				targets = append(targets, rt)
			}
		}
	}

	results := make([]RuntimeOrientation, len(targets))
	var wg sync.WaitGroup
	invOpts := InventoryOptions{Cwd: opts.Cwd, HomeDir: opts.HomeDir}

	for i, rt := range targets {
		idx, runtime := i, rt
		wg.Go(func() {
			results[idx] = orientOneRuntime(bCtx, runtime, depth, opts.IncludeCustomization, invOpts)
		})
	}
	wg.Wait()

	return OrientationSnapshot{
		Depth:      depth,
		ObservedAt: core.NowMs(),
		Runtimes:   results,
	}
}

func orientOneRuntime(
	ctx context.Context,
	rt core.Runtime,
	depth OrientDepth,
	includeCustom bool,
	invOpts InventoryOptions,
) RuntimeOrientation {
	snap := RuntimeOrientation{
		RuntimeID:    rt.ID(),
		DisplayName:  rt.DisplayName(),
		Capabilities: rt.Capabilities(),
		ObservedAt:   core.NowMs(),
	}

	inst := rt.Installation(ctx)
	if ctx.Err() != nil && inst.Kind != core.InstallAvailable {
		snap.InstallTimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
	}
	snap.Installation = inst
	snap.SuggestedVersion = core.CheckSuggestedVersion(rt.ID(), inst)

	if includeCustom {
		var cust CustomizationSummary
		skills := DiscoverSkills(ctx, rt.ID(), invOpts)
		if skills.Kind == InventoryOK {
			n := len(skills.Items)
			cust.Skills = &n
			cust.Partial = cust.Partial || skills.Partial
		}
		cmds := DiscoverCommands(ctx, rt.ID(), invOpts)
		if cmds.Kind == InventoryOK {
			n := len(cmds.Items)
			cust.Commands = &n
			cust.Partial = cust.Partial || cmds.Partial
		}
		mcps := DiscoverMcpServers(ctx, rt.ID(), invOpts)
		if mcps.Kind == InventoryOK {
			n := len(mcps.Items)
			cust.McpServers = &n
			cust.Partial = cust.Partial || mcps.Partial
		}
		if depth != OrientLocal && inst.Kind == core.InstallAvailable {
			tools := DiscoverTools(ctx, rt.ID(), invOpts)
			if tools.Kind == InventoryOK {
				n := len(tools.Items)
				cust.Tools = &n
				cust.ToolsView = tools.View
				cust.Partial = cust.Partial || tools.Partial
			}
		}
		snap.Customization = &cust
	}

	if inst.Kind != core.InstallAvailable || depth == OrientLocal {
		return snap
	}

	// Probe account usage at `account` and `models` depths.
	usage, uErr := rt.AccountUsage(ctx)
	if uErr != nil {
		if ae, ok := errors.AsType[*core.AgentError](uErr); ok && ae.Kind == core.ErrUnsupported {
			u := core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: ae.Reason}
			snap.AccountUsage = &u
		} else {
			snap.AccountError = uErr.Error()
			snap.AccountTimedOut = errors.Is(uErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
		}
	} else {
		snap.AccountUsage = &usage
	}

	if depth != OrientModels {
		return snap
	}
	if ctx.Err() != nil {
		snap.ModelsSkipped = true
		snap.ModelsTimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		return snap
	}

	models, mErr := rt.ListModels(ctx)
	if mErr != nil {
		snap.ModelsError = mErr.Error()
		snap.ModelsTimedOut = errors.Is(mErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
	} else {
		snap.Models = models
	}
	return snap
}

// SideQuestionOptions configures a discarded forked one-shot inquiry on a saved session.
type SideQuestionOptions struct {
	SessionID string
	Question  string
	Cwd       string
	Model     *string
	Effort    *string
}

// AskSideQuestion forks a saved session ephemerally in read-only Plan mode, asks one question,
// disposes the fork immediately, and returns the answer without mutating the original conversation.
func AskSideQuestion(ctx context.Context, rt core.Runtime, opts SideQuestionOptions) (core.TurnResult, error) {
	if rt == nil {
		return core.TurnResult{}, core.UnknownRuntimeError("")
	}
	sid := strings.TrimSpace(opts.SessionID)
	if sid == "" {
		return core.TurnResult{}, core.UnsupportedError("session_id", "side question requires a non-empty saved session id")
	}
	q := strings.TrimSpace(opts.Question)
	if q == "" {
		return core.TurnResult{}, core.Rejected(core.RejectionUnsupported, "side question cannot be empty")
	}
	sessOpts := core.SessionOptions{
		Cwd:            opts.Cwd,
		Model:          opts.Model,
		Effort:         opts.Effort,
		Fork:           &core.SessionFork{SessionID: sid},
		Ephemeral:      true,
		PermissionMode: core.PermissionPlan,
	}
	sess, err := rt.Open(ctx, sessOpts)
	if err != nil {
		return core.TurnResult{}, err
	}
	defer sess.Dispose(context.Background())

	origin := core.InputOrigin{Kind: core.OriginSystem, Source: "side_question"}
	return core.PromptAndWait(ctx, sess, []core.ContentBlock{core.TextBlock(q)}, core.TurnOptions{Origin: &origin})
}
