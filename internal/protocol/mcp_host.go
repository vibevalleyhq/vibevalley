package protocol

type McpHostId string

const (
	McpHostIdAntigravity McpHostId = "antigravity"
	McpHostIdClaude      McpHostId = "claude"
	McpHostIdCodex       McpHostId = "codex"
	McpHostIdCursor      McpHostId = "cursor"
	McpHostIdPi          McpHostId = "pi"
)

var AllMcpHostIds = []McpHostId{
	McpHostIdAntigravity,
	McpHostIdClaude,
	McpHostIdCodex,
	McpHostIdCursor,
	McpHostIdPi,
}

func ParseMcpHostId(s string) (McpHostId, bool) {
	switch McpHostId(s) {
	case McpHostIdAntigravity, McpHostIdClaude, McpHostIdCodex, McpHostIdCursor, McpHostIdPi:
		return McpHostId(s), true
	default:
		return "", false
	}
}

func (h *McpHostId) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "McpHostId", ParseMcpHostId, h)
}
