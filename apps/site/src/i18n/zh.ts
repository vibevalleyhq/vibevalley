import type { IconName } from "../ui/icons";

const contribute = {
  title: "怎么参与贡献",
  ideaTitle: "提点子就够了，不用写代码 PR",
  ideaText:
    "如果你有好点子，直接在 GitHub 提交 Issue 说明场景即可。与 VibeValley 方向一致的点子，会由作者自费消耗 token 亲自实现，并把你的名字写进 README 的 Idea Contributors（点子贡献榜）。",
  forkTitle: "方向不同或跨平台，欢迎直接 Fork",
  forkText:
    "如果你需要不一样的产品取舍——例如保留跨平台的 Rust 服务端与 @vibevalley/protocol 协议层，把原生桌面端从 apps/mac 换成 Windows 或 Linux 客户端——欢迎在 Apache 2.0 许可下直接 Fork 演进。",
};

export const zh = {
  lang: "zh-CN",
  home: "/",
  other: { label: "EN", href: "/en/", name: "English" },
  title: "码农场物语 · VibeValley",
  description:
    "原生 macOS 个人上下文与编码 Agent 工作台：把协同笔记、工单、频道、记忆与本机 Git 工作区收在同一处，在纸雕农场里看着 Claude Code、Codex 与 Antigravity 干活。",
  nav: { how: "怎么玩", features: "能做什么", screens: "看看农场", start: "开始种地", github: "GitHub" },
  hero: {
    name: "码农场物语",
    aka: "VibeValley",
    tagline: "写代码，如收菜。",
    lead: "面向 Mac 的个人上下文与编码 Agent 工作台，在手作纸雕农场里把笔记、工单、对话与 Git 工作区收在一起。",
    // A day on the farm, a line for each hour as the page goes down; every line ends on the same rhyme.
    verses: {
      morning: ["清早说一句，", "活儿派出来。"],
      day: ["帮工满地跑，", "浇水又除害。"],
      evening: ["傍晚田头坐，", "汇报一排排。"],
      night: ["夜里你睡下，", "它们接着栽。"],
    },
    primary: "查看源码",
    secondary: "怎么玩",
    hours: "换个时辰",
    hour: { morning: "清晨", day: "白天", evening: "傍晚", night: "夜里" },
    scroll: "往下看",
  },
  parade: {
    title: "帮工上工了",
    text: "七种小动物，四套衣服。每个帮工都是你电脑上真实的编码环境：Claude Code、Codex、Antigravity，或 VibeValley 自带的那一台。",
  },
  harvest: {
    title: ["一觉醒过来，", "满园都是菜。"],
    text: "收成单一摊开：几个提交、改了哪里、会不会冲突。看好了，点一下，收进来。",
    // The same job as the story's (how.steps): a ticket's harvest list, as the app shows it.
    card: { title: "收成单", job: "clock-in：查询打卡记录的接口", commits: "个提交", files: "个文件", lines: "行", clean: "不会冲突", take: "收进来" },
  },
  how: {
    title: "一件活是怎么种出来的",
    git: { branch: "vibevalley/issue-3", worktree: "自己的 worktree", commits: "个提交", tests: "测试", merged: "收进 main" },
    steps: [
      { icon: "chat" as IconName, title: "说一句", text: "对助手说：「在 clock-in 里加一个查询打卡记录的接口，写测试。」打字也行，按住说话也行。" },
      {
        icon: "seedling" as IconName,
        title: "派活",
        text: "助手把这句话拆成工单，按档案挑一个帮工，在项目里给它开独立的分支和 worktree，像在空地上播下种子。",
      },
      {
        icon: "terminal" as IconName,
        title: "干活",
        text: "帮工读代码、改文件、跑测试、提交。地里的庄稼跟着它的真实进度长：读代码时发芽，改文件时长叶，做完了结出麦子。",
      },
      { icon: "harvest" as IconName, title: "收获", text: "你看过收成清单：几个提交、改了什么、会不会冲突，说「完成」才合进主分支；冲突了让它自己解决。" },
    ],
  },
  features: {
    title: "能做什么",
    // The farm's numbers (src/base/facts.ts), what each counts.
    tally: {
      views: "种视图：工作台和纸雕农场",
      looks: "种帮工：7 种小动物 × 4 套衣服",
      plots: "块庭院田地，前 6 块并发开工（每仓默认 3 块）",
      achievements: "个成就",
      games: "个农场掌机小游戏",
      connectors: "个聊天软件能派活：微信、飞书、QQ",
    },
    items: [
      {
        icon: "book" as IconName,
        title: "统一个人上下文，不做重型编排",
        text: "模型和编码手自己足够能干，VibeValley 把重心放在个人上下文：3+1 协同笔记（doc 文档、base 多维库、canvas 白板、media 工程）基于 Loro 实时共编，工单内嵌笔记正文、双向链接与持久记忆。",
      },
      {
        icon: "branch" as IconName,
        title: "分田隔离，并发不踩脚",
        text: "最多 6 路并发（每个仓库默认 3 路），每件活独占分支与 Git worktree；庭院内共有 9 块地实时映出进度与解锁装饰，排不上的自动入队。",
      },
      {
        icon: "checklist" as IconName,
        title: "交付凭据清晰，由人掌闸",
        text: "做完的活先给你看提交、Diff、冲突与交付凭据，确认后再合并或提 PR。长任务拆成带阻塞关系的子工单，逐步验收。",
      },
      {
        icon: "history" as IconName,
        title: "全轮次轨迹与跨轮记忆",
        text: "工单保留每轮会话轨迹与思考、工具、耗时记录；关掉重开也能接上上次的汇报和待回答的问题，记住你的偏好与项目规范。",
      },
      {
        icon: "layout" as IconName,
        title: "原生工作台与 3D 纸雕农场",
        text: "工作台照 Linear 组织看板、工单、笔记、内置终端与文件查看；Rust wgpu 画出 3D Papertrails 江南院落，昼夜光影与庄稼都从同一份切片投影出来。",
      },
      {
        icon: "message" as IconName,
        title: "频道对话与微信 / 飞书 / QQ 派活",
        text: "在频道与工单话题里和主助手、执行会话随时插话；接入微信、飞书或 QQ 后，出门也能在熟悉聊天工具里派单看汇报。",
      },
      {
        icon: "spark" as IconName,
        title: "C/S 就绪架构，手机也能配对",
        text: "Rust 服务端（SQLite / PostgreSQL + 6 路切片流）与客户端清晰解耦，天然支持转为独立 C/S 部署；打开受认证远程门即可配对 iOS / Android 伴侣应用与命令行。",
      },
      {
        icon: "home" as IconName,
        title: "本机优先，低开销看护",
        text: "默认仅监听 127.0.0.1，数据与记忆留在你的 ~/.vibevalley；内置定时任务、零模型巡查与每台环境的额度／每日预算上限。",
      },
    ],
  },
  runtimes: {
    title: "你的农机",
    text: "帮工开的是你电脑上装好、登录好的编码环境，由 oar 统一驱动，每台的额度和花费都看得见。VibeValley 也自带一台，只要 DeepSeek 的钥匙。",
    own: "VibeValley 自带",
  },
  devices: {
    title: "Mac 桌面工作台与移动远程伴侣",
    text: "在 Mac 原生应用里照看纸雕院落、协同笔记、工单看板与内置终端；打开受认证的 Tailscale / 局域网远程门后，还能用原生移动客户端随时处理收件箱与频道消息。",
    note: "服务端（vibevalley-server）与客户端天然分离，既可内嵌在本机 Mac 应用里零延迟启动，也能独立运行为个人中枢服务器。",
    shot: "Mac 原生应用里的纸雕农场与工作台导航",
  },
  screens: {
    title: "看看农场",
    items: [
      { image: "native-farm", caption: "Mac 上的农场：9 块庭院田地、帮工偶人与昼夜纸雕" },
      { image: "native-workbench", caption: "工单看板：待办、开工中、等着看和已完成" },
      { image: "native-chat", caption: "Mac 工作台里的频道、工单话题与实时流输出" },
      { image: "native-notes", caption: "3+1 协同笔记：块级文档、多维库、画布与双向链接" },
    ],
    open: "点开看大图",
    close: "关上",
  },
  safety: {
    title: "先说清楚：0.1–0.4 极不稳定，风险自担",
    text: "Use at your own risk：编码 Agent 会话没有逐条权限确认、不开沙箱，能在本机直接执行命令与读写文件。服务端默认只监听 127.0.0.1，切勿暴露到公网；仅将信任的仓库放入工作区。",
    wip: "0.1–0.4 版本处于高频破坏性迭代期，概念、接口、数据库表与存盘格式都会大幅调整且内部不留兼容层，升级前请备份 $VIBEVALLEY_HOME；0.5+ 版本起将进入稳定期。",
  },
  start: {
    title: "开始种地",
    needs: "需要",
    list: [
      "Apple 芯片 Mac，macOS 14 或更新版本（服务端与命令行也可独立运行）",
      "构建工具：Xcode（含 Swift 6）、Rust、Zig 和 Vite+（vp）",
      "使用帮工：在 Mac 上安装并登录 Claude Code、Codex、Antigravity 等编码环境",
      "使用内置助手与运行时：配置 DeepSeek API 密钥",
    ],
    build: "从源码构建 Mac 版",
    more: "应用、DMG、更新用的 ZIP 和 release.json 写入 apps/mac/dist；完整命令见",
    readme: "阅读 README",
    copy: "复制",
    copied: "复制好了",
    contribute,
  },
  contribute,
  footer: {
    license: "Apache 2.0 开源",
    top: "回到顶上",
  },
  lost: {
    title: "这块地什么也没种",
    text: "你要找的那一页不在农场里：也许挪了地方，也许从来没有过。",
    home: "回农场",
  },
};

/** What every language has to say. */
export type Copy = typeof zh;
