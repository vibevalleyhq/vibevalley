# 媒体任务与输入

[验收](.agents/skills/vv-acceptance/SKILL.md)分册；业务规则与边界见 [媒体](docs/subsystems/media.md)。

## 什么时候用

改了 `crates/media`、生图/语音协议、下载与附件校验、助手媒体工具或素材库。

## 准备

- 隔离沙箱禁用用户家目录与真实密钥；`VIBEVALLEY_TEST_RUNTIMES=1` 下 [runtime.rs](crates/server/src/fake/runtime.rs) 的 `OfflineImages` 只替掉外部请求，任务、库、存储与状态流全走真实模块。
- 证据按「离线单测 / 隔离程序 / 真实厂商」如实标明，不用替身结果冒充真厂商。

## 步骤

1. **定点单测与 Rust 检查**：

   ```bash
   cargo test -p vibevalley-media
   cargo test -p vibevalley-server --test media_jobs --test media_inputs --test library --test publish
   just check --only rust
   ```

2. **隔离接口链路**：用 `vpx scripts/release/verify-server.ts -- <脚本>`（语音/理解加 `--scripted-helper`）生成测试 PNG，跑 `vv media input upload <文件> --json` → 目标任务至 `ready`（`vv media job show <id> --json`）→ `vv state --json` 确认无密钥或签名 URL 泄漏。
3. **素材库页面**：改了 UI 时按 [app.md](.agents/skills/vv-acceptance/references/app.md) 跑 `just vdp library --ui-only`，核对浅/深双主题无溢出且状态文案清晰。
4. **真实厂商调用（仅获用户书面确认账号、模型、输入与费用上限后）**：
   - 先估价并留余量，未知费用不记 0；只用合成素材，不上传用户文件或真人声音。
   - 密钥不进参数/日志/截图；每笔带唯一请求 ID，结果未知时立即停查账单不重发 POST。
   - 克隆音色（`POST /v1/audio/voices`）须单独授权；遇 `img.mosi.cn` 解析到 `198.18.0.0/15` 保留拒绝证据，修 DNS 后只重试下载不改 SSRF 校验。
   - 下载音频须在真实应用播放并记时长/解码状态/播放位置，`playback_timeout` 不算通过。

## 证据

第 1 步测试输出、第 2 步 `command.stdout.log` + `result.json`（`code: 0`、`stopped: true`）、第 3 步截图；真实调用另附授权范围、预算台账、实际用量与播放回执，未覆盖项标「未验收」。

## 出错时

- **任务一直排队**：检查是否有 `[media:hold]` 样例占位，显式取消而非另起任务。
- **发布 409**：`sendKey` 上限 64 且应按命名空间/任务/频道确定性生成（成功返回 204）。
- **下载失败**：已落库 URL 时只重试下载与落盘，不重新生图计费。

## 收拾

沙箱自动清理临时目录；真实调用按授权清理合成输入与远端测试文件，不碰用户数据。
