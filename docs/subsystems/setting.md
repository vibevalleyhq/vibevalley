# 设置和配置

**启动配置（`Config`）**在 `cmd/vibevalley-server` 开机时从参数与环境变量读取，运行期只读；**设置（`Setting`）**以 `0600` 权限存于 `$VIBEVALLEY_HOME/settings.json`，在 `/settings` 保存即生效。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 启动参数/环境变量、发布通道端口与目录、`settings.json` 原子读写、密钥脱敏与就绪态计算 | 供应商连接管理（[AI 服务](provider.md)）、档案与环境（[档案和农机](agent.md)）、记忆（[记性](memory.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/{config,app}.go`、`internal/server/domains/setting.go` | 组装服务端配置（默认仅绑 `127.0.0.1`）；`Setting` 校验、脱敏与就绪态计算 |
| `internal/env/`、`gui/pages/settings/` | 发布通道目录/端口约定与桌面端两级设置页 |

接口见 [capabilities.md](../reference/capabilities.md)（`setting.{get,validate,update}`）。

## 模型和不变量

- **无 `vibevalley.yaml`**：启动参数与环境变量控制通道（`VIBEVALLEY_CHANNEL`）、家目录（`VIBEVALLEY_HOME`）、工作根（`VIBEVALLEY_WORK_ROOT`）、端口（`VIBEVALLEY_PORT`）、远程绑定与宿主库（`VIBEVALLEY_STORE`）。
- **密钥与原子落盘**：密钥内存封入 `Secret`，`setting.get` 只返来源与末四位；写盘经临时文件原子改名（`0600`），坏文件改名 `settings.json.bad` 并空启动；修改须先 `setting.validate` 再以 `user` 权限整份写入。
- **本地外观独立存外壳库**：主题、动效偏好、缩放与字体存于桌面端本地存储，`VIBEVALLEY_NO_ANIMATION=1` 仅当前进程强制关闭动效。
- **5 心智域两级设置树与即时生效**：`gui/pages/settings/` 收敛为 5 组 12 节两级缩进导航（工作台：`general` 通用与账号、`appearance` 界面外观、`island` 灵动岛；AI 与模型：`providers` 模型供应商与内置纸感徽标手风琴、`models` 默认模型与渐进展开场景覆盖、`voice` 语音交互；Agent 能力：`skills` 技能库、`mcp` MCP 服务、`memory` 记忆库；外部集成：`github` 代码托管、`connectors` 消息渠道与远程配对；系统维护：`updates` 系统信息与热更新），开关/绑定即时生效，表单脏态就地内联保存条，支持全文模糊检索。

### 发布通道默认端口与数据目录

`internal/env/` 按 `VIBEVALLEY_CHANNEL` → 应用版本 → 默认 `dev` 判定通道（显式 `VIBEVALLEY_PORT`/`HOME`/`STORE` 优先）：

| 发布通道 | 默认端口 | 默认 `VIBEVALLEY_HOME` | macOS `Application Support` |
|---|---|---|---|
| `release` / `beta` / `alpha` / `dev` | `8787` / `8788` / `8789` / `8790` | `~/.vibevalley{,-beta,-alpha,-dev}` | `VibeValley{,-beta,-alpha,-dev}` |

未显式指定端口时桌面端遇端口占用回落 `127.0.0.1:0` 并写实际地址至 `server.json`。

## 为什么这样

- **开机配置与运行设置分离 + 服务端单源就绪**：只读配置防漂移，明文密钥不落日志，客户端不重复推导就绪规则。

## 怎么验证

- `go test ./internal/env/... ./internal/server/domains/... ./gui/pages/settings/...`
