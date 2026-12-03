# 设置和配置

**启动配置（`ServerConfig`）**在 `vibevalley-server` 开机时从参数与环境变量读取，运行期只读；**设置（`Setting`）**以 `0600` 权限存于 `$VIBEVALLEY_HOME/settings.json`，在 `/settings` 保存即生效。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 启动参数/环境变量、发布通道端口与目录、`settings.json` 原子读写、密钥脱敏与就绪态计算 | 供应商连接管理（[AI 服务](docs/subsystems/provider.md)）、档案与环境（[档案和农机](docs/subsystems/agent.md)）、记忆（[记性](docs/subsystems/memory.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/{main.rs,app.rs,setting.rs}` | 组装 `ServerConfig`（默认仅绑 `127.0.0.1`）；`Setting` 校验、脱敏与就绪态计算 |
| `crates/protocol/src/home.rs`、`apps/mac/ui/features/setting/` | `ReleaseChannel`、通道目录/端口约定与两级设置页 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`setting.{get,validate,update}`）。

## 模型和不变量

- **无 `vibevalley.yaml`**：启动参数与环境变量控制通道（`VIBEVALLEY_CHANNEL`）、家目录（`VIBEVALLEY_HOME`）、工作根（`VIBEVALLEY_WORK_ROOT`）、端口（`VIBEVALLEY_PORT`）、远程绑定与宿主库（`VIBEVALLEY_STORE`）。
- **密钥与原子落盘**：密钥内存封入 `Secret`（仅发请求 `expose()`），`setting.get` 只返来源与末四位；写盘经临时文件原子改名（`0600`），坏文件改名 `settings.json.bad` 并空启动；修改须先 `setting.validate` 再以 `user` 权限整份写入。
- **本地外观独立存外壳库**：主题、`Settings.motion`、缩放与字体存 `state.db`，`VIBEVALLEY_NO_ANIMATION=1` 仅当前进程强制关闭动效。

### 发布通道默认端口与数据目录

`crates/protocol/src/home.rs` 按 `VIBEVALLEY_CHANNEL` → `Info.plist` 版本号 → 默认 `dev` 判定通道（显式 `VIBEVALLEY_PORT`/`HOME`/`STORE` 优先）：

| 发布通道 | 默认端口 | 默认 `VIBEVALLEY_HOME` | macOS `Application Support` |
|---|---|---|---|
| `release` / `beta` / `alpha` / `dev` | `8787` / `8788` / `8789` / `8790` | `~/.vibevalley{,-beta,-alpha,-dev}` | `VibeValley{,-beta,-alpha,-dev}` |

未显式指定端口时 `vibevalley-mac` 遇端口占用回落 `127.0.0.1:0` 并写实际地址至 `server.json`。

## 为什么这样

- **开机配置与运行设置分离 + 服务端单源就绪**：只读配置防漂移，明文密钥不落日志，前端不重复推导就绪规则。

## 怎么验证

- `cargo test -p vibevalley-server --test setting`、`just check --only mac`。
