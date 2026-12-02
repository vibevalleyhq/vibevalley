# AI 服务

用户在「设置 → AI 服务」保存供应商连接（当前仅 MOSS），为八类用途（生图、媒体理解、单人语音、多人对白、音色设计、长音频转写、Live、Vision）绑定连接与模型；除 `vision` 外均已由[媒体与素材库](docs/subsystems/media.md)与[语音](docs/subsystems/voice.md)调用。DeepSeek 钥匙存于设置，不属连接。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 连接管理、钥匙更新、默认用途绑定、版本冲突、脱敏状态、MOSS 目录/音色查询与白名单校验 | `settings.json` 读写锁（[设置](docs/subsystems/setting.md)）、媒体任务（[媒体](docs/subsystems/media.md)）、编码环境凭据（[档案和农机](docs/subsystems/agent.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/provider.rs`、`crates/media/src/vendor.rs`、`crates/protocol/src/contract/provider.rs`、`apps/mac/ui/features/provider/` | `Provider`（`status`/`update`/`models`/`voices`）、闭集 `Use`、`Providers::account`；MOSS HTTP 进门解码；Rust 契约与 `/settings/models` 表单 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`provider.*`）。

## 模型和不变量

- **单源配置与整组版本校验**：`settings.json` 的 `providers` 存 `revision`、最多 32 条 `connections`（钥匙封入 `Secret`，打印仅末四位）及八类用途绑定。修改应带当前 `revision`，不一致拒写；写盘失败不改内存。
- **三态钥匙、有效引用与闭集模型**：省略 `key` 保留、非空替换、`null` 清除；用途仅可绑定存在、启用且有钥匙的连接，删停或清钥匙应同次改绑，服务端不自动切换。各用途仅接受 `Use::models` 内稳定 ID 与官方快照；媒体任务启动时冻结账号快照；查询校验 `revision` 且不落盘；保存不自动探测或调付费接口。

## 为什么这样

- **选择与存储分离、整组带版本**：配置随 `settings.json` 原子落盘，带版本整组提交允许单次保存先解绑再删连接。
- **验证**：`crates/server/tests/{provider,setting}.rs`。
