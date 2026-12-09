# 验收应用

[验收](../SKILL.md)分册：在隔离环境启动 MyGo 原生桌面端（`cmd/vibevalley`）或移动端模拟器（`cmd/vibevalley-mobile`）与 macOS 灵动岛（`apps/island`），经 VDP 回环门（`internal/client/vdp/`）验证界面状态与打包产物。

## 什么时候用

- 改了 `internal/client/`、`internal/desktop/`、`internal/mobile/`、`kit/ui/`、`kit/pixel/`、`apps/island/` 或 `assets/`。
- 纯函数/纯单测已覆盖的改动跑 `go test ./internal/desktop/...` 即可。

## 准备

1. `just check` 与 `just island-test`。
2. `go build -o /tmp/vv-bin/vibevalley ./cmd/vibevalley && go build -o /tmp/vv-bin/vibevalley-cli ./cmd/vibevalley-cli`。

## 步骤

1. **启动隔离桌面端并开启 VDP 回环门**：

   ```bash
   TMP="$(mktemp -d /tmp/vv-app-XXXXXX)"
   VIBEVALLEY_HOME="$TMP/home" VIBEVALLEY_WORK_ROOT="$TMP/work" VIBEVALLEY_DEBUG_PORT=0 \
     /tmp/vv-bin/vibevalley >"$TMP/app.log" 2>&1 &
   APP_PID=$!
   ```

2. **经 CLI VDP 驱动与取证**：

   ```bash
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug discover --json
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug version --json
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug targets --json
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug state --json
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug call Shell.navigate '{"route":"/notes"}' --json
   ```

3. **打包与签名验证**（改了打包/发版链路时）：

   ```bash
   just package-mac alpha 0.0.1-alpha.1
   test -f dist/VibeValley-Alpha.app/Contents/Resources/libghostty-vt.dylib
   codesign --verify --deep --strict dist/VibeValley-Alpha.app
   ```

## 证据

执行命令、VDP `discover`/`state` JSON 输出（确认 `loaded: true`、无 Bearer token 泄漏），以及 `$TMP/app.log` 无异常结论；打包验收附 `codesign --verify` 输出。

## 出错时

- **`debug discover` 返回退出码 5**：确认启动时设置了 `VIBEVALLEY_DEBUG_PORT=0` 且 `VIBEVALLEY_HOME` 一致。
- **页面空白/卡顿**：查 `$TMP/app.log` 并跑 `just mygo-vet`。

## 收拾

`kill "$APP_PID" && wait "$APP_PID" 2>/dev/null || true; rm -rf "$TMP" /tmp/vv-bin`。
