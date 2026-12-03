# 官网

`vibevalley.dev` 是 `apps/site/` 下的双语静态站点（`/` 中文、`/en/` 英文、`/404.html`），由 Vite + Solid 2 预渲染并静态部署至 Cloudflare。包命令见 [apps/site/README.md](apps/site/README.md)。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 双语落地页、404、分享卡/站点地图、构建时 WebP 转图与 Cloudflare 静态发布 | 原生应用（[客户端](docs/subsystems/app.md)）、Papertrails 原素材生成（[工程流程](docs/subsystems/process.md#怎么走)） |

## 在哪

`apps/site/scripts/`（`prepare`/`prerender`/`build`）与 `apps/site/src/`（区块、双语文案与 `facts.ts`）。

## 模型和不变量

- **无脚本完整 + 单根接管**：语言切换走完整导航（无客户端路由器）；无脚本时内容、图片与 CSS 完整，减少动画时跳过视差与循环。
- **静态样式与动画解耦**：静态样式用 Tailwind v4 `@theme` 令牌，逐帧动画归运动层，同一属性禁双写入者；素材单源读 `assets/`，缺源即失败，只发布 `dist/client/`。

## 为什么这样

- **Vite 公开 SSR 预渲染（不引 SolidStart）**：兼顾 SEO、无脚本可用性与最小构建依赖。

## 怎么验证

- `just site-check && just site-build`。
