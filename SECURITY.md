# 安全

VibeValley 在你自己的机器上驱动编码 agent，执行会话干活时**不会**逐条请你确认。下面这些是有意的设计，用之前请知道：

- 执行会话只在工作目录（`VIBEVALLEY_WORK_ROOT`）下的项目里开工，但它能跑任何命令，和你自己在终端里一样。只把你信得过的项目放进工作目录。
- 服务端主门默认只听 `127.0.0.1`（`dev` 端口 `8790`，`release` 端口 `8787`），并校验 `Host` 为回环地址；`/mcp` 要求本机 Bearer 令牌且不对外暴露。
- 受控远程访问门（`internal/server/gateway/remote.go`）默认关闭；开启后默认监听端口 `7533`，仅允许绑定回环或 Tailscale 地址（`100.64.0.0/10`），明文局域网绑定必须显式设置 `allowLan` 或 `VIBEVALLEY_REMOTE_ALLOW_LAN=1`。远程请求必须携带配对签发的 Bearer 令牌，且仅开放标记了 `remote` 权限的接口与流（不放 `/mcp`）。另有一条单独的语音线路（每通电话一把钥匙，经隧道给声网）。详见 [子系统](docs/subsystems/README.md)。
- 密钥在「设置」里存到 `$VIBEVALLEY_HOME/settings.json`（权限 `0600`），或通过 `vibevalley.yaml`、`--config` 与环境变量提供；设置里的密钥优先。含真实密钥的配置文件不进仓库，日志自动脱敏。

## 报告安全问题

请不要在公开的 issue 里报告安全问题。用 GitHub 仓库的「Security → Report a vulnerability」私下报告，写清楚：

- 影响的版本或提交；
- 怎么复现；
- 你看到的影响（能读到什么、能做什么）。

我们会尽快回复，修好之前不会公开细节。
