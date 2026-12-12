# 媒体、动效与实时语音

媒体子系统统一收敛四条多模态链路：SHA-256 内容寻址附件存储（`internal/server/storage`）、幂等生图/音频生成任务机与素材库（`internal/media` 与 `internal/server/svc/media`）、纯 Go 时间轴 TSX 动效与 Metal 3D 视频引擎（`pkg/motion`），以及 MOSS Live 全双工实时语音通话（`internal/media/moss`、`internal/media/voice` 与 `internal/server/svc/voice`）。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `<sha256>[.<ext>]` 内容寻址附件、`LocalFs`/`S3`/`Memory` 后端、读穿缓存与沙箱 `Range` 流式读回 | AI 供应商密钥配置、6 路核心切片与过期清理调度（[核心状态](core.md)） |
| 异步媒体任务机（幂等去重、并发槽位、SSRF 防护、容器校验、重启恢复）与 `/library` 素材库 | 常驻主助手多轮编排与审批门禁（[会话、队友与运行机](session.md)） |
| `pkg/motion` 纯 Go TSX 内存转译、时间轴求值、Metal PBR 3D 合成与硬件 VideoToolbox MP4/MOV 导出 | 双工具渐进式 `/mcp` 网关与 JS/TS 插件宿主（[插件与网关](plugin.md)） |
| MOSS Live 单连接双通道实时语音、`pkg/voiceio` 零 CGo 采集播放、7 把语音快工具与主助手委托桥 | 白板 `NotePresence` 协同总线（[笔记、多维表与无限白板](note.md)）、群聊广播（[频道与外部连接器](channel.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/storage/`、`internal/store/{storage,media}.go` | SHA-256 CAS 附件后端（本地原子文件、轻量 SigV4 S3、内存）与附件/任务/素材库持久化 |
| `internal/media/`、`internal/server/svc/media/` | 共用异步任务机、DNS/IPv4 SSRF 护栏、PNG/音频容器魔数校验、暂存配额与隔离媒体域服务 |
| `pkg/motion/`（含 `pkg/motion/world3d/`） | 内嵌 `vv:motion` + `vv:motion/kit` SDK、`moejs` TSX 编译、时间轴求值、Metal PBR 3D 与硬件视频编码 |
| `internal/media/moss/`、`internal/media/voice/`、`internal/server/svc/voice/`、`pkg/voiceio/` | MOSS Live 协议栈（`purego` Opus、委托桥）、通话/听写状态机、7 把快工具与零 CGo 音频流 |
| `gui/pages/{media,video}/`、`gui/shell/desktop/` | 桌面 `/library` 素材库、动效时间轴预览页与全局跨页不断线语音宿主 |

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

- **SHA-256 内容寻址与沙箱 `Range` 读回**：附件 ID 为 `<sha256>[.<ext>]`（按魔数 → MIME → 后缀归一），同字节存一份保留首次元数据；本地经临时文件原子 `rename` 只增不删，S3 凭据仅走环境变量 `Secret` 并带读穿缓存；普通附件限 50 MB、媒体暂存限 512 MB（总上限 256 个 / 4 GiB，24h 回收）；读回强制带 `Accept-Ranges: bytes`、`nosniff` 与 `Content-Security-Policy: sandbox`。
- **幂等任务机与「未知绝不重发计费 POST」**：总在途上限 8（生图槽位 1），先落库再外呼，生图与语音合成仅向 `user` 及承接当轮用户原话的 `orchestrator` 开放；超时或断流记 `unknown` 绝不重发 POST，签名 URL 仅存私有字段供重试下载并在入库 CAS 后擦除；`media_library_item` 以附件哈希为主键记首次来路，移出素材库不删底层字节。
- **零例外下载 SSRF 护栏**：公网拉取仅允 HTTPS 443、不带认证头、不跟重定向；`internal/media/ssrf.go` 校验全部 DNS IP，硬拒内网、链路本地、云元数据与 `198.18.0.0/15`（无域名例外），不透传上游原文与签名 URL。
- **无打包器的纯 Go TSX 动效引擎（`pkg/motion`）**：内嵌 `1 Core (vv:motion) + 1 Kit (vv:motion/kit)`，`project.tsx` 与 ESM 模块经 `moejs` 内存毫秒级转译链接（1:1 保行号，零 Node/esbuild 与中间流文件）；任意时刻 `t` 确定性求值，融合 2D 合成、`pkg/shiki` 高亮、`pkg/motion/world3d` Metal PBR 3D 与 VideoToolbox 直出 1080p/4K 视频。
- **MOSS Live 单连接双通道与互斥租约**：握手进入 `Live` 后开启全双工采集与 100ms 切片播放（打断回传精确 `played_audio_ms` 并立墓碑防重播；闪断最多续连 3 次，`1008` 不重试，5 分钟无声挂断）；查状态/列建单/发消息/读笔记/停会话走 7 把同步 `VoiceFastTools`，重推理经 `DelegationBridge` 异步委托主助手（超 2,000 字先压缩），白板导引复用 `NotePresence`；音频租约互斥，单测全程离线可跑。

## 为什么这样

- **CAS 附件与素材库索引分离**：消息、笔记、生图与动效视频零拷贝共享对象层，删素材库条目不破坏历史引用。
- **纯 Go 直跑 TSX 动效 + 单 WS 双通道语音**：免除外部构建链实现毫秒级随机跳帧预览；语音兼顾快工具低延迟与主助手完整编排力。

## 怎么验证

- `go test ./internal/server/storage/... ./internal/media/... ./internal/server/svc/media/... ./internal/server/svc/voice/... ./pkg/motion/... ./pkg/voiceio/...`
