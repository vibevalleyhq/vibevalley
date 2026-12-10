package protocol

import (
	"encoding/json"
	"fmt"
)

type McpTransportKind string

const (
	McpTransportKindStreamableHttp McpTransportKind = "streamableHttp"
)

var AllMcpTransportKinds = []McpTransportKind{
	McpTransportKindStreamableHttp,
}

func ParseMcpTransportKind(s string) (McpTransportKind, bool) {
	return ParseWireEnum(s, AllMcpTransportKinds)
}

func (k *McpTransportKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "McpTransportKind", ParseMcpTransportKind, k)
}

// McpServerTransportKind is reported for third-party host inventories and legacy install detection.
type McpServerTransportKind string

const (
	McpServerTransportKindStdio          McpServerTransportKind = "stdio"
	McpServerTransportKindStreamableHttp McpServerTransportKind = "streamableHttp"
)

var AllMcpServerTransportKinds = []McpServerTransportKind{
	McpServerTransportKindStdio,
	McpServerTransportKindStreamableHttp,
}

func ParseMcpServerTransportKind(s string) (McpServerTransportKind, bool) {
	return ParseWireEnum(s, AllMcpServerTransportKinds)
}

func (k *McpServerTransportKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "McpServerTransportKind", ParseMcpServerTransportKind, k)
}

type McpInstallStatusKind string

const (
	McpInstallStatusKindNotInstalled McpInstallStatusKind = "notInstalled"
	McpInstallStatusKindInstalled    McpInstallStatusKind = "installed"
	McpInstallStatusKindOutdated     McpInstallStatusKind = "outdated"
	McpInstallStatusKindUnsupported  McpInstallStatusKind = "unsupported"
)

// McpInstallStatus is internally tagged by "kind": notInstalled | installed | outdated | unsupported.
type McpInstallStatus struct {
	Kind      McpInstallStatusKind    `json:"kind"`
	Transport *McpServerTransportKind `json:"transport,omitempty"`
	Current   *McpServerTransportKind `json:"current,omitempty"`
	Reason    string                  `json:"reason,omitempty"`
}

func McpInstallStatusNotInstalled() McpInstallStatus {
	return McpInstallStatus{Kind: McpInstallStatusKindNotInstalled}
}

func McpInstallStatusInstalled(transport McpServerTransportKind) McpInstallStatus {
	return McpInstallStatus{Kind: McpInstallStatusKindInstalled, Transport: &transport}
}

func McpInstallStatusOutdated(current McpServerTransportKind, reason string) McpInstallStatus {
	return McpInstallStatus{Kind: McpInstallStatusKindOutdated, Current: &current, Reason: reason}
}

func McpInstallStatusUnsupported(reason string) McpInstallStatus {
	return McpInstallStatus{Kind: McpInstallStatusKindUnsupported, Reason: reason}
}

func (s McpInstallStatus) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case McpInstallStatusKindNotInstalled:
		return json.Marshal(struct {
			Kind McpInstallStatusKind `json:"kind"`
		}{s.Kind})
	case McpInstallStatusKindInstalled:
		if s.Transport == nil {
			return nil, fmt.Errorf("McpInstallStatus(installed): missing transport")
		}
		return json.Marshal(struct {
			Kind      McpInstallStatusKind   `json:"kind"`
			Transport McpServerTransportKind `json:"transport"`
		}{s.Kind, *s.Transport})
	case McpInstallStatusKindOutdated:
		if s.Current == nil {
			return nil, fmt.Errorf("McpInstallStatus(outdated): missing current")
		}
		return json.Marshal(struct {
			Kind    McpInstallStatusKind   `json:"kind"`
			Current McpServerTransportKind `json:"current"`
			Reason  string                 `json:"reason"`
		}{s.Kind, *s.Current, s.Reason})
	case McpInstallStatusKindUnsupported:
		return json.Marshal(struct {
			Kind   McpInstallStatusKind `json:"kind"`
			Reason string               `json:"reason"`
		}{s.Kind, s.Reason})
	default:
		return nil, fmt.Errorf("McpInstallStatus: unknown kind %q", s.Kind)
	}
}

func (s *McpInstallStatus) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind McpInstallStatusKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case McpInstallStatusKindNotInstalled:
		*s = McpInstallStatus{Kind: tag.Kind}
		return nil
	case McpInstallStatusKindInstalled:
		var v struct {
			Transport *McpServerTransportKind `json:"transport"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		if v.Transport == nil {
			return fmt.Errorf("McpInstallStatus(installed): missing transport")
		}
		*s = McpInstallStatus{Kind: tag.Kind, Transport: v.Transport}
		return nil
	case McpInstallStatusKindOutdated:
		var v struct {
			Current *McpServerTransportKind `json:"current"`
			Reason  string                  `json:"reason"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		if v.Current == nil {
			return fmt.Errorf("McpInstallStatus(outdated): missing current")
		}
		*s = McpInstallStatus{Kind: tag.Kind, Current: v.Current, Reason: v.Reason}
		return nil
	case McpInstallStatusKindUnsupported:
		var v struct {
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = McpInstallStatus{Kind: tag.Kind, Reason: v.Reason}
		return nil
	default:
		return fmt.Errorf("McpInstallStatus: unknown kind %q", tag.Kind)
	}
}

type McpHostInfo struct {
	Id             McpHostId        `json:"id"`
	Label          string           `json:"label"`
	Installed      bool             `json:"installed"`
	ConfigPath     *string          `json:"configPath,omitempty"`
	ProjectRelPath *string          `json:"projectRelPath,omitempty"`
	Status         McpInstallStatus `json:"status"`
	SupportsHttp   bool             `json:"supportsHttp"`
	HttpSnippet    *string          `json:"httpSnippet,omitempty"`
}

type McpListInput struct {
	RepoPath *string `json:"repoPath,omitempty"`
}

type McpListResult struct {
	ServerName        string        `json:"serverName"`
	HttpUrl           *string       `json:"httpUrl,omitempty"`
	RepoPath          *string       `json:"repoPath,omitempty"`
	LegacyGlobalHosts *[]McpHostId  `json:"legacyGlobalHosts,omitempty"`
	Hosts             []McpHostInfo `json:"hosts"`
}

func (r McpListResult) MarshalJSON() ([]byte, error) {
	type alias McpListResult
	cp := alias(r)
	cp.Hosts = NonNilSlice(cp.Hosts)
	return json.Marshal(cp)
}

type McpInstallInput struct {
	Host       McpHostId `json:"host"`
	RepoPath   *string   `json:"repoPath,omitempty"`
	GitExclude *bool     `json:"gitExclude,omitempty"`
}

type McpUninstallInput struct {
	Host                McpHostId `json:"host"`
	RepoPath            *string   `json:"repoPath,omitempty"`
	CleanupLegacyGlobal *bool     `json:"cleanupLegacyGlobal,omitempty"`
}

type McpServerEntry struct {
	Host       McpHostId              `json:"host"`
	Name       string                 `json:"name"`
	Transport  McpServerTransportKind `json:"transport"`
	Command    *string                `json:"command,omitempty"`
	Args       []string               `json:"args"`
	Env        map[string]string      `json:"env"`
	Url        *string                `json:"url,omitempty"`
	Headers    map[string]string      `json:"headers"`
	Enabled    bool                   `json:"enabled"`
	ConfigPath string                 `json:"configPath"`
}

func (e McpServerEntry) MarshalJSON() ([]byte, error) {
	type alias McpServerEntry
	cp := alias(e)
	cp.Args = NonNilSlice(cp.Args)
	cp.Env = NonNilMap(cp.Env)
	cp.Headers = NonNilMap(cp.Headers)
	return json.Marshal(cp)
}

type McpServerListInput struct {
	Host McpHostId `json:"host"`
}

type McpServerListResult struct {
	Host       McpHostId        `json:"host"`
	ConfigPath *string          `json:"configPath,omitempty"`
	Servers    []McpServerEntry `json:"servers"`
}

func (r McpServerListResult) MarshalJSON() ([]byte, error) {
	type alias McpServerListResult
	cp := alias(r)
	cp.Servers = NonNilSlice(cp.Servers)
	return json.Marshal(cp)
}

type McpServerSaveInput struct {
	Host         McpHostId              `json:"host"`
	PreviousName *string                `json:"previousName,omitempty"`
	Name         string                 `json:"name"`
	Transport    McpServerTransportKind `json:"transport"`
	Command      *string                `json:"command,omitempty"`
	Args         []string               `json:"args"`
	Env          map[string]string      `json:"env"`
	Url          *string                `json:"url,omitempty"`
	Headers      map[string]string      `json:"headers"`
	Enabled      bool                   `json:"enabled"`
}

func (i McpServerSaveInput) MarshalJSON() ([]byte, error) {
	type alias McpServerSaveInput
	cp := alias(i)
	cp.Args = NonNilSlice(cp.Args)
	cp.Env = NonNilMap(cp.Env)
	cp.Headers = NonNilMap(cp.Headers)
	return json.Marshal(cp)
}

type McpServerToggleInput struct {
	Host    McpHostId `json:"host"`
	Name    string    `json:"name"`
	Enabled bool      `json:"enabled"`
}

type McpServerRemoveInput struct {
	Host McpHostId `json:"host"`
	Name string    `json:"name"`
}
