# 媒体与素材库

媒体任务管生图、单人语音（含 Flash 流式）、多人对白、音色设计、音色克隆、长音频转写与图片/视频理解；[素材库](#素材库)（`media_library_item`，页面 `/library`）集中展示生成结果、用户上传与执行会话取回的文件。用户在[AI 服务](docs/subsystems/provider.md)绑定连接与模型；任务先落库，完成自动记入媒体库。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 媒体任务去重、排队、生成与下载状态分离、重启恢复与核心状态投影 | 连接与密钥（[AI 服务](docs/subsystems/provider.md)、[设置](docs/subsystems/setting.md)） |
| 本机输入暂存、配额回收与下载公网/格式/字节校验 | 附件字节存储（[附件](docs/subsystems/attachment.md)） |
| 媒体库（`media_library_item`）：每附件至多一条，记首次来路与公网拉取 | 频道消息广播（[频道](docs/subsystems/channel.md)） |
| `/library` 页面：`ContentShell` 侧栏、笔记卡、按比例媒体网格、详情栏、拖拽上传与生成弹窗 | 图片编辑、局部重绘、视频生成；录音/头像/代码改动不入媒体库 |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/media/src/{job,audio,understanding,remote,vendor,png,validate,library}.rs` | 共用任务机（`media_job`）、音频 4 类、图文理解、远端文件清理、MOSS 调用（不跟随重定向）、PNG/容器校验与媒体库 |
| `crates/server/src/storage/media_input.rs`、`crates/server/src/context/http.rs` | 本机输入预留/暂存/回收；公网 HTTPS 校验与 HTTP 客户端 |
| `crates/server/src/gateway/http/media.rs`、`crates/server/src/agent/tool/content.rs`、`crates/server/src/fake/moss.rs` | 二进制上传（`PUT /api/v1/media/input/:id/content`）与 Range 播放/语音流；`media_*`/`library_item_*` 工具；离线 MOSS 替身 |
| `crates/protocol/src/contract/media.rs`、`apps/mac/ui/features/media/` | Rust 契约源；`/library` 页面（`Tiles.tsx`、`Inspector.tsx`、纯函数 `items.ts`/`libraryView.ts`） |

接口权限见 [capabilities.md](docs/reference/capabilities.md)（`media.*`、`library.*`）。生图与语音对 `user` 与 `orchestrator` 开放（主助手仅限承接用户输入的当轮，自主巡查不可生成），执行会话无生成权限。

## 模型和不变量

- **幂等去重**：请求 ID 为 1–80 位 `[A-Za-z0-9_-]`；同 ID、同参数、同来源返回原任务，否则拒绝。所有种类共居 `media_job`（按 `kind` 区分），同 ID 跨种类拒绝。
- **共用任务机与有界并发**：总在途上限 8（含理解授权）；执行槽按种类分（生图 1，其余各 8）；先落库（连接 ID、revision、完整模型 ID、参数，Key 只留内存快照）再外呼；状态流仅投影最近 100 条。
- **生成与下载分离**：签名 URL 仅存私有字段，不进公共投影，存成附件后清除；下载失败可单独重取，不重新生成。
- **未知不重做**：超时/断网/流中断或无远端任务 ID 的生成记 `unknown`；重启取消未发出的 `queued`，有远端 ID 恢复轮询（3 s 一次，最长 30 min），有 URL 恢复下载。取消仅改本机状态，不承诺厂商停计费，且不中断后续显式重试下载。
- **只记厂商实报用量**：缺省用量省略字段不填零；结果格式与 MIME 按实收文件为准。
- **来源服务端确认与回发**：来源从调用上下文取，不信模型自报。频道 `/imagegen` 经 `SayRequest.to` 交主助手（读 `imagegen` skill）触发；主助手在频道触发的生图完成后自动发回来源频道（`sendKey = media:<id>`），重试/重启只发一次。页面手动发布以 `(命名空间, 任务 ID, 频道)` SHA-256 作 `sendKey`。

## 本机输入

`media.input.create` 预留空间，用户经 `PUT /api/v1/media/input/:id/content`（`application/octet-stream`）流式写入（仅对用户开放）；`media.input.adopt` 复用已有附件；`previewDelete` 供 `--dry-run`。

- **上限与校验**：图片 30 MB、视频 200 MB；校验 PNG/JPEG/WebP/GIF/BMP/TIFF、MP4/M4V/MOV/AVI/WebM/MKV、WAV/MP3/M4A/FLAC/Ogg/WebM 容器签名（PCM WAV 另做 RIFF/chunk 结构校验）；限时 300 s，并发上限 8。
- **暂存与配额**：以 `0600` 写入 `attachments/.staging/media/`，校验完成后 `keep_staged` 原子转为附件（`hash` 即附件 ID）。全局预留上限 256 条、总计 2 GiB；未保留预留 24 h 回收（每分钟扫）。
- **事务保留与恢复**：任务登记与输入保留同 SeaORM 事务，提交失败自动回滚；被保留输入不可删且仅保留者可读（读前校验大小与哈希）。重启将未完成上传标失败并清孤立暂存。

## 单人语音、音频任务与理解

- **单人语音（`speech` 绑定）**：支持 Flash 同步/流式与 Pro 同步/异步，输出格式闭集（WAV/MP3/FLAC/AAC/Opus/PCM）。Flash SSE 限时 5 min、上限 128 MiB，完整帧存 WAV，中断保留部分结果；异步仅状态 GET 做有界退避，POST 不重试，`resume`/`download`/清理均核对原连接与凭据指纹。
- **对白、音色设计、克隆、转写（`MediaAudioJob`）**：对白与设计为异步任务（主助手当轮可发），≤ 30 s / 10 MB 的设计结果另存 `previewInput` 供克隆；克隆（≤ 10 MB / 30 s，同步）与转写（异步或 Pro SSE，每 200 ms 落盘，断流记 `unknown`）仅用户可发。结束后删厂商上传，失败可经 `media.audio.cleanup` 重试。
- **图片/视频理解**：`media.understanding.create`（1–5 图或 1 视频）依次 `uploading → generating → ready/incomplete`，结束后删远端上传。`media.understanding.authorize` 授频道主助手 15 分钟许可（停在 `authorized`，不上传），主助手当轮调 `media_understanding_start`（核对频道/连接/凭据）启动；到期/取消/重启自动释放。远端上传发出前先记在任务上，绝不重传，删除只用原凭据。

## 下载边界

仅接受 HTTPS、默认/443 端口、无认证信息 URL，不带厂商认证头，不跟随重定向。专用 socket lookup 校验全部 DNS IPv4 并直连，拒绝本机、私网、链路本地、云元数据、保留段与 `198.18.0.0/15`（fake-IP，无域名例外），不支持 IPv6。

- **图片**：须 `200` + `image/png`，60 s，≤ 25 MiB；校验签名、CRC、IHDR、解压长度（≤ 32 MiB）与行过滤，拒绝隔行 PNG。
- **音频**：300 s，≤ 512 MB；核对容器、帧与元数据，裸 PCM 不猜采样率。错误响应正文与签名 URL 不向用户暴露。

## 素材库

媒体库（`media_library_item`，主键为附件 SHA-256，含 `source_job_id` 与软删 `removed_at`）嵌套在 `ContentShell` `/library` 下。同一附件再次出现仅更新 `last_at`，保留首次封闭来源 `LibraryOrigin`：

- `generated`（媒体任务完成后自动记）、`uploaded`（聊天附件或本页上传）、`fetched`（执行会话/主助手给公网 HTTPS 网址 ≤ 25 MB/60 s 或工作区内文件路径）。
- `library.item.delete` 只删媒体库条目，不删附件字节。
- 在途任务读核心状态 `media` 排最前；`ContentSearchModal` 跨笔记与媒体检索；`Tiles` 按比例排满每行（`1:2`–`3:1`，行高 96–280px 存 `prefs.libraryTile`），绝对定位防重载；支持多选、方向键导航、空格 Lightbox、`Inspector` 详情栏与拖拽上传（带笔记后缀自动建 Note）。

## 和谁打交道

- `core`（`mediaChanged`/`messageChanged`）、`provider`（冻结连接与模型）、`attachment`（`attach`/`keep_staged`）、`channel`（主助手生图自动回发）。

## 为什么这样

- **单任务机承载全部种类**：去重、槽位、单向迁移、未知保护与独立下载只写一遍。
- **附件与来路分离**：同字节可多处复用，移出媒体库不破坏已发消息。
- **帮工传网址/路径而非 Base64**：避免 MCP 占满 token 与截断。

## 怎么验证

- `crates/server/tests/{media_jobs,media_kinds,media_inputs,library}.rs`、`apps/mac/ui/features/media/libraryView.test.ts`、`apps/mac/ui/app/scenarios.test.tsx`。
- 真实厂商与播放验收见 [媒体验收](.agents/skills/vv-acceptance/references/media.md)。
