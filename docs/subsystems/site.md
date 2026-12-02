# 官网

`vibevalley.dev` 是 `apps/site/` 下的双语静态站点（`/` 中文、`/en/` 英文、`/404.html`），由 Vite + Solid 2 预渲染并静态部署至 Cloudflare。首页展示 `refactor/native-macos-cutover` 构建命令（源自[打包脚本](scripts/release/package.ts)，双语共用[源码地址和命令](apps/site/src/base/links.ts)）与原生窗口截图。包命令见 [apps/site/README.md](apps/site/README.md)。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 双语落地页、404、分享元信息、站点地图、Cloudflare 发布、构建时 WebP 转图/分享卡与数字溯源 | 应用首页（[客户端](docs/subsystems/app.md)）、Papertrails 原素材生成（[工程流程](docs/subsystems/process.md#怎么走)）、业务规则（各子系统） |

## 在哪

| 位置 | 职责 |
|---|---|
| `apps/site/vite.config.ts`、`scripts/{build,prerender,images,prepare,card}.ts`、`wrangler.jsonc`、`public/_headers` | Solid 公开 SSR 入口、转图/图标/分享卡、三条路由预渲染、站点地图与静态部署（仅发布 `dist/client/`） |
| `apps/site/src/{Document.tsx,App.tsx,sections/,ui/,base/,i18n/}` | 文档、区块、滚动/动画清理、展示数字（`facts.ts`）、双语文案与生成图片清单 |

## 模型和不变量

- **单根接管与无脚本完整**：每文档仅一个接管根，语言切换走完整导航（无客户端路由器）；无脚本时内容、图片、字体与 CSS 完整，减少动画时暂停循环并跳过视差与数字滚动。
- **样式与运动分离**：静态样式用 Tailwind v4 class，`src/ui/global.css` 存 `@theme` 令牌与关键帧；逐帧值归 Motion/DOM 动画层，同一属性不应有双写入者。组件卸载清理全部监听与计时器，弹窗约束并在退出时恢复焦点与滚动。
- **原子构建与单一素材源**：`prepare.ts` 转图并生成分享卡，`prerender.ts` 验证三条路由均返回有效 HTML 才写发布目录；素材只读 `assets/{site,icons,avatars,engines}/` 与 `docs/images/`，缺源即失败，生成清单不手改，`facts.ts` 注明游戏代码出处。

## 为什么这样

- **静态预渲染 + 单根接管 + 构建时转图**：兼顾无脚本内容/SEO 与 Solid 2 节点复用，仅调 Vite 公开入口不引入 SolidStart；压缩官网副本不改动原图。
- **验证**：`vp check`、`site:check`、`site:build` 及浏览器端回归（见[官网 README](apps/site/README.md#测试)）。
