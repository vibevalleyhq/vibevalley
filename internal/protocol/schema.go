package protocol

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// SchemaFormat selects the machine-readable schema representation exported by ExportSchemaJSON.
type SchemaFormat string

const (
	SchemaFormatOpenAPI    SchemaFormat = "openapi"
	SchemaFormatJSONSchema SchemaFormat = "jsonschema"
	SchemaFormatMCP        SchemaFormat = "mcp"
)

// OpenAPIDocument is a typed OpenAPI 3.1.0 specification generated directly from Endpoints and Subscriptions.
type OpenAPIDocument struct {
	OpenAPI string                     `json:"openapi"`
	Info    OpenAPIInfo                `json:"info"`
	Paths   map[string]OpenAPIPathItem `json:"paths"`
}

type OpenAPIInfo struct {
	Title       string `json:"title"`
	Version     string `json:"version"`
	Description string `json:"description"`
}

type OpenAPIPathItem struct {
	Get  *OpenAPIOperation `json:"get,omitempty"`
	Post *OpenAPIOperation `json:"post,omitempty"`
}

type OpenAPIOperation struct {
	OperationID string                     `json:"operationId"`
	Summary     string                     `json:"summary"`
	Description string                     `json:"description,omitempty"`
	Tags        []string                   `json:"tags,omitempty"`
	XCallers    []string                   `json:"x-callers,omitempty"`
	XDryRun     string                     `json:"x-dry-run,omitempty"`
	XInputType  string                     `json:"x-input-type,omitempty"`
	XResultType string                     `json:"x-result-type,omitempty"`
	RequestBody *OpenAPIRequestBody        `json:"requestBody,omitempty"`
	Responses   map[string]OpenAPIResponse `json:"responses"`
}

type OpenAPIRequestBody struct {
	Required bool                        `json:"required"`
	Content  map[string]OpenAPIMediaType `json:"content"`
}

type OpenAPIResponse struct {
	Description string                      `json:"description"`
	Content     map[string]OpenAPIMediaType `json:"content,omitempty"`
}

type OpenAPIMediaType struct {
	Schema OpenAPISchemaRef `json:"schema"`
}

type OpenAPISchemaRef struct {
	Type        string `json:"type,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

// JSONSchemaCatalog is a typed JSON Schema 2020-12 catalog of all VibeValley RPC endpoints and subscriptions.
type JSONSchemaCatalog struct {
	Schema        string                       `json:"$schema"`
	Title         string                       `json:"title"`
	Version       string                       `json:"version"`
	EndpointCount int                          `json:"endpointCount"`
	Endpoints     []JSONSchemaEndpointEntry    `json:"endpoints"`
	Subscriptions []JSONSchemaSubscriptionItem `json:"subscriptions"`
}

type JSONSchemaEndpointEntry struct {
	Op         string   `json:"op"`
	Path       string   `json:"path"`
	Method     string   `json:"method"`
	Module     string   `json:"module"`
	Callers    []string `json:"callers"`
	About      []string `json:"about,omitempty"`
	DryRun     string   `json:"dryRun,omitempty"`
	InputType  string   `json:"inputType,omitempty"`
	ResultType string   `json:"resultType,omitempty"`
	Doc        string   `json:"doc,omitempty"`
}

type JSONSchemaSubscriptionItem struct {
	Name      string   `json:"name"`
	Path      string   `json:"path"`
	Module    string   `json:"module"`
	Callers   []string `json:"callers"`
	InputType string   `json:"inputType,omitempty"`
	EventType string   `json:"eventType,omitempty"`
	Doc       string   `json:"doc,omitempty"`
}

// MCPToolCatalog is a typed MCP tool catalog derived from Endpoints.
type MCPToolCatalog struct {
	Version string              `json:"version"`
	Count   int                 `json:"count"`
	Tools   []MCPToolDescriptor `json:"tools"`
}

type MCPToolDescriptor struct {
	Name        string             `json:"name"`
	Op          string             `json:"op"`
	Module      string             `json:"module"`
	Description string             `json:"description"`
	Callers     []string           `json:"callers"`
	ResultType  string             `json:"resultType,omitempty"`
	InputSchema MCPToolInputSchema `json:"inputSchema"`
}

type MCPToolInputSchema struct {
	Type        string `json:"type"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

func callerNames(callers []Caller) []string {
	out := make([]string, 0, len(callers))
	for _, c := range callers {
		out = append(out, string(c))
	}
	return out
}

func endpointHTTPPath(op string) string {
	return "/api/v1/" + strings.ReplaceAll(op, ".", "/")
}

// BuildOpenAPISchema constructs a machine-readable OpenAPI 3.1.0 document from Endpoints and Subscriptions.
func BuildOpenAPISchema() OpenAPIDocument {
	paths := make(map[string]OpenAPIPathItem, len(Endpoints)+len(Subscriptions)+3)

	paths["/api/v1/health"] = OpenAPIPathItem{
		Get: &OpenAPIOperation{
			OperationID: "server.health",
			Summary:     "Check server health",
			Tags:        []string{"core"},
			Responses: map[string]OpenAPIResponse{
				"200": {
					Description: "Health status envelope",
					Content: map[string]OpenAPIMediaType{
						"application/json": {Schema: OpenAPISchemaRef{Type: "object", Title: "Health"}},
					},
				},
			},
		},
	}
	paths["/api/v1/schema"] = OpenAPIPathItem{
		Get: &OpenAPIOperation{
			OperationID: "server.schema",
			Summary:     "Export machine-readable API schema (openapi, jsonschema, mcp)",
			Tags:        []string{"core"},
			Responses: map[string]OpenAPIResponse{
				"200": {
					Description: "Schema document",
					Content: map[string]OpenAPIMediaType{
						"application/json": {Schema: OpenAPISchemaRef{Type: "object", Title: "OpenAPIDocument"}},
					},
				},
			},
		},
	}
	paths["/api/v1/slice/{name}"] = OpenAPIPathItem{
		Get: &OpenAPIOperation{
			OperationID: "slice.read",
			Summary:     "Read or stream one of the 6 StateFeed slices (board, sessions, collab, inbox, ops, farm)",
			Tags:        []string{"core"},
			XCallers:    []string{string(CallerUser), string(CallerRemote)},
			Responses: map[string]OpenAPIResponse{
				"200": {Description: "JSON snapshot or text/event-stream SSE"},
			},
		},
	}

	for _, ep := range Endpoints {
		if ep.LocalOnly {
			continue
		}
		p := endpointHTTPPath(ep.Op)
		doc := strings.TrimSpace(ep.Doc)
		summary := doc
		if summary == "" {
			summary = ep.Op
		}
		op := &OpenAPIOperation{
			OperationID: ep.Op,
			Summary:     summary,
			Description: doc,
			Tags:        []string{ep.Module},
			XCallers:    callerNames(ep.Can),
			XDryRun:     ep.DryRun,
			XInputType:  ep.Input,
			XResultType: ep.Result,
			Responses: map[string]OpenAPIResponse{
				"200": {
					Description: "Protocol Envelope response",
					Content: map[string]OpenAPIMediaType{
						"application/json": {
							Schema: OpenAPISchemaRef{
								Type:  "object",
								Title: ep.Result,
							},
						},
					},
				},
			},
		}
		if ep.Input != "" {
			op.RequestBody = &OpenAPIRequestBody{
				Required: true,
				Content: map[string]OpenAPIMediaType{
					"application/json": {
						Schema: OpenAPISchemaRef{
							Type:  "object",
							Title: ep.Input,
						},
					},
				},
			}
		}
		paths[p] = OpenAPIPathItem{Post: op}
	}

	for _, sub := range Subscriptions {
		p := "/api/v1/subscribe/" + sub.Name
		doc := strings.TrimSpace(sub.Doc)
		summary := doc
		if summary == "" {
			summary = "Subscribe to " + sub.Name
		}
		paths[p] = OpenAPIPathItem{
			Get: &OpenAPIOperation{
				OperationID: "subscribe." + sub.Name,
				Summary:     summary,
				Description: doc,
				Tags:        []string{sub.Module},
				XCallers:    callerNames(sub.Can),
				XInputType:  sub.Payload,
				XResultType: sub.Event,
				Responses: map[string]OpenAPIResponse{
					"200": {Description: "Server-Sent Events (text/event-stream)"},
				},
			},
		}
	}

	return OpenAPIDocument{
		OpenAPI: "3.1.0",
		Info: OpenAPIInfo{
			Title:       "VibeValley Protocol API",
			Version:     "1.0.0",
			Description: "Machine-readable API schema generated from internal/protocol/endpoints.go.",
		},
		Paths: paths,
	}
}

// BuildJSONSchema constructs a JSON Schema 2020-12 catalog of all endpoints and subscriptions.
func BuildJSONSchema() JSONSchemaCatalog {
	eps := make([]JSONSchemaEndpointEntry, 0, len(Endpoints))
	for _, ep := range Endpoints {
		if ep.LocalOnly {
			continue
		}
		eps = append(eps, JSONSchemaEndpointEntry{
			Op:         ep.Op,
			Path:       endpointHTTPPath(ep.Op),
			Method:     "POST",
			Module:     ep.Module,
			Callers:    callerNames(ep.Can),
			About:      ep.About,
			DryRun:     ep.DryRun,
			InputType:  ep.Input,
			ResultType: ep.Result,
			Doc:        strings.TrimSpace(ep.Doc),
		})
	}
	subs := make([]JSONSchemaSubscriptionItem, 0, len(Subscriptions))
	for _, sub := range Subscriptions {
		subs = append(subs, JSONSchemaSubscriptionItem{
			Name:      sub.Name,
			Path:      "/api/v1/subscribe/" + sub.Name,
			Module:    sub.Module,
			Callers:   callerNames(sub.Can),
			InputType: sub.Payload,
			EventType: sub.Event,
			Doc:       strings.TrimSpace(sub.Doc),
		})
	}
	return JSONSchemaCatalog{
		Schema:        "https://json-schema.org/draft/2020-12/schema",
		Title:         "VibeValley Protocol Catalog",
		Version:       "1.0.0",
		EndpointCount: len(eps),
		Endpoints:     eps,
		Subscriptions: subs,
	}
}

// BuildMCPToolCatalog builds a machine-readable MCP tool catalog from Endpoints.
func BuildMCPToolCatalog() MCPToolCatalog {
	tools := make([]MCPToolDescriptor, 0, len(Endpoints))
	for _, ep := range Endpoints {
		if ep.LocalOnly {
			continue
		}
		desc := strings.TrimSpace(ep.Doc)
		if desc == "" {
			desc = fmt.Sprintf("Invoke %s (%s)", ep.Op, ep.Module)
		}
		tools = append(tools, MCPToolDescriptor{
			Name:        strings.ReplaceAll(ep.Op, ".", "_"),
			Op:          ep.Op,
			Module:      ep.Module,
			Description: desc,
			Callers:     callerNames(ep.Can),
			ResultType:  ep.Result,
			InputSchema: MCPToolInputSchema{
				Type:        "object",
				Title:       ep.Input,
				Description: desc,
			},
		})
	}
	return MCPToolCatalog{
		Version: "1.0.0",
		Count:   len(tools),
		Tools:   tools,
	}
}

// ExportSchemaJSON serializes the requested schema format (openapi, jsonschema, mcp) as indented JSON.
func ExportSchemaJSON(format string) ([]byte, error) {
	switch SchemaFormat(strings.ToLower(strings.TrimSpace(format))) {
	case "", SchemaFormatOpenAPI:
		return json.MarshalIndent(BuildOpenAPISchema(), "", "  ")
	case SchemaFormatJSONSchema:
		return json.MarshalIndent(BuildJSONSchema(), "", "  ")
	case SchemaFormatMCP:
		return json.MarshalIndent(BuildMCPToolCatalog(), "", "  ")
	default:
		return nil, fmt.Errorf("unsupported schema format %q (expected openapi, jsonschema, or mcp)", format)
	}
}

var capabilityModuleHeadings = map[string]string{
	"agent":      "角色与技能：Agent 配置、模板与技能",
	"runtime":    "引擎：机器上的编码 agent 与 MCP 宿主",
	"memory":     "角色的记忆",
	"repo":       "仓库：工作区下的 git 仓库与 GitHub 状态",
	"session":    "执行会话：运行中的 agent 工作会话",
	"issue":      "工单：看板任务、评论、评审与拆解",
	"channel":    "频道：团队协作频道、话题、消息与提醒",
	"note":       "笔记：块文档、多维表、白板与媒体批注",
	"library":    "媒体库：收藏、生成与导入的媒体资源",
	"media":      "媒体工作流：媒体任务与输入资源管理",
	"cron":       "定时任务：按计划触发的频道与工单任务",
	"connector":  "外部连接器：微信等外部消息网关接入",
	"voice":      "语音通话：实时语音交互与状态控制",
	"setting":    "系统设置：模型密钥、环境与偏好配置",
	"attachment": "附件：内容寻址文件上传与导入",
	"core":       "核心服务：健康检查与基础状态",
	"debug":      "调试诊断：快照、时间线、轨迹与诊断包",
	"remote":     "远程访问：受控远程监听、配对与设备凭证",
	"machine":    "执行节点：本机与已连接的远程执行机",
	"game":       "像素农场：积分商店与装饰兑换",
}

// RenderCapabilitiesMarkdown generates docs/reference/capabilities.md directly from Endpoints,
// Subscriptions, and the zh-Hans locale map with zero raw `cap.op.*` keys.
func RenderCapabilitiesMarkdown(zhLocale map[string]string) string {
	var b strings.Builder
	b.WriteString("# 能力表\n\n")
	b.WriteString("以 `internal/protocol/endpoints.go` 的 `Endpoints` 与 `Subscriptions`（每个接口的 `Can` 权限列表）为单一真源；接口分层见 [核心状态](../subsystems/core.md)。机器可读 Schema 可通过 `GET /api/v1/schema` 或 `vibevalley-cli schema --format openapi|jsonschema|mcp` 导出。\n\n")
	b.WriteString("| 谁 | 是谁 | 从哪个入口 |\n")
	b.WriteString("|---|---|---|\n")
	b.WriteString("| 用户 | 用户在运行 VibeValley 的这台电脑上 | MyGo 桌面端、`vibevalley-cli` |\n")
	b.WriteString("| 连进来的设备 | 经受控远程监听门（`internal/server/gateway/remote.go`）配对的远程设备 | 远程门 Bearer 认证，仅开放标记 `remote` 的接口与流（不放 `/mcp`） |\n")
	b.WriteString("| 主助手 | 主助手 | 进程内渐进两工具网关（`vv_list_tools` / `vv_call_tool`，`internal/server/mcp_gateway.go`、`internal/server/mcp.go`） |\n")
	b.WriteString("| 执行会话 | 运行中的执行会话 | 经带本机 Bearer 令牌的 `/mcp` 渐进两工具网关（`vv_list_tools` / `vv_call_tool`）调用 |\n\n")
	b.WriteString("`GET /api/v1/slice/{name}`（`name` 为 `board`、`sessions`、`collab`、`inbox`、`ops`、`farm` 六路切片）、`GET /api/v1/live` 与 `GET /api/v1/schema` 不在 POST RPC 表里：用户和连进来的设备都能读；`/slice/{name}` 带 `Accept: application/json` 或 `?once=1` 返回当前 JSON 快照，否则为支持 `Last-Event-ID` / `?after=<seq>` 续读的 SSE。\n\n")

	mark := func(callers []Caller, want Caller) string {
		if slices.Contains(callers, want) {
			return "✓"
		}
		return " "
	}

	resolveOpDoc := func(op, fallbackDoc string) string {
		key := "cap.op." + op
		if v := strings.TrimSpace(zhLocale[key]); v != "" && !strings.HasPrefix(v, "cap.op.") {
			return strings.ReplaceAll(v, "|", "\\|")
		}
		if d := strings.TrimSpace(fallbackDoc); d != "" {
			return strings.ReplaceAll(d, "|", "\\|")
		}
		return describeOpFallback(op)
	}

	// Group endpoints by module preserving declaration order.
	var moduleOrder []string
	byModule := make(map[string][]Endpoint)
	for _, ep := range Endpoints {
		if ep.LocalOnly {
			continue
		}
		if _, seen := byModule[ep.Module]; !seen {
			moduleOrder = append(moduleOrder, ep.Module)
		}
		byModule[ep.Module] = append(byModule[ep.Module], ep)
	}

	for _, mod := range moduleOrder {
		b.WriteString("## " + mod + "\n\n")
		if desc, ok := capabilityModuleHeadings[mod]; ok {
			b.WriteString(desc + "\n\n")
		}
		b.WriteString("| 操作 | 做什么 | 路径（POST） | 用户 | 连进来的设备 | 主助手 | 执行会话 |\n")
		b.WriteString("|---|---|---|---|---|---|---|\n")
		for _, ep := range byModule[mod] {
			fmt.Fprintf(&b, "| `%s` | %s | `%s` | %s | %s | %s | %s |\n",
				ep.Op,
				resolveOpDoc(ep.Op, ep.Doc),
				endpointHTTPPath(ep.Op),
				mark(ep.Can, CallerUser),
				mark(ep.Can, CallerRemote),
				mark(ep.Can, CallerOrchestrator),
				mark(ep.Can, CallerSession),
			)
		}
		b.WriteString("\n")
	}

	// Streaming subscriptions table (all 7 subscriptions).
	b.WriteString("## subscriptions\n\n")
	b.WriteString("实时流订阅（SSE `GET /api/v1/subscribe/{name}`）\n\n")
	b.WriteString("| 订阅 | 做什么 | 路径（GET） | 用户 | 连进来的设备 | 主助手 | 执行会话 |\n")
	b.WriteString("|---|---|---|---|---|---|---|\n")
	for _, sub := range Subscriptions {
		fmt.Fprintf(&b, "| `%s` | %s | `/api/v1/subscribe/%s` | %s | %s | %s | %s |\n",
			sub.Name,
			resolveOpDoc(sub.Name, sub.Doc),
			sub.Name,
			mark(sub.Can, CallerUser),
			mark(sub.Can, CallerRemote),
			mark(sub.Can, CallerOrchestrator),
			mark(sub.Can, CallerSession),
		)
	}

	return b.String()
}

func describeOpFallback(op string) string {
	parts := strings.Split(op, ".")
	if len(parts) == 0 {
		return op
	}
	action := parts[len(parts)-1]
	target := strings.Join(parts[:len(parts)-1], ".")
	switch action {
	case "list":
		return fmt.Sprintf("列出 %s 列表", target)
	case "get":
		return fmt.Sprintf("获取单个 %s 详情", target)
	case "create":
		return fmt.Sprintf("创建 %s", target)
	case "update":
		return fmt.Sprintf("更新 %s", target)
	case "delete", "remove":
		return fmt.Sprintf("删除 %s", target)
	case "save":
		return fmt.Sprintf("保存 %s 配置", target)
	case "toggle":
		return fmt.Sprintf("切换 %s 启用状态", target)
	case "install":
		return fmt.Sprintf("安装 %s", target)
	case "uninstall":
		return fmt.Sprintf("卸载 %s", target)
	case "status":
		return fmt.Sprintf("查询 %s 状态", target)
	case "enable":
		return fmt.Sprintf("启用 %s", target)
	case "disable":
		return fmt.Sprintf("停用 %s", target)
	case "clear":
		return fmt.Sprintf("清空 %s", target)
	case "export":
		return fmt.Sprintf("导出 %s", target)
	case "set":
		return fmt.Sprintf("设置 %s", target)
	case "revoke":
		return fmt.Sprintf("吊销 %s", target)
	case "rotate":
		return fmt.Sprintf("轮换 %s", target)
	case "sign":
		return fmt.Sprintf("签发 %s", target)
	case "follow", "watch":
		return fmt.Sprintf("实时订阅 %s 变更流", target)
	case "patch":
		return fmt.Sprintf("增量修补 %s 内容", target)
	case "buy":
		return fmt.Sprintf("购买 %s 商品", target)
	default:
		return fmt.Sprintf("执行 %s 操作", op)
	}
}
