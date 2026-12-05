# 附件

统一存储层（`Storage` / `StorageBackend`）按字节 SHA-256 内容寻址存一次附件，承接消息附件、媒体输入/结果、素材库与笔记目录的对象读写。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `attachment` 元数据、`StorageBackend`（`LocalFs`/`S3`/`Memory`）对象读写与读穿缓存、沙箱 `Range` 流式读回 | 消息展示（[频道](docs/subsystems/channel.md)）、媒体生成下载与素材库（[媒体与素材库](docs/subsystems/media.md)）、笔记结构（[Note](docs/subsystems/note.md)） |

## 在哪

`crates/server/src/storage/`（`Storage` 与后端实现）、`crates/store-sql/src/db/entity/attachment.rs`、`crates/server/src/gateway/http/`（`serve_file_range`）。接口见 [capabilities.md](docs/reference/capabilities.md)（`attachment.*`）。

## 模型和不变量

- **内容寻址与原子发布**：id 为 `<sha256>[.<ext>]`（存储键 `attachments/<id>`，`<ext>` 按文件头魔数 → 声明 MIME → 文件名后缀确定性归一），同字节同扩展去重保留首次元数据；本地经临时文件 `rename` 落盘，只增不删；`keep_staged` 遇同名先验哈希，损坏则覆盖。
- **可插拔后端与安全边界**：`VIBEVALLEY_STORAGE_URL` 解析 `file://`/`s3://`/`memory://`，S3 凭据仅经环境变量 `Secret` 注入不拼 URL；`normalize_key` 拦截路径穿越；远端读穿缓存至 `<home>/.cache/storage/attachments/<id>`。
- **上限与沙箱读回**：`attachment.create` 限 25 MB，媒体暂存限 512 MB；`GET /api/v1/attachment/<id>` 统一带 `Accept-Ranges: bytes`、`nosniff`、`Content-Security-Policy: sandbox` 与不可变缓存。

## 为什么这样

- **零额外 S3 SDK 依赖 + 统一 `serve_file_range`**：6 个对象原语与轻量 SigV4 完整掌控 `Secret` 脱敏与沙箱响应头。

## 怎么验证

- `cargo test -p vibevalley-server storage`、`cargo test -p vibevalley-server --test media_inputs --test channel --test note`。
