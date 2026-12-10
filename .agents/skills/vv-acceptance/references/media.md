# 媒体任务与附件

[验收](../SKILL.md)分册；业务规则与边界见 [媒体](../../../../docs/subsystems/media.md)。

## 什么时候用

改了 `internal/media/`、`internal/server/domains/media.go`、`internal/server/storage/`、附件上传下载或 URL Unfurl 校验。

## 准备

- 隔离沙箱禁用用户家目录与真实密钥；真实厂商调用须先获用户书面确认账号、模型、输入与费用上限。
- 证据按「离线单测 / 隔离程序 / 真实厂商」如实标明。

## 步骤

1. **定点单测与竞态检查**：

   ```bash
   go test -count=1 ./internal/media/... ./internal/note/... ./internal/server/domains/... ./internal/server/storage/...
   CGO_ENABLED=1 go test -race ./internal/note/... ./internal/server/domains/...
   make check
   ```

2. **隔离接口链路**：按 [server.md](server.md) 启动隔离服务端，执行 `vibevalley-cli attachment upload <测试文件> --json` 与 `vibevalley-cli attachment get <id> -o /tmp/out.bin`，确认 SHA-256 一致且 `--dry-run` 不会真正上传。
3. **SSRF 与大小边界**：验证 `internal/note/unfurl_ssrf_test.go` 拒绝内网/回环/重绑定地址，且上传与清理遵循配额。

## 证据

第 1 步测试输出、第 2 步上传/下载 CLI JSON 与校验结论；真实厂商调用另附授权范围与用量记录。

## 出错时

- **上传失败**：检查 `$VIBEVALLEY_HOME/attachments/` 写权限与请求大小限制。
- **SSRF 误放行**：确认 HTTP 客户端经 `kit/net.NewSSRFSafeClient` 构造。

## 收拾

停止隔离服务端并清理临时测试目录与合成文件。
