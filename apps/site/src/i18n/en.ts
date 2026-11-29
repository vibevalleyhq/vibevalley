import type { Copy } from "./zh";

const contribute = {
  title: "How to contribute",
  ideaTitle: "Idea-first — no code PR needed",
  ideaText:
    "Have an idea or workflow pain point? Open an Issue on GitHub directly. Ideas aligned with VibeValley's direction are built with the maintainer's own tokens, and you'll be credited in the README's Idea Contributors list.",
  forkTitle: "Different direction or platform? Fork away",
  forkText:
    "If you want different trade-offs—or want to pair the cross-platform Rust server and @vibevalley/protocol with a Windows or Linux client instead of apps/mac—you are welcome to fork under Apache 2.0.",
};

export const en: Copy = {
  lang: "en",
  home: "/en/",
  other: { label: "中文", href: "/", name: "中文" },
  title: "VibeValley · 码农场物语",
  description:
    "A native macOS personal context & coding agent hub. Keep collaborative 3+1 notes, issues, channels, memory and Git worktrees together while Claude Code, Codex and Antigravity work on a 3D papercraft farm.",
  nav: { how: "How it plays", features: "What it does", screens: "The farm", start: "Get started", github: "GitHub" },
  hero: {
    name: "VibeValley",
    aka: "码农场物语",
    tagline: "Coding, like harvest time.",
    lead: "A native macOS personal context and coding agent hub, uniting notes, issues, channels and workspaces on a papercraft farm.",
    // A day on the farm, a line for each hour as the page goes down, rhyming in pairs.
    verses: {
      morning: ["Say one line", "at break of day;"],
      day: ["the helpers sow", "and weed away."],
      evening: ["At dusk, reports", "come in by rows;"],
      night: ["you sleep, and still", "the garden grows."],
    },
    primary: "View source on GitHub",
    secondary: "How it plays",
    hours: "Time of day",
    hour: { morning: "Dawn", day: "Day", evening: "Dusk", night: "Night" },
    scroll: "Scroll down",
  },
  parade: {
    title: "The helpers are off to work",
    text: "Seven little animals in four outfits. Every helper is a real coding agent on your machine: Claude Code, Codex, Antigravity, or the one VibeValley brings along.",
  },
  harvest: {
    title: ["Wake to a harvest,", "ripe and bright."],
    text: "Look over the commits, the diff, any clash in sight; bring it into main once it looks right.",
    card: {
      title: "Harvest",
      job: "clock-in: an endpoint listing check-ins",
      commits: "commits",
      files: "files",
      lines: "lines",
      clean: "no conflicts",
      take: "Bring it in",
    },
  },
  how: {
    title: "How a job grows",
    git: { branch: "vibevalley/issue-3", worktree: "its own worktree", commits: "commits", tests: "tests", merged: "into main" },
    steps: [
      {
        icon: "chat",
        title: "Say it",
        text: 'Tell the assistant: "Add an endpoint to clock-in that lists check-ins, with tests." Type it, or hold the button and say it.',
      },
      {
        icon: "seedling",
        title: "Sow it",
        text: "The assistant turns it into a ticket, picks a helper by its profile and gives it a branch and a worktree of its own in the project: seeds in an empty plot.",
      },
      {
        icon: "terminal",
        title: "Grow it",
        text: "The helper reads the code, edits files, runs the tests and commits. Its crop grows with its real progress: a sprout while it reads, leaves while it edits, wheat when it is done.",
      },
      {
        icon: "harvest",
        title: "Harvest it",
        text: "You look over the harvest: the commits, the diff, whether it would conflict. It merges into main only when you say done; if it conflicts, the helper sorts it out.",
      },
    ],
  },
  features: {
    title: "What it does",
    tally: {
      views: "views: the workbench and the papercraft farm",
      looks: "helpers: 7 animals × 4 outfits",
      plots: "courtyard plots, 6 active at once (3 per repo by default)",
      achievements: "achievements",
      games: "games on the farm phone",
      connectors: "chat apps to work from: WeChat, Feishu, QQ",
    },
    items: [
      {
        icon: "book",
        title: "Personal context first, no heavy orchestration",
        text: "Modern coding models and CLI agents already reason well—VibeValley focuses on keeping your personal context unified: 3+1 collaborative notes (doc, base, canvas, media) powered by Loro CRDT, issues with embedded note bodies, backlinks and persistent memory.",
      },
      {
        icon: "branch",
        title: "Isolated plots, out of each other\u2019s way",
        text: "Up to 6 helpers run at once (3 per repo by default), each in its own branch and Git worktree across 9 courtyard plots that visualize live progress and unlockable beds.",
      },
      {
        icon: "checklist",
        title: "Structured delivery receipts, you hold the gate",
        text: "Inspect commits, diffs, conflicts and delivery receipts before merging or opening a PR. Break larger goals into dependency-linked child issues and review each stage.",
      },
      {
        icon: "history",
        title: "Full round traces and persistent memory",
        text: "Every issue keeps round-by-round session trajectories, tool calls and telemetry. Reopen anytime to answer pending questions or pick up with retained project memory.",
      },
      {
        icon: "layout",
        title: "Native workbench and 3D papercraft farm",
        text: "A Linear-style native workbench with boards, collaborative notes, built-in PTY terminal and diff viewer, paired with a Rust wgpu 3D Papertrails courtyard projected from the same server state.",
      },
      {
        icon: "message",
        title: "Channels and WeChat / Feishu / QQ",
        text: "Talk to the assistant or step into any helper\u2019s thread inside farm chat, or connect WeChat, Feishu or QQ to dispatch work and read reports from chat.",
      },
      {
        icon: "spark",
        title: "C/S-ready Rust core + mobile companion",
        text: "Cleanly separated Rust server (SQLite / PostgreSQL + 6-slice StateFeed) makes standalone Client/Server setups straightforward—enable the authenticated remote gate to pair the native mobile app and CLI.",
      },
      {
        icon: "home",
        title: "Local-first with low-overhead patrol",
        text: "Binds 127.0.0.1 by default with all state stored in ~/.vibevalley. Includes scheduled tasks, zero-model patrol checks, and per-runtime quotas and daily budgets.",
      },
    ],
  },
  runtimes: {
    title: "Your machines",
    text: "Helpers drive the coding agents installed and signed in on your machine, all through oar, with every quota and cost in sight. VibeValley brings one of its own too; all it needs is a DeepSeek key.",
    own: "VibeValley's own",
  },
  devices: {
    title: "Native Mac hub and C/S remote companion",
    text: "Tend the 3D papercraft farm, collaborative notes, issue board and integrated terminal in the native Mac app—or enable the authenticated Tailscale / LAN remote gate to triage inbox items and channels from the mobile app.",
    note: "Because vibevalley-server is cleanly decoupled from its clients, you can run it embedded in the Mac app or standalone as your personal context server.",
    shot: "The papercraft farm and workbench navigation in the native Mac app",
  },
  screens: {
    title: "The farm",
    items: [
      { image: "native-farm", caption: "The farm on Mac: 9 courtyard plots, helpers and day/night papercraft" },
      { image: "native-workbench", caption: "The workbench: issues waiting, in progress, in review and done" },
      { image: "native-chat", caption: "Channels, issue threads and live streaming output in the Mac workbench" },
      { image: "native-notes", caption: "3+1 collaborative notes: block docs, multi-view bases, canvas and backlinks" },
    ],
    open: "Open it large",
    close: "Close",
  },
  safety: {
    title: "Use at your own risk · 0.1–0.4 are unstable",
    text: "Helpers run locally with no permission prompts and no sandbox: they can execute any command on your machine. The server binds 127.0.0.1 by default—never expose it to the public internet, and only open trusted repositories.",
    wip: "Versions 0.1–0.4 are highly unstable with frequent breaking changes to schemas, storage formats and APIs (with no compatibility shims). Back up $VIBEVALLEY_HOME before upgrading; 0.5+ will stabilize.",
  },
  start: {
    title: "Get started",
    needs: "You need",
    list: [
      "An Apple silicon Mac running macOS 14 or later (server & CLI also run standalone)",
      "To build: Xcode with Swift 6, Rust, Zig and Vite+ (vp)",
      "To use helpers: install and sign in to Claude Code, Codex or Antigravity",
      "To use the built-in assistant & runtime: a DeepSeek API key",
    ],
    build: "Build the Mac app from source",
    more: "The app, DMG, update ZIP and release.json are written to apps/mac/dist. For full details,",
    readme: "read the README",
    copy: "Copy",
    copied: "Copied",
    contribute,
  },
  contribute,
  footer: {
    license: "Open source, Apache 2.0",
    top: "Back to top",
  },
  lost: {
    title: "Nothing grows here",
    text: "The page you were after is not on the farm: it may have moved, or it never was.",
    home: "Back to the farm",
  },
};
