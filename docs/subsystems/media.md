# 媒体、动效与实时语音

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `<sha256>[.<ext>]` 附件、`LocalFs`/`S3`/`Memory` 后端与沙箱 `Range` 读回 | 供应商密钥、6 路切片与过期清理（[core.md](core.md)） |
| 单源媒体任务机（7 类多模态任务幂等准入、并发上限、防重计费与重启恢复）及 `/library` 媒体库 | 主助手多轮编排与审批门禁（[session.md](session.md)） |
| `pkg/motion` TSX 动效、3D 合成与 VideoToolbox MP4/MOV 导出 | `/mcp` 网关与插件宿主（[plugin.md](plugin.md)） |
| MOSS Live 语音、`pkg/voiceio` 零 CGo 采集播放、快工具与主助手委托桥 | 白板 `NotePresence`（[note.md](note.md)）、频道广播（[channel.md](channel.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/storage/`、`internal/store/{storage,media}.go` | CAS 后端（本地原子文件、SigV4 S3、内存）与附件、输入引用钉（`media_input_pin`）、任务单事务准入/变更、媒体库及 `outbox_item` 落盘 |
| `internal/server/svc/media/`、`internal/media/` | `svc/media` 协议适配与 `MediaHost` 装配；`internal/media` 单一任务状态机（`image`/`speech`/`speakers`/`voiceDesign`/`clone`/`transcription`/`understanding` 唯一写入者、SSRF/容器魔数护栏与恢复） |
| `pkg/motion/`（`pkg/motion/world3d/`） | `vv:motion` + `vv:motion/kit`、`moejs` TSX 编译、时间轴、Metal PBR 3D 与硬件编码 |
| `internal/media/moss/`、`internal/media/voice/`、`internal/server/svc/voice/`、`pkg/voiceio/` | MOSS Live Sans-IO 会话与客户端委托帧协议、通话/听写状态机、快工具与音频流 |
| `gui/pages/media/`、`gui/shell/desktop/` | `/library` 媒体库与跨页不断线语音宿主 |

## 多模态与存储主线

```mermaid
flowchart LR
  RPC["Router -> svc/media"] -->|"零 JSON 往返"| Engine["internal/media (cap 8 / image 1)"]
  Engine -->|"单事务 AdmitJob / MutateJob"| Store["store.Media (media_job + pin + library + outbox)"]
  Engine -->|"HTTPS/443 SSRF + Container Guard"| CAS["SHA-256 CAS Storage"]
  TSX["project.tsx (vv:motion + kit)"] -->|"moejs + World3D Metal"| Video["pkg/motion (4K Preview / VideoToolbox MP4)"]
  Video --> CAS
  PCM["pkg/voiceio (16kHz Full-Duplex)"] <-->|"Single WS"| MOSS["MOSS-Live-1.1 (Sans-IO + Client Delegation)"]
  MOSS -->|"Fast Tools / input_image / Vivian Action"| Work["Vivian + Browser/Computer Use"]
```

## 模型和不变量

- 素材库通过附件 ID 异步解析本地文件，网格和详情共用有容量限制的图片缓存。导入文件按类型和大小展示。
- **桌面素材库**　读取失败可重试。按任务展示必填项，图片须有提示词。转写校验输入类型与音频 MIME，更换文件重置上传授权。操作随任务能力显示，重试下载沿用原任务。按附件 ID 移除并允许撤销，保留原文件及引用。

- **SHA-256 寻址与 `Range` 读回**：附件 ID 为 `<sha256>[.<ext>]`（魔数 → MIME → 后缀归一），同字节存一份并留首次元数据。本地经临时文件原子 `rename` 只增不删，S3 凭据走环境变量 `Secret` 并带读穿缓存。附件限 50 MB，暂存限 512 MB（上限 256 个、4 GiB，24 小时回收）；读回带 `Accept-Ranges: bytes`、`nosniff` 与 `Content-Security-Policy: sandbox`。
- **任务与事务**　`Router → svc/media → internal/media → internal/store` 独占 `media_job`。同 ID 同参同源复用任务，异参返回 `MediaRefused`。`AdmitJob` 在同一事务内去重、校验在途上限 8（queued、generating、downloading、authorized、uploading）、入库并固定输入。提交后才调度，图片 worker 上限 1。`MutateJob` 同事务推进状态、释放输入、按哈希登记 `media_library_item` 并写 `media.announcement` Outbox，标脏 `OpsSlice`。编排按 `SendKey` 幂等投递。
- **防重计费、取消与重启恢复（`pickUp`）**：计费 `POST` 请求绝不自动重发；仅幂等 `GET` 资源下载与 `DELETE /files/{id}` 远端清理在瞬时断连或 5xx 时自动重试 1 次。取消后迟到的上游响应或下载结果一律丢弃（不写媒体库、不发通知并清理暂存输入）；流式语音准入失败不泄漏流槽位，客户端断连异步取消。进程重启时：未外发的 `queued`/`authorized` 转 `canceled` 并释放输入钉；无 `remoteTask` 的在途 `generating`/`uploading` 转 `unknown`（严禁重发计费 `POST`）；已持有结果 URL 的 `downloading` 与非流式带 `remoteTask` 的异步音频任务原地续跑至收敛。
- **下载 SSRF 护栏**：公网拉取仅走 HTTPS 443，不带认证头、不跟重定向。`pkg/net/ssrf.go` 统一校验域名与全部 DNS IP，拒内网、链路本地、云元数据与 `198.18.0.0/15`（无域名例外），成片入库后立即擦除签名 URL。
- **无打包器 TSX 动效与 `AVFoundation` 硬解（`pkg/motion`）**：内嵌 `1 Core (vv:motion) + 1 Kit (vv:motion/kit)`，经 `moejs` 内存转译与零拷贝 `TypedArray` 链接 `project.tsx`（1:1 保行号，零 Node/esbuild/ffmpeg）。任意时刻 `t` 并行确定性求值，组合驻留 GPU FBO 2D 图层、单遍 Kage 滤镜、`pkg/shiki` 高亮、`pkg/motion/world3d` Metal PBR 3D、`purego` `AVAssetReader` 硬件视频解码与 VideoToolbox 直出 1080p/4K 视频。实时播放与拖拽经 `PaintPlayback` 常驻后台泵超前求值并预解视频 RGBA，主线程超预算即回退已就绪帧并插入自适应调度空隙防阻塞输入；缩略图走隔离 `thumbMotion` 且播放期让路。
  - 预览直接将 JS 帧解码到 Go 结构。向前播放时，后台线程用独立运行时预热素材，通常每 45 ms 探测未来 3 个时间点，纯绘制片段改为每 150 ms 探测一次，发现图片或视频即恢复。拖动和静态缩略图只请求当前帧。静态图层按 ID 与像素尺寸复用。重复平移的复杂纯色曲线按设备像素密度缓存，与静态图层共享项目内 48 张、RGBA8 合计 256 MiB 的上限。
  - Canvas2D 用着色器绘制短凸多边形、单层多边形裁切和大面积半透明短折线，减少动态路径挤满遮罩图集后的 CPU 绘制。复杂路径、虚线及多子节点裁切保留原有覆盖规则。离屏录制的独立线段按圆头矩形绘制。
- **动效组件复用**：项目源码只导入本项目文件与内嵌模块。跨项目组件经 `vv:motion/kit` 发布，直接使用公开的 `vv:motion` API。`Ruby` 在透明画布投影宝石切面，按场景时间计算朝向。`sides` 控制台面边数（5 至 16），`color` 取 `#RRGGBB`，`speed` 单位为度/秒，设为 0 后可用 `angle` 单独编排转动。SVG 路径按每帧的起止比例裁剪，原始路径缓存保持只读，供 `WriteOn` 描边和 `LineChart` 折线共用。
- **MOSS-Live-1.1 双脑通话与互斥租约**：基于 `moss-live-1.1`（`change_voice` 默认音色暖暖、双工采集与 48kHz 100ms 切片播放、`playback.chunk.completed` 字幕对齐）；打断回传 `played_audio_ms` 并立墓碑防重播，挂断发 `session.close` 等 `session.closed` 停计费，55 分钟空闲无感换线，闪断最多重连 3 次（`1008` 不重试）。读窗口上下文、截屏注入 `input_image`、切前台应用、急停与工单摘要走同步快工具；浏览器与全桌面多步操控经客户端委托帧交由独立 Vivian 动作会话执行并投影 `InboxSlice.VoiceCall`。音频租约互斥，单测离线可跑。

## 为什么这样

- **附件上传**　CLI 自动发现本机服务和令牌时按路径导入。显式地址发送文件内容，JSON 请求限 16 MiB。
- **CAS 与媒体库分离**：消息、笔记、生图与视频零拷贝共享对象层，删条目不坏历史引用。
- **直跑 TSX 加单 WS 双通道语音**：免构建链即可随机跳帧预览，语音兼顾快工具低延迟与主助手编排。

## 怎么验证

- `go test ./internal/server ./internal/server/storage/... ./internal/media/... ./internal/server/svc/media/... ./internal/server/svc/voice/... ./internal/store/... ./pkg/motion/... ./pkg/voiceio/...`
