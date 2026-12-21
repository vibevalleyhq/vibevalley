package oar

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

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
