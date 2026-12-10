package oar

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

