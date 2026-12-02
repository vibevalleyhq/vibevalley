# 附件

统一存储层（`Storage` / `StorageBackend`，`crates/server/src/storage/`）按内容 SHA-256 存一次附件，并承载消息附件、媒体输入/结果、媒体库与笔记目录的对象读写。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `attachment` 表元数据、`StorageBackend` 对象读写与读穿缓存、`attachment.create` 校验与 `GET /api/v1/attachment/<id>` 沙箱流式读回 | 消息展示（[频道](docs/subsystems/channel.md)）、媒体生成下载（[媒体](docs/subsystems/media.md)）、素材列表（[素材库](docs/subsystems/media.md#素材库)）、笔记结构（[Note](docs/subsystems/note.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| [附件实体](crates/store-sql/src/db/entity/attachment.rs)、`crates/protocol/src/contract/attachment.rs`、`crates/server/src/gateway/http/{shared.rs,media.rs,mod.rs}` | `attachment` 表实体（同哈希留首次名与类型）、协议契约与 `serve_file_range`（`attachment.file` 鉴权 + `Range` 沙箱流式返回） |
| `crates/server/src/storage/`（[backend/mod.rs](crates/server/src/storage/backend/mod.rs)、[local.rs](crates/server/src/storage/backend/local.rs)、[s3.rs](crates/server/src/storage/backend/s3.rs)、[memory.rs](crates/server/src/storage/backend/memory.rs)、[config.rs](crates/server/src/storage/backend/config.rs)） | `Storage` 与可插拔 `StorageBackend`（`LocalFs`/`S3`/`Memory`）、`normalize_key`/`normalize_prefix` 与 `attachment.rs`（`attach`/`keep`/`keep_staged`/`of`/`file_async`/`materialize_local_async`） |

接口见 [capabilities.md](docs/reference/capabilities.md)（`attachment.*`）。

## 模型和不变量

- **内容寻址与原子发布**：id 为字节 SHA-256，同字节去重保留首次元数据；本地经临时文件 `rename` 落盘，只增不删（无自动回收）；`keep_staged` 遇同名先验哈希，损坏则覆盖。
- **可插拔后端与读穿缓存**：由 `VIBEVALLEY_STORAGE_URL`/`--storage-url` 解析 `file://`/`s3://`/`memory://`；S3 凭据仅经 `VIBEVALLEY_S3_{ACCESS_KEY_ID,SECRET_ACCESS_KEY}`（`Secret`）注入，不应拼入 URL。`normalize_key`/`normalize_prefix` 拦截路径穿越与控制字符；`S3Backend` 用现有 `reqwest` + `sha2` + `jiff` 实现 SigV4 与 `ListObjectsV2`；远端经 `materialize_local_async` 缓存至 `<home>/.cache/storage/attachments/<sha256>`。
- **上限与安全读回**：`attachment.create` 上限 25 MB（`attachmentMax`），媒体暂存 `attachments/.staging/media/` 上限 512 MB。`GET /api/v1/attachment/<id>` 允许本机 `Caller::User` 与已认证 `Caller::Remote`（Bearer/`?token=`），`serve_file_range` 统一返回 `Accept-Ranges: bytes`、`206`/`416`（0 字节带 Range 返 `416`）、`X-Content-Type-Options: nosniff`、`Content-Security-Policy: sandbox`、RFC 5987 `Content-Disposition` 与不可变长期缓存。

## 为什么这样

- **零额外 S3 SDK 依赖 + 统一 `serve_file_range`**：6 个对象原语与 SigV4 完整掌控 `Secret` 脱敏与读穿缓存，隔离后端差异并防遗漏沙箱头。
- **验证**：`crates/server/src/storage/` 单测、`crates/server/src/gateway/http/tests.rs` 与 `crates/server/tests/{media_inputs,channel,note,library}.rs`。
