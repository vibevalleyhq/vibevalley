# 设置和配置

**启动配置（`ServerConfig`）**在 `vibevalley-server` 开机时从参数与环境变量读取，运行期只读；**设置（`Setting`）**以 `0600` 权限存于 `$VIBEVALLEY_HOME/settings.json`，在 `/settings` 保存即生效。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 启动配置来源与默认值、发布通道端口与目录、`settings.json` 原子读写与校验、钥匙优先级与末四位提示、`SettingsStatus.readiness` | 环境自带配置（如 `pi` 的 `models.json`）、记忆（[记性](docs/subsystems/memory.md)）、供应商连接（[AI 服务](docs/subsystems/provider.md)）、档案与环境（[档案和农机](docs/subsystems/agent.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/{main.rs,app.rs,setting.rs}` | 组装 `ServerConfig`（只绑 `127.0.0.1`）；`Setting` 解码 `Stored`/`Secret`、`status`/`validate`/`save`、语音差异与就绪状态 |
| `crates/protocol/src/home.rs`、`apps/mac/src/{theme.rs,shell/settings.rs}`、`apps/mac/ui/features/setting/` | `ReleaseChannel`、通道默认端口与目录、`server.json`；宿主外观（`state.db` `app.settings`）、`VIBEVALLEY_NO_ANIMATION` 与两级设置页 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`setting.{get,validate,update}`）。

## 模型和不变量

- **启动配置（无 `vibevalley.yaml`，轮询间隔写代码内）**：`VIBEVALLEY_CHANNEL`（`release`/`final`/`stable`/`beta`/`alpha`/`dev`）；`VIBEVALLEY_HOME`（按通道）；`VIBEVALLEY_WORK_ROOT`（默认 `~/vibevalley-dev`，含 `repos/`/`worktrees/`）；`VIBEVALLEY_PORT`（`127.0.0.1`，`0` 随机，显式冲突拒启动）；`VIBEVALLEY_REMOTE_BIND`（默认 Tailscale IPv4 → `127.0.0.1`）；`VIBEVALLEY_REMOTE_ALLOW_ALL=1`（允许非回环）；`VIBEVALLEY_STORE`（宿主 `state.db`）；`VIBEVALLEY_AGENT_STARTERS`（内置角色模板 ID）；`VIBEVALLEY_TEST_RUNTIMES=1`（测试替身）；`--web <目录>`；`--ready-json`（打印 `{"url","pid"}`）。

### 发布通道默认端口与数据目录

`crates/protocol/src/home.rs` 按 ① `VIBEVALLEY_CHANNEL` → ② `*.app/Contents/MacOS/` 的 `Info.plist` `VibeValleyVersion`（回落 `CFBundleShortVersionString`：空/`0.0.0`→`dev`、`-alpha.`→`alpha`、`-beta.`→`beta`、其余→`release`）→ ③ 默认 `dev` 判定。显式 `VIBEVALLEY_PORT`/`HOME`/`STORE` 优先。

| 发布通道 | 默认端口 | 默认 `VIBEVALLEY_HOME` | macOS `Application Support` |
|---|---|---|---|
| `release` / `beta` / `alpha` / `dev` | `8787` / `8788` / `8789` / `8790` | `~/.vibevalley{,-beta,-alpha,-dev}` | `VibeValley{,-beta,-alpha,-dev}` |

未指定端口时 `vibevalley-mac` 遇 `AddrInUse` 告警并回落 `127.0.0.1:0`，将实际地址写入通道 `server.json`。

- **钥匙、落盘与就绪**：DeepSeek 钥匙优先 `settings.json`，空时回落 `ServerConfig`；内存封入 `Secret`（`Debug` 脱敏，仅发请求 `expose()`），`setting.get` 只返来源与末四位。写盘经临时文件原子改名（`0600`），坏文件改名 `settings.json.bad` 并空启动；`voice` 仅存差异；`status` 单源计算各功能就绪状态（连接问 `Providers::readiness`）及 `paths`（`repos`/`worktrees`）。
- **本地外观与两级设置页**：主题、`Settings.motion`（`off|on|system`，默认 `system`）、缩放与终端字体存 `state.db` `app.settings`，经 `host.*` 同步；`VIBEVALLEY_NO_ANIMATION=1` 仅当前进程强制 `off`，TSX 经 `apps/mac/ui/design/motion.ts` 消费并由 `ui-tokens.ts` 守护（见[客户端](docs/subsystems/app.md)）。设置页为左栏分组加条目，单条目分组隐藏标题，`SECTIONS` 与 `legacyRedirect` 在 [SettingsPage.tsx](apps/mac/ui/features/setting/SettingsPage.tsx) 单源维护。修改先 `setting.validate` 再以 `user` 权限 `setting.update` 整份原子写盘。

## 为什么这样

- **配置与设置分离 + 服务端单源就绪**：开机配置只读、运行期设置原子更新，明文不落日志，前端不必重复推导绑定规则。
- **验证**：`crates/server/tests/setting.rs`、`apps/mac/ui/design/motion.test.ts`、`apps/mac/ui/app/{interactions,scenarios,components}.test.tsx` 与 `vpx scripts/audit/ui-tokens.ts`。
