# 验收服务端

[验收](../SKILL.md)分册：在隔离临时目录启动 `vibevalley-server`，用 `vibevalley-cli` 核对 `/api/v1/health`、6 路域切片（`/api/v1/slice/{name}`：`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`）与工单流转。

## 什么时候用

- 改了 `internal/server`、`internal/storesql`、`internal/core`、`internal/cli` 或 `internal/protocol`。
- 调用真实外部编码 CLI 或付费模型前须先获用户授权。

## 准备

1. `go test ./internal/server/... ./internal/storesql/... ./internal/cli/...` 与 `make check`。
2. `CGO_ENABLED=1 go test -race ./internal/storesql/... ./internal/server/... ./internal/cli/...`（涉及并发/存储改动）。
3. `go build -o /tmp/vv-bin/vibevalley-server ./cmd/vibevalley-server && go build -o /tmp/vv-bin/vibevalley-cli ./cmd/vibevalley-cli`。

## 步骤

1. **隔离启动服务端**：

   ```bash
   TMP="$(mktemp -d /tmp/vv-srv-XXXXXX)"
   VIBEVALLEY_HOME="$TMP/home" VIBEVALLEY_WORK_ROOT="$TMP/work" VIBEVALLEY_PORT=18790 \
     /tmp/vv-bin/vibevalley-server >"$TMP/server.log" 2>&1 &
   SRV_PID=$!
   ```

2. **健康检查、切片与工单验证**：

   ```bash
   CLI="/tmp/vv-bin/vibevalley-cli --server http://127.0.0.1:18790"
   $CLI doctor --json
   $CLI state --slice board --json
   $CLI issue list --json
   ```

3. **鉴权与边界验证**（涉及 `/mcp` 或远程门时）：确认无 Bearer 令牌请求 `POST /mcp` 返回 `401`，非法路径穿越返回 `400`。

## 证据

记录执行命令、退出码、`doctor --json` 与 `state --slice board --json` 关键字段，以及 `$TMP/server.log` 无 panic/error 结论。

## 出错时

- **启动失败**：查 `$TMP/server.log`（迁移失败或端口占用）。
- **doctor 退出非零**：检查 `runtimes`、`state` SSE 与 `server` 项输出。

## 收拾

`kill "$SRV_PID" && wait "$SRV_PID" 2>/dev/null || true; rm -rf "$TMP" /tmp/vv-bin`。
