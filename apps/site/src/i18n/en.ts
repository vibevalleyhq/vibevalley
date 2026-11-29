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
    "Coding, like harvest time. A shared brain and 3-minute visual harvest bench for your local AI coding squad—others generate faster; VibeValley keeps AI from breaking your repo.",
  nav: { how: "How it plays", features: "Three pillars", screens: "The farm", start: "Get started", github: "GitHub" },
  hero: {
    name: "VibeValley",
    aka: "码农场物语",
    tagline: "Coding, like harvest time.",
    lead: "A shared brain and 3-minute visual harvest bench for your local AI coding squad — others generate faster; VibeValley keeps AI from breaking your repo.",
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
    text: "Seven little animals in four outfits. Every helper is a real coding environment on your machine—Claude Code, Codex, Antigravity, or VibeValley's own—sharing one living context over /mcp for seamless mid-run handoffs.",
  },
  harvest: {
    title: ["Wake to a harvest,", "clear in 3 minutes."],
    text: "Skip the 2,000-line raw diff dump: review KPIs, a Before/After slider, an SVG flow diagram, and a clean commit chain—then bring it into main in 3 minutes.",
    card: {
      title: "Visual Harvest",
      job: "clock-in: list check-in records endpoint",
      badge: "3-min decision",
      commits: "commits",
      files: "files",
      lines: "lines",
      tests: "18/18 tests green",
      before: "Before",
      after: "After",
      beforeSummary: "no /clock-in · 0 tests",
      afterSummary: "3 ms · 18/18 green",
      sliderLabel: "Before / After comparison slider",
      diagramTitle: "SVG flow",
      diagramNodes: ["Note", "/mcp", "Worktree", "main"] as const,
      commitChain: ["feat: route", "test: 18/18", "receipt"] as const,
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
        title: "Write to the shared brain",
        text: 'Capture requirements in a 3+1 Doc/Base note, or tell the assistant: "Add an endpoint to clock-in that lists check-ins, with tests."',
      },
      {
        icon: "seedling",
        title: "Isolate & hand off",
        text: "The assistant turns it into an issue with its own branch and git worktree. Local CLIs read the living context over Streamable HTTP /mcp—switch environments mid-run without losing context.",
      },
      {
        icon: "terminal",
        title: "Calm progress",
        text: "The helper reads, edits, tests, and commits inside its own worktree. Crops on the papercraft farm grow with real progress: a sprout while reading, leaves while editing, wheat when ready.",
      },
      {
        icon: "harvest",
        title: "3-minute visual harvest",
        text: "Review the Visual Harvest receipt—KPIs, Before/After slider, SVG flow, and clean commit chain. It merges into main only when you approve, or goes back with notes.",
      },
    ],
  },
  features: {
    title: "Three pillars",
    subtitle: "Instead of a flat feature checklist, VibeValley locks down one loop: shared living context, a 3-minute visual harvest, and progressive control.",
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
        tag: "01 · Living Context",
        title: "Shared brain: 3+1 notes + /mcp seamless handoffs",
        text: "Keep specs, architecture decisions, and cross-round memory in one local living context so switching coding tools never loses the thread.",
        points: [
          "3+1 note primitives (doc, base, canvas, media) with Loro CRDT live co-editing and origin history",
          "Local Streamable HTTP /mcp connects Claude Code, Codex, Antigravity, and the built-in runtime",
          "Issues embed live notes and backlinks—hand off mid-run between environments with zero re-prompting",
        ],
      },
      {
        icon: "harvest",
        tag: "02 · Visual Harvest",
        title: "3-minute visual harvest bench: review with confidence",
        text: "Every branch returns a structured visual receipt instead of a wall of raw diffs, so you can verify and merge in under 3 minutes.",
        points: [
          "KPI summary cards distill commits, files, delta, and check results at a glance",
          "Built-in Before/After comparison slider and SVG flow diagrams make impact obvious",
          "Clean commit chain and conflict check side by side before merging to main or opening a PR",
        ],
      },
      {
        icon: "branch",
        tag: "03 · Progressive Control",
        title: "Never wreck the repo: BYO zero markup + isolated plots",
        text: "Native Rust speed and progressive guardrails tame parallel AI runs using the subscriptions you already pay for.",
        points: [
          "Native Rust + GPUI speed, 127.0.0.1 local data sovereignty, and BYO subscriptions with zero markup",
          "Dedicated branch and git worktree per issue (up to 6 concurrent, 3 per repo by default)",
          "Narrow-slice review criteria, daily budget caps, and zero-model patrol keep main clean",
        ],
      },
    ],
  },
  runtimes: {
    title: "Your machines · BYO, zero markup",
    text: "Helpers drive the coding environments already signed in on your machine—Claude Code, Codex, Antigravity—through oar with live quota and budget guardrails and zero cloud markup. VibeValley brings one of its own too; all it needs is a DeepSeek key.",
    own: "VibeValley's own",
  },
  devices: {
    title: "Native Mac hub and decoupled C/S companions",
    text: "Tend the 3D papercraft farm, living notes, visual harvest bench, and built-in libghostty-vt terminal in the native Mac app—or enable the authenticated Tailscale / LAN remote gate to triage inbox items and channels from mobile or WeChat / Feishu / QQ.",
    note: "Because vibevalley-server is cleanly decoupled from its clients, you can run it embedded in the Mac app or standalone as your personal context server.",
    shot: "The papercraft farm and workbench navigation in the native Mac app",
  },
  screens: {
    title: "The farm",
    items: [
      { image: "native-farm", caption: "The 3D papercraft farm on Mac: 9 courtyard plots and day/night ambient telemetry" },
      { image: "native-workbench", caption: "Workbench & harvest bench: issue board, review gates, and 3-minute receipts" },
      { image: "native-chat", caption: "Channels & issue threads: assistant, /mcp helper runs, and live streaming output" },
      { image: "native-notes", caption: "Living Context 3+1 notes: block docs, multi-view bases, canvas, and backlink graph" },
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
