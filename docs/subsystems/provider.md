# AI 服务

用户在 `/settings/models` 管理供应商连接（当前为 MOSS），为八类媒体/语音用途绑定连接与模型；DeepSeek 钥匙直接存于设置，不属连接。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 供应商连接 CRUD、密钥脱敏、用途绑定、整组乐观锁 `revision` 与 MOSS 目录/音色白名单查询 | `settings.json` 读写锁（[设置](docs/subsystems/setting.md)）、媒体任务执行（[媒体与素材库](docs/subsystems/media.md)）、编码环境凭据（[档案和农机](docs/subsystems/agent.md)） |

## 在哪

`crates/server/src/provider.rs`、`crates/media/src/vendor.rs`、`crates/protocol/src/contract/provider.rs`、`apps/mac/ui/features/provider/`。接口见 [capabilities.md](docs/reference/capabilities.md)（`provider.*`）。

## 模型和不变量

- **整组乐观锁**：`settings.json` 的 `providers` 存 `revision`、最多 32 条连接（密钥封入 `Secret`）与用途绑定；修改须带当前 `revision`，冲突拒写且写盘失败不改内存。
- **三态密钥与有效引用**：省略 `key` 保留、非空替换、`null` 清除；用途仅可绑定存在、启用且有密钥的连接，删停或清密钥须同次改绑（服务端不自动切换）；任务启动时冻结账号快照，保存不自动调付费探测。

## 为什么这样

- **整组带版本原子落盘**：允许单次保存先解绑再删连接，同时避免并发覆写。

## 怎么验证

- `cargo test -p vibevalley-server --test provider --test setting`。
