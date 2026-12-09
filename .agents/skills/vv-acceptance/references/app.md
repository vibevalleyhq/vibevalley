# 验收应用

[验收](../SKILL.md)分册：在隔离环境启动 MyGo 原生桌面端（`cmd/vibevalley`）或移动端模拟器（`cmd/vibevalley-mobile`）与 macOS 灵动岛（`apps/island`），经 MyGo 官方 `plugins/automation`（`MYGO_AUTOMATION` + `mygo-automation`）驱动原生界面/输入/截图，并经瘦身后的 VDP 回环门（`internal/client/vdp/`）校验领域状态、指标与 PTY 终端网格。

## 什么时候用

- 改了 `gui/`、`internal/client/`、`internal/desktop/`、`internal/mobile/`、`kit/ui/`、`kit/pixel/`、`apps/island/` 或 `assets/`。
- 纯函数/纯单测已覆盖的改动跑 `go test ./gui/... ./internal/desktop/...` 即可。

## 准备

1. `just check` 与 `just island-test`。
2. `go build -o /tmp/vv-bin/vibevalley ./cmd/vibevalley && go build -o /tmp/vv-bin/vibevalley-cli ./cmd/vibevalley-cli`。
3. 如需命令行驱动 UI：`go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation`（版本与 `go.mod` 中 `github.com/egoist/mygo` 一致）。

## 步骤

1. **启动隔离桌面端并同时开启 `MYGO_AUTOMATION` 与 VDP 领域门**：

   ```bash
   TMP="$(mktemp -d /tmp/vv-app-XXXXXX)"
   VIBEVALLEY_HOME="$TMP/home" VIBEVALLEY_WORK_ROOT="$TMP/work" \
     MYGO_AUTOMATION="$TMP/app.sock" VIBEVALLEY_DEBUG_PORT=0 \
     /tmp/vv-bin/vibevalley >"$TMP/app.log" 2>&1 &
   APP_PID=$!
   ```

2. **经 `mygo-automation` 驱动原生 UI 与截图**（替代旧 VDP `UI.*`/`Input.*`/`Page.captureScreenshot`）：

   ```bash
   mygo-automation open --socket "$TMP/app.sock"
   mygo-automation snapshot -i
   mygo-automation press @e2 --settle
   mygo-automation screenshot "$TMP/shot.png"
   mygo-automation close
   ```

3. **经 CLI VDP 领域门取证状态/路由/指标/PTY**：

   ```bash
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug discover --json
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug version --json
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug state --json
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug call Shell.navigate '{"route":"/notes"}' --json
   VIBEVALLEY_HOME="$TMP/home" /tmp/vv-bin/vibevalley-cli debug call Page.getMetrics '{}' --json
   ```

4. **打包与签名验证**（改了打包/发版链路时；`release` 通道自动带 `-tags mygo_noinspector` 剥离自动化插件）：

   ```bash
   just package-mac alpha 0.0.1-alpha.1
   test -f dist/VibeValley-Alpha.app/Contents/Resources/libghostty-vt.dylib
   codesign --verify --deep --strict dist/VibeValley-Alpha.app
   ```

## 证据

执行命令、`mygo-automation snapshot` / `screenshot` 输出、VDP `discover`/`state` JSON 输出（确认 `loaded: true`、`automationSocket` 一致、无 Bearer token 泄漏），以及 `$TMP/app.log` 无异常结论；打包验收附 `codesign --verify` 输出。

## 出错时

- **`debug discover` 返回退出码 5**：确认启动时设置了 `VIBEVALLEY_DEBUG_PORT=0` 且 `VIBEVALLEY_HOME` 一致。
- **`mygo-automation` 连不上 socket**：确认未用 `-tags mygo_noinspector` 构建且已设置 `MYGO_AUTOMATION`。
- **页面空白/卡顿**：查 `$TMP/app.log` 并跑 `just mygo-vet`。

## 收拾

`kill "$APP_PID" && wait "$APP_PID" 2>/dev/null || true; rm -rf "$TMP" /tmp/vv-bin`。
