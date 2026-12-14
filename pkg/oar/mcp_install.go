package oar

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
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
	maps.Copy(hdrs, spec.Headers)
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
		if _, ok := core.FindBinary(sp.systemBinary); ok {
			return true
		}
	}
	if sp.runtimeID != "" {
		if rtSpec, ok := core.LookupRuntimeSpec(sp.runtimeID); ok && rtSpec.HasBinary {
			if _, ok := core.FindBinary(rtSpec.Binary); ok {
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
