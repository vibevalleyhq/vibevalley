package oar

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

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
		if host.spec().useEnabledField {
			obj["enabled"] = json.RawMessage("false")
		} else {
			obj["disabled"] = json.RawMessage("true")
		}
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
	delete(entryObj, "disabled")
	if !enabled {
		if host.spec().useEnabledField {
			entryObj["enabled"] = json.RawMessage("false")
		} else {
			entryObj["disabled"] = json.RawMessage("true")
		}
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
		maps.Copy(hdrs, srv.Headers)
		maps.Copy(hdrs, srv.HTTPHeaders)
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
