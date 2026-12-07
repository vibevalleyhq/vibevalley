package oar

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/BurntSushi/toml"

	"vibevalley.dev/vibevalley/kit/oar/mcp"
)

// HostMcpTransportKind discriminates Stdio vs StreamableHttp host MCP transports.
type HostMcpTransportKind string

const (
	HostTransportStdio          HostMcpTransportKind = "stdio"
	HostTransportStreamableHTTP HostMcpTransportKind = "streamableHttp"
)

// HostMcpTransport represents a transport parsed from or written to a host agent config.
type HostMcpTransport struct {
	Type      HostMcpTransportKind `json:"type"`
	Command   string               `json:"command,omitempty"`
	Args      []string             `json:"args,omitempty"`
	Env       map[string]string    `json:"env,omitempty"`
	URL       string               `json:"url,omitempty"`
	Headers   map[string]string    `json:"headers,omitempty"`
	Stateless bool                 `json:"stateless,omitempty"`
}

func HostMcpTransportFromSpec(spec mcp.McpTransportSpec) HostMcpTransport {
	hdrs := make(map[string]string, len(spec.Headers))
	for k, v := range spec.Headers {
		hdrs[k] = v
	}
	return HostMcpTransport{
		Type:      HostTransportStreamableHTTP,
		URL:       spec.URL,
		Headers:   hdrs,
		Stateless: spec.Stateless,
	}
}

func (t HostMcpTransport) Equal(other HostMcpTransport) bool {
	if t.Type != other.Type {
		return false
	}
	switch t.Type {
	case HostTransportStdio:
		return t.Command == other.Command && slices.Equal(t.Args, other.Args) && mapsEqual(t.Env, other.Env)
	case HostTransportStreamableHTTP:
		return t.URL == other.URL && t.Stateless == other.Stateless && mapsEqual(t.Headers, other.Headers)
	default:
		return true
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// HostMcpConfig is a named host MCP entry (supports both stdio and HTTP).
type HostMcpConfig struct {
	Name      string           `json:"name"`
	Transport HostMcpTransport `json:"transport"`
}

func HostMcpConfigFromServerConfig(cfg *mcp.McpServerConfig) HostMcpConfig {
	return HostMcpConfig{
		Name:      cfg.Name,
		Transport: HostMcpTransportFromSpec(cfg.Transport),
	}
}

// McpHostId identifies a coding agent host OAR can probe and configure.
type McpHostId string

const (
	McpHostAntigravity McpHostId = "antigravity"
	McpHostClaude      McpHostId = "claude"
	McpHostCodex       McpHostId = "codex"
	McpHostCursor      McpHostId = "cursor"
)

// AllMcpHostIds lists all supported MCP host identifiers in canonical order.
var AllMcpHostIds = []McpHostId{
	McpHostAntigravity,
	McpHostClaude,
	McpHostCodex,
	McpHostCursor,
}

type hostFormatKind uint8

const (
	hostFormatJSON hostFormatKind = iota + 1
	hostFormatTOML
)

type hostSpec struct {
	id              McpHostId
	slug            string
	aliases         []string
	label           string
	runtimeID       string
	userConfigRel   string
	projConfigRel   string
	homeMarkers     []string
	systemApp       string
	systemBinary    string
	format          hostFormatKind
	urlKey          string
	httpType        string
	hasRootDisabled bool
}

var mcpHostSpecs = []hostSpec{
	{
		id:            McpHostAntigravity,
		slug:          "antigravity",
		aliases:       []string{"agy", "acp:antigravity"},
		label:         "Antigravity",
		runtimeID:     "antigravity",
		userConfigRel: ".gemini/config/mcp_config.json",
		projConfigRel: ".gemini/settings.json",
		homeMarkers:   []string{".gemini/antigravity-cli", ".gemini/config/mcp_config.json"},
		format:        hostFormatJSON,
		urlKey:        "httpUrl",
	},
	{
		id:              McpHostClaude,
		slug:            "claude",
		aliases:         []string{"claude-code", "claudecode"},
		label:           "Claude Code",
		runtimeID:       "claude",
		userConfigRel:   ".claude.json",
		projConfigRel:   ".mcp.json",
		homeMarkers:     []string{".claude", ".claude.json"},
		format:          hostFormatJSON,
		urlKey:          "url",
		httpType:        "http",
		hasRootDisabled: true,
	},
	{
		id:            McpHostCodex,
		slug:          "codex",
		label:         "Codex",
		runtimeID:     "codex",
		userConfigRel: ".codex/config.toml",
		projConfigRel: ".codex/config.toml",
		homeMarkers:   []string{".codex"},
		format:        hostFormatTOML,
	},
	{
		id:            McpHostCursor,
		slug:          "cursor",
		label:         "Cursor",
		userConfigRel: ".cursor/mcp.json",
		projConfigRel: ".cursor/mcp.json",
		homeMarkers:   []string{".cursor", "Applications/Cursor.app"},
		systemApp:     "/Applications/Cursor.app",
		systemBinary:  "cursor",
		format:        hostFormatJSON,
		urlKey:        "url",
	},
}

func (h McpHostId) spec() *hostSpec {
	for i := range mcpHostSpecs {
		if mcpHostSpecs[i].id == h {
			return &mcpHostSpecs[i]
		}
	}
	return &mcpHostSpecs[0]
}

func (h McpHostId) String() string               { return h.spec().slug }
func (h McpHostId) Label() string                { return h.spec().label }
func (h McpHostId) RuntimeID() (string, bool)    { s := h.spec().runtimeID; return s, s != "" }
func (h McpHostId) ProjectConfigRelPath() string { return h.spec().projConfigRel }
func (h McpHostId) ProjectConfigPath(repoRoot string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(h.spec().projConfigRel))
}
func (h McpHostId) SupportsStdio() bool { return false }
func (h McpHostId) SupportsHTTP() bool  { return true }
func (h McpHostId) ConfigPath(homeDir string) string {
	return filepath.Join(homeDir, filepath.FromSlash(h.spec().userConfigRel))
}

// ParseMcpHostId parses a canonical host slug or known alias.
func ParseMcpHostId(raw string) (McpHostId, bool) {
	lower := strings.ToLower(strings.TrimSpace(raw))
	for i := range mcpHostSpecs {
		sp := &mcpHostSpecs[i]
		if sp.slug == lower || slices.Contains(sp.aliases, lower) {
			return sp.id, true
		}
	}
	return "", false
}

// McpInstallStateKind discriminates McpInstallState variants.
type McpInstallStateKind string

const (
	McpStateNotInstalled McpInstallStateKind = "notInstalled"
	McpStateInstalled    McpInstallStateKind = "installed"
	McpStateOutdated     McpInstallStateKind = "outdated"
	McpStateUnsupported  McpInstallStateKind = "unsupported"
)

// McpInstallState reports whether a desired MCP server entry is installed, drifted, or unsupported.
type McpInstallState struct {
	Kind      McpInstallStateKind `json:"kind"`
	Transport *HostMcpTransport   `json:"transport,omitempty"`
	Current   *HostMcpTransport   `json:"current,omitempty"`
	Reason    string              `json:"reason,omitempty"`
}

// McpHostReport summarizes probe state for one coding agent host.
type McpHostReport struct {
	ID            McpHostId       `json:"id"`
	Label         string          `json:"label"`
	Installed     bool            `json:"installed"`
	ConfigPath    *string         `json:"configPath"`
	State         McpInstallState `json:"state"`
	SupportsStdio bool            `json:"supportsStdio"`
	SupportsHTTP  bool            `json:"supportsHttp"`
}

// HostMcpServer is one MCP server entry read from a host's config file.
type HostMcpServer struct {
	Host       McpHostId        `json:"host"`
	Name       string           `json:"name"`
	Transport  HostMcpTransport `json:"transport"`
	Enabled    bool             `json:"enabled"`
	ConfigPath string           `json:"configPath"`
}

// McpInstallErrorKind categorizes MCP host installation failures.
type McpInstallErrorKind uint8

const (
	McpErrNoHomeDir McpInstallErrorKind = iota + 1
	McpErrUnsupportedTransport
	McpErrInvalidServerName
	McpErrServerNotFound
	McpErrInvalidConfig
	McpErrIo
)

// McpInstallError is returned by MCP host management functions.
type McpInstallError struct {
	Kind    McpInstallErrorKind
	Host    McpHostId
	Name    string
	Path    string
	Reason  string
	Message string
}

func (e *McpInstallError) Error() string {
	switch e.Kind {
	case McpErrNoHomeDir:
		return fmt.Sprintf("cannot determine home directory for MCP host `%s`", e.Host)
	case McpErrUnsupportedTransport:
		return fmt.Sprintf("MCP host `%s` does not support the requested transport: %s", e.Host, e.Reason)
	case McpErrInvalidServerName:
		return fmt.Sprintf("invalid MCP server name `%s`", e.Name)
	case McpErrServerNotFound:
		return fmt.Sprintf("MCP server `%s` not found in host `%s` config", e.Name, e.Host)
	case McpErrInvalidConfig:
		return fmt.Sprintf("invalid config file at `%s`: %s", e.Path, e.Message)
	case McpErrIo:
		return fmt.Sprintf("io error at `%s`: %s", e.Path, e.Message)
	default:
		return e.Message
	}
}

func currentHomeDir() (string, bool) {
	if h := os.Getenv("HOME"); h != "" {
		return h, true
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h, true
	}
	return "", false
}

func requireHomeDir(host McpHostId) (string, error) {
	if h, ok := currentHomeDir(); ok {
		return h, nil
	}
	return "", &McpInstallError{Kind: McpErrNoHomeDir, Host: host}
}

func validateMcpServerName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed != name {
		return "", &McpInstallError{Kind: McpErrInvalidServerName, Name: name}
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", &McpInstallError{Kind: McpErrInvalidServerName, Name: name}
		}
	}
	return trimmed, nil
}

func validateHostTransport(host McpHostId, t *HostMcpTransport) error {
	switch t.Type {
	case HostTransportStdio:
		if strings.TrimSpace(t.Command) == "" {
			return &McpInstallError{Kind: McpErrUnsupportedTransport, Host: host, Reason: "stdio command must not be empty"}
		}
	case HostTransportStreamableHTTP:
		if !host.SupportsHTTP() {
			return &McpInstallError{Kind: McpErrUnsupportedTransport, Host: host, Reason: "streamableHttp transport is not supported"}
		}
		if strings.TrimSpace(t.URL) == "" {
			return &McpInstallError{Kind: McpErrUnsupportedTransport, Host: host, Reason: "streamableHttp url must not be empty"}
		}
	}
	return nil
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func detectHostInstalled(host McpHostId, homeDir string, probeSystem bool) bool {
	sp := host.spec()
	for _, m := range sp.homeMarkers {
		if pathExists(filepath.Join(homeDir, filepath.FromSlash(m))) {
			return true
		}
	}
	if !probeSystem {
		return false
	}
	if sp.systemApp != "" && pathExists(sp.systemApp) {
		return true
	}
	if sp.systemBinary != "" {
		if _, ok := FindBinary(sp.systemBinary); ok {
			return true
		}
	}
	if sp.runtimeID != "" {
		if rtSpec, ok := LookupRuntimeSpec(sp.runtimeID); ok && rtSpec.HasBinary {
			if _, ok := FindBinary(rtSpec.Binary); ok {
				return true
			}
		}
	}
	return false
}

func headersMatchCI(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	normA := make(map[string]string, len(a))
	for k, v := range a {
		normA[strings.ToLower(k)] = v
	}
	for k, v := range b {
		if av, ok := normA[strings.ToLower(k)]; !ok || av != v {
			return false
		}
	}
	return true
}

func compareHostTransport(current HostMcpTransport, desired *HostMcpTransport) McpInstallState {
	cur := current
	switch {
	case current.Type == HostTransportStdio && desired.Type == HostTransportStdio:
		if current.Command != desired.Command {
			return McpInstallState{
				Kind:    McpStateOutdated,
				Current: &cur,
				Reason:  fmt.Sprintf("command differs: configured `%s`, expected `%s`", current.Command, desired.Command),
			}
		}
		if !slices.Equal(current.Args, desired.Args) {
			return McpInstallState{
				Kind:    McpStateOutdated,
				Current: &cur,
				Reason:  fmt.Sprintf("args differ: configured `%v`, expected `%v`", current.Args, desired.Args),
			}
		}
		if !mapsEqual(current.Env, desired.Env) {
			return McpInstallState{
				Kind:    McpStateOutdated,
				Current: &cur,
				Reason:  "environment variables differ from desired configuration",
			}
		}
		return McpInstallState{Kind: McpStateInstalled, Transport: &cur}
	case current.Type == HostTransportStreamableHTTP && desired.Type == HostTransportStreamableHTTP:
		if strings.TrimSpace(current.URL) != strings.TrimSpace(desired.URL) {
			return McpInstallState{
				Kind:    McpStateOutdated,
				Current: &cur,
				Reason:  fmt.Sprintf("url differs: configured `%s`, expected `%s`", current.URL, desired.URL),
			}
		}
		if !headersMatchCI(current.Headers, desired.Headers) {
			return McpInstallState{
				Kind:    McpStateOutdated,
				Current: &cur,
				Reason:  "HTTP headers differ from desired configuration",
			}
		}
		cur.Stateless = desired.Stateless
		return McpInstallState{Kind: McpStateInstalled, Transport: &cur}
	case current.Type == HostTransportStdio && desired.Type == HostTransportStreamableHTTP:
		return McpInstallState{
			Kind:    McpStateOutdated,
			Current: &cur,
			Reason:  "transport differs: legacy stdio entry must be upgraded to streamableHttp",
		}
	default:
		return McpInstallState{
			Kind:    McpStateOutdated,
			Current: &cur,
			Reason:  "transport differs: configured streamableHttp, expected stdio",
		}
	}
}

type mcpScopeKind uint8

const (
	scopeUser mcpScopeKind = iota + 1
	scopeProject
)

type mcpConfigStore struct {
	scope       mcpScopeKind
	home        string
	hasHome     bool
	repo        string
	hasRepo     bool
	probeSystem bool
}

func userMcpStore(home string, probeSystem bool) mcpConfigStore {
	return mcpConfigStore{scope: scopeUser, home: home, hasHome: true, probeSystem: probeSystem}
}

func projectMcpStore(home *string, repo *string, probeSystem bool) mcpConfigStore {
	s := mcpConfigStore{scope: scopeProject, probeSystem: probeSystem}
	if home != nil {
		s.home, s.hasHome = *home, true
	}
	if repo != nil {
		s.repo, s.hasRepo = *repo, true
	}
	return s
}

func (s mcpConfigStore) configPath(host McpHostId) (string, bool) {
	if s.scope == scopeUser {
		return host.ConfigPath(s.home), true
	}
	if s.hasRepo {
		return host.ProjectConfigPath(s.repo), true
	}
	return "", false
}

func buildMcpHostReport(host McpHostId, installed bool, configPath *string, state McpInstallState) McpHostReport {
	return McpHostReport{
		ID:            host,
		Label:         host.Label(),
		Installed:     installed,
		ConfigPath:    configPath,
		State:         state,
		SupportsStdio: host.SupportsStdio(),
		SupportsHTTP:  host.SupportsHTTP(),
	}
}

func (s mcpConfigStore) probeReport(host McpHostId, desired *HostMcpConfig) McpHostReport {
	installed := s.hasHome && detectHostInstalled(host, s.home, s.probeSystem)
	cfgPath, ok := s.configPath(host)
	if !ok {
		return buildMcpHostReport(host, installed, nil, McpInstallState{Kind: McpStateNotInstalled})
	}
	p := cfgPath
	name, err := validateMcpServerName(desired.Name)
	if err != nil {
		return buildMcpHostReport(host, installed, &p, McpInstallState{Kind: McpStateUnsupported, Reason: err.Error()})
	}
	cur, found, err := hostDocGet(host, cfgPath, name)
	if err != nil {
		return buildMcpHostReport(host, installed, &p, McpInstallState{Kind: McpStateUnsupported, Reason: err.Error()})
	}
	if !found {
		return buildMcpHostReport(host, installed, &p, McpInstallState{Kind: McpStateNotInstalled})
	}
	return buildMcpHostReport(host, installed, &p, compareHostTransport(cur, &desired.Transport))
}

func (s mcpConfigStore) listReports(desired *mcp.McpServerConfig) []McpHostReport {
	d := HostMcpConfigFromServerConfig(desired)
	out := make([]McpHostReport, 0, len(AllMcpHostIds))
	for _, h := range AllMcpHostIds {
		out = append(out, s.probeReport(h, &d))
	}
	return out
}

func (s mcpConfigStore) install(host McpHostId, cfg *mcp.McpServerConfig, gitExclude bool) (McpHostReport, error) {
	hostCfg := HostMcpConfigFromServerConfig(cfg)
	cfgPath, ok := s.configPath(host)
	if !ok {
		return McpHostReport{}, &McpInstallError{Kind: McpErrNoHomeDir, Host: host}
	}
	if _, err := upsertEntryAt(cfgPath, host, nil, &hostCfg, true); err != nil {
		return McpHostReport{}, err
	}
	if gitExclude && s.scope == scopeProject && s.hasRepo {
		if _, err := EnsureGitExclude(s.repo, host.ProjectConfigRelPath()); err != nil {
			return McpHostReport{}, err
		}
	}
	return s.probeReport(host, &hostCfg), nil
}

func (s mcpConfigStore) uninstall(host McpHostId, serverName string) (McpHostReport, error) {
	name, err := validateMcpServerName(serverName)
	if err != nil {
		return McpHostReport{}, err
	}
	cfgPath, ok := s.configPath(host)
	if !ok {
		return McpHostReport{}, &McpInstallError{Kind: McpErrNoHomeDir, Host: host}
	}
	if err := removeServerAt(cfgPath, host, name); err != nil {
		return McpHostReport{}, err
	}
	probeCfg := mcp.NewStreamableHTTPConfig(name, "http://127.0.0.1/mcp", true)
	probe := HostMcpConfigFromServerConfig(&probeCfg)
	return s.probeReport(host, &probe), nil
}

func (s mcpConfigStore) listServers(host McpHostId) ([]HostMcpServer, error) {
	cfgPath, ok := s.configPath(host)
	if !ok {
		return nil, &McpInstallError{Kind: McpErrNoHomeDir, Host: host}
	}
	return hostDocList(host, cfgPath)
}

func (s mcpConfigStore) upsert(host McpHostId, previousName *string, cfg *HostMcpConfig, enabled bool) (HostMcpServer, error) {
	cfgPath, ok := s.configPath(host)
	if !ok {
		return HostMcpServer{}, &McpInstallError{Kind: McpErrNoHomeDir, Host: host}
	}
	return upsertEntryAt(cfgPath, host, previousName, cfg, enabled)
}

func (s mcpConfigStore) setEnabled(host McpHostId, serverName string, enabled bool) (HostMcpServer, error) {
	name, err := validateMcpServerName(serverName)
	if err != nil {
		return HostMcpServer{}, err
	}
	cfgPath, ok := s.configPath(host)
	if !ok {
		return HostMcpServer{}, &McpInstallError{Kind: McpErrNoHomeDir, Host: host}
	}
	return hostDocSetEnabled(host, cfgPath, name, enabled)
}

func (s mcpConfigStore) remove(host McpHostId, serverName string) error {
	cfgPath, ok := s.configPath(host)
	if !ok {
		return &McpInstallError{Kind: McpErrNoHomeDir, Host: host}
	}
	return removeServerAt(cfgPath, host, serverName)
}

func upsertEntryAt(configPath string, host McpHostId, previousName *string, cfg *HostMcpConfig, enabled bool) (HostMcpServer, error) {
	name, err := validateMcpServerName(cfg.Name)
	if err != nil {
		return HostMcpServer{}, err
	}
	var prev *string
	if previousName != nil {
		p, err := validateMcpServerName(*previousName)
		if err != nil {
			return HostMcpServer{}, err
		}
		if p != name {
			prev = &p
		}
	}
	if err := validateHostTransport(host, &cfg.Transport); err != nil {
		return HostMcpServer{}, err
	}
	if err := hostDocUpsert(host, configPath, prev, name, &cfg.Transport, enabled); err != nil {
		return HostMcpServer{}, err
	}
	return HostMcpServer{
		Host:       host,
		Name:       name,
		Transport:  cfg.Transport,
		Enabled:    enabled,
		ConfigPath: configPath,
	}, nil
}

func removeServerAt(configPath string, host McpHostId, serverName string) error {
	name, err := validateMcpServerName(serverName)
	if err != nil {
		return err
	}
	return hostDocRemove(host, configPath, name)
}

// ---- Public User-Scope API --------------------------------------------------

func ListMcpHosts(desired *mcp.McpServerConfig) []McpHostReport {
	out := make([]McpHostReport, 0, len(AllMcpHostIds))
	for _, h := range AllMcpHostIds {
		out = append(out, McpStatus(h, desired))
	}
	return out
}

func McpStatus(host McpHostId, desired *mcp.McpServerConfig) McpHostReport {
	home, ok := currentHomeDir()
	if !ok {
		return buildMcpHostReport(host, false, nil, McpInstallState{
			Kind:   McpStateUnsupported,
			Reason: "HOME directory is not set",
		})
	}
	d := HostMcpConfigFromServerConfig(desired)
	return userMcpStore(home, true).probeReport(host, &d)
}

func ListMcpHostsIn(homeDir string, desired *mcp.McpServerConfig) []McpHostReport {
	return userMcpStore(homeDir, false).listReports(desired)
}

func McpStatusIn(homeDir string, host McpHostId, desired *mcp.McpServerConfig) McpHostReport {
	d := HostMcpConfigFromServerConfig(desired)
	return userMcpStore(homeDir, false).probeReport(host, &d)
}

func InstallMcpHost(host McpHostId, cfg *mcp.McpServerConfig) (McpHostReport, error) {
	home, err := requireHomeDir(host)
	if err != nil {
		return McpHostReport{}, err
	}
	return userMcpStore(home, true).install(host, cfg, false)
}

func InstallMcpHostIn(homeDir string, host McpHostId, cfg *mcp.McpServerConfig) (McpHostReport, error) {
	return userMcpStore(homeDir, false).install(host, cfg, false)
}

func UninstallMcpHost(host McpHostId, serverName string) (McpHostReport, error) {
	home, err := requireHomeDir(host)
	if err != nil {
		return McpHostReport{}, err
	}
	return userMcpStore(home, true).uninstall(host, serverName)
}

func UninstallMcpHostIn(homeDir string, host McpHostId, serverName string) (McpHostReport, error) {
	return userMcpStore(homeDir, false).uninstall(host, serverName)
}

func ListHostMcpServers(host McpHostId) ([]HostMcpServer, error) {
	home, err := requireHomeDir(host)
	if err != nil {
		return nil, err
	}
	return userMcpStore(home, false).listServers(host)
}

func HostMcpConfigPath(host McpHostId) (string, bool) {
	home, ok := currentHomeDir()
	if !ok {
		return "", false
	}
	return host.ConfigPath(home), true
}

func ListHostMcpServersIn(homeDir string, host McpHostId) ([]HostMcpServer, error) {
	return userMcpStore(homeDir, false).listServers(host)
}

func UpsertHostMcpServer(host McpHostId, previousName *string, cfg *mcp.McpServerConfig, enabled bool) (HostMcpServer, error) {
	hc := HostMcpConfigFromServerConfig(cfg)
	return UpsertHostMcpEntry(host, previousName, &hc, enabled)
}

func UpsertHostMcpServerIn(homeDir string, host McpHostId, previousName *string, cfg *mcp.McpServerConfig, enabled bool) (HostMcpServer, error) {
	hc := HostMcpConfigFromServerConfig(cfg)
	return userMcpStore(homeDir, false).upsert(host, previousName, &hc, enabled)
}

func UpsertHostMcpEntry(host McpHostId, previousName *string, cfg *HostMcpConfig, enabled bool) (HostMcpServer, error) {
	home, err := requireHomeDir(host)
	if err != nil {
		return HostMcpServer{}, err
	}
	return userMcpStore(home, false).upsert(host, previousName, cfg, enabled)
}

func UpsertHostMcpEntryIn(homeDir string, host McpHostId, previousName *string, cfg *HostMcpConfig, enabled bool) (HostMcpServer, error) {
	return userMcpStore(homeDir, false).upsert(host, previousName, cfg, enabled)
}

func SetHostMcpServerEnabled(host McpHostId, serverName string, enabled bool) (HostMcpServer, error) {
	home, err := requireHomeDir(host)
	if err != nil {
		return HostMcpServer{}, err
	}
	return userMcpStore(home, false).setEnabled(host, serverName, enabled)
}

func SetHostMcpServerEnabledIn(homeDir string, host McpHostId, serverName string, enabled bool) (HostMcpServer, error) {
	return userMcpStore(homeDir, false).setEnabled(host, serverName, enabled)
}

func RemoveHostMcpServer(host McpHostId, serverName string) error {
	home, err := requireHomeDir(host)
	if err != nil {
		return err
	}
	return userMcpStore(home, false).remove(host, serverName)
}

func RemoveHostMcpServerIn(homeDir string, host McpHostId, serverName string) error {
	return userMcpStore(homeDir, false).remove(host, serverName)
}

// RenderMcpSnippet renders a copyable configuration snippet in host's native format.
func RenderMcpSnippet(host McpHostId, cfg *mcp.McpServerConfig) string {
	hc := HostMcpConfigFromServerConfig(cfg)
	if host.spec().format == hostFormatTOML {
		return strings.TrimRight(formatCodexTomlSection(hc.Name, &hc.Transport, true), "\n")
	}
	entry := encodeJSONHostEntry(host, &hc.Transport, true)
	root := map[string]map[string]json.RawMessage{
		"mcpServers": {hc.Name: entry},
	}
	b, _ := json.MarshalIndent(root, "", "  ")
	return string(b)
}

// ---- Filesystem helpers -----------------------------------------------------

func readOptionalFile(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	return string(data), true, nil
}

func writePrivateAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	tmp, err := os.CreateTemp(dir, ".vv-mcp-*")
	if err != nil {
		return &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

// ---- Format-agnostic dispatch -----------------------------------------------

func hostDocList(host McpHostId, path string) ([]HostMcpServer, error) {
	raw, exists, err := readOptionalFile(path)
	if err != nil || !exists || strings.TrimSpace(raw) == "" {
		return []HostMcpServer{}, err
	}
	var servers []HostMcpServer
	if host.spec().format == hostFormatTOML {
		servers, err = codexTomlList(path, raw)
	} else {
		servers, err = jsonHostList(host, path, raw)
	}
	if err != nil {
		return nil, err
	}
	slices.SortFunc(servers, func(a, b HostMcpServer) int { return strings.Compare(a.Name, b.Name) })
	return servers, nil
}

func hostDocGet(host McpHostId, path, name string) (HostMcpTransport, bool, error) {
	raw, exists, err := readOptionalFile(path)
	if err != nil || !exists || strings.TrimSpace(raw) == "" {
		return HostMcpTransport{}, false, err
	}
	if host.spec().format == hostFormatTOML {
		return codexTomlGet(path, raw, name)
	}
	return jsonHostGet(host, path, raw, name)
}

func hostDocUpsert(host McpHostId, path string, prev *string, name string, transport *HostMcpTransport, enabled bool) error {
	raw, _, err := readOptionalFile(path)
	if err != nil {
		return err
	}
	var out []byte
	if host.spec().format == hostFormatTOML {
		out, err = codexTomlUpsert(path, raw, prev, name, transport, enabled)
	} else {
		out, err = jsonHostUpsert(host, path, raw, prev, name, transport, enabled)
	}
	if err != nil {
		return err
	}
	return writePrivateAtomic(path, out)
}

func hostDocSetEnabled(host McpHostId, path, name string, enabled bool) (HostMcpServer, error) {
	raw, exists, err := readOptionalFile(path)
	if err != nil {
		return HostMcpServer{}, err
	}
	if !exists || strings.TrimSpace(raw) == "" {
		return HostMcpServer{}, &McpInstallError{Kind: McpErrServerNotFound, Host: host, Name: name}
	}
	var srv HostMcpServer
	var out []byte
	if host.spec().format == hostFormatTOML {
		srv, out, err = codexTomlSetEnabled(path, raw, name, enabled)
	} else {
		srv, out, err = jsonHostSetEnabled(host, path, raw, name, enabled)
	}
	if err != nil {
		return HostMcpServer{}, err
	}
	if err := writePrivateAtomic(path, out); err != nil {
		return HostMcpServer{}, err
	}
	return srv, nil
}

func hostDocRemove(host McpHostId, path, name string) error {
	raw, exists, err := readOptionalFile(path)
	if err != nil || !exists || strings.TrimSpace(raw) == "" {
		return err
	}
	var out []byte
	var changed bool
	if host.spec().format == hostFormatTOML {
		out, changed, err = codexTomlRemove(path, raw, name)
	} else {
		out, changed, err = jsonHostRemove(host, path, raw, name)
	}
	if err != nil || !changed {
		return err
	}
	return writePrivateAtomic(path, out)
}

// ---- JSON host codec (Antigravity, Claude Code, Cursor) ---------------------

func parseJSONRoot(path, raw string) (map[string]json.RawMessage, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return map[string]json.RawMessage{}, nil
	}
	if trimmed[0] != '{' {
		if !json.Valid([]byte(trimmed)) {
			return nil, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "invalid JSON"}
		}
		return nil, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "root JSON value must be an object"}
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return nil, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: err.Error()}
	}
	return root, nil
}

func claudeDisabledSet(host McpHostId, root map[string]json.RawMessage) map[string]bool {
	if !host.spec().hasRootDisabled {
		return nil
	}
	raw, ok := root["disabledMcpServers"]
	if !ok || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var items []string
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	out := make(map[string]bool, len(items))
	for _, s := range items {
		out[s] = true
	}
	return out
}

func clearClaudeDisabled(host McpHostId, root map[string]json.RawMessage, name string) bool {
	if !host.spec().hasRootDisabled {
		return false
	}
	raw, ok := root["disabledMcpServers"]
	if !ok || len(bytes.TrimSpace(raw)) == 0 {
		return false
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return false
	}
	kept := make([]json.RawMessage, 0, len(items))
	removed := false
	for _, item := range items {
		var s string
		if json.Unmarshal(item, &s) == nil && s == name {
			removed = true
			continue
		}
		kept = append(kept, item)
	}
	if removed {
		root["disabledMcpServers"] = mustMarshalRaw(kept)
	}
	return removed
}

func decodeJSONServersMap(path string, root map[string]json.RawMessage) (map[string]json.RawMessage, bool, error) {
	raw, ok := root["mcpServers"]
	if !ok || len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, false, nil
	}
	var servers map[string]json.RawMessage
	if err := json.Unmarshal(raw, &servers); err != nil {
		return nil, false, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "`mcpServers` must be a JSON object"}
	}
	return servers, true, nil
}

func decodeJSONStringMap(path, field string, raw json.RawMessage) (map[string]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return map[string]string{}, nil
	}
	if trimmed[0] != '{' {
		return nil, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: fmt.Sprintf("`%s` must be a JSON object", field)}
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &rawMap); err != nil {
		return nil, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: fmt.Sprintf("`%s` must be a JSON object", field)}
	}
	out := make(map[string]string, len(rawMap))
	for k, v := range rawMap {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return nil, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: fmt.Sprintf("`%s.%s` must be a string", field, k)}
		}
		out[k] = s
	}
	return out, nil
}

func decodeJSONHostEntry(path string, raw json.RawMessage, rootDisabled bool) (HostMcpTransport, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return HostMcpTransport{}, false, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "MCP server entry must be a JSON object"}
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return HostMcpTransport{}, false, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "MCP server entry must be a JSON object"}
	}
	entryDisabled := false
	if dRaw, ok := obj["disabled"]; ok {
		if err := json.Unmarshal(dRaw, &entryDisabled); err != nil {
			return HostMcpTransport{}, false, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "`disabled` must be a JSON boolean"}
		}
	} else if eRaw, ok := obj["enabled"]; ok {
		var en bool
		if err := json.Unmarshal(eRaw, &en); err != nil {
			return HostMcpTransport{}, false, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "`enabled` must be a JSON boolean"}
		}
		entryDisabled = !en
	}
	enabled := !entryDisabled && !rootDisabled

	if cmdRaw, ok := obj["command"]; ok {
		var cmd string
		if json.Unmarshal(cmdRaw, &cmd) == nil {
			var args []string
			if aRaw, hasArgs := obj["args"]; hasArgs && len(bytes.TrimSpace(aRaw)) > 0 && !bytes.Equal(bytes.TrimSpace(aRaw), []byte("null")) {
				var rawArgs []json.RawMessage
				if err := json.Unmarshal(aRaw, &rawArgs); err != nil {
					return HostMcpTransport{}, false, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "`args` must be a JSON array"}
				}
				args = make([]string, len(rawArgs))
				for i, ra := range rawArgs {
					if err := json.Unmarshal(ra, &args[i]); err != nil {
						return HostMcpTransport{}, false, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "`args` entries must be strings"}
					}
				}
			}
			env, err := decodeJSONStringMap(path, "env", obj["env"])
			if err != nil {
				return HostMcpTransport{}, false, err
			}
			return HostMcpTransport{Type: HostTransportStdio, Command: cmd, Args: args, Env: env}, enabled, nil
		}
	}
	for _, key := range []string{"url", "serverUrl", "httpUrl"} {
		if uRaw, ok := obj[key]; ok {
			var u string
			if json.Unmarshal(uRaw, &u) == nil {
				hdrs, err := decodeJSONStringMap(path, "headers", obj["headers"])
				if err != nil {
					return HostMcpTransport{}, false, err
				}
				return HostMcpTransport{Type: HostTransportStreamableHTTP, URL: u, Headers: hdrs, Stateless: false}, enabled, nil
			}
		}
	}
	return HostMcpTransport{}, false, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "MCP server entry defines neither `command` nor `url`"}
}

func encodeJSONHostEntry(host McpHostId, t *HostMcpTransport, enabled bool) json.RawMessage {
	obj := map[string]json.RawMessage{}
	switch t.Type {
	case HostTransportStdio:
		obj["command"] = mustMarshalRaw(t.Command)
		args := t.Args
		if args == nil {
			args = []string{}
		}
		obj["args"] = mustMarshalRaw(args)
		if len(t.Env) > 0 {
			obj["env"] = mustMarshalRaw(t.Env)
		}
	case HostTransportStreamableHTTP:
		sp := host.spec()
		if sp.httpType != "" {
			obj["type"] = mustMarshalRaw(sp.httpType)
		}
		urlKey := sp.urlKey
		if urlKey == "" {
			urlKey = "url"
		}
		obj[urlKey] = mustMarshalRaw(t.URL)
		if len(t.Headers) > 0 {
			obj["headers"] = mustMarshalRaw(t.Headers)
		}
	}
	if !enabled {
		obj["disabled"] = json.RawMessage("true")
	}
	return mustMarshalRaw(obj)
}

func jsonHostList(host McpHostId, path, raw string) ([]HostMcpServer, error) {
	root, err := parseJSONRoot(path, raw)
	if err != nil {
		return nil, err
	}
	servers, ok, err := decodeJSONServersMap(path, root)
	if err != nil || !ok {
		return []HostMcpServer{}, err
	}
	disabled := claudeDisabledSet(host, root)
	out := make([]HostMcpServer, 0, len(servers))
	for name, entry := range servers {
		tr, en, err := decodeJSONHostEntry(path, entry, disabled[name])
		if err != nil {
			return nil, err
		}
		out = append(out, HostMcpServer{Host: host, Name: name, Transport: tr, Enabled: en, ConfigPath: path})
	}
	return out, nil
}

func jsonHostGet(host McpHostId, path, raw, name string) (HostMcpTransport, bool, error) {
	root, err := parseJSONRoot(path, raw)
	if err != nil {
		return HostMcpTransport{}, false, err
	}
	servers, ok, err := decodeJSONServersMap(path, root)
	if err != nil || !ok {
		return HostMcpTransport{}, false, err
	}
	entry, exists := servers[name]
	if !exists {
		return HostMcpTransport{}, false, nil
	}
	disabled := claudeDisabledSet(host, root)
	tr, _, err := decodeJSONHostEntry(path, entry, disabled[name])
	if err != nil {
		return HostMcpTransport{}, false, err
	}
	return tr, true, nil
}

func jsonHostUpsert(host McpHostId, path, raw string, prev *string, name string, transport *HostMcpTransport, enabled bool) ([]byte, error) {
	root, err := parseJSONRoot(path, raw)
	if err != nil {
		return nil, err
	}
	if prev != nil {
		clearClaudeDisabled(host, root, *prev)
	}
	if enabled {
		clearClaudeDisabled(host, root, name)
	}
	servers, ok, err := decodeJSONServersMap(path, root)
	if err != nil {
		return nil, err
	}
	if !ok {
		servers = map[string]json.RawMessage{}
	}
	if prev != nil {
		delete(servers, *prev)
	}
	servers[name] = encodeJSONHostEntry(host, transport, enabled)
	root["mcpServers"] = mustMarshalRaw(servers)
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	return append(encoded, '\n'), nil
}

func jsonHostSetEnabled(host McpHostId, path, raw, name string, enabled bool) (HostMcpServer, []byte, error) {
	root, err := parseJSONRoot(path, raw)
	if err != nil {
		return HostMcpServer{}, nil, err
	}
	if enabled {
		clearClaudeDisabled(host, root, name)
	}
	servers, ok, err := decodeJSONServersMap(path, root)
	if err != nil {
		return HostMcpServer{}, nil, err
	}
	if !ok {
		return HostMcpServer{}, nil, &McpInstallError{Kind: McpErrServerNotFound, Host: host, Name: name}
	}
	entryRaw, exists := servers[name]
	if !exists {
		return HostMcpServer{}, nil, &McpInstallError{Kind: McpErrServerNotFound, Host: host, Name: name}
	}
	var entryObj map[string]json.RawMessage
	if err := json.Unmarshal(entryRaw, &entryObj); err != nil {
		return HostMcpServer{}, nil, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: "MCP server entry must be a JSON object"}
	}
	delete(entryObj, "enabled")
	if enabled {
		delete(entryObj, "disabled")
	} else {
		entryObj["disabled"] = json.RawMessage("true")
	}
	newEntry := mustMarshalRaw(entryObj)
	tr, finalEnabled, err := decodeJSONHostEntry(path, newEntry, false)
	if err != nil {
		return HostMcpServer{}, nil, err
	}
	servers[name] = newEntry
	root["mcpServers"] = mustMarshalRaw(servers)
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return HostMcpServer{}, nil, &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	return HostMcpServer{
		Host:       host,
		Name:       name,
		Transport:  tr,
		Enabled:    finalEnabled,
		ConfigPath: path,
	}, append(encoded, '\n'), nil
}

func jsonHostRemove(host McpHostId, path, raw, name string) ([]byte, bool, error) {
	root, err := parseJSONRoot(path, raw)
	if err != nil {
		return nil, false, err
	}
	removedDisabled := clearClaudeDisabled(host, root, name)
	servers, ok, err := decodeJSONServersMap(path, root)
	if err != nil {
		return nil, false, err
	}
	removedServer := false
	if ok {
		if _, exists := servers[name]; exists {
			delete(servers, name)
			root["mcpServers"] = mustMarshalRaw(servers)
			removedServer = true
		}
	}
	if !removedServer && !removedDisabled {
		return nil, false, nil
	}
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, false, &McpInstallError{Kind: McpErrIo, Path: path, Message: err.Error()}
	}
	return append(encoded, '\n'), true, nil
}

// ---- Comment-preserving TOML codec for Codex (~/.codex/config.toml) --------

type codexTomlRoot struct {
	McpServers map[string]toml.Primitive `toml:"mcp_servers"`
}

type codexTomlServer struct {
	Command     *string           `toml:"command"`
	Args        []string          `toml:"args"`
	Env         map[string]string `toml:"env"`
	URL         *string           `toml:"url"`
	Headers     map[string]string `toml:"headers"`
	HTTPHeaders map[string]string `toml:"http_headers"`
	Enabled     *bool             `toml:"enabled"`
}

func parseCodexTomlServers(path, raw string) (map[string]codexTomlServer, error) {
	var parsed codexTomlRoot
	md, err := toml.Decode(raw, &parsed)
	if err != nil {
		return nil, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: err.Error()}
	}
	out := make(map[string]codexTomlServer, len(parsed.McpServers))
	for name, prim := range parsed.McpServers {
		var srv codexTomlServer
		if err := md.PrimitiveDecode(prim, &srv); err != nil {
			return nil, &McpInstallError{Kind: McpErrInvalidConfig, Path: path, Message: fmt.Sprintf("`mcp_servers.%s`: %v", name, err)}
		}
		out[name] = srv
	}
	return out, nil
}

func decodeCodexServer(path, name string, srv codexTomlServer) (HostMcpTransport, bool, error) {
	enabled := true
	if srv.Enabled != nil {
		enabled = *srv.Enabled
	}
	if srv.Command != nil {
		env := srv.Env
		if env == nil {
			env = map[string]string{}
		}
		return HostMcpTransport{
			Type:    HostTransportStdio,
			Command: *srv.Command,
			Args:    srv.Args,
			Env:     env,
		}, enabled, nil
	}
	if srv.URL != nil {
		hdrs := map[string]string{}
		for k, v := range srv.Headers {
			hdrs[k] = v
		}
		for k, v := range srv.HTTPHeaders {
			hdrs[k] = v
		}
		return HostMcpTransport{
			Type:      HostTransportStreamableHTTP,
			URL:       *srv.URL,
			Headers:   hdrs,
			Stateless: false,
		}, enabled, nil
	}
	return HostMcpTransport{}, false, &McpInstallError{
		Kind:    McpErrInvalidConfig,
		Path:    path,
		Message: fmt.Sprintf("TOML section `[mcp_servers.%s]` defines neither `command` nor `url`", name),
	}
}

func codexTomlList(path, raw string) ([]HostMcpServer, error) {
	servers, err := parseCodexTomlServers(path, raw)
	if err != nil {
		return nil, err
	}
	out := make([]HostMcpServer, 0, len(servers))
	for name, srv := range servers {
		tr, en, err := decodeCodexServer(path, name, srv)
		if err != nil {
			return nil, err
		}
		out = append(out, HostMcpServer{
			Host:       McpHostCodex,
			Name:       name,
			Transport:  tr,
			Enabled:    en,
			ConfigPath: path,
		})
	}
	return out, nil
}

func codexTomlGet(path, raw, name string) (HostMcpTransport, bool, error) {
	servers, err := parseCodexTomlServers(path, raw)
	if err != nil {
		return HostMcpTransport{}, false, err
	}
	srv, ok := servers[name]
	if !ok {
		return HostMcpTransport{}, false, nil
	}
	tr, _, err := decodeCodexServer(path, name, srv)
	if err != nil {
		return HostMcpTransport{}, false, err
	}
	return tr, true, nil
}

func formatTomlKey(key string) string {
	if key == "" {
		return `""`
	}
	bare := true
	for i := 0; i < len(key); i++ {
		c := key[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			bare = false
			break
		}
	}
	if bare {
		return key
	}
	return strconv.Quote(key)
}

func formatCodexTomlSection(name string, t *HostMcpTransport, enabled bool) string {
	var b strings.Builder
	key := formatTomlKey(name)
	fmt.Fprintf(&b, "[mcp_servers.%s]\n", key)
	writeMap := func(subName string, m map[string]string) {
		if len(m) == 0 {
			return
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		fmt.Fprintf(&b, "\n[mcp_servers.%s.%s]\n", key, subName)
		for _, k := range keys {
			fmt.Fprintf(&b, "%s = %s\n", formatTomlKey(k), strconv.Quote(m[k]))
		}
	}
	switch t.Type {
	case HostTransportStdio:
		fmt.Fprintf(&b, "command = %s\n", strconv.Quote(t.Command))
		quotedArgs := make([]string, len(t.Args))
		for i, a := range t.Args {
			quotedArgs[i] = strconv.Quote(a)
		}
		fmt.Fprintf(&b, "args = [%s]\n", strings.Join(quotedArgs, ", "))
		if !enabled {
			b.WriteString("enabled = false\n")
		}
		writeMap("env", t.Env)
	case HostTransportStreamableHTTP:
		fmt.Fprintf(&b, "url = %s\n", strconv.Quote(t.URL))
		if !enabled {
			b.WriteString("enabled = false\n")
		}
		writeMap("http_headers", t.Headers)
	}
	return b.String()
}

// parseTomlHeaderSegments parses a TOML table header line like `[mcp_servers."foo".env]` into path segments.
func parseTomlHeaderSegments(trimmed string) ([]string, bool) {
	if !strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "[[") {
		return nil, false
	}
	end := -1
	inQuote := byte(0)
	escaped := false
	for i := 1; i < len(trimmed); i++ {
		c := trimmed[i]
		if inQuote != 0 {
			if inQuote == '"' {
				if escaped {
					escaped = false
				} else if c == '\\' {
					escaped = true
				} else if c == '"' {
					inQuote = 0
				}
			} else if c == '\'' {
				inQuote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
		} else if c == ']' {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, false
	}
	rest := strings.TrimSpace(trimmed[end+1:])
	if rest != "" && !strings.HasPrefix(rest, "#") {
		return nil, false
	}
	inner := strings.TrimSpace(trimmed[1:end])
	if inner == "" {
		return nil, false
	}
	var segs []string
	var cur strings.Builder
	inQuote = 0
	escaped = false
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if inQuote != 0 {
			if inQuote == '"' {
				if escaped {
					cur.WriteByte(c)
					escaped = false
				} else if c == '\\' {
					escaped = true
				} else if c == '"' {
					inQuote = 0
				} else {
					cur.WriteByte(c)
				}
			} else if c == '\'' {
				inQuote = 0
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		switch c {
		case '"', '\'':
			inQuote = c
		case '.':
			segs = append(segs, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	segs = append(segs, strings.TrimSpace(cur.String()))
	return segs, true
}

// advanceTomlMultilineState scans a line outside comments to track """ and ”' multiline strings.
func advanceTomlMultilineState(line string, mlQuote byte) byte {
	for i := 0; i < len(line); i++ {
		if mlQuote == '"' {
			if line[i] == '\\' && i+1 < len(line) {
				i++
				continue
			}
			if strings.HasPrefix(line[i:], `"""`) {
				mlQuote = 0
				i += 2
			}
			continue
		}
		if mlQuote == '\'' {
			if strings.HasPrefix(line[i:], `'''`) {
				mlQuote = 0
				i += 2
			}
			continue
		}
		c := line[i]
		if c == '#' {
			break
		}
		if strings.HasPrefix(line[i:], `"""`) {
			mlQuote = '"'
			i += 2
			continue
		}
		if strings.HasPrefix(line[i:], `'''`) {
			mlQuote = '\''
			i += 2
			continue
		}
		if c == '"' {
			i++
			for i < len(line) {
				if line[i] == '\\' && i+1 < len(line) {
					i += 2
					continue
				}
				if line[i] == '"' {
					break
				}
				i++
			}
		} else if c == '\'' {
			i++
			for i < len(line) && line[i] != '\'' {
				i++
			}
		}
	}
	return mlQuote
}

// stripCodexTomlServer removes `[mcp_servers.<target>]` and any subtables while preserving comments and multiline strings.
func stripCodexTomlServer(raw string, targets ...string) (string, bool) {
	if raw == "" {
		return "", false
	}
	targetSet := make(map[string]bool, len(targets))
	for _, t := range targets {
		if t != "" {
			targetSet[t] = true
		}
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	// Preserve trailing newline flag
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var kept []string
	var mlQuote byte
	skipping := false
	removed := false

	for _, line := range lines {
		if mlQuote == 0 {
			trimmed := strings.TrimSpace(line)
			if segs, ok := parseTomlHeaderSegments(trimmed); ok {
				if len(segs) >= 2 && segs[0] == "mcp_servers" && targetSet[segs[1]] {
					skipping = true
					removed = true
					// Also trim one preceding blank line if we're removing a section after another.
					if len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
						kept = kept[:len(kept)-1]
					}
					continue
				}
				skipping = false
			}
		}
		mlQuote = advanceTomlMultilineState(line, mlQuote)
		if !skipping {
			kept = append(kept, line)
		}
	}
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	if len(kept) == 0 {
		return "", removed
	}
	return strings.Join(kept, "\n") + "\n", removed
}

func codexTomlUpsert(path, raw string, prev *string, name string, transport *HostMcpTransport, enabled bool) ([]byte, error) {
	if strings.TrimSpace(raw) != "" {
		if _, err := parseCodexTomlServers(path, raw); err != nil {
			return nil, err
		}
	}
	targets := []string{name}
	if prev != nil {
		targets = append(targets, *prev)
	}
	base, _ := stripCodexTomlServer(raw, targets...)
	section := formatCodexTomlSection(name, transport, enabled)
	var combined string
	if base == "" {
		combined = section
	} else {
		combined = strings.TrimRight(base, "\n") + "\n\n" + section
	}
	if _, err := parseCodexTomlServers(path, combined); err != nil {
		return nil, err
	}
	return []byte(combined), nil
}

func codexTomlSetEnabled(path, raw, name string, enabled bool) (HostMcpServer, []byte, error) {
	servers, err := parseCodexTomlServers(path, raw)
	if err != nil {
		return HostMcpServer{}, nil, err
	}
	srv, ok := servers[name]
	if !ok {
		return HostMcpServer{}, nil, &McpInstallError{Kind: McpErrServerNotFound, Host: McpHostCodex, Name: name}
	}
	tr, _, err := decodeCodexServer(path, name, srv)
	if err != nil {
		return HostMcpServer{}, nil, err
	}
	out, err := codexTomlUpsert(path, raw, nil, name, &tr, enabled)
	if err != nil {
		return HostMcpServer{}, nil, err
	}
	return HostMcpServer{
		Host:       McpHostCodex,
		Name:       name,
		Transport:  tr,
		Enabled:    enabled,
		ConfigPath: path,
	}, out, nil
}

func codexTomlRemove(path, raw, name string) ([]byte, bool, error) {
	if _, err := parseCodexTomlServers(path, raw); err != nil {
		return nil, false, err
	}
	cleaned, removed := stripCodexTomlServer(raw, name)
	if !removed {
		return nil, false, nil
	}
	return []byte(cleaned), true, nil
}
