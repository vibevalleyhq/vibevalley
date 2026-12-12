# 媒体、动效与实时语音

媒体子系统收敛附件存储、生图与音频任务机、媒体库、`pkg/motion` 视频引擎与 MOSS Live 实时语音。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `<sha256>[.<ext>]` 附件、`LocalFs`/`S3`/`Memory` 后端与沙箱 `Range` 读回 | 供应商密钥、6 路切片与过期清理（[core.md](core.md)） |
| 媒体任务机（幂等、并发上限、重启恢复）与 `/library` 媒体库 | 主助手多轮编排与审批门禁（[session.md](session.md)） |
| `pkg/motion` TSX 动效、3D 合成与 VideoToolbox MP4/MOV 导出 | `/mcp` 网关与插件宿主（[plugin.md](plugin.md)） |
| MOSS Live 语音、`pkg/voiceio` 零 CGo 采集播放、快工具与主助手委托桥 | 白板 `NotePresence`（[note.md](note.md)）、频道广播（[channel.md](channel.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/storage/`、`internal/store/{storage,media}.go` | CAS 后端（本地原子文件、SigV4 S3、内存）与附件/任务/媒体库落盘 |
| `internal/server/svc/media/`、`internal/media/` | 线上 RPC 任务记录/取消/媒体库服务（当前仅入队落库并刷 `OpsSlice`）与独立任务状态机（`OpenWithHost` 准入、SSRF/魔数护栏与恢复，待定界接线） |
| `pkg/motion/`（`pkg/motion/world3d/`） | `vv:motion` + `vv:motion/kit`、`moejs` TSX 编译、时间轴、Metal PBR 3D 与硬件编码 |
| `internal/media/moss/`、`internal/media/voice/`、`internal/server/svc/voice/`、`pkg/voiceio/` | MOSS Live 协议栈（`purego` Opus、委托桥）、通话/听写状态机、快工具与音频流 |
| `gui/pages/{media,video}/`、`gui/shell/desktop/` | `/library` 媒体库、动效预览页与跨页不断线语音宿主 |

## 多模态与存储主线

```mermaid
flowchart LR
  Job["svc/media Job (cap 8, DB first)"] -->|"HTTPS/443 SSRF + Container Guard"| CAS["SHA-256 CAS Storage + media_library_item"]
  TSX["project.tsx (vv:motion + kit)"] -->|"moejs + World3D Metal"| Video["pkg/motion (4K Preview / VideoToolbox MP4)"]
  Video --> CAS
  PCM["pkg/voiceio (16kHz Full-Duplex)"] <-->|"Single WS"| MOSS["MOSS Live (Session + DelegationBridge)"]
  MOSS -->|"7 VoiceFastTools / Async Brief"| Work["Orchestration + NotePresence"]
```

## 模型和不变量

- **SHA-256 寻址与 `Range` 读回**：附件 ID 为 `<sha256>[.<ext>]`（魔数 → MIME → 后缀归一），同字节存一份并留首次元数据。本地经临时文件原子 `rename` 只增不删，S3 凭据走环境变量 `Secret` 并带读穿缓存。附件限 50 MB，暂存限 512 MB（上限 256 个、4 GiB，24 小时回收）；读回带 `Accept-Ranges: bytes`、`nosniff` 与 `Content-Security-Policy: sandbox`。
- **线上入队与独立任务机现状边界**：线上 `svc/media`（`media.image.create` 等 RPC）将 `protocol.MediaJob` 以 `UPSERT` 写入 `media_job` 并触发 `OpsSlice` 摘要刷新，当前未挂载后台消费器，重启后保持 `queued`/`canceled` 原态；独立引擎 `internal/media.OpenWithHost` 实现在途上限 8（生图 1）、先落库再外呼、`unknown` 不重发计费 POST 及签名 URL 擦除，当前仅由离线单测驱动，待确认重复 ID 与计费重试策略后再统一单源生命周期。`media_library_item` 以哈希为主键，移出媒体库不删底层字节。
- **下载 SSRF 护栏**：公网拉取仅走 HTTPS 443，不带认证头、不跟重定向。`internal/media/ssrf.go` 校验全部 DNS IP，拒内网、链路本地、云元数据与 `198.18.0.0/15`（无域名例外），不透传上游原文与签名 URL。
- **无打包器 TSX 动效与 `AVFoundation` 硬解（`pkg/motion`）**：内嵌 `1 Core (vv:motion) + 1 Kit (vv:motion/kit)`，经 `moejs` 内存转译与零拷贝 `TypedArray` 链接 `project.tsx`（1:1 保行号，零 Node/esbuild/ffmpeg）。任意时刻 `t` 并行确定性求值，组合驻留 GPU FBO 2D 图层、单遍 Kage 滤镜、`pkg/shiki` 高亮、`pkg/motion/world3d` Metal PBR 3D、`purego` `AVAssetReader` 硬件视频解码与 VideoToolbox 直出 1080p/4K 视频。
- **MOSS Live 双通道与互斥租约**：进 `Live` 后开双工采集与 100 毫秒切片播放；打断回传 `played_audio_ms` 并立墓碑防重播，闪断最多重连 3 次（`1008` 不重试，5 分钟无声挂断）。查状态、列建单、发消息、读笔记、停会话走 7 把同步 `VoiceFastTools`；重推理经 `DelegationBridge` 委托主助手（超 2,000 字先压缩），白板导引复用 `NotePresence`。音频租约互斥，单测离线可跑。

## 为什么这样

- **CAS 与媒体库分离**：消息、笔记、生图与视频零拷贝共享对象层，删条目不坏历史引用。
- **直跑 TSX 加单 WS 双通道语音**：免构建链即可随机跳帧预览，语音兼顾快工具低延迟与主助手编排。

## 怎么验证

- `go test ./internal/server/storage/... ./internal/media/... ./internal/server/svc/media/... ./internal/server/svc/voice/... ./pkg/motion/... ./pkg/voiceio/...`
