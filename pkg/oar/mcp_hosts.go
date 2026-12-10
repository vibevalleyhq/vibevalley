package oar

// McpHostId identifies a coding agent host OAR can probe and configure.
type McpHostId string

const (
	McpHostAntigravity McpHostId = "antigravity"
	McpHostClaude      McpHostId = "claude"
	McpHostCodex       McpHostId = "codex"
	McpHostCursor      McpHostId = "cursor"
	McpHostPi          McpHostId = "pi"
)

// AllMcpHostIds lists all supported MCP host identifiers in canonical order.
var AllMcpHostIds = []McpHostId{
	McpHostAntigravity,
	McpHostClaude,
	McpHostCodex,
	McpHostCursor,
	McpHostPi,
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
	useEnabledField bool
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
	{
		id:              McpHostPi,
		slug:            "pi",
		aliases:         []string{"pi-agent", "pi-coding-agent"},
		label:           "Pi",
		runtimeID:       "pi",
		userConfigRel:   ".pi/agent/mcp.json",
		projConfigRel:   ".pi/mcp.json",
		homeMarkers:     []string{".pi", ".pi/agent"},
		systemBinary:    "pi",
		format:          hostFormatJSON,
		urlKey:          "url",
		useEnabledField: true,
	},
}
