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
  description: "写代码，如收菜。给本地 AI 编码小队配上共同大脑与 3 分钟可视化收成台 —— 别的工具帮你生成得更快，VibeValley 帮你在 AI 狂飙时不把项目改烂。",
  nav: { how: "怎么玩", features: "三大支柱", screens: "看看农场", start: "开始种地", github: "GitHub" },
  hero: {
    name: "码农场物语",
    aka: "VibeValley",
    tagline: "写代码，如收菜。",
    lead: "给本地 AI 编码小队配上共同大脑与 3 分钟可视化收成台 —— 别的工具帮你生成得更快，VibeValley 帮你在 AI 狂飙时不把项目改烂。",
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
    text: "七种小动物，四套衣服。每个帮工都是你电脑上真实的编码环境：Claude Code、Codex、Antigravity，或 VibeValley 自带的那一台——经 /mcp 共用同一份共同大脑，中途换手不丢上下文。",
  },
  harvest: {
    title: ["一觉醒过来，", "3 分钟看得清。"],
    text: "不甩几千行裸 Diff：KPI 指标、Before/After 对比滑杆、SVG 架构图与干净提交链一摊开，看清了再点一下收进 main。",
    // The same job as the story's (how.steps): an issue's visual harvest receipt, as the app shows it.
    card: {
      title: "可视化收成单",
      job: "clock-in：查询打卡记录的接口",
      badge: "3 分钟拍板",
      commits: "个提交",
      files: "个文件",
      lines: "行",
      tests: "18/18 测试绿",
      before: "改前",
      after: "改后",
      beforeSummary: "无 /clock-in · 0 测试",
      afterSummary: "3 ms · 18/18 绿色",
      sliderLabel: "Before / After 对比滑杆",
      diagramTitle: "SVG 链路图",
      diagramNodes: ["Note", "/mcp", "Worktree", "main"] as const,
      commitChain: ["feat: route", "test: 18/18", "receipt"] as const,
      clean: "不会冲突",
      take: "收进来",
    },
  },
  how: {
    title: "一件活是怎么种出来的",
    git: { branch: "vibevalley/issue-3", worktree: "自己的 worktree", commits: "个提交", tests: "测试", merged: "收进 main" },
    steps: [
      {
        icon: "chat" as IconName,
        title: "写进共同大脑",
        text: "在 3+1 协同笔记（Doc / Base）写清需求，或在频道说一句：「在 clock-in 里加一个查询打卡记录的接口，写测试。」",
      },
      {
        icon: "seedling" as IconName,
        title: "分田派活 · 无损换手",
        text: "主助手把需求拆成工单，开出独立分支与 git worktree；本机编码环境通过 /mcp 读取同一份共同大脑，中途切换环境也不用重喂背景。",
      },
      {
        icon: "terminal" as IconName,
        title: "安静生长",
        text: "帮工在独立 worktree 里读代码、改文件、跑测试、提交；纸雕院落的庄稼跟着真实进度生长：读代码时发芽，改文件时长叶，做完了结出麦子。",
      },
      {
        icon: "harvest" as IconName,
        title: "3 分钟收成拍板",
        text: "收成单把 KPI、Before/After 对比滑杆、SVG 链路图与干净提交链排在你面前；看清了说「完成」才合进 main，不合意随时打回。",
      },
    ],
  },
  features: {
    title: "三大支柱",
    subtitle: "不堆砌平铺模块，只打穿「共同大脑 → 3 分钟可视化收成台 → 渐进不改烂」这条核心闭环。",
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
        tag: "01 · Living Context",
        title: "共同大脑：3+1 协同笔记 + /mcp 无损换手",
        text: "把需求、架构决策与跨轮记忆收在同一份本地共同大脑里，不再为切换编码工具反复复制背景。",
        points: [
          "3+1 原语笔记（doc 文档、base 多维库、canvas 白板、media 工程）基于 Loro CRDT 实时共编与 origin 审计",
          "本机 Streamable HTTP /mcp 直连 Claude Code、Codex、Antigravity 与内置运行时",
          "单据内嵌笔记正文与双向图谱，中途换环境也能无缝接续上下文",
        ],
      },
      {
        icon: "harvest" as IconName,
        tag: "02 · Visual Harvest",
        title: "3 分钟可视化收成台：看得懂才敢拍板",
        text: "每个并发分支干完不甩几千行裸 Diff，而是自动回写图文并茂的可视化收成单，3 分钟看清改了什么、靠什么证伪。",
        points: [
          "结构化交付凭据自动汇总 KPI 指标卡，拒绝万行裸日志轰炸",
          "内置 Before/After 对比滑杆与 SVG 架构/流程图，一眼看穿前后变化",
          "干净提交链、Diff 与冲突预检同屏呈现，确认后再合入 main 或提 PR",
        ],
      },
      {
        icon: "branch" as IconName,
        tag: "03 · Progressive Control",
        title: "渐进不改烂：BYO 零抽成 + 分田安全笼",
        text: "用原生速度与渐进秩序驯服高并发 AI：你只用本机已有订阅，项目却不会在 AI 狂飙时被改烂。",
        points: [
          "Rust + GPUI 全原生体验，127.0.0.1 本机数据主权，BYO 本机已登录环境零抽成",
          "每单独占分支与 git worktree（最多 6 路并发，每仓默认 3 路），排不上自动入队",
          "窄切片验收标准、每日预算额度护栏与零模型巡查，守住主分支稳定线",
        ],
      },
    ],
  },
  runtimes: {
    title: "你的农机 · BYO 零抽成",
    text: "帮工开的是你电脑上装好、登录好的编码环境（Claude Code、Codex、Antigravity 等），由 oar 统一驱动、零云端抽成，每台的额度和花费都看得见。VibeValley 也自带一台，只需一把 DeepSeek 密钥。",
    own: "VibeValley 自带",
  },
  devices: {
    title: "Mac 原生工作台与极简配套端",
    text: "在 Rust + GPUI 原生 Mac 应用里照看纸雕院落、共同大脑、可视化收成台与内置 libghostty-vt 终端；需要出门时，可开启受认证的 Tailscale / 局域网远程门配对原生移动应用，或接通微信、飞书与 QQ 收发汇报。",
    note: "服务端（vibevalley-server）与客户端天然解耦，既可内嵌在 Mac 应用里零延迟启动，也能独立运行为个人中枢服务器。",
    shot: "Mac 原生应用里的纸雕农场与工作台导航",
  },
  screens: {
    title: "看看农场",
    items: [
      { image: "native-farm", caption: "Mac 上的 3D 纸雕农场：9 块庭院田地与昼夜光影，平静感知全局进度" },
      { image: "native-workbench", caption: "工作台与收成台：工单看板、状态流转与 3 分钟交付验收" },
      { image: "native-chat", caption: "频道与工单话题：主助手、/mcp 执行会话与实时流输出" },
      { image: "native-notes", caption: "共同大脑 3+1 协同笔记：块级文档、多维库、画布与双向链接图谱" },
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
