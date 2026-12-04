// Written by `vpx scripts/gen/i18n.ts gen` from crates/i18n/locales: do not edit.

/** Each language's catalogs by namespace. */
export const catalogs = {
  zh: {
    shared: {
      action: {
        run_command: "跑命令",
        read_file: "读文件",
        edit_file: "改文件",
        search: "搜索",
        web: "查网页",
        mcp: "调 MCP 工具",
        wait: "等待",
        other: "用工具",
        thinking: "思考",
        speaking_text: "写汇报",
        none: "",
      },
      outcome: { completed: "已完成", failed: "未通过", interrupted: "已中断" },
      status: { backlog: "需求池", todo: "待办", in_progress: "进行中", in_review: "待验收", done: "已完成", canceled: "已取消" },
      scope: { all: "全部", active: "活跃", backlog: "需求池", review: "待验收", closed: "已关闭" },
      priority: { urgent: "紧急", high: "高", medium: "普通", low: "低" },
      deliverable: { change: "改动，合进仓库", branch: "改动，分支留着不合", answer: "结论，只查不改代码", pull_request: "提交 PR/MR" },
      delivered: { merged: "合进了主分支", pull_request: "PR 合进去了", kept: "分支留着没合", none: "没有改动要合", submitted: "已提交 PR/MR" },
      canceled: { dismissed: "取消了", lost: "干活的目录丢了" },
      doneWith: "已完成，{what}",
      canceledFor: "已取消，{why}",
      stage: {
        draft: "草稿",
        queued: "排队",
        working: "执行中",
        asking: "等你回答",
        reviewing: "等你验收",
        stuck: "卡住了",
        done: "已完成",
        canceled: "已取消",
      },
      stuck: { conflict: "有冲突", failed: "没做成", interrupted: "停在半路", quiet: "没动静" },
      act: {
        start: "开始执行",
        answer: "回复",
        reject: "打回",
        complete: "完成",
        acknowledge: "确认已知",
        resolve: "解决冲突",
        resume: "继续执行",
        cure: "继续修复",
        tell: "补充说明",
        stop: "停止本轮",
        close: "取消",
        reopen: "重开",
      },
      phase: {
        quiet: "{what}（已经 {span}没动静了）",
        done: "这一轮做完了，等你看{conflict}",
        failed: "这一轮没做成",
        resting: "歇着（上一轮{last}）{conflict}",
        rested: "歇着{conflict}",
        conflict: "，合进 {base} 会冲突（{files}）",
        working: "在{action}",
        workingOn: "在{action}：{label}",
        retrying: "{what}（模型调用失败，在重试第 {attempt} 次）",
        retryingOf: "{what}（模型调用失败，在重试第 {attempt}/{of} 次）",
      },
      order: { invalid: "不是有效的顺序键", unordered: "顺序键 {a} 不在 {b} 前面" },
      greeting: "来啦！今天想种点什么？",
      seconds: "{n} 秒",
      minutes: "{n} 分钟",
      join: { labeled: "{label}：{text}", aside: "{text}（{aside}）", sentence: "{text}。", separator: "、" },
      repoHealth: { on_track: "正常推进", at_risk: "存在风险", off_track: "进度偏离" },
      repoHealthReason: {
        stuck_issues: "存在卡住待处理的工单",
        failed_checks: "项目检查未通过",
        overdue_issues: "存在已逾期工单",
        asking_user: "有工单正等待你的回答",
        blocked_issues: "存在前置阻塞工单",
        no_active_progress: "有未关闭工单但暂无推进中任务",
        stale_activity: "近期长时间无提交",
        healthy: "推进正常",
      },
    },
    "web.agent": {
      newName: "新的 {runtime}",
      noProfiles: "问不到服务端的角色：",
      noRuntimes: "读不到环境：{why}",
      loading: "读取配置…",
      noSuch: "没有这份角色。",
      backToAll: "回到全部角色",
      unnamedAgent: "无名 agent",
      unnamed: "未命名角色",
      all: "全部角色",
      isNew: "新的",
      unsaved: "没保存",
      saved: "已保存",
      discard: "放弃改动",
      talk: "私聊",
      saving: "保存中…",
      create: "捏好了，保存",
      save: "保存",
      runsLink: "查看轨迹",
      remove: "删除",
      removeWhich: "删掉 {name}？",
      fine: "配置没问题，可以派活。",
      problems: "派不出去的原因",
      cannot: "派不出去：",
      random: "随机一个",
      avatar: "角色头像",
      avatarHint: "在工作台与频道里展示这个头像；留空时显示农场里的小动物。",
      avatarAnimal: "默认小动物",
      avatarLabels: {
        orchestrator: "全能主助手",
        fullstack: "全栈工程师",
        architect: "系统架构师",
        frontend: "前端工程师",
        backend: "后端工程师",
        reviewer: "代码审查员",
        tester: "测试工程师",
        designer: "UI/UX 设计师",
        product: "产品经理",
        scout: "技术调研员",
        docs: "技术文档师",
        pages: "数据看板师",
        slides: "演示汇报师",
        collector: "素材收集员",
      },
      looksAs: "在农场里是",
      looksHint: "只是长相：同一个环境可以是不同的动物。",
      wears: "穿什么",
      tab: { who: "身份", runtime: "能力", persona: "人设", skills: "技能", tools: "工具", env: "环境", memory: "记忆" },
      tabs: "角色的",
      name: "名字",
      nameTip: "主助手和字幕里都叫这个名字，说话时也可以直接点名。",
      nameTaken: "已经有同名的 agent 了",
      duty: "职责",
      dutyTip: "一句话。主助手挑人时会读。",
      roleHint: "比如：写接口、改 server、跑 Go 测试",
      tags: "适合的活",
      tagsTip: "用户的话里出现这些词，主助手选「自动」时就优先派它。回车添加。",
      tagsHint: "前端、测试、文档…",
      enabled: "启用",
      enabledHint: "停用后主助手不会派它，名字点到也会拒绝。",
      voice: "播报音色",
      voiceTip: "在频道开启「听汇报」时，按此音色顺序朗读这个执行会话的汇报；留空则静默跳过。",
      voiceNone: "不使用音色",
      voiceNoSpeech: "还没有配置语音合成（Speech）连接，去",
      voiceSettingsLink: "语音与通话",
      voiceSettingsAfter: "配好后再选音色。",
      workdir: "默认仓库",
      workdirTip: "项目根目录（VIBEVALLEY_WORK_ROOT）下的一个文件夹。主助手派活没说仓库时用它；留空时派活必须说在哪个仓库。",
      workdirHint: "比如 clock-in",
      env: "环境变量",
      envHint: "叠加在环境设置的环境变量之上。",
      machine: "环境",
      machineTip: "换环境会清掉模型和推理强度；长相（动物和衣服）不变。",
      runtimePinned: "这是 {runtime} 的默认队友，绑定环境不可更改。",
      readingMachines: "读取环境…",
      available: "可用",
      disabled: "已停用",
      checking: "检测中…",
      notHere: "这台机器上没有",
      model: "模型",
      noModels: "这个环境现在报不出模型列表。",
      loadingModels: "正在探测这个环境的模型列表…",
      refreshModels: "重新探测模型",
      modelLevels: "{name}（{n} 档推理）",
      effort: "推理强度",
      effortDefault: "默认由环境决定。",
      defaultEffort: "默认",
      can: "{runtime} 能做什么",
      steer: "能在干活时接话（steer）",
      noSteer: "干活时不能插话，话会排到这一轮之后",
      inProcess: "· 跑在 server 进程里（Node SDK）",
      ownProcess: "· 作为单独的命令行进程运行",
      refuses: "不接受 ",
      colon: "：",
      persona: {
        append: { label: "追加到系统提示", detail: "保留环境自带的工作方式，在后面加上人设。大多数情况选这个。" },
        replace: { label: "替换系统提示", detail: "整段换掉环境自带的系统提示。只有你清楚自己在做什么时才用。" },
        prompt: { label: "写进工单开头", detail: "每个工单前面加上人设。所有环境都能用，但会被长对话冲淡。" },
      },
      personaLabel: "人设",
      personaTip: "它是谁、怎么干活、什么不做。会按下面的方式交给环境。",
      personaHint: "你是一个谨慎的后端工程师。先读懂现有代码再动手……",
      personaMode: "交给环境的方式",
      library: "技能库",
      libraryTip: "选中的技能跟人设一起交给执行会话，每个技能一节。",
      manageLibrary: "管理技能库",
      ownSkills: "{runtime} 自己装的技能",
      ownSkillsTip: "环境自己报告的，在这台机器上已经能用，不用在这里勾。",
      mcp: "MCP 服务器",
      mcpHint: "派出执行会话时自动注入的 MCP 服务。",
      removeNamed: "删除 {name}",
      mcpKind: "MCP 的种类",
      mcpName: "MCP 名字",
      mcpTarget: "MCP 命令或地址",
      add: "添加",
      disallowed: "禁用的工具",
      disallowedHint: "这些工具这个 agent 不能用。下面环境报告的工具点一下就能加进来。",
      disallowedExample: "比如 WebSearch",
      ownMcp: "{runtime} 自己连的 MCP",
      ownMcpTip: "环境自己报告的，和上面加的叠在一起。",
      toolsets: "能力集",
      toolsetsTip: "控制这个角色能调用哪些农场内建工具（服务端也会按角色权限兜底校验）。",
      toolset: {
        issue: "工单",
        session: "执行会话",
        channel: "频道消息",
        repo: "仓库",
        cron: "定时任务",
        resource: "资源读取",
        memory: "记忆",
        media: "媒体",
        library: "资料库",
        note: "笔记",
      },
      unreported: "这个环境不报告这一项。",
      none: "没有。",
      role: { orchestrator: "主助手", worker: "执行角色" },
      mode: {
        managed: "本机调度",
        external: "外部接入",
        externalNotice: "这是外部接入的编码队友（{code}），不会自动派进 VibeValley 执行队列；可直接作为工单负责人或笔记协作者。",
      },
      templates: {
        title: "模板",
        intro:
          "每个模板是一份 agent 的配方：角色、职责、人设、推荐的环境和长相。装一份就多一份角色，同一个模板能装好几份；装好的随便改，模板出了新版本，角色页会提示更新。",
        open: "模板库",
        openLine: "主助手与执行角色的配方，挑着装",
        folder: "模板文件夹",
        folderHint: "本机上一个模板文件夹的路径（里面有 agent.json）",
        add: "加进来",
        added: "模板「{name}」加进来了，还没装",
        onServer: "跑在内置环境",
        notHere: "写给 {runtime}，这台机器上没有：装上以后在角色里换一个环境",
        noPersona: "没写人设。",
        addedHere: " · 本机加进来的",
        skill: "技能「{name}」：{description}",
        fold: "收起",
        removeAsk: "删除模板「{name}」？",
        from: "来自模板「{name}」第 {version} 版",
        update: "照模板更新到第 {version} 版",
        updateHint: "用模板的新版本盖掉职责、适合的活、人设和交给环境的方式；名字、长相、环境、模型和环境变量不动。",
        updated: "照模板更新好了",
        galleryTitle: "开箱即用的模板",
        galleryIntro: "按分工挑一份模板：自带风格、人设与技能，一键采用即可派活。",
        showGallery: "展开模板",
        hideGallery: "收起模板",
        adopt: "一键采用",
        adopted: "已采用 {n}",
        adoptedToast: "已采用「{name}」",
        willUse: "将用 {runtime}",
        style: "风格 · {style}",
        preview: "人设",
        category: { all: "全部", engineering: "研发工程", product: "产品设计", research: "调研文档", orchestration: "主助手" },
      },
      orchestrator: {
        newName: "新的主助手",
        intro:
          "主助手常驻、带队、自己不干活：听你说要做什么，派执行会话去做，盯紧进度，转告结果。它跑在 VibeValley 自己的 agent 上，有自己的私聊、记忆和轨迹；把频道交给它照看，在那个频道里说话就是它回答。",
        page: "它的记忆与语音",
        nameTip: "频道里叫这个名字；别人用 @它的角色 id 叫它。",
        model: "模型",
        modelTip: "DeepSeek 的模型，留空用默认的。",
        modelHint: "deepseek-v4-flash",
        dutyTip: "一句话：它专管什么。",
        personaTip: "它是谁、怎么说话、专管什么，接在主助手的提示后面。",
        personaHint: "你专管 clock-in 这个仓库，先看测试再派活……",
        look: "长相",
      },
      list: {
        filterLabel: "按类型筛选",
        all: "全部",
        orchestrators: "主助手",
        helpers: "执行角色",
        search: "搜索角色",
        searchHint: "搜编号、名字、职责、环境、标签…",
        make: "新建执行角色",
        makeOrchestrator: "新建主助手",
        orchestratorLine: "专职统筹：拆解任务、分配执行、跟踪进度、汇总结果。",
        orchestratorSummary: "常驻带队",
        alwaysOn: "主助手常驻，不能停用",
        defaultBadge: "默认",
        disabledBadge: "已停用",
        disable: "停用",
        enable: "启用",
        toggle: "{act} {name}",
        emptySearch: "没有符合条件的角色。",
        clearFilter: "清掉筛选",
      },
      runtimeDefault: "环境默认",
      runtimeDefaultModel: "环境默认（{model}）",
      noEffort: "这个模型没有推理强度可选。",
      noEffortModel: "{model}没有推理强度可选。",
      targetMachine: "执行机器",
      targetMachineTip: "将此角色固定到某台执行机器，或保持「自动」由总控端优先调度本机或在线机器。",
      targetMachineAuto: "自动（优先本机或在线）",
      targetMachineOffline: "{name}（离线）",
      targetMachineDraining: "{name}（排空中）",
      selector: { ready: "就绪", warn: "提醒", error: "不可用", checking: "检测中…", fix: "去设置" },
    },
    "web.audio": {
      title: "音频工作台",
      notice:
        "请求可能产生费用。取消只停止本机等待，不代表厂商停止计费。结果未知时不会自动重新提交。生成音频每个文件最多 512 MB；超过 25 MiB 的结果保存在仅你可访问的 Media 存储中，与上传输入共用 2 GiB 配额，不能发布到频道。",
      configure: "请先在 AI 服务中配置这项用途。",
      refresh: "刷新账号与配置",
      account: "音色账号",
      chooseAccount: "选择账号",
      voices: "账号音色",
      voice: "音色",
      chooseVoice: "选择音色",
      first: "首页 / 刷新",
      next: "下一页",
      emptyVoices: "此账号没有返回音色。",
      queryVoice: "在本页查找音色",
      queryHint: "按名称或 ID 筛选此账号的当前页，更多音色请翻页。厂商不支持单个音色查询与删除。",
      speakerTitle: "多人语音",
      speakerHint:
        "最多为五位说话人选择配置账号的音色，再按顺序添加对话（合计不超过 10,000 字符）。说话人 ID 不能重复，只能包含英文字母、数字、下划线或连字符。",
      speaker: "说话人 ID",
      addSpeaker: "添加说话人",
      remove: "移除",
      dialogue: "对话",
      addTurn: "添加对话段",
      text: "文字",
      generate: "生成对话音频",
      designTitle: "设计音色",
      instructions: "音色描述",
      previewText: "试听文字",
      preview: "生成试听",
      designHint:
        "生成试听不会保存可复用音色。试听后，需明确选择保存到原账号。只有不超过 30 秒、10 MB 的 WAV、MP3 或 FLAC 试听可保存为音色；更长的试听只能下载。",
      voiceName: "可复用音色名称",
      saveVoice: "保存可复用音色",
      savedVoice: "已保存音色：{voice}",
      cloneTitle: "克隆声音样本",
      cloneHint: "只能使用你本人或已获得克隆许可的声音：WAV、MP3、M4A 或 FLAC，不超过 30 秒、10 MB。授权绑定当前文件和账号版本；换文件或账号后需要重新授权。",
      consent: "我有权使用这份声音，并授权将此文件上传到所选账号用于本次请求。",
      clone: "创建可复用音色",
      transcriptionTitle: "长音频转写",
      transcriptionHint:
        "将最长一小时的音频上传到独立配置的转写账号。异步模式等待远端任务；流式模式即时保存收到的文字和说话人分段。离开页面不会取消已保存的任务。只有完整结束才是最终结果；中断的流保留部分内容，不会自动重连或重新提交。",
      execution: "执行方式",
      executionHint: "仅说话人分离模型及其支持的快照版本可使用流式模式。",
      executionAsync: "异步任务",
      executionStreaming: "流式文字与说话人",
      partialTitle: "部分转写",
      partialTranscript: "部分转写——并非完整结果。",
      savePartialTranscript: "将部分转写保存为笔记",
      chooseFile: "选一个音频文件",
      copyTranscript: "复制转写",
      copyPartialTranscript: "复制部分转写",
      usageAudioSeconds: "输入音频：{value} 秒",
      input: "音频文件",
      transcribe: "开始转写",
      timeline: "说话人时间轴",
      noTimestamps: "厂商没有返回带时间戳的分段。",
      saveTranscript: "将转写保存为笔记",
      openTranscript: "打开已保存的转写笔记",
      downloadAudio: "下载音频",
      history: "音频任务",
      empty: "还没有音频任务。",
      pending: "请求已固定。再次查询沿用同一 ID 和账号，不会新建请求。",
      check: "查询原请求",
      new: "新建请求",
      newAsk: "要发起另一笔请求吗？原请求仍可能完成并产生费用。",
      uploading: "正在将所选音频上传到本机服务端…",
      stopUpload: "停止上传",
      format: "音频格式",
      transcript: "转写结果",
      diarize: "识别说话人",
      resume: "继续查询原远端任务",
      cleanupPreview: "预览远端文件清理",
      cleanup: "重试清理远端文件",
      cleanupAsk: "要删除预览中列出的远端输入文件吗？此操作不会重新生成音频或改变已保存结果。",
      flashTitle: "Flash 实时播放",
      flashNotice:
        "明确开始后，边生成边播放收到的 PCM 音频。仅支持 Flash，完整结果保存为 WAV，最多缓冲五秒播放。停止、离开页面或切换设备都会关闭流，不能重连，厂商仍可能计费。",
      flashStart: "开始生成并播放",
      flashStop: "停止播放和本机任务",
      flashDraining: "音频流已完整接收，正在播完缓冲内容…",
      metadataFile: "从已保存音频测得",
      metadataProvider: "厂商报告",
      metadataRate: "{value} Hz",
      metadataDuration: "{value} 秒",
      metadataChannels: "{value} 声道",
      metadataBits: "{value} 位",
      usageCharacters: "输入字符：{value}",
      usagePrompt: "提示词 token：{value}",
      usageCompletion: "生成 token：{value}",
      usageTotal: "总 token：{value}",
      unknownSpeaker: "未标注说话人",
    },
    "web.base": {
      route: { missing: "这个页面不存在", invalid: "这个地址无效", home: "返回应用" },
      place: {
        dashboard: { label: "总览", hint: "个人名片、活跃会话、待办摘要与运行记录" },
        chat: { label: "频道", hint: "频道与话题" },
        issues: { label: "工单", hint: "每张工单从记下到完成" },
        workspace: { hint: "管理仓库与项目", name: "项目" },
        code: { label: "代码", hint: "审阅 Diff、翻看提交历史与阅读源码" },
        content: { label: "笔记", hint: "块文档、自由画布、多维库与媒体记录" },
        farm: { label: "农场", hint: "3D 纸雕农场与院落现场" },
        runtimes: { label: "环境", hint: "本机与远端已安装的编码环境" },
        team: { label: "队友", hint: "队友角色与能力模板" },
        settings: { label: "设置", hint: "个人资料、通用与外观、模型与环境、MCP 接入、语音与连接、数据与关于" },
      },
      dashboard: {
        title: "总览仪表盘",
        tabsLabel: "仪表盘视图",
        tab: { overview: "概览", retro: "复盘", runs: "运行记录" },
        retro: {
          title: "工单周期与复盘",
          subtitle: "当前窗口共 {n} 张工单",
          windowLabel: "复盘时间窗口",
          window: { "7d": "7 天", "14d": "14 天", "30d": "30 天", all: "全部" },
          copyReport: "复制复盘 Markdown 报告",
          copiedReport: "已复制复盘报告",
          copiedToast: "复盘 Markdown 报告已复制到剪贴板",
          retry: "重试",
          empty: "这个时间窗口内暂无工单记录。",
          kpi: {
            throughput: "完成与取消",
            throughputSub: "完成 {done} · 取消 {canceled} · 进行中 {open}",
            completionRate: "完成率 {pct}%",
            cycleTime: "总周期（创建 → 关闭）",
            reviewWait: "等待验收（排队 → 验收）",
            medianP90: "中位 {median} · P90 {p90}",
            samples: "{n} 条样本",
            dueSla: "按期交付",
            dueSub: "按期 {onTime} · 逾期 {overdue} · 未设截止 {noDue}",
            rework: "打回返工",
            reworkSub: "{issues} 张工单 · {findings} 条问题（未解决 {unresolved}）",
          },
          breakdown: {
            byRepo: "按仓库分布",
            byTag: "按标签分布",
            byAgent: "按角色分布",
            empty: "当前窗口内暂无分布数据。",
            bucketMeta: "{done} 完成 · {rework} 返工 · {overdue} 逾期",
            showAll: "展开全部 {n} 项",
            showLess: "收起",
            medianShort: "中位 {median}",
            noRepo: "未关联仓库",
            untagged: "无标签",
            unassigned: "未指派",
          },
          overdue: { title: "逾期工单", empty: "当前窗口内没有逾期工单。", issue: "工单", status: "状态", owner: "仓库 / 角色", delay: "逾期时长" },
          rework: {
            title: "返工与验收问题",
            empty: "当前窗口内没有打回返工记录。",
            issue: "工单",
            status: "状态",
            owner: "仓库 / 角色",
            findings: "问题数",
            unresolved: "{n} 未解决",
            allResolved: "已全部解决",
          },
          markdown: {
            heading: "工单复盘报告（{window}）",
            summary: "核心指标",
            throughputLine: "吞吐：完成 {done}，取消 {canceled}，进行中 {open}（共 {total} 张）",
            cycleLine: "总周期（创建 → 关闭）：中位 {median}，P90 {p90}（{n} 条样本）",
            reviewLine: "等待验收（排队 → 验收）：中位 {median}，P90 {p90}（{n} 条样本）",
            dueLine: "按期率：{onTimeRate}（按期 {onTime}，逾期 {overdue}，未设截止 {noDue}）",
            reworkLine: "返工率：{reworkRate}（{issues} 张工单，{findings} 条问题，未解决 {unresolved} 条）",
          },
        },
        stats: { working: "运行中会话", waiting: "等你回应", issues: "待办与进行中", review: "待验收" },
        pulse: {
          title: "活跃环境与执行脉搏",
          empty: "当前没有运行中的执行会话，随时去工单或频道里派活。",
          active: "{n} 个会话正在干活",
          openRuns: "查看全部运行记录",
        },
        pending: {
          title: "工作台待关注",
          waiting: "正在等你答复",
          inReview: "工单待验收",
          todo: "待办工单",
          zeroTitle: "全部处理完了",
          empty: "暂无需要立即处理的事项。",
          openIssues: "打开工单看板",
        },
        recent: { title: "最近运行记录", empty: "还没有运行记录。" },
        quick: { title: "快捷入口" },
      },
      link: { connecting: "连接中", open: "已连上", lost: "断了，重连中" },
      rail: "工作台",
      farm: "回农场",
      update: "更新",
      working: "运行中 · {n} 个执行会话",
      chips: {
        drop: "去掉 {v}",
        valueOf: "{k} 的值",
        removeKey: "删除 {k}",
        remove: "删除",
        name: "变量名",
        value: "变量的值",
        valueHint: "值",
        nameFirst: "先填变量名",
        add: "添加",
      },
      toasts: "提示",
      verb: { create: "创建", save: "保存", delete: "删除", cancel: "取消", dismiss: "忽略" },
      confirm: { final: "这一步撤不回来。" },
      runtime: "运行工具：{name}",
      user: "你",
      orchestrator: "主助手",
      unreachable: "暂时连不上服务端，请等它恢复后重试。",
      table: { empty: "暂无数据" },
      form: {
        invalid: "请检查这一项。",
        validationUnavailable: "暂时无法校验，输入已保留。",
        deliveryUnknown: "请求可能已送达，但还没收到确认。输入已保留，请先查看保存结果再决定是否重试。",
        asking: "在问服务端……",
        unreachable: "问不到服务端：{why}",
        none: "还没有",
        unset: "还没设",
        removeOnSave: "保存后移除",
        removeKey: "移除 {label}",
        keepKey: "不移除 {label}",
        undo: "撤销",
        keepEmpty: "不改就空着",
        save: "保存",
        reset: "恢复默认",
        remove: "删除",
        from: { settings: "存在设置里", config: "来自配置（vibevalley.yaml 或环境变量）" },
        inUse: "在用 {hint}（{from}）",
        fromOnly: "在用（{from}）",
        example: "比如：{value}",
      },
      time: {
        justNow: "刚刚",
        secondsAgo: "{s} 秒前",
        minutesAgo: "{m} 分钟前",
        hoursAgo: "{h} 小时前",
        daysAgo: "{d} 天前",
        monthsAgo: "{m} 个月前",
        yearsAgo: "{y} 年前",
        seconds: "{s} 秒",
        minutes: "{m} 分 {s} 秒",
        hours: "{h} 小时 {m} 分",
        round: { underMinute: "不到 1 分钟", minutes: "{m} 分钟", hours: "{h} 小时", days: "{d} 天" },
        tenths: "{s} 秒",
        today: "今天",
        yesterday: "昨天",
        clock: "{am, select, true {上午{hh}:{mm}} other {下午{hh}:{mm}}}",
        weekdays: { "0": "日", "1": "一", "2": "二", "3": "三", "4": "四", "5": "五", "6": "六" },
        monthDay: "{month}月{day}日",
        month: "{month}月",
        date: "{y} 年 {m} 月 {d} 日",
        day: "{m} 月 {d} 日 星期{weekday}",
      },
      money: { underCent: "不到 ¥0.01", about: "约 {yuan}", spent: "花了 {yuan}" },
      cast: {
        species: { bear: "熊", rabbit: "兔子", fox: "小狐狸", cat: "猫", owl: "猫头鹰", hedgehog: "刺猬", raccoon: "浣熊" },
        outfit: { farmer: "农夫", gardener: "园丁", rain: "雨衣", winter: "冬装" },
        pose: { idle: "待命", walk: "走过来", think: "琢磨", work: "干活", cheer: "做完", worry: "长虫了" },
      },
      reading: "在读……",
      write: "记下",
      secret: { hide: "藏起来", peek: "看一眼" },
      big: "{n} 万",
      file: { pdf: "PDF · 在新标签页里看", remove: "去掉 {name}" },
      lightbox: { label: "看图", prev: "上一张", next: "下一张", original: "打开原图", close: "关上" },
      shortcuts: {
        title: "快捷键",
        place: {
          everywhere: "到处",
          composer: "输入框",
          lists: "菜单和名单",
          issues: "工单",
          pictures: "看图",
          library: "媒体库",
          farm: "农场",
          desktop: "桌面版（系统全局）",
        },
        say: {
          undo: "撤销刚才的修改（提示还在时）",
          issueNext: "选下一张工单",
          issuePrev: "选上一张工单",
          issuePeek: "预览选中的工单",
          issueOpen: "打开选中的工单",
          issueStatus: "在详情里改状态",
          palette: "命令面板",
          switcher: "跳到频道、话题、私聊",
          sheet: "打开这张表",
          close: "关掉对话框、菜单、浮层",
          send: "发出去",
          newline: "换行",
          mention: "叫人",
          editLast: "改自己上一条（输入框空着时）",
          dropReply: "不回复那一条了",
          move: "上下挑",
          pick: "选中",
          flip: "上一张、下一张",
          tool: "拿起第几样农具",
          names: "按住写出院子里每样东西的名字",
          farmMenu: "放下农具，或打开菜单",
          debug: "调试台",
          voice: "跟主助手说话（在设置里能换）",
          command: "命令：建工单、让主助手记住、叫停、私聊",
          newIssue: "新建工单",
          libraryMove: "在素材之间挪",
          libraryLook: "全屏看选中的图",
          libraryRemove: "从库里拿掉选中的",
        },
      },
      rich: {
        copy: "复制",
        copied: "复制了",
        more: "展开",
        less: "收起",
        lines: "{n} 行",
        diagram: "图",
        diagramFailed: "这张图画不出来：{why}",
        longMore: "展开全文",
        longLess: "收起",
        expand: "放大查看",
        viewDiagram: "图表",
        viewSource: "源码",
        zoomIn: "放大",
        zoomOut: "缩小",
        zoomReset: "重置缩放",
      },
      compare: {
        title: "对比图",
        before: "改前",
        after: "改后",
        sideBySide: "并排",
        slider: "滑块",
        modeLabel: "对比视图模式",
        annotations: "标注",
        sliderPosition: "滑块位置",
        zoom: "放大查看 {label}",
        addAction: "添加对比图",
        dialogTitle: "插入对比图",
        titleLabel: "标题（可选）",
        titlePlaceholder: "例如：按钮对齐修复对比",
        pickHint: "点击选择或拖入图片",
        uploading: "上传中…",
        replace: "替换图片",
        clear: "移除图片",
        addAnnotation: "添加标注",
        annotationNote: "标注说明",
        annotationNotePlaceholder: "输入需要说明的改动或问题",
        removeAnnotation: "删除标注",
        sideLabel: "位置",
        sideBoth: "双侧",
        toneLabel: "类型",
        toneIssue: "问题",
        toneFixed: "已修复",
        toneNote: "说明",
        submit: "插入对比图",
        cancel: "取消",
        uploadFailed: "图片上传失败：{why}",
      },
      updateInstall: "立即更新",
      updateInstalling: "安装中",
      updateVerifying: "校验中",
      updateReadyOneClick: "v{next} 已就绪，点击查看更新并重启",
      updateReadyTitle: "新版本 v{next} 已就绪",
      updateReadyHint: "新版本已下载并校验完成，重启应用即可生效。",
      updateLaterOnQuit: "下次退出时更新",
      updateReleasePage: "查看完整发布说明",
      updateNotesTitle: "本次更新内容",
      intent: { timedOut: "等了太久没回音，可以重试", offline: "没连上 VibeValley，这一下没发出去" },
      pickTooLarge: "{name} 没加上：超过 512 MiB 了",
      openTerminal: "在这里打开终端",
      play: "播放",
      stop: "停止",
    },
    "web.channel": {
      tab: { chat: "频道", issues: "工单", crons: "定时任务" },
      defaultRepo: "默认仓库 {repo}",
      channels: "频道列表",
      defaultHint: "默认的频道：你、主助手和执行会话都在这儿",
      findHint: "在这个频道里找…",
      find: "在这个频道里找",
      findMessages: "找消息",
      settings: "频道设置",
      listenReports: "听汇报",
      listenReportsActive: "正在听汇报（点击关闭）",
      inChannel: "频道里的",
      empty: "{label} 还没人说话：跟主助手说一件要做的事。",
      sendToPeople: "发送消息至 {label}：主助手暂时回不了话，只有人能看到",
      starterTitle: "试试这样说",
      starterReview: "把今天的待验收工单列给我",
      starterFix: "新建一个修复登录超时的工单",
      starterWeekly: "总结本周进度",
      orchestratorUnavailable: "暂不可用：{why}",
      sendTo: "发送消息至 {label}",
      side: "频道与执行会话",
      channelsTitle: "频道",
      directsTitle: "私聊",
      newChannel: "创建频道",
      newChat: "新建频道或私聊",
      filter: { label: "筛选频道", all: "全部", group: "频道", direct: "私聊" },
      emptyPreview: "暂无消息",
      emptyList: "这里还没有频道",
      runsEntry: "查看执行会话",
      mood: { idle: "空闲", listening: "在线", thinking: "在想", speaking: "在说", unavailable: "不可用" },
      orchestrator: "主助手",
      nobodyOnIt: "现在没有执行会话在干，串还留着",
      replies: "{n} 条回复",
      thread: "话题",
      closeThread: "关上话题",
      threadEmpty: "话题里还没人说话。在这里说的话，它的执行会话会看到。",
      sayInThread: "在话题里说，{name}会看到",
      reply: "回复这个话题",
      dialog: {
        repoExample: "比如 clock-in",
        cancel: "取消",
        name: "名称",
        nameHint: "字母、数字、汉字、- 和 _，不超过 24 个字",
        nameExample: "例如 clock-in",
        description: "描述（可不填）",
        descriptionHint: "这个频道是做什么的？",
        repo: "默认仓库（可不填）",
        repoHint: "在这个频道里派活、没说仓库时，就在这个仓库里干",
        repoNone: "空着就没有：派活时主助手要问在哪个仓库",
        settingsOf: "# {name} 的设置",
        save: "保存",
      },
      issues: {
        emptyTitle: "还没有工单",
        empty: "这个频道里还没有工单。跟主助手说一件要做的事，它派活后工单列在这里。",
        openBoard: "打开工单看板",
        thread: "工单话题",
      },
      crons: {
        emptyTitle: "还没有定时任务",
        empty: "跟主助手说一句就能定，到点它会照做。",
        next: "下次 {next}",
        direct: "直接派 {agent}",
        byOrchestrator: "主助手定的",
        label: "定时任务「{name}」",
        on: "开着",
        off: "关着",
        removeWhich: "删掉定时任务「{name}」",
        removeAsk: "删除定时任务「{name}」？",
        approveWhich: "同意定时任务「{name}」",
        approve: "同意",
        refuseWhich: "忽略定时任务「{name}」",
        example: "每天九点跑一遍测试",
      },
      messages: {
        label: "消息",
        containingCount: "含「{text}」的消息 · {n} 条",
        start: "消息的开头",
        loadingOlder: "正在读取更早的消息…",
        older: "更早的消息",
        notFound: "没有找到",
        thinking: "在想…",
        typing: "正在输入…",
        foldDispatch: "收起派活",
        unfoldDispatch: "展开派活",
        user: "你",
        dispatch: "派活",
        spent: "这一轮花了 {spent}",
        unread: "{n} 条新",
        edited: "（已编辑）",
        deleted: "这条消息已删除",
        replyGone: "原消息已删除",
        pinned: "已置顶",
        newMessages: "新消息",
        searching: "在找…",
        inThread: "在 {address}",
        file: "文件 · {size}",
        reactedBy: "{names} 回应了 {emoji}",
        handedTo: "{names} 已收到",
        linked: "跳到 {where} 的第 {number} 条",
        newBelow: "有 {n} 条新消息",
        toLatest: "回到最新",
        roundFor: "{what} · {took}",
        sentTo: "派 {who} 去做",
        sending: "发送中…",
        notSent: "没发出去",
        retrySend: "再发一次",
        dropSend: "不发了",
        searchFailed: "没搜成：{why}",
        readFailed: "消息没读到：{why}，稍后再试",
      },
      tools: {
        label: "这条消息能做的",
        react: "回应",
        reply: "回复",
        thread: "开一个话题",
        pin: "置顶",
        unpin: "取消置顶",
        edit: "改",
        removeAsk: "删除这条消息？",
        pick: "选一个回应",
        editHint: "回车存下 · Esc 不改了",
      },
      pins: { open: "置顶的消息", title: "置顶", none: "这里还没有置顶的消息", failed: "置顶没读到：{why}" },
      members: { open: "成员", title: "成员", user: "你", none: "这里还没有执行会话", inChannel: "频道里的主助手" },
      composer: {
        notSent: "没发出去：{why}",
        who: "叫谁",
        mention: "叫人",
        stopHint: "叫主助手停下这一轮，派出去的执行会话照常干活",
        send: "发送",
        sendHint: "回车发送 · Shift+回车换行",
        replying: "回复 {name}",
        cancelReply: "不回复了",
        attach: "附上文件",
        uploadFailed: "没传上去：{why}",
        command: "命令",
        noteContext: "当前上下文：{title}",
        noteSlide: "第 {n} 页",
        noteSelected: "已选 {n} 个元素",
        clearContext: "移除本次附带的上下文",
        runningHint: "正在处理中，可直接补充说明或点击停止",
        dictateStart: "语音听写（ASR）",
        dictateStop: "停止语音输入",
        dictateConnecting: "正在连接语音…",
        dictateListening: "正在听写…",
        dictateFinishing: "识别中…",
        dictatePolishing: "润色中…",
        dictateRevertRaw: "还原原文",
      },
      manage: {
        name: "名称",
        category: "分组（可不填）",
        categoryHint: "侧栏里按分组列频道",
        members: "频道里的主助手",
        membersHint: "在频道里的主助手能看到这里没 @ 人的话和汇报；一个都不在，就要 @ 才有人接",
        notify: "提醒",
        notifyAll: "全部",
        notifyMentions: "只在有人 @你 时",
        notifyNone: "不提醒",
        notifyHint: "不提醒的不算未读、不进收件箱、不转到微信",
        archive: "归档",
        unarchive: "取消归档",
        archiveHint: "归档的频道不在侧栏里，消息和地址都还在",
        remove: "删除频道",
        removeSure: "确定删除",
        removeWill: "删除以后：",
        archivedTitle: "已归档",
        muted: "不提醒",
        mentionsOnly: "只 @",
      },
      threadList: {
        title: "这个频道的话题",
        none: "这个频道还没有串",
        archived: "已归档的话题（{n}）",
        rename: "给「{title}」改名",
        archive: "归档「{title}」",
        unarchive: "取消归档「{title}」",
        notify: "话题的提醒",
      },
      more: {
        label: "更多",
        copyLink: "复制链接",
        copied: "链接已复制",
        markUnread: "从这里标成未读",
        jump: "跳到这条",
        promoteIssue: "转为工单",
        saveNote: "存为笔记",
      },
      promote: {
        source: "来自 {where}",
        saveTitle: "将消息存为笔记",
        noteTitle: "标题",
        noteType: "类型",
        noteContent: "内容",
        noteSave: "保存笔记",
        noteSaved: "已存为「{title}」",
        noteNote: "存自 {where}",
        fallbackTitle: "第 {number} 条消息",
      },
      switcher: {
        open: "跳到…",
        title: "跳到频道、话题或私聊",
        hint: "输入名字；# 只找频道和话题，@ 只找私聊",
        none: "没有找到",
        direct: "私聊",
        newDirect: "开一个私聊",
      },
      farmSearch: {
        title: "全部搜索",
        hint: "找消息…",
        filters: "from:用户  in:#频道  has:file / image / link  before: / after:2026-10-01",
        none: "没有找到",
        searching: "在找…",
        failed: "没搜成：{why}",
      },
      direct: { pick: "和谁私聊", none: "还没有角色", open: "和{name}私聊", localAgents: "本地队友", localAgentReady: "就绪", localAgentWorking: "处理中" },
      emoji: { open: "表情", groups: { frequent: "常用", faces: "表情", hands: "手势", things: "东西", nature: "自然", signs: "符号" }, more: "更多表情" },
      media: {
        pdf: "PDF · 在新标签页里看",
        drop: "松手就传到这里",
        uploadingFile: "{name} {percent}%",
        keep: "留着 {name}",
        takeOff: "去掉 {name}",
        preview: "链接预览",
      },
      names: {
        issueThread: "工单话题",
        talkThread: "{who}的话题",
        thread: "话题",
        mention: { orchestrator: "@主助手", user: "@用户", everyone: "@所有人" },
        orchestratorNote: "派活、拆计划、问进度",
        everyone: "所有人",
        everyoneNote: "叫醒在场的每个执行会话",
        teammateNote: "{code} · 不在此频道",
        noteRef: "笔记",
      },
      noteWidth: "笔记的宽窄（拖动，双击回默认）",
      threadWidth: "话题的宽窄（拖动，双击回默认）",
      commands: {
        issue: { name: "记一个工单", args: "标题", note: "记进备选，在这个频道的仓库里", needs: "/issue 后面写工单的标题" },
        remember: { name: "让主助手记住", args: "一句话", note: "记进这里主助手的记忆", needs: "/remember 后面写要它记住的话" },
        stop: { name: "叫停主助手", args: "", note: "这里的主助手停下这一轮，派出去的执行会话照常干活", needs: "" },
        dm: { name: "私聊", args: "名字", note: "打开和这份角色的私聊", needs: "/dm 后面写角色的名字或 id" },
        imagegen: {
          name: "生图",
          args: "描述",
          note: "交给这里的主助手用 MOSS 画一张，画好发回这里",
          needs: "/imagegen 后面写想要的画面",
          nowhere: "先打开一个频道再生图",
          notReady: "生图还没设置好：{why}，回车去设置",
        },
        done: { issue: "记下了 #{n}", remember: "记下了", stop: "叫停了", imagegen: "交给主助手了，画好会发到这里" },
        skillArgs: "说明（可选）",
        skillNote: "用技能执行",
      },
      lacks: "回不了话：{why}",
      lacksFix: "去设置",
    },
    "web.code": {
      title: "代码",
      slot: {
        repo: "当前仓库",
        worktree: "当前工作树",
        branch: "当前分支",
        sync: "远端同步",
        mainWorktree: "主仓",
        detachedHead: "游离指针",
        noRepo: "未选择仓库",
        noWorktrees: "暂无工作树",
        noBranches: "没有匹配的分支",
        filterRepos: "过滤仓库…",
        filterBranches: "过滤分支…",
        fetch: "拉取远端",
        fetching: "正在拉取…",
        pull: "合并更新",
        pulling: "正在合并…",
        neverFetched: "尚未拉取",
        justNow: "刚刚",
        fetchedAgo: "{time}拉取",
      },
      tab: { changes: "变更", history: "历史", files: "文件" },
      filter: {
        changesPlaceholder: "过滤改动文件…",
        historyPlaceholder: "过滤提交记录…",
        filesPlaceholder: "按路径搜索源码文件…",
        all: "全部",
        modified: "修改",
        added: "新增",
        deleted: "删除",
        staged: "已暂存",
      },
      list: {
        changedFiles: "{n} 个改动文件",
        changedFileSingle: "1 个改动文件",
        noChanges: "工作区很干净",
        noChangesHint: "当前工作树没有未提交的改动。",
        noFilterMatches: "没有匹配的文件",
        noCommits: "暂无提交记录",
        noCommitMatches: "没有匹配的提交",
        loadingCommitFiles: "正在加载提交文件…",
        noFiles: "当前目录没有文件",
        searchResults: "找到 {n} 个文件",
        searchingFiles: "正在搜索文件…",
      },
      viewer: {
        unified: "统一视图",
        split: "并排对比",
        ignoreWhitespace: "忽略空白改动",
        wordWrap: "自动换行",
        viewSource: "查看完整源码",
        viewDiff: "查看改动",
        copiedPath: "已复制路径",
        viewOptions: "改动视图选项",
        emptyTitle: "选择一个文件开始审阅",
        emptyHint: "从左侧面板选择改动文件、历史提交或源码文件。",
        noRepoTitle: "尚未加载仓库",
        noRepoHint: "请先在项目页挂载仓库，或从顶部选择仓库。",
        nativeDiffHint: "正在使用原生改动视图展示 {path}",
        nativeCommitHint: "正在展示提交 {sha} 的改动",
        nativeFileHint: "正在使用原生源码阅读器展示 {path}",
      },
    },
    "web.connector": {
      connectors: {
        section: { label: "连接器" },
        label: { weixin: "微信", feishu: "飞书" },
        how: { weixin: "扫码登录，私聊机器人", feishu: "扫码自动建机器人", qq: "填 QQ 机器人的 AppID" },
        notes: {
          weixin: {
            "0": "只认扫码的那个微信：别人给这个机器人发的话进不来。",
            "1": "执行会话干完活，汇报马上发到微信上，不用等你先说话。微信偶尔不收时，汇报先攒着，隔一会儿再试（越隔越久，最多半小时），你下次说一句也会一起发过来（多了合成一条）。",
            "2": "用的是腾讯官方给机器人用的接口（和 OpenClaw 的微信插件一样）。",
          },
          feishu: {
            "0": "扫码后，飞书会替你建一个只属于你的机器人应用，不用去开放平台手动配。",
            "1": "建好后在飞书里找到这个机器人，私聊它发配对码：发了码的人就当作是你，只有这个人的话进得来。只收私聊，群里的不收。",
            "2": "飞书的机器人可以随时给你发消息，汇报不用等你先说话。",
          },
          qq: {
            "0": "QQ 没有扫码建机器人：先在 QQ 开放平台（q.qq.com）建一个机器人，打开「单聊」消息，把 AppID 和 AppSecret 填在这里。",
            "1": "用你自己的 QQ 加这个机器人，私聊它发配对码：发了码的人就当作是你。只收私聊。",
            "2": "QQ 只让机器人在你说话后的一小段时间里回复。过了时间的汇报先攒着，隔一会儿再试，你下次说一句就一起发过来。",
          },
        },
        always: "执行会话能在这台电脑上跑命令，所以只认你；回复时引用某条汇报，你的话会进那件活的工单话题。VibeValley 只往外连，不开端口。",
        state: {
          off: "没连接",
          waiting: "等你扫码",
          scanned: "已扫码，等手机确认",
          verify: "要输入手机上的数字",
          pairing: "等你发配对码",
          connected: "已连接",
          paused: "暂停中",
        },
        list: "连接器列表",
        intro: "在聊天软件里和主助手说话：派活、问进度、收汇报。",
        know: "要知道的",
        disconnect: "断开",
        weixinIntro: "用手机微信扫一个码，就能在微信里和主助手说话：派活、问进度，执行会话的汇报和提问也会发到微信上。",
        feishuIntro: "用手机飞书扫一个码，飞书会替你建一个机器人；在飞书里和它说话，就是和主助手说话。",
        scan: "{app}扫码登录",
        pairing: "机器人连上了。最后一步：用你自己的{app}，私聊这个机器人，发：",
        pairingNote: "发了这个码的人就当作是你：以后只有这个人的话进得来。码只能用一次。",
        user: "你",
        channel: "接在",
        since: "连上的时间",
        lastInbound: "上次收到你的话",
        pending: "等着发给你的",
        pendingCount: "{n} 条：你下次说话时一起发",
        noPending: "没有",
        paused: "登录过期了，{clock} 后再试；也可以断开重新连。",
        whichChannel: "接在哪个频道",
        qqIntro: "在 QQ 开放平台建一个机器人，打开单聊消息，把它的 AppID 和 AppSecret 填在这里。",
        qqPlatform: "打开 QQ 开放平台",
        secretHint: "只存在这台电脑的数据库里，不会再显示。",
        secret: "机器人密钥",
        connectQq: "连接 QQ 机器人",
        scanWith: "用手机{app}扫这个码。",
        scanned: "扫好了，在手机上点确认。",
        digits: "输入手机上显示的数字：",
        gettingQr: "在拿二维码……",
        qr: "{app}登录二维码",
        phoneDigits: "手机上的数字",
        ok: "确定",
        cannotScan: "扫不了？在手机上打开这个链接：",
        newCode: "换一个码",
      },
    },
    "web.devtools": {
      title: "开发者工具",
      tabs: { overview: "概览", routes: "路由", timeline: "时间线", trajectory: "轨迹", state: "状态与缓存", lab: "实验与覆盖", remote: "远程实例" },
      actions: {
        refresh: "刷新",
        autoRefresh: "自动刷新",
        pause: "暂停",
        resume: "继续",
        detach: "独立窗口打开",
        close: "关闭",
        clear: "清空",
        exportBundle: "导出诊断包",
        exporting: "正在导出…",
        copy: "复制",
        copied: "已复制",
        apply: "应用",
        reset: "重置",
        disconnect: "模拟断开",
        inspect: "检视画布元素",
        inspectCancel: "取消检视",
        jumpToSource: "跳转到源码",
        clearHighlight: "清除高亮",
        exportTrajectory: "导出评测包",
        jumpToTimeline: "跳至时间线",
        jumpToTrajectory: "跳至轨迹",
      },
      inspector: { title: "画布与界面检视", active: "检视模式已开启 — 点击主窗口任意元素或画布即可定位。", surface: "所在层", noSource: "未记录源码位置" },
      lanes: { all: "全部通道", coreApply: "Core::apply", bridgeRpc: "桥接 RPC", oarWire: "OAR 协议流", gpuiFrame: "GPUI 渲染帧" },
      overview: {
        channel: "发布通道",
        version: "版本",
        loopbackUrl: "本地地址",
        homePath: "宿主目录",
        workRoot: "空间目录",
        dbPath: "数据库",
        bundleMode: "构建模式",
        bootTime: "启动耗时",
        activeSessions: "活跃执行会话",
        activeClients: "活跃客户端",
        activeSubscriptions: "活跃订阅",
        latestSeq: "最新序号",
        lastFrameMs: "最近帧耗时",
        runtimes: "环境状态",
        installed: "已安装",
        notInstalled: "未安装",
        ready: "就绪",
        notReady: "未就绪",
        graph: "拓扑关系",
        clients: "客户端",
        sessions: "执行会话",
        watches: "监听切片",
        subscriptions: "订阅",
        bundleExported: "诊断包已导出至 {path}（已脱敏 {redacted} 处）",
      },
      routes: { searchPlaceholder: "筛选路由…", empty: "暂无路由状态。" },
      timeline: {
        searchPlaceholder: "搜索事件…",
        slowOnly: "仅看慢事件",
        slow: "慢",
        dropped: "已丢弃 {count} 条",
        empty: "暂无时间线事件。",
        durationUs: "{us} µs",
        correlationId: "关联 #{id}",
      },
      trajectory: {
        kind: { issueSession: "工单", workspaceChat: "项目对话", orchestrator: "主助手" },
        silentError: "静默错误",
        tokens: "Token 消耗",
        rawPayload: "原始载荷",
        truncated: "已截断（原 {bytes} B）",
        subagents: "子代理",
        subagentTree: "子代理调用树",
        allAgents: "全部代理",
        systemPrompt: "系统提示词",
        turns: "轮次",
        turnIndex: "第 {index} 轮",
        prompt: "输入提示",
        events: "事件",
        rawEntries: "原始帧",
        voyageRecords: "原始记录",
        emptyList: "暂无轨迹记录。",
        selectPrompt: "选择一条轨迹以查看各轮详情和原始帧。",
        exported: "已导出评测包至 {dir}",
        inspectCmd: "检视命令",
        replayCmd: "回放命令",
      },
      state: {
        seq: "状态序号",
        slices: "切片",
        watchers: "{count} 个监听者",
        counts: "实体计数",
        caches: "缓存统计",
        entries: "{count} 项",
        issues: "工单",
        sessions: "执行会话",
        channels: "频道",
        agents: "角色",
        repos: "仓库",
        notes: "笔记",
        inbox: "收件箱",
        mediaJobs: "媒体",
        emptyCaches: "暂无缓存统计。",
        collab: "Loro 协同与瞬态在场",
        emptyCollab: "暂无活跃协同笔记。",
        frontiers: "Frontiers 前沿",
        presence: "EphemeralStore 在场节点",
        noPeers: "暂无活跃在场节点",
        ttl: "有效 {ms}ms",
      },
      lab: {
        rpcDelayMs: "RPC 延迟 (ms)",
        sliceDelayMs: "切片延迟 (ms)",
        targetFilter: "目标过滤",
        targetFilterPlaceholder: "如 issue.* 或 slice:board",
        disconnectTopic: "模拟断开主题",
        disconnectTopicPlaceholder: "如 slice:board 或 channel.follow",
        applied: "覆盖配置已应用。",
        resetDone: "已恢复默认配置。",
        warning: "已启用故障注入，将影响当前进程内的所有视图。",
      },
      remote: {
        discover: "本机可调试实例",
        scan: "扫描",
        scanning: "扫描中…",
        emptyDiscover: "未发现可调试的 VibeValley 实例。请使用 --remote-debugging-port=<端口> 或 VIBEVALLEY_DEBUG_PORT=0 启动另一实例。",
        attach: "附加",
        attaching: "连接中…",
        disconnect: "断开",
        connected: "已连接",
        manualTitle: "手动连接",
        port: "端口",
        portPlaceholder: "如 9222",
        token: "令牌",
        tokenPlaceholder: "粘贴调试令牌…",
        connect: "连接",
        invalidPort: "请输入有效的 TCP 端口（1–65535）。",
        targets: "目标列表",
        emptyTargets: "远程实例未上报目标。",
        shellTitle: "远程外壳与快捷操作",
        route: "当前路由",
        theme: "主题",
        themeDark: "深色",
        themeLight: "浅色",
        viewport: "视口尺寸",
        navigate: "跳转",
        routePlaceholder: "如 /issues 或 /library",
        toggleTheme: "切换主题",
        resize: "调整尺寸",
        width: "宽度",
        height: "高度",
        captureShell: "截取窗口",
        captureWebView: "截取网页",
        capturing: "截图中…",
        screenshot: "实时截图",
        uiProbeTitle: "界面探针",
        testIdPlaceholder: "testID（精确）",
        textPlaceholder: "包含文字…",
        rolePlaceholder: "角色（如 link）",
        query: "查询",
        tree: "节点树",
        press: "触发点击",
        pressedFeedback: "已触发 {testId}",
        emptyUi: "未匹配到界面节点。",
        rpcTitle: "原始 VDP JSON-RPC",
        rpcMethod: "方法名",
        rpcMethodPlaceholder: "如 Shell.getState",
        rpcParams: "参数 (JSON)",
        rpcSend: "发送 RPC",
        invalidJson: "参数必须是合法的 JSON。",
        logsTitle: "事件与日志流",
        logsEnable: "开启日志流",
        logsDisable: "停止日志流",
        emptyLogs: "暂无远程事件记录。",
      },
      status: { loading: "加载中…", error: "加载开发者工具数据失败：{reason}", disabled: "服务端未启用开发者工具。", empty: "暂无数据。" },
    },
    "web.farm": {
      panel: { harvest: "收获{name}的地", helper: "{name} · 任务引导", sow: "播种 · 第 {plot} 块地", water: "给{name}浇水", shop: "田头小摊" },
      menu: { issues: "工单", repos: "仓库" },
      native: { close: "关闭", loading: "载入中…" },
      chat: {
        channels: "频道",
        enlarge: "放大对话窗口",
        fold: "收起对话",
        greeting:
          "这里是田头，你、助手和帮工都在这儿说话。跟我说一句要做的活，比如「让测试小吴跑一遍测试」。\n\n帮工来了以后，写 @w1 这样的名字就是直接叫它；每张工单下面挂着它的工单串。",
        send: "发送",
      },
      hud: {
        workbench: "工作台",
        dawn: "晨",
        noon: "昼",
        dusk: "暮",
        night: "夜",
        liftRoof: "掀顶",
        closeRoof: "合顶",
        resetCamera: "回正",
        village: "村落",
        town: "小镇",
        overview: "全景",
        phone: "手机",
        enter: "进入",
        backToYard: "返回庭院",
        shop: "小摊",
        coins: "{n} 金币",
        daily: "今日 {done}/{total}",
      },
      shop: {
        coins: "当前金币 {n}",
        todayTasks: "今日轻量任务",
        settledToday: "今日已自动结算 {n} 金币，直接记入账本。",
        decorations: "庭院摆件",
        decorationsNote: "仅装饰纸雕庭院，不加并发位也不提速。",
        templates: "工单模板",
        templatesNote: "买下后直接进播种「常见的活」，方便派发同类任务。",
        price: "{n} 金币",
        buy: "买下",
        owned: "已拥有",
        useNow: "去播种",
        retry: "重新看看小摊",
      },
      daily: { settled: "已自动结算 +{n}", progress: "{progress}/{target} · +{reward} 金币" },
      sow: {
        homeless: "这座农场不是哪个仓库的",
        toMap: "种地要先进一个仓库的农场：去「仓库」里挑一个仓库。",
        noRepos: "工作台里还没有仓库：先在「仓库」页开一个。",
        makeRepo: "去开一个仓库",
        plantIn: "种在 {repo}",
        retry: "重新拿种子袋",
        recent: "最近",
        kinds: "常见的活",
        own: "自己写",
        jobHint: "要做什么，做到什么程度算完",
        who: "谁来种",
        orchestratorPicks: "助手挑",
        how: "开始：助手把这句话交给帮工，在 {repo} 里马上开工。草稿：帮工读过代码写成工单，你看过再开工。",
        draft: "草稿",
        start: "开始",
      },
      water: {
        drops: { "0": "改动小一点", "1": "先别动测试", "2": "做完跟我说一声", "3": "顺便补个测试" },
        working: "它正在干活，这句话会在下一步之前收到。",
        idle: "它现在没在干活，这句话会让它接着干一轮。",
        thread: "这句话记在它的工单串里，它回的话也在那儿。",
        hint: "带句话……",
        water: "浇水",
        moved: "工单状态变了，先回到地块看看要你做的事。",
      },
      harvest: { repo: "仓库 {repo}", counts: "{commits} 个提交 · {files} 个文件", letGo: "请它收工", take: "确认收获，合进 {base}", resolve: "让它解决冲突" },
      helper: {
        idle: "当前空闲，擅长处理{role}相关任务。可以直接派一张新工单，或查看它的角色配置。",
        orchestratorIdle: "主助手负责拆解需求、调配帮工与跟进验收。去频道说一句话即可派活。",
        workingOn: "正在推进工单",
        reviewReady: "工单已完成，等待你验收合并",
        askingYou: "帮工遇到了需要你拍板的问题",
        openIssue: "查看工单详情",
        goReview: "前往工单验收",
        sowWith: "派新活给它",
        openChat: "去频道找主助手",
        openAgents: "查看队友档案",
      },
      plotOf: "{name}的地",
    },
    "web.farm.phone": {
      ringing: "来电…",
      decline: "挂断",
      answer: "接听",
      callOrchestrator: "打给助手",
      missed: "未接 {n}",
      log: "记录",
      noCalls: "还没有通话。",
      answered: "接了",
      declined: "挂了",
      noMissed: "没有未接来电。地里都好好的。",
      phase: { live: "通话中：说吧，助手在听", idle: "有事直接说，工单交回来、卡住了，助手也会打过来。" },
      manager: "助手",
      hangUp: "挂断",
      app: { missed: "未接", channels: "频道", games: "游戏" },
      game: { blocks: "方块", sokoban: "推箱子", dino: "小恐龙", bugs: "贪吃虫", merge: "种田 2048" },
      brand: "农场通",
      openChat: "展开田头",
      key: { up: "上", left: "左", right: "右", down: "下" },
      pressA: "按 A {what}",
      again: "再来",
      start: "开始",
      resume: "继续",
      paused: "暂停",
      sokoban: {
        levels: { "0": "第一箱种子", "1": "绕到后面", "2": "两箱收成", "3": "仓库拐角", "4": "丰收入仓" },
        title: "推箱子 {level}/{of}",
        moves: "{moves} 步 · {pushes} 推",
        board: "仓库棋盘，{placed}/{of} 箱已归位",
        allIn: "收成全部入仓！",
        done: "这一仓收拾好了！",
        goal: "把木箱推到 ◆ 上",
        undo: "B 撤销",
        again: "再玩一轮",
        next: "下一关",
        restart: "重开",
        help: "方向键走动 · 箱子只能推",
      },
      dino: { road: "小恐龙的路", crashed: "撞上了", help: "A 或 ↑ 跳，↓ 或 B 蹲", help2: "跑得越远越快，后面会有鸟" },
      merge: {
        start: "按 A 开始",
        restartAsk: "重新种这块地？",
        restartKeys: "A 重开 · B 接着种",
        harvest: "丰收了！",
        goOn: "按 A 接着种",
        full: "地种满了 · {score} 分",
        overKeys: "按 A 再来 · B 悔一步",
        reached: "种到 {stage}",
        field: "田里：{n} 株，最高 {top}",
        stages: "收成图鉴",
        help: "方向键或划一下：一样的两株长成下一样",
        help2: "B 悔一步 · A 重开",
        stage: { "0": "种子", "1": "芽", "2": "叶", "3": "花", "4": "麦子", "5": "胡萝卜", "6": "麦捆", "7": "一筐", "8": "一车", "9": "粮仓", "10": "丰收" },
        past: "丰收{n}",
      },
      bugs: {
        ended: { wall: "撞到田埂了", self: "咬到自己了", full: "田里爬满了" },
        tally: "种子 {seeds} · 虫 {bugs}",
        field: "贪吃虫的田",
        help: "方向键转弯，B 暂停",
        help2: "吃种子长一节，虫子飞走前吃掉多得分",
      },
      blocks: {
        well: "方块的井",
        noRoom: "没地方了",
        score: "分数",
        lines: "行",
        level: "级",
        best: "最好",
        help: "←→ 移 ↑ 转",
        help2: "↓ 落 A 到底",
        help3: "B 暂停",
        next: "下一个",
      },
      chatTab: "田头",
    },
    "web.inbox": { tray: { working: "{n} 个执行会话在干活", idle: "开工了，没有在干的活", off: "还没开工", unread: "频道 {n} 条没读" } },
    "web.issue": {
      family: {
        children: "子工单",
        parent: "父工单",
        noParent: "无父工单",
        subProgress: "{done} / {total} 已完成",
        compactProgress: "{done}/{total}",
        dagTitle: "依赖关系图",
        filterAll: "全部状态",
        groupByStatus: "按状态",
        groupByOwner: "按负责人",
        groupByBlocker: "按阻塞关系",
        addChildPlaceholder: "输入子工单标题并回车快速追加…",
        addChildAction: "添加子工单",
        openInFull: "打开依赖图大图",
      },
      owner: {
        label: "负责人",
        pick: "选择负责人",
        search: "搜索人员或队友…",
        self: "我（本人）",
        mine: "我负责的",
        anyone: "任何人",
        selfNamed: "{name}（本人）",
        unassigned: "未指定负责人",
        peopleGroup: "人员",
        expertsGroup: "队友",
      },
      groupBy: { label: "分组", none: "不分组", repo: "仓库", owner: "负责人", agent: "角色", priority: "优先级", parent: "父工单", noParent: "无父工单" },
      hierarchy: { label: "层级", all: "全部工单", top_level: "仅顶层", parents_only: "仅父工单" },
      tags: {
        label: "标签",
        placeholder: "搜索或新建标签…",
        add: "添加标签",
        remove: "移除标签 {tag}",
        create: "新建标签「{tag}」",
        empty: "无标签",
        byTag: "按标签看",
        allTags: "全部标签",
      },
      dates: { startAt: "计划开始", dueAt: "目标截止", notSet: "未设置", clearDate: "清除日期" },
      scope: { label: "工单范围" },
      reading: "读取中…",
      never: "取消",
      changedTo: "{field}已改为「{value}」",
      later: "稍后处理",
      orchestrator: "主助手",
      noHelper: "未指定角色",
      board: {
        earlier: "更早的 {n} 张",
        recent: "只看最近的",
        empty: {
          backlog: "需求池里的工单：先理清需求，再移至「待办」开始执行；支持上下拖拽排序。",
          todo: "待办工单：选好仓库和角色即可开始执行，移至「进行中」直接跟踪进度。",
          in_progress: "进行中的工单（自动执行或手动跟踪）。",
          in_review: "待验收的工单：核对改动与验收标准后一键验收通过或完成。",
          done: "已完成的工单；可随时移回其他列重开或继续。",
          canceled: "已取消的工单；需要时可拖回恢复。",
        },
        emptyGuide: {
          backlogTitle: "需求池还是空的",
          backlogBody: "先把想法记入需求池，慢慢完善说明和验收标准。",
          todoTitle: "待办还是空的",
          todoBody: "选好仓库和角色就能派发，或由外部 Agent 认领推进。",
          in_progressTitle: "暂无进行中工单",
          in_progressBody: "把工单拖到这里开始跟踪或派发独立 worktree 会话。",
          in_reviewTitle: "暂无待验收改动",
          in_reviewBody: "执行会话提交结果或外部推进到这里，方便查看改动、核对验收标准并完成验收。",
          doneTitle: "还没有已完成工单",
          doneBody: "已完成的工单会留在这里，也可随时拖回其他状态。",
          canceledTitle: "没有已取消工单",
          canceledBody: "暂不推进或取消的工单会归档在这里，拖回即可恢复。",
          filtered: "当前筛选条件下此列没有工单。",
        },
        whichLane: "看哪一列",
        moveFailed: "没挪过去",
        retryMove: "再挪一次",
        putBack: "放回原处",
      },
      display: {
        boardNote: "看板总按状态分列，拖过去就改状态；分组用在列表上。",
        orderNote: "不是「默认」排序时，待办不能上下拖着排先后。",
        defaultNote: "「默认」是待办里你排的先后。",
        show: "显示",
        listGroup: "列表分组",
        order: "排序",
        density: "密度",
        densities: { comfortable: "舒适", compact: "紧凑" },
        fields: "显示属性",
        field: {
          number: "编号",
          priority: "优先级",
          repo: "仓库",
          owner: "负责人",
          agent: "角色",
          tags: "标签",
          dates: "日期",
          progress: "进度",
          preview: "预览图",
        },
        keys: "键盘",
        keyNew: "新建工单",
        keyMove: "上下选卡片",
        keyPeek: "预览",
        keyOpen: "打开",
        keyAll: "全部快捷键",
        reset: "恢复默认",
      },
      list: {
        noRepo: "没有仓库",
        all: "全部工单",
        unfold: "展开 {group}",
        fold: "收起 {group}",
        writeIn: "在「{group}」写一张",
        empty: "暂无工单，按 C 或点右上角「新工单」写下第一条。",
        emptyTitle: "工单看板还是空的",
        emptyFiltered: "当前筛选条件下没有匹配的工单。",
        emptyFilteredTitle: "没有匹配的工单",
      },
      page: {
        pickFirst: "请先选择执行会话与目标仓库，再点击「开始执行」。",
        notDrafted: "暂未起草：{why}",
        historyUnread: "无法读取工单记录：",
        notFound: "找不到这个工单",
        notFoundLine: "没有 {id} 这个工单：可能已经删掉了，或者链接写错了。",
        find: "搜索工单",
        findLabel: "搜索工单",
        filter: "筛选",
        byRepo: "按仓库查看",
        allRepos: "全部仓库",
        byHelper: "按角色查看",
        allHelpers: "全部角色",
        byStatus: "按状态查看",
        allStatuses: "全部状态",
        todoAndInProgress: "待办与进行中",
        shown: "{shown} / {of} 张",
        clear: "清除筛选",
        view: "视图",
        missing: "本轮记录缺失：{what}，相关操作暂不可用。",
        backToBoard: "工单",
        refresh: "刷新工单",
        refreshing: "正在同步…",
      },
      marks: { priority: "优先级：{word}" },
      sheet: { less: "收起", more: "更多" },
      acts: {
        reopened: "已重开工单",
        goesOn: "{helper} 继续处理。",
        rejectWith: "打回修改",
        carry: "发送",
        moving: "正在更新状态…",
        sending: "发送中…",
        sayAgain: "重新发送",
        takeBack: "退回输入框",
        notSaid: "发送失败",
      },
      close: {
        title: "关闭「{issue}」",
        working: "{who} 还在处理这个工单。取消将停止执行会话并将工单标为已取消。",
        completable: "可以查看改动或附上交付回执来完成工单，也可以直接取消。",
        notCompletable: "当前无法直接完成此工单。取消将停止 {who} 并关闭工单。",
        review: "查看并完成",
        stopAndCancel: "停止并取消",
        cancel: "取消工单",
        completeWithoutDiff: "附回执完成",
      },
      changes: {
        checkOutput: "检查输出",
        reviewVersion: "审查版本",
        sinceReview: "自上次审查后的改动",
        projectCheck: "项目检查",
        check: { passed: "通过", failed: "失败", not_configured: "未配置检查" },
        mergedCommit: "合入提交",
        reading: "正在读取代码改动…",
        unreadable: "无法读取改动：",
        none: "当前工单无代码改动，确认完成即可结单。",
        conflict: "合入 {base} 会冲突，暂无法完成",
        resolveHow: "请让它在自己分支上合入 {base}、解决冲突、运行测试并提交，随后再完成。",
        behind: "执行期间，{base} 新增了 {n} 个提交；完成时将合并这些提交（新增一个合并提交）。",
        uncommitted: "还有 {n} 个文件未提交，完成时会先协助提交：",
        resolve: "让它解决冲突",
        moved: "工单状态已变更，请返回工单确认待处理事项。",
        counts: "{commits} 个提交 · {files} 个文件",
        commits: "提交 {n}",
        files: "变更文件 {n}",
        conflictMark: "冲突",
        binary: "二进制",
      },
      reopen: {
        title: "重开工单",
        line: "将由同一角色的新执行会话继续处理「{issue}」，并继承原有工单目标与上次关闭记录。",
        what: "补充说明（留空则继续未完成工作）",
        whatLabel: "补充说明",
        reopen: "重开",
      },
      detail: {
        now: "当前进展",
        yours: "待你处理",
        rejectWhere: "填写打回原因（每行一条）",
        rejectLabel: "打回原因",
        sayIt: "自定义回复…",
        answer: "回复",
        tell: "给 {who} 留言",
        tellSection: "补充说明",
        tellWorking: "运行中也会实时收到这条说明",
        tellIdle: "发送后将继续新的一轮",
        progress: "验收标准",
        noCriteria: "{answer, select, true {暂未设置验收标准，交回后按结论验收。} other {暂未设置验收标准，交回后按改动验收。}}",
        rejected: "上次打回意见",
        made: "交付结果",
        nothingToSee: "暂无可查看的改动。",
        noAnswer: "暂无结论。",
        noChanges: "暂无改动。",
        changedFiles: "变更文件",
        fileCount: "{n} 个",
        changesUnread: "无法读取改动。",
        full: "工单说明",
        openTrajectory: "完整轨迹",
        runs: "运行轮次",
        time: "时间信息",
        opened: "创建时间",
        started: "开始时间",
        waiting: "等待响应",
        since: "自 {clock}",
        reviewed: "验收时间",
        closedAt: "关闭时间",
        who: "执行方",
        helper: "执行会话",
        model: "模型",
        deliver: "交付方式",
        crew: "协作会话",
        profile: "角色",
        cwd: "工作区",
        copyPath: "复制路径",
        took: "耗时",
        resolved: "已解决的验收意见",
        answerTo: "回答：{question}",
        noRuns: "暂无运行记录。",
        runCount: "{n} 轮",
        orchestratorStuck: "主助手这一轮未完成回复：请在频道中查看详情",
        job: "工单说明",
        from: "来源",
        fromCron: "定时任务：每次到点由主助手执行并等待你查看",
        answered: "见对应频道",
        evidence: "依据",
        unsure: "待确认项",
        next: "后续建议",
        conflict: "合入 {base} 会冲突：{files}",
        deleteIssue: "删除工单",
        discardIssue: "废弃工单",
        discardQuestion: "废弃 #{n}？",
        properties: "属性",
        status: "状态",
        priority: "优先级",
        repo: "仓库",
        noRepo: "无仓库",
        rename: "编辑标题",
        trail: "所属层级",
      },
      task: { repo: "仓库", written: "创建时间" },
      todo: {
        queued: "排队中：并发上限已满，释放后将自动开始。",
        refining: "{who} 正在起草",
        refiningLine: "正在阅读代码库，完成后会自动填充下方字段。",
        questions: "草稿已生成，有 {n} 个问题待确认",
        questionsLine: "在下方回复后，将依据你的意见重新起草。",
        titleHint: "例如：为登录页添加记住登录状态功能",
        title: "标题",
        descriptionHint: "工单说明：背景动机、实现范围、排除边界及涉及文件（起草时自动生成）",
        description: "说明",
        talk: "与执行会话沟通",
        answerTo: "回答：{question}",
        answerHint: "填写问题回复",
        againHint: "再次起草时的补充要求（可选）",
        whatHint: "简要描述需要完成的工作",
        whatLabel: "需求描述",
        redraft: "重新起草",
        draft: "起草",
        status: "状态",
        pickForMe: "起草时自动选择",
        whichRepo: "选择目标仓库",
        firstRepo: "暂无仓库，先新建一个",
        newRepoLink: "新建仓库",
        mountLocalLink: "关联本地仓库",
        repoActions: "新建或关联仓库",
        priority: "优先级",
        inQueue: "排队中（{ago}加入）：并发上限释放后按看板顺序自动开始。",
        unqueue: "取消排队",
        pickHelper: "请先选择角色",
        save: "保存更改",
        newRepo: "新建仓库",
        repoHint: "仓库名称，同时作为项目根目录下的文件夹名",
        repoName: "仓库名",
        create: "新建",
        edit: "编辑",
        doneEditing: "完成编辑",
        addDescription: "添加说明…",
        polish: "让角色继续润色",
        markReady: "标为待办",
        removeQuestion: "删除 #{n}？",
        removeChildren: "{n} 个子工单会解除父子关系",
        removeAttachments: "{n} 个附件一并删除",
        removeBody: "正文笔记一并删除",
        readOnly: { done: "已完成的工单只读", canceled: "已取消的工单只读" },
        reopen: "重新打开",
        reopenTo: "重新打开到「{status}」",
        reopenWhere: "重新打开到哪一列",
      },
      peek: { expand: "展开全屏", close: "关闭预览", compareBadge: "对比" },
      boardLabels: {
        view: { board: "看板", list: "列表", timeline: "甘特图", calendar: "日历" },
        grouping: { status: "状态", repo: "仓库", agent: "角色", none: "不分组" },
        ordering: { manual: "默认", priority: "优先级", updated: "最近更新", created: "创建时间" },
        newIssue: "新工单",
      },
      trigger: {
        issue: "派出去",
        comment: "带话",
        commentNumbered: "带话（#{id}）",
        cron: "定时任务",
        missed: "定时任务（补跑）",
        refine: "起草",
        runtime: "环境自己",
      },
      run: { working: "正在干", heard: "中途听到 {n} 句" },
      github: {
        group: "GitHub 关联",
        kinds: { pull_request: "拉取请求", issue: "议题" },
        states: { draft: "草稿", open: "打开", merged: "已合并", completed: "已完成", closed: "已关闭" },
        ref: "{repo} #{n}",
        branches: "{head} → {base}",
        checksLabel: "CI：{passed} 通过，{failed} 失败，{pending} 进行中",
        open: "在 GitHub 打开 {ref}",
      },
      receipt: {
        title: "交付回执",
        hint: "可选附上交付凭证（PR、提交、笔记或结论）。",
        kind: "回执类型",
        kinds: { none: "无", pull_request: "拉取请求", commit: "提交", note: "笔记", answer: "结论" },
        url: "PR 链接",
        urlPlaceholder: "例如 https://github.com/org/repo/pull/123",
        number: "PR 编号（可选）",
        numberPlaceholder: "123",
        sha: "提交 SHA",
        shaPlaceholder: "例如 a1b2c3d4…",
        branch: "分支（可选）",
        branchPlaceholder: "例如 feat/my-branch",
        noteId: "笔记 ID",
        noteIdPlaceholder: "输入笔记 ID",
        noteTitle: "笔记标题（可选）",
        noteTitlePlaceholder: "设计方案",
        summary: "交付摘要",
        summaryOptional: "摘要（可选）",
        summaryPlaceholder: "关键结果或验证说明…",
        openNote: "打开笔记",
        openPr: "打开 PR",
        missing: { url: "请填写 PR 链接。", sha: "请填写提交 SHA。", noteId: "请填写笔记 ID。", summary: "请填写结论摘要。" },
      },
      card: {
        orchestrator: "主助手",
        refining: "{name}在起草",
        queued: "排队中",
        cron: "定时任务",
        noHelper: "还没选角色",
        assignHelper: "待选角色",
        pickFirst: "没选角色或仓库，开工前要选好",
        waiting: "等并发上限，{ago}排上的",
        written: "写于 {ago}",
        lost: "丢了",
        quiet: "{took}没动静",
        nth: "第 {n} 次",
        open: "开了 {took}",
        used: "用了 {took}",
        run: "第 {n} 轮",
        runs: "{n} 轮",
        orchestratorWorking: "主助手在做",
        missingFlag: "记录缺失",
        missing: "这一轮的记录缺失：{what}",
        liveChat: "{name} · 对话处理中",
        liveTerminal: "{name} · 终端处理中",
      },
      issue: {
        asking: "{who}有 {n} 个问题要问你",
        askingLine: "点一个选项就是回答，也可以自己说。",
        reviewed: "验收过了，可以完成",
        handedBack: "{who}交回来了，等你验收",
        conflict: "合进 {base} 会冲突",
        main: "主分支",
        failed: "这一轮没做成",
        interrupted: "这一轮停在半路",
        quiet: "{who}很久没动静了",
        quietLine: "可能在跑很久的命令，也可能卡住了：看看它的每一步，不对就叫停。",
        stuck: "卡住了",
        canceled: "已取消",
        reopenLine: "要它接着做就重开：写一句这次要做什么。",
        editing: "{who}在改代码",
        history: "{n} 次：{line}",
        historyItem: "{name}（{id}）",
        since: "{span}了",
        ran: "第 {n} 轮",
        used: "共用 {span}",
        change: { A: { mark: "新", label: "新增" }, M: { mark: "改", label: "修改" }, D: { mark: "删", label: "删除" } },
        and: "、",
        doing: "正在{action}",
        doingLabel: "正在{action}：{label}",
        who: "{name}",
        whoRuntime: "{name}（{runtime}）",
        changes: "{branch} → {base} · {commits} 个提交 · +{added} -{removed}",
        changesUncommitted: "{branch} → {base} · {commits} 个提交 · +{added} -{removed} · {uncommitted} 个没提交",
        justNow: "刚刚",
        reviewAfterFailedCheck: "核对修复后，再次完成工单以重跑检查",
      },
      new: {
        title: "新工单",
        card: "新工单",
        words: "要做什么",
        placeholder: "要做什么？一句话就行，执行会话会照它起草",
        discardAgain: "草稿还在。再按一次 Esc 放弃",
        editsKept: "刚才的内容已提交，修改后的草稿已保留。",
        machine: "执行机器",
        machineAuto: "自动分配机器",
        missingRepo: "还没有添加仓库，可先记在需求池，添加仓库后再派发。",
        goRepos: "去添加仓库",
        missingRuntime: "尚未启用可用环境，配置好编码环境后就能自动起草和开工。",
        goRuntimes: "去配置环境",
      },
      conversation: {
        placeholder: "写一条评论、补充说明或反馈…",
        closedPlaceholder: "工单已关闭，重新打开后才能评论",
        closedHint: "在右侧把状态改回进行中即可继续讨论",
        sendHint: "↵ 发送 · ⇧↵ 换行",
        postComment: "发表评论",
      },
      activity: {
        today: "今天",
        yesterday: "昨天",
        date: "{m} 月 {d} 日",
        dateYear: "{y} 年 {m} 月 {d} 日",
        filterAll: "全部",
        filterComments: "评论",
        folded: "{n} 条状态与系统事件 · 展开",
        title: "动态记录",
        empty: "需求讨论、属性变更与执行里程碑会汇总在这里",
        emptyComments: "暂无评论，在下方输入框发表第一条评论",
      },
      attachments: {
        title: "附件",
        attachFile: "添加附件",
        count: "{n} 个附件",
        uploadFailed: "附件上传失败：{why}",
        uploading: "正在上传 {name}…",
        remove: "移除附件 {name}",
      },
      error: { missingApiKey: "未配置模型 API 密钥，请先在「设置 -> 模型商」中配置后再重试。", goSettings: "去设置" },
      timeline: {
        today: "今天",
        unscheduled: "未排期",
        scheduled: "已排期",
        scheduleFilter: "排期筛选",
        expandChildren: "展开子工单",
        collapseChildren: "收起子工单",
        scheduledCount: "已排期 {n}",
        rolledUp: "由子工单汇总",
        overdue: "已逾期",
        scheduleToday: "排到今天",
        emptyScheduled: "当前没有带起止日期的工单",
        emptyScheduledHint: "在下方未排期工单中点「排到今天」，或在工单属性里设置计划开始 / 目标截止日期。",
        issuesColumn: "工单",
        unscheduledTitle: "未排期工单",
        scale: { label: "时间刻度", week: "周", month: "月", quarter: "季" },
        weekday: { mon: "周一", tue: "周二", wed: "周三", thu: "周四", fri: "周五", sat: "周六", sun: "周日" },
      },
      calendar: {
        monthTitle: "{year} 年 {month} 月",
        prevMonth: "上一月",
        nextMonth: "下一月",
        newOnDate: "在 {date} 新建工单",
        moreItems: "还有 {n} 项",
        collapseDay: "收起",
      },
      deps: { blockedBy: "阻塞于", pick: "选择前置工单…", none: "无前置阻塞", clear: "清除前置依赖", blockedByChip: "被 #{n} 阻塞" },
      relations: {
        title: "非阻塞关联",
        pick: "添加…",
        none: "暂无关联工单",
        clear: "清除关联",
        related: "相关",
        duplicate: "重复",
        relatedChip: "相关 #{n}",
        duplicateChip: "重复 #{n}",
        extraProjects: "附加项目",
        channels: "关联频道",
      },
      digest: {
        title: "晨间简报",
        subtitle: "过夜进展、仓库健康度，以及需点击确认才生效的需求池梳理建议。",
        refresh: "刷新",
        healthLastCommit: "最近提交 {ago}",
        healthProgress: "进行中 {working} · 待验收 {review}",
        progressTitle: "一、过夜进展与待处理",
        healthTitle: "二、仓库健康度",
        triageTitle: "三、需求池梳理建议（点击确认后修改）",
        triageConfirm: "确认应用",
        triageApply: "应用",
        triageConfirmAll: "全部应用",
        triageDismiss: "忽略",
        triageEmpty: "当前没有待确认的需求池梳理建议。",
        quiet: "本时段暂无新增进展或待处理事项。",
        runsLine: "共 {total} 次运行（完成 {completed} · 失败 {failed} · 中断 {interrupted}）",
        emptyHealth: "暂无已挂载仓库。",
        pendingCount: "{n} 项待确认",
      },
      acceptance: {
        title: "验收",
        passed: "{passed}/{total} 通过",
        failed: "{n} 不通过",
        pending: "{n} 待验",
        setBefore: "设为改前图",
        pickRow: "挂到验收表哪一行的改前",
        beforeSet: "已挂到 {row} 的改前",
      },
    },
    "web.library": {
      upload: "上传",
      make: "生成",
      makeTitle: "生成",
      empty: "还没有媒体文件",
      nothingShown: "没有符合筛选的笔记或素材。",
      drop: "松开，放进媒体库",
      kind: { all: "全部", image: "图片", audio: "音频", video: "视频", other: "其它" },
      sortLabel: "排序",
      sort: { recent: "最近", name: "名字", size: "大小" },
      tileSize: "缩略图大小",
      job: {
        image: "生图",
        speech: "单人语音",
        speakers: "多人对白",
        voiceDesign: "音色设计",
        clone: "音色克隆",
        transcription: "转写",
        understanding: "理解",
      },
      from: {
        generated: "生成的 · {job}",
        uploadedHere: "你在媒体库上传的",
        uploadedIn: "你在 {channel} 发的",
        fetchedUrl: "{agent} 从 {url} 拿回来的",
        fetchedPath: "{agent} 从工作区的 {path} 拿回来的",
      },
      inspector: {
        kind: "种类",
        pixels: "尺寸",
        bytes: "大小",
        length: "时长",
        from: "来路",
        added: "加入",
        openChannel: "去 {channel} 看",
        versionBadge: "第 {version} 稿",
        selected: "已选 {n} 个",
        clear: "不选了",
        more: "更多",
      },
      sendTo: "发到频道",
      sentTo: "发到了 {channel}",
      remove: "从库里拿掉",
      removeAsk: "从媒体库拿掉「{name}」？频道里发过的照样能打开。",
      removeSome: "从媒体库拿掉这 {n} 个？频道里发过的照样能打开。",
      understand: "理解",
      understandTitle: "理解「{name}」",
      understood: "理解的结果",
      makeTabs: { image: "生图", speech: "单人语音", audio: "音频工作台" },
      content: {
        title: "笔记",
        new: "新建",
        newFromTemplate: "从模板中心创建…",
        emptyTitle: "从一篇笔记或一份素材开始",
        emptyHint: "用块文档写方案与规范、用多维库管台账、在自由画布推演架构，或把原型笔记一键装成桌面应用。",
        noteTypeHint: {
          doc: "结构化块、表格、公式与演示分页",
          base: "多视图台账、字段过滤与 Agent 列",
          canvas: "无限画布、架构图与连线便签",
          media: "音视频、分镜脚本、动效与图片标注",
        },
        searchAll: "搜索全部笔记…",
        sidebarToggle: "展开或收起笔记导航",
        recent: "全部最近",
        pinned: "置顶收藏",
        pinnedEmpty: "还没有置顶笔记。悬停任意笔记或素材并点击图钉即可置顶到这里。",
        installedApps: "已安装应用",
        installedAppsEmpty: "还没有安装独立应用。在任意笔记卡片或详情右上角点击「安装为应用」，即可把它装成独立的 macOS 桌面应用并在此集中启动与管理。",
        pin: "置顶",
        unpin: "取消置顶",
        pinnedToast: "已置顶收藏",
        unpinnedToast: "已取消置顶",
        artifacts: "笔记",
        media: "素材",
        exportArtifact: "导出",
        turnIntoIssue: "转为工单",
        issueCreated: "已创建工单",
        artifactType: { all: "全部笔记" },
        inspector: {
          openExternal: "系统打开",
          saveAs: "另存为",
          copyPath: "复制路径",
          copiedPath: "已复制路径",
          reveal: "在访达中显示",
          stopAudio: "停止播放",
        },
        templates: {
          title: "模板中心",
          search: "搜索模板…",
          searchCount: "找到 {n} 个模板",
          empty: "没有匹配的模板",
          cat: {
            recommended: "推荐",
            apps: "独立应用",
            engineering: "研发工程",
            note: "大纲笔记",
            whiteboard: "白板与图表",
            deliverable: "交付文档",
            ai: "AI 生成",
          },
          items: {
            noteBlank: { name: "空白块文档", desc: "从空白段落开始，输入 / 插入标题、表格、清单与双链" },
            noteTech: { name: "技术方案大纲", desc: "背景目标、核心设计与拆解清单" },
            noteMeeting: { name: "会议纪要", desc: "讨论焦点、关键结论与后续待办" },
            noteDaily: { name: "每日工作记录", desc: "今日主线、阻塞点与交接摘要" },
            notePrReview: { name: "代码评审清单", desc: "正确性、边界条件、并发安全与回归测试核对" },
            noteDebug: { name: "故障排查记录", desc: "复现路径、假设验证、日志线索与根因定位" },
            noteRelease: { name: "发版核对清单", desc: "预检门禁、灰度放量、监控观察与回滚预案" },
            noteOncall: { name: "值班交接单", desc: "活跃告警、待跟进事项、变更窗口与联系人" },
            noteOnboarding: { name: "代码库导读", desc: "目录拓扑、关键入口、本地运行与常见坑点" },
            noteSprintRetro: { name: "迭代复盘大纲", desc: "交付亮点、摩擦瓶颈、工程债与改进行动" },
            wbBlank: { name: "空白白板", desc: "自由无限画布，点阵网格与原生连线" },
            wbArch: { name: "系统架构图", desc: "分层节点与数据流箭头连线" },
            wbTimeline: { name: "产品发布时间线", desc: "里程碑节点与交付阶段节奏" },
            wbJourney: { name: "用户旅程图", desc: "关键触点、痛点观察与改进机会" },
            wbWorkshop: { name: "启动工作坊", desc: "目标拆解、发散便签与收口结论" },
            wbEventStorming: { name: "事件风暴画布 (DDD)", desc: "领域命令、聚合、领域事件与读模型推演" },
            wbC4: { name: "C4 容器架构画布", desc: "边界网关、应用服务、异步队列与存储拓扑" },
            wbIncidentMap: { name: "故障根因推理图", desc: "症状现象、候选假设、验证结果与止血动作" },
            wbTradeoff: { name: "技术选型对比板", desc: "候选方案、约束权重、风险评估与最终决策" },
            artDocs: { name: "协作文档", desc: "长文规范、评审报告或技术说明" },
            docRfc: { name: "RFC 技术设计文档", desc: "问题背景、方案对比、接口契约与灰度回滚" },
            docAdr: { name: "架构决策记录 (ADR)", desc: "决策上下文、候选权衡、最终结论与影响面" },
            docPostmortem: { name: "故障复盘报告", desc: "影响面、时间线、五问根因分析与防再发项" },
            docApiSpec: { name: "接口契约规范", desc: "端点路由、鉴权、请求响应结构与错误码定义" },
            docRunbook: { name: "运维处置手册", desc: "告警阈值、排查命令、降级开关与回滚步骤" },
            docSecurity: { name: "安全威胁建模", desc: "信任边界、STRIDE 威胁面、缓解措施与审计" },
            docMigration: { name: "数据与结构迁移方案", desc: "双写兼容、分批回填、校验脚本与回滚演练" },
            docPerf: { name: "性能压测与调优报告", desc: "压测基线、瓶颈剖析、优化前后对比与容量结论" },
            artSlides: { name: "演示幻灯片", desc: "宽屏多页演示文稿与分页备注" },
            slidesArchReview: { name: "架构评审演示稿", desc: "目标约束、核心拓扑、关键权衡与风险缓释" },
            slidesReleaseDemo: { name: "技术分享与发版宣讲", desc: "版本亮点、实现剖析、性能收益与后续规划" },
            artDashboard: { name: "数据看板", desc: "指标卡片、趋势核验与明细表" },
            dashSlo: { name: "服务 SLO 与稳定性看板", desc: "可用性、P99 延迟、错误预算消耗与告警明细" },
            dashDora: { name: "研发效能看板 (DORA)", desc: "部署频次、变更前置时间、故障率与恢复时长" },
            artDesign: { name: "界面画板", desc: "多画板界面探索与组件属性调节" },
            artDesignSystem: { name: "设计体系", desc: "色彩令牌、字阶规范与对比度核验" },
            artMotion: { name: "动态短片", desc: "可交互动效预览与视频导出" },
            artHtml: { name: "单页网页", desc: "独立可交互网页与版本迭代" },
            protoApiPlayground: { name: "接口报文与 Schema 沙盒", desc: "离线 JSON 校验格式化、请求构造与 cURL 生成" },
            protoComponentLab: { name: "交互组件状态实验台", desc: "多态预览（正常/加载/空/报错）、明暗主题与视口切换" },
            protoFocusStudio: { name: "专注番茄钟与白噪音工坊", desc: "环形倒计时、WebAudio 雨声/暖噪合成与本地任务队列，适合装成桌面独立应用" },
            protoSynthPad: { name: "便携合成器与 16 步鼓机", desc: "零外链 WebAudio 鼓机步进音序器、实时波形示波器与键盘演奏台" },
            protoParticleLab: { name: "生成式流体粒子实验室", desc: "60fps Canvas 旋度场粒子物理模拟、鼠标引力扰动与多色板切换" },
            protoTokenCalculator: { name: "AI Token 成本与缓存估算器", desc: "实时滑动估算 DAU、命中率、多档模型月度成本并导出预算摘要" },
            protoCssGlassStudio: { name: "流体网格与毛玻璃参数工坊", desc: "动态渐变光球叠加模糊透明度实时调节，一键复制 CSS" },
            protoDeskKanban: { name: "极简桌面看板与便签栏", desc: "三列桌面微型进度看板，带优先级标签、完成度统计与本地记忆" },
            designWorkspaceUi: { name: "多端工作台界面画板", desc: "含桌面/移动端画板、实时属性控制杆与响应式卡片节点树" },
            dsPapertrails: { name: "Papertrails 设计体系规范", desc: "完整明暗色彩令牌、字阶圆角尺度与实时组件变体规范" },
            motionLaunchReel: { name: "产品发布动效短片", desc: "3 章节纯时间确定性多图层动画序列，支持时间轴播放预览" },
            storyboardProductFilm: { name: "产品宣讲分镜脚本文案", desc: "含景别构图、运镜节奏、对白旁白与动态预演的多镜头分镜板" },
            artSheet: { name: "电子表格", desc: "多工作表结构化表格与 CSV 导出" },
            sheetBenchmark: { name: "性能基准测试表", desc: "QPS、P50/P95/P99 延迟、内存占用与对比结论" },
            sheetTechMatrix: { name: "技术方案评估矩阵", desc: "分维度加权打分、改造成本与运维复杂度对比" },
            sheetTestMatrix: { name: "测试与回归矩阵", desc: "核心用例、环境覆盖、预期结果与最近通过状态" },
            sheetApiInventory: { name: "接口与依赖台账", desc: "端点清单、鉴权方式、限流策略与负责人记录" },
            sheetUiReview: { name: "UI / 产品走查清单", desc: "严重度、状态、模块、关联工单与 Agent 诊断转单的交互走查台账" },
            artDiagram: { name: "结构图表", desc: "节点、连线与架构流程表达" },
            diagMicroservices: { name: "微服务拓扑图", desc: "边缘网关、业务服务、事件总线与存储依赖" },
            diagSequence: { name: "调用时序图", desc: "客户端、认证、核心服务与持久化请求链路" },
            diagErd: { name: "数据实体关系图 (ER)", desc: "核心实体表、外键关联与索引归属关系" },
            diagCicd: { name: "CI/CD 交付流水线", desc: "静态检查、单测集成、制品构建与灰度发布" },
            diagStateMachine: { name: "状态机流转图", desc: "生命周期状态节点、合法跃迁条件与终态收敛" },
            artStoryboard: { name: "分镜脚本", desc: "镜头清单、景别、色调与对白脚本" },
            aiImage: { name: "AI 生成图片", desc: "根据描述生成概念插画、图标或配图" },
            aiSpeech: { name: "AI 单人语音", desc: "将文案合成为自然人声音频文件" },
            aiAudio: { name: "音频工作台", desc: "多人对白、音色设计、克隆与转写" },
          },
          seed: {
            noteTech: "## 背景与目标\n- 说明要解决的核心问题与收益边界\n## 核心设计\n- 梳理模块边界与数据流\n## 实施拆解\n- [ ] 拆分任务步骤并补全验收测试",
            noteMeeting: "## 讨论焦点\n- 记录本次沟通的核心议题\n## 关键结论\n- 写下已达成一致的决定\n## 后续待办\n- [ ] 跟进确认后的行动项",
            noteDaily: "## 今日主线\n- [ ] 列出今天优先推进的事项\n## 阻塞与风险\n- 记录需要协作解开的卡点\n## 交接摘要\n- 今日完成的结果与后续衔接点",
            notePrReview:
              "## 变更范围与意图\n- 确认改动是否聚焦单一职责、无无关夹带\n## 正确性与边界\n- [ ] 空值、并发竞态与错误传播是否显式处理\n- [ ] 外部输入是否在边界完成解码与校验\n## 质量与测试\n- [ ] 新增行为与回归边界是否均有自动化测试覆盖\n- [ ] 无重复逻辑、临时兜底或静默吞错",
            noteDebug:
              "## 问题现象\n- 报错信息、复现环境与影响范围\n## 假设与排查记录\n- [ ] 核对最近提交与配置变更\n- [ ] 采集链路观测日志与关键指标快照\n- [ ] 在最小复现用例中锁定触发条件\n## 根因与修复\n- 写明根本原因、修复方案与补充回归测试",
            noteRelease:
              "## 发布前门禁\n- [ ] 全部 CI 检查、构建与契约校验绿灯通过\n- [ ] 数据库结构迁移脚本与向后兼容已验证\n## 灰度与监控\n- [ ] 先发布 5% 灰度并观察错误率与 P99 延迟 15 分钟\n- [ ] 确认核心业务指标与告警面板无异常\n## 回滚预案\n- 记录一键回滚命令、开关名称与值班负责人",
            noteOncall:
              "## 值班周期与交接人\n- 交接时段、主备值班人及升级联系人\n## 活跃告警与处理中事项\n- [ ] 列出尚未关闭的告警与当前处置进展\n## 本周期重点观察\n- 近期上线变更、定时任务窗口与容量水位\n## 常用工具入口\n- 监控面板、链路观测平台与快速止血开关",
            noteOnboarding:
              "## 仓库定位与目录结构\n- 核心入口目录、共享契约包与构建产物位置\n## 本地开发与校验命令\n- [ ] 安装依赖并启动本地服务与热更新\n- [ ] 跑通单测、静态检查与格式化命令\n## 核心请求主线\n- 从边界入口、领域层到持久化存储的完整路径\n## 常见注意事项\n- 环境变量、本地状态目录与高频踩坑提示",
            noteSprintRetro:
              "## 本轮交付亮点\n- 顺利上线的核心特性与超预期成果\n## 过程中的摩擦点\n- 返工原因、等待阻塞、工具链或需求不清之处\n## 工程债与质量盘点\n- 本轮新增或暴露出的技术债清单\n## 下轮改进行动\n- [ ] 明确责任人、落地方式与验收时间点",
            wbBlankTitle: "中心主题",
            wbBlankBody: "从工具栏添加卡片、便签与连线",
            wbArchN1Title: "接入层 · UI",
            wbArchN1Body: "边界输入与事件分发",
            wbArchN2Title: "核心域 · Core",
            wbArchN2Body: "纯状态折叠与规则校验",
            wbArchN3Title: "持久化 · 存储",
            wbArchN3Body: "落盘写入与工作区同步",
            wbArchE1: "请求",
            wbArchE2: "写入",
            wbTlP1Title: "阶段一 · 锁定范围",
            wbTlP1Body: "确认交互原型与核心边界",
            wbTlP2Title: "阶段二 · 原生实现",
            wbTlP2Body: "完成核心功能与集成测试",
            wbTlP3Title: "阶段三 · 验收发布",
            wbTlP3Body: "双主题截图核验与发布上线",
            wbJourneyJ1Title: "1. 触发入口",
            wbJourneyJ1Body: "进入统一笔记工作台",
            wbJourneyJ2Title: "2. 定位筛选",
            wbJourneyJ2Body: "一次定位文档、白板与素材",
            wbJourneyJ3Title: "3. 协作交付",
            wbJourneyJ3Body: "发到频道或转为工单推进",
            wbJourneyS1Title: "痛点观察",
            wbJourneyS1Body: "减少列表与编辑页之间的来回切换",
            wbJourneyE1: "定位",
            wbJourneyE2: "闭环",
            wbWorkW1Title: "本次目标",
            wbWorkW1Body: "对齐交付范围、约束与优先级",
            wbWorkW2Title: "痛点发散",
            wbWorkW2Body: "贴出高频摩擦场景与想法",
            wbWorkW3Title: "方案收口",
            wbWorkW3Body: "收敛第一阶段优先落地的改动",
            wbWorkE1: "发散",
            wbWorkE2: "收敛",
            wbEsCmdTitle: "Command · 提交变更",
            wbEsCmdBody: "校验输入权限与幂等键",
            wbEsAggTitle: "Aggregate · 领域聚合",
            wbEsAggBody: "维护状态不变量与业务规则",
            wbEsEvtTitle: "Event · 变更已持久化",
            wbEsEvtBody: "同事务写入 Outbox 事件表",
            wbEsReadTitle: "Read Model · 切片投影",
            wbEsReadBody: "增量更新视图并广播客户端",
            wbEsE1: "校验并执行",
            wbEsE2: "发布事件",
            wbEsE3: "异步投影",
            wbC4EdgeTitle: "API 网关 · HTTP/WS",
            wbC4EdgeBody: "鉴权、限流与契约边界解码",
            wbC4AppTitle: "核心服务 · Rust",
            wbC4AppBody: "核心状态机、事务与协同内核",
            wbC4QueueTitle: "Async Queue · 异步队列",
            wbC4QueueBody: "执行耗时媒体与外部投递任务",
            wbC4DbTitle: "主库 · SQLite / PostgreSQL",
            wbC4DbBody: "单一持久化真源与版本快照",
            wbC4E1: "RPC 调用",
            wbC4E2: "入队",
            wbC4E3: "事务落库",
            wbIncSymTitle: "现象 · P99 延迟突增",
            wbIncSymBody: "核心接口超时率升至 3.2%",
            wbIncHyp1Title: "假设 A · 慢查询锁表",
            wbIncHyp1Body: "检查连接池等待与索引失效",
            wbIncHyp2Title: "假设 B · 上游限流重试",
            wbIncHyp2Body: "核对重试放大与超时配置",
            wbIncFixTitle: "止血 · 降级与限流",
            wbIncFixBody: "开启熔断保护并回滚可疑发布",
            wbIncE1: "排查",
            wbIncE2: "验证",
            wbIncE3: "处置",
            wbToReqTitle: "约束 · 一致性与延迟",
            wbToReqBody: "跨节点协作需强收敛且低开销",
            wbToOptATitle: "方案 A · CRDT 本地优先",
            wbToOptABody: "离线可用，冲突自动无锁合并",
            wbToOptBTitle: "方案 B · OT 中心协调",
            wbToOptBBody: "服务端定序，实现复杂度集中在锁",
            wbToDecTitle: "结论 · 采纳方案 A",
            wbToDecBody: "复用已有协同内核并控住复杂度",
            wbToE1: "评估",
            wbToE2: "对比",
            wbToE3: "定案",
            docRfcBody:
              "# {title}\n\n- **状态**：Draft / Review / Accepted\n- **负责人**：\n- **关联工单**：\n\n## 1. 背景与动机\n\n描述当前系统痛点、触发契机与本次要解决的核心问题。\n\n## 2. 目标与非目标\n\n### 目标\n- 明确可量化的工程收益与功能边界。\n\n### 非目标\n- 显式列出本次故意不做的部分，防止范围蔓延。\n\n## 3. 备选方案对比\n\n| 维度 | 方案 A（推荐） | 方案 B |\n|---|---|---|\n| 复杂度 | 低，复用现有模块 | 高，需新增独立状态 |\n| 性能与可靠性 | 满足 SLA | 存在额外网络跳数 |\n| 回滚成本 | 可通过开关秒级回退 | 涉及不可逆数据结构改动 |\n\n## 4. 详细设计\n\n### 4.1 模块边界与接口契约\n```ts\n// 在此贴入核心类型、接口签名或状态机定义\n```\n\n### 4.2 数据模型与存储变更\n- 说明新增/变更的表结构、索引与迁移策略。\n\n### 4.3 失败模式与并发安全\n- 梳理超时、重试幂等、部分失败与降级路径。\n\n## 5. 测试、灰度与回滚计划\n- [ ] 单元测试与集成测试\n- [ ] 指标监控与告警阈值\n- [ ] 灰度放量节奏与一键回滚步骤\n",
            docAdrBody:
              "# {title}\n\n- **状态**：Proposed / Accepted / Superseded\n- **日期**：\n- **决策人**：\n\n## 1. 上下文与问题陈述\n\n描述促使我们做出架构决策的技术背景、约束条件与业务诉求。\n\n## 2. 决策驱动因素\n- 性能与延迟预算\n- 开发维护成本与团队熟悉度\n- 长期演进与可替换性\n\n## 3. 候选方案\n1. **方案一**：\n2. **方案二**：\n3. **维持现状**：\n\n## 4. 决策结果\n\n**选定方案**：写明最终拍板的方案与核心理由。\n\n### 正面影响\n- 带来的收益与简化。\n\n### 负面影响与风险缓释\n- 需要承担的代价及对应的防护措施。\n\n## 5. 校验与后续复核\n- 说明如何在代码审查、静态门禁或压测中长期守住该决策。\n",
            docPostmortemBody:
              "# {title}\n\n- **严重级别**：SEV-1 / SEV-2 / SEV-3\n- **持续时长**：\n- **影响面**：受影响接口、功能或用户比例\n\n## 1. 事件摘要\n\n用两三句话客观概括故障表现、触发原因与最终恢复手段（对事不对人）。\n\n## 2. 关键时间线（UTC+8）\n| 时间 | 事件 / 动作 |\n|---|---|\n| 00:00 | 变更发布 / 触发条件出现 |\n| 00:05 | 告警触发并开始排查 |\n| 00:12 | 定位直接原因并执行止血/回滚 |\n| 00:18 | 指标恢复正常，事件降级关闭 |\n\n## 3. 根因分析（5 Whys）\n1. 为什么发生表层异常？\n2. 为什么防线未能拦截？\n3. 为什么监控没有更早预警？\n4. 根本系统性诱因是什么？\n\n## 4. 做得好的地方与待改进项\n- **有效止血**：\n- **暴露短板**：\n\n## 5. 整改行动项（Action Items）\n| 类型 | 行动项 | 负责人 | 截止日期 | 状态 |\n|---|---|---|---|---|\n| 预防 | 补充回归测试与静态检查 | | | 待办 |\n| 探测 | 完善告警阈值与观测面板 | | | 待办 |\n",
            docApiSpecBody:
              '# {title}\n\n- **协议版本**：v1\n- **鉴权方式**：Bearer Token / HMAC\n- **幂等键**：`Idempotency-Key`\n\n## 1. 端点总览\n\n| 方法 | 路径 | 说明 | 限流 |\n|---|---|---|---|\n| GET | `/api/v1/resources` | 分页查询列表 | 120 req/min |\n| POST | `/api/v1/resources` | 创建资源 | 30 req/min |\n| PUT | `/api/v1/resources/:id` | 全量更新资源 | 60 req/min |\n\n## 2. 请求与响应契约\n\n### 请求载荷\n```json\n{\n  "id": "res_01",\n  "name": "example",\n  "options": {}\n}\n```\n\n### 成功响应（`200 OK`）\n```json\n{\n  "bizCode": 0,\n  "message": "ok",\n  "data": {}\n}\n```\n\n## 3. 业务错误码\n\n| HTTP 状态 | `bizCode` | 含义 | 客户端处理建议 |\n|---|---|---|---|\n| 400 | 400001 | 参数校验失败 | 高亮字段提示用户 |\n| 409 | 409001 | 版本冲突 / 乐观锁失败 | 拉取最新快照后重试 |\n\n## 4. 兼容性与变更记录\n- 遵循向后兼容扩展原则，禁止无版本变更破坏已有字段。\n',
            docRunbookBody:
              "# {title}\n\n- **服务名称**：\n- **所属团队 / 值班频道**：\n- **监控面板链接**：\n\n## 1. 服务依赖与架构简图\n- 列出上下游强依赖、弱依赖及降级后预期行为。\n\n## 2. 常见告警与排查步骤\n\n### 告警 A：错误率 > 1% 或 P99 延迟超阈值\n1. 检查最近 30 分钟发布与配置变更记录。\n2. 执行诊断命令确认进程存活、连接池与磁盘水位：\n```bash\ncurl -fsS http://127.0.0.1:8787/healthz\n```\n3. 查看错误聚合日志，确认是上游超时、数据库锁等待还是参数异常。\n\n## 3. 紧急止血开关与降级操作\n- **限流 / 降级开关**：写明配置键、生效方式与副作用。\n- **流量切换**：说明多实例或备份节点切换步骤。\n\n## 4. 回滚流程\n```bash\n# 确认上一稳定版本标识并执行回滚\n```\n\n## 5. 升级路径\n- 若 15 分钟内未能定位或止血，立即升级至对应模块负责人。\n",
            docSecurityBody:
              "# {title}\n\n- **评审范围**：\n- **数据密级**：公开 / 内部 / 敏感凭据\n\n## 1. 资产与信任边界\n- 列出核心敏感资产（密钥、令牌、用户代码库、数据库）。\n- 标注不可信输入入口（外部 HTTP、第三方回调、本地用户输入、模型工具调用）。\n\n## 2. STRIDE 威胁分析\n\n| 威胁类别 | 攻击面与场景 | 现有防线 | 剩余风险与待补措施 |\n|---|---|---|---|\n| 身份伪造 (Spoofing) | 伪造请求来源或越权令牌 | 边界鉴权校验 | 补充签名过期校验 |\n| 数据篡改 (Tampering) | 路径穿越或载荷注入 | 规范化路径校验与参数化查询 | 增加静态检查拦截 |\n| 信息泄露 (Info Disclosure) | 日志或报错打印密钥 | `Secret` 脱敏包装 | 审查日志输出链路 |\n| 拒绝服务 (DoS) | 超大附件或恶意高频请求 | 请求体上限与限流 | 补充超时与并发上限 |\n| 权限提升 (Elevation) | 未授权访问管理端点 | 基于角色的能力校验 | 添加回归权限单测 |\n\n## 3. 安全上线核对\n- [ ] 密钥不进仓库与日志\n- [ ] 高危输入全部在入口完成白名单/结构解码\n",
            docMigrationBody:
              "# {title}\n\n- **涉及存储**：SQLite / PostgreSQL / 对象目录\n- **是否可在线无停机执行**：是 / 否\n\n## 1. 变更前后对比\n- 列出新增表、字段变更、约束调整或文件目录结构变动。\n\n## 2. 分阶段迁移步骤（Expand & Contract）\n1. **阶段 1（兼容扩展）**：新增结构并保持旧读路径可用，启用双写。\n2. **阶段 2（离线/分批回填）**：按主键游标分批回填历史数据并限速，避免锁表。\n3. **阶段 3（校验切换）**：运行一致性比对脚本确认 0 误差后切换读路径。\n4. **阶段 4（安全清理）**：观察一个稳定周期后再移除旧字段或兜底逻辑。\n\n## 3. 一致性校验脚本\n```sql\n-- 在此写明核对行数、校验和与抽样比对查询\n```\n\n## 4. 回滚与恢复预案\n- 写明每一步如果失败如何止损、是否需要从快照恢复及预计恢复时间（RTO）。\n",
            docPerfBody:
              "# {title}\n\n- **测试环境**：硬件规格、数据集规模、并发模型\n- **压测工具**：\n\n## 1. 性能目标与基线\n\n| 指标 | 优化前基线 | 目标阈值 | 优化后实测 | 提升幅度 |\n|---|---|---|---|---|\n| QPS / 吞吐 | | | | |\n| P50 延迟 | | | | |\n| P99 延迟 | | | | |\n| 峰值内存 / CPU | | | | |\n\n## 2. 瓶颈定位与火焰图剖析\n- 记录锁竞争、频繁分配、序列化开销或 N+1 查询等关键瓶颈。\n\n## 3. 实施的优化措施\n1. **优化项一**：说明改动原理与局部权衡。\n2. **优化项二**：说明缓存策略或批处理改造。\n\n## 4. 容量评估与结论\n- 给出单机推荐并发上限、安全水位线与后续监控建议。\n",
            diagMsNodeGateway: "边缘网关 (Gateway)",
            diagMsNodeAuth: "鉴权服务 (Auth)",
            diagMsNodeCore: "核心业务 (Core)",
            diagMsNodeQueue: "异步队列 (Queue)",
            diagMsNodeMedia: "媒体计算 (Media)",
            diagMsNodeDb: "主数据库 (Primary DB)",
            diagMsEdgeAuth: "令牌校验",
            diagMsEdgeRpc: "内部 RPC",
            diagMsEdgeEmit: "投递任务",
            diagMsEdgeRead: "事务读写",
            diagMsEdgeStore: "状态落库",
            diagSeqClient: "客户端 App",
            diagSeqApi: "API 入口层",
            diagSeqGuard: "权限与校验",
            diagSeqDomain: "领域服务",
            diagSeqOutbox: "数据库 + Outbox",
            diagSeqBus: "实时事件流",
            diagSeqE1: "1. 请求",
            diagSeqE2: "2. 校验",
            diagSeqE3: "3. 执行",
            diagSeqE4: "4. 同事务落库",
            diagSeqE5: "5. 推送切片",
            diagErdUser: "用户 / 角色 (agent)",
            diagErdRepo: "代码仓库 (repo)",
            diagErdIssue: "工单 (issue)",
            diagErdSession: "执行会话 (session)",
            diagErdArtifact: "协作笔记",
            diagErdVersion: "版本快照 (version)",
            diagErdE1: "绑定仓库",
            diagErdE2: "派发会话",
            diagErdE3: "归属角色",
            diagErdE4: "生成笔记",
            diagErdE5: "1:N 快照",
            diagCiLint: "静态检查与格式",
            diagCiUnit: "单测与契约校验",
            diagCiBuild: "产物构建打包",
            diagCiCanary: "灰度环境发布",
            diagCiSmoke: "冒烟与观测检查",
            diagCiProd: "全量上线",
            diagCiE1: "通过",
            diagCiE2: "归档",
            diagCiE3: "部署",
            diagCiE4: "绿灯",
            diagCiE5: "放量",
            diagSmDraft: "草稿 (Draft)",
            diagSmQueued: "待执行 (Queued)",
            diagSmRunning: "运行中 (Running)",
            diagSmReview: "待验收 (In Review)",
            diagSmDone: "已完成 (Done)",
            diagSmCanceled: "已取消 (Canceled)",
            diagSmE1: "派发",
            diagSmE2: "开始运行",
            diagSmE3: "提交改动",
            diagSmE4: "打回修改",
            diagSmE5: "验收通过",
            diagSmE6: "关闭取消",
            sheetBenchTab1: "基准对比",
            sheetBenchTab2: "环境参数",
            sheetBenchColCase: "测试场景",
            sheetBenchColBaseline: "基线 QPS",
            sheetBenchColCurrent: "优化后 QPS",
            sheetBenchColP99: "P99 延迟 (ms)",
            sheetBenchColMem: "内存 (MB)",
            sheetBenchColStatus: "结论",
            sheetBenchR1Case: "列表分页查询 (1000 条)",
            sheetBenchR1Status: "达成 (+68%)",
            sheetBenchR2Case: "并发写入事务 (64 并发)",
            sheetBenchR2Status: "达成 (+52%)",
            sheetBenchR3Case: "大文档增量同步 (10k 节点)",
            sheetBenchR3Status: "达成 (-41% 延迟)",
            sheetBenchR4Case: "冷启动全量投影",
            sheetBenchR4Status: "观察中",
            sheetBenchEnvKey: "参数项",
            sheetBenchEnvVal: "配置值",
            sheetBenchEnvR1: "并发连接数",
            sheetBenchEnvR2: "数据集规模",
            sheetBenchEnvR3: "预热轮次",
            sheetTechTab: "评分矩阵",
            sheetTechColDim: "评估维度",
            sheetTechColWeight: "权重",
            sheetTechColOptA: "方案 A（原生集成）",
            sheetTechColOptB: "方案 B（外置服务）",
            sheetTechColNote: "评分依据",
            sheetTechR1Dim: "端到端延迟",
            sheetTechR1Note: "零进程间序列化往返",
            sheetTechR2Dim: "部署与运维成本",
            sheetTechR2Note: "单二进制交付，零额外守护进程",
            sheetTechR3Dim: "故障隔离能力",
            sheetTechR3Note: "外置进程崩溃不影响主宿主",
            sheetTechR4Dim: "开发交付周期",
            sheetTechR4Note: "复用现有契约与存储底座",
            sheetTechR5Dim: "长期扩展弹性",
            sheetTechR5Note: "支持后期按网关端口拆分",
            sheetTestTab: "回归用例",
            sheetTestColId: "编号",
            sheetTestColArea: "模块",
            sheetTestColCase: "用例描述",
            sheetTestColEnv: "测试层",
            sheetTestColOwner: "负责人",
            sheetTestColResult: "状态",
            sheetTestR1Area: "鉴权边界",
            sheetTestR1Case: "非法令牌拒绝并返回 401",
            sheetTestR1Env: "集成测试",
            sheetTestR1Owner: "服务端",
            sheetTestR1Res: "通过",
            sheetTestR2Area: "状态机",
            sheetTestR2Case: "并发冲突写入触发乐观锁保护",
            sheetTestR2Env: "单元测试",
            sheetTestR2Owner: "核心域",
            sheetTestR2Res: "通过",
            sheetTestR3Area: "桌面端界面",
            sheetTestR3Case: "明暗主题切换与快捷键响应正常",
            sheetTestR3Env: "端到端UI",
            sheetTestR3Owner: "前端",
            sheetTestR3Res: "通过",
            sheetTestR4Area: "数据库迁移",
            sheetTestR4Case: "旧库平滑对齐并校验无漂移",
            sheetTestR4Env: "冒烟测试",
            sheetTestR4Owner: "存储层",
            sheetTestR4Res: "待复核",
            sheetApiTab: "接口台账",
            sheetApiColMethod: "方法",
            sheetApiColPath: "路径",
            sheetApiColAuth: "鉴权",
            sheetApiColRate: "限流",
            sheetApiColOwner: "归属模块",
            sheetApiColStability: "稳定性",
            sheetApiR1Auth: "回环 / Bearer",
            sheetApiR1Rate: "无限制 (本地)",
            sheetApiR1Owner: "工单域",
            sheetApiR1Stab: "稳定 v1",
            sheetApiR2Auth: "令牌鉴权 (Bearer)",
            sheetApiR2Rate: "60 次/分钟",
            sheetApiR2Owner: "笔记域",
            sheetApiR2Stab: "稳定 v1",
            sheetApiR3Auth: "Bearer + 角色",
            sheetApiR3Rate: "30 次/分钟",
            sheetApiR3Owner: "会话域",
            sheetApiR3Stab: "灰度中",
            sheetApiR4Auth: "配对签名",
            sheetApiR4Rate: "10 次/分钟",
            sheetApiR4Owner: "远程门",
            sheetApiR4Stab: "稳定 v1",
            sheetUiReviewTab: "UI 走查清单",
            sheetUiReviewColTitle: "标题",
            sheetUiReviewColSeverity: "严重度",
            sheetUiReviewColStatus: "状态",
            sheetUiReviewColModule: "模块",
            sheetUiReviewColIssue: "关联工单",
            sheetUiReviewColAgent: "Agent 转工单与诊断",
            sheetUiReviewSevP0: "P0 阻塞",
            sheetUiReviewSevP1: "P1 体验",
            sheetUiReviewSevP2: "P2 润色",
            sheetUiReviewSevUx: "UX 建议",
            sheetUiReviewStOpen: "未解决",
            sheetUiReviewStFixing: "修复中",
            sheetUiReviewStResolved: "已解决",
            sheetUiReviewR1Title: "深色模式下侧栏边框对比度偏硬",
            sheetUiReviewR1Mod: "笔记 / 侧栏",
            sheetUiReviewR2Title: "表格末格 Tab 未自动追加新行",
            sheetUiReviewR2Mod: "笔记 / 文档编辑器",
            sheetUiReviewR3Title: "灯箱标注圆标在窄图边缘轻微裁切",
            sheetUiReviewR3Mod: "笔记 / 媒体层",
            dashSloP1: "核心可用性 (%)",
            dashSloP2: "P99 延迟 (ms)",
            dashSloP3: "错误预算剩余 (%)",
            dashSloP4: "近 7 天告警次数",
            dashSloServiceCol: "服务名",
            dashSloAvailCol: "可用率",
            dashSloP99Col: "P99 延迟",
            dashSloBudgetCol: "预算剩余",
            dashSloAlertsCol: "告警",
            dashSloR1: "接入网关 (Gateway)",
            dashSloR2: "核心状态 (Core)",
            dashSloR3: "协同与存储 (Storage)",
            dashSloR4: "实时订阅流 (SSE)",
            dashDoraP1: "周部署次数",
            dashDoraP2: "变更前置时间 (h)",
            dashDoraP3: "变更失败率 (%)",
            dashDoraP4: "平均恢复时长 (min)",
            dashDoraWeekCol: "周期",
            dashDoraDeployCol: "部署数",
            dashDoraLeadCol: "前置时间(h)",
            dashDoraCfrCol: "失败率(%)",
            dashDoraMttrCol: "恢复耗时 (分)",
            slidesArchS1Sub: "背景目标、系统边界与核心权衡",
            slidesArchS1Notes: "开场 2 分钟先对齐本次评审要解决的核心约束与非目标。",
            slidesArchS2Title: "背景与核心约束",
            slidesArchS2Sub: "为什么现有方案不足以支撑下一步演进",
            slidesArchS2B1: "延迟与一致性指标要求",
            slidesArchS2B2: "存量数据兼容性与迁移窗口",
            slidesArchS2B3: "单机与远程多端同步边界",
            slidesArchS2Notes: "明确哪些指标是硬约束，哪些可以分阶段演进。",
            slidesArchS3Title: "目标架构与模块分层",
            slidesArchS3Sub: "单向依赖有向无环图与进门一次解码",
            slidesArchS3B1: "边界层只做解码与鉴权转发",
            slidesArchS3B2: "核心领域规则保持纯函数可测",
            slidesArchS3B3: "持久化统一收口于单一服务层",
            slidesArchS3Notes: "结合结构图讲解请求主线与异常恢复路径。",
            slidesArchS4Title: "关键技术权衡",
            slidesArchS4Sub: "方案对比与风险控制",
            slidesArchS4B1: "已选方案的长期收益与代价",
            slidesArchS4B2: "降级开关与灰度回滚策略",
            slidesArchS4B3: "性能压测与容量水位验证",
            slidesArchS4Notes: "重点回应评审人最关心的回滚与并发安全性问题。",
            slidesArchS5Title: "交付里程碑与行动项",
            slidesArchS5Sub: "分阶段落地排期与验收标准",
            slidesArchS5B1: "阶段一：核心骨架与契约落定",
            slidesArchS5B2: "阶段二：集成联调与压测验收",
            slidesArchS5B3: "阶段三：灰度放量与全量上线",
            slidesArchS5Notes: "确认评审结论、阻塞依赖与各阶段责任人。",
            slidesRelS1Sub: "新能力总览、核心收益与现场演示",
            slidesRelS1Notes: "控制在 15 分钟内，重点讲清楚解决了什么痛点。",
            slidesRelS2Title: "为什么做这次升级",
            slidesRelS2Sub: "从用户与研发高频痛点出发",
            slidesRelS2B1: "上线前人工核对耗时且易漏项",
            slidesRelS2B2: "跨模块排查链路长、缺乏统一视图",
            slidesRelS2B3: "关键指标与回归基线缺少自动化门禁",
            slidesRelS2Notes: "用 1-2 个真实故障或卡点案例开场最有共鸣。",
            slidesRelS3Title: "核心功能与架构亮点",
            slidesRelS3Sub: "做对了哪些关键设计",
            slidesRelS3B1: "声明式模板与结构化目录落盘",
            slidesRelS3B2: "零额外网络往返的本地沙盒预览",
            slidesRelS3B3: "双端词典与自动化契约测试守门",
            slidesRelS3Notes: "展示核心流程图或现场操作录屏。",
            slidesRelS4Title: "线上效果与性能数据",
            slidesRelS4Sub: "实测收益对比",
            slidesRelS4B1: "核心操作响应耗时降低 45%",
            slidesRelS4B2: "自动化回归覆盖率提升至 95%+",
            slidesRelS4B3: "零破坏性变更平滑升级",
            slidesRelS4Notes: "用真实对比数据收口价值。",
            slidesRelS5Title: "下一步计划与 Q&A",
            slidesRelS5Sub: "后续演进路线与反馈收集",
            slidesRelS5B1: "补齐更多团队自定义模板能力",
            slidesRelS5B2: "打通工单流转一键沉淀到笔记库",
            slidesRelS5B3: "欢迎在团队频道留下使用反馈",
            slidesRelS5Notes: "预留 5 分钟问答并记录反馈问题。",
            protoApiTitle: "接口报文与 Schema 沙盒",
            protoApiSub: "离线格式化 JSON、检查字段类型并一键生成 cURL 请求",
            protoApiBtnPretty: "格式化 JSON",
            protoApiBtnMinify: "压缩",
            protoApiBtnCopy: "生成 cURL",
            protoApiPayloadLabel: "请求 JSON 载荷",
            protoApiCurlLabel: "生成命令",
            protoApiValid: "JSON 语法合法",
            protoApiInvalid: "JSON 解析错误：",
            protoCompTitle: "交互组件状态实验台",
            protoCompSub: "快速核验组件在正常、加载、空态、报错及不同视口与明暗主题下的表现",
            protoCompStateLabel: "组件状态",
            protoCompThemeLabel: "外观主题",
            protoCompWidthLabel: "预览宽度",
            protoCompStateDefault: "正常",
            protoCompStateLoading: "加载中",
            protoCompStateEmpty: "空数据",
            protoCompStateError: "报错态",
            protoCompThemeLight: "浅色",
            protoCompThemeDark: "深色",
            protoCompCardTitle: "服务部署状态卡",
            protoCompCardBody: "当前版本 v2.4.0 已在 3 个可用区健康运行，P99 延迟 18ms。",
            protoCompLoadingText: "正在拉取最新健康状态与指标…",
            protoCompEmptyText: "暂无符合条件的运行实例，可调整筛选条件或新建部署。",
            protoCompErrorText: "连接超时 (504)：上游状态聚合接口未在 3000ms 内响应，请重试。",
            designDesktopName: "桌面端工作台",
            designMobileName: "移动端伴侣",
            designPropDensity: "视图密度",
            designPropBanner: "展示公告横幅",
            designPropCta: "主按钮文案",
            designPropCtaDefault: "安装为桌面应用",
            designHeroSub: "全原生双端实时协同，一处修改多画板同步响应。",
            designMetricsTitle: "核心指标契约",
            designActionTitle: "桌面打包配置",
            dsButtonTitle: "按钮 Button",
            dsButtonSummary: "用于触发明确动作；同一操作栏仅保留 1 个 primary 主操作。",
            dsButtonDo: "动词开头写明结果，例如「保存并发布」",
            dsButtonDont: "避免在同一操作栏并列两个主按钮",
            dsBadgeTitle: "徽章 Badge",
            dsBadgeSummary: "轻量状态与分类标签，保持简短可读。",
            dsBadgeDo: "控制在 2–4 个字或短单词内",
            motionCh1: "开场引子",
            motionCh2: "核心特性揭幕",
            motionCh3: "行动收尾",
            motionSc2Headline: "离线零依赖，直接装成独立桌面应用",
            motionSc2CardTitle: "纯时间确定性渲染",
            motionSc2CardBody: "任意时刻 t 始终对应一致的关键帧进度与缓动轨迹",
            motionSc3Headline: "立即在工作台探索并导出",
            sbTone: "暖纸胶片 · 克制沉稳",
            sbS1Scene: "开场 · 工作台全景",
            sbS1Visual: "清晨光线洒在桌面工作台，卡片与时间线逐层展开。",
            sbS1Dialogue: "把每一次频道里的灵感，直接沉淀为可运行的笔记。",
            sbS2Scene: "演示 · 一键独立安装",
            sbS2Visual: "点击右上角安装按钮，交互应用以透明沉浸标题栏窗口弹出。",
            sbS2Dialogue: "无需浏览器标签页，它本身就是一个趁手的 Mac 桌面工具。",
            sbS3Scene: "收尾 · 本地持久运行",
            sbS3Visual: "特写聚焦番茄钟与波形示波器在独立窗口里稳定跳动。",
            sbS3Dialogue: "离线可用，随时唤醒，专为专注与创作而生。",
            artDocCalloutTitle: "核心结论与约束",
            artDocLead: "说明背景、核心方案与需要团队协同拍板的边界。",
            artDocColItem: "交付事项",
            artDocColOwner: "负责方",
            artDocColStatus: "进展",
            artDocRow1: "方案设计与边界确认",
            artDocRow2: "实现与双主题验收",
            artDocTodo: "补充关键依赖、链接关联工单并发起评审",
            artProtoBadge: "单页沙箱",
            artProtoCta: "运行示例动作",
          },
        },
        search: {
          title: "搜索笔记",
          placeholder: "搜索笔记和素材…",
          empty: "未找到匹配的笔记或素材",
          typeMedia: "素材",
          scopeAll: "全部",
          scopeArtifacts: "笔记",
          scopeMedia: "素材",
        },
      },
    },
    "web.media": {
      speech: {
        title: "单人语音生成",
        notice:
          "将文字发送到下方的 MOSS 账号，生成单人语音，可能产生费用。不会自动播放；Flash 流式播放也需手动开始。取消只停止本机等待，不代表供应商停止处理或计费。生成音频每个文件最多 512 MB；超过 25 MiB 的结果保存在仅你可访问的 Media 存储中，与上传输入共用 2 GiB 配额，不能发布到频道。",
        configure: "请先在 AI 服务中选择语音生成连接和 Flash 或 Pro 模型。",
        binding: "{account} · {connection} · {model} · 配置版本 {revision}",
        refresh: "刷新连接配置",
        voice: "音色",
        voiceHint: "音色属于下方显示的账号。音色可见不代表生成权限或效果已经验证。",
        chooseVoice: "选择账号音色",
        firstVoices: "重新加载音色首页",
        nextVoices: "下一页音色",
        emptyVoices: "此账号在这一页没有返回音色。",
        format: "音频格式",
        execution: "执行方式",
        synchronous: "等待生成结果",
        asynchronous: "可恢复的异步任务",
        downloadOnly: "此格式在当前设备上仅提供下载；原始 PCM 不包含可直接播放的参数。",
        resume: "恢复查询原任务",
        text: "要朗读的文字（最多 10,000 字符）",
        submit: "生成语音",
        pending:
          "请求 ID、原账号、配置版本、音色、文字与格式已固定。重试同一提交只会取回同一任务，不会重新生成结果未知的请求；要修改输入或再次生成，请明确开始新请求。",
        new: "新的语音请求",
        history: "最近的语音任务",
        empty: "还没有语音任务。先配置语音连接，选择音色并输入文字。",
        save: "保存音频",
        publish: "发布音频",
      },
      understanding: {
        title: "理解图片与视频",
        notice:
          "选 1–5 张图片（每张不超过 30 MB）或一个视频（不超过 200 MB），不要混传。文件先存到这台电脑，经你确认后才发给下方的 MOSS 连接，可能产生费用。停止等待不代表供应商停止处理。",
        configure: "请先在 AI 服务中选择图片与视频理解的连接。",
        prompt: "想让模型说明什么？",
        tokens: "最多输出多少 token",
        executor: "执行方式／授权频道",
        direct: "现在由我提交",
        authorize: "登记主助手授权",
        authorizationNotice: "仅登记这份问题、输入和输出上限，不立即上传到 MOSS。所选频道的主助手可在 15 分钟内替你执行一次；取消、过期或服务端重启后失效。",
        authorization: "已授权频道 {channel}。发送给主助手后才开始执行；授权在登记后 15 分钟失效。",
        delegate: "发送给主助手",
        delegated: "已发送给主助手",
        delegation: "请执行我已授权的媒体理解任务 {id}，完成后告诉我结果。",
        consent: "我同意将这些文件和问题发送到上方的 MOSS 连接。",
        uploading: "正在将选中的文件保存到本机…",
        stopUpload: "停止本机上传",
        submit: "提交理解",
        new: "新的理解请求",
        newAsk: "开始新的请求？这可能再次上传并产生费用，不会找回先前未知的结果。",
        pending: "已保留请求 ID；重复提交不会再次上传或推理。要换一个问题，请明确开始新的请求。",
        history: "最近的理解任务",
        truncated: "结果不完整，已收到的文字保留在下方。要增加输出上限，需要发起新请求，可能再次计费。",
        usage: "供应商回报：输入 {input} token · 输出 {output} token · 总计 {total}",
        save: "将文字存为笔记",
        open: "打开保存的笔记",
        cleanup: "清理远端文件",
        cleanupAsk: "删除已知远端文件并释放本机输入的保留？供应商可能还在处理结果未知的请求。没有确认 ID 的上传可能仍有文件，需要人工核对；这不会重复理解。",
      },
      sourceUser: "来源：你",
      sourceAgent: "来源：主助手 {agent} · 频道 {channel}",
      usage: "厂商报告：{images} 张 · {width} × {height}",
      usageUnknown: "尚无厂商用量结果；不代表未计费。",
      prompt: "提示词 / 布局 JSON",
      format: "输入方式",
      text: "文生图",
      layout: "布局生图",
      width: "宽度",
      height: "高度",
      advanced: "高级参数",
      seed: "随机初值（可选）",
      steps: "推理步数（可选）",
      guidance: "引导系数（可选）",
      negative: "负向提示词",
      enhance: "增强提示词",
      watermark: "保留可见水印",
      generate: "提交生成",
      resubmit: "重试同一提交",
      new: "新建生成",
      newAsk: "创建新的生成请求？新请求可能再次计费，不会恢复上一请求的未知结果。",
      notice: "提交会把输入发送给 MOSS，可能产生费用。超时或取消等待不代表厂商停止计算；不会自动重新生成。",
      pending: "这份输入已经提交。网络中断时可重试同一提交；要修改参数或再次生成，请明确新建生成。",
      empty: "还没有生成任务。先配置生图连接，再提交提示词。",
      history: "最近的生成任务",
      cancel: "取消等待",
      cancelAsk: "停止本机等待？厂商可能仍在生成或计费。",
      retry: "只重试下载",
      releasePreview: "查看本机音频释放范围",
      release: "释放本机音频",
      releaseAsk: "释放未共享的本机音频，并永久放弃此任务的恢复和下载重试？转写、音色、已发布附件和记录仍保留；远端处理和计费可能继续，不会重新生成音频。",
      save: "保存图片",
      channel: "发布到频道",
      chooseChannel: "选择频道",
      publish: "发布图片",
      published: "已发布",
    },
    "web.memory": {
      memory: {
        yours: "你记的",
        orchestrators: "主助手替它记的",
        sessions: "{name} 记的",
        own: "它自己记的",
        intro:
          "这个角色派出去的执行会话共用一份记忆。每一轮开始，和这一轮有关的几条放在它收到的话前面；一轮结束，它在汇报里写的「记住：」那几行，和这件活做到哪了，记进来。",
        issues: "手上的工单",
        noIssues: "它的执行会话还没做完过一轮。",
        helper: "执行会话",
        allRepos: "所有仓库",
        notes: "记下的",
        all: "全部",
        emptyHere: "这一栏没有。",
        nothing: "还没记下什么。执行会话在汇报里写「记住：」，或者你在上面替它记。",
        neverRecalled: "还没想起过",
        fading: "快忘了：记满 {keep} 条时最先丢",
        inSource: "在 {source} 里",
        forgetThere: "要删到 {source} 里删",
        sources: "记忆从哪来",
        on: "在用",
        off: "没接上：{why}",
        listed: "记下的列在下面",
        unlisted: "不在这里列出",
        forgettable: "能在这里忘掉",
        forgetElsewhere: "要删到它那里删",
        transcripts: "收整段干活的对话",
        sourcesNote: "在开头的「设置」里接上、关掉，或改读写。",
        next: "下回开工会想起",
        preview: "{n} 条 · {chars} / {limit} 字",
        where: "在哪个仓库开工",
        pick: "选仓库",
        words: "这一轮的话",
        wordsHint: "这一轮的话（可以不填）",
        blank: "在这个仓库里开工，什么也想不起来。",
        noRepos: "还没有仓库。",
        orchestratorReading: "在读主助手的记忆……",
        orchestratorIntro: "主助手开工时和每次压缩后读一遍记忆；中间记下、忘掉的，它下一句就知道。",
        orchestratorNothing: "还没记下什么。跟主助手说「记住……」，或者你在上面替它记。",
        orchestratorOwn: "主助手自己记的",
        told: "你交代的",
        note: "替它记一条",
        noteRepo: "比如：clock-in 的测试用 pnpm test，别用 npm",
        noteOrchestrator: "比如：提交信息写中文；周末别派夜班",
        repo: "仓库",
        repoHint: "仓库（可以不填）",
        noteHint: "写成下次一看就懂的一句话。",
        noteHintRepo: "写成下次一看就懂的一句话。仓库留空就是所有仓库都用得上。",
        forget: "忘掉",
        recalled: "想起过 {n} 次",
        recalledLast: "想起过 {n} 次，上次 {last}",
        unavailable: "读不到记忆：{why}",
        retry: "重试",
      },
    },
    "web.note": {
      card: { version: "第 {version} 稿", open: "打开「{title}」" },
      preview: { blocks: "{n} 个块", slides: "{n} 页" },
      page: {
        delete: "删除",
        deleteAsk: "删除「{title}」？",
        deleteDetail: "它的历史版本和文件一并删除；频道里的卡片还在。",
        deleted: "已删除「{title}」",
        gone: "这篇笔记已经删掉了，或者没有这篇笔记。",
        new: "新建笔记",
        none: "还没有笔记：写个标题新建一篇，或者让执行会话交一份上来。",
        all: "全部笔记",
        title: "标题",
        more: "更多",
        rail: "这篇的旁注",
        railShow: "打开旁注",
        railHide: "收起旁注",
        backToLibrary: "返回笔记列表",
        previewTab: "预览",
        filesTab: "文件",
        viewMode: "视图模式",
        liveVersion: "实时",
        suggestMode: "建议模式",
        suggestModeHint: "你的修改正以建议形式记录，接受后才写入正文",
        directory: "目录",
        newFileLabel: "新文件路径",
        discard: "放弃更改",
        syncing: "同步中…",
        syncPending: "待同步",
        unsaved: "未保存",
        deleteFileTitle: "删除文件？",
        deleteFileAsk: "删除文件「{path}」？",
        snapshotNote: "手动快照",
      },
      tree: { title: "页面树", newRoot: "新建页面", newChild: "添加子页面", moveToRoot: "移到顶层", empty: "页面树里还没有笔记" },
      links: {
        outgoing: "引用去向 ({n})",
        backlinks: "反向链接 ({n})",
        agentDiscovered: "Agent 发现 · {reason}",
        missingNote: "已删除的笔记",
        missingIssue: "已删除的工单",
        missingEntity: "已删除的条目",
        relation: {
          link: "引用",
          embed: "嵌入",
          mentions: "提及",
          primary_thread: "主讨论串",
          discusses: "关联讨论",
          primary_project: "主项目",
          in_project: "所属项目",
          related: "相关",
          duplicate: "重复",
          helper_session: "执行会话",
        },
      },
      doc: {
        addBlock: "添加内容块",
        slidesCount: "{n} 页",
        emptyHint: "点击开始写，或输入 / 插入内容块",
        empty: "空白文档——添加一个内容块开始",
        presenter: "演示模式",
        outline: "大纲",
        bold: "加粗",
        italic: "斜体",
        inlineCode: "行内代码",
        strike: "删除线",
        link: "关联笔记或工单",
        moveUp: "上移",
        moveDown: "下移",
        duplicate: "复制",
        convertToIssue: "转为工单",
        turnInto: "转换为",
        add: "添加",
        groupInsert: "插入块",
        insertBefore: "在上方插入块",
        insertAfter: "在下方插入块",
        groupBlockOptions: "当前块设置",
        groupActions: "块操作",
        tocTitle: "目录",
        tocEmpty: "添加标题后自动生成目录",
        listItemPlaceholder: "列表项…",
        todoPlaceholder: "待办事项…",
        quotePlaceholder: "引用内容…",
        attributionPlaceholder: "出处（可选）",
        headingPlaceholder: "{level} 级标题",
        toggleTitlePlaceholder: "折叠标题…",
        toggleBodyPlaceholder: "折叠内容…",
        collapseChildren: "收起子块",
        expandChildren: "展开子块",
        hiddenChildren: "{n} 个子块已收起",
        calloutPlaceholder: "提示正文…",
        addCol: "新增列",
        addRow: "新增行",
        tableAlign: "切换列对齐",
        tableMoveColLeft: "列左移",
        tableMoveColRight: "列右移",
        tableInsertColAfter: "右侧插入列",
        tableDeleteCol: "删除列",
        tableInsertRowBelow: "下方插入行",
        tableDeleteRow: "删除行",
        bookmarkOpen: "打开链接",
        bookmarkEdit: "编辑书签",
        titleOptional: "标题（可选）",
        mediaKind: { image: "图片", video: "视频", audio: "音频" },
        descOptional: "描述（可选）",
        columnsCount: "{n} 栏",
        slideLabel: "第 {n} 页",
        slideTitlePlaceholder: "幻灯片标题…",
        speakerNotesPlaceholder: "演讲者备注…",
        noBeforeAsset: "暂无对比前素材",
        noAfterAsset: "暂无对比后素材",
        previewTitle: "沙箱预览",
        previewEmpty: "{entry} 还没有内容。让 Agent 写入这个文件，或在右上角改成别的入口。",
        selectBase: "选择多维库",
        selectIssue: "选择工单",
        issuesTitle: "工单 ({n})",
        repoFilter: "仓库筛选",
        statusFilter: "状态（如 todo）",
        tagFilter: "标签",
        chartTabChart: "图表",
        chartTabTable: "数据表",
        chartExportSvg: "导出 SVG",
        chartExportPng: "导出 PNG",
        chartExportCsv: "导出 CSV",
        chartKindBar: "柱状图",
        chartKindLine: "折线图",
        chartKindArea: "面积图",
        chartLabels: "横轴标签（逗号分隔）",
        chartSeriesName: "序列名",
        chartAddSeries: "添加序列",
        chartPasteCsv: "粘贴 CSV / TSV 覆盖数据",
        chartBindBase: "绑定多维库数据源",
        chartNoBase: "静态内联数据",
        chartLegendSolo: "点击显隐，Alt+点击单选",
        mathEmpty: "点击输入公式",
        mathRenderError: "公式无法渲染：{error}",
        mathDisplay: "独行",
        mathInline: "行内",
        diagramFitView: "适应窗口",
        diagramCopySource: "复制源码",
        diagramEditSplit: "编辑图谱",
        diagramPreviewError: "语法有误，保留上次有效渲染",
        diagramEmpty: "还没有图谱源码，点右上角编辑。",
        kpiDelta: "变化量",
        kpiTones: { info: "中性", ok: "向好", warn: "留意", bad: "变差" },
        baseRowsAll: "全部行",
        baseRowsLimit: "显示 {n} 行",
        reviewTemplateTitle: "问题—解法—三态视觉走查表",
        reviewDefaultColSolution: "建议解法",
        reviewDefaultColBefore: "现状 Before 图",
        reviewDefaultColProposed: "建议改法图",
        reviewDefaultColAfter: "改后 After 验收图",
        reviewModeSideBySide: "三态并排对照",
        reviewModeSlider: "Before / After 滑杆",
        reviewPrevRow: "上一条",
        reviewNextRow: "下一条",
        reviewEmptyStage: "暂无截图",
        batchSelected: "已选 {n} 块",
        batchMoveUp: "上移所选",
        batchMoveDown: "下移所选",
        batchDuplicate: "复制所选",
        batchDeleted: "已删除 {n} 块",
        batchDelete: "删除所选",
        batchCopyMd: "复制为 Markdown",
        columnsUnstack: "拆散为普通块",
        columnsInsertLeft: "左侧插入栏",
        columnsInsertRight: "右侧插入栏",
        columnsRemoveCol: "删除此栏",
        columnsResetRatio: "均分栏宽",
        columnsDropHere: "拖入此处分栏",
        suggestionSameText: "仅格式或空白变化",
        suggestionAccept: "接受 ⌥↵",
        suggestionReject: "忽略 ⌥⌫",
        suggestionDiffLabel: "协同建议",
        suggestionYours: "你的建议",
        suggestionWithdraw: "撤回",
        calloutTones: { info: "信息", tip: "提示", warn: "注意", danger: "危险", note: "备注" },
        slashFamily: { text: "文本", layout: "布局与结构", link: "链接", render: "图表与渲染", media: "媒体", entity: "数据与工单" },
        slashMore: "更多块（{n}）",
        slashLess: "收起更多",
        slash: {
          prose: { label: "正文", desc: "普通段落，支持双链与 #工单引用" },
          heading1: { label: "一级标题", desc: "大章节标题" },
          heading2: { label: "二级标题", desc: "中章节标题" },
          heading3: { label: "三级标题", desc: "小节标题" },
          listBullet: { label: "无序列表", desc: "项目符号列表" },
          listOrdered: { label: "有序列表", desc: "数字编号列表" },
          todo: { label: "待办事项", desc: "可勾选的任务项" },
          quote: { label: "引用", desc: "带出处的引述块" },
          divider: { label: "分割线", desc: "水平分隔线" },
          toggle: { label: "折叠块", desc: "可展开收起的嵌套内容区" },
          callout: { label: "提示框", desc: "带语义色调的高亮提示" },
          code: { label: "代码块", desc: "支持语法高亮的代码段" },
          table: { label: "表格", desc: "支持列对齐的可编辑表格" },
          bookmark: { label: "网页书签", desc: "富链接卡片" },
          embed: { label: "外部富嵌入", desc: "YouTube、B站、X 与网页隐私门面卡片" },
          toc: { label: "目录", desc: "根据标题实时生成大纲" },
          math: { label: "数学公式", desc: "LaTeX 公式块" },
          svgArtifact: { label: "交互式架构画布", desc: "可点击分步导览的 SVG 架构图并联动控件" },
          motionScene: { label: "Dolly 2D 动效", desc: "WebView 矢量场景树与单帧时间轴动效" },
          columns: { label: "分栏布局", desc: "并排 2–4 栏排版" },
          columns3: { label: "三栏布局", desc: "创建三栏并排排版" },
          columns4: { label: "四栏布局", desc: "创建四栏并排排版" },
          widget: { label: "QuickJS 小程序块", desc: "在隔离沙箱内原生运行自定义计算器、看板与交互微应用" },
          pageBreak: { label: "幻灯片分页", desc: "将文档拆分为演示分页" },
          kpi: { label: "指标卡片", desc: "核心指标与变化趋势卡" },
          chart: { label: "图表", desc: "柱状图、折线图与面积图" },
          diagram: { label: "架构图", desc: "Mermaid 流程图与架构图" },
          compare: { label: "前后对比", desc: "并排或聚焦图片对比" },
          media: { label: "媒体", desc: "嵌入图片、音频或视频" },
          aiImage: { label: "AI 异步生图", desc: "后台非阻塞出图，满意后再一键导入正文或封面" },
          preview: { label: "原型预览", desc: "隔离沙箱 HTML 预览" },
          baseEmbed: { label: "嵌入多维库", desc: "内嵌多维数据表" },
          issueCard: { label: "工单卡片", desc: "内嵌实时工单状态卡" },
          issueList: { label: "工单列表", desc: "按条件筛选的实时工单列表" },
          reviewTable: { label: "走查对比表", desc: "问题描述、建议解法与 Before / 建议改法 / After 截图对照表" },
        },
        blockEdit: "编辑",
        issueListFilter: "筛选工单",
      },
      base: {
        table: "表格",
        board: "看板",
        gallery: "画廊",
        timeline: "时间线",
        addRowInline: "新增",
        addRow: "新增一行",
        runAgentColumn: "运行 Agent",
        runningAgentColumn: "运行中…",
        agentRanToast: "已对 {n} 行执行 Agent 列",
        filterPlaceholder: "筛选行…",
        empty: "暂无数据行",
        rowsCount: "{n} 行",
        uncategorized: "未分类",
        addSummary: "添加汇总",
        summary: {
          count: "计数",
          countEmpty: "空值数",
          countFilled: "已填数",
          percentFilled: "填充率",
          unique: "唯一值数",
          sum: "求和",
          avg: "平均",
          min: "最小",
          max: "最大",
        },
        drawerLayout: "切换为{mode}",
        deleteRowAsk: "删除「{title}」这一行？",
        deleteRowPlain: "这一行的所有单元格一并删除。",
        deleteRowConfirm: "这一行的页面也会一并删除。",
        createOption: "新建选项「{value}」",
        clearValue: "清空",
        drawerSide: "右侧抽屉",
        drawerModal: "居中宽窗",
        drawerFull: "全屏页面",
        promoteToTree: "显示到页面树",
        hideFromTree: "不在页面树中显示",
        addColumn: "新增列",
        addOption: "添加选项",
        addOptionPlaceholder: "新选项名称，回车添加",
        columnName: "列名",
        columnKind: "类型",
        columnDesc: "字段说明",
        requiredField: "必填",
        uniqueField: "唯一值",
        allowCreateOption: "允许新建选项",
        deleteColumnAsk: "删除「{name}」这一列？",
        deleteColumnDetail: "这一列在每一行里的值一并删除。",
        deleteColumn: "删除列",
        deleteRow: "删除行",
        requiredHint: "这一列不能留空",
        uniqueHint: "每一行的值都不能重复",
        allowCreateHint: "填写时可以输入新的选项；不勾选则只能从已有选项里选",
        kindChangeWarning: "从「{from}」改为「{to}」后，这一列已有的值会按新类型转换，转换不了的会清空。",
        confirmKindChange: "确认改类型",
        colMenu: {
          sortAsc: "升序排列",
          sortDesc: "降序排列",
          group: "按此字段分组",
          hide: "隐藏字段",
          freeze: "冻结此列",
          unfreeze: "取消冻结",
          edit: "编辑字段…",
        },
        constraintsTitle: "值域约束",
        minValue: "最小值",
        maxValue: "最大值",
        pattern: "正则格式",
        formulaPlaceholder: "如 {单价} * {数量}",
        agentPrompt: "Agent 提示词模板",
        optionsList: "候选项",
        toolbarFilter: "筛选",
        filterSummary: "筛选 · {n}",
        sortSummary: "排序 · {field} {dir}",
        sortCount: "排序 · {n}",
        sortAsc: "升序",
        sortDesc: "降序",
        groupSummary: "分组 · {field}",
        toolbarSort: "排序",
        toolbarGroup: "分组",
        toolbarFields: "字段",
        rowHeight: "行高",
        rowHeightCompact: "紧凑",
        rowHeightDefault: "默认",
        rowHeightComfortable: "宽松",
        toolbarSearch: "搜索",
        addView: "新建视图",
        addFilterRule: "添加条件",
        addSortRule: "添加排序",
        conjunctionAnd: "且",
        conjunctionOr: "或",
        hideEmptyGroups: "隐藏空分组",
        showEmptyFields: "显示空字段",
        ascending: "升序",
        descending: "降序",
        noSorts: "暂未设置排序规则",
        noFilters: "暂未设置筛选条件",
        gallerySettings: "画廊陈列",
        coverColumn: "封面列",
        aspectRatio: "画幅比例",
        aspect2x3: "2:3 竖版书封",
        aspect16x9: "16:9 横版海报",
        aspect1x1: "1:1 方卡",
        aspectAuto: "自动",
        cardFit: "填充方式",
        fitCover: "裁切铺满",
        fitContain: "完整显示",
        agentStatus: {
          idle: "待执行",
          queued: "排队中",
          running: "执行中",
          working: "处理中",
          done: "已完成",
          completed: "已完成",
          spawned: "已派单",
          failed: "失败",
          error: "出错",
        },
        kinds: {
          text: "文本",
          number: "数字",
          select: "单选",
          multiSelect: "多选",
          date: "日期",
          checkbox: "复选",
          media: "媒体",
          issueRef: "工单",
          agentRef: "角色",
          agentAction: "Agent 动作",
          noteRef: "笔记",
          formula: "公式",
          rating: "评分",
          progress: "进度",
          url: "网址",
          compare: "对比",
        },
        ratingStar: "{n} 星",
        editValue: "编辑",
      },
      media: {
        storyboard: "分镜板",
        motion: "动效",
        grid: "网格",
        animatic: "动态预览",
        loop: "循环",
        shot: "镜头",
        transcriptPreview: "转写预览",
        videoPreview: "播放预览",
      },
      annotation: {
        show: "显示标注",
        hide: "隐藏标注",
        unresolvedOnly: "仅看未解决",
        addMode: "框选标注",
        addModeHint: "在图片上点击或拖拽框选新增标注",
        openCount: "未解决 {open}/{total}",
        defaultTitle: "走查项 #{n}",
        titlePlaceholder: "标注标题…",
        bodyPlaceholder: "评审说明或期望修改…",
        resolve: "标为已解决",
        reopen: "重新打开",
        edit: "编辑标注",
        save: "完成",
        delete: "删除标注",
        createIssue: "转为工单",
        openIssue: "查看工单",
        jumpToRow: "对应清单行",
        jumpToPin: "标注 #{n}",
        zoom: "灯箱放大查看",
        severity: { p0: "P0 阻塞", p1: "P1 体验", p2: "P2 润色", ux: "UX 建议" },
        status: { open: "未解决", resolved: "已解决" },
      },
      files: { codeMode: "源码", htmlPreviewMode: "网页预览" },
      issue: { linkPlaceholder: "搜索笔记…", new: "新建笔记" },
      blocks: { saved: "都存好了", user: "你", start: "从这里开始写……" },
      canvas: { label: "打开的笔记", close: "关掉", openPage: "在笔记页打开" },
      suggestions: { title: "建议（{n}）", you: "你", agentSession: "执行会话", by: "{name}建议：", accept: "接受", delete: "删除这一块" },
      types: { doc: "块文档", base: "多维库", canvas: "自由画布", media: "媒体记录" },
      timeline: {
        title: "历史记录",
        savedVersions: "已保存版本",
        commits: "变更记录",
        loading: "正在载入历史…",
        empty: "还没有可回放的提交",
        backToLive: "回到最新",
        previewBanner: "历史只读预览 · {summary}",
        versionBanner: "正在查看第 {version} 稿（只读）{note}",
        turn: "第 {n} 轮",
        restore: "恢复到此版本",
        restored: "已恢复到所选版本",
        fork: "分叉为新笔记",
        forkTitle: "{title}（分支）",
        forked: "已分叉为「{title}」",
        undoTurn: "撤销此轮改动",
        undoneOrigin: "已撤销该来源的改动",
        compact: "压缩历史",
        compacted: "已压缩历史快照",
      },
      edit: { save: "存成新的一稿", saved: "存成了第 {version} 稿" },
      whiteboard: {
        pan: "平移",
        select: "选择",
        rect: "矩形",
        sticky: "便签",
        card: "卡片",
        diamond: "菱形",
        text: "文字",
        container: "分区容器",
        pen: "画笔",
        sticker: "贴纸",
        arrow: "连线箭头",
        timeline: "时间线",
        undo: "撤销",
        redo: "重做",
        duplicate: "复制",
        chatWithOrchestrator: "问助手",
        templateTimeline: "时间线模板",
        templateArchitecture: "架构图模板",
        inspector: "属性检查器",
        label: "标题",
        body: "正文",
        noSticker: "无贴纸",
        save: "保存",
        entryJson: "条目 JSON",
        saveJson: "保存 JSON",
        exportedSvg: "已导出 SVG",
        exportedPng: "已导出 PNG",
        exportedJson: "已导出 JSON",
        exportedJsonCanvas: "已导出 JSON Canvas",
        deleteSelected: "删除选中",
        zoomIn: "放大",
        zoomOut: "缩小",
        fitView: "适应画布",
        elements: "{n} 个元素",
        emptyHint: "从底部工具栏放置卡片、时间线、连线与贴纸，或一键载入模板开始协作",
        fillDefault: "默认",
        fillSun: "暖黄",
        fillPeach: "暖橘",
        fillLeaf: "叶绿",
        fillWater: "湖蓝",
        fillLavender: "淡紫",
        fillBerry: "莓红",
        fillSide: "灰底",
        curveSmooth: "平滑曲线",
        curveOrthogonal: "直角折线",
        curveStraight: "直线",
        styleSolid: "实线",
        styleDashed: "虚线",
        meeting: {
          toggle: "会议模式",
          exit: "结束会议",
          statusListening: "语音聆听中",
          statusMuted: "已静音",
          agentsCount: "{n} 位队友在线",
          wrapUp: "散会归档",
          wrappingUp: "正在归档…",
          wrapUpDone: "已生成纪要「{title}」",
          wrapUpDoneWithIssues: "已生成纪要「{title}」并创建 {n} 条工单",
          openMinutes: "打开纪要",
          demoPlay: "模拟开会",
          demoPause: "暂停",
          demoResume: "继续",
          demoStop: "停止",
          transcriptTitle: "实时语音转写",
          transcriptAct: "第 {act} 幕 · {title}",
          trajectoryButton: "轨迹",
          liveAssistant: "实时助手",
          trajectoryEmpty: "开启 MOSS Live 后，双方对话与工具调用轨迹会在这里实时呈现。",
          demo: {
            hostName: "主持人",
            act1: "现状复盘与目标",
            act2: "绘制方案 A 主链路",
            act3: "质疑与风险 PK",
            act4: "拍板与排期认领",
            act5: "作战室归位全景",
            s1Text: "各位早，今天 30 分钟评审 OAuth 刷新雪崩。昨晚早高峰 401 误登出率飙到 3.8%，P99 卡在 480ms。",
            s1Status: "记录线上故障指标…",
            s1Title: "线上故障：401 误登出率 3.8%",
            s1Body: "早高峰并发刷新 P99 480ms，触发连锁重登",
            s2Text: "我把目标和边界钉在左边：P99 压到 60ms 内，峰值扛 12k req/s，本期不动老版 Session Cookie。",
            s2Status: "补充量化目标与边界…",
            s2Title: "目标：P99 < 60ms · 峰值 12k",
            s2Body: "零误登出；本期不改动老版 Session Cookie",
            s3Text: "我来画方案 A 入口：桌面与移动端请求进 API 网关，遇到过期先走单飞 KeyLock 合并器，同用户只放一条请求。",
            s3Status: "绘制入口与 KeyLock 合并器…",
            nClient: "桌面 / 移动端 SDK",
            nClientBody: "双端自动续期与请求队列",
            nGw: "API 网关",
            nGwBody: "JWT 验签 + 401 拦截分发",
            nLock: "KeyLock 单飞合并器",
            nLockBody: "同用户并发刷新合并为 1 次",
            nIdp: "OAuth IdP 服务",
            nIdpBody: "签发新 Access / Refresh",
            nQueue: "异步任务队列",
            nQueueBody: "解耦审计、通知与 Webhook",
            nStore: "Redis / SQLite 存储",
            nStoreBody: "令牌黑名单与幂等状态",
            eClientGw: "HTTPS 鉴权",
            eGwLock: "401 过期",
            eLockIdp: "单飞续期",
            eIdpStore: "写新令牌",
            eGwQueue: "旁路异步",
            eQueueStore: "幂等落盘",
            s4Text: "下游接 OAuth IdP 签发新令牌落 Redis，同时把慢通知和审计日志从网关旁路切到异步队列。",
            s4Status: "补全 IdP、存储与异步队列…",
            s5Text: "等一下，我反对纯单飞锁！如果 IdP 抖动 5 秒，KeyLock 会把网关工作池拖垮；而且旧客户端并发重放会被误踢！",
            s5Status: "提出反驳并标注高危风险…",
            s5Title: "风险：KeyLock 必须 2.5s 分片超时",
            s5Body: "防 IdP 抖动拖死网关连接池，超时快速失败",
            s5Title2: "风险：旧客户端并发重放误踢",
            s5Body2: "必须留 15s 双令牌宽限窗口，不能立刻作废旧票",
            s5Title3: "风险：异步队列积压雪崩",
            s5Body3: "超 50k 堆积自动触发背压告警与降级通道",
            s6Text: "好，反驳很有道理——拍板采纳折中方案 B：单飞 KeyLock + 2.5s 超时 + 15s 双令牌宽限。MOSS Live 把排期和负责人挂出来。",
            s6Status: "记录拍板结论与负责人排期…",
            s6Dec: "拍板方案 B：KeyLock + 15s 宽限",
            s6DecBody: "2.5s 分片超时护航，主链路 P99 稳在 45ms",
            s6Todo1: "实现网关单飞 KeyLock 中间件",
            s6Todo1Body: "@Antigravity · 周三前 · 含 2.5s 超时与并发单测",
            s6Todo2: "补齐 15s 宽限期 12k 压测脚本",
            s6Todo2Body: "@Claude Code · 周四前 · 验证零 401 误踢",
            s6Todo3: "接入异步队列 50k 背压告警看板",
            s6Todo3Body: "@SRE · 周五前 · 含自动降级开关",
            s7Text: "讨论收敛完毕，我按「技术架构作战室」四分区把全部 20+ 元素整理归位，镜头拉远看全景。",
            s7Status: "整理归位至四分区作战室…",
            s8Text: "评审会演播结束！你可以切右上角「✏️ 手绘」看草图风，或点「散会归档」一键生成笔记纪要与 3 条工单。",
          },
          templates: {
            button: "模板",
            title: "会议模板",
            subtitle: "开会前一键铺设分区，或散会后按模板自动归类整理",
            apply: "铺模板",
            organize: "按模板整理",
            appliedToast: "已铺设「{name}」模板（{n} 个分区）",
            organizedToast: "已按「{name}」整理 {n} 个元素",
            emptyStarterTitle: "从会议模板开始",
            emptyStarterHint: "选一个结构化模板铺设分区，或在自由讨论后一键按模板整理",
            architecture: { name: "技术架构作战室", desc: "目标边界 · 系统架构 · 风险权衡 · 行动项" },
            kickoff: { name: "产品方案对齐", desc: "痛点目标 · 用户旅程 · 视觉参考 · 拍板排期" },
            brainstorm: { name: "脑暴与聚类", desc: "灵感发散 · 方案聚类 · 争议约束 · 精选落地" },
            retro: { name: "迭代复盘·帆船", desc: "顺风亮点 · 锚点卡点 · 暗礁风险 · 下轮改进" },
          },
        },
      },
      standalone: { missing: "这篇笔记已经删掉了，或者没有这篇笔记。", version: "第 {version} 稿", live: "最新" },
      applet: {
        button: "安装为桌面应用",
        badgeInstalled: "已安装",
        modalTitle: "本地桌面应用",
        subtitle: "将这篇笔记安装为独立 Mac 应用，可从聚焦搜索或程序坞直接打开。",
        appNameLabel: "应用名称",
        appNamePlaceholder: "输入应用显示名称",
        alwaysOnTopLabel: "窗口置顶",
        alwaysOnTopHint: "独立应用窗口保持在其它窗口之上。",
        statusInstalled: "已安装",
        statusNotInstalled: "尚未安装",
        bundlePathLabel: "应用位置",
        bundleIdLabel: "应用标识",
        install: "安装应用",
        reinstall: "更新并重装",
        installing: "正在安装…",
        open: "打开应用",
        openApp: "打开独立应用",
        manageApp: "管理应用",
        uninstall: "卸载",
        installedToast: "已安装「{name}.app」",
        uninstalledToast: "已卸载「{name}.app」",
        openedToast: "正在打开「{name}.app」",
        nameRequired: "请先输入应用名称",
        unavailable: "当前宿主不支持安装本地桌面应用",
      },
      cover: {
        add: "添加封面",
        change: "更换封面",
        reposition: "调整位置",
        repositionDone: "完成调焦",
        remove: "移除封面",
        presets: "纸雕横幅",
        presetMorning: "晨曦山谷",
        presetDay: "晴昼农庄",
        presetEvening: "日落暮色",
        presetNight: "星夜农场",
        presetPaper: "棉纸纹理",
        upload: "本地图片",
        fromLibrary: "媒体库",
        fromAi: "AI 生成",
        saved: "封面已更新",
        removed: "封面已移除",
      },
      aiImage: {
        title: "AI 配图生成",
        promptPlaceholder: "描述画面构图、风格与细节，回车开始生成…",
        generate: "开始生成",
        generating: "正在后台绘制，可继续编辑正文…",
        queued: "排队等待生图中…",
        failed: "生成未能完成",
        cancel: "取消生成",
        retry: "换一张",
        importBlock: "导入进正文",
        setAsCover: "设为封面",
        autoImport: "自动导入",
        dismiss: "收起",
        imported: "已导入笔记资源目录",
      },
      export: {
        pdfDoc: "导出 PDF 文档",
        pdfSlides: "导出 PDF 演示讲义",
        html: "导出 HTML",
        markdown: "导出 Markdown",
        longPng: "导出长图",
        printReady: "已在浏览器中打开：在打印对话框里选「存储为 PDF」",
        pngReady: "长图已导出",
        htmlReady: "HTML 已导出",
      },
      svgStage: {
        titlePlaceholder: "架构画布标题（可选）",
        allSteps: "全览",
        stepLabel: "第 {step} 步",
        stepPrefix: "第 {step} 步：{title}",
        selectNodeHint: "点击架构节点或切换步骤以查看详细说明",
        editSource: "编辑画布源码",
        done: "完成编辑",
        svgLabel: "SVG 源码",
        widgetLabel: "联动控件配置",
        linkedControl: "联动状态",
      },
      embed: {
        facadeNotice: "点按加载播放器，不点不联网",
        loadPlayer: "加载播放器",
        unloadPlayer: "收起播放器",
        openExternal: "在浏览器打开",
        refreshMeta: "刷新元数据",
        loadingMeta: "正在解析页面信息…",
        upgradeCard: "转为富卡片",
        upgradePlayer: "内嵌播放器",
        keepLink: "保留链接",
        pasteHint: "检测到外部链接，是否转换为富嵌入组件？",
      },
      dolly: {
        titlePlaceholder: "动效场景标题（可选）",
        play: "播放",
        pause: "暂停",
        replay: "重播",
        loop: "循环",
        timeReadout: "{current} / {total} 秒",
        editScene: "编辑场景脚本",
        done: "完成编辑",
        templateFlow: "架构流动画",
        templateSpring: "弹簧卡片",
        templateSvgDraw: "SVG 描边生长",
        invalidScene: "仅支持 2D 与 SVG 子集，已拒绝 3D 或 Metal 指令",
      },
      widget: {
        modePreview: "效果视图",
        modeSource: "源码",
        modeState: "状态检查器",
        resetState: "重置状态",
        askAgentFix: "让 Agent 修复源码",
        faultTitle: "小程序已安全隔离",
        timeoutError: "执行超时（已超过 25ms 时间片限制）",
        oomError: "内存超限（已触发 16MiB 沙箱上限）",
        emptySource: "编写 vv.ui 导出函数以启动 QuickJS 小程序",
        stateEmpty: "暂无协同状态键值",
        saveSource: "应用源码",
      },
      fallback: { title: "内容渲染异常，已安全隔离", retry: "重试" },
      compareReview: {
        title: "走查",
        modes: { side: "并排", slider: "滑动", toggle: "按住切换", diff: "变化" },
        before: "改前",
        after: "改后",
        noBefore: "还没有改前截图",
        noShots: "这一行还没有对比截图",
        holdHint: "按住图片或空格看改前",
        changed: "{pct}% 有变化",
        sizes: "改前 {bw}×{bh} · 改后 {aw}×{ah}",
        diffUnavailable: "算不出变化：{reason}",
        pass: "通过",
        fail: "不通过",
        note: "写证据",
        notePlaceholder: "证据：看到了什么、怎么验的",
        finding: "记走查发现",
        findingPlaceholder: "走查发现：哪里不对",
        save: "保存",
        prev: "上一行",
        next: "下一行",
        close: "关闭",
        zoomIn: "放大",
        zoomOut: "缩小",
        counter: "{n} / {total}",
        keys: "J/K 或方向键换行 · 1–4 换模式 · P 通过 · F 不通过 · N 证据 · A 走查发现 · Esc 关闭",
        drawHint: "在改后图上框出问题",
        start: "开始走查",
        shots: "{n} 组对比",
      },
    },
    "web.orchestrator": {
      looks: {
        farmer: { name: "青年农夫", blurb: "草帽、背带裤，爱笑的年轻人。" },
        foreman: { name: "包工头", blurb: "安全帽、反光背心，对讲机不离身，一喊就到。" },
        auntie: { name: "农场大婶", blurb: "头巾围裙，小本子上记着每块地的活。" },
        grandpa: { name: "老把式", blurb: "白胡子，种了一辈子地，不慌不忙。" },
        gardener: { name: "园艺师", blurb: "宽檐草帽别朵小花，剪刀揣在围裙兜里。" },
        robot: { name: "机器人管家", blurb: "圆滚滚的农场机器人，脸上的屏会笑。" },
      },
      orchestrator: {
        tab: { memory: "记忆", voice: "声音" },
        all: "全部角色",
        title: "主助手",
        intro: "主助手不当执行会话：听你说要做什么，派执行会话去做，盯着进度，转告结果。",
        profile: "改它的角色",
        runsLink: "查看轨迹",
        tabs: "主助手的",
        heard: "收到",
        quiet: "主助手还没开过口。",
        trajectory: "主助手每一轮的经过",
        about:
          "它收到的话、调的每个工具（点一行看参数和结果）、它说的话。新的在下面，一直留着最近的 1000 步。哪一轮做错了，在它收到的话上点「这一轮做错了」，写一句应该怎样，存成一条评测。",
      },
      approval: { title: "待审批的工具调用", allow: "允许这次调用", deny: "拒绝这次调用", unavailable: "读不到待审批的工具调用：{why}", retry: "重试" },
    },
    "web.provider": {
      speechNotice: "在媒体库生成单人语音（WAV/MP3，非流式）；保存设置不触发生成。",
      title: "模型与模型策略",
      intro: "按场景指定主选模型与备选回退策略；候选仅来自已配置并拉取成功的模型商。",
      words: "模型商 DeepSeek MiniMax MOSS OpenAI Anthropic API Key 密钥 验证 拉取 能力 策略 备选 回退",
      understandingNotice: "在媒体库选择图片或视频并确认上传后执行视觉理解；保存设置不触发推理。",
      imageNotice: "在媒体库「生图」页提交生成任务；保存设置不触发生成。",
      add: "配置模型商",
      reload: "重新加载",
      reloadAsk: "放弃未保存的修改，读取最新设置？",
      console: "开放平台",
      empty: "还没有能对话的模型商。先到「模型商」填写 API 密钥。",
      emptyCta: "前往配置模型商",
      emptyScene: "暂无可用的「{capability}」模型",
      manageProviders: "管理模型商",
      name: "名称",
      enabled: "启用",
      remove: "清除凭据",
      removeAsk: "清除这个模型商的密钥？保存后生效，仍被场景引用时不能保存。",
      discover: "验证并拉取模型",
      verifying: "验证中…",
      verifiedBadge: "已连接 · {n} 个模型",
      failedBadge: "连接失败",
      unverifiedBadge: "待验证",
      notConfiguredBadge: "未配置",
      fromConfigBadge: "来自启动参数",
      baseUrl: "自定义接口地址（可选）",
      baseUrlToggle: "高级地址设置",
      baseUrlPlaceholder: "默认：{url}",
      discoveredModels: "可用模型（{n}）",
      saveAndVerify: "保存并验证",
      saveFirst: "先保存修改，再拉取可用模型。",
      discoveryHint: "只验证连通性并拉取模型目录，不发推理请求。",
      noModels: "此模型商返回的模型目录为空。",
      unbound: "不使用",
      liveHint: "用于实时语音通话与实时交互。",
      polishHint: "语音听写结束后用于断句、标点恢复与口语顺句润色。",
      orchestratorHint: "主助手对话、任务拆解与频道协作使用。",
      transcriptionHint: "频道语音输入（ASR 听写）与音频文件转写使用。",
      bindingHint: "禁用或清除模型商密钥前，先将引用它的场景主选与备选设为「不使用」。在途请求使用发起时的配置；新请求读取新设置。",
      manage: "管理模型商",
      connections: "模型商凭据",
      uses: "按场景模型策略",
      usesIntro: "每个场景仅可从已配置模型商拉取到的能力匹配模型中选择；可按需添加备选回退链路。",
      groupChat: "对话与文本",
      groupImage: "视觉与生图",
      groupVoice: "语音与听写",
      groupLive: "实时交互",
      fallbackTitle: "备选模型（按序回退）",
      addFallback: "添加备选",
      removeFallback: "移除备选",
      moveFallbackUp: "上移",
      moveFallbackDown: "下移",
      fallbackEmpty: "未配置备选模型（主选失败时直接报错）",
      fallbackSelect: "选择备选模型…",
      unverifiedModelTag: "未在目录中",
      capability: { chat: "Chat 对话", asr: "ASR 听写", tts: "TTS 语音", realtime: "Realtime 实时", vision: "Vision 视觉", image: "Image 生图" },
      vendorHint: {
        deepseek: "DeepSeek 大模型（主助手对话、思考链与文本润色）",
        minimax: "MiniMax 文本、语音与多模态模型",
        moss: "MOSS 语音听写（ASR）、语音合成（TTS）、实时通话、视觉与生图",
        kimi: "Kimi (Moonshot) 长上下文与内置联网搜索模型",
        openrouter: "OpenRouter 多模型聚合路由与在线检索通道",
        qwen: "阿里百炼通义千问（Qwen / Qwen-VL / 万相）",
        zhipu: "智谱 GLM 大模型（GLM-4 / CogView / 推理模型）",
        siliconflow: "硅基流动（SiliconFlow）国内开源模型高速推理网关",
        doubao: "字节跳动豆包（火山方舟 Ark）对话与视觉模型",
        openai: "OpenAI GPT、Whisper、TTS 与图像模型",
        anthropic: "Anthropic Claude 对话与视觉理解模型",
        gemini: "Google Gemini 原生思考与检索增强模型",
        grok: "xAI Grok 对话与推理模型",
        custom: "任意兼容 OpenAI Chat Completions 协议的自建或中转接口",
      },
      addConnection: "添加连接",
      removeConnection: "移除连接",
      connectionName: "连接名称",
      connectionNamePlaceholder: "例如：官方主线路 / 备用网关",
      webSearchToggle: "原生联网",
      webSearchHint: "对话时开启模型商原生联网搜索（DeepSeek / Kimi / OpenRouter / Gemini）",
      searchSectionTitle: "深度搜索",
      searchSectionIntro: "Agent 联网检索用的搜索服务；不填密钥时使用免配置的公开检索。",
      searchEngineLabel: "检索服务",
      searchBaseUrl: "自托管或兼容接口地址",
      searchEngine: {
        auto: "自动选择可用检索源",
        tavily: "Tavily 联网检索",
        exa: "Exa 语义检索",
        brave: "Brave 网页检索",
        bocha: "博查 Bocha 中文检索",
        searxng: "SearXNG 自托管检索",
      },
      use: {
        orchestrator: "主助手对话",
        polish: "文本润色",
        image: "图像生成",
        understanding: "媒体理解",
        speech: "单人语音 (TTS)",
        speakers: "多人语音",
        voiceDesign: "音色设计",
        transcription: "语音听写 (ASR)",
        live: "实时语音通话",
        vision: "实时视觉",
      },
      connectionFor: "{use}用的模型商",
      modelFor: "{use}用的模型",
      openSpeechShort: "去生成",
      adapted: "已拉取模型",
      addProvider: "添加模型商",
      connect: "连接",
      scenesLater: "添加模型商后可以分配的场景",
      listSeparator: "、",
      speakersHint: "多角色对话合成，用于播客式摘要与多人朗读。",
      voiceDesignHint: "用一句描述生成新的音色。",
      sceneGroupTitle: "{group} · {capabilities}",
      addProviderFirst: "先添加模型商",
      verifyNeedsKey: "先填入 API 密钥再验证",
      visionHint: "实时通话里理解摄像头与屏幕画面。",
      apiKey: "API 密钥",
      verifyToPick: "验证模型商并拉取模型后，可以为每个场景挑选模型",
      keyFromConfig: "已读启动参数 {hint}，输入可覆盖",
      keyFromConfigNoHint: "已读启动参数，输入可覆盖",
    },
    "web.remote": {
      title: "远程访问",
      subtitle: "在同一 Wi-Fi 局域网直连，或通过可选的 Tailscale 跨网从手机查看与操作这台 Mac 上的 VibeValley。",
      toggle: { enable: "开启远程访问", disable: "关闭远程访问", enabled: "已开启", disabled: "未开启" },
      mode: {
        label: "连接方式",
        lan: "局域网直连",
        tailscale: "Tailscale 跨网",
        lanHint: "同一 Wi-Fi 下手机直连这台 Mac，无需安装 Tailscale",
        tailscaleHint: "通过 Tailscale 加密组网从外网或移动网络连接到这台 Mac",
      },
      lan: {
        label: "局域网直连（同一 Wi-Fi）",
        hint: "无需 Tailscale，自动检测本机非回环局域网 IPv4",
        ready: "局域网就绪",
        active: "当前使用",
        unavailable: "未检测到局域网",
      },
      tailscale: {
        online: "Tailscale 在线",
        offline: "Tailscale 未连接",
        ip: "Tailscale 跨网（可选）",
        optionalHint: "可选的跨网增强，未安装或未连接时仍可用局域网直连",
        url: "访问地址",
      },
      pair: {
        action: "配对新设备",
        qrHint: "在手机上扫描二维码，或手动输入地址与配对码",
        code: "配对码",
        expires: "有效期至 {time}",
        copy: "复制配对链接",
        copied: "已复制",
      },
      devices: {
        title: "已配对设备",
        platform: { ios: "iOS", android: "Android", cli: "命令行", machine: "执行机", sandbox: "沙箱", other: "其他设备" },
        lastSeen: "最近活跃：{time}",
        revoke: "撤销",
        empty: "还没有配对过设备。",
      },
      mobile: {
        pairTitle: "连接到 Mac",
        pairSubtitle: "扫描 Mac 远程访问面板的二维码，或输入局域网 / Tailscale 地址与一次性配对码。",
        urlLabel: "Mac 地址",
        codeLabel: "配对码",
        deviceNameLabel: "设备名称",
        pairAction: "配对并连接",
        pairing: "正在配对…",
        invalidInput: "请填写有效的地址、配对码和设备名称。",
      },
      state: {
        connecting: "正在连接…",
        connected: "已连接",
        reconnecting: "连接中断，正在重连…",
        unauthorized: "访问权限已失效，请重新配对",
        offline: "已断开",
        disconnect: "断开连接",
      },
      tabs: { inbox: "收件箱", channels: "频道", sessions: "会话", issues: "工单" },
      inbox: {
        approve: "同意",
        deny: "拒绝",
        answer: "回复",
        accept: "通过验收",
        reject: "打回",
        rejectReasonPlaceholder: "输入打回原因…",
        retry: "重试",
        resume: "继续",
        empty: "收件箱为空，暂时没有待处理项。",
      },
      channel: { replyPlaceholder: "输入消息回复…", send: "发送", empty: "这个频道还没有消息。" },
      session: { promptPlaceholder: "给执行会话发一条指令…", send: "发送", stop: "停止", events: "轨迹", empty: "当前没有运行中的执行会话。" },
      issue: { comment: "评论", approve: "通过验收", changes: "打回修改", status: "状态", empty: "没有符合条件的工单。" },
      controlPlane: {
        title: "总控端连接",
        subtitle: "选择这台 Mac 运行本机内嵌服务端，还是连接到远端总控端。",
        modeLabel: "连接模式",
        mode: { embedded: "本机内嵌", remote: "远端总控端" },
        envOverride: "环境变量覆盖",
        switchAction: "连接远端总控",
        changeAction: "更换远端地址",
        resetAction: "恢复本机内嵌",
        methodLabel: "认证方式",
        method: { pair: "配对码", token: "令牌" },
        urlLabel: "总控端地址",
        urlPlaceholder: "https://hub.tailnet.ts.net:8791",
        codeLabel: "配对码",
        codePlaceholder: "6 位配对码",
        tokenLabel: "访问令牌",
        tokenPlaceholder: "vv_dev_…",
        labelField: "名称（可选）",
        labelPlaceholder: "例如：工作室主机",
        save: "保存连接",
        cancel: "取消",
        restartToRemote: "已保存远端总控端 {url}，重启 VibeValley 后生效。",
        restartToEmbedded: "已切回本机内嵌模式，重启 VibeValley 后生效。",
        tokenHint: "令牌 {hint}",
      },
    },
    "web.repo": {
      list: "仓库列表",
      add: "新增仓库",
      openWorkspace: "在工作区打开",
      repos: "代码库",
      all: "全部",
      allLine: "所有仓库的概况",
      selectPrompt: "从左侧选择一个仓库查看健康度、语言分布与提交历史。",
      notGit: "还不是 git 仓库",
      finding: "在找……",
      none: "项目里还没有仓库。点「新增仓库」新建一个，或从 GitHub 下载一个。",
      copied: "复制好了：{path}",
      notCopied: "复制不了：选中路径自己复制吧。",
      recency: {
        label: "最近一次提交：{label}",
        never: "还没有提交",
        day: "一天内有提交",
        week: "一周内有提交",
        month: "一个月内有提交",
        quarter: "三个月内有提交",
        older: "三个月没有提交",
      },
      firstCommit: "第一次提交",
      noCommits: "还没有提交",
      commitCount: "提交",
      commits: "{n} 次提交",
      code: "代码",
      lines: "{n} 行",
      uncounted: "没数",
      languages: "语言",
      kinds: "{n} 种",
      copyPath: "复制路径",
      counting: "在数……",
      recount: "重新统计",
      countedAgo: "{ago}数过",
      whatLanguages: "用了哪些语言",
      byLines: "按行数，不算空行",
      linesAndFiles: "{lines} 行 · {files} 个文件",
      empty: "还没有数得出来的代码。",
      level: { "0": "没有提交", "1": "少", "2": "一些", "3": "较多", "4": "很多" },
      year: "过去一年 · 一格一天，提交越多格子越满",
      dayCommits: "{n} 次提交，{level}",
      noCommitsThatDay: "没有提交",
      busiest: "最忙的一天：{day}，{n} 次提交",
      calendar: "提交日历",
      inYear: "一年里",
      daysWorked: "有提交的日子",
      days: "{n} 天",
      longest: "最长连着干",
      current: "最近连着干",
      yearLabel: "过去一年 {commits} 次提交，{days} 天有提交",
      readingCommits: "在读提交",
      rows: { "0": "", "1": "一", "2": "", "3": "三", "4": "", "5": "五", "6": "" },
      fewer: "少",
      more: "多",
      who: "谁来干过活",
      whoWhen: "过去一年的提交",
      times: "{n} 次",
      rest: "还有 {people} 位，一共 {commits} 次。",
      how: "怎么来",
      fresh: "新建一个",
      github: "去别人家看看",
      githubAddress: "GitHub 地址",
      githubHint: "公开仓库的主页地址。下载到本地后，就能查看仓库和安排执行会话。",
      name: "仓库名",
      nameHint: "保存在项目目录里；已有同名仓库不会被覆盖。",
      nameExample: "比如 raft-source",
      downloading: "正在下载仓库… 大仓库需要多等一会儿，最多 3 分钟。",
      making: "正在新建…",
      cancel: "取消",
      busy: "进行中…",
      download: "下载到项目",
      create: "创建仓库",
      otherLang: "其他",
      mountLocal: "关联本地仓库",
      local: "本地目录",
      localPath: "本地目录路径",
      localPathHint: "直接关联磁盘上已有的 Git 仓库，不搬运也不复制原目录文件。",
      localPathPlaceholder: "/Users/你的名字/projects/my-repo",
      pickFolder: "选择文件夹",
      mount: "关联仓库",
      mounting: "正在关联…",
      initGit: "若还不是 Git 仓库则顺便初始化",
      initGitHint: "如果所选目录尚未初始化 Git，会创建仓库并提交初始空提交以便派发工作树。",
      nameOptionalHint: "可选；留空默认使用目录名，若重名会自动追加后缀。",
      badgeManaged: "项目托管",
      badgeLocal: "本地关联",
      unmount: "取消关联",
      unmounting: "取消中…",
      unmounted: "已取消关联 {name}（磁盘原目录已保留）",
      unmountTip: "仅从 VibeValley 列表移除关联，不会删除磁盘上的本地文件夹",
      health: {
        title: "仓库健康度",
        open: "开着",
        inProgress: "进行中",
        inReview: "待验收",
        blocked: "阻塞",
        stuck: "卡住",
        asking: "待回复",
        failedChecks: "检查失败",
        showIssues: "{label} {n} 张，查看这个仓库的工单",
        overdue: "已逾期",
      },
    },
    "web.runtime": {
      capability: {
        listModels: "模型列表",
        accountUsage: "账户用量",
        checkUpdate: "检查更新",
        upgrade: "升级",
        skills: "技能清单",
        mcpServers: "MCP 清单",
        tools: "工具清单",
        compact: "手动压缩上下文",
        codeMode: "CodeMode 脚本",
      },
      available: "已就绪",
      disabled: "已停用",
      unsupported: "不支持",
      notFound: "没找到",
      checking: "检测中…",
      noRuntimes: "读不到环境：",
      usedBy: " · {n} 个 agent",
      reading: "读取中…",
      unsupportedWhy: "不支持：{why}",
      checkedAt: "检测于 {clock}",
      recheck: "重新检测",
      account: "账户",
      skills: "技能",
      mcp: "MCP 服务器",
      tools: "工具",
      agents: "用到它的 agent",
      makeAgent: "用它捏一个新 agent",
      noneYet: "还没有。",
      afterInstall: "装好以后才能读到。",
      noUsage: "这个环境不报告账户用量。",
      signedOut: "没登录。在这台机器上运行 {runtime} 登录一次。",
      unreadable: "读不到：{why}",
      balance: "{enough, select, true {按量计费，这里是 {provider} 账户余额。} other {按量计费，这里是 {provider} 账户余额，不够用了。}}",
      subscription: "套餐：{tier}",
      usedAndLeft: "已用 {used}% · 剩 {left}%",
      windowUsedAndLeft: "{label} 已用 {used}% · 剩 {left}%",
      resets: "{moment} 重置",
      can: "能做什么",
      steer: "干活时能接话（steer）",
      noSteer: "干活时不能插话，话会排到这一轮之后",
      inProcess: "· 跑在 server 进程里（Node SDK）",
      ownProcess: "· 作为单独的命令行进程运行",
      refused: "不接受的开 session 参数",
      acceptsAll: "都接受。",
      queries: "支持的能力查询",
      noEffort: "这个模型没有推理强度可选。",
      settings: "设置",
      discard: "放弃",
      save: "保存",
      enabled: "启用此环境",
      enabledHint: "停用后，使用该环境的队友将无法派发任务。",
      binPath: "命令路径",
      binPathHint: "可执行文件路径，留空则从系统 PATH 查找。",
      binPathResolved: "当前：{path} · 留空则从系统 PATH 查找。",
      auto: "自动查找",
      defaultModel: "默认模型",
      defaultModelHint: "agent 没指定模型时用它。",
      ownDefault: "环境自己的默认",
      defaultEffort: "默认推理强度",
      default: "默认",
      maxWorking: "最多同时干活",
      maxWorkingHint: "用它的执行会话同时干活的上限，服务商限并发时有用。到了上限，新活派不出去，等有人干完。留空只受 VibeValley 整体的上限（同时 6 张工单）。",
      noLimit: "不另设",
      budget: "每日预算（元）",
      budgetLabel: "每日预算",
      budgetHint:
        "{pi, select, true {今天已经花了 {spent}（按 pi 的价目表估算）。到了预算就不再派新活，正在干的会干完。留空不设上限。} other {今天已经花了 {spent}（按模型的价目表估算）。到了预算就不再派新活，正在干的会干完。留空不设上限。}}",
      unlimited: "不设上限",
      env: "环境变量",
      envHint: "叠加到这个环境上的每个执行会话；agent 自己的环境变量优先。",
      models: "模型",
      modelCount: "{n} 个",
      noModels: "这个环境不报告模型列表。",
      effort: "推理强度",
      unreported: "当前环境未上报这一项。",
      none: "暂无。",
      library: {
        book: "技能书",
        search: "搜索技能",
        searchHint: "搜名字、说明、环境……",
        noRuntimes: "读不到环境：",
        installed: "这台电脑上装的 · {count}",
        noneReported: "环境还没报告装了哪些技能（或者还在读）。",
        noMatch: "没有对得上的。",
        own: "你写的 · {count}",
        newSkill: "新技能",
        noSkills: "还没有技能：写一个 VibeValley 自己的，或者在环境上装好再回来看。",
        builtIn: "VibeValley 自带 · {count}",
        builtInNote:
          "VibeValley 自带的技能：跟着 VibeValley 更新，不能在这里改或删。在 agent 的「技能」页签里勾上它，执行会话的提示里就带着它；想换一种做法，新建一个你自己的技能。",
        builtInTag: "自带",
        installedNote: "装在环境上的技能：用这些环境的执行会话会自己按需加载，不用在角色里勾。要改它，去它的文件里改。",
        where: "哪些环境有它",
        inUse: "{n} 个 agent 在用，删掉会从它们身上去掉。",
        removeIt: "删掉？",
        name: "名字",
        nameLabel: "技能名字",
        nameHint: "比如：先写测试",
        when: "什么时候用",
        whenHint: "一句话。按需加载技能的环境先读这句，再决定要不要读正文。",
        description: "技能说明",
        descriptionHint: "改行为之前，先补一个会失败的测试。",
        body: "正文",
        bodyHint: "写成给 agent 看的指令（SKILL.md 的正文）。",
        bodyExample: "改任何行为之前，先写一个能复现问题的测试……",
        who: "谁在用",
        nobody: "还没有 agent 带这个技能。到 agent 的「技能」页签里勾上。",
      },
      quota: {
        session: "当前会话",
        weekly: "本周额度",
        week: "本周（{models}）",
        allModels: "全部模型",
        oauthApps: "OAuth 应用",
        oneWeek: "· 一周",
        unreported: "不报额度",
        signedOut: "没登录",
      },
      spentToday: "今天执行会话花了约 {spent}，没设每日预算。",
      spentTodayBudget: "今天执行会话花了约 {spent}，每日预算 {budget}。",
      signInTerminal: "打开终端登录",
      machines: {
        title: "执行机器",
        kind: { local: "本机", remote: "远端", sandbox: "临时沙箱" },
        platform: { macos: "macOS", linux: "Linux", container: "容器", other: "其他" },
        status: { online: "在线", offline: "离线", draining: "排空中" },
        machineId: "机器 ID",
        installedCount: "已装环境",
        lastSeen: "最近在线",
      },
      sidebarToggle: "收起或展开环境列表",
      refreshAll: "刷新机器与环境",
      inspectorTitle: "机器与检查器",
      inspectorShow: "展开右侧检查器",
      inspectorHide: "收起右侧检查器",
      noneInstalled: "未检测到已安装的编码环境",
      noneInstalledHint: "在本机或远端主机安装编码环境后，点刷新即可查看并配置。",
      remoteSummary: "运行在 {machine} 上，由该执行主机托管。",
      sessions: "相关会话",
      noSessions: "暂无活跃或最近的会话。",
      stats: {
        title: "近期运行统计",
        runs: "近期轮次",
        sessions: "{n} 个会话",
        failureRate: "失败率",
        retryRate: "重试率",
        failuresDetail: "{failed} 失败 · {errors} 次错误",
        retriesDetail: "{retried} 个会话 · {retries} 次重试",
        cumulativeSpend: "累计用量与花费",
        empty: "该环境暂无近期运行记录。",
      },
      quickActions: "快捷操作",
      installation: "安装与路径",
      mcpServer: {
        add: "添加",
        addTitle: "添加 MCP 服务器",
        editTitle: "编辑 MCP 服务器",
        edit: "编辑 {name}",
        remove: "移除 {name}",
        toggle: "开关 {name}",
        name: "名称",
        nameHint: "写进宿主配置里的服务器键名，比如 github 或 context7。",
        transport: "传输方式",
        command: "命令",
        args: "参数",
        argsHint: "传给命令的空格分隔参数。",
        env: "环境变量",
        url: "服务地址",
        headers: "请求头",
        enabled: "启用",
        disabledTag: "已停用",
        enabledTag: "已启用",
        cancel: "取消",
        save: "保存",
        savedToast: "已保存 MCP 服务器 {name}",
        removedToast: "已移除 MCP 服务器 {name}",
        toggledToast: "{enabled, select, true {已启用 MCP 服务器 {name}} other {已停用 MCP 服务器 {name}}}",
      },
      builtInSkills: {
        collector: {
          name: "收集素材",
          description: "按需检索图片、参考资料与链接并整理入媒体库，附带来源与授权说明。",
          summary:
            "当你需要搜集配图、设计参考或网页资料时启用。\n\n- **检索与筛选**：按用途和风格筛选可靠来源，确认原页面内容与授权许可。\n- **自动入库**：将整理好的素材保存到「媒体库」，并记录来源链接与采集者。",
        },
        notes: {
          name: "笔记与表格",
          description: "创建和协作编辑文档、多维数据表、空间画布以及音视频转写笔记。",
          summary:
            "在工作台为你创建或更新结构化笔记。\n\n- **文档**：撰写方案、复盘与验收汇报，支持图表、KPI 与双向链接。\n- **多维表与画布**：维护多列台账、空间白板与多媒体转写内容，支持实时协同。",
        },
        pages: {
          name: "网页和报表",
          description: "生成包含图表、看板或交互小工具的自包含调研报表与展示页。",
          summary:
            "当你需要交互式看板、调研报表或独立演示页时启用。\n\n- **自包含交付**：样式、脚本与数据完整打包，支持图表与静态资源内联。\n- **安全沙箱**：页面在本地离线沙箱中运行，不发起外部网络请求。",
        },
        reviewer: {
          name: "代码审查",
          description: "只读审查分支改动或指定代码，按严重程度列出逻辑、安全与测试问题。",
          summary:
            "用于只读代码评审，不修改仓库文件或提交代码。\n\n- **正确性与边界**：核对逻辑缺陷、空值/并发边界与错误处理。\n- **安全与测试**：检查输入校验、密钥泄露风险及对应测试覆盖情况。",
        },
        slides: {
          name: "幻灯片与演示大纲",
          description: "整理演示提纲与汇报结构，输出分页演示文档或空间视觉展板。",
          summary:
            "当你需要制作演示提纲或汇报幻灯片时启用。\n\n- **分页大纲**：按演讲节奏编排标题、要点、图表与分页结构。\n- **视觉展板**：按需搭配空间画布与配图完成自由排版。",
        },
      },
    },
    "web.session": {
      log: {
        heard: "收到",
        process: "轨迹",
        fold: "收起这一轮",
        unfold: "展开这一轮",
        steps: "{n} 步 · {took}",
        live: " · 进行中",
        see: "看这一轮的 {n} 步",
        less: "收起",
        all: "展开全部",
        subagentGot: "子代理接到",
        told: "带话",
        recalled: "想起了",
        subagentThought: "子代理想了想",
        thought: "想了想",
        subagentSaid: "子代理说",
        said: "它说",
        farm: "频道",
        running: "进行中",
        ok: "成功",
        failed: "失败",
        tool: "工具 {name}",
        pending: "还没返回",
        noOutput: "没有输出",
      },
      runs: {
        farm: {
          channel_message_send: "在频道里说话",
          channel_message_list: "读频道的消息",
          channel_unread_list: "看有没有找它的话",
          session_list: "看频道里都有谁",
          other: "频道：{tool}",
        },
        span: { heard: "收到", recalled: "想起", thinking: "思考", said: "说", retry: "重试", cache: "缓存", error: "出错", farm: "频道", tool: "工具" },
        earlier: "更早的几步",
        unasked: "自己起的一轮",
        subagentGot: "子代理接到",
        issue: "工单",
        told: "带话",
        usedTools: "用了 {n} 个工具",
        process: "这一轮的轨迹",
        tag: { thought: "想了想", subagentThought: "子代理想了想", said: "它说", subagentSaid: "子代理说", usage: "用量" },
        thoughtFor: "想了 {took} · 用了 {n} 个工具",
      },
      trajectory: {
        laneNoModel: "本次无模型调用",
        laneNoTool: "本次无工具调用",
        lane: { asked: "收到", model: "模型", tool: "工具" },
        runs: "{n} 轮",
        steps: "{n} 步",
        modelTime: "模型用时 {took}",
        toolTime: "工具用时 {took}",
        cacheHit: "缓存命中 {pct}%",
        tokens: "输入 {input} / 输出 {output} token",
        quiet: "还没有动静。",
        run: "第 {n} 轮",
        earlier: "更早",
        search: "搜索轨迹",
        searchHint: "搜索步骤、工具、参数...",
        noMatch: "没有对得上的一步。",
        pending: "还没返回",
        noOutput: "没有输出",
        tool: "工具 {name}",
        running: "进行中",
        ok: "成功",
        failed: "失败",
        input: "输入",
        output: "输出",
        wrong: "这一轮做错了",
        marked: "标成了做错的一轮，存成了一条评测",
        want: "这一轮应该怎样",
        wantHint: "它应该怎样：比如「先问我是哪个仓库，别直接派活」",
        hired: "{ago}接活",
        hiredAndLeft: "{hired}接活 · {left}走的",
        contextUpdate: "状态上下文更新",
        expandAll: "全部展开",
        collapseAll: "全部收起",
        hideDetail: "收起详情",
        copyRawError: "复制原始错误",
        openSettings: "前往设置",
      },
      hub: {
        more: "更多操作",
        copyId: "复制运行 ID",
        search: "搜索运行与轨迹",
        searchHint: "搜名字、工单、仓库…",
        scopeLabel: "按范围看",
        scope: { all: "全部", active: "进行中", orchestrator: "主助手", worker: "执行会话" },
        list: "运行列表",
        back: "全部运行",
        filterAgent: "角色：{name}",
        filterIssue: "工单：{label}",
        clearFilter: "清掉筛选",
        clear: "清除",
        empty: "还没有运行记录。",
        emptyFiltered: "没有符合当前筛选的运行。",
        pick: "选一条运行，查看完整轨迹。",
        openIssue: "看工单",
        openProfile: "看角色",
        orchestratorRole: "主助手",
        status: {
          working: "进行中",
          listening: "在线",
          resting: "空闲",
          done: "已完成",
          failed: "失败",
          interrupted: "已中断",
          closed: "已结束",
          unavailable: "不可用",
        },
        telemetry: {
          tokenBreakdown: "输入 {input} · 缓存 {cached} · 输出 {output}",
          context: "上下文 {pct}%（{used}/{window}）",
          contextCompact: "上下文 {pct}%",
          retries: "重试 {n} 次",
          errors: "错误 {n} 次",
        },
        recovery: {
          resumeSame: "按原配置继续",
          retrySame: "按原配置重试",
          rerunOther: "换个队友/环境重跑",
          openWorktree: "打开 Worktree 终端",
          resumedToast: "已按原配置重新发起运行",
          rerunTitle: "换个队友或环境重新运行",
          rerunTarget: "选择队友或环境",
          rerunTargetPlaceholder: "选择一个队友或环境",
          rerunNote: "补充说明（可选）",
          rerunNotePlaceholder: "可补充指引，留空则沿用当前任务继续重跑…",
          rerunConfirm: "开始重跑",
          rerunStartedToast: "已交由 {target} 重新运行",
          resumePrompt: "从上一步继续执行并完成任务。",
          groupExperts: "队友",
          groupEngines: "环境",
          noWorktree: "该会话未记录工作区目录",
        },
        compact: { button: "压缩上下文", compacted: "已压缩上下文", skipped: "当前暂无需压缩的新内容" },
        codemode: {
          button: "运行 CodeMode",
          title: "运行 CodeMode 脚本",
          description: "在当前持久化会话沙箱中执行确定性 JavaScript，可通过 `call(tool, args)` 调用工具。",
          scriptLabel: "JavaScript 脚本",
          scriptPlaceholder: '// 示例：调用工具并返回结果\nconst issues = call("issue_list", {}); return { count: issues.length };',
          run: "运行脚本",
          outputLabel: "输出 JSON",
          stats: "{steps} 步 · {calls} 次工具调用 · {sleeps} 次休眠",
        },
      },
      subagents: {
        heading: "子代理任务",
        root: "主线程",
        wait: "{who}在等「{targets}」",
        observed: "{ago}确认 · {status}",
        creator: "派出者：{who}",
        openLog: "查看「{task}」的工作日志",
        noLog: "近期工作日志中暂无这条线程的步骤。",
        status: {
          pendingInit: "等待启动",
          running: "执行中",
          interrupted: "已中断",
          completed: "已完成",
          errored: "失败",
          shutdown: "已关闭",
          notFound: "找不到线程",
          unknown: "状态未知",
        },
        steps: { title: "最近报告的步骤", pending: "未开始", inProgress: "进行中", completed: "已完成" },
        disconnected: "{ago}检测到进度连接中断。以下为最后确认的状态。",
        lastWait: "中断前，{who}在等「{targets}」",
        mailbox: "{who}在等协作消息",
        lastMailbox: "中断前，{who}在等协作消息",
      },
    },
    "web.setting": {
      language: {
        title: "语言",
        line: "界面上的字、主助手和执行会话回你的话、发到聊天软件的汇报，都用这种话。换了以后页面会重新打开。",
        zh: "中文",
        en: "English",
        label: "界面语言",
      },
      keys: { saved: "存好了，马上就用上。" },
      source: {
        off: "没接",
        on: "接上了",
        closed: "关着",
        configure: "配置 {label}",
        enable: "启用 {label}",
        noKey: "本机的不用 key",
        address: "{label} 的地址",
        key: "{label} 的 key",
        keyHint: "key（不用或不改就空着）",
        user: "{label} 的 user_id",
        userHint: "你在 EverOS 里的 user_id（空着用默认的那个）",
        read: "读",
        readHint: "开工想起、执行会话翻记忆时也问它",
        write: "写",
        writeHint: "记下的也送一份过去",
        everything: "读全部",
        everythingHint: "不只读 VibeValley 替执行会话记的，你在里面的记忆每个执行会话都读得到",
      },
      github: {
        noGh: "未安装（可选）",
        recheck: "重新检测",
        status: "连接状态",
        statusHint: "优先使用 GitHub Token 直连，未配置时回退到本机 gh 登录",
        mode: { token: "已通过 Token 直连", gh: "已通过 gh 登录", none: "均未配置" },
        token: "GitHub 令牌",
        tokenInput: "输入令牌",
        tokenHint: "用于直接调用 GitHub REST API（创建、刷新、合并 PR 与检查状态），也可用环境变量 GITHUB_TOKEN",
        tokenPlaceholder: "ghp_… 或 github_pat_…（不改就空着）",
        tokenConfigured: "已配置 Token",
        cli: "gh 命令行（可选）",
        cliHint: "未配置 Token 时可用本机 gh 命令行开 PR 和读项目",
        login: "当前账号",
        loginHint: "当前 Token 或 gh 对应的 GitHub 账号",
        notLoggedIn: "未登录",
      },
      nav: {
        label: "设置的分区",
        search: "搜索设置…",
        searchResults: "匹配的设置项",
        searchEmpty: "没有匹配的设置项",
        generalAppearance: "通用与外观",
        appearance: "外观",
        providers: "模型商",
        models: "模型分配",
        capabilities: "记忆与能力",
        mcp: "MCP 接入",
        remote: "远程访问",
        dataAbout: "数据与关于",
        chat: "聊天通道",
        integrations: "连接与集成",
        width: "导航的宽窄（拖动，双击回默认）",
        groupConnect: "连接",
        profile: "个人资料",
        general: "通用",
        voice: "语音",
        memory: "记忆",
        skills: "技能",
        groupPersonal: "个人",
        groupGeneral: "偏好",
        groupModels: "模型",
        groupAgent: "能力",
        groupSystem: "系统",
      },
      capabilitiesSection: { tabMemory: "外部记忆", tabSkills: "技能目录" },
      integrations: {
        mcpHint: "一键写入本地编码工具 MCP 配置或查看连接参数",
        githubHint: "PR 推送与代码检查所用 Token 与 gh 登录状态",
        chatHint: "微信、飞书与 QQ 对话接入及配对状态",
        remoteHint: "手机端与远程设备局域网 / Tailscale 接入配对",
      },
      dataAboutSection: { intro: "查看服务端版本、桌面自动更新、命令行安装状态、本机目录与存储后端。" },
      words: {
        profile: "个人资料 头像 昵称 签名 avatar profile display name",
        general: "语言 language 启动 打开 工作台 农场",
        appearance: "主题 深色 浅色 暗色 dark light 界面大小 缩放 字体 字号 动画 无动画 动效 motion animation",
        models: "模型 策略 场景 备选 回退 主助手 润色 听写 语音 实时 视觉 生图 ASR TTS",
        skills: "技能 skill skills 内置 安装 指南 提示词",
        memory: "记忆 memory 来源 source Nowledge EverOS 外部记忆 读 写",
        mcp: "MCP Antigravity Claude Code Codex Cursor stdio streamableHttp 接入 配置",
        voice: "电话 通话 MOSS Live 实时 视觉 转写 语音",
        chat: "微信 飞书 QQ 聊天通道 连接器 配对",
        github: "GitHub Token gh PR 登录 直连",
        remote: "远程 手机 局域网 LAN Wi-Fi 直连 Tailscale 配对 二维码 设备 iOS Android CLI 命令行 执行机 沙箱 监听 令牌 总控端 内嵌 远端",
        data: "家目录 设置文件 仓库 目录 存储 后端 数据 data storage",
        about: "版本 更新 命令行 CLI version update",
        providerKey: "钥匙 密钥 Key API Key 凭据 令牌 token secret",
      },
      scope: { farm: "对整个 VibeValley", device: "只对这台设备" },
      general: {
        languageHint: "界面、主助手和执行会话说的话都用它",
        startupTitle: "启动",
        start: "启动时打开",
        startHint: "打开应用、或者打开首页时先进哪里",
        starts: { workbench: "工作台", farm: "农场" },
        islandTitle: "灵动岛",
        island: "刘海灵动岛",
        islandHint: "在 Mac 刘海区域显示进行中与待验收工单；若与其他刘海工具抢占可关闭",
        islandTrigger: "自动显现时机",
        islandTriggerAlways: "始终显示",
        islandTriggerActive: "运行或等待时",
        islandTriggerAlerts: "仅提问与异常",
        islandStyle: "收起态样式",
        islandStyleAvatars: "头像 + 实时动作",
        islandStyleDots: "紧凑徽点",
        islandStyleBar: "极简色条",
        islandRedact: "隐藏敏感路径与命令细节",
        islandRedactHint: "在刘海条里只展示工作状态类别，不显示具体文件名或命令内容",
        islandPreview: "收起态实时预览",
        islandAgentsTitle: "队友展示策略",
        islandAgentsHint: "为每个队友单独设置灵动岛跟随级别、状态环强调色与环境角标",
        islandPolicyPinned: "置顶常显",
        islandPolicyNormal: "标准跟随",
        islandPolicyAlertsOnly: "仅提问与异常",
        islandPolicyMuted: "静默隐藏",
        islandShowEngineBadge: "环境角标",
        islandColAgent: "队友",
        islandColVisibility: "显示级别",
        islandColRing: "状态环颜色",
        ringAuto: "自动（随状态）",
        ringLeaf: "绿色",
        ringWheat: "琥珀色",
        ringBerry: "红色",
        ringWater: "蓝色",
      },
      appearance: {
        theme: "主题",
        themeHint: "跟随系统时随电脑的浅色和深色变",
        themes: { light: "浅色", dark: "深色", system: "跟随系统" },
        motion: "动画",
        motionHint: "关闭后跳过界面过渡动画与背景帧循环，更适合 UI 测试与专注模式。",
        motionOption: { off: "无动画", on: "动画", system: "跟随系统" },
        scale: "界面大小",
        scaleHint: "缩放整个工作台；农场按整数倍放大，不跟着变",
        monoFont: "终端与代码字体",
        monoFontRow: "终端与代码字体（支持 Nerd Font）",
        monoFontHint: "用于终端、Diff 与文件预览的等宽字体，内置 Nerd Font 图标回退链",
        fontGroupInstalled: "已安装字体",
        fontGroupFallback: "回退字体（未检测到）",
        fontSearch: "搜索字体…",
        fontEmpty: "没有匹配的字体",
        fontFallbackBadge: "未安装",
        terminalFontSize: "终端字号",
        terminalFontSizeHint: "也可在项目终端随时按 ⌘+ / ⌘- / ⌘0 调整",
        previewTitle: "实时排版预览",
        previewNote: "随界面缩放、等宽字体与终端字号即时更新",
        previewUiHeading: "界面正文",
        previewUiBody: "中英文混排清晰对齐 · 响应 120ms · 3 个会话运行中",
        previewCodeHeading: "代码与终端",
        fontLoadFailed: "读取本机字体与外观设置失败",
        fontApplyFailed: "应用字体设置失败",
      },
      profile: {
        preview: "导航栏预览",
        identity: "身份信息",
        displayName: "显示名称",
        displayNameHint: "显示在总览页与个人名片上",
        displayNamePlaceholder: "例如：Lucas",
        tagline: "个人简介",
        taglineHint: "一句话说明你当前关注的项目或方向",
        taglinePlaceholder: "例如：打造全原生 AI 工作台",
        avatar: "头像",
        avatarHint: "上传自定义图片，或从内置角色头像中选择",
        upload: "上传图片",
        uploading: "上传中…",
        clearCustom: "移除自定义头像",
        monogram: "首字母徽章",
        saved: "个人资料已保存",
        previewName: "你",
        previewGuide: "填写显示名称，队友和主助手会这样称呼你",
        previewTaglineEmpty: "还没写个人简介",
      },
      mcp: {
        intro: "将 VibeValley 作为 MCP 服务一键接入本机编码工具，或复制标准配置片段。",
        notDetected: "未检测到",
        statusInstalled: "已接入 ({transport})",
        statusOutdated: "需要更新 ({current})",
        statusNotInstalled: "未配置",
        statusUnsupported: "不可用",
        install: "一键接入",
        update: "更新配置",
        reinstall: "重新写入",
        uninstall: "移除接入",
        copySnippet: "复制配置",
        copiedSnippet: "MCP 配置片段已复制",
        installedToast: "已为 {label} 写入 MCP 配置",
        uninstalledToast: "已从 {label} 移除 VibeValley MCP",
        configPath: "配置文件",
        snippet: "配置片段",
        showSnippet: "查看配置片段",
        hideSnippet: "收起配置片段",
        refresh: "重新检测",
        projectScopeTitle: "目标工作区仓库",
        projectScopeHint: "配置写入所选仓库根目录下的项目级局部文件，不污染本机全局配置或其他项目",
        selectRepo: "选择工作区仓库",
        noRepoSelected: "请先在「工作区」挂载至少一个仓库，或下方复制项目级局部配置片段",
        gitExcludeLabel: "同时加入 .git/info/exclude",
        gitExcludeHint: "在本机 Git 排除该配置文件，避免把本机端口误提交到团队仓库",
        httpEndpoint: "Streamable HTTP 端点",
        legacyGlobalTitle: "检测到旧版全局配置残留",
        legacyGlobalBody: "检测到 $HOME 全局配置目录下仍有历史 vibevalley 条目，建议清理以防跨项目端口冲突",
        cleanupLegacyGlobal: "一键清理全局残留",
        cleanedLegacyToast: "已清理 {count} 处旧版全局 MCP 配置",
        params: "接入参数",
        hostsTitle: "本机编码工具",
      },
      data: {
        storageTitle: "存储后端",
        backend: "当前后端",
        backendHint: "附件、媒体输入与笔记目录的底层存储后端",
        backendLocalFs: "本地文件系统 (LocalFs)",
        backendS3: "对象存储 (S3)",
        backendMemory: "内存存储 (Memory)",
      },
      providers: { intro: "统一配置 DeepSeek 与 MOSS 模型商凭据（1 个模型商对应 1 个 API 密钥），验证连通性并自动拉取带能力标签的可用模型。" },
      models: { intro: "按场景选择主选模型与备选回退策略；仅从已配置并拉取到可用模型的模型商中选择。" },
      memory: { intro: "执行会话还能去外面的记忆来源里查、往里记。" },
      about: {
        version: "版本",
        versionHint: "这台电脑上的服务端",
        files: "文件",
        home: "家目录",
        homeHint: "VibeValley 的一切都在这里",
        settings: "设置文件",
        settingsHint: "钥匙和这几页的设置",
        repos: "仓库目录",
        reposHint: "这个空间的仓库，每个文件夹都是一个 git 仓库",
        copy: "复制路径",
        copied: "路径复制好了",
        reveal: "在访达里显示",
        update: "更新",
        updateHint: "桌面版从 GitHub 上的发布自动更新",
        disabled: "开发构建未启用自动更新",
        upToDate: "已是最新版本",
        lastChecked: "上次检查：{time}",
        checking: "正在检查更新…",
        downloading: "正在下载 {next} · {percent}%",
        verifying: "正在校验并准备 {next}…",
        ready: "新版本 {next} 已就绪",
        readyNewFarm: "新版本 {next} 已就绪：将从新数据目录启动，旧数据会保留",
        installing: "正在安装 {next} 并重启…",
        manual: {
          diskImage: "{next} 需要手动安装：应用仍在安装盘中运行，请先拖入「应用程序」",
          translocated: "{next} 需要手动安装：macOS 在临时位置运行了应用，请先拖入「应用程序」再打开",
          readOnly: "{next} 需要手动安装：应用所在目录不可写",
          noBuild: "{next} 暂无适用于这台 Mac 的构建",
        },
        failedKind: {
          network: "网络异常，暂时无法获取更新",
          rateLimit: "GitHub 请求过于频繁，请稍后再试",
          integrity: "安装包校验未通过，请重试或手动下载",
          signature: "应用签名校验未通过，请前往发布页手动下载",
          permission: "没有权限替换应用，请检查应用目录权限或手动安装",
          install: "安装新版本失败，请重试或手动下载",
          unknown: "更新失败，请稍后重试",
        },
        check: "检查更新",
        retry: "重试",
        details: "查看详情",
        dialogTitle: "应用更新",
        restart: "立即重启更新",
        workingQuestion: "{n} 个执行会话正在运行，重启会中断它们。确认现在重启？",
        newFarmQuestion: "新版本将从新数据开始，旧数据会保留在家目录里。确认现在重启？",
        download: "前往下载",
        manualDownload: "手动下载",
        releaseNotesLink: "发布说明",
        cli: "命令行",
        cliHint: "装上以后，在终端里用 {command} 读写这个 VibeValley，本机的 agent 也能用",
        cliReady: "在终端里用 {command}；本机的 agent 也能用它读写这个 VibeValley",
        cliNotOnPath: '已经装到 {link}，但 ~/.local/bin 不在 PATH 里：在 ~/.zshrc 里加一行 export PATH="$HOME/.local/bin:$PATH"',
        cliTaken: "{link} 已经有别的文件，没有换掉：先挪开它再装",
        cliReplace: "覆盖安装",
        cliReplaceQuestion: "覆盖已有的命令？",
        cliReplaceConsequence: "{link} 现在的文件会被删掉，换成指向本应用的命令",
        cliInstall: "安装",
        cliRemove: "移除",
      },
      missing: {
        deepseekKey: "还没填 DeepSeek 的 API 密钥",
        mossAccount: "还没有 MOSS 账号",
        mossKey: "MOSS 账号还没填 API 密钥",
        mossOff: "用到的 MOSS 账号停用了",
        binding: "还没选用哪个账号和模型",
      },
      feature: {
        orchestrator: "主助手",
        image: "生图",
        understanding: "媒体理解",
        speech: "单人语音",
        speakers: "多人语音",
        voiceDesign: "音色设计",
        transcription: "音频转写",
        live: "MOSS Live",
        vision: "实时视觉",
        call: "通话",
      },
      readiness: { ready: "{feature}：可以用了", lacks: "{feature}：{why}", fix: "去设置" },
      remote: { toggleLabel: "手机与客户端接入", toggleHint: "开启后允许已配对设备通过局域网直连或 Tailscale 连接到这台 Mac。" },
      pages: {
        profile: "显示名称、简介与头像，出现在总览与频道里。",
        general: "界面语言、启动时打开的页面与灵动岛。",
        appearance: "主题、动效、界面缩放与终端字体。",
        providers: "各模型商的连接与 API 密钥；验证后即可在模型分配里选用。",
        models: "为对话、润色、语音、生图与深度搜索指定使用的模型。",
        voice: "实时语音通话与试音台。",
        memory: "外部记忆来源：启用后主助手与执行会话可以读写。",
        skills: "内置与扩展技能目录。",
      },
    },
    "web.shell": {
      sidebar: {
        title: "项目",
        toggleSidebar: "收起侧边栏",
        toggleSidebarTooltip: "收起侧边栏 (⌘B)",
        addRepo: "添加仓库",
        addRepoTooltip: "添加本地仓库或文件夹",
        newMenu: "新建：{name}",
        running: "正在运行",
        runningAgent: "{agent} 正在运行",
        ready: "待命",
        readyAgent: "{agent} 待命",
        needsAttention: "需要关注",
        terminalCount: "{n} 个终端",
        workingCount: "{n} 运行中",
        readyCount: "{n} 待命",
        attentionCount: "{n} 需要关注",
        closeTab: "关闭标签",
        tabMore: "更多操作",
        closeFolder: "关闭文件夹：{name}",
        closeFolderMenu: "关闭文件夹",
        repoDetails: "仓库详情",
        backToRepos: "返回仓库列表",
        mainWorktree: "{label} · 主目录",
        mainLabel: "主目录",
        collapseAll: "折叠全部",
        collapseAllTooltip: "折叠全部仓库与工作树",
        expandCurrent: "展开当前",
        expandCurrentTooltip: "展开当前仓库与活动工作树",
        newTerminalHere: "在此新建终端",
        newChatHere: "在此新建对话",
        chatWaiting: "等待确认回复",
        revealInFinder: "在 Finder 中显示",
        copyPath: "复制路径",
        removeWorktree: "删除工作树",
        files: "文件",
        gitChanges: "变更",
        gitBranches: "分支",
        gitCommits: "提交",
      },
      fileTree: {
        title: "文件",
        collapseAllDirs: "折叠全部目录",
        loading: "正在读取目录…",
        empty: "此目录为空。",
        copyRelPath: "复制相对路径",
        copyAbsPath: "复制绝对路径",
        revealInFinder: "在 Finder 中显示",
        newTerminalInDir: "在此目录新建终端",
        unsupportedHint: "此文件暂不支持应用内预览",
        openWithDefault: "用默认方式打开",
        openInApp: "在应用内打开",
      },
      git: {
        title: "版本控制",
        loading: "正在读取 Git 状态…",
        notRepo: "当前目录不是 Git 仓库。",
        refresh: "刷新 Git",
        confirmDiscard: "确认丢弃",
        cancel: "取消",
        unstagePath: "取消暂存 {path}",
        discardPath: "丢弃改动 {path}",
        stagePath: "暂存 {path}",
        tab: { changes: "变更", changesCount: "变更 ({count})", branches: "分支 ({count})", commits: "历史" },
        commitPlaceholder: "输入提交信息…",
        committing: "正在提交…",
        commitSuccess: "提交成功",
        commitStaged: "提交暂存变更 ({count})",
        noStaged: "暂无暂存文件",
        stageAllCount: "一键暂存全部变更 ({count})",
        conflicts: "冲突",
        staged: "已暂存",
        unstageAll: "全部取消暂存",
        stagedEmpty: "暂无已暂存的文件。",
        changes: "未暂存",
        stageAll: "全部暂存",
        clean: "项目目录干净，没有未提交改动。",
        branches: "本地分支",
        filterBranches: "过滤分支名…",
        noMatchingBranches: "没有匹配的本地分支。",
        currentBranch: "{name}，当前分支",
        switchBranch: "切换到 {name}",
        switching: "切换中…",
        noBranches: "未找到本地分支。",
        worktrees: "工作树",
        newWorktree: "新建工作树",
        creatingWorktree: "创建中…",
        newBranchPlaceholder: "新分支名，如 feat/login",
        createBtn: "创建",
        mainLabel: "主目录",
        removing: "正在删除…",
        removedWorktree: "已删除工作树 {label}",
        removeFailed: "删除失败：{why}",
        wtConflictsCount: "{n} 冲突",
        wtChangedCount: "{n} 变更",
        wtClean: "干净",
        wtDirtyPrompt: "包含未提交变更",
        wtConfirmDeletePrompt: "确认删除该工作树？",
        wtForceDelete: "强制删除",
        wtConfirmDelete: "确认删除",
        wtRemoveMenu: "删除工作树…",
        wtRunning: "干活中",
        commits: "提交记录",
        noCommits: "暂无提交记录。",
      },
      section: { collapse: "折叠 {title}", expand: "展开 {title}" },
      palette: {
        placeholder: { commands: "输入命令，或搜索 #工单、笔记、运行轨迹…", files: "跳转到文件…", search: "在项目中搜索文本…" },
        mode: { commands: "命令", files: "文件", search: "搜索" },
        groups: { recent: "最近打开", issues: "工单", artifacts: "笔记", runs: "运行轨迹" },
        a11y: { commands: "命令", files: "文件", search: "搜索结果" },
        searching: "搜索中…",
        empty: { commands: "没有匹配的命令。", files: "没有匹配的文件。", search: "没有匹配结果。" },
        footer: { select: "选择", run: "执行", close: "关闭" },
      },
      chat: {
        title: "项目对话",
        model: "模型",
        thoughtLevel: "思考深度",
        agent: "队友",
        orchestrator: "编排模型",
        loadingModels: "正在加载模型…",
        noModels: "暂未读到模型列表",
        refreshModels: "重新读取模型",
        notInstalled: "未安装",
        thoughtMinimal: "最少",
        thoughtLow: "低",
        thoughtMedium: "中",
        thoughtHigh: "高",
        thoughtXhigh: "超高",
        thoughtMax: "极深",
        statusWaiting: "等待确认",
        emptyTitle: "在当前项目直接对话",
        emptyHint: "选择环境后直接提问，工具调用结果可一键在右侧分栏打开源码或 Diff。",
        steerTag: "轮中引导",
        todoTitle: "任务进度",
        todoToolLabel: "更新进度",
        thinking: "思考过程",
        toolOpenFile: "打开文件",
        toolOpenDiff: "查看 Diff",
        toolRunning: "执行中",
        toolOk: "完成",
        toolFailed: "失败",
        toolPending: "等待输出…",
        toolNoOutput: "无输出",
        activityThinking: "思考 {n} 次",
        activityRead: "读取 {n} 个文件",
        activitySearch: "搜索 {n} 次",
        activityEdit: "编辑 {n} 个文件",
        activityCommand: "运行 {n} 条命令",
        activityOther: "调用 {n} 个工具",
        activitySteps: "{n} 步",
        activityRunning: "执行中",
        activityFailed: "{n} 项失败",
        toolInput: "输入",
        toolOutput: "输出",
        toolLines: "{n} 行",
        toolExit: "退出 {code}",
        toolShell: "后台进程 {id}",
        toolHiddenLines: "前面还有 {n} 行",
        toolDiffWorkingTree: "查看工作区 Diff",
        subagentPrompt: "任务",
        subagentResult: "结果",
        copy: "复制",
        copied: "已复制",
        interactionBadge: "需要你确认 · 不会自动批准",
        interactionAnswered: "已回复",
        interactionDeclined: "已拒绝",
        interactionCustomPlaceholder: "或输入自定义回复…",
        interactionConfirm: "确认并继续",
        interactionDecline: "拒绝",
        permissionBadge: "工具权限请求",
        permissionAllowOnce: "仅允许本次",
        permissionAllowSession: "本会话始终允许",
        permissionDeny: "拒绝",
        composerPlaceholder: "向 {runtime} 提问或下达改动任务… (Enter 发送，Shift+Enter 换行)",
        steerPlaceholder: "继续输入或补充指令…",
        send: "发送",
        steer: "插入引导",
        stop: "停止",
        telemetryContext: "上下文 {pct}%",
        telemetryCache: "缓存 {pct}%",
        telemetryTurns: "{turns} 轮 · {tools} 工具",
        telemetryQuota: "配额 {pct}%",
        telemetryDetails: "遥测详情",
        telemetryHide: "收起遥测",
        telemetryContextTitle: "上下文窗口",
        telemetryCacheTitle: "Prompt Cache 与工具",
        telemetryQuotaTitle: "环境配额",
        telemetryCached: "缓存读取",
        telemetryUncached: "新增输入",
        telemetryOutput: "输出",
        telemetryReasoning: "思考",
        telemetryQuotaUnavailable: "当前环境未上报配额窗口。",
        runtimesFailed: "读不到可用的环境：{why}，稍后再试",
        sendFailed: "发送失败：{why}",
        configFailed: "切换配置失败：{why}",
        respondFailed: "提交回复失败：{why}",
        stopFailed: "中断会话失败：{why}",
        attachFile: "添加文件",
        removeFile: "移除 {name}",
        chooseModel: "切换环境与模型",
        permissionMode: "权限模式",
        modeBypass: "全自动",
        modeBypassHint: "不询问，直接改文件、跑命令",
        modeAsk: "先问我",
        modeAskHint: "改文件、跑命令前先问你",
        modePlan: "计划模式",
        modePlanHint: "只读，先拿出计划，你批准后才动手",
        modeFailed: "没能切换权限模式：{why}",
        planBadge: "计划",
        planApprove: "批准并开始",
        planKeep: "继续修改",
        planKeepPlaceholder: "想改哪里（可不填）",
        interactionMulti: "可多选",
        compacted: "上下文已压缩",
        compactedManual: "手动",
        compactedAuto: "自动",
        compactedLeft: "剩 {tokens}",
        compactFailed: "没能压缩：{why}",
        slashTitle: "命令",
        slashCompact: "压缩上下文，腾出空间",
        slashClear: "开始新对话",
        slashModel: "换模型",
        slashPlan: "切到计划模式",
        slashEmpty: "没有匹配的命令",
        hookNotice: "钩子",
        hookBlocked: "钩子 {hook} 拦下了这一步",
        hookFailed: "钩子 {hook} 出错",
        planApproved: "计划已批准",
        planKept: "计划继续修改",
        planWaiting: "计划等你批准",
        planFeedback: "你的意见：{words}",
        telemetryCost: "花费",
        telemetryCostValue: "本会话 {total} · 最近一轮 {last}",
        turnCost: "本轮 {cost}",
        pasteFailed: "图片没贴上：{why}",
        webExcerpt: "返回内容",
        pastedImage: "粘贴的图片",
        thinkingBeforeReply: "正在思考…",
        startingSession: "正在启动会话…",
        turnDuration: "本轮耗时 {duration}",
        copyMarkdown: "复制 Markdown",
        retryMessage: "重试",
        editMessage: "编辑",
        jumpToLatest: "跳到最新",
        unreadCount: "{n} 条新消息",
        errorCategoryNetwork: "网络错误",
        errorCategoryModel: "模型错误",
        errorCategoryRateLimit: "触发限流",
        errorCategoryQuota: "额度不足",
        errorCategoryUnknown: "出错了",
        retryCountdown: "{s}s 后重试",
        nonImageDropped: "暂不支持直接粘贴非图片文件：{name}（请使用添加文件）",
        mentionTitle: "工作区文件",
        mentionEmpty: "没有匹配的文件",
        permissionDenyReasonPlaceholder: "拒绝原因（可不填）",
        permissionDenied: "已拒绝",
        permissionAllowed: "已允许",
        sendDisabledSending: "正在发送…",
        sendDisabledEmpty: "输入内容或添加文件后发送",
        composerHints: "Enter 发送 · Shift+Enter 换行 · / 命令 · @ 文件 · ↑ 编辑上一条",
        steerHints: "Enter 插入引导 · Esc 停止",
        branchLines: "未提交改动 +{added} −{removed}",
        branchClean: "没有未提交的改动",
        branchLastCommit: "上次提交 {ago}",
        emptyExample1: "解释一下这个模块的工作原理",
        emptyExample2: "排查并修复潜在的边界问题",
        emptyExample3: "为最近的改动补充单元测试",
        runtimeReady: "可用",
        runtimeUnavailable: "不可用",
        renameTab: "重命名标签",
        tabTitlePlaceholder: "会话标题…",
      },
      swarm: {
        pill: "Swarm · {working}/{active}",
        openDrawer: "打开 Swarm 协作面板",
        closeDrawer: "收起 Swarm 协作面板",
        tabOverview: "总览",
        tabRoster: "成员",
        tabBoard: "黑板",
        overviewEmpty: "当前暂无协作线程总览。",
        roleCoordinator: "协调者",
        roleWorker: "成员",
        stateWorking: "工作中",
        stateWaiting: "等待中",
        stateWaitingMentions: "等待 @提及 #{seq}",
        stateWaitingAll: "等待全部 #{seq}",
        stateStopped: "已停止",
        stateKilled: "已结束",
        rosterSelectHint: "点击左侧成员查看近期轨迹步骤。",
        transcriptTitle: "近期轨迹",
        transcriptRefresh: "刷新轨迹",
        transcriptEmpty: "暂无可读轨迹步骤。",
        transcriptFailed: "加载轨迹失败：{why}",
        transcriptThinking: "思考",
        boardAll: "全部",
        boardFilterPlaceholder: "过滤黑板消息…",
        boardEmpty: "黑板暂无消息。",
        boardBrief: "任务简报",
        boardJumpLatest: "跳到最新",
        boardCount: "{shown}/{total} 条",
      },
      repoDetail: {
        badgeManaged: "VibeValley 仓库",
        badgeMounted: "本地关联仓库",
        badgeFolder: "本地目录",
        openFullPage: "打开完整仓库页",
        copied: "已复制路径",
        newChat: "新对话",
        newTerminal: "新终端",
        sectionOverview: "概览",
        branch: "当前分支",
        repoType: "类型",
        typeGit: "Git 仓库",
        typeFolder: "普通目录",
        activity: "项目",
        activitySummary: "{worktrees} 工作树 · {tabs} 标签",
        openIssues: "进行中工单",
        runningSessions: "运行中会话",
        maxSessions: "并发上限",
        pullRequest: "合并请求",
        prReady: "可用",
        prUnavailable: "未就绪",
        commits: "提交数",
        languages: "语言构成",
        worktrees: "工作树",
        tabsCount: "{n} 标签",
        closeFolder: "从项目中关闭目录",
      },
    },
    "web.voice": {
      voice: {
        section: { label: "声音" },
        noSettings: "问不到服务端的设置（{why}）。",
        saved: "存好了，下一通电话就用上。",
        persona: {
          intro: "打电话时主助手怎么开口。MOSS Live 连接与测试在",
          page: "页。",
          open: "开口",
          openParts: "人设 · 开场白",
          persona: "人设",
          personaHint: "电话里先答话的模型是谁、怎么说话。它看不到现状，派活由本机的主助手做；写明别编进度。",
          greeting: "开场白",
          greetingHint: "接通时先说的一句。",
        },
        moss: { verify: "测一下能不能接通", checking: "在接…", ok: "接通了" },
        dictate: { start: "语音输入", stop: "停止语音输入", connecting: "正在连接…", listening: "正在听写…", finishing: "识别中…", polishing: "润色中…" },
      },
      moss: {
        intro: "直接和 MOSS Live 说话，或者配置语音通话、合成与听写所用的 MOSS 账号与模型；连线经本机服务端，key 不出这台电脑。",
        talk: "开始通话",
        connecting: "在接通…",
        hangUp: "挂断",
        mute: "静音",
        unmute: "取消静音",
        mutedLabel: "麦克风已静音",
        readyPrompt: "点击「开始通话」开启与主助手的实时语音",
        listeningPrompt: "正在聆听，直接开口即可对话",
        youLabel: "你",
        orchestratorLabel: "主助手",
        nativeCall: "MOSS Live 实时通话",
        nativeNotice: "开始后采集麦克风，音频发送到已配置的 MOSS 账号，可能产生费用；双方最终字幕记进默认频道。离开本页会挂断。",
        liveModel: "实时通话模型（Live）",
        liveModelHint: "用于 MOSS Live 对话与实时流式听写",
        speechModel: "语音合成模型（Speech）",
        speechModelHint: "用于角色音色与「听汇报」语音播报",
        transcriptionModel: "语音转写模型（ASR）",
        transcriptionModelHint: "无 Live 连接时作为输入框语音听写后备",
        unbound: "不使用",
        voicesTitle: "可用音色预览",
        voicesHint: "保存语音合成连接后自动拉取可用音色",
        voicesCount: "{n} 个可用音色",
        voicesEmpty: "当前连接下暂无可用音色",
        manageAll: "在「模型商」中调整模型",
        bindingSummaryTitle: "语音模型绑定概览",
        bindingSummaryNote: "模型与 API 密钥统一由「模型商」维护",
      },
    },
  },
  en: {
    shared: {
      action: {
        run_command: "running a command",
        read_file: "reading a file",
        edit_file: "editing a file",
        search: "searching",
        web: "on the web",
        mcp: "using an MCP tool",
        wait: "waiting",
        other: "using a tool",
        thinking: "thinking",
        speaking_text: "writing its report",
        none: "",
      },
      outcome: { completed: "done", failed: "failed", interrupted: "stopped halfway" },
      status: { backlog: "Backlog", todo: "To do", in_progress: "In progress", in_review: "In review", done: "Done", canceled: "Canceled" },
      scope: { all: "All", active: "Active", backlog: "Backlog", review: "In review", closed: "Closed" },
      priority: { urgent: "Urgent", high: "High", medium: "Normal", low: "Low" },
      deliverable: {
        change: "A change, merged into the repo",
        branch: "A change, left on its branch",
        answer: "An answer, reading only",
        pull_request: "Submit PR/MR",
      },
      delivered: {
        merged: "merged into main",
        pull_request: "its PR was merged",
        kept: "branch kept, not merged",
        none: "nothing to merge",
        submitted: "PR/MR submitted",
      },
      canceled: { dismissed: "canceled", lost: "its working folder is gone" },
      doneWith: "Done, {what}",
      canceledFor: "Canceled, {why}",
      stage: {
        draft: "Draft",
        queued: "Queued",
        working: "Working",
        asking: "Waiting for your answer",
        reviewing: "Waiting for your review",
        stuck: "Stuck",
        done: "Done",
        canceled: "Canceled",
      },
      stuck: { conflict: "conflict", failed: "failed", interrupted: "stopped halfway", quiet: "gone quiet" },
      act: {
        start: "Start",
        answer: "Answer",
        reject: "Send back",
        complete: "Complete",
        acknowledge: "Got it",
        resolve: "Have it resolve the conflict",
        resume: "Carry on",
        cure: "Fix it",
        tell: "Tell it",
        stop: "Stop this round",
        close: "Cancel",
        reopen: "Reopen",
      },
      phase: {
        quiet: "{what} (quiet for {span})",
        done: "this round is done, for you to see{conflict}",
        failed: "this round failed",
        resting: "resting (last round {last}){conflict}",
        rested: "resting{conflict}",
        conflict: "; merging into {base} would conflict ({files})",
        working: "{action}",
        workingOn: "{action}: {label}",
        retrying: "{what} (the model call failed, retry {attempt})",
        retryingOf: "{what} (the model call failed, retry {attempt}/{of})",
      },
      order: { invalid: "not a valid order key", unordered: "order key {a} is not before {b}" },
      greeting: "Hey there! What shall we grow today?",
      seconds: "{n} s",
      minutes: "{n} min",
      join: { labeled: "{label}: {text}", aside: "{text} ({aside})", sentence: "{text}.", separator: ", " },
      repoHealth: { on_track: "On track", at_risk: "At risk", off_track: "Off track" },
      repoHealthReason: {
        stuck_issues: "Stuck issues need attention",
        failed_checks: "Project checks failed",
        overdue_issues: "Overdue issues past due date",
        asking_user: "Waiting for user response",
        blocked_issues: "Blocked by dependencies",
        no_active_progress: "Open backlog with no active progress",
        stale_activity: "No recent commits",
        healthy: "Healthy and moving smoothly",
      },
    },
    "web.agent": {
      newName: "New {runtime}",
      noProfiles: "The server's profiles could not be read: ",
      noRuntimes: "The environments could not be read: {why}",
      loading: "Reading the configuration…",
      noSuch: "There is no such profile.",
      backToAll: "Back to all profiles",
      unnamedAgent: "Unnamed agent",
      unnamed: "Unnamed helper",
      all: "All profiles",
      isNew: "New",
      unsaved: "Not saved",
      saved: "Saved",
      discard: "Discard changes",
      talk: "Message",
      saving: "Saving…",
      create: "Done, save it",
      save: "Save",
      runsLink: "View runs",
      remove: "Delete",
      removeWhich: "Delete {name}?",
      fine: "The configuration is fine: it can be sent work.",
      problems: "Why it cannot be sent",
      cannot: "Cannot be sent: ",
      random: "A random one",
      avatar: "Role avatar",
      avatarHint: "Shown in lists and chat; when unset, the farm animal face is shown.",
      avatarAnimal: "Animal face",
      avatarLabels: {
        orchestrator: "All-Round Assistant",
        fullstack: "Full-Stack Engineer",
        architect: "System Architect",
        frontend: "Frontend Engineer",
        backend: "Backend Engineer",
        reviewer: "Code Reviewer",
        tester: "QA Engineer",
        designer: "UI/UX Designer",
        product: "Product Lead",
        scout: "Tech Scout",
        docs: "Technical Writer",
        pages: "Dashboard Builder",
        slides: "Presentation Lead",
        collector: "Asset Collector",
      },
      looksAs: "On the farm it is",
      looksHint: "Only looks: the same environment can be different animals.",
      wears: "Wears",
      tab: { who: "Who", runtime: "Environment", persona: "Persona", skills: "Skills", tools: "Tools", env: "Environment", memory: "Memory" },
      tabs: "Profile",
      name: "Name",
      nameTip: "The assistant and the captions call it this, and you can name it when you speak.",
      nameTaken: "An agent of this name already exists",
      duty: "Duty",
      dutyTip: "A sentence. The assistant reads it when picking someone.",
      roleHint: "Such as: writes endpoints, changes the server, runs the Go tests",
      tags: "Good for",
      tagsTip: "When your words have these, the assistant on Auto sends it first. Enter adds one.",
      tagsHint: "frontend, tests, docs…",
      enabled: "Enabled",
      enabledHint: "Disabled, the assistant does not send it, and refuses when it is named.",
      voice: "Report voice",
      voiceTip: "Voice used to read this helper's reports aloud sequentially when Listen to reports is on; empty skips playback.",
      voiceNone: "No voice assigned",
      voiceNoSpeech: "Configure a Speech connection in",
      voiceSettingsLink: "Voice & Calls",
      voiceSettingsAfter: "to pick voices.",
      workdir: "Default repo",
      workdirTip:
        "A folder under the projects root (VIBEVALLEY_WORK_ROOT). Used when the assistant sends work without naming a repo; when empty, the repo must be named.",
      workdirHint: "such as clock-in",
      env: "Environment variables",
      envHint: "On top of the environment's own variables.",
      machine: "Environment",
      machineTip: "Changing the environment clears the model and the effort; the looks (animal and outfit) stay.",
      runtimePinned: "This is the default teammate for {runtime}; its environment is pinned.",
      readingMachines: "Reading the environments…",
      available: "available",
      disabled: "disabled",
      checking: "checking…",
      notHere: "not on this machine",
      model: "Model",
      noModels: "This environment cannot list its models right now.",
      loadingModels: "Loading models for this environment…",
      refreshModels: "Refresh models",
      modelLevels: "{name} ({n} effort levels)",
      effort: "Effort",
      effortDefault: "By default the environment decides.",
      defaultEffort: "Default",
      can: "What {runtime} can do",
      steer: "Takes words while it works (steer)",
      noSteer: "Cannot be interrupted while it works: words queue after the round",
      inProcess: "· Runs inside the server process (Node SDK)",
      ownProcess: "· Runs as its own command-line process",
      refuses: "Refuses ",
      colon: ": ",
      persona: {
        append: { label: "Append to the system prompt", detail: "Keeps the environment's own way of working and adds the persona after it. Usually this one." },
        replace: { label: "Replace the system prompt", detail: "Replaces the environment's own system prompt whole. Only when you know what you are doing." },
        prompt: {
          label: "Put at the top of each ticket",
          detail: "Adds the persona before each ticket. Every environment can do it, but a long conversation dilutes it.",
        },
      },
      personaLabel: "Persona",
      personaTip: "Who it is, how it works, what it does not do. It goes to the environment the way picked below.",
      personaHint: "You are a careful backend engineer. Understand the code before you change it…",
      personaMode: "How it goes to the environment",
      library: "Skill library",
      libraryTip: "The skills picked go to the helper with the persona, a section each.",
      manageLibrary: "Manage the skill library",
      ownSkills: "Skills {runtime} installed itself",
      ownSkillsTip: "Reported by the environment: already usable on this machine, no need to tick them here.",
      mcp: "MCP servers",
      mcpHint: "MCP servers passed to the environment when a session opens.",
      removeNamed: "Delete {name}",
      mcpKind: "MCP kind",
      mcpName: "MCP name",
      mcpTarget: "MCP command or address",
      add: "Add",
      disallowed: "Disallowed tools",
      disallowedHint: "This agent cannot use these tools. Click a tool the environment reports below to add it.",
      disallowedExample: "such as WebSearch",
      ownMcp: "MCP servers {runtime} connects itself",
      ownMcpTip: "Reported by the environment, together with those added above.",
      toolsets: "Toolsets",
      toolsetsTip: "Controls which built-in farm toolsets this profile can call (the server also enforces role permissions).",
      toolset: {
        issue: "Issues",
        session: "Sessions",
        channel: "Channels",
        repo: "Repositories",
        cron: "Crons",
        resource: "Resources",
        memory: "Memory",
        media: "Media",
        library: "Library",
        note: "Notes",
      },
      unreported: "This environment does not report this.",
      none: "None.",
      role: { orchestrator: "Assistant", worker: "Helper" },
      mode: {
        managed: "Managed",
        external: "External",
        externalNotice:
          "Registered as an external coding teammate ({code}). It is not auto-dispatched to VibeValley's execution queue and can serve as issue assignee or note collaborator.",
      },
      templates: {
        title: "Templates",
        intro:
          "Each template is a recipe for an agent: its role, duty, persona, the environment it is written for and its look. Installing one adds a profile, and one template can be installed many times; change what is installed as you like, and when the template has a new version the profile says so.",
        open: "Templates",
        openLine: "Recipes for assistants and helpers, to pick from",
        folder: "Template folder",
        folderHint: "The path of a template folder on this machine (with agent.json in it)",
        add: "Add it",
        added: 'The template "{name}" is added, not installed yet',
        onServer: "Uses built-in",
        notHere: "Written for {runtime}, which this machine lacks: once installed, pick another environment in the profile",
        noPersona: "No persona.",
        addedHere: " · added on this machine",
        skill: 'Skill "{name}": {description}',
        fold: "Fold",
        removeAsk: "Delete the template “{name}”?",
        from: 'From the template "{name}", version {version}',
        update: "Update to the template's version {version}",
        updateHint: "The template's new version replaces the duty, tags, persona and how it is given; the name, look, environment, model and variables stay.",
        updated: "Updated from the template",
        galleryTitle: "Starter templates",
        galleryIntro: "Adopt a ready-to-use role with a working style, persona, and skills.",
        showGallery: "Show templates",
        hideGallery: "Hide templates",
        adopt: "Adopt",
        adopted: "{n} adopted",
        adoptedToast: 'Adopted "{name}"',
        willUse: "Uses {runtime}",
        style: "Style · {style}",
        preview: "Persona",
        category: { all: "All", engineering: "Engineering", product: "Product & Design", research: "Research & Docs", orchestration: "Assistants" },
      },
      orchestrator: {
        newName: "New assistant",
        intro:
          "An assistant stays, leads and does no work itself: it hears what you want done, sends helpers to do it, watches progress and passes on results. It runs on VibeValley's own agent, with its own direct messages, memory and trajectory; hand it a channel to look after, and what you say there it answers.",
        page: "Its memory and voice",
        nameTip: "Its name in the chat; others call it with @ and its profile id.",
        model: "Model",
        modelTip: "A DeepSeek model; empty is the default one.",
        modelHint: "deepseek-v4-flash",
        dutyTip: "One sentence: what it looks after.",
        personaTip: "Who it is, how it talks, what it looks after; it follows the assistant's prompt.",
        personaHint: "You look after the clock-in repo; read the tests before sending work…",
        look: "Look",
      },
      list: {
        filterLabel: "Filter by role",
        all: "All",
        orchestrators: "Assistants",
        helpers: "Helpers",
        search: "Search profiles",
        searchHint: "Search code, name, duty, environment, tags…",
        make: "New helper",
        makeOrchestrator: "Add assistant",
        orchestratorLine: "Not a helper: sends work, watches progress, passes on results.",
        orchestratorSummary: "Standing assistant",
        alwaysOn: "The main assistant is always on and cannot be disabled",
        defaultBadge: "Default",
        disabledBadge: "Disabled",
        disable: "Disable",
        enable: "Enable",
        toggle: "{act} {name}",
        emptySearch: "No profiles match the current filters.",
        clearFilter: "Clear filters",
      },
      runtimeDefault: "The environment's default",
      runtimeDefaultModel: "The environment's default ({model})",
      noEffort: "This model has no effort levels.",
      noEffortModel: "{model} has no effort levels.",
      targetMachine: "Execution machine",
      targetMachineTip: "Pin this profile to a specific execution machine, or leave on Auto to route to the local or best online machine.",
      targetMachineAuto: "Auto (local or online)",
      targetMachineOffline: "{name} (offline)",
      targetMachineDraining: "{name} (draining)",
      selector: { ready: "Ready", warn: "Warning", error: "Unavailable", checking: "Checking…", fix: "Fix" },
    },
    "web.audio": {
      title: "Audio studio",
      notice:
        "Requests may incur charges. Canceling stops local waiting, not remote billing. Unknown outcomes are never automatically submitted again. Generated audio supports up to 512 MB per file. Results over 25 MiB stay in Media storage only you can reach, share its 2 GiB quota with uploaded inputs, and cannot be published to a channel.",
      configure: "Configure this capability in AI services first.",
      refresh: "Refresh accounts and configuration",
      account: "Voice account",
      chooseAccount: "Choose an account",
      voices: "Account voices",
      voice: "Voice",
      chooseVoice: "Choose a voice",
      first: "First page / refresh",
      next: "Next page",
      emptyVoices: "No voices returned for this account.",
      queryVoice: "Find a voice on this page",
      queryHint: "Search this account's current page by name or ID. Use Next page for more voices; individual remote lookup and deletion are not supported.",
      speakerTitle: "Multiple speakers",
      speakerHint:
        "Map up to five speakers to voices from the configured account, then add dialogue turns in order (10,000 characters total). Speaker IDs must be unique and use letters, digits, underscores or hyphens.",
      speaker: "Speaker ID",
      addSpeaker: "Add speaker",
      remove: "Remove",
      dialogue: "Dialogue",
      addTurn: "Add turn",
      text: "Text",
      generate: "Generate dialogue",
      designTitle: "Design a voice",
      instructions: "Voice instructions",
      previewText: "Preview text",
      preview: "Generate preview",
      designHint:
        "Preview generation does not save a reusable voice. Listen first, then explicitly save on the original account. Saving is available for WAV, MP3 or FLAC previews up to 30 seconds and 10 MB; longer previews can only be downloaded.",
      voiceName: "Reusable voice name",
      saveVoice: "Save reusable voice",
      savedVoice: "Saved voice: {voice}",
      cloneTitle: "Clone a voice sample",
      cloneHint:
        "Use only a voice you own or have permission to clone: WAV, MP3, M4A or FLAC, up to 30 seconds and 10 MB. Consent applies to this exact file and account revision; changing either requires consent again.",
      consent: "I have permission to use this sample and authorize uploading this file to the selected account for this request.",
      clone: "Create reusable voice",
      transcriptionTitle: "Long audio transcription",
      transcriptionHint:
        "Uploads audio up to one hour to the independently configured transcription account. Async waits for a remote task; streaming saves incoming text and speaker segments immediately. Leaving this page does not cancel the saved task. Only a completed result is final; interrupted streams stay partial and never reconnect or resubmit automatically.",
      execution: "Execution",
      executionHint: "Streaming is available only for the diarization model and its supported snapshot.",
      executionAsync: "Asynchronous task",
      executionStreaming: "Streaming text and speakers",
      partialTitle: "Partial transcript",
      partialTranscript: "Partial transcript — not a completed result.",
      savePartialTranscript: "Save partial transcript as note",
      chooseFile: "Choose an audio file",
      copyTranscript: "Copy transcript",
      copyPartialTranscript: "Copy partial transcript",
      usageAudioSeconds: "Input audio: {value} s",
      input: "Audio file",
      transcribe: "Start transcription",
      timeline: "Speaker timeline",
      noTimestamps: "The provider returned no timestamped segments.",
      saveTranscript: "Save transcript as note",
      openTranscript: "Open saved transcript",
      downloadAudio: "Download audio",
      history: "Audio tasks",
      empty: "No audio tasks yet.",
      pending: "This request is frozen. Checking it again reuses the same ID and account; it does not create another request.",
      check: "Check original request",
      new: "New request",
      newAsk: "Start a separate request? The original may still complete and incur charges.",
      uploading: "Uploading the selected audio to this server…",
      stopUpload: "Stop upload",
      format: "Audio format",
      transcript: "Transcript",
      diarize: "Identify speakers",
      resume: "Resume polling the original task",
      cleanupPreview: "Preview remote file cleanup",
      cleanup: "Retry remote file cleanup",
      cleanupAsk: "Delete the remote input files shown in this preview? This does not regenerate audio or change the saved result.",
      flashTitle: "Flash live playback",
      flashNotice:
        "Start explicitly to generate and play PCM as it arrives. Flash only; the completed stream is saved as WAV. Playback buffers at most five seconds. Stopping, leaving this page or changing devices closes the stream; it cannot reconnect, and charges may still apply.",
      flashStart: "Start generation and playback",
      flashStop: "Stop playback and local task",
      flashDraining: "Stream complete; playing the remaining buffered audio…",
      metadataFile: "Measured from saved audio",
      metadataProvider: "Reported by the provider",
      metadataRate: "{value} Hz",
      metadataDuration: "{value} s",
      metadataChannels: "{value} channels",
      metadataBits: "{value}-bit",
      usageCharacters: "Input characters: {value}",
      usagePrompt: "Prompt tokens: {value}",
      usageCompletion: "Completion tokens: {value}",
      usageTotal: "Total tokens: {value}",
      unknownSpeaker: "Unlabeled speaker",
    },
    "web.base": {
      route: { missing: "This page does not exist", invalid: "This address is invalid", home: "Back to the app" },
      place: {
        dashboard: { label: "Dashboard", hint: "Profile, active sessions, attention summary, and runs" },
        chat: { label: "Channels", hint: "Channels and threads" },
        issues: { label: "Issues", hint: "Every issue from creation to completion" },
        workspace: { hint: "Manage repositories and projects", name: "Projects" },
        code: { label: "Code", hint: "Review diffs, browse commit history, and read source code" },
        content: { label: "Notes", hint: "Notes, canvases, databases, and media" },
        farm: { label: "Farm", hint: "3D papercraft farm courtyard" },
        runtimes: { label: "Environments", hint: "Installed coding environments across machines" },
        team: { label: "Teammates", hint: "Teammates and templates" },
        settings: { label: "Settings", hint: "Profile, general & appearance, models & environments, MCP, connections, data & about" },
      },
      dashboard: {
        title: "Dashboard",
        tabsLabel: "Dashboard views",
        tab: { overview: "Overview", retro: "Retro", runs: "Runs" },
        retro: {
          title: "Cycle Time & Retro",
          subtitle: "{n} issues in window",
          windowLabel: "Retro time window",
          window: { "7d": "7d", "14d": "14d", "30d": "30d", all: "All" },
          copyReport: "Copy Retro Markdown Report",
          copiedReport: "Copied Retro Report",
          copiedToast: "Retro Markdown report copied to clipboard",
          retry: "Retry",
          empty: "No issues recorded in this time window.",
          kpi: {
            throughput: "Throughput",
            throughputSub: "{done} done · {canceled} canceled · {open} open",
            completionRate: "{pct}% completion",
            cycleTime: "Cycle Time (Created → Closed)",
            reviewWait: "Review Wait (Queued → Reviewed)",
            medianP90: "P50 {median} · P90 {p90}",
            samples: "{n} samples",
            dueSla: "Due Date SLA",
            dueSub: "{onTime} on time · {overdue} overdue · {noDue} no due date",
            rework: "Findings Rework",
            reworkSub: "{issues} issues · {findings} findings ({unresolved} open)",
          },
          breakdown: {
            byRepo: "By Repository",
            byTag: "By Tag",
            byAgent: "By Agent",
            empty: "No breakdown entries in this window.",
            bucketMeta: "{done} done · {rework} rework · {overdue} overdue",
            showAll: "Show all {n}",
            showLess: "Show less",
            medianShort: "P50 {median}",
            noRepo: "No repository",
            untagged: "Untagged",
            unassigned: "Unassigned",
          },
          overdue: {
            title: "Overdue Items",
            empty: "No overdue items in this window.",
            issue: "Issue",
            status: "Status",
            owner: "Repo / Agent",
            delay: "Overdue",
          },
          rework: {
            title: "Rework & Findings Items",
            empty: "No rework findings recorded in this window.",
            issue: "Issue",
            status: "Status",
            owner: "Repo / Agent",
            findings: "Findings",
            unresolved: "{n} open",
            allResolved: "All resolved",
          },
          markdown: {
            heading: "Issue Retro Report ({window})",
            summary: "Summary",
            throughputLine: "Throughput: {done} done, {canceled} canceled, {open} open (total {total})",
            cycleLine: "Cycle time (Created -> Closed): median {median}, P90 {p90} ({n} samples)",
            reviewLine: "Review wait (Queued -> Reviewed): median {median}, P90 {p90} ({n} samples)",
            dueLine: "Due SLA: {onTimeRate} on-time ({onTime} on time, {overdue} overdue, {noDue} without due date)",
            reworkLine: "Rework: {reworkRate} ({issues} issues, {findings} findings, {unresolved} unresolved)",
          },
        },
        stats: { working: "Active sessions", waiting: "Needs response", issues: "Open issues", review: "In review" },
        pulse: {
          title: "Live Execution Pulse",
          empty: "No active helper sessions right now. Dispatch work from Issues or Channels.",
          active: "{n} active sessions",
          openRuns: "Open all runs",
        },
        pending: {
          title: "Needs Review & Action",
          waiting: "Waiting on your reply",
          inReview: "Issues in review",
          todo: "Todo issues",
          zeroTitle: "All caught up",
          empty: "Nothing needs your attention right now.",
          openIssues: "Open issues board",
        },
        recent: { title: "Recent Runs", empty: "No runs recorded yet." },
        quick: { title: "Quick Navigation" },
      },
      link: { connecting: "Connecting", open: "Connected", lost: "Lost, reconnecting" },
      rail: "Workbench",
      farm: "Back to the farm",
      update: "Update",
      working: "Open · {n} working",
      chips: {
        drop: "Remove {v}",
        valueOf: "{k}'s value",
        removeKey: "Delete {k}",
        remove: "Delete",
        name: "Variable name",
        value: "Variable value",
        valueHint: "Value",
        nameFirst: "Enter a name first",
        add: "Add",
      },
      toasts: "Notices",
      verb: { create: "Create", save: "Save", delete: "Delete", cancel: "Cancel", dismiss: "Dismiss" },
      confirm: { final: "This cannot be undone." },
      runtime: "Runs on: {name}",
      user: "Me",
      orchestrator: "Assistant",
      unreachable: "The server cannot be reached for now: try again when it is back.",
      table: { empty: "No rows" },
      form: {
        invalid: "Check this field.",
        validationUnavailable: "Validation is unavailable. Your input has been kept.",
        deliveryUnknown:
          "The request may have arrived, but no confirmation was received. Your input has been kept; check the saved result before trying again.",
        asking: "Asking the server…",
        unreachable: "The server cannot be asked: {why}",
        none: "None yet",
        unset: "Not set",
        removeOnSave: "Removed when saved",
        removeKey: "Remove {label}",
        keepKey: "Keep {label}",
        undo: "Undo",
        keepEmpty: "Leave empty to keep",
        save: "Save",
        reset: "Reset",
        remove: "Delete",
        from: { settings: "saved in the settings", config: "from the configuration (vibevalley.yaml or the environment)" },
        inUse: "Using {hint} ({from})",
        fromOnly: "In use ({from})",
        example: "e.g. {value}",
      },
      time: {
        justNow: "just now",
        secondsAgo: "{s}s ago",
        minutesAgo: "{m} min ago",
        hoursAgo: "{h, plural, one {an hour ago} other {# hours ago}}",
        daysAgo: "{d, plural, one {a day ago} other {# days ago}}",
        monthsAgo: "{m, plural, one {a month ago} other {# months ago}}",
        yearsAgo: "{y} years ago",
        seconds: "{s}s",
        minutes: "{m} min {s}s",
        hours: "{h} h {m} min",
        round: {
          underMinute: "under a minute",
          minutes: "{m} min",
          hours: "{h, plural, one {an hour} other {# hours}}",
          days: "{d, plural, one {a day} other {# days}}",
        },
        tenths: "{s}s",
        today: "Today",
        yesterday: "Yesterday",
        clock: "{am, select, true {{hh}:{mm} AM} other {{hh}:{mm} PM}}",
        weekdays: { "0": "Sun", "1": "Mon", "2": "Tue", "3": "Wed", "4": "Thu", "5": "Fri", "6": "Sat" },
        monthDay: "{month, select, 1 {Jan} 2 {Feb} 3 {Mar} 4 {Apr} 5 {May} 6 {Jun} 7 {Jul} 8 {Aug} 9 {Sep} 10 {Oct} 11 {Nov} other {Dec}} {day}",
        month: "{month, select, 1 {Jan} 2 {Feb} 3 {Mar} 4 {Apr} 5 {May} 6 {Jun} 7 {Jul} 8 {Aug} 9 {Sep} 10 {Oct} 11 {Nov} other {Dec}}",
        date: "{m, select, 1 {Jan} 2 {Feb} 3 {Mar} 4 {Apr} 5 {May} 6 {Jun} 7 {Jul} 8 {Aug} 9 {Sep} 10 {Oct} 11 {Nov} other {Dec}} {d}, {y}",
        day: "{weekday}, {m, select, 1 {Jan} 2 {Feb} 3 {Mar} 4 {Apr} 5 {May} 6 {Jun} 7 {Jul} 8 {Aug} 9 {Sep} 10 {Oct} 11 {Nov} other {Dec}} {d}",
      },
      money: { underCent: "under ¥0.01", about: "about {yuan}", spent: "spent {yuan}" },
      cast: {
        species: { bear: "Bear", rabbit: "Rabbit", fox: "Fox", cat: "Cat", owl: "Owl", hedgehog: "Hedgehog", raccoon: "Raccoon" },
        outfit: { farmer: "Farmer", gardener: "Gardener", rain: "Raincoat", winter: "Winter coat" },
        pose: { idle: "Standing by", walk: "Walking over", think: "Pondering", work: "Working", cheer: "Done", worry: "Bugs!" },
      },
      reading: "Reading…",
      write: "Remember it",
      secret: { hide: "Hide", peek: "Peek" },
      big: "{n}k",
      file: { pdf: "PDF · opens in a new tab", remove: "Remove {name}" },
      lightbox: { label: "Pictures", prev: "Previous", next: "Next", original: "Open the original", close: "Close" },
      shortcuts: {
        title: "Keyboard shortcuts",
        place: {
          everywhere: "Everywhere",
          composer: "Message box",
          lists: "Menus and lists",
          issues: "Issues",
          pictures: "Pictures",
          library: "Library",
          farm: "Farm",
          desktop: "Desktop app (system-wide)",
        },
        say: {
          undo: "Undo the last change (while its notice shows)",
          issueNext: "Select the next issue",
          issuePrev: "Select the previous issue",
          issuePeek: "Preview the selected issue",
          issueOpen: "Open the selected issue",
          issueStatus: "Change the status in the detail",
          palette: "Command palette",
          switcher: "Jump to a channel, thread or direct message",
          sheet: "Open this sheet",
          close: "Close a dialog, menu or popover",
          send: "Send",
          newline: "New line",
          mention: "Call someone",
          editLast: "Edit your last message (box empty)",
          dropReply: "Stop replying to that message",
          move: "Move up and down",
          pick: "Pick",
          flip: "Previous, next",
          tool: "Hold the nth tool",
          names: "Hold to name everything in the yard",
          farmMenu: "Put the tool down, or open the menu",
          debug: "Debug console",
          voice: "Talk to the assistant (changeable in settings)",
          command: "Commands: a ticket, remember, stop, a direct message",
          newIssue: "New issue",
          libraryMove: "Move between files",
          libraryLook: "See the picture full screen",
          libraryRemove: "Remove the selected from the library",
        },
      },
      rich: {
        copy: "Copy",
        copied: "Copied",
        more: "Show all",
        less: "Show less",
        lines: "{n} lines",
        diagram: "Diagram",
        diagramFailed: "This diagram cannot be drawn: {why}",
        longMore: "Show all",
        longLess: "Show less",
        expand: "Expand",
        viewDiagram: "Diagram",
        viewSource: "Source",
        zoomIn: "Zoom in",
        zoomOut: "Zoom out",
        zoomReset: "Reset zoom",
      },
      compare: {
        title: "Compare",
        before: "Before",
        after: "After",
        sideBySide: "Side by side",
        slider: "Slider",
        modeLabel: "Compare view mode",
        annotations: "Annotations",
        sliderPosition: "Slider position",
        zoom: "Zoom {label}",
        addAction: "Add compare",
        dialogTitle: "Insert comparison",
        titleLabel: "Title (optional)",
        titlePlaceholder: "e.g. Button alignment fix",
        pickHint: "Click to pick or drop an image",
        uploading: "Uploading…",
        replace: "Replace image",
        clear: "Remove image",
        addAnnotation: "Add annotation",
        annotationNote: "Annotation note",
        annotationNotePlaceholder: "Describe the issue or fix",
        removeAnnotation: "Remove annotation",
        sideLabel: "Side",
        sideBoth: "Both",
        toneLabel: "Tone",
        toneIssue: "Issue",
        toneFixed: "Fixed",
        toneNote: "Note",
        submit: "Insert compare",
        cancel: "Cancel",
        uploadFailed: "Image upload failed: {why}",
      },
      updateInstall: "Update",
      updateInstalling: "Installing",
      updateVerifying: "Verifying",
      updateReadyOneClick: "v{next} is ready — click to review & restart",
      updateReadyTitle: "Version {next} is ready",
      updateReadyHint: "Downloaded and verified in the background. Restart to apply.",
      updateLaterOnQuit: "Later, on quit",
      updateReleasePage: "View full release notes",
      updateNotesTitle: "What's new",
      intent: { timedOut: "No answer in time; try again", offline: "Not connected to the farm, so this was not sent" },
      pickTooLarge: "{name} was not added: it is over 512 MiB",
      openTerminal: "Open a terminal here",
      play: "Play",
      stop: "Stop",
    },
    "web.channel": {
      tab: { chat: "Channels", issues: "Tickets", crons: "Scheduled tasks" },
      defaultRepo: "default repo {repo}",
      channels: "Channels",
      defaultHint: "The default channel: you, the assistant and the helpers are all here",
      findHint: "Find in this channel…",
      find: "Find in this channel",
      findMessages: "Find messages",
      settings: "Channel settings",
      listenReports: "Listen to reports",
      listenReportsActive: "Listening to reports (click to turn off)",
      inChannel: "In the channel",
      empty: "Nobody has spoken in {label}: tell the assistant something to do.",
      sendToPeople: "Message {label}: the assistant cannot answer now, only people will read it",
      starterTitle: "Try saying",
      starterReview: "List the tickets waiting for review today",
      starterFix: "Open a ticket to fix the login timeout",
      starterWeekly: "Summarize this week's progress",
      orchestratorUnavailable: "Unavailable: {why}",
      sendTo: "Message {label}",
      side: "Channels and helpers",
      channelsTitle: "Channels",
      directsTitle: "Direct messages",
      newChannel: "Create a channel",
      newChat: "New channel or DM",
      filter: { label: "Filter channels", all: "All", group: "Channels", direct: "Direct" },
      emptyPreview: "No messages yet",
      emptyList: "No channels yet",
      runsEntry: "View running sessions",
      mood: { idle: "Idle", listening: "Online", thinking: "thinking", speaking: "speaking", unavailable: "Unavailable" },
      orchestrator: "Assistant",
      nobodyOnIt: "No helper is on it now; the thread stays",
      replies: "{n, plural, one {# reply} other {# replies}}",
      thread: "Thread",
      closeThread: "Close the thread",
      threadEmpty: "Nobody has spoken in this thread yet. Its helper sees what is said here.",
      sayInThread: "Say it in the thread; {name} sees it",
      reply: "Reply in this thread",
      dialog: {
        repoExample: "such as clock-in",
        cancel: "Cancel",
        name: "Name",
        nameHint: "Letters, digits, Chinese characters, - and _, up to 24",
        nameExample: "such as clock-in",
        description: "Description (optional)",
        descriptionHint: "What is this channel for?",
        repo: "Default repo (optional)",
        repoHint: "Work sent in this channel without a repo goes to this one",
        repoNone: "Empty means none: the assistant asks which repo when sending work",
        settingsOf: "Settings of # {name}",
        save: "Save",
      },
      issues: {
        emptyTitle: "No tickets yet",
        empty: "No issues in this channel yet. Ask the assistant for something to be done; the issues it hands out show up here.",
        openBoard: "Open issues board",
        thread: "Ticket thread",
      },
      crons: {
        emptyTitle: "No scheduled tasks",
        empty: "Ask the assistant in this channel and it runs on schedule.",
        next: "next {next}",
        direct: "straight to {agent}",
        byOrchestrator: "set by the assistant",
        label: 'Scheduled task "{name}"',
        on: "On",
        off: "Off",
        removeWhich: 'Delete the scheduled task "{name}"',
        removeAsk: "Delete the scheduled task “{name}”?",
        approveWhich: 'Approve the scheduled task "{name}"',
        approve: "Approve",
        refuseWhich: 'Dismiss the scheduled task "{name}"',
        example: "Run the tests every day at 9am",
      },
      messages: {
        label: "Messages",
        containingCount: '{n} messages with "{text}"',
        start: "The start of the messages",
        loadingOlder: "Loading earlier messages…",
        older: "Older messages",
        notFound: "Nothing found",
        thinking: "thinking…",
        typing: "typing…",
        foldDispatch: "Fold the dispatch",
        unfoldDispatch: "Unfold the dispatch",
        user: "You",
        dispatch: "Sent work",
        spent: "This round spent {spent}",
        unread: "{n} new",
        edited: "(edited)",
        deleted: "This message was deleted",
        replyGone: "The original message was deleted",
        pinned: "Pinned",
        newMessages: "New messages",
        searching: "Searching…",
        inThread: "in {address}",
        file: "File · {size}",
        reactedBy: "{names} reacted with {emoji}",
        handedTo: "Seen by {names}",
        linked: "Go to message {number} in {where}",
        newBelow: "{n} new below",
        toLatest: "Back to the newest",
        roundFor: "{what} · {took}",
        sentTo: "Sent {who} on",
        sending: "Sending…",
        notSent: "Not sent",
        retrySend: "Send again",
        dropSend: "Drop it",
        searchFailed: "The search failed: {why}",
        readFailed: "Could not read the messages: {why}; trying again shortly",
      },
      tools: {
        label: "What this message offers",
        react: "React",
        reply: "Reply",
        thread: "Open a thread",
        pin: "Pin",
        unpin: "Unpin",
        edit: "Edit",
        removeAsk: "Delete this message?",
        pick: "Pick a reaction",
        editHint: "Enter saves · Esc cancels",
      },
      pins: { open: "Pinned messages", title: "Pinned", none: "Nothing is pinned here yet", failed: "Could not read the pins: {why}" },
      members: { open: "Members", title: "Members", user: "You", none: "No helpers here yet", inChannel: "An assistant in the channel" },
      composer: {
        notSent: "Not sent: {why}",
        who: "Who",
        mention: "Mention someone",
        stopHint: "Stops the assistant's round; helpers already sent keep working",
        send: "Send",
        sendHint: "Enter sends · Shift+Enter for a new line",
        replying: "Replying to {name}",
        cancelReply: "Cancel the reply",
        attach: "Attach a file",
        uploadFailed: "Not uploaded: {why}",
        command: "Commands",
        noteContext: "Context: {title}",
        noteSlide: "Slide {n}",
        noteSelected: "{n} selected",
        clearContext: "Remove attached context",
        runningHint: "Working — send a follow-up or click stop",
        dictateStart: "Voice dictation (ASR)",
        dictateStop: "Stop dictation",
        dictateConnecting: "Connecting audio…",
        dictateListening: "Listening…",
        dictateFinishing: "Transcribing…",
        dictatePolishing: "Polishing…",
        dictateRevertRaw: "Revert to raw",
      },
      manage: {
        name: "Name",
        category: "Group (optional)",
        categoryHint: "The sidebar lists channels by group",
        members: "Assistants in the channel",
        membersHint: "The assistants in the channel see what is said here without @ anyone, and the reports; with none in it, @ someone to get an answer",
        notify: "Notify",
        notifyAll: "All",
        notifyMentions: "Only @user",
        notifyNone: "Nothing",
        notifyHint: "Nothing means no unread count, no Inbox and nothing forwarded to WeChat",
        archive: "Archive",
        unarchive: "Unarchive",
        archiveHint: "An archived channel leaves the sidebar; its messages and address stay",
        remove: "Delete channel",
        removeSure: "Delete it",
        removeWill: "Deleting it:",
        archivedTitle: "Archived",
        muted: "Muted",
        mentionsOnly: "Only @",
      },
      threadList: {
        title: "This channel's threads",
        none: "No threads in this channel yet",
        archived: "Archived threads ({n})",
        rename: 'Rename "{title}"',
        archive: 'Archive "{title}"',
        unarchive: 'Unarchive "{title}"',
        notify: "Thread notifications",
      },
      more: {
        label: "More",
        copyLink: "Copy link",
        copied: "Link copied",
        markUnread: "Mark unread from here",
        jump: "Jump to it",
        promoteIssue: "Promote to ticket",
        saveNote: "Save as note",
      },
      promote: {
        source: "From {where}",
        saveTitle: "Save message as note",
        noteTitle: "Title",
        noteType: "Type",
        noteContent: "Content",
        noteSave: "Save note",
        noteSaved: 'Saved as "{title}"',
        noteNote: "Saved from {where}",
        fallbackTitle: "Message #{number}",
      },
      switcher: {
        open: "Jump to…",
        title: "Jump to a channel, thread or direct message",
        hint: "Type a name; # finds channels and threads, @ direct messages",
        none: "Nothing found",
        direct: "Direct message",
        newDirect: "New direct message",
      },
      farmSearch: {
        title: "Search everything",
        hint: "Find messages…",
        filters: "from:user  in:#channel  has:file / image / link  before: / after:2026-10-01",
        none: "Nothing found",
        searching: "Searching…",
        failed: "The search failed: {why}",
      },
      direct: {
        pick: "Talk with",
        none: "No profiles yet",
        open: "Talk with {name}",
        localAgents: "Local agents",
        localAgentReady: "Ready",
        localAgentWorking: "Working",
      },
      emoji: {
        open: "Emoji",
        groups: { frequent: "Frequent", faces: "Faces", hands: "Hands", things: "Things", nature: "Nature", signs: "Signs" },
        more: "More emoji",
      },
      media: {
        pdf: "PDF · opens in a new tab",
        drop: "Drop to upload here",
        uploadingFile: "{name} {percent}%",
        keep: "Keep {name}",
        takeOff: "Take off {name}",
        preview: "Link preview",
      },
      names: {
        issueThread: "Ticket thread",
        talkThread: "{who}'s thread",
        thread: "Thread",
        mention: { orchestrator: "@assistant", user: "@user", everyone: "@everyone" },
        orchestratorNote: "sends work, splits plans, answers how it goes",
        everyone: "Everyone",
        everyoneNote: "wakes every helper here",
        teammateNote: "{code} · not in this channel",
        noteRef: "Note",
      },
      noteWidth: "Note width (drag; double-click to reset)",
      threadWidth: "Thread width (drag; double-click for the default)",
      commands: {
        issue: { name: "Write a ticket", args: "title", note: "Kept as a draft, in this channel's repository", needs: "Write the ticket's title after /issue" },
        remember: {
          name: "Have the assistant remember",
          args: "a line",
          note: "Kept in the memory of the assistant here",
          needs: "Write what it should remember after /remember",
        },
        stop: { name: "Stop the assistant", args: "", note: "The assistant here stops this turn; helpers it sent keep working", needs: "" },
        dm: { name: "Direct message", args: "name", note: "Opens the direct channel with this profile", needs: "Write the profile's name or id after /dm" },
        imagegen: {
          name: "Make an image",
          args: "description",
          note: "The assistant here draws it with MOSS and posts it here",
          needs: "Write what to draw after /imagegen",
          nowhere: "Open a channel first to make an image",
          notReady: "Images aren't set up: {why}. Press Enter to set it up",
        },
        done: { issue: "Written down as #{n}", remember: "Remembered", stop: "Stopped", imagegen: "Handed to the assistant; the image will be posted here" },
        skillArgs: "args (optional)",
        skillNote: "Run skill",
      },
      lacks: "cannot answer: {why}",
      lacksFix: "Settings",
    },
    "web.code": {
      title: "Code",
      slot: {
        repo: "Current repository",
        worktree: "Current worktree",
        branch: "Current branch",
        sync: "Remote sync",
        mainWorktree: "Main",
        detachedHead: "Detached HEAD",
        noRepo: "No repository selected",
        noWorktrees: "No worktrees found",
        noBranches: "No matching branches",
        filterRepos: "Filter repositories…",
        filterBranches: "Filter branches…",
        fetch: "Fetch",
        fetching: "Fetching…",
        pull: "Pull",
        pulling: "Pulling…",
        neverFetched: "Never fetched",
        justNow: "Just now",
        fetchedAgo: "Fetched {time}",
      },
      tab: { changes: "Changes", history: "History", files: "Files" },
      filter: {
        changesPlaceholder: "Filter changed files…",
        historyPlaceholder: "Filter commits…",
        filesPlaceholder: "Search files by path…",
        all: "All",
        modified: "Modified",
        added: "Added",
        deleted: "Deleted",
        staged: "Staged",
      },
      list: {
        changedFiles: "{n} changed files",
        changedFileSingle: "1 changed file",
        noChanges: "Working tree is clean",
        noChangesHint: "No uncommitted modifications in this worktree.",
        noFilterMatches: "No matching files",
        noCommits: "No commits yet",
        noCommitMatches: "No matching commits",
        loadingCommitFiles: "Loading commit files…",
        noFiles: "No files in this directory",
        searchResults: "{n} matches",
        searchingFiles: "Searching files…",
      },
      viewer: {
        unified: "Unified",
        split: "Split",
        ignoreWhitespace: "Ignore whitespace",
        wordWrap: "Word wrap",
        viewSource: "View full source",
        viewDiff: "View diff",
        copiedPath: "Path copied",
        viewOptions: "Diff view options",
        emptyTitle: "Select a file to inspect",
        emptyHint: "Choose a changed file, commit, or source file from the left panel.",
        noRepoTitle: "No repository loaded",
        noRepoHint: "Add a repository in Projects or choose one from the top bar.",
        nativeDiffHint: "Showing native GPUI DiffView for {path}",
        nativeCommitHint: "Showing commit {sha} diff",
        nativeFileHint: "Showing native GPUI FileViewer for {path}",
      },
    },
    "web.connector": {
      connectors: {
        section: { label: "Connectors" },
        label: { weixin: "WeChat", feishu: "Feishu" },
        how: { weixin: "Scan to sign in, message the bot", feishu: "Scan to make a bot", qq: "Fill in the QQ bot's AppID" },
        notes: {
          weixin: {
            "0": "Only the WeChat that scanned counts: what others send this bot does not come in.",
            "1": "When a helper finishes, its report goes to WeChat at once, without waiting for you to speak first. When WeChat sometimes refuses, reports wait and are retried later (further apart each time, at most half an hour), and also come with your next message (several joined in one).",
            "2": "It uses Tencent's official interface for bots (the same as OpenClaw's WeChat plugin).",
          },
          feishu: {
            "0": "After the scan, Feishu makes a bot app that is yours alone; nothing to set up by hand on the open platform.",
            "1": "Then find the bot in Feishu and send it the pairing code in a direct message: whoever sends the code counts as you, and only their words come in. Direct messages only, not groups.",
            "2": "A Feishu bot can message you any time, so reports do not wait for you to speak first.",
          },
          qq: {
            "0": "QQ cannot make a bot by scanning: make one on the QQ open platform (q.qq.com) first, turn on direct messages, and fill in its AppID and AppSecret here.",
            "1": "Add the bot with your own QQ and send it the pairing code in a direct message: whoever sends the code counts as you. Direct messages only.",
            "2": "QQ lets a bot reply only for a short while after you speak. Reports after that wait, are retried later, and come with your next message.",
          },
        },
        always:
          "Helpers can run commands on this computer, so only you count; reply quoting a report and your words go to that ticket's thread. VibeValley only connects out and opens no port.",
        state: {
          off: "Not connected",
          waiting: "Waiting for your scan",
          scanned: "Scanned, waiting for the phone to confirm",
          verify: "Enter the digits on the phone",
          pairing: "Waiting for your pairing code",
          connected: "Connected",
          paused: "Paused",
        },
        list: "Connectors",
        intro: "Talk to the assistant in a chat app: send work, ask how it goes, get reports.",
        know: "Good to know",
        disconnect: "Disconnect",
        weixinIntro:
          "Scan a code with WeChat on your phone and talk to the assistant in WeChat: send work, ask how it goes; helpers' reports and questions come to WeChat too.",
        feishuIntro: "Scan a code with Feishu on your phone and Feishu makes a bot for you; talking to it in Feishu is talking to the assistant.",
        scan: "Sign in to {app} by scanning",
        pairing: "The bot is connected. Last step: with your own {app}, message this bot directly and send:",
        pairingNote: "Whoever sends this code counts as you: from then on only that person's words come in. The code works once.",
        user: "You",
        channel: "Connected to",
        since: "Connected since",
        lastInbound: "Last heard from you",
        pending: "Waiting to be sent to you",
        pendingCount: "{n}: sent with your next message",
        noPending: "None",
        paused: "The sign-in expired: retrying after {clock}; or disconnect and connect again.",
        whichChannel: "Which channel it connects to",
        qqIntro: "Make a bot on the QQ open platform, turn on direct messages, and fill in its AppID and AppSecret here.",
        qqPlatform: "Open the QQ open platform",
        secretHint: "Kept only in this computer's database, and never shown again.",
        secret: "The bot's secret",
        connectQq: "Connect the QQ bot",
        scanWith: "Scan this code with {app} on your phone.",
        scanned: "Scanned: confirm on the phone.",
        digits: "Enter the digits shown on the phone:",
        gettingQr: "Getting the QR code…",
        qr: "{app} sign-in QR code",
        phoneDigits: "Digits on the phone",
        ok: "OK",
        cannotScan: "Cannot scan? Open this link on the phone: ",
        newCode: "Another code",
      },
    },
    "web.devtools": {
      title: "DevTools",
      tabs: {
        overview: "Overview",
        routes: "Routes",
        timeline: "Timeline",
        trajectory: "Trajectory",
        state: "State & Cache",
        lab: "Lab & Overrides",
        remote: "Remote VDP",
      },
      actions: {
        refresh: "Refresh",
        autoRefresh: "Auto-refresh",
        pause: "Pause",
        resume: "Resume",
        detach: "Detach Window",
        close: "Close",
        clear: "Clear",
        exportBundle: "Export Bundle",
        exporting: "Exporting…",
        copy: "Copy",
        copied: "Copied",
        apply: "Apply",
        reset: "Reset",
        disconnect: "Simulate Disconnect",
        inspect: "Inspect Canvas",
        inspectCancel: "Cancel Inspect",
        jumpToSource: "Jump to Source",
        clearHighlight: "Clear Highlight",
        exportTrajectory: "Export Eval Bundle",
        jumpToTimeline: "View in Timeline",
        jumpToTrajectory: "View in Trajectory",
      },
      inspector: {
        title: "Canvas Inspector",
        active: "Inspector active — click any element or canvas in the main window.",
        surface: "Surface",
        noSource: "No source location recorded",
      },
      lanes: { all: "All Lanes", coreApply: "Core::apply", bridgeRpc: "Bridge RPC", oarWire: "OAR Wire", gpuiFrame: "GPUI Frame" },
      overview: {
        channel: "Channel",
        version: "Version",
        loopbackUrl: "Loopback URL",
        homePath: "Host Path",
        workRoot: "Space Root",
        dbPath: "Database",
        bundleMode: "Bundle Mode",
        bootTime: "Boot Time",
        activeSessions: "Active Helpers",
        activeClients: "Active Clients",
        activeSubscriptions: "Active Subscriptions",
        latestSeq: "Latest Seq",
        lastFrameMs: "Last Frame",
        runtimes: "Environments",
        installed: "Installed",
        notInstalled: "Not Installed",
        ready: "Ready",
        notReady: "Not Ready",
        graph: "Topology",
        clients: "Clients",
        sessions: "Helpers",
        watches: "Watches",
        subscriptions: "Subscriptions",
        bundleExported: "Bundle saved to {path} ({redacted} redacted)",
      },
      routes: { searchPlaceholder: "Filter routes…", empty: "No route state available." },
      timeline: {
        searchPlaceholder: "Search events…",
        slowOnly: "Slow Only",
        slow: "Slow",
        dropped: "{count} dropped",
        empty: "No timeline events recorded yet.",
        durationUs: "{us} µs",
        correlationId: "Correlation #{id}",
      },
      trajectory: {
        kind: { issueSession: "Ticket", workspaceChat: "Project chat", orchestrator: "Assistant" },
        silentError: "Silent Error",
        tokens: "Tokens",
        rawPayload: "Raw Payload",
        truncated: "Truncated ({bytes} B)",
        subagents: "Subagents",
        subagentTree: "Subagent Tree",
        allAgents: "All Agents",
        systemPrompt: "System Prompt",
        turns: "Rounds",
        turnIndex: "Round #{index}",
        prompt: "Prompt",
        events: "Events",
        rawEntries: "Wire Entries",
        voyageRecords: "Voyage Records",
        emptyList: "No trajectories recorded yet.",
        selectPrompt: "Select a trajectory to inspect its rounds and raw frames.",
        exported: "Exported eval bundle to {dir}",
        inspectCmd: "Inspect Command",
        replayCmd: "Replay Command",
      },
      state: {
        seq: "State Seq",
        slices: "Slices",
        watchers: "{count} watchers",
        counts: "Entity Counts",
        caches: "Caches",
        entries: "{count} entries",
        issues: "Tickets",
        sessions: "Helpers",
        channels: "Channels",
        agents: "Profiles",
        repos: "Repos",
        notes: "Notes",
        inbox: "Inbox",
        mediaJobs: "Media",
        emptyCaches: "No cache metrics reported.",
        collab: "Loro Collab & EphemeralStore",
        emptyCollab: "No active collaborative notes.",
        frontiers: "Frontiers",
        presence: "EphemeralStore Peers",
        noPeers: "No active ephemeral peers",
        ttl: "TTL {ms}ms",
      },
      lab: {
        rpcDelayMs: "RPC Delay (ms)",
        sliceDelayMs: "Slice Delay (ms)",
        targetFilter: "Target Filter",
        targetFilterPlaceholder: "e.g. issue.* or slice:board",
        disconnectTopic: "Disconnect Topic",
        disconnectTopicPlaceholder: "e.g. slice:board or channel.follow",
        applied: "Overrides applied.",
        resetDone: "Overrides reset to defaults.",
        warning: "Active fault injection affects all views in this process.",
      },
      remote: {
        discover: "Local Instances",
        scan: "Scan",
        scanning: "Scanning…",
        emptyDiscover: "No debuggable VibeValley instances found. Launch another instance with --remote-debugging-port=<port> or VIBEVALLEY_DEBUG_PORT=0.",
        attach: "Attach",
        attaching: "Attaching…",
        disconnect: "Disconnect",
        connected: "Connected",
        manualTitle: "Manual Connect",
        port: "Port",
        portPlaceholder: "e.g. 9222",
        token: "Token",
        tokenPlaceholder: "Paste debug token…",
        connect: "Connect",
        invalidPort: "Enter a valid TCP port (1–65535).",
        targets: "Targets",
        emptyTargets: "No targets reported by remote instance.",
        shellTitle: "Remote Shell & Actions",
        route: "Route",
        theme: "Theme",
        themeDark: "Dark",
        themeLight: "Light",
        viewport: "Viewport",
        navigate: "Navigate",
        routePlaceholder: "e.g. /issues or /library",
        toggleTheme: "Toggle Theme",
        resize: "Resize",
        width: "Width",
        height: "Height",
        captureShell: "Capture Shell",
        captureWebView: "Capture WebView",
        capturing: "Capturing…",
        screenshot: "Live Screenshot",
        uiProbeTitle: "UI Probe",
        testIdPlaceholder: "testID (exact)",
        textPlaceholder: "text contains…",
        rolePlaceholder: "role (e.g. link)",
        query: "Query",
        tree: "Tree",
        press: "Press",
        pressedFeedback: "Pressed {testId}",
        emptyUi: "No UI nodes matched.",
        rpcTitle: "Raw VDP JSON-RPC",
        rpcMethod: "Method",
        rpcMethodPlaceholder: "e.g. Shell.getState",
        rpcParams: "Params (JSON)",
        rpcSend: "Send RPC",
        invalidJson: "Params must be valid JSON.",
        logsTitle: "Event & Log Stream",
        logsEnable: "Enable Stream",
        logsDisable: "Stop Stream",
        emptyLogs: "No remote events recorded yet.",
      },
      status: {
        loading: "Loading…",
        error: "Failed to load DevTools data: {reason}",
        disabled: "DevTools are disabled on the server.",
        empty: "Nothing to show.",
      },
    },
    "web.farm": {
      panel: { harvest: "Harvest {name}'s plot", helper: "{name} · Task guide", sow: "Sow · plot {plot}", water: "Water {name}", shop: "Farm Shop" },
      menu: { issues: "Tickets", repos: "Repos" },
      native: { close: "Close", loading: "Loading…" },
      chat: {
        channels: "Channels",
        enlarge: "Enlarge the chat window",
        fold: "Fold the chat",
        greeting:
          'This is the farm chat, where you, the assistant and the helpers talk. Tell me something to do, such as "have the tester run the tests".\n\nOnce helpers arrive, write a name like @w1 to call one directly; each ticket has its own thread under it.',
        send: "Send",
      },
      hud: {
        workbench: "Workbench",
        dawn: "Dawn",
        noon: "Noon",
        dusk: "Dusk",
        night: "Night",
        liftRoof: "Lift roof",
        closeRoof: "Close roof",
        resetCamera: "Reset",
        village: "Village",
        town: "Town",
        overview: "Overview",
        phone: "Phone",
        enter: "Enter",
        backToYard: "Back to yard",
        shop: "Shop",
        coins: "{n} coins",
        daily: "Today {done}/{total}",
      },
      shop: {
        coins: "{n} coins available",
        todayTasks: "Today's lightweight tasks",
        settledToday: "Auto-settled {n} coins today directly into your ledger.",
        decorations: "Yard decorations",
        decorationsNote: "Purely decorative yard pieces — no extra slots or speed boosts.",
        templates: "Ticket templates",
        templatesNote: "Unlocked templates appear right inside Sow → Common jobs.",
        price: "{n} coins",
        buy: "Buy",
        owned: "Owned",
        useNow: "Sow with this",
        retry: "Reload shop",
      },
      daily: { settled: "Auto-settled +{n}", progress: "{progress}/{target} · +{reward} coins" },
      sow: {
        homeless: "This farm belongs to no repo",
        toMap: "To plant, enter a repo's farm first: open Repos and pick a repository.",
        noRepos: "No repos in the workbench yet: make one on the Repos page first.",
        makeRepo: "Make a repo",
        plantIn: "Planting in {repo}",
        retry: "Fetch the seed bags again",
        recent: "Recent",
        kinds: "Common jobs",
        own: "Write your own",
        jobHint: "What to do, and what counts as done",
        who: "Who plants it",
        orchestratorPicks: "Assistant picks",
        how: "Start: the assistant hands this to a helper, who starts in {repo} at once. Draft: a helper reads the code and writes it up as a ticket for you to look over before starting.",
        draft: "Draft",
        start: "Start",
      },
      water: {
        drops: { "0": "Keep the change small", "1": "Leave the tests alone for now", "2": "Tell me when done", "3": "Add a test while at it" },
        working: "It is working: it hears this before its next step.",
        idle: "It is not working: this has it work another round.",
        thread: "This is kept in its ticket thread, with its replies.",
        hint: "A word to pass on…",
        water: "Water",
        moved: "The ticket's status changed: go back to the plot and see what it asks of you.",
      },
      harvest: {
        repo: "Repo {repo}",
        counts: "{commits} commits · {files} files",
        letGo: "Let it go",
        take: "Harvest, merge into {base}",
        resolve: "Have it resolve the conflict",
      },
      helper: {
        idle: "Currently idle and suited for {role} tasks. Sow a new ticket for it or open its profile.",
        orchestratorIdle: "The lead assistant breaks down requests, dispatches helpers and tracks reviews. Open chat to assign work.",
        workingOn: "Working on ticket",
        reviewReady: "Ready for your review and harvest",
        askingYou: "Waiting for your answer",
        openIssue: "Open ticket",
        goReview: "Review ticket",
        sowWith: "Sow a ticket",
        openChat: "Talk in chat",
        openAgents: "View teammate",
      },
      plotOf: "{name}'s plot",
    },
    "web.farm.phone": {
      ringing: "Incoming…",
      decline: "Decline",
      answer: "Answer",
      callOrchestrator: "Call the assistant",
      missed: "Missed {n}",
      log: "Log",
      noCalls: "No calls yet.",
      answered: "answered",
      declined: "declined",
      noMissed: "No missed calls. All is well in the field.",
      phase: {
        live: "On the call: go ahead, the assistant is listening",
        idle: "Just say it. When a ticket comes back or gets stuck, the assistant calls you too.",
      },
      manager: "Assistant",
      hangUp: "Hang up",
      app: { missed: "Missed", channels: "Channels", games: "Games" },
      game: { blocks: "Blocks", sokoban: "Sokoban", dino: "Dino", bugs: "Bug snake", merge: "Farm 2048" },
      brand: "FarmTel",
      openChat: "Open the farm chat",
      key: { up: "Up", left: "Left", right: "Right", down: "Down" },
      pressA: "Press A to {what}",
      again: "play again",
      start: "start",
      resume: "resume",
      paused: "Paused",
      sokoban: {
        levels: { "0": "First crate of seeds", "1": "Round the back", "2": "Two crates of harvest", "3": "Warehouse corner", "4": "Harvest home" },
        title: "Sokoban {level}/{of}",
        moves: "{moves} moves · {pushes} pushes",
        board: "Warehouse board, {placed}/{of} crates in place",
        allIn: "The whole harvest is in!",
        done: "This store is tidied!",
        goal: "Push the crates onto ◆",
        undo: "B undo",
        again: "Play again",
        next: "Next level",
        restart: "Restart",
        help: "Arrows walk · crates can only be pushed",
      },
      dino: {
        road: "The dino's road",
        crashed: "Crashed",
        help: "A or ↑ jumps, ↓ or B ducks",
        help2: "The further it runs the faster it goes; birds come later",
      },
      merge: {
        start: "Press A to start",
        restartAsk: "Replant this plot?",
        restartKeys: "A restart · B keep planting",
        harvest: "Bumper harvest!",
        goOn: "Press A to keep planting",
        full: "The plot is full · {score} points",
        overKeys: "A again · B take back a move",
        reached: "Grew {stage}",
        field: "In the field: {n} plants, best {top}",
        stages: "Harvest catalog",
        help: "Arrows or a swipe: two of a kind grow into the next",
        help2: "B take back · A restart",
        stage: {
          "0": "Seed",
          "1": "Sprout",
          "2": "Leaf",
          "3": "Flower",
          "4": "Wheat",
          "5": "Carrot",
          "6": "Sheaf",
          "7": "Basket",
          "8": "Cart",
          "9": "Granary",
          "10": "Harvest",
        },
        past: "Harvest {n}",
      },
      bugs: {
        ended: { wall: "Hit the ridge", self: "Bit itself", full: "The field is full" },
        tally: "Seeds {seeds} · bugs {bugs}",
        field: "The bug snake's field",
        help: "Arrows turn, B pauses",
        help2: "Seeds add a segment; eat a bug before it flies off for more points",
      },
      blocks: {
        well: "The blocks' well",
        noRoom: "No room left",
        score: "Score",
        lines: "Lines",
        level: "Level",
        best: "Best",
        help: "←→ move ↑ turn",
        help2: "↓ drop A to the bottom",
        help3: "B pause",
        next: "Next",
      },
      chatTab: "CHAT",
    },
    "web.inbox": {
      tray: {
        working: "{n, plural, one {# helper working} other {# helpers working}}",
        idle: "Open, nothing being worked on",
        off: "Not open yet",
        unread: "{n} unread in the channels",
      },
    },
    "web.issue": {
      family: {
        children: "Child issues",
        parent: "Parent issue",
        noParent: "No parent",
        subProgress: "{done} / {total} done",
        compactProgress: "{done}/{total}",
        dagTitle: "Dependency DAG",
        filterAll: "All",
        groupByStatus: "By status",
        groupByOwner: "By assignee",
        groupByBlocker: "By blocker",
        addChildPlaceholder: "Quick-add child issue and press Enter…",
        addChildAction: "Add sub-issue",
        openInFull: "Expand DAG",
      },
      owner: {
        label: "Assignee",
        pick: "Set assignee",
        search: "Search people or teammates…",
        self: "Me (Self)",
        mine: "Mine",
        anyone: "Anyone",
        selfNamed: "{name} (Me)",
        unassigned: "Unassigned",
        peopleGroup: "People",
        expertsGroup: "Teammates",
      },
      groupBy: {
        label: "Group by",
        none: "No grouping",
        repo: "Repo",
        owner: "Assignee",
        agent: "Helper",
        priority: "Priority",
        parent: "Parent",
        noParent: "No parent",
      },
      hierarchy: { label: "Hierarchy", all: "All issues", top_level: "Top-level", parents_only: "Parents only" },
      tags: {
        label: "Tags",
        placeholder: "Search or create a tag…",
        add: "Add tag",
        remove: "Remove tag {tag}",
        create: "Create tag “{tag}”",
        empty: "No tags",
        byTag: "By tag",
        allTags: "All tags",
      },
      dates: { startAt: "Start date", dueAt: "Due date", notSet: "Not set", clearDate: "Clear date" },
      scope: { label: "Scope" },
      reading: "Reading…",
      never: "Never mind",
      changedTo: "{field} changed to {value}",
      later: "Leave it for now",
      orchestrator: "Assistant",
      noHelper: "No helper yet",
      board: {
        earlier: "{n} earlier",
        recent: "Recent only",
        empty: {
          backlog: "Write ideas down here first; drag to Todo when ready to dispatch, or up and down to order.",
          todo: "Ready to start: pick a repo and helper to dispatch, or drag to In Progress.",
          in_progress: "Nothing in progress.",
          in_review: "Completed rounds or tracked reviews wait here; inspect and accept to Done.",
          done: "Completed tickets; drag back to any column anytime.",
          canceled: "Canceled tickets; drag back to restore.",
        },
        emptyGuide: {
          backlogTitle: "Backlog is empty",
          backlogBody: "Capture ideas here and refine descriptions and criteria before dispatching.",
          todoTitle: "No to-dos yet",
          todoBody: "Jot down a ticket, pick a repo and helper, and dispatch it.",
          in_progressTitle: "Nothing in progress",
          in_progressBody: "Drag a ticket here to track work or dispatch a worktree session.",
          in_reviewTitle: "Nothing in review",
          in_reviewBody: "Completed work appears here so you can inspect changes, check criteria, and accept.",
          doneTitle: "No done tickets yet",
          doneBody: "Completed tickets stay here; drag one back anytime.",
          canceledTitle: "No canceled tickets",
          canceledBody: "Canceled tickets stay here; drag one back to restore.",
          filtered: "No matching tickets in this column.",
        },
        whichLane: "Which column",
        moveFailed: "Not moved",
        retryMove: "Move it again",
        putBack: "Put it back",
      },
      display: {
        boardNote: "The board always has a column per status, and dragging changes the status; grouping is for the list.",
        orderNote: "Unless the order is Default, to-dos cannot be dragged up and down.",
        defaultNote: "Default is the order you gave the to-dos.",
        show: "Display",
        listGroup: "List group",
        order: "Order",
        density: "Density",
        densities: { comfortable: "Comfortable", compact: "Compact" },
        fields: "Properties",
        field: {
          number: "ID",
          priority: "Priority",
          repo: "Repo",
          owner: "Assignee",
          agent: "Helper",
          tags: "Tags",
          dates: "Dates",
          progress: "Progress",
          preview: "Preview",
        },
        keys: "Keyboard",
        keyNew: "New issue",
        keyMove: "Move between cards",
        keyPeek: "Peek",
        keyOpen: "Open",
        keyAll: "All shortcuts",
        reset: "Reset",
      },
      list: {
        noRepo: "No repo",
        all: "All tickets",
        unfold: "Unfold {group}",
        fold: "Fold {group}",
        writeIn: 'Write one in "{group}"',
        empty: "No tickets yet. Press C or click New issue to create one.",
        emptyTitle: "No tickets yet",
        emptyFiltered: "No tickets match the current filter.",
        emptyFilteredTitle: "No matching tickets",
      },
      page: {
        pickFirst: "Almost: pick which helper and which repo, then press Start.",
        notDrafted: "Not drafted: {why}",
        historyUnread: "The tickets' records could not be read: ",
        notFound: "No such ticket",
        notFoundLine: "There is no ticket {id}: it may have been deleted, or the link is wrong.",
        find: "Find tickets",
        findLabel: "Find a ticket",
        filter: "Filter",
        byRepo: "By repo",
        allRepos: "All repos",
        byHelper: "By helper",
        allHelpers: "All helpers",
        byStatus: "By status",
        allStatuses: "All statuses",
        todoAndInProgress: "To do & In progress",
        shown: "{shown} / {of}",
        clear: "Clear the filter",
        view: "View",
        missing: "The run's record is missing: {what}. Its acts are not available.",
        backToBoard: "Issues",
        refresh: "Refresh issues",
        refreshing: "Syncing…",
      },
      marks: { priority: "Priority: {word}" },
      sheet: { less: "Less", more: "More" },
      acts: {
        reopened: "Ticket reopened",
        goesOn: "{helper} carries on.",
        rejectWith: "Send back, fix what is above",
        carry: "Pass it on",
        moving: "Changing the status…",
        sending: "Sending…",
        sayAgain: "Say it again",
        takeBack: "Back into the box",
        notSaid: "Not said",
      },
      close: {
        title: 'Close "{issue}"',
        working: "{who} is still working on this ticket. Canceling stops it and discards the ticket.",
        completable: "Review the changes or attach a delivery receipt to mark this ticket done, or cancel it.",
        notCompletable: "This ticket cannot be completed now. Canceling stops {who} and marks the ticket canceled.",
        review: "Review and complete",
        stopAndCancel: "Stop and cancel",
        cancel: "Cancel the ticket",
        completeWithoutDiff: "Complete with receipt",
      },
      changes: {
        checkOutput: "Check output",
        reviewVersion: "Review base and tree",
        sinceReview: "Changes since last review",
        projectCheck: "Project check",
        check: { passed: "Passed", failed: "Failed", not_configured: "No check configured" },
        mergedCommit: "Merged commit",
        reading: "Looking at what it changed…",
        unreadable: "The changes cannot be read: ",
        none: "This one has no changes. Completing just lets it go.",
        conflict: "Merging into {base} would conflict, so it cannot be completed yet",
        resolveHow: "Have it merge {base} into its own branch, resolve the conflicts, run the tests and commit; then complete it.",
        behind: "While it worked, {base} got {n} more commits; completing joins them (with one merge commit).",
        uncommitted: "{n} files are not committed yet; completing commits them first:",
        resolve: "Have it resolve the conflict",
        moved: "The ticket's status changed: go back to the ticket and see what it asks of you.",
        counts: "{commits} commits · {files} files",
        commits: "Commits {n}",
        files: "Changed files {n}",
        conflictMark: "Conflict",
        binary: "binary",
      },
      reopen: {
        title: "Reopen this ticket",
        line: 'A new helper of the same profile carries "{issue}" on; it will know what the ticket was for and how it was closed last time.',
        what: "What to do this time (empty to finish what was left)",
        whatLabel: "What to do this time",
        reopen: "Reopen",
      },
      detail: {
        now: "Progress",
        yours: "Action required",
        rejectWhere: "What did not pass, one per line",
        rejectLabel: "What did not pass",
        sayIt: "Custom reply…",
        answer: "Answer",
        tell: "Message {who}",
        tellSection: "Note",
        tellWorking: "Delivered to the helper while running",
        tellIdle: "Sends a follow-up round",
        progress: "Acceptance criteria",
        noCriteria:
          "{answer, select, true {No criteria configured yet; evaluate by the final answer.} other {No criteria configured yet; evaluate by the delivered changes.}}",
        rejected: "Sent back last time",
        made: "Deliverables",
        nothingToSee: "No changes to show.",
        noAnswer: "No answer yet.",
        noChanges: "No changes yet.",
        changedFiles: "Changed files",
        fileCount: "{n}",
        changesUnread: "The changes cannot be read.",
        full: "Description",
        openTrajectory: "Full trajectory",
        runs: "Runs",
        time: "Timestamps",
        opened: "Created",
        started: "Started",
        waiting: "Waiting for you",
        since: "since {clock}",
        reviewed: "Reviewed",
        closedAt: "Closed",
        who: "Assignee",
        helper: "Helper",
        model: "Model",
        deliver: "Delivery",
        crew: "Collaborators",
        profile: "Profile",
        cwd: "Working folder",
        copyPath: "Copy path",
        took: "Duration",
        resolved: "Resolved review notes",
        answerTo: "Answer: {question}",
        noRuns: "No runs yet.",
        runCount: "{n, plural, one {# round} other {# rounds}}",
        orchestratorStuck: "The assistant did not finish answering this round: check its channel",
        job: "Description",
        from: "Source",
        fromCron: "Scheduled task: dispatched to the assistant when due",
        answered: "In its channel",
        evidence: "Evidence",
        unsure: "Uncertain items",
        next: "Suggested next",
        conflict: "Merging into {base} would conflict: {files}",
        deleteIssue: "Delete issue",
        discardIssue: "Discard issue",
        discardQuestion: "Discard #{n}?",
        properties: "Properties",
        status: "Status",
        priority: "Priority",
        repo: "Repo",
        noRepo: "No repo",
        rename: "Rename",
        trail: "Hierarchy",
      },
      task: { repo: "Repo", written: "Created" },
      todo: {
        queued: "Queued: concurrency limit reached; starts automatically when free.",
        refining: "{who} is drafting",
        refiningLine: "Reading the codebase to populate the fields below.",
        questions: "{n, plural, one {Draft ready with # question} other {Draft ready with # questions}}",
        questionsLine: "Reply below to refine another pass.",
        titleHint: "e.g. Add Remember me to sign-in page",
        title: "Title",
        descriptionHint: "Description: motivation, scope, non-goals, and target files",
        description: "Description",
        talk: "Talk it through with the helper",
        answerTo: "Answer: {question}",
        answerHint: "Answer its questions",
        againHint: "What to change when it drafts again (optional)",
        whatHint: "What should be done, in a line",
        whatLabel: "What should be done",
        redraft: "Draft again",
        draft: "Draft",
        status: "Status",
        pickForMe: "Picked for you when drafting",
        whichRepo: "Which repo",
        firstRepo: "No repo yet: make one",
        newRepoLink: "New repo",
        mountLocalLink: "Mount local repo",
        repoActions: "New or mount repo",
        priority: "Priority",
        inQueue: "Queued {ago}: it starts by itself in the board's order when a spot frees up.",
        unqueue: "Unqueue",
        pickHelper: "Pick a helper first",
        save: "Save",
        newRepo: "New repo",
        repoHint: "The repo's name, which is also its folder under the projects root",
        repoName: "Repo name",
        create: "Create",
        edit: "Edit",
        doneEditing: "Done",
        addDescription: "Add description…",
        polish: "Refine with helper",
        markReady: "Mark as Todo",
        removeQuestion: "Delete #{n}?",
        removeChildren: "{n} sub-issues lose their parent",
        removeAttachments: "{n} attachments are deleted with it",
        removeBody: "Its body note is deleted with it",
        readOnly: { done: "Done issues are read-only", canceled: "Canceled issues are read-only" },
        reopen: "Reopen",
        reopenTo: "Reopen in {status}",
        reopenWhere: "Where to reopen",
      },
      peek: { expand: "Open full screen", close: "Close preview", compareBadge: "Compare" },
      boardLabels: {
        view: { board: "Board", list: "List", timeline: "Timeline", calendar: "Calendar" },
        grouping: { status: "Status", repo: "Repo", agent: "Helper", none: "No grouping" },
        ordering: { manual: "Default", priority: "Priority", updated: "Last updated", created: "Created" },
        newIssue: "New ticket",
      },
      trigger: {
        issue: "sent out",
        comment: "a word passed on",
        commentNumbered: "a word passed on (#{id})",
        cron: "scheduled task",
        missed: "scheduled task (made up)",
        refine: "drafting",
        runtime: "the environment itself",
      },
      run: { working: "working", heard: "{n, plural, one {heard # word on the way} other {heard # words on the way}}" },
      github: {
        group: "GitHub",
        kinds: { pull_request: "Pull request", issue: "Issue" },
        states: { draft: "Draft", open: "Open", merged: "Merged", completed: "Completed", closed: "Closed" },
        ref: "{repo} #{n}",
        branches: "{head} → {base}",
        checksLabel: "CI: {passed} passed, {failed} failed, {pending} pending",
        open: "Open {ref} on GitHub",
      },
      receipt: {
        title: "Delivery receipt",
        hint: "Record proof of delivery (PR, commit, note, or answer).",
        kind: "Receipt type",
        kinds: { none: "None", pull_request: "Pull Request", commit: "Commit", note: "Note", answer: "Answer" },
        url: "PR URL",
        urlPlaceholder: "https://github.com/org/repo/pull/123",
        number: "PR number (optional)",
        numberPlaceholder: "123",
        sha: "Commit SHA",
        shaPlaceholder: "a1b2c3d4…",
        branch: "Branch (optional)",
        branchPlaceholder: "feat/my-branch",
        noteId: "Note ID",
        noteIdPlaceholder: "note-id",
        noteTitle: "Note title (optional)",
        noteTitlePlaceholder: "Design spec",
        summary: "Summary",
        summaryOptional: "Summary (optional)",
        summaryPlaceholder: "Key outcome or verification notes…",
        openNote: "Open note",
        openPr: "Open PR",
        missing: { url: "Enter a pull request URL.", sha: "Enter a commit SHA.", noteId: "Enter a note ID.", summary: "Enter an answer summary." },
      },
      card: {
        orchestrator: "Assistant",
        refining: "{name} is drafting",
        queued: "Queued",
        cron: "Scheduled task",
        noHelper: "No helper yet",
        assignHelper: "Assign helper",
        pickFirst: "No helper or repo picked: pick them before starting",
        waiting: "waiting for a free spot, queued {ago}",
        written: "written {ago}",
        lost: "Lost",
        quiet: "quiet for {took}",
        nth: "attempt {n}",
        open: "open for {took}",
        used: "took {took}",
        run: "round {n}",
        runs: "{n, plural, one {# round} other {# rounds}}",
        orchestratorWorking: "the assistant is on it",
        missingFlag: "Record missing",
        missing: "The run's record is missing: {what}",
        liveChat: "{name} · Working in chat",
        liveTerminal: "{name} · Working in terminal",
      },
      issue: {
        asking: "{n, plural, one {{who} has a question for you} other {{who} has # questions for you}}",
        askingLine: "Pick an option to answer, or say it yourself.",
        reviewed: "Accepted: it can be completed",
        handedBack: "{who} handed it back for you to review",
        conflict: "merging into {base} would conflict",
        main: "main",
        failed: "This round failed",
        interrupted: "This round stopped halfway",
        quiet: "{who} has been quiet a long while",
        quietLine: "It may be running a long command, or it may be stuck: look at its steps, and stop it if it is wrong.",
        stuck: "Stuck",
        canceled: "Canceled",
        reopenLine: "To have it carry on, reopen it: write a line on what to do this time.",
        editing: "{who} is changing the code",
        history: "{n} times: {line}",
        historyItem: "{name} ({id})",
        since: "for {span}",
        ran: "round {n}",
        used: "{span} in all",
        change: { A: { mark: "A", label: "Added" }, M: { mark: "M", label: "Modified" }, D: { mark: "D", label: "Deleted" } },
        and: ", ",
        doing: "{action}",
        doingLabel: "{action}: {label}",
        who: "{name}",
        whoRuntime: "{name} ({runtime})",
        changes: "{branch} → {base} · {commits} commits · +{added} -{removed}",
        changesUncommitted: "{branch} → {base} · {commits} commits · +{added} -{removed} · {uncommitted} uncommitted",
        justNow: "just now",
        reviewAfterFailedCheck: "Review the fix, then complete the issue to rerun the check",
      },
      new: {
        title: "New issue",
        card: "New issue",
        words: "What to do",
        placeholder: "What needs doing? A sentence is enough; it is drafted from your words",
        discardAgain: "Draft kept. Press Esc again to discard",
        editsKept: "The previous version was submitted. Your edits are still in the draft.",
        machine: "Execution machine",
        machineAuto: "Auto machine",
        missingRepo: "No repo added yet. Add a repo before dispatching this ticket.",
        goRepos: "Add repo",
        missingRuntime: "No ready environment configured yet. Set up an environment to draft and run tickets.",
        goRuntimes: "Configure environments",
      },
      conversation: {
        placeholder: "Write a comment, note, or feedback…",
        closedPlaceholder: "This issue is closed. Reopen it to comment",
        closedHint: "Move it back to In progress to keep talking",
        sendHint: "↵ send · ⇧↵ new line",
        postComment: "Comment",
      },
      activity: {
        today: "Today",
        yesterday: "Yesterday",
        date: "{m}/{d}",
        dateYear: "{y}/{m}/{d}",
        filterAll: "All",
        filterComments: "Comments",
        folded: "{n} status and system events · Show",
        title: "Activity",
        empty: "Discussion, property changes, and milestones appear here",
        emptyComments: "No comments yet. Post the first comment below",
      },
      attachments: {
        title: "Attachments",
        attachFile: "Attach file",
        count: "{n, plural, one {# attachment} other {# attachments}}",
        uploadFailed: "Upload failed: {why}",
        uploading: "Uploading {name}…",
        remove: "Remove attachment {name}",
      },
      error: { missingApiKey: "No model API key is configured. Set it up in Settings and try again.", goSettings: "Settings" },
      timeline: {
        today: "Today",
        unscheduled: "Unscheduled",
        scheduled: "Scheduled",
        scheduleFilter: "Schedule filter",
        expandChildren: "Expand sub-tickets",
        collapseChildren: "Collapse sub-tickets",
        scheduledCount: "{n} scheduled",
        rolledUp: "Rolled up from sub-tickets",
        overdue: "Overdue",
        scheduleToday: "Schedule today",
        emptyScheduled: "No scheduled tickets yet",
        emptyScheduledHint: "Schedule an unscheduled ticket below, or set start and due dates in ticket properties.",
        issuesColumn: "Tickets",
        unscheduledTitle: "Unscheduled tickets",
        scale: { label: "Time scale", week: "Week", month: "Month", quarter: "Quarter" },
        weekday: { mon: "Mon", tue: "Tue", wed: "Wed", thu: "Thu", fri: "Fri", sat: "Sat", sun: "Sun" },
      },
      calendar: {
        monthTitle: "{year} / {month}",
        prevMonth: "Previous month",
        nextMonth: "Next month",
        newOnDate: "New ticket on {date}",
        moreItems: "{n} more",
        collapseDay: "Less",
      },
      deps: { blockedBy: "Blocked by", pick: "Add blockers…", none: "No blockers", clear: "Clear blockers", blockedByChip: "Blocked by #{n}" },
      relations: {
        title: "Relations",
        pick: "Add…",
        none: "No relations",
        clear: "Clear relations",
        related: "Related",
        duplicate: "Duplicate",
        relatedChip: "Related #{n}",
        duplicateChip: "Duplicate #{n}",
        extraProjects: "Additional projects",
        channels: "Linked channels",
      },
      digest: {
        title: "Morning Digest",
        subtitle: "Overnight progress, deterministic repo health, and backlog triage awaiting your click.",
        refresh: "Refresh",
        healthLastCommit: "Last commit {ago}",
        healthProgress: "{working} in progress · {review} in review",
        progressTitle: "1. Progress & Attention",
        healthTitle: "2. Repo Health",
        triageTitle: "3. Backlog Triage (Confirm to Apply)",
        triageConfirm: "Confirm & Apply",
        triageApply: "Apply",
        triageConfirmAll: "Apply all",
        triageDismiss: "Dismiss",
        triageEmpty: "No backlog triage suggestions right now.",
        quiet: "No overnight progress or attention items in the selected window.",
        runsLine: "{total} runs ({completed} completed, {failed} failed, {interrupted} interrupted)",
        emptyHealth: "No mounted repositories yet.",
        pendingCount: "{n} pending",
      },
      acceptance: {
        title: "Acceptance",
        passed: "{passed}/{total} passed",
        failed: "{n} failed",
        pending: "{n} pending",
        setBefore: "Use as before",
        pickRow: "Which acceptance row this is the before of",
        beforeSet: "Attached as the before of {row}",
      },
    },
    "web.library": {
      upload: "Upload",
      make: "Generate",
      makeTitle: "Generate",
      empty: "Nothing here yet",
      nothingShown: "Nothing matches these filters.",
      drop: "Let go to put it in the library",
      kind: { all: "All", image: "Images", audio: "Audio", video: "Video", other: "Other" },
      sortLabel: "Sort",
      sort: { recent: "Recent", name: "Name", size: "Size" },
      tileSize: "Thumbnail size",
      job: {
        image: "image",
        speech: "speech",
        speakers: "dialogue",
        voiceDesign: "voice design",
        clone: "voice clone",
        transcription: "transcription",
        understanding: "understanding",
      },
      from: {
        generated: "Generated · {job}",
        uploadedHere: "You uploaded it here",
        uploadedIn: "You sent it in {channel}",
        fetchedUrl: "{agent} brought it back from {url}",
        fetchedPath: "{agent} brought it back from {path} in its working directory",
      },
      inspector: {
        kind: "Kind",
        pixels: "Size",
        bytes: "File size",
        length: "Length",
        from: "From",
        added: "Added",
        openChannel: "See it in {channel}",
        versionBadge: "v{version}",
        selected: "{n} selected",
        clear: "Clear selection",
        more: "More",
      },
      sendTo: "Send to a channel",
      sentTo: "Sent to {channel}",
      remove: "Remove from library",
      removeAsk: "Remove “{name}” from the library? Messages that have it still open it.",
      removeSome: "Remove these {n} from the library? Messages that have them still open them.",
      understand: "Understand",
      understandTitle: "Understand “{name}”",
      understood: "What it shows",
      makeTabs: { image: "Image", speech: "Speech", audio: "Audio workbench" },
      content: {
        title: "Notes",
        new: "New",
        newFromTemplate: "From Template Center…",
        emptyTitle: "Start with a note or media item",
        emptyHint: "Write specs in Block Docs, track tables in Base, map flows on Canvas, or install interactive prototypes as desktop apps.",
        noteTypeHint: {
          doc: "Structured blocks, tables, math, and slide breaks",
          base: "Multi-view tables, filters, and Agent columns",
          canvas: "Infinite board with cards, stickies, and arrows",
          media: "Audio/video, storyboards, motion, and pins",
        },
        searchAll: "Search all notes…",
        sidebarToggle: "Toggle notes sidebar",
        recent: "All recent",
        pinned: "Pinned",
        pinnedEmpty: "Nothing pinned yet. Hover any note or media item and click the pin icon to keep it handy here.",
        installedApps: "Installed Apps",
        installedAppsEmpty:
          "No standalone apps installed yet. Click “Install as App” on any note card or toolbar to install it as an independent macOS app and manage it here.",
        pin: "Pin",
        unpin: "Unpin",
        pinnedToast: "Pinned",
        unpinnedToast: "Unpinned",
        artifacts: "Notes",
        media: "Media",
        exportArtifact: "Export",
        turnIntoIssue: "Turn into ticket",
        issueCreated: "Ticket created",
        artifactType: { all: "All notes" },
        inspector: {
          openExternal: "Open externally",
          saveAs: "Save as",
          copyPath: "Copy path",
          copiedPath: "Path copied",
          reveal: "Reveal in Finder",
          stopAudio: "Stop audio",
        },
        templates: {
          title: "Template Center",
          search: "Search templates…",
          searchCount: "{n} matching templates",
          empty: "No matching templates",
          cat: {
            recommended: "Recommended",
            apps: "Mini Apps",
            engineering: "Engineering",
            note: "Outline notes",
            whiteboard: "Whiteboards",
            deliverable: "Deliverables",
            ai: "AI media",
          },
          items: {
            noteBlank: { name: "Blank block doc", desc: "Start clean and press / for headings, tables, checklists, and links" },
            noteTech: { name: "Tech spec outline", desc: "Context, goals, architecture, and implementation checklist" },
            noteMeeting: { name: "Meeting notes", desc: "Key discussion points, decisions, and follow-up todos" },
            noteDaily: { name: "Daily log", desc: "Today's focus, blockers, and handoff summary" },
            notePrReview: { name: "Code Review Checklist", desc: "Correctness, edge cases, concurrency safety, and regression checks" },
            noteDebug: { name: "Debugging Log", desc: "Reproduction path, hypotheses, telemetry clues, and root cause" },
            noteRelease: { name: "Release Checklist", desc: "Preflight gates, canary rollout, monitoring, and rollback plan" },
            noteOncall: { name: "On-Call Handoff", desc: "Active alerts, pending follow-ups, deploy windows, and contacts" },
            noteOnboarding: { name: "Codebase Onboarding", desc: "Directory layout, entry points, local dev setup, and gotchas" },
            noteSprintRetro: { name: "Sprint Retrospective", desc: "Shipped highlights, friction bottlenecks, tech debt, and action items" },
            wbBlank: { name: "Blank whiteboard", desc: "Infinite canvas with dot grid and native connectors" },
            wbArch: { name: "System architecture", desc: "Layered service nodes with directional data-flow arrows" },
            wbTimeline: { name: "Launch timeline", desc: "Milestone cards and delivery stages" },
            wbJourney: { name: "User journey", desc: "Touchpoints, friction points, and improvement opportunities" },
            wbWorkshop: { name: "Kickoff workshop", desc: "Goal framing, brainstorming stickies, and convergence" },
            wbEventStorming: { name: "Event Storming (DDD)", desc: "Domain commands, aggregates, domain events, and read projections" },
            wbC4: { name: "C4 Container Canvas", desc: "Edge gateway, core service, async queue, and storage topology" },
            wbIncidentMap: { name: "Incident Root-Cause Map", desc: "Symptoms, candidate hypotheses, verification, and mitigation" },
            wbTradeoff: { name: "Tech Trade-off Board", desc: "Options comparison, weighted constraints, risks, and final call" },
            artDocs: { name: "Collaborative doc", desc: "Long-form specs, review reports, and technical guides" },
            docRfc: { name: "Engineering RFC", desc: "Context, alternatives comparison, contracts, and rollout plan" },
            docAdr: { name: "Architecture Decision Record (ADR)", desc: "Decision context, evaluated trade-offs, outcome, and impact" },
            docPostmortem: { name: "Incident Postmortem", desc: "Impact, timeline, five-whys root cause, and prevention actions" },
            docApiSpec: { name: "API & Contract Spec", desc: "Endpoints, auth, request/response schemas, and error codes" },
            docRunbook: { name: "Service Runbook", desc: "Alert thresholds, triage commands, kill switches, and rollback" },
            docSecurity: { name: "Security & Threat Model", desc: "Trust boundaries, STRIDE threat matrix, mitigations, and audit" },
            docMigration: { name: "Data & Schema Migration Plan", desc: "Dual-write compatibility, batch backfill, verification, and rollback" },
            docPerf: { name: "Performance & Benchmark Report", desc: "Baseline load profile, bottlenecks, before/after comparison, capacity" },
            artSlides: { name: "Slide deck", desc: "Widescreen multi-slide deck with speaker notes" },
            slidesArchReview: { name: "Architecture Review Deck", desc: "Goals, core topology, key trade-offs, and risk mitigation" },
            slidesReleaseDemo: { name: "Tech Talk & Release Demo", desc: "Highlights, implementation deep dive, benchmarks, and roadmap" },
            artDashboard: { name: "Data dashboard", desc: "KPI cards, trend charts, and verified tables" },
            dashSlo: { name: "Service SLO & Reliability", desc: "Availability, P99 latency, error budget burn, and alert breakdown" },
            dashDora: { name: "Engineering DORA Metrics", desc: "Deploy frequency, lead time, change failure rate, and MTTR" },
            artDesign: { name: "Design canvas", desc: "Multi-artboard UI explorations with live prop controls" },
            artDesignSystem: { name: "Design system", desc: "Color tokens, typography scale, and contrast checks" },
            artMotion: { name: "Motion clip", desc: "Interactive animated canvas with video export" },
            artHtml: { name: "Web page", desc: "Standalone interactive HTML page with version history" },
            protoApiPlayground: { name: "API & JSON Payload Sandbox", desc: "Offline JSON format/validate, request builder, and cURL generator" },
            protoComponentLab: { name: "Interactive UI State Sandbox", desc: "State matrix (default/loading/empty/error), theme, and width switcher" },
            protoFocusStudio: {
              name: "Focus Studio & Ambient Timer",
              desc: "Animated SVG ring timer, WebAudio rain & brown-noise mixer, and task queue built for standalone desktop use",
            },
            protoSynthPad: {
              name: "Pocket Synth & 16-Step Drum Machine",
              desc: "Offline WebAudio drum step sequencer, live Canvas oscilloscope, and playable synth keys",
            },
            protoParticleLab: {
              name: "Generative Flow Field Studio",
              desc: "60fps Canvas curl-noise particle simulation with pointer gravity and live palette controls",
            },
            protoTokenCalculator: {
              name: "AI Token & Cost Simulator",
              desc: "Interactive DAU, prompt cache, and model tier monthly cost breakdown with Markdown export",
            },
            protoCssGlassStudio: {
              name: "Mesh & Frosted Glass Studio",
              desc: "Animated mesh orbs with real-time blur, fill alpha, radius sliders, and 1-click CSS copy",
            },
            protoDeskKanban: { name: "Mini Desk Kanban Board", desc: "Lightweight 3-column desktop task board with priority pills and completion meter" },
            designWorkspaceUi: { name: "Multi-Viewport Workspace UI", desc: "Desktop & mobile artboards with live interactive props and token-bound UI tree" },
            dsPapertrails: {
              name: "Papertrails Design System",
              desc: "Light/dark color tokens, type hierarchy, spacing/radius scales, and live component specs",
            },
            motionLaunchReel: { name: "Product Launch Motion Reel", desc: "3-chapter deterministic motion sequence ready for live playback scrubbing" },
            storyboardProductFilm: {
              name: "Product Film Storyboard",
              desc: "Multi-shot visual script with framing, camera moves, dialogue, and animatic preview",
            },
            artSheet: { name: "Workbook sheet", desc: "Multi-sheet structured tables and CSV export" },
            sheetBenchmark: { name: "Benchmark Matrix", desc: "QPS, P50/P95/P99 latency, memory footprint, and comparison verdict" },
            sheetTechMatrix: { name: "Tech Evaluation Matrix", desc: "Weighted criteria scoring, effort, and operational complexity" },
            sheetTestMatrix: { name: "QA & Regression Matrix", desc: "Core test cases, layer coverage, expected behavior, and status" },
            sheetApiInventory: { name: "API & Dependency Inventory", desc: "Endpoint registry, auth mode, rate limits, and owning module" },
            sheetUiReview: {
              name: "UI & Product Review Checklist",
              desc: "Severity, status, module, linked issue & Agent triage for annotated UI walkthroughs",
            },
            artDiagram: { name: "Architecture diagram", desc: "Nodes, edges, and architecture flows" },
            diagMicroservices: { name: "Microservices Topology", desc: "Edge gateway, domain services, event bus, and storage links" },
            diagSequence: { name: "Request Sequence Flow", desc: "Client, auth guard, core service, outbox, and live stream flow" },
            diagErd: { name: "Database ER Model", desc: "Core entity tables, foreign-key relations, and ownership links" },
            diagCicd: { name: "CI/CD Release Pipeline", desc: "Lint & format, unit/contract checks, bundle build, and canary" },
            diagStateMachine: { name: "State Machine Flow", desc: "Lifecycle states, valid transitions, and terminal convergence" },
            artStoryboard: { name: "Storyboard shots", desc: "Shot list, framing, palette, and dialogue" },
            aiImage: { name: "AI image", desc: "Generate concept art, icons, or illustrations from text" },
            aiSpeech: { name: "AI speech", desc: "Synthesize natural voiceover audio from text" },
            aiAudio: { name: "Audio studio", desc: "Multi-speaker dialogue, voice design, cloning, and transcription" },
          },
          seed: {
            noteTech:
              "## Context & Goals\n- Core problem statement and expected impact\n## Core Design\n- Module boundaries and data flow\n## Implementation Checklist\n- [ ] Break down steps and add verification checks",
            noteMeeting:
              "## Discussion Focus\n- Key agenda topics for this session\n## Key Decisions\n- Record agreed conclusions and trade-offs\n## Follow-ups\n- [ ] Track confirmed action items",
            noteDaily:
              "## Today's Focus\n- [ ] List today's top priorities\n## Blockers & Risks\n- Note items awaiting collaboration\n## Handoff Summary\n- Outcomes shipped and next steps",
            notePrReview:
              "## Scope & Intent\n- Confirm the change has a single clear responsibility with no unrelated edits\n## Correctness & Edge Cases\n- [ ] Null values, concurrency races, and error propagation are handled explicitly\n- [ ] External inputs are decoded and validated at the boundary\n## Quality & Tests\n- [ ] Automated tests cover new behavior and regression boundaries\n- [ ] No duplicated logic, temporary fallbacks, or swallowed errors",
            noteDebug:
              "## Symptom & Impact\n- Error output, reproduction environment, and blast radius\n## Hypotheses & Checks\n- [ ] Inspect recent commits and config changes\n- [ ] Capture telemetry logs and metric snapshots\n- [ ] Isolate trigger conditions in a minimal repro\n## Root Cause & Fix\n- Document root cause, fix design, and regression test added",
            noteRelease:
              "## Preflight Gates\n- [ ] All CI checks, builds, and contract parity checks are green\n- [ ] Schema migrations and backward compatibility verified\n## Canary & Monitoring\n- [ ] Roll out 5% canary and watch error rate and P99 latency for 15 min\n- [ ] Confirm core KPIs and alert panels remain clean\n## Rollback Plan\n- Record one-command rollback steps, kill switches, and on-call lead",
            noteOncall:
              "## Shift & Contacts\n- Handoff window, primary/secondary engineers, and escalation contacts\n## Active Alerts & Open Items\n- [ ] List unresolved alerts and current mitigation status\n## Watchlist This Shift\n- Recent deploys, scheduled cron windows, and capacity headroom\n## Quick Links\n- Dashboards, telemetry viewer, and emergency feature flags",
            noteOnboarding:
              "## Repository Purpose & Layout\n- Core entry directories, shared contract packages, and build outputs\n## Local Dev & Verification\n- [ ] Install dependencies and start local server / UI\n- [ ] Run unit tests, linter, and formatter\n## Primary Request Path\n- End-to-end flow from boundary handler through domain rules to storage\n## Common Gotchas\n- Environment variables, local state directories, and frequent pitfalls",
            noteSprintRetro:
              "## Highlights Shipped\n- Key features delivered and outcomes exceeding expectations\n## Friction & Bottlenecks\n- Rework causes, blockers, tooling gaps, or unclear specs\n## Tech Debt Inventory\n- Engineering debt introduced or uncovered this sprint\n## Next Sprint Actions\n- [ ] Assign lead, concrete change, and target verification date",
            wbBlankTitle: "Central Topic",
            wbBlankBody: "Add cards, stickies, and arrows from the toolbar",
            wbArchN1Title: "Client / UI",
            wbArchN1Body: "Boundary decoding and event dispatch",
            wbArchN2Title: "Core Engine",
            wbArchN2Body: "Pure state folding and domain rules",
            wbArchN3Title: "SQLite / Git",
            wbArchN3Body: "Durable writes and workspace sync",
            wbArchE1: "request",
            wbArchE2: "persist",
            wbTlP1Title: "Phase 1 · Scope",
            wbTlP1Body: "Finalize specs and interactive prototype",
            wbTlP2Title: "Phase 2 · Build",
            wbTlP2Body: "Ship core flows and integration tests",
            wbTlP3Title: "Phase 3 · Launch",
            wbTlP3Body: "Visual check across themes and release",
            wbJourneyJ1Title: "1. Entry",
            wbJourneyJ1Body: "Open unified Notes workspace",
            wbJourneyJ2Title: "2. Discover",
            wbJourneyJ2Body: "Search or browse across notes and media",
            wbJourneyJ3Title: "3. Deliver",
            wbJourneyJ3Body: "Share to channel or turn into ticket",
            wbJourneyS1Title: "Friction note",
            wbJourneyS1Body: "Reduce clicks between browsing and editing",
            wbJourneyE1: "locate",
            wbJourneyE2: "ship",
            wbWorkW1Title: "Session Goal",
            wbWorkW1Body: "Align on scope, constraints, and priorities",
            wbWorkW2Title: "Diverge",
            wbWorkW2Body: "Collect high-frequency friction points",
            wbWorkW3Title: "Converge",
            wbWorkW3Body: "Pick top priorities for first milestone",
            wbWorkE1: "explore",
            wbWorkE2: "decide",
            wbEsCmdTitle: "Command · Submit Change",
            wbEsCmdBody: "Validate permissions and idempotency key",
            wbEsAggTitle: "Aggregate · Domain Core",
            wbEsAggBody: "Enforce state invariants and rules",
            wbEsEvtTitle: "Event · Change Persisted",
            wbEsEvtBody: "Write Outbox event in same transaction",
            wbEsReadTitle: "Read Model · Slice Projection",
            wbEsReadBody: "Fold incremental slice and push to clients",
            wbEsE1: "validate",
            wbEsE2: "emit",
            wbEsE3: "project",
            wbC4EdgeTitle: "API Gateway · HTTP/WS",
            wbC4EdgeBody: "Auth, rate limits, and boundary decoding",
            wbC4AppTitle: "Core Service · Rust",
            wbC4AppBody: "State machine, transactions, and collab",
            wbC4QueueTitle: "Async Queue",
            wbC4QueueBody: "Execute media and outbound deliveries",
            wbC4DbTitle: "SQLite / PostgreSQL",
            wbC4DbBody: "Single source of truth and snapshots",
            wbC4E1: "RPC",
            wbC4E2: "enqueue",
            wbC4E3: "commit",
            wbIncSymTitle: "Symptom · P99 Latency Spike",
            wbIncSymBody: "Core endpoint timeout rate reached 3.2%",
            wbIncHyp1Title: "Hypothesis A · Lock Contention",
            wbIncHyp1Body: "Inspect pool wait time and query plan",
            wbIncHyp2Title: "Hypothesis B · Upstream Retries",
            wbIncHyp2Body: "Check retry amplification and timeouts",
            wbIncFixTitle: "Mitigation · Shed & Rollback",
            wbIncFixBody: "Enable circuit breaker and revert deploy",
            wbIncE1: "triage",
            wbIncE2: "verify",
            wbIncE3: "mitigate",
            wbToReqTitle: "Constraint · Consistency & Speed",
            wbToReqBody: "Multi-peer convergence with low overhead",
            wbToOptATitle: "Option A · Local-First CRDT",
            wbToOptABody: "Offline-ready, lock-free merge semantics",
            wbToOptBTitle: "Option B · Central OT Server",
            wbToOptBBody: "Server sequencing, higher lock complexity",
            wbToDecTitle: "Decision · Adopt Option A",
            wbToDecBody: "Reuse existing collab core with low risk",
            wbToE1: "evaluate",
            wbToE2: "compare",
            wbToE3: "decide",
            docRfcBody:
              "# {title}\n\n- **Status**: Draft / Review / Accepted\n- **Lead**:\n- **Related Ticket**:\n\n## 1. Context & Motivation\n\nDescribe the current bottleneck, trigger, and core problem this RFC solves.\n\n## 2. Goals & Non-Goals\n\n### Goals\n- Define measurable engineering outcomes and scope boundaries.\n\n### Non-Goals\n- Explicitly state what is out of scope to prevent drift.\n\n## 3. Alternatives Comparison\n\n| Dimension | Option A (Recommended) | Option B |\n|---|---|---|\n| Complexity | Low, reuses existing modules | High, introduces parallel state |\n| Performance & Reliability | Meets SLA | Extra network hops |\n| Rollback Cost | Feature flag toggle in seconds | Irreversible schema changes |\n\n## 4. Detailed Design\n\n### 4.1 Module Boundaries & Contracts\n```ts\n// Paste core types, API signatures, or state machine definitions\n```\n\n### 4.2 Data Model & Storage\n- Describe new or updated tables, indexes, and migration strategy.\n\n### 4.3 Failure Modes & Concurrency\n- Cover timeouts, idempotency, partial failures, and fallbacks.\n\n## 5. Testing, Rollout & Rollback\n- [ ] Unit and integration tests\n- [ ] Metrics and alert thresholds\n- [ ] Canary schedule and one-command rollback\n",
            docAdrBody:
              "# {title}\n\n- **Status**: Proposed / Accepted / Superseded\n- **Date**:\n- **Deciders**:\n\n## 1. Context & Problem Statement\n\nDescribe the technical forces, constraints, and product requirements driving this decision.\n\n## 2. Decision Drivers\n- Performance and latency budget\n- Maintenance cost and team familiarity\n- Long-term evolution and replaceability\n\n## 3. Considered Options\n1. **Option 1**:\n2. **Option 2**:\n3. **Status quo**:\n\n## 4. Decision Outcome\n\n**Chosen option**: State the selected option and core rationale.\n\n### Positive Consequences\n- Expected benefits and simplifications.\n\n### Negative Consequences & Mitigations\n- Trade-offs accepted and guardrails put in place.\n\n## 5. Verification & Review\n- Explain how code review, static audits, or benchmarks enforce this decision.\n",
            docPostmortemBody:
              "# {title}\n\n- **Severity**: SEV-1 / SEV-2 / SEV-3\n- **Duration**:\n- **Impact**: Affected endpoints, features, or percentage of traffic\n\n## 1. Executive Summary\n\nSummarize the failure symptoms, root cause, and resolution in 2-3 blameless sentences.\n\n## 2. Timeline (UTC)\n| Time | Event / Action |\n|---|---|\n| 00:00 | Deploy or trigger condition occurred |\n| 00:05 | Alert fired and investigation began |\n| 00:12 | Direct cause isolated; mitigation/rollback started |\n| 00:18 | Metrics recovered and incident mitigated |\n\n## 3. Root Cause Analysis (5 Whys)\n1. Why did the user-facing error occur?\n2. Why did existing safeguards not catch it?\n3. Why did monitoring not alert earlier?\n4. What was the underlying systemic cause?\n\n## 4. What Went Well & What Needs Work\n- **Effective mitigation**:\n- **Gaps uncovered**:\n\n## 5. Action Items\n| Category | Action | Lead | Due Date | Status |\n|---|---|---|---|---|\n| Prevention | Add regression test and static gate | | | Todo |\n| Detection | Tune alert threshold and dashboard | | | Todo |\n",
            docApiSpecBody:
              '# {title}\n\n- **Version**: v1\n- **Auth**: Bearer Token / HMAC\n- **Idempotency**: `Idempotency-Key`\n\n## 1. Endpoints Overview\n\n| Method | Path | Description | Rate Limit |\n|---|---|---|---|\n| GET | `/api/v1/resources` | Paginated list | 120 req/min |\n| POST | `/api/v1/resources` | Create resource | 30 req/min |\n| PUT | `/api/v1/resources/:id` | Replace resource | 60 req/min |\n\n## 2. Request & Response Contract\n\n### Request Payload\n```json\n{\n  "id": "res_01",\n  "name": "example",\n  "options": {}\n}\n```\n\n### Success Response (`200 OK`)\n```json\n{\n  "bizCode": 0,\n  "message": "ok",\n  "data": {}\n}\n```\n\n## 3. Business Error Codes\n\n| HTTP Status | `bizCode` | Meaning | Client Handling |\n|---|---|---|---|\n| 400 | 400001 | Validation failed | Highlight invalid field |\n| 409 | 409001 | Version conflict | Reload snapshot and retry |\n\n## 4. Compatibility Policy\n- Follow additive evolution; never break existing fields without a version bump.\n',
            docRunbookBody:
              "# {title}\n\n- **Service**:\n- **Owning Team / Channel**:\n- **Dashboard Link**:\n\n## 1. Dependencies & Degraded Modes\n- List hard and soft dependencies along with expected fallback behavior.\n\n## 2. Common Alerts & Triage\n\n### Alert A: Error Rate > 1% or P99 Latency Breach\n1. Check deploys and config changes in the last 30 minutes.\n2. Verify health, connection pool saturation, and disk headroom:\n```bash\ncurl -fsS http://127.0.0.1:8787/healthz\n```\n3. Inspect aggregated error logs to distinguish upstream timeouts, DB locks, or bad payloads.\n\n## 3. Emergency Kill Switches\n- **Load shedding / feature flags**: Document config keys, reload mechanism, and side effects.\n- **Traffic failover**: Document steps to shift traffic to healthy instances.\n\n## 4. Rollback Procedure\n```bash\n# Identify last known good build and trigger rollback\n```\n\n## 5. Escalation\n- Escalate to the module lead if not mitigated within 15 minutes.\n",
            docSecurityBody:
              "# {title}\n\n- **Scope**:\n- **Data Classification**: Public / Internal / Sensitive Credentials\n\n## 1. Assets & Trust Boundaries\n- List sensitive assets (keys, tokens, repositories, databases).\n- Mark untrusted inputs (external HTTP, webhooks, user uploads, model tool calls).\n\n## 2. STRIDE Threat Matrix\n\n| Category | Threat Scenario | Existing Control | Residual Risk & Follow-up |\n|---|---|---|---|\n| Spoofing | Forged origin or stolen token | Boundary auth check | Add token expiry enforcement |\n| Tampering | Path traversal or payload injection | Path canonicalization & parameterized SQL | Add static audit check |\n| Info Disclosure | Secrets leaked in logs or errors | `Secret` redaction wrapper | Audit error formatting paths |\n| Denial of Service | Oversized payloads or request floods | Size caps and rate limits | Enforce per-route timeouts |\n| Elevation | Unauthorized admin endpoint access | Role capability gates | Add negative auth tests |\n\n## 3. Security Release Sign-off\n- [ ] No secrets committed or logged\n- [ ] Untrusted inputs decoded strictly at boundaries\n",
            docMigrationBody:
              "# {title}\n\n- **Target Storage**: SQLite / PostgreSQL / Directory Store\n- **Zero-Downtime**: Yes / No\n\n## 1. Schema Comparison\n- Summarize new tables, column updates, constraints, or directory layout changes.\n\n## 2. Expand & Contract Rollout\n1. **Phase 1 (Expand)**: Add new structures while keeping old readers working; enable dual-write.\n2. **Phase 2 (Backfill)**: Backfill historical records in throttled keyset batches to avoid locks.\n3. **Phase 3 (Verify & Cutover)**: Run parity verification to confirm zero mismatch, then switch reads.\n4. **Phase 4 (Contract)**: Remove deprecated columns or fallback code after one stable cycle.\n\n## 3. Parity Verification Query\n```sql\n-- Record row-count, checksum, and sample verification queries\n```\n\n## 4. Rollback & Recovery\n- Document stop-the-bleeding steps per phase, snapshot restore path, and expected RTO.\n",
            docPerfBody:
              "# {title}\n\n- **Environment**: Hardware specs, dataset size, concurrency profile\n- **Load Tool**:\n\n## 1. Targets & Benchmark Comparison\n\n| Metric | Baseline | Target | After Optimization | Delta |\n|---|---|---|---|---|\n| Throughput (QPS) | | | | |\n| P50 Latency | | | | |\n| P99 Latency | | | | |\n| Peak Memory / CPU | | | | |\n\n## 2. Bottlenecks & Flamegraph Findings\n- Summarize lock contention, hot allocations, serialization overhead, or N+1 queries.\n\n## 3. Applied Optimizations\n1. **Change 1**: Explain mechanism and local trade-offs.\n2. **Change 2**: Explain caching, indexing, or batching improvements.\n\n## 4. Capacity Verdict\n- State recommended per-node concurrency limit, safety margin, and ongoing alerts.\n",
            diagMsNodeGateway: "Edge Gateway",
            diagMsNodeAuth: "Auth Service",
            diagMsNodeCore: "Core Domain",
            diagMsNodeQueue: "Async Queue",
            diagMsNodeMedia: "Media Engine",
            diagMsNodeDb: "Primary DB",
            diagMsEdgeAuth: "verify token",
            diagMsEdgeRpc: "internal RPC",
            diagMsEdgeEmit: "dispatch",
            diagMsEdgeRead: "tx read/write",
            diagMsEdgeStore: "persist state",
            diagSeqClient: "Client App",
            diagSeqApi: "API Boundary",
            diagSeqGuard: "Auth & Decode",
            diagSeqDomain: "Domain Service",
            diagSeqOutbox: "DB + Outbox",
            diagSeqBus: "Live SSE Feed",
            diagSeqE1: "1. request",
            diagSeqE2: "2. validate",
            diagSeqE3: "3. execute",
            diagSeqE4: "4. tx commit",
            diagSeqE5: "5. push slice",
            diagErdUser: "Agent (agent)",
            diagErdRepo: "Repository (repo)",
            diagErdIssue: "Ticket (issue)",
            diagErdSession: "Session (session)",
            diagErdArtifact: "Note (note)",
            diagErdVersion: "Snapshot (version)",
            diagErdE1: "scoped to",
            diagErdE2: "launches",
            diagErdE3: "uses profile",
            diagErdE4: "produces",
            diagErdE5: "1:N snapshots",
            diagCiLint: "Lint & Format",
            diagCiUnit: "Unit & Contract",
            diagCiBuild: "Build & Package",
            diagCiCanary: "Canary Deploy",
            diagCiSmoke: "Smoke & Metrics",
            diagCiProd: "Full Rollout",
            diagCiE1: "pass",
            diagCiE2: "archive",
            diagCiE3: "deploy",
            diagCiE4: "green",
            diagCiE5: "promote",
            diagSmDraft: "Draft",
            diagSmQueued: "Queued",
            diagSmRunning: "Running",
            diagSmReview: "In Review",
            diagSmDone: "Done",
            diagSmCanceled: "Canceled",
            diagSmE1: "dispatch",
            diagSmE2: "start",
            diagSmE3: "submit",
            diagSmE4: "send back",
            diagSmE5: "complete",
            diagSmE6: "cancel",
            sheetBenchTab1: "Benchmarks",
            sheetBenchTab2: "Environment",
            sheetBenchColCase: "Scenario",
            sheetBenchColBaseline: "Baseline QPS",
            sheetBenchColCurrent: "Current QPS",
            sheetBenchColP99: "P99 (ms)",
            sheetBenchColMem: "Memory (MB)",
            sheetBenchColStatus: "Verdict",
            sheetBenchR1Case: "Paginated list query (1000 rows)",
            sheetBenchR1Status: "Pass (+68%)",
            sheetBenchR2Case: "Concurrent write tx (64 clients)",
            sheetBenchR2Status: "Pass (+52%)",
            sheetBenchR3Case: "Incremental doc sync (10k nodes)",
            sheetBenchR3Status: "Pass (-41% lat)",
            sheetBenchR4Case: "Cold-boot slice projection",
            sheetBenchR4Status: "Watch",
            sheetBenchEnvKey: "Parameter",
            sheetBenchEnvVal: "Value",
            sheetBenchEnvR1: "Concurrency",
            sheetBenchEnvR2: "Dataset Size",
            sheetBenchEnvR3: "Warmup Rounds",
            sheetTechTab: "Scoring Matrix",
            sheetTechColDim: "Criterion",
            sheetTechColWeight: "Weight",
            sheetTechColOptA: "Option A (Embedded)",
            sheetTechColOptB: "Option B (Sidecar)",
            sheetTechColNote: "Rationale",
            sheetTechR1Dim: "End-to-End Latency",
            sheetTechR1Note: "Zero IPC serialization roundtrip",
            sheetTechR2Dim: "Ops & Deployment Cost",
            sheetTechR2Note: "Single binary with no extra daemon",
            sheetTechR3Dim: "Fault Isolation",
            sheetTechR3Note: "External crash stays isolated",
            sheetTechR4Dim: "Delivery Lead Time",
            sheetTechR4Note: "Reuses shared contracts and store",
            sheetTechR5Dim: "Long-Term Scaling",
            sheetTechR5Note: "Can split behind gateway later",
            sheetTestTab: "Regression Cases",
            sheetTestColId: "ID",
            sheetTestColArea: "Area",
            sheetTestColCase: "Scenario",
            sheetTestColEnv: "Layer",
            sheetTestColOwner: "Lead",
            sheetTestColResult: "Status",
            sheetTestR1Area: "Auth Boundary",
            sheetTestR1Case: "Invalid token rejected with 401",
            sheetTestR1Env: "Integration",
            sheetTestR1Owner: "Server",
            sheetTestR1Res: "Pass",
            sheetTestR2Area: "State Machine",
            sheetTestR2Case: "Concurrent writes enforce optimistic lock",
            sheetTestR2Env: "Unit",
            sheetTestR2Owner: "Core",
            sheetTestR2Res: "Pass",
            sheetTestR3Area: "Desktop UI",
            sheetTestR3Case: "Theme switch and shortcuts respond cleanly",
            sheetTestR3Env: "E2E UI",
            sheetTestR3Owner: "Frontend",
            sheetTestR3Res: "Pass",
            sheetTestR4Area: "DB Migration",
            sheetTestR4Case: "Legacy DB reconciles with zero drift",
            sheetTestR4Env: "Smoke",
            sheetTestR4Owner: "Storage",
            sheetTestR4Res: "Review",
            sheetApiTab: "API Registry",
            sheetApiColMethod: "Method",
            sheetApiColPath: "Path",
            sheetApiColAuth: "Auth",
            sheetApiColRate: "Rate Limit",
            sheetApiColOwner: "Domain",
            sheetApiColStability: "Stability",
            sheetApiR1Auth: "Loopback / Bearer",
            sheetApiR1Rate: "Unlimited (local)",
            sheetApiR1Owner: "Issue",
            sheetApiR1Stab: "Stable v1",
            sheetApiR2Auth: "Bearer",
            sheetApiR2Rate: "60 req/min",
            sheetApiR2Owner: "Note",
            sheetApiR2Stab: "Stable v1",
            sheetApiR3Auth: "Bearer + Role",
            sheetApiR3Rate: "30 req/min",
            sheetApiR3Owner: "Session",
            sheetApiR3Stab: "Canary",
            sheetApiR4Auth: "Pair Signature",
            sheetApiR4Rate: "10 req/min",
            sheetApiR4Owner: "Remote",
            sheetApiR4Stab: "Stable v1",
            sheetUiReviewTab: "UI Walkthrough Checklist",
            sheetUiReviewColTitle: "Finding",
            sheetUiReviewColSeverity: "Severity",
            sheetUiReviewColStatus: "Status",
            sheetUiReviewColModule: "Module",
            sheetUiReviewColIssue: "Linked Issue",
            sheetUiReviewColAgent: "Agent Triage & Spawn",
            sheetUiReviewSevP0: "P0 Blocker",
            sheetUiReviewSevP1: "P1 Experience",
            sheetUiReviewSevP2: "P2 Polish",
            sheetUiReviewSevUx: "UX Suggestion",
            sheetUiReviewStOpen: "Open",
            sheetUiReviewStFixing: "Fixing",
            sheetUiReviewStResolved: "Resolved",
            sheetUiReviewR1Title: "Dark theme sidebar border contrast too sharp",
            sheetUiReviewR1Mod: "Note / Sidebar",
            sheetUiReviewR2Title: "Table cell Tab navigation skips last row append",
            sheetUiReviewR2Mod: "Note / Doc Editor",
            sheetUiReviewR3Title: "Lightbox pin badge overlaps narrow caption edge",
            sheetUiReviewR3Mod: "Note / Media",
            dashSloP1: "Availability (%)",
            dashSloP2: "P99 Latency (ms)",
            dashSloP3: "Error Budget Left (%)",
            dashSloP4: "7d Alerts",
            dashSloServiceCol: "Service",
            dashSloAvailCol: "Availability",
            dashSloP99Col: "P99",
            dashSloBudgetCol: "Budget Left",
            dashSloAlertsCol: "Alerts",
            dashSloR1: "Edge Gateway",
            dashSloR2: "Core State Engine",
            dashSloR3: "Collab & Storage",
            dashSloR4: "Live SSE Stream",
            dashDoraP1: "Deploys / Week",
            dashDoraP2: "Lead Time (h)",
            dashDoraP3: "Failure Rate (%)",
            dashDoraP4: "MTTR (min)",
            dashDoraWeekCol: "Week",
            dashDoraDeployCol: "Deploys",
            dashDoraLeadCol: "Lead Time (h)",
            dashDoraCfrCol: "CFR (%)",
            dashDoraMttrCol: "MTTR (m)",
            slidesArchS1Sub: "Context, boundaries, and key trade-offs",
            slidesArchS1Notes: "Spend 2 minutes aligning on constraints and explicit non-goals.",
            slidesArchS2Title: "Context & Constraints",
            slidesArchS2Sub: "Why the current design cannot carry the next milestone",
            slidesArchS2B1: "Latency and consistency targets",
            slidesArchS2B2: "Legacy data compatibility and migration window",
            slidesArchS2B3: "Local-first and remote sync boundary",
            slidesArchS2Notes: "Clarify hard constraints versus staged improvements.",
            slidesArchS3Title: "Target Architecture",
            slidesArchS3Sub: "Acyclic module layering and boundary decoding",
            slidesArchS3B1: "Gateway handles auth and edge validation only",
            slidesArchS3B2: "Core domain rules stay pure and deterministic",
            slidesArchS3B3: "Persistence consolidated behind one service",
            slidesArchS3Notes: "Walk through the primary request path and recovery flow.",
            slidesArchS4Title: "Key Trade-offs",
            slidesArchS4Sub: "Options evaluated and risk mitigations",
            slidesArchS4B1: "Long-term maintenance gains vs near-term cost",
            slidesArchS4B2: "Kill switches and canary rollback strategy",
            slidesArchS4B3: "Benchmarking and capacity headroom checks",
            slidesArchS4Notes: "Address concurrency safety and rollback questions directly.",
            slidesArchS5Title: "Milestones & Next Steps",
            slidesArchS5Sub: "Phased rollout schedule and acceptance criteria",
            slidesArchS5B1: "Phase 1: Core contracts and storage schema",
            slidesArchS5B2: "Phase 2: Integration and load verification",
            slidesArchS5B3: "Phase 3: Canary rollout and general availability",
            slidesArchS5Notes: "Confirm review sign-off, blockers, and leads.",
            slidesRelS1Sub: "Feature overview, engineering wins, and live demo",
            slidesRelS1Notes: "Keep under 15 minutes; highlight the core problem solved.",
            slidesRelS2Title: "Why We Built This",
            slidesRelS2Sub: "Addressing high-frequency engineering friction",
            slidesRelS2B1: "Manual preflight checklists were slow and error-prone",
            slidesRelS2B2: "Cross-module debugging lacked a unified view",
            slidesRelS2B3: "Metrics and regression baselines lacked automated gates",
            slidesRelS2Notes: "Open with 1-2 real incidents or bottlenecks.",
            slidesRelS3Title: "Core Capabilities & Design",
            slidesRelS3Sub: "Key architectural decisions that paid off",
            slidesRelS3B1: "Declarative templates with structured directory storage",
            slidesRelS3B2: "Zero-network offline sandbox previews",
            slidesRelS3B3: "Bilingual catalogs and automated contract parity checks",
            slidesRelS3Notes: "Walk through the live workflow or diagram.",
            slidesRelS4Title: "Measured Impact",
            slidesRelS4Sub: "Before vs after verification results",
            slidesRelS4B1: "45% faster core workflow turnaround",
            slidesRelS4B2: "95%+ automated regression coverage",
            slidesRelS4B3: "Zero-downtime upgrade with zero schema drift",
            slidesRelS4Notes: "Anchor the value proposition with concrete numbers.",
            slidesRelS5Title: "Roadmap & Q&A",
            slidesRelS5Sub: "Upcoming improvements and feedback loop",
            slidesRelS5B1: "Support team-authored custom template packs",
            slidesRelS5B2: "One-click ticket handoff from notes",
            slidesRelS5B3: "Share feedback in the engineering channel",
            slidesRelS5Notes: "Leave 5 minutes for open Q&A.",
            protoApiTitle: "API & JSON Payload Sandbox",
            protoApiSub: "Format JSON offline, inspect payload shape, and generate cURL commands",
            protoApiBtnPretty: "Format JSON",
            protoApiBtnMinify: "Minify",
            protoApiBtnCopy: "Generate cURL",
            protoApiPayloadLabel: "Request JSON Payload",
            protoApiCurlLabel: "Generated Command",
            protoApiValid: "Valid JSON payload",
            protoApiInvalid: "JSON parse error: ",
            protoCompTitle: "Interactive UI State Sandbox",
            protoCompSub: "Preview default, loading, empty, and error states across themes and viewport widths",
            protoCompStateLabel: "Component State",
            protoCompThemeLabel: "Theme",
            protoCompWidthLabel: "Viewport Width",
            protoCompStateDefault: "Default",
            protoCompStateLoading: "Loading",
            protoCompStateEmpty: "Empty",
            protoCompStateError: "Error",
            protoCompThemeLight: "Light",
            protoCompThemeDark: "Dark",
            protoCompCardTitle: "Service Deployment Status",
            protoCompCardBody: "Release v2.4.0 is healthy across 3 zones with 18ms P99 latency.",
            protoCompLoadingText: "Fetching latest health checks and metrics…",
            protoCompEmptyText: "No matching active instances. Adjust filters or create a deployment.",
            protoCompErrorText: "Gateway timeout (504): upstream health aggregator missed the 3000ms deadline.",
            designDesktopName: "Desktop Workspace",
            designMobileName: "Mobile Companion",
            designPropDensity: "Density",
            designPropBanner: "Show Release Banner",
            designPropCta: "Primary CTA",
            designPropCtaDefault: "Install as Desktop App",
            designHeroSub: "Native real-time collaboration across artboards with shared tokens.",
            designMetricsTitle: "Service Contracts",
            designActionTitle: "Desktop Bundle Setup",
            dsButtonTitle: "Button",
            dsButtonSummary: "Triggers a primary user action; keep one primary button per toolbar.",
            dsButtonDo: 'Start with an action verb (e.g. "Save & Publish")',
            dsButtonDont: "Avoid placing two primary buttons side-by-side",
            dsBadgeTitle: "Badge",
            dsBadgeSummary: "Compact status and category indicator.",
            dsBadgeDo: "Keep labels concise (1–2 short words)",
            motionCh1: "Opening Hook",
            motionCh2: "Feature Reveal",
            motionCh3: "Closing CTA",
            motionSc2Headline: "Zero external dependencies — installable as a native app",
            motionSc2CardTitle: "Pure-Time Deterministic Engine",
            motionSc2CardBody: "Every timestamp t maps deterministically to easing curves and layer transforms",
            motionSc3Headline: "Preview & Ship Directly from Content Hub",
            sbTone: "Warm Editorial · Crisp Contrast",
            sbS1Scene: "Opening · Studio Overview",
            sbS1Visual: "Morning light illuminates the desktop workbench as cards and timelines fan out cleanly.",
            sbS1Dialogue: "Turn every channel idea directly into a runnable note.",
            sbS2Scene: "Demo · One-Click Install as App",
            sbS2Visual: "User clicks Install as App; an interactive mini-app opens in a unified immersive titlebar window.",
            sbS2Dialogue: "No browser chrome — just a focused Mac utility ready from Spotlight or your Dock.",
            sbS3Scene: "Closing · Built for Flow",
            sbS3Visual: "Close-up of the ring timer and oscilloscope pulsing smoothly inside the standalone applet.",
            sbS3Dialogue: "Offline-safe, instant launch, crafted for daily focus and exploration.",
            artDocCalloutTitle: "Summary & Constraints",
            artDocLead: "Capture context, design decisions, and open review items.",
            artDocColItem: "Deliverable",
            artDocColOwner: "Lead",
            artDocColStatus: "Status",
            artDocRow1: "Design & boundary spec",
            artDocRow2: "Implementation & theme QA",
            artDocTodo: "Link related issues and invite reviewers",
            artProtoBadge: "Sandbox App",
            artProtoCta: "Run Sample Action",
          },
        },
        search: {
          title: "Search notes",
          placeholder: "Search notes and media…",
          empty: "No matching notes or media",
          typeMedia: "Media",
          scopeAll: "All",
          scopeArtifacts: "Notes",
          scopeMedia: "Media",
        },
      },
    },
    "web.media": {
      speech: {
        title: "Single-speaker speech",
        notice:
          "Send text to the displayed MOSS account to generate one speaker. Charges may apply. Playback never starts automatically; Flash streaming plays only when requested. Canceling stops local waiting, not necessarily provider work or charges. Generated audio supports up to 512 MB per file. Results over 25 MiB stay in Media storage only you can reach, share its 2 GiB quota with uploaded inputs, and cannot be published to a channel.",
        configure: "Select a speech connection and Flash or Pro model in AI services first.",
        binding: "{account} · {connection} · {model} · configuration revision {revision}",
        refresh: "Refresh connection settings",
        voice: "Voice",
        voiceHint: "Voices belong to the displayed account. Listing a voice does not verify generation permission or quality.",
        chooseVoice: "Choose an account voice",
        firstVoices: "Reload first voice page",
        nextVoices: "Next voice page",
        emptyVoices: "This account returned no voices on this page.",
        format: "Audio format",
        execution: "Execution",
        synchronous: "Wait for generation",
        asynchronous: "Persistent asynchronous task",
        downloadOnly: "This format is download-only on this device. Raw PCM has no self-describing playback parameters.",
        resume: "Resume querying the same task",
        text: "Text to speak (up to 10,000 characters)",
        submit: "Generate speech",
        pending:
          "The request ID and original account, configuration, voice, text and format are frozen. Retrying the same submission retrieves the same task; it never regenerates an uncertain result. Choose a new request to change inputs or generate again.",
        new: "New speech request",
        history: "Recent speech tasks",
        empty: "No speech tasks yet. Configure a speech connection, choose a voice and enter text.",
        save: "Save audio",
        publish: "Publish audio",
      },
      understanding: {
        title: "Understand images and video",
        notice:
          "Select 1–5 images (up to 30 MB each), or one video (up to 200 MB); do not mix them. Files are first stored on this computer, then sent to the displayed MOSS connection after your approval. Charges may apply. Canceling does not guarantee that the provider stopped.",
        configure: "Select an understanding connection in AI services first.",
        prompt: "What should the model explain?",
        tokens: "Maximum output tokens",
        executor: "Execution / authorized channel",
        direct: "Submit now myself",
        authorize: "Authorize the assistant",
        authorizationNotice:
          "Freeze this prompt, input and output limit without uploading to MOSS yet. An assistant acting for you in the selected channel may execute it once within 15 minutes. Cancellation, expiry or a server restart invalidates approval.",
        authorization: "Authorized channel: {channel}. Send to the assistant to begin. Approval expires 15 minutes after registration.",
        delegate: "Send to the assistant",
        delegated: "Sent to the assistant",
        delegation: "Execute my authorized media understanding task {id}, then report the result.",
        consent: "I approve sending these files and this prompt to the displayed MOSS connection.",
        uploading: "Storing selected files on this computer…",
        stopUpload: "Stop local upload",
        submit: "Submit understanding",
        new: "New understanding request",
        newAsk: "Start a new request? This may upload again and incur another charge. It will not recover an unknown earlier result.",
        pending:
          "The request ID is retained for retries. Repeating this submission does not upload or run inference again. A different question requires a new request.",
        history: "Recent understanding tasks",
        truncated:
          "This result is incomplete. The retained text is shown below; increasing the output limit requires a new request and may incur another charge.",
        usage: "Provider reported: {input} input tokens · {output} output tokens · {total} total",
        save: "Save text as a note",
        open: "Open saved note",
        cleanup: "Clean remote files",
        cleanupAsk:
          "Delete known remote files and release retained local inputs? The provider may still be processing an unknown request. Uploads without a confirmed ID may remain and need manual inspection. This does not repeat understanding.",
      },
      sourceUser: "Source: you",
      sourceAgent: "Source: assistant {agent} · channel {channel}",
      usage: "Provider reported: {images} image(s) · {width} × {height}",
      usageUnknown: "No provider usage result yet. This does not mean there was no charge.",
      prompt: "Prompt / layout JSON",
      format: "Input format",
      text: "Text to image",
      layout: "Layout to image",
      width: "Width",
      height: "Height",
      advanced: "Advanced options",
      seed: "Seed (optional)",
      steps: "Inference steps (optional)",
      guidance: "Guidance scale (optional)",
      negative: "Negative prompt",
      enhance: "Enhance prompt",
      watermark: "Keep visible watermark",
      generate: "Submit generation",
      resubmit: "Retry the same submission",
      new: "New generation",
      newAsk: "Create a new generation request? It may incur another charge and will not recover an unknown previous result.",
      notice:
        "Submission sends your input to MOSS and may incur charges. Timing out or canceling local waiting does not mean the provider stopped computing. Generation is never automatically retried.",
      pending:
        "This input has been submitted. Retry the same submission after a network interruption, or explicitly start a new generation to change parameters or generate again.",
      empty: "No generation tasks yet. Configure an image connection, then submit a prompt.",
      history: "Recent generation tasks",
      cancel: "Cancel waiting",
      cancelAsk: "Stop waiting locally? The provider may still be generating or charging.",
      retry: "Retry download only",
      releasePreview: "Review local audio release",
      release: "Release local audio",
      releaseAsk:
        "Release unshared local audio and permanently abandon this request's resume/download retries? Transcripts, voices, published attachments and history remain. Remote processing and charges may continue; audio will not be regenerated.",
      save: "Save image",
      channel: "Publish to channel",
      chooseChannel: "Choose a channel",
      publish: "Publish image",
      published: "Published",
    },
    "web.memory": {
      memory: {
        yours: "you remembered",
        orchestrators: "the assistant remembered for it",
        sessions: "{name} remembered",
        own: "it remembered",
        intro:
          'The helpers sent from this role share one memory. At the start of each round, the few notes that bear on it go before what it hears; at the end, the "Remember:" lines in its report, and how far the ticket got, are kept.',
        issues: "Tickets in hand",
        noIssues: "Its helpers have not finished a round yet.",
        helper: "Helper",
        allRepos: "All repos",
        notes: "Remembered",
        all: "All",
        emptyHere: "Nothing here.",
        nothing: 'Nothing remembered yet. A helper writes "Remember:" in its report, or you write one for it above.',
        neverRecalled: "never recalled",
        fading: "Fading: the first to go when {keep} are kept",
        inSource: "in {source}",
        forgetThere: "delete it in {source}",
        sources: "Where memory comes from",
        on: "in use",
        off: "not connected: {why}",
        listed: "what it keeps is listed below",
        unlisted: "not listed here",
        forgettable: "can be forgotten here",
        forgetElsewhere: "delete it there",
        transcripts: "takes whole work conversations",
        sourcesNote: "Connect, turn off, or change reading and writing under Settings.",
        next: "Recalled at the next start",
        preview: "{n} · {chars} / {limit} characters",
        where: "Which repo it starts in",
        pick: "Pick a repo",
        words: "This round's words",
        wordsHint: "This round's words (optional)",
        blank: "Starting in this repo, nothing comes to mind.",
        noRepos: "No repos yet.",
        orchestratorReading: "Reading the assistant's memory…",
        orchestratorIntro:
          "The assistant reads its memory when it starts and after each compaction; what is remembered or forgotten in between, it knows by its next line.",
        orchestratorNothing: 'Nothing remembered yet. Tell the assistant "Remember…", or write one for it above.',
        orchestratorOwn: "the assistant remembered",
        told: "you told it",
        note: "Write one for it",
        noteRepo: "Such as: clock-in's tests run with pnpm test, not npm",
        noteOrchestrator: "Such as: write commit messages in English; no night shifts on weekends",
        repo: "Repo",
        repoHint: "Repo (optional)",
        noteHint: "A sentence that is clear at a glance next time.",
        noteHintRepo: "A sentence that is clear at a glance next time. With no repo it holds for every repo.",
        forget: "Forget",
        recalled: "recalled {n} times",
        recalledLast: "recalled {n} times, last {last}",
        unavailable: "Could not read the memory: {why}",
        retry: "Retry",
      },
    },
    "web.note": {
      card: { version: "Version {version}", open: 'Open "{title}"' },
      preview: { blocks: "{n} blocks", slides: "{n} slides" },
      page: {
        delete: "Delete",
        deleteAsk: "Delete “{title}”?",
        deleteDetail: "Its versions and files go with it; its cards stay in the conversation.",
        deleted: 'Deleted "{title}"',
        gone: "This note was deleted, or there is no such note.",
        new: "New note",
        none: "No notes yet: give one a title to start writing, or have a helper hand one in.",
        all: "All notes",
        title: "Title",
        more: "More",
        rail: "Beside this note",
        railShow: "Show the side panel",
        railHide: "Hide the side panel",
        backToLibrary: "Back to notes",
        previewTab: "Preview",
        filesTab: "Files",
        viewMode: "View mode",
        liveVersion: "Live",
        suggestMode: "Suggesting",
        suggestModeHint: "Your edits are recorded as suggestions and reach the doc once accepted",
        directory: "Directory",
        newFileLabel: "New file path",
        discard: "Discard",
        syncing: "Syncing…",
        syncPending: "Waiting to sync",
        unsaved: "Unsaved",
        deleteFileTitle: "Delete file?",
        deleteFileAsk: "Delete file “{path}”?",
        snapshotNote: "Snapshot",
      },
      tree: { title: "Pages", newRoot: "New page", newChild: "Add subpage", moveToRoot: "Move to top level", empty: "No pages in tree yet" },
      links: {
        outgoing: "Outgoing links ({n})",
        backlinks: "Backlinks ({n})",
        agentDiscovered: "Agent discovered · {reason}",
        missingNote: "Deleted note",
        missingIssue: "Deleted issue",
        missingEntity: "Deleted item",
        relation: {
          link: "link",
          embed: "embed",
          mentions: "mention",
          primary_thread: "primary thread",
          discusses: "discusses",
          primary_project: "primary project",
          in_project: "project",
          related: "related",
          duplicate: "duplicate",
          helper_session: "session",
        },
      },
      doc: {
        addBlock: "Add block",
        slidesCount: "{n} slides",
        emptyHint: "Click to start writing, or type / to insert a block",
        empty: "Empty document — add a block to start",
        presenter: "Presenter",
        outline: "Outline",
        bold: "Bold",
        italic: "Italic",
        inlineCode: "Inline code",
        strike: "Strikethrough",
        link: "Link note or issue",
        moveUp: "Move up",
        moveDown: "Move down",
        duplicate: "Duplicate",
        convertToIssue: "Convert to Issue",
        turnInto: "Turn into",
        add: "Add",
        groupInsert: "Insert block",
        insertBefore: "Insert above",
        insertAfter: "Insert below",
        groupBlockOptions: "Block options",
        groupActions: "Actions",
        tocTitle: "Table of Contents",
        tocEmpty: "Add headings to populate outline",
        listItemPlaceholder: "List item…",
        todoPlaceholder: "To-do…",
        quotePlaceholder: "Quote…",
        attributionPlaceholder: "Attribution (optional)",
        headingPlaceholder: "Heading {level}",
        toggleTitlePlaceholder: "Toggle heading…",
        toggleBodyPlaceholder: "Toggle notes…",
        collapseChildren: "Collapse nested blocks",
        expandChildren: "Expand nested blocks",
        hiddenChildren: "{n} nested blocks hidden",
        calloutPlaceholder: "Callout content…",
        addCol: "Add column",
        addRow: "Add row",
        tableAlign: "Cycle alignment",
        tableMoveColLeft: "Move column left",
        tableMoveColRight: "Move column right",
        tableInsertColAfter: "Insert column after",
        tableDeleteCol: "Delete column",
        tableInsertRowBelow: "Insert row below",
        tableDeleteRow: "Delete row",
        bookmarkOpen: "Open URL",
        bookmarkEdit: "Edit bookmark",
        titleOptional: "Title (optional)",
        mediaKind: { image: "Image", video: "Video", audio: "Audio" },
        descOptional: "Description (optional)",
        columnsCount: "{n} Columns",
        slideLabel: "Slide {n}",
        slideTitlePlaceholder: "Slide title…",
        speakerNotesPlaceholder: "Speaker notes…",
        noBeforeAsset: "No before asset",
        noAfterAsset: "No after asset",
        previewTitle: "Sandbox Preview",
        previewEmpty: "Nothing at {entry} yet. Ask an agent to write it, or point the entry elsewhere from the top right.",
        selectBase: "Select a Base note",
        selectIssue: "Select an issue",
        issuesTitle: "Issues ({n})",
        repoFilter: "Repo filter",
        statusFilter: "Status (e.g. todo)",
        tagFilter: "Tag",
        chartTabChart: "Chart",
        chartTabTable: "Data Table",
        chartExportSvg: "Export SVG",
        chartExportPng: "Export PNG",
        chartExportCsv: "Export CSV",
        chartKindBar: "Bar",
        chartKindLine: "Line",
        chartKindArea: "Area",
        chartLabels: "Labels (comma-separated)",
        chartSeriesName: "Series",
        chartAddSeries: "Add series",
        chartPasteCsv: "Paste CSV / TSV",
        chartBindBase: "Bind Base source",
        chartNoBase: "Inline static data",
        chartLegendSolo: "Click to toggle, Alt+Click to isolate",
        mathEmpty: "Click to add a formula",
        mathRenderError: "Formula could not render: {error}",
        mathDisplay: "Display",
        mathInline: "Inline",
        diagramFitView: "Fit view",
        diagramCopySource: "Copy source",
        diagramEditSplit: "Edit diagram",
        diagramPreviewError: "Syntax error; showing last valid render",
        diagramEmpty: "No diagram source yet. Edit it from the top right.",
        kpiDelta: "Change",
        kpiTones: { info: "Neutral", ok: "Better", warn: "Watch", bad: "Worse" },
        baseRowsAll: "All rows",
        baseRowsLimit: "{n} rows",
        reviewTemplateTitle: "Visual Review Matrix",
        reviewDefaultColSolution: "Proposed Fix",
        reviewDefaultColBefore: "Before",
        reviewDefaultColProposed: "Proposed",
        reviewDefaultColAfter: "After",
        reviewModeSideBySide: "3-Stage Side by Side",
        reviewModeSlider: "Before / After Slider",
        reviewPrevRow: "Previous",
        reviewNextRow: "Next",
        reviewEmptyStage: "No screenshot",
        batchSelected: "{n} selected",
        batchMoveUp: "Move up",
        batchMoveDown: "Move down",
        batchDuplicate: "Duplicate",
        batchDeleted: "Deleted {n} blocks",
        batchDelete: "Delete",
        batchCopyMd: "Copy as Markdown",
        columnsUnstack: "Unstack Columns",
        columnsInsertLeft: "Insert column left",
        columnsInsertRight: "Insert column right",
        columnsRemoveCol: "Remove column",
        columnsResetRatio: "Equalize columns",
        columnsDropHere: "Drop to split column",
        suggestionSameText: "Formatting or whitespace only",
        suggestionAccept: "Accept ⌥↵",
        suggestionReject: "Dismiss ⌥⌫",
        suggestionDiffLabel: "Suggested Edit",
        suggestionYours: "Your suggestion",
        suggestionWithdraw: "Withdraw",
        calloutTones: { info: "Info", tip: "Tip", warn: "Warn", danger: "Danger", note: "Note" },
        slashFamily: { text: "Text", layout: "Layout", link: "Links", render: "Visual & Render", media: "Media", entity: "Data & Issues" },
        slashMore: "More blocks ({n})",
        slashLess: "Fewer blocks",
        slash: {
          prose: { label: "Text", desc: "Plain paragraph with wikilinks and #issue refs" },
          heading1: { label: "Heading 1", desc: "Large section heading" },
          heading2: { label: "Heading 2", desc: "Medium section heading" },
          heading3: { label: "Heading 3", desc: "Small subsection heading" },
          listBullet: { label: "Bulleted List", desc: "Unordered list of items" },
          listOrdered: { label: "Numbered List", desc: "Ordered list with numbers" },
          todo: { label: "To-do", desc: "Checkable task item" },
          quote: { label: "Quote", desc: "Blockquote with optional attribution" },
          divider: { label: "Divider", desc: "Visual horizontal separator" },
          toggle: { label: "Toggle", desc: "Collapsible section with nested blocks" },
          callout: { label: "Callout", desc: "Highlighted notice box with tone" },
          code: { label: "Code", desc: "Syntax-highlighted code block" },
          table: { label: "Table", desc: "Editable grid with column alignment" },
          bookmark: { label: "Bookmark", desc: "Rich web link card" },
          embed: { label: "Rich Embed", desc: "YouTube, Bilibili, X/Twitter, and Web privacy facade card" },
          toc: { label: "Table of Contents", desc: "Live outline from document headings" },
          math: { label: "Math Formula", desc: "LaTeX equation block" },
          svgArtifact: { label: "Interactive SVG Stage", desc: "Walkthrough SVG architecture diagram with linked widgets" },
          motionScene: { label: "Dolly 2D Motion", desc: "Deterministic 2D scene tree & SVG animation in WebView" },
          columns: { label: "Columns", desc: "Side-by-side 2-4 column layout" },
          columns3: { label: "3 Columns", desc: "Create a 3-column split layout" },
          columns4: { label: "4 Columns", desc: "Create a 4-column split layout" },
          widget: { label: "QuickJS Widget", desc: "Sandboxed native interactive calculator, dashboard, or mini-app" },
          pageBreak: { label: "Slide Page Break", desc: "Split document into presentation slides" },
          kpi: { label: "KPI Metrics", desc: "Numeric metric summary cards" },
          chart: { label: "Chart", desc: "Bar or line chart visualization" },
          diagram: { label: "Diagram", desc: "Mermaid flowchart or architecture diagram" },
          compare: { label: "Before / After Compare", desc: "Visual side-by-side or slider diff" },
          media: { label: "Media", desc: "Image, audio, or video embed" },
          aiImage: { label: "AI Image", desc: "Generate artwork asynchronously without interrupting typing, then import" },
          preview: { label: "Sandbox Preview", desc: "Isolated HTML prototype preview" },
          baseEmbed: { label: "Base Embed", desc: "Embed a VibeValley Base table" },
          issueCard: { label: "Issue Card", desc: "Embed a live Issue card" },
          issueList: { label: "Issue List", desc: "Filtered live Issue query list" },
          reviewTable: { label: "Visual Review Table", desc: "Issue, solution, and Before / Proposed / After visual diff table" },
        },
        blockEdit: "Edit",
        issueListFilter: "Filter issues",
      },
      base: {
        table: "Table",
        board: "Board",
        gallery: "Gallery",
        timeline: "Timeline",
        addRowInline: "New",
        addRow: "Add row",
        runAgentColumn: "Run Agent",
        runningAgentColumn: "Running…",
        agentRanToast: "Ran agent column on {n} row(s)",
        filterPlaceholder: "Filter rows…",
        empty: "No rows yet",
        rowsCount: "{n} rows",
        uncategorized: "Uncategorized",
        addSummary: "Add summary",
        summary: {
          count: "Count",
          countEmpty: "Empty",
          countFilled: "Filled",
          percentFilled: "% Filled",
          unique: "Unique",
          sum: "Sum",
          avg: "Avg",
          min: "Min",
          max: "Max",
        },
        drawerLayout: "Switch to {mode}",
        deleteRowAsk: "Delete row “{title}”?",
        deleteRowPlain: "All its cells are deleted with it.",
        deleteRowConfirm: "Its page is deleted with it.",
        createOption: "Create option “{value}”",
        clearValue: "Clear",
        drawerSide: "Side Drawer",
        drawerModal: "Center Modal",
        drawerFull: "Full Page",
        promoteToTree: "Show in page tree",
        hideFromTree: "Hide from page tree",
        addColumn: "Add column",
        addOption: "Add option",
        addOptionPlaceholder: "New option, press Enter",
        columnName: "Column name",
        columnKind: "Column type",
        columnDesc: "Description",
        requiredField: "Required",
        uniqueField: "Unique",
        allowCreateOption: "Allow creating options",
        deleteColumnAsk: "Delete column “{name}”?",
        deleteColumnDetail: "Its value in every row is deleted with it.",
        deleteColumn: "Delete column",
        deleteRow: "Delete row",
        requiredHint: "Every row must fill this field",
        uniqueHint: "No two rows may share a value",
        allowCreateHint: "Typing a new value adds an option; unchecked limits cells to existing options",
        kindChangeWarning: "Changing from {from} to {to} converts existing values; values that cannot convert are cleared.",
        confirmKindChange: "Confirm type change",
        colMenu: {
          sortAsc: "Sort ascending",
          sortDesc: "Sort descending",
          group: "Group by this field",
          hide: "Hide field",
          freeze: "Freeze column",
          unfreeze: "Unfreeze",
          edit: "Edit field…",
        },
        constraintsTitle: "Constraints",
        minValue: "Min value",
        maxValue: "Max value",
        pattern: "Regex pattern",
        formulaPlaceholder: "e.g. {Price} * {Qty}",
        agentPrompt: "Agent prompt template",
        optionsList: "Options",
        toolbarFilter: "Filter",
        filterSummary: "Filter · {n}",
        sortSummary: "Sort · {field} {dir}",
        sortCount: "Sort · {n}",
        sortAsc: "ascending",
        sortDesc: "descending",
        groupSummary: "Group · {field}",
        toolbarSort: "Sort",
        toolbarGroup: "Group",
        toolbarFields: "Fields",
        rowHeight: "Row height",
        rowHeightCompact: "Compact",
        rowHeightDefault: "Default",
        rowHeightComfortable: "Comfortable",
        toolbarSearch: "Search",
        addView: "New view",
        addFilterRule: "Add condition",
        addSortRule: "Add sort",
        conjunctionAnd: "And",
        conjunctionOr: "Or",
        hideEmptyGroups: "Hide empty groups",
        showEmptyFields: "Show empty fields",
        ascending: "Ascending",
        descending: "Descending",
        noSorts: "No sort rules yet",
        noFilters: "No filters active",
        gallerySettings: "Gallery Shelf",
        coverColumn: "Cover column",
        aspectRatio: "Aspect ratio",
        aspect2x3: "2:3 Book Spine",
        aspect16x9: "16:9 Wide Poster",
        aspect1x1: "1:1 Square",
        aspectAuto: "Auto",
        cardFit: "Image fit",
        fitCover: "Cover",
        fitContain: "Contain",
        agentStatus: {
          idle: "Idle",
          queued: "Queued",
          running: "Running",
          working: "Working",
          done: "Done",
          completed: "Completed",
          spawned: "Dispatched",
          failed: "Failed",
          error: "Error",
        },
        kinds: {
          text: "Text",
          number: "Number",
          select: "Select",
          multiSelect: "Multi-select",
          date: "Date",
          checkbox: "Checkbox",
          media: "Media",
          issueRef: "Issue",
          agentRef: "Agent",
          agentAction: "Agent Action",
          noteRef: "Note",
          formula: "Formula",
          rating: "Rating",
          progress: "Progress",
          url: "URL",
          compare: "Compare",
        },
        ratingStar: "{n} stars",
        editValue: "Edit",
      },
      media: {
        storyboard: "Storyboard",
        motion: "Motion",
        grid: "Grid",
        animatic: "Animatic",
        loop: "Loop",
        shot: "Shot",
        transcriptPreview: "Transcript",
        videoPreview: "Preview",
      },
      annotation: {
        show: "Show pins",
        hide: "Hide pins",
        unresolvedOnly: "Open only",
        addMode: "Annotate",
        addModeHint: "Click or drag on image to place an annotation",
        openCount: "{open}/{total} open",
        defaultTitle: "Finding #{n}",
        titlePlaceholder: "Annotation title…",
        bodyPlaceholder: "Review note or expected fix…",
        resolve: "Resolve",
        reopen: "Reopen",
        edit: "Edit annotation",
        save: "Done",
        delete: "Delete annotation",
        createIssue: "Create Issue",
        openIssue: "Open Issue",
        jumpToRow: "Review row",
        jumpToPin: "Pin #{n}",
        zoom: "Inspect in Lightbox",
        severity: { p0: "P0", p1: "P1", p2: "P2", ux: "UX" },
        status: { open: "Open", resolved: "Resolved" },
      },
      files: { codeMode: "Code", htmlPreviewMode: "Preview" },
      issue: { linkPlaceholder: "Search notes…", new: "New note" },
      blocks: { saved: "All saved", user: "You", start: "Start writing here…" },
      canvas: { label: "Open note", close: "Close", openPage: "Open note page" },
      suggestions: {
        title: "Suggestions ({n})",
        you: "You",
        agentSession: "An agent session",
        by: "From {name}",
        accept: "Accept",
        delete: "Delete this block",
      },
      types: { doc: "Block Doc", base: "Base", canvas: "Canvas", media: "Media" },
      timeline: {
        title: "Version history",
        savedVersions: "Saved versions",
        commits: "Changes",
        loading: "Loading history…",
        empty: "No history commits yet",
        backToLive: "Back to live",
        previewBanner: "Read-only history preview · {summary}",
        versionBanner: "Viewing version {version} (read-only){note}",
        turn: "Turn {n}",
        restore: "Restore",
        restored: "Restored to selected commit",
        fork: "Fork",
        forkTitle: "{title} (Fork)",
        forked: "Forked as “{title}”",
        undoTurn: "Undo this turn",
        undoneOrigin: "Undid edits from this origin",
        compact: "Compact",
        compacted: "Compacted history snapshot",
      },
      edit: { save: "Save as a new version", saved: "Saved as version {version}" },
      whiteboard: {
        pan: "Pan",
        select: "Select",
        rect: "Rectangle",
        sticky: "Sticky note",
        card: "Card",
        diamond: "Diamond",
        text: "Text",
        container: "Container",
        pen: "Pen",
        sticker: "Sticker",
        arrow: "Arrow",
        timeline: "Timeline",
        undo: "Undo",
        redo: "Redo",
        duplicate: "Duplicate",
        chatWithOrchestrator: "Ask Assistant",
        templateTimeline: "Timeline template",
        templateArchitecture: "Architecture template",
        inspector: "Inspector",
        label: "Title / Label",
        body: "Body",
        noSticker: "None",
        save: "Save",
        entryJson: "Entry JSON",
        saveJson: "Save JSON",
        exportedSvg: "Exported SVG",
        exportedPng: "Exported PNG",
        exportedJson: "Exported JSON",
        exportedJsonCanvas: "Exported JSON Canvas",
        deleteSelected: "Delete selected",
        zoomIn: "Zoom in",
        zoomOut: "Zoom out",
        fitView: "Fit view",
        elements: "{n} elements",
        emptyHint: "Place cards, timelines, connectors, and stickers from the bottom bar, or start from a template",
        fillDefault: "Default",
        fillSun: "Sun",
        fillPeach: "Peach",
        fillLeaf: "Leaf",
        fillWater: "Water",
        fillLavender: "Lavender",
        fillBerry: "Berry",
        fillSide: "Neutral",
        curveSmooth: "Smooth",
        curveOrthogonal: "Orthogonal",
        curveStraight: "Straight",
        styleSolid: "Solid",
        styleDashed: "Dashed",
        meeting: {
          toggle: "Meeting",
          exit: "End meeting",
          statusListening: "Listening",
          statusMuted: "Muted",
          agentsCount: "{n} teammates active",
          wrapUp: "Wrap up",
          wrappingUp: "Wrapping up…",
          wrapUpDone: "Archived minutes “{title}”",
          wrapUpDoneWithIssues: "Archived “{title}” and created {n} issues",
          openMinutes: "Open minutes",
          demoPlay: "Play demo",
          demoPause: "Pause",
          demoResume: "Resume",
          demoStop: "Stop",
          transcriptTitle: "Live transcript",
          transcriptAct: "Act {act} · {title}",
          trajectoryButton: "Trajectory",
          liveAssistant: "Live assistant",
          trajectoryEmpty: "Start MOSS Live to see live speech turns and tool trajectories here.",
          demo: {
            hostName: "Host",
            act1: "Incident & Goals",
            act2: "Plan A Architecture",
            act3: "Pushback & Risks",
            act4: "Decision & Assignees",
            act5: "War-Room Overview",
            s1Text: "Morning everyone. Last night's peak hit 3.8% spurious 401 logouts with token refresh P99 stuck at 480ms.",
            s1Status: "Logging incident metrics…",
            s1Title: "Incident: 3.8% 401 logout spike",
            s1Body: "Peak refresh P99 hit 480ms, triggering retry storms",
            s2Text: "Pinning our targets on the left: P99 under 60ms at 12k req/s, zero changes to legacy Session Cookies.",
            s2Status: "Adding targets & scope…",
            s2Title: "Target: P99 < 60ms · 12k req/s",
            s2Body: "Zero spurious logouts; legacy cookies untouched",
            s3Text: "Sketching Plan A entry: Desktop/Mobile SDK -> API Gateway -> single-flight KeyLock coalescing per user.",
            s3Status: "Drawing Gateway & KeyLock…",
            nClient: "Desktop / Mobile SDK",
            nClientBody: "Auto-refresh & request queue",
            nGw: "API Gateway",
            nGwBody: "JWT verify + 401 intercept",
            nLock: "KeyLock Coalescer",
            nLockBody: "Single-flight refresh per user",
            nIdp: "OAuth IdP Service",
            nIdpBody: "Issue fresh Access / Refresh",
            nQueue: "Async Task Queue",
            nQueueBody: "Decouple audit & webhooks",
            nStore: "Redis / SQLite Store",
            nStoreBody: "Token state & idempotency",
            eClientGw: "HTTPS Auth",
            eGwLock: "401 expired",
            eLockIdp: "Single-flight",
            eIdpStore: "Persist token",
            eGwQueue: "Async fan-out",
            eQueueStore: "Idempotent write",
            s4Text: "Downstream connects to OAuth IdP and Redis, while slow audit and webhook work branches into the async queue.",
            s4Status: "Connecting IdP, store & queue…",
            s5Text: "Hold on—I push back on plain KeyLock! A 5s IdP hiccup will stall gateway pools, and legacy clients will hit replay 401s.",
            s5Status: "Flagging deadlock & replay risks…",
            s5Title: "Risk: KeyLock 2.5s shard timeout",
            s5Body: "Fail fast so IdP jitter never stalls gateway pools",
            s5Title2: "Risk: Legacy concurrent replay",
            s5Body2: "Keep a 15s dual-token grace window before revocation",
            s5Title3: "Risk: Async queue backpressure",
            s5Body3: "Alert and shed load above 50k queued tasks",
            s6Text: "Fair pushback—locked on Plan B: KeyLock + 2.5s timeout + 15s grace window. MOSS Live, assign leads and dates.",
            s6Status: "Capturing decisions & assignees…",
            s6Dec: "Plan B: KeyLock + 15s grace",
            s6DecBody: "2.5s shard timeout keeps main path P99 at 45ms",
            s6Todo1: "Build gateway KeyLock middleware",
            s6Todo1Body: "@Antigravity · Wed · 2.5s timeout + concurrency tests",
            s6Todo2: "Run 12k req/s grace-window load test",
            s6Todo2Body: "@Claude Code · Thu · verify zero spurious 401s",
            s6Todo3: "Wire 50k queue backpressure alerts",
            s6Todo3Body: "@SRE · Fri · includes fast-path circuit breaker",
            s7Text: "Converged! Organizing all 20+ elements into the 4-zone Architecture War Room and zooming out for the full picture.",
            s7Status: "Organizing into War Room zones…",
            s8Text: "Review complete! Toggle Sketch in the top-right HUD or click Wrap up to archive minutes and 3 tracked issues.",
          },
          templates: {
            button: "Templates",
            title: "Meeting templates",
            subtitle: "Lay out structured zones before a call, or organize a freeform board after",
            apply: "Apply",
            organize: "Organize",
            appliedToast: "Applied “{name}” template ({n} zones)",
            organizedToast: "Organized {n} elements into “{name}”",
            emptyStarterTitle: "Start with a meeting template",
            emptyStarterHint: "Lay out four structured zones right away, or organize scattered notes anytime",
            architecture: { name: "Architecture War Room", desc: "Goals & Scope · System Flow · Risks & Trade-offs · Actions" },
            kickoff: { name: "Product Kickoff", desc: "Pain & Goals · User Journey · Visuals · Decisions & Plan" },
            brainstorm: { name: "Brainstorm & Cluster", desc: "Ideas · Clusters · Constraints · Shortlist" },
            retro: { name: "Sailboat Retro", desc: "Wind (Wins) · Anchor (Blockers) · Reefs (Risks) · Next" },
          },
        },
      },
      standalone: { missing: "This note was deleted, or there is no such note.", version: "v{version}", live: "Live" },
      applet: {
        button: "Install as App",
        badgeInstalled: "Installed",
        modalTitle: "Local Desktop App",
        subtitle: "Install this note as a standalone Mac app you can launch from Spotlight or the Dock.",
        appNameLabel: "App Name",
        appNamePlaceholder: "Enter app display name",
        alwaysOnTopLabel: "Always on Top",
        alwaysOnTopHint: "Keep the standalone applet window floating above other windows.",
        statusInstalled: "Installed",
        statusNotInstalled: "Not installed",
        bundlePathLabel: "Bundle Path",
        bundleIdLabel: "Bundle ID",
        install: "Install App",
        reinstall: "Update & Reinstall",
        installing: "Installing…",
        open: "Open App",
        openApp: "Open Standalone App",
        manageApp: "Manage App",
        uninstall: "Uninstall",
        installedToast: "Installed “{name}.app”",
        uninstalledToast: "Uninstalled “{name}.app”",
        openedToast: "Opening “{name}.app”",
        nameRequired: "Enter an app name first",
        unavailable: "Local desktop app installation is unavailable in this host",
      },
      cover: {
        add: "Add Cover",
        change: "Change Cover",
        reposition: "Reposition",
        repositionDone: "Save Focus",
        remove: "Remove",
        presets: "Papertrails Presets",
        presetMorning: "Valley Morning",
        presetDay: "Sunny Farm",
        presetEvening: "Evening Glow",
        presetNight: "Night Valley",
        presetPaper: "Paper Fibre",
        upload: "Upload Image",
        fromLibrary: "Media Library",
        fromAi: "AI Generate",
        saved: "Cover updated",
        removed: "Cover removed",
      },
      aiImage: {
        title: "AI Image Studio",
        promptPlaceholder: "Describe composition, palette, and details…",
        generate: "Generate",
        generating: "Generating in background — keep writing…",
        queued: "Queued for image generation…",
        failed: "Generation failed",
        cancel: "Cancel",
        retry: "Retry",
        importBlock: "Import to Note",
        setAsCover: "Set as Cover",
        autoImport: "Auto-import",
        dismiss: "Dismiss",
        imported: "Imported into note assets",
      },
      export: {
        pdfDoc: "Export PDF (Document)",
        pdfSlides: "Export PDF (Slides)",
        html: "Export HTML",
        markdown: "Export Markdown",
        longPng: "Export Long PNG",
        printReady: "Opened in your browser: choose “Save as PDF” in the print dialog",
        pngReady: "Exported PNG snapshot",
        htmlReady: "Exported HTML",
      },
      svgStage: {
        titlePlaceholder: "Stage title (optional)",
        allSteps: "Overview",
        stepLabel: "Step {step}",
        stepPrefix: "Step {step}: {title}",
        selectNodeHint: "Click a node or pick a walkthrough step to inspect details",
        editSource: "Edit Source",
        done: "Done",
        svgLabel: "SVG Markup",
        widgetLabel: "Linked Widget Spec",
        linkedControl: "Linked State",
      },
      embed: {
        facadeNotice: "Press to load the player; nothing loads until then",
        loadPlayer: "Load Player",
        unloadPlayer: "Unload Player",
        openExternal: "Open Link",
        refreshMeta: "Refresh Metadata",
        loadingMeta: "Fetching link metadata…",
        upgradeCard: "Rich Card",
        upgradePlayer: "Embed Player",
        keepLink: "Keep Link",
        pasteHint: "External URL detected — convert to a rich embed?",
      },
      dolly: {
        titlePlaceholder: "Motion scene title (optional)",
        play: "Play",
        pause: "Pause",
        replay: "Replay",
        loop: "Loop",
        timeReadout: "{current}s / {total}s",
        editScene: "Edit Scene",
        done: "Done",
        templateFlow: "Flow Pulse",
        templateSpring: "Spring Cards",
        templateSvgDraw: "SVG Stroke Draw",
        invalidScene: "Only 2D + SVG subset is supported; 3D and Metal constructs are blocked",
      },
      widget: {
        modePreview: "Preview",
        modeSource: "Source",
        modeState: "State",
        resetState: "Reset State",
        askAgentFix: "Ask Agent to Fix",
        faultTitle: "Widget Isolated Safely",
        timeoutError: "Execution timed out (exceeded 25ms CPU budget)",
        oomError: "Memory limit exceeded (16MiB sandbox cap)",
        emptySource: "Export a render(state, ctx) function returning vv.ui nodes",
        stateEmpty: "No collaborative state keys yet",
        saveSource: "Apply Source",
      },
      fallback: { title: "Section isolated after a render error", retry: "Retry" },
      compareReview: {
        title: "Review",
        modes: { side: "Side by side", slider: "Slider", toggle: "Hold to toggle", diff: "Difference" },
        before: "Before",
        after: "After",
        noBefore: "No before shot yet",
        noShots: "This row has no compare shots yet",
        holdHint: "Hold the image or Space to see before",
        changed: "{pct}% changed",
        sizes: "Before {bw}×{bh} · After {aw}×{ah}",
        diffUnavailable: "Cannot compute the difference: {reason}",
        pass: "Pass",
        fail: "Fail",
        note: "Write evidence",
        notePlaceholder: "Evidence: what you saw and how you checked",
        finding: "Log a finding",
        findingPlaceholder: "Finding: what is wrong",
        save: "Save",
        prev: "Previous row",
        next: "Next row",
        close: "Close",
        zoomIn: "Zoom in",
        zoomOut: "Zoom out",
        counter: "{n} / {total}",
        keys: "J/K or arrow keys for rows · 1–4 modes · P pass · F fail · N evidence · A finding · Esc close",
        drawHint: "Draw a box on the after shot",
        start: "Start review",
        shots: "{n} compare groups",
      },
    },
    "web.orchestrator": {
      looks: {
        farmer: { name: "Young farmer", blurb: "Straw hat and overalls, always smiling." },
        foreman: { name: "Foreman", blurb: "Hard hat and safety vest, walkie-talkie always on, there at a call." },
        auntie: { name: "Farm auntie", blurb: "Headscarf and apron, every plot's work in her notebook." },
        grandpa: { name: "Old hand", blurb: "White beard, a lifetime of farming, never in a hurry." },
        gardener: { name: "Gardener", blurb: "A flower in a wide straw hat, shears in the apron pocket." },
        robot: { name: "Robot butler", blurb: "A round farm robot whose face screen smiles." },
      },
      orchestrator: {
        tab: { memory: "Memory", voice: "Voice" },
        all: "All profiles",
        title: "Assistant",
        intro: "The assistant is not a helper: it hears what you want done, sends helpers to do it, watches progress and passes on results.",
        profile: "Edit its profile",
        runsLink: "View runs",
        tabs: "The assistant's",
        heard: "Heard",
        quiet: "The assistant has not spoken yet.",
        trajectory: "Each of the assistant's rounds",
        about:
          'What it heard, every tool it called (click a row for the arguments and the result), what it said. Newest at the bottom; the last 1000 steps are kept. When a round went wrong, click "This round went wrong" on what it heard, write what it should have done, and it is kept as an eval.',
      },
      approval: {
        title: "Tool calls awaiting approval",
        allow: "Allow this call",
        deny: "Deny this call",
        unavailable: "Could not load pending tool calls: {why}",
        retry: "Retry",
      },
    },
    "web.provider": {
      speechNotice: "Generate single-speaker audio (WAV/MP3, non-streaming) in Library; saving does not run generation.",
      title: "Models & Model Policy",
      intro: "Assign primary models and fallback chains per scene from verified providers only.",
      words: "provider DeepSeek MiniMax MOSS OpenAI Anthropic API key verify fetch capability policy fallback",
      understandingNotice: "Analyze images or videos from Library after explicit upload confirmation; saving does not run inference.",
      imageNotice: "Submit image generation tasks from Library Images; saving does not generate an image.",
      add: "Configure provider",
      reload: "Reload",
      reloadAsk: "Discard unsaved changes and load the latest settings?",
      console: "Platform console",
      empty: "No provider can chat yet. Add an API key under Model Providers first.",
      emptyCta: "Go to Model Providers",
      emptyScene: "No {capability} model yet",
      manageProviders: "Manage providers",
      name: "Name",
      enabled: "Enabled",
      remove: "Clear credentials",
      removeAsk: "Clear credentials for this provider? Saving applies the change and requires unbinding its scenes first.",
      discover: "Verify & Fetch Models",
      verifying: "Verifying…",
      verifiedBadge: "Connected · {n} models",
      failedBadge: "Connection failed",
      unverifiedBadge: "Unverified",
      notConfiguredBadge: "Not configured",
      fromConfigBadge: "From startup config",
      baseUrl: "Custom Base URL (optional)",
      baseUrlToggle: "Base URL settings",
      baseUrlPlaceholder: "Default: {url}",
      discoveredModels: "Available models ({n})",
      saveAndVerify: "Save & Verify",
      saveFirst: "Save changes before fetching available models.",
      discoveryHint: "Checks connectivity and fetches the model catalog only; no inference is run.",
      noModels: "This provider returned an empty model catalog.",
      unbound: "Not in use",
      liveHint: "Used for realtime voice calls and interactive sessions.",
      polishHint: "Used after voice dictation to restore punctuation and clean up phrasing.",
      orchestratorHint: "Used by the assistant for chat, triage, and channel coordination.",
      transcriptionHint: "Used for Composer ASR voice dictation and audio transcription.",
      bindingHint:
        "Unbind scenes and fallbacks before disabling or clearing a provider's key. In-flight requests keep their starting configuration; new requests use updated settings.",
      manage: "Manage providers",
      connections: "Provider Credentials",
      uses: "Per-Scene Model Policy",
      usesIntro: "Select only from models discovered from configured providers with matching capabilities, and optionally add ordered fallbacks.",
      groupChat: "Chat & Text",
      groupImage: "Vision & Image",
      groupVoice: "Voice & Dictation",
      groupLive: "Realtime",
      fallbackTitle: "Fallback chain",
      addFallback: "Add fallback",
      removeFallback: "Remove fallback",
      moveFallbackUp: "Move up",
      moveFallbackDown: "Move down",
      fallbackEmpty: "No fallback models configured",
      fallbackSelect: "Choose fallback model…",
      unverifiedModelTag: "Not in catalog",
      capability: { chat: "Chat", asr: "ASR", tts: "TTS", realtime: "Realtime", vision: "Vision", image: "Image" },
      vendorHint: {
        deepseek: "DeepSeek models for assistant chat, reasoning, and text polish",
        minimax: "MiniMax chat, speech, and multimodal models",
        moss: "MOSS ASR dictation, TTS speech, realtime voice, vision, and image generation",
        kimi: "Kimi (Moonshot) long-context models with built-in web search",
        openrouter: "OpenRouter multi-model router with live :online search",
        qwen: "Alibaba Cloud DashScope Qwen chat and multimodal models",
        zhipu: "Zhipu GLM chat, reasoning, and vision models",
        siliconflow: "SiliconFlow high-speed open-weight inference gateway",
        doubao: "ByteDance Doubao (Volcengine Ark) chat and vision models",
        openai: "OpenAI GPT, Whisper, TTS, and image models",
        anthropic: "Anthropic Claude chat and vision models",
        gemini: "Google Gemini models with native reasoning and Search Grounding",
        grok: "xAI Grok chat and reasoning models",
        custom: "Any custom or proxy OpenAI-compatible Chat Completions endpoint",
      },
      addConnection: "Add connection",
      removeConnection: "Remove connection",
      connectionName: "Connection name",
      connectionNamePlaceholder: "e.g. Primary or Custom gateway",
      webSearchToggle: "Native search",
      webSearchHint: "Enable provider-native web search for this scene (DeepSeek / Kimi / OpenRouter / Gemini)",
      searchSectionTitle: "Deep Search",
      searchSectionIntro: "Search service for agent web research; without a key it falls back to a keyless public search.",
      searchEngineLabel: "Search service",
      searchBaseUrl: "Self-hosted or custom endpoint URL",
      searchEngine: {
        auto: "Auto-select configured search service",
        tavily: "Tavily Web Search",
        exa: "Exa Semantic Search",
        brave: "Brave Web Search",
        bocha: "Bocha Web Search (CN optimized)",
        searxng: "SearXNG Self-Hosted",
      },
      use: {
        orchestrator: "Assistant chat",
        polish: "Text polish",
        image: "Image generation",
        understanding: "Media understanding",
        speech: "Speech (TTS)",
        speakers: "Dialogue",
        voiceDesign: "Voice design",
        transcription: "Dictation (ASR)",
        live: "Realtime voice",
        vision: "Live vision",
      },
      connectionFor: "Provider for {use}",
      modelFor: "Model for {use}",
      openSpeechShort: "Open",
      adapted: "Discovered models",
      addProvider: "Add a provider",
      connect: "Connect",
      scenesLater: "Scenes you can route once a provider is added",
      listSeparator: ", ",
      speakersHint: "Multi-voice dialogue for podcast-style summaries and read-alouds.",
      voiceDesignHint: "Create a new voice from a one-line description.",
      sceneGroupTitle: "{group} · {capabilities}",
      addProviderFirst: "Add a provider first",
      verifyNeedsKey: "Enter an API key to verify",
      visionHint: "Understands camera and screen during live calls.",
      apiKey: "API key",
      verifyToPick: "Verify a provider and fetch its models to pick a model for each scene",
      keyFromConfig: "From startup {hint}; type to override",
      keyFromConfigNoHint: "From startup; type to override",
    },
    "web.remote": {
      title: "Remote Access",
      subtitle: "View and control VibeValley on this Mac from your phone directly over the same Wi-Fi LAN, or over optional Tailscale WAN.",
      toggle: { enable: "Enable remote access", disable: "Disable remote access", enabled: "Enabled", disabled: "Disabled" },
      mode: {
        label: "Connection mode",
        lan: "LAN direct",
        tailscale: "Tailscale WAN",
        lanHint: "Connect phones on the same Wi-Fi directly without Tailscale",
        tailscaleHint: "Connect from outside your local network over encrypted Tailscale WAN",
      },
      lan: {
        label: "LAN direct (same Wi-Fi)",
        hint: "No Tailscale required; auto-detects this Mac's non-loopback LAN IPv4",
        ready: "LAN ready",
        active: "Active",
        unavailable: "No LAN IPv4",
      },
      tailscale: {
        online: "Tailscale online",
        offline: "Tailscale offline",
        ip: "Tailscale WAN (optional)",
        optionalHint: "Optional WAN enhancement; LAN direct works even without Tailscale",
        url: "Access URL",
      },
      pair: {
        action: "Pair new device",
        qrHint: "Scan the QR code on your phone, or enter the address and pairing code",
        code: "Pairing code",
        expires: "Expires at {time}",
        copy: "Copy pairing link",
        copied: "Copied",
      },
      devices: {
        title: "Paired devices",
        platform: { ios: "iOS", android: "Android", cli: "CLI", machine: "Machine", sandbox: "Sandbox", other: "Other" },
        lastSeen: "Last active: {time}",
        revoke: "Revoke",
        empty: "No paired devices yet.",
      },
      mobile: {
        pairTitle: "Connect to Mac",
        pairSubtitle: "Scan the QR code in Remote Access settings on your Mac, or enter the LAN / Tailscale address and one-time pairing code.",
        urlLabel: "Mac address",
        codeLabel: "Pairing code",
        deviceNameLabel: "Device name",
        pairAction: "Pair & connect",
        pairing: "Pairing…",
        invalidInput: "Enter a valid address, pairing code, and device name.",
      },
      state: {
        connecting: "Connecting…",
        connected: "Connected",
        reconnecting: "Connection lost, reconnecting…",
        unauthorized: "Access revoked or expired. Pair again.",
        offline: "Disconnected",
        disconnect: "Disconnect",
      },
      tabs: { inbox: "Inbox", channels: "Channels", sessions: "Sessions", issues: "Issues" },
      inbox: {
        approve: "Approve",
        deny: "Deny",
        answer: "Answer",
        accept: "Accept",
        reject: "Reject",
        rejectReasonPlaceholder: "Reason for changes…",
        retry: "Retry",
        resume: "Resume",
        empty: "Inbox is clear. Nothing needs your attention.",
      },
      channel: { replyPlaceholder: "Write a reply…", send: "Send", empty: "No messages in this channel yet." },
      session: {
        promptPlaceholder: "Send instructions to this helper…",
        send: "Send",
        stop: "Stop",
        events: "Trajectory",
        empty: "No active helpers right now.",
      },
      issue: { comment: "Comment", approve: "Approve", changes: "Request changes", status: "Status", empty: "No matching issues." },
      controlPlane: {
        title: "Control plane connection",
        subtitle: "Choose whether this Mac runs an embedded local server or connects to a remote control plane.",
        modeLabel: "Connection mode",
        mode: { embedded: "Local embedded", remote: "Remote control plane" },
        envOverride: "Environment override",
        switchAction: "Connect to remote",
        changeAction: "Change remote",
        resetAction: "Reset to local",
        methodLabel: "Authentication method",
        method: { pair: "Pairing code", token: "Bearer token" },
        urlLabel: "Control plane URL",
        urlPlaceholder: "https://hub.tailnet.ts.net:8791",
        codeLabel: "Pairing code",
        codePlaceholder: "6-character code",
        tokenLabel: "Bearer token",
        tokenPlaceholder: "vv_dev_…",
        labelField: "Label (optional)",
        labelPlaceholder: "Studio Hub",
        save: "Save connection",
        cancel: "Cancel",
        restartToRemote: "Remote target {url} saved. Restart VibeValley to switch connections.",
        restartToEmbedded: "Switched back to local embedded mode. Restart VibeValley to apply.",
        tokenHint: "Token {hint}",
      },
    },
    "web.repo": {
      list: "Repos",
      add: "New repo",
      openWorkspace: "Open in workspace",
      repos: "Code bases",
      all: "All",
      allLine: "An overview of every repo",
      selectPrompt: "Select a repository from the list to inspect its health, languages, and commit history.",
      notGit: "Not a git repository yet",
      finding: "Looking…",
      none: "No repos in your projects yet. Press New repo to add one, or download one from GitHub.",
      copied: "Copied: {path}",
      notCopied: "Cannot copy: select the path and copy it yourself.",
      recency: {
        label: "Last commit: {label}",
        never: "No commits yet",
        day: "Committed in the last day",
        week: "Committed in the last week",
        month: "Committed in the last month",
        quarter: "Committed in the last three months",
        older: "No commits for three months",
      },
      firstCommit: "First commit",
      noCommits: "No commits yet",
      commitCount: "Commits",
      commits: "{n} commits",
      code: "Code",
      lines: "{n} lines",
      uncounted: "Not counted",
      languages: "Languages",
      kinds: "{n}",
      copyPath: "Copy the path",
      counting: "Counting…",
      recount: "Count again",
      countedAgo: "counted {ago}",
      whatLanguages: "Languages used",
      byLines: "By lines, blank lines left out",
      linesAndFiles: "{lines} lines · {files} files",
      empty: "No code that can be counted yet.",
      level: { "0": "none", "1": "a few", "2": "some", "3": "many", "4": "the most" },
      year: "The past year · a cell a day, fuller with more commits",
      dayCommits: "{n} commits, {level}",
      noCommitsThatDay: "no commits",
      busiest: "Busiest day: {day}, {n} commits",
      calendar: "Commit calendar",
      inYear: "In a year",
      daysWorked: "Days with commits",
      days: "{n, plural, one {# day} other {# days}}",
      longest: "Longest streak",
      current: "Current streak",
      yearLabel: "{commits} commits in the past year, on {days} days",
      readingCommits: "Reading commits",
      rows: { "0": "", "1": "Mon", "2": "", "3": "Wed", "4": "", "5": "Fri", "6": "" },
      fewer: "Less",
      more: "More",
      who: "Who worked here",
      whoWhen: "Commits in the past year",
      times: "{n}",
      rest: "{people} more, {commits} in all.",
      how: "How",
      fresh: "Start empty",
      github: "Visit a neighbor",
      githubAddress: "GitHub address",
      githubHint: "A public repository's home page. Once downloaded, you can see the repo and set helpers on it.",
      name: "Repo name",
      nameHint: "Kept in the projects folder; a repo of the same name is never overwritten.",
      nameExample: "such as raft-source",
      downloading: "Downloading the repository… a big one takes longer, up to 3 minutes.",
      making: "Creating…",
      cancel: "Cancel",
      busy: "Working…",
      download: "Download to projects",
      create: "Create the repo",
      otherLang: "Other",
      mountLocal: "Mount local repo",
      local: "Local folder",
      localPath: "Folder path",
      localPathHint: "Mount an existing Git repository from anywhere on disk without moving or copying its files.",
      localPathPlaceholder: "/Users/name/projects/my-repo",
      pickFolder: "Choose folder",
      mount: "Mount repository",
      mounting: "Mounting…",
      initGit: "Initialize Git repository if needed",
      initGitHint: "Creates an initial Git commit if the chosen folder is not yet tracked by Git.",
      nameOptionalHint: "Optional. Defaults to the folder name and appends a suffix if that name is already taken.",
      badgeManaged: "Project",
      badgeLocal: "Local mount",
      unmount: "Unmount",
      unmounting: "Unmounting…",
      unmounted: "Unmounted {name} (files on disk were kept)",
      unmountTip: "Stop managing this external folder in VibeValley without deleting files on disk",
      health: {
        title: "Health",
        open: "Open",
        inProgress: "Working",
        inReview: "Review",
        blocked: "Blocked",
        stuck: "Stuck",
        asking: "Asking",
        failedChecks: "Failed checks",
        showIssues: "{label}: {n}. Show this repository’s issues",
        overdue: "Overdue",
      },
    },
    "web.runtime": {
      capability: {
        listModels: "Model list",
        accountUsage: "Account usage",
        checkUpdate: "Update check",
        upgrade: "Upgrade",
        skills: "Skill list",
        mcpServers: "MCP list",
        tools: "Tool list",
        compact: "Manual compaction",
        codeMode: "CodeMode scripts",
      },
      available: "Ready",
      disabled: "disabled",
      unsupported: "unsupported",
      notFound: "not found",
      checking: "checking…",
      noRuntimes: "The environments could not be read: ",
      usedBy: " · {n} agents",
      reading: "Reading…",
      unsupportedWhy: "Unsupported: {why}",
      checkedAt: "checked at {clock}",
      recheck: "Check again",
      account: "Account",
      skills: "Skills",
      mcp: "MCP servers",
      tools: "Tools",
      agents: "Agents using it",
      makeAgent: "Make a new agent with it",
      noneYet: "None yet.",
      afterInstall: "Readable once it is installed.",
      noUsage: "This environment does not report account usage.",
      signedOut: "Not signed in. Run {runtime} on this computer and sign in once.",
      unreadable: "Cannot be read: {why}",
      balance:
        "{enough, select, true {Pay as you go: this is the {provider} account's balance.} other {Pay as you go: this is the {provider} account's balance, and it is running out.}}",
      subscription: "Plan: {tier}",
      usedAndLeft: "{used}% used · {left}% left",
      windowUsedAndLeft: "{label}: {used}% used · {left}% left",
      resets: "resets {moment}",
      can: "What it can do",
      steer: "Takes words while it works (steer)",
      noSteer: "Cannot be interrupted while it works: words queue after the round",
      inProcess: "· Runs inside the server process (Node SDK)",
      ownProcess: "· Runs as its own command-line process",
      refused: "Session options it refuses",
      acceptsAll: "Accepts them all.",
      queries: "Supported queries",
      noEffort: "This model has no effort levels.",
      settings: "Settings",
      discard: "Discard",
      save: "Save",
      enabled: "Enable environment",
      enabledHint: "Disabled, teammates using it cannot be dispatched.",
      binPath: "Command path",
      binPathHint: "Executable path; leave empty to search PATH.",
      binPathResolved: "Resolved: {path} · Leave empty to search PATH.",
      auto: "Find it",
      defaultModel: "Default model",
      defaultModelHint: "Used when an agent names no model.",
      ownDefault: "The environment's own default",
      defaultEffort: "Default effort",
      default: "Default",
      maxWorking: "At most at once",
      maxWorkingHint:
        "How many helpers using it may work at once, useful when the provider limits concurrency. At the limit, new work waits until one finishes. Empty, only VibeValley's overall limit applies (6 tickets at once).",
      noLimit: "No separate limit",
      budget: "Daily budget (¥)",
      budgetLabel: "Daily budget",
      budgetHint:
        "{pi, select, true {Spent {spent} today (estimated from pi's price list). At the budget no new work is sent; work under way finishes. Empty sets no limit.} other {Spent {spent} today (estimated from the model's price list). At the budget no new work is sent; work under way finishes. Empty sets no limit.}}",
      unlimited: "No limit",
      env: "Environment variables",
      envHint: "Added to every session of this environment; the agent's own environment variables win.",
      models: "Models",
      modelCount: "{n}",
      noModels: "This environment does not report its models.",
      effort: "Effort",
      unreported: "Not reported by this environment.",
      none: "None.",
      library: {
        book: "Skill book",
        search: "Search skills",
        searchHint: "Search names, descriptions, environments…",
        noRuntimes: "The environments could not be read: ",
        installed: "Installed on this computer · {count}",
        noneReported: "The machines have not reported their skills yet (or are still being read).",
        noMatch: "Nothing matches.",
        own: "Written by you · {count}",
        newSkill: "New skill",
        noSkills: "No skills yet: write one of VibeValley's own, or install some in an environment and come back.",
        builtIn: "Ships with VibeValley · {count}",
        builtInNote:
          "A skill that ships with VibeValley: it is updated with VibeValley and can't be changed or deleted here. Tick it on a profile's Skills tab and the helper's prompt carries it; to work another way, make a skill of your own.",
        builtInTag: "Built in",
        installedNote:
          "A skill installed in an environment: helpers using that environment load it when needed, no need to tick it in a profile. To change it, edit its file.",
        where: "Environments that have it",
        inUse: "{n} agents use it; deleting it takes it off them.",
        removeIt: "Delete it?",
        name: "Name",
        nameLabel: "Skill name",
        nameHint: "Such as: write the test first",
        when: "When to use it",
        whenHint: "A sentence. An environment that loads skills when needed reads this first, then decides whether to read the body.",
        description: "Skill description",
        descriptionHint: "Before changing behavior, add a test that fails.",
        body: "Body",
        bodyHint: "Written as instructions for an agent (the body of SKILL.md).",
        bodyExample: "Before changing any behavior, write a test that reproduces the problem…",
        who: "Used by",
        nobody: "No agent carries this skill yet. Tick it on an agent's Skills tab.",
      },
      quota: {
        session: "This session",
        weekly: "This week's allowance",
        week: "This week ({models})",
        allModels: "all models",
        oauthApps: "OAuth apps",
        oneWeek: "· a week",
        unreported: "reports no allowance",
        signedOut: "Not signed in",
      },
      spentToday: "Helpers spent about {spent} today, with no daily budget.",
      spentTodayBudget: "Helpers spent about {spent} today, against a daily budget of {budget}.",
      signInTerminal: "Open a terminal to sign in",
      machines: {
        title: "Execution machines",
        kind: { local: "Local", remote: "Remote", sandbox: "Ephemeral sandbox" },
        platform: { macos: "macOS", linux: "Linux", container: "Container", other: "Other" },
        status: { online: "Online", offline: "Offline", draining: "Draining" },
        machineId: "Machine ID",
        installedCount: "Installed",
        lastSeen: "Last seen",
      },
      sidebarToggle: "Toggle environments sidebar",
      refreshAll: "Refresh machines and environments",
      inspectorTitle: "Machine & Inspector",
      inspectorShow: "Show inspector",
      inspectorHide: "Hide inspector",
      noneInstalled: "No installed coding environments found",
      noneInstalledHint: "Install a coding environment on this machine or a connected host, then refresh.",
      remoteSummary: "Hosted on {machine} and dispatched remotely.",
      sessions: "Related sessions",
      noSessions: "No active or recent sessions.",
      stats: {
        title: "Recent run summary",
        runs: "Recent runs",
        sessions: "{n, plural, one {# session} other {# sessions}}",
        failureRate: "Failure rate",
        retryRate: "Retry rate",
        failuresDetail: "{failed} failed · {errors} errors",
        retriesDetail: "{retried} sessions · {retries} retries",
        cumulativeSpend: "Cumulative usage",
        empty: "No recent runs recorded for this environment.",
      },
      quickActions: "Quick actions",
      installation: "Installation",
      mcpServer: {
        add: "Add",
        addTitle: "Add MCP server",
        editTitle: "Edit MCP server",
        edit: "Edit {name}",
        remove: "Remove {name}",
        toggle: "Toggle {name}",
        name: "Name",
        nameHint: "Unique server key in the host config, such as github or context7.",
        transport: "Transport",
        command: "Command",
        args: "Arguments",
        argsHint: "Space-separated arguments passed to the command.",
        env: "Environment variables",
        url: "Endpoint URL",
        headers: "HTTP headers",
        enabled: "Enabled",
        disabledTag: "disabled",
        enabledTag: "enabled",
        cancel: "Cancel",
        save: "Save",
        savedToast: "Saved MCP server {name}",
        removedToast: "Removed MCP server {name}",
        toggledToast: "{enabled, select, true {Enabled MCP server {name}} other {Disabled MCP server {name}}}",
      },
      builtInSkills: {
        collector: {
          name: "Collect Assets",
          description: "Search for images, references, and web resources, then save them to the library with source and license details.",
          summary:
            "Use when you need images, design references, or web materials gathered for a task.\n\n- **Search & verify**: Check reliable sources, original pages, and usage licenses.\n- **Save to Library**: Store curated items in the Library with source URLs and attribution.",
        },
        notes: {
          name: "Notes & Bases",
          description: "Create and collaborate on structured documents, multi-dimensional tables, spatial canvases, and media notes.",
          summary:
            "Create and update structured workspace notes.\n\n- **Documents**: Write specs, retrospectives, and reports with charts, KPIs, and backlinks.\n- **Bases & Canvases**: Maintain typed tables, spatial boards, and media transcripts with real-time collaboration.",
        },
        pages: {
          name: "Web Pages & Reports",
          description: "Build self-contained interactive dashboards, research reports, or demo pages with charts.",
          summary:
            "Use when you need an interactive dashboard, research report, or standalone demo page.\n\n- **Self-contained output**: Styles, scripts, charts, and assets bundled cleanly.\n- **Offline sandbox**: Runs locally in an isolated sandbox without external network requests.",
        },
        reviewer: {
          name: "Code Review",
          description: "Read-only review of branch diffs or code changes, listing logic, security, and test findings by severity.",
          summary:
            "Read-only code review that never modifies repository files or commits.\n\n- **Correctness & edge cases**: Check logic bugs, null/concurrency boundaries, and error handling.\n- **Security & tests**: Verify input validation, secret safety, and test coverage.",
        },
        slides: {
          name: "Slides & Outlines",
          description: "Structure presentation outlines and reports into paginated slide decks or visual boards.",
          summary:
            "Use when preparing presentation outlines or slide decks.\n\n- **Paginated outlines**: Organize headings, key points, charts, and slide breaks.\n- **Visual boards**: Pair with spatial canvases and assets for custom layouts.",
        },
      },
    },
    "web.session": {
      log: {
        heard: "Heard",
        process: "Work",
        fold: "Fold this round",
        unfold: "Unfold this round",
        steps: "{n} steps · {took}",
        live: " · running",
        see: "See this round's {n} steps",
        less: "Less",
        all: "Show all",
        subagentGot: "Subagent got",
        told: "Passed on",
        recalled: "Recalled",
        subagentThought: "Subagent thought",
        thought: "Thought",
        subagentSaid: "Subagent said",
        said: "Said",
        farm: "Channels",
        running: "running",
        ok: "succeeded",
        failed: "failed",
        tool: "tool {name}",
        pending: "Not returned yet",
        noOutput: "No output",
      },
      runs: {
        farm: {
          channel_message_send: "speaking in the channel",
          channel_message_list: "reading the channel",
          channel_unread_list: "checking for words to it",
          session_list: "seeing who is in the channel",
          other: "Channel: {tool}",
        },
        span: {
          heard: "Heard",
          recalled: "Recalled",
          thinking: "Thinking",
          said: "Said",
          retry: "Retry",
          cache: "Cache",
          error: "Error",
          farm: "Channels",
          tool: "Tool",
        },
        earlier: "Earlier steps",
        unasked: "A round it began itself",
        subagentGot: "Subagent got",
        issue: "Ticket",
        told: "Passed on",
        usedTools: "{n, plural, one {used # tool} other {used # tools}}",
        process: "This round's work",
        tag: { thought: "Thought", subagentThought: "Subagent thought", said: "Said", subagentSaid: "Subagent said", usage: "Usage" },
        thoughtFor: "Thought for {took} · {n} tools",
      },
      trajectory: {
        laneNoModel: "No model calls this time",
        laneNoTool: "No tool calls this time",
        lane: { asked: "Heard", model: "Model", tool: "Tool" },
        runs: "{n, plural, one {# round} other {# rounds}}",
        steps: "{n, plural, one {# step} other {# steps}}",
        modelTime: "model {took}",
        toolTime: "tools {took}",
        cacheHit: "cache hit {pct}%",
        tokens: "input {input} / output {output} tokens",
        quiet: "Nothing yet.",
        run: "Round {n}",
        earlier: "Earlier",
        search: "Search the trajectory",
        searchHint: "Filter steps, tools, args...",
        noMatch: "No step matches.",
        pending: "Not returned yet",
        noOutput: "No output",
        tool: "tool {name}",
        running: "running",
        ok: "succeeded",
        failed: "failed",
        input: "Input",
        output: "Output",
        wrong: "This round went wrong",
        marked: "Marked as a wrong round and kept as an eval",
        want: "What this round should have done",
        wantHint: 'What it should do: such as "ask me which repo first, do not send work right away"',
        hired: "took the ticket {ago}",
        hiredAndLeft: "took the ticket {hired} · left {left}",
        contextUpdate: "Context snapshot",
        expandAll: "Expand all",
        collapseAll: "Collapse all",
        hideDetail: "Collapse",
        copyRawError: "Copy raw error",
        openSettings: "Open settings",
      },
      hub: {
        more: "More actions",
        copyId: "Copy run ID",
        search: "Search runs and trajectories",
        searchHint: "Search name, ticket, repo…",
        scopeLabel: "Filter scope",
        scope: { all: "All", active: "Active", orchestrator: "Assistants", worker: "Helpers" },
        list: "Runs",
        back: "All runs",
        filterAgent: "Profile: {name}",
        filterIssue: "Ticket: {label}",
        clearFilter: "Clear filters",
        clear: "Clear",
        empty: "No runs yet.",
        emptyFiltered: "No runs match the current filters.",
        pick: "Pick a run to inspect its trajectory.",
        openIssue: "Open ticket",
        openProfile: "Open profile",
        orchestratorRole: "Assistant",
        status: {
          working: "Working",
          listening: "Online",
          resting: "Idle",
          done: "Done",
          failed: "Failed",
          interrupted: "Interrupted",
          closed: "Closed",
          unavailable: "Unavailable",
        },
        telemetry: {
          tokenBreakdown: "in {input} · cached {cached} · out {output}",
          context: "Context {pct}% ({used}/{window})",
          contextCompact: "Ctx {pct}%",
          retries: "{n, plural, one {# retry} other {# retries}}",
          errors: "{n, plural, one {# error} other {# errors}}",
        },
        recovery: {
          resumeSame: "Resume with same config",
          retrySame: "Retry with same config",
          rerunOther: "Rerun with another teammate/environment",
          openWorktree: "Open Worktree Terminal",
          resumedToast: "Resumed run with current configuration",
          rerunTitle: "Rerun with another teammate or environment",
          rerunTarget: "Teammate or environment",
          rerunTargetPlaceholder: "Choose a teammate or environment",
          rerunNote: "Guidance for this run (optional)",
          rerunNotePlaceholder: "Add extra context or leave blank to rerun from the current task…",
          rerunConfirm: "Start rerun",
          rerunStartedToast: "Started rerun with {target}",
          resumePrompt: "Resume from the previous step and finish the task.",
          groupExperts: "Teammates",
          groupEngines: "Environments",
          noWorktree: "No worktree directory recorded for this session",
        },
        compact: { button: "Compact context", compacted: "Context compacted", skipped: "Nothing new to compact yet" },
        codemode: {
          button: "Run Code",
          title: "Run CodeMode script",
          description: "Execute deterministic JavaScript inside this durable session sandbox with `call(tool, args)`.",
          scriptLabel: "JavaScript body",
          scriptPlaceholder: 'const issues = call("issue_list", {}); return { count: issues.length };',
          run: "Run script",
          outputLabel: "Output JSON",
          stats: "{steps} steps · {calls} tool calls · {sleeps} sleeps",
        },
      },
      subagents: {
        heading: "Subtasks",
        root: "Main thread",
        wait: "{who} is waiting for {targets}",
        observed: "Last observed {ago} · {status}",
        creator: "Started by {who}",
        openLog: "Show the work log for {task}",
        noLog: "No steps for this thread in the recent work log.",
        status: {
          pendingInit: "Starting",
          running: "Running",
          interrupted: "Interrupted",
          completed: "Completed",
          errored: "Failed",
          shutdown: "Closed",
          notFound: "Thread not found",
          unknown: "Unknown",
        },
        steps: { title: "Reported steps", pending: "Pending", inProgress: "In progress", completed: "Done" },
        disconnected: "Connection loss detected {ago}. Showing the last confirmed states.",
        lastWait: "At disconnect, {who} was waiting for {targets}",
        mailbox: "{who} is waiting for a collaboration message",
        lastMailbox: "At disconnect, {who} was waiting for a collaboration message",
      },
    },
    "web.setting": {
      language: {
        title: "Language",
        line: "The page's words, what the assistant and the helpers answer you, and the reports sent to chat apps all use this language. The page reopens when it changes.",
        zh: "中文",
        en: "English",
        label: "Page language",
      },
      keys: { saved: "Saved, in use at once." },
      source: {
        off: "Not set up",
        on: "On",
        closed: "Off",
        configure: "Set up {label}",
        enable: "Turn on {label}",
        noKey: "A local one needs no key",
        address: "{label}'s address",
        key: "{label}'s key",
        keyHint: "key (leave empty if none or to keep)",
        user: "{label}'s user_id",
        userHint: "Your user_id in EverOS (empty uses the default one)",
        read: "Read",
        readHint: "Also asked when recalling at the start and when a helper looks things up",
        write: "Write",
        writeHint: "What is remembered is sent there too",
        everything: "Read everything",
        everythingHint: "Not only what VibeValley remembered for helpers: every helper reads your own memories there too",
      },
      github: {
        noGh: "Not installed (optional)",
        recheck: "Check again",
        status: "Connection status",
        statusHint: "Uses GitHub Token when configured; falls back to local gh login",
        mode: { token: "Connected via Token", gh: "Signed in via gh", none: "Not configured" },
        token: "GitHub Token",
        tokenInput: "Token value",
        tokenHint: "Used to call the GitHub REST API directly for PRs and checks; can also be set via GITHUB_TOKEN",
        tokenPlaceholder: "ghp_… or github_pat_… (leave empty to keep)",
        tokenConfigured: "Token configured",
        cli: "gh CLI (optional)",
        cliHint: "Used when no Token is configured to open PRs and inspect projects",
        login: "Account",
        loginHint: "GitHub account for the active Token or gh session",
        notLoggedIn: "Not signed in",
      },
      nav: {
        label: "Settings sections",
        search: "Search settings…",
        searchResults: "Matching settings",
        searchEmpty: "No matching settings",
        generalAppearance: "General & Appearance",
        appearance: "Appearance",
        providers: "Model Providers",
        models: "Model routing",
        capabilities: "Memory & Capabilities",
        mcp: "MCP Integrations",
        remote: "Remote Access",
        dataAbout: "Data & About",
        chat: "Chat Channels",
        integrations: "Connections & Integrations",
        width: "Navigation width (drag; double-click for the default)",
        groupConnect: "Connections",
        profile: "Profile",
        general: "General",
        voice: "Voice",
        memory: "Memory",
        skills: "Skills",
        groupPersonal: "Personal",
        groupGeneral: "Preferences",
        groupModels: "Models",
        groupAgent: "Capabilities",
        groupSystem: "System",
      },
      capabilitiesSection: { tabMemory: "External Memory", tabSkills: "Skills" },
      integrations: {
        mcpHint: "Install VibeValley MCP into local coding tools or copy snippets",
        githubHint: "Token and local gh CLI authentication for pushing PRs and checks",
        chatHint: "WeChat, Feishu/Lark, and QQ messaging bridges",
        remoteHint: "Pair mobile apps and remote clients via LAN or Tailscale",
      },
      dataAboutSection: { intro: "Inspect version, desktop auto-updates, CLI installation, local paths, and active storage backend." },
      words: {
        profile: "profile avatar display name tagline bio",
        general: "language start workbench farm startup",
        appearance: "theme dark light size zoom scale font animation motion reduce",
        models: "models policy scene fallback orchestrator chat polish ASR dictation TTS speech realtime vision image",
        skills: "skills skill built-in installed library prompt",
        memory: "memory source sources Nowledge EverOS external read write",
        mcp: "MCP Antigravity Claude Code Codex Cursor stdio streamableHttp integration",
        voice: "call phone recognition speech MOSS live realtime vision transcription",
        chat: "WeChat Feishu Lark QQ connectors chat pairing",
        github: "GitHub Token gh PR login",
        remote:
          "remote mobile phone lan wifi local direct Tailscale pair pairing QR device iOS Android CLI machine sandbox listener token control plane embedded",
        data: "home folder settings repos data storage backend",
        about: "version update cli command line",
        providerKey: "key api key secret token credential",
      },
      scope: { farm: "For all of VibeValley", device: "This device only" },
      general: {
        languageHint: "The page, the assistant and the helpers all speak it",
        startupTitle: "Startup",
        start: "Open on start",
        startHint: "Where the app, or the home page, opens",
        starts: { workbench: "Workbench", farm: "Farm" },
        islandTitle: "Dynamic Island",
        island: "Notch Dynamic Island",
        islandHint: "Show active and review-ready tickets in the MacBook notch; turn off if it contends with other notch utilities",
        islandTrigger: "Show trigger",
        islandTriggerAlways: "Always",
        islandTriggerActive: "Active or waiting",
        islandTriggerAlerts: "Alerts only",
        islandStyle: "Compact wing style",
        islandStyleAvatars: "Avatars & action",
        islandStyleDots: "Count dots",
        islandStyleBar: "Minimal bar",
        islandRedact: "Hide file paths & command details",
        islandRedactHint: "Show activity kind only in the notch wings without revealing paths or commands",
        islandPreview: "Compact strip preview",
        islandAgentsTitle: "Per-agent visibility",
        islandAgentsHint: "Customize notch visibility tier, ring accent color, and engine badge per teammate",
        islandPolicyPinned: "Pinned",
        islandPolicyNormal: "Normal",
        islandPolicyAlertsOnly: "Alerts only",
        islandPolicyMuted: "Muted",
        islandShowEngineBadge: "Engine badge",
        islandColAgent: "Teammate",
        islandColVisibility: "Visibility",
        islandColRing: "Ring color",
        ringAuto: "Auto (by status)",
        ringLeaf: "Green",
        ringWheat: "Amber",
        ringBerry: "Red",
        ringWater: "Blue",
      },
      appearance: {
        theme: "Theme",
        themeHint: "With the system, it follows the computer's light and dark",
        themes: { light: "Light", dark: "Dark", system: "System" },
        motion: "Animations",
        motionHint: "Disable UI transitions and motion loops for deterministic UI testing or reduced motion.",
        motionOption: { off: "Off", on: "On", system: "System" },
        scale: "Interface size",
        scaleHint: "Scales the whole workbench; the farm keeps its whole-number scaling",
        monoFont: "Terminal & code font",
        monoFontRow: "Terminal & code font (Nerd Font)",
        monoFontHint: "Monospace font for terminals, diffs, and file previews, with built-in Nerd Font icon fallback",
        fontGroupInstalled: "Installed",
        fontGroupFallback: "Fallback fonts",
        fontSearch: "Search fonts…",
        fontEmpty: "No matching fonts",
        fontFallbackBadge: "Fallback",
        terminalFontSize: "Terminal font size",
        terminalFontSizeHint: "Also adjustable anytime in the terminal view with ⌘+ / ⌘- / ⌘0",
        previewTitle: "Live Specimen",
        previewNote: "Updates live with scale, font, and terminal size",
        previewUiHeading: "Workbench UI",
        previewUiBody: "Bilingual clarity · 120ms latency · 3 active sessions",
        previewCodeHeading: "Code & Terminal",
        fontLoadFailed: "Could not load host font and appearance settings",
        fontApplyFailed: "Could not apply font settings",
      },
      profile: {
        preview: "Rail Preview",
        identity: "Identity",
        displayName: "Display name",
        displayNameHint: "Shown on your dashboard and profile card",
        displayNamePlaceholder: "e.g. Lucas",
        tagline: "Tagline",
        taglineHint: "A short bio or focus note",
        taglinePlaceholder: "e.g. Building native AI workflows",
        avatar: "Avatar",
        avatarHint: "Upload a custom image or pick a preset avatar",
        upload: "Upload image",
        uploading: "Uploading…",
        clearCustom: "Remove custom",
        monogram: "Monogram",
        saved: "Profile saved",
        previewName: "You",
        previewGuide: "Add a display name so teammates and the assistant know what to call you",
        previewTaglineEmpty: "No tagline yet",
      },
      mcp: {
        intro: "Connect VibeValley as an MCP server into your local coding agents with one click or copyable snippets.",
        notDetected: "Not detected",
        statusInstalled: "Installed ({transport})",
        statusOutdated: "Outdated ({current})",
        statusNotInstalled: "Not installed",
        statusUnsupported: "Unsupported",
        install: "Install",
        update: "Update",
        reinstall: "Reinstall",
        uninstall: "Uninstall",
        copySnippet: "Copy snippet",
        copiedSnippet: "MCP config snippet copied",
        installedToast: "Installed MCP config for {label}",
        uninstalledToast: "Removed VibeValley MCP from {label}",
        configPath: "Config file",
        snippet: "Config snippet",
        showSnippet: "Show snippet",
        hideSnippet: "Hide snippet",
        refresh: "Recheck",
        projectScopeTitle: "Target repository",
        projectScopeHint: "Writes project-scoped config inside the selected repository root without touching global $HOME configs",
        selectRepo: "Select workspace repo",
        noRepoSelected: "Mount at least one repository in Workspace first, or copy the project-local snippet below",
        gitExcludeLabel: "Add to .git/info/exclude",
        gitExcludeHint: "Ignore locally in Git so your channel port stays out of commits",
        httpEndpoint: "Streamable HTTP endpoint",
        legacyGlobalTitle: "Legacy global MCP config detected",
        legacyGlobalBody: "Found legacy vibevalley entries in $HOME global host configs; clean up to avoid port conflicts",
        cleanupLegacyGlobal: "Clean legacy global",
        cleanedLegacyToast: "Removed {count} legacy global MCP config(s)",
        params: "Connection",
        hostsTitle: "Coding Tools",
      },
      data: {
        storageTitle: "Storage Backend",
        backend: "Active backend",
        backendHint: "Storage backend for attachments, media inputs, and notes",
        backendLocalFs: "Local Filesystem (LocalFs)",
        backendS3: "Object Storage (S3)",
        backendMemory: "In-Memory (Memory)",
      },
      providers: {
        intro: "Manage credentials for DeepSeek and MOSS providers (1 provider = 1 API key), verify connectivity, and auto-fetch capability-tagged models.",
      },
      models: { intro: "Configure per-scene primary models and fallback policies from discovered provider models only." },
      memory: { intro: "Helpers can also look things up in, and write to, memory outside VibeValley." },
      about: {
        version: "Version",
        versionHint: "The server on this machine",
        files: "Files",
        home: "Home folder",
        homeHint: "Everything VibeValley keeps is here",
        settings: "Settings file",
        settingsHint: "The keys and these pages' settings",
        repos: "Repositories",
        reposHint: "The space's repos; each folder is a git repository",
        copy: "Copy the path",
        copied: "Path copied",
        reveal: "Show in Finder",
        update: "Updates",
        updateHint: "The desktop app updates itself from GitHub releases",
        disabled: "Auto-update is off in dev builds",
        upToDate: "Up to date",
        lastChecked: "Last checked {time}",
        checking: "Checking for updates…",
        downloading: "Downloading {next} · {percent}%",
        verifying: "Verifying and preparing {next}…",
        ready: "Version {next} is ready",
        readyNewFarm: "Version {next} is ready: starts fresh and keeps previous data aside",
        installing: "Installing {next} and restarting…",
        manual: {
          diskImage: "{next} must be installed manually: the app is running from its disk image; drag it to Applications first",
          translocated: "{next} must be installed manually: macOS launched it from a temporary location; drag it to Applications and reopen",
          readOnly: "{next} must be installed manually: the app's folder is not writable",
          noBuild: "{next} has no build for this Mac",
        },
        failedKind: {
          network: "Network error while checking or downloading the update",
          rateLimit: "GitHub rate limit reached; try again shortly",
          integrity: "Download integrity check failed; retry or download manually",
          signature: "App signature verification failed; download from the release page",
          permission: "No permission to replace the app; check folder permissions or install manually",
          install: "Could not install the update; retry or download manually",
          unknown: "Update failed; try again later",
        },
        check: "Check for updates",
        retry: "Retry",
        details: "Details",
        dialogTitle: "App update",
        restart: "Restart to update",
        workingQuestion: "{n} active sessions are running; restarting will interrupt them. Restart now?",
        newFarmQuestion: "The new version starts from fresh data; the old stays in the home folder. Restart now?",
        download: "Download",
        manualDownload: "Download manually",
        releaseNotesLink: "Release notes",
        cli: "Command line",
        cliHint: "Once installed, {command} reads and writes this farm from a terminal, for agents on this Mac too",
        cliReady: "Use {command} in a terminal; agents on this Mac can read and write this farm with it",
        cliNotOnPath: 'Installed at {link}, but ~/.local/bin is not on your PATH: add export PATH="$HOME/.local/bin:$PATH" to ~/.zshrc',
        cliTaken: "{link} is another program's file and was not replaced: move it away, then install",
        cliReplace: "Overwrite install",
        cliReplaceQuestion: "Overwrite the existing command?",
        cliReplaceConsequence: "The file at {link} is deleted and replaced with a link to this app",
        cliInstall: "Install",
        cliRemove: "Remove",
      },
      missing: {
        deepseekKey: "No DeepSeek key yet",
        mossAccount: "No MOSS account yet",
        mossKey: "The MOSS account has no key yet",
        mossOff: "The MOSS account it uses is turned off",
        binding: "No account and model chosen for it yet",
      },
      feature: {
        orchestrator: "The assistant",
        image: "Image generation",
        understanding: "Media understanding",
        speech: "Speech",
        speakers: "Dialogue",
        voiceDesign: "Voice design",
        transcription: "Transcription",
        live: "MOSS Live",
        vision: "Live vision",
        call: "Calls",
      },
      readiness: { ready: "{feature}: ready", lacks: "{feature}: {why}", fix: "Set it up" },
      remote: { toggleLabel: "Mobile & client listener", toggleHint: "Allow paired devices to connect to this Mac over local Wi-Fi LAN or Tailscale." },
      pages: {
        profile: "Your display name, bio and avatar, shown on the dashboard and in channels.",
        general: "Interface language, the page to open at launch, and the island.",
        appearance: "Theme, motion, interface scale and terminal font.",
        providers: "Connections and API keys for each model provider; once verified they can be picked in Model routing.",
        models: "Choose the model for chat, polishing, voice, images and deep search.",
        voice: "Realtime voice calls and the test bench.",
        memory: "External memory sources the orchestrator and sessions can read and write once enabled.",
        skills: "Built-in and extension skill catalog.",
      },
    },
    "web.shell": {
      sidebar: {
        title: "Projects",
        toggleSidebar: "Hide sidebar",
        toggleSidebarTooltip: "Hide sidebar (⌘B)",
        addRepo: "Add repository",
        addRepoTooltip: "Add a local repository or folder",
        newMenu: "New in {name}",
        running: "Running",
        runningAgent: "{agent} running",
        ready: "Ready",
        readyAgent: "{agent} ready",
        needsAttention: "Needs attention",
        terminalCount: "{n} terminals",
        workingCount: "{n} running",
        readyCount: "{n} ready",
        attentionCount: "{n} attention",
        closeTab: "Close tab",
        tabMore: "More actions",
        closeFolder: "Close folder: {name}",
        closeFolderMenu: "Close folder",
        repoDetails: "Repository details",
        backToRepos: "Back to repositories",
        mainWorktree: "{label} · main",
        mainLabel: "main",
        collapseAll: "Collapse all",
        collapseAllTooltip: "Collapse all repositories and worktrees",
        expandCurrent: "Expand current",
        expandCurrentTooltip: "Expand active repositories and worktrees",
        newTerminalHere: "New terminal here",
        newChatHere: "New chat here",
        chatWaiting: "Waiting for confirmation",
        revealInFinder: "Reveal in Finder",
        copyPath: "Copy path",
        removeWorktree: "Delete worktree",
        files: "Files",
        gitChanges: "Changes",
        gitBranches: "Branches",
        gitCommits: "Commits",
      },
      fileTree: {
        title: "Files",
        collapseAllDirs: "Collapse all folders",
        loading: "Reading the project…",
        empty: "This folder is empty.",
        copyRelPath: "Copy relative path",
        copyAbsPath: "Copy full path",
        revealInFinder: "Reveal in Finder",
        newTerminalInDir: "New terminal in folder",
        unsupportedHint: "In-app preview is not available for this file",
        openWithDefault: "Open with Default App",
        openInApp: "Open in App",
      },
      git: {
        title: "Source Control",
        loading: "Loading Git status…",
        notRepo: "This folder is not a Git repository.",
        refresh: "Refresh Git",
        confirmDiscard: "Discard",
        cancel: "Cancel",
        unstagePath: "Unstage {path}",
        discardPath: "Discard changes in {path}",
        stagePath: "Stage {path}",
        tab: { changes: "Changes", changesCount: "Changes ({count})", branches: "Branches ({count})", commits: "Commits" },
        commitPlaceholder: "Commit message…",
        committing: "Committing…",
        commitSuccess: "Committed",
        commitStaged: "Commit staged ({count})",
        noStaged: "No staged files",
        stageAllCount: "Stage all changes ({count})",
        conflicts: "Conflicts",
        staged: "Staged",
        unstageAll: "Unstage all",
        stagedEmpty: "No staged files.",
        changes: "Unstaged",
        stageAll: "Stage all",
        clean: "Working tree clean, no uncommitted changes.",
        branches: "Branches",
        filterBranches: "Filter branches…",
        noMatchingBranches: "No matching local branches.",
        currentBranch: "{name}, current branch",
        switchBranch: "Switch to {name}",
        switching: "Switching…",
        noBranches: "No local branches found.",
        worktrees: "Worktrees",
        newWorktree: "New worktree",
        creatingWorktree: "Creating…",
        newBranchPlaceholder: "New branch, e.g. feat/login",
        createBtn: "Create",
        mainLabel: "main",
        removing: "Deleting…",
        removedWorktree: "Deleted worktree {label}",
        removeFailed: "Delete failed: {why}",
        wtConflictsCount: "{n} conflicts",
        wtChangedCount: "{n} changed",
        wtClean: "clean",
        wtDirtyPrompt: "Has uncommitted changes",
        wtConfirmDeletePrompt: "Delete this worktree?",
        wtForceDelete: "Force delete",
        wtConfirmDelete: "Confirm delete",
        wtRemoveMenu: "Delete worktree…",
        wtRunning: "Working",
        commits: "Commit history",
        noCommits: "No commits yet.",
      },
      section: { collapse: "Collapse {title}", expand: "Expand {title}" },
      palette: {
        placeholder: { commands: "Type a command, #issue, note, or run…", files: "Jump to a file…", search: "Search text in project…" },
        mode: { commands: "Commands", files: "Files", search: "Search" },
        groups: { recent: "Recent", issues: "Issues", artifacts: "Notes", runs: "Trajectory Runs" },
        a11y: { commands: "Commands", files: "Files", search: "Search results" },
        searching: "Searching…",
        empty: { commands: "No matching commands.", files: "No matching files.", search: "No matching results." },
        footer: { select: "Select", run: "Run", close: "Close" },
      },
      chat: {
        title: "Project Chat",
        model: "Model",
        thoughtLevel: "Thinking",
        agent: "Agent",
        orchestrator: "Orchestrator",
        loadingModels: "Loading models…",
        noModels: "No models reported yet",
        refreshModels: "Load models",
        notInstalled: "Not installed",
        thoughtMinimal: "Min",
        thoughtLow: "Low",
        thoughtMedium: "Med",
        thoughtHigh: "High",
        thoughtXhigh: "X-High",
        thoughtMax: "Max",
        statusWaiting: "Needs reply",
        emptyTitle: "Direct coding chat in this project",
        emptyHint: "Pick an environment and start chatting. Tool call cards open files and diffs directly in an adjacent split pane.",
        steerTag: "Steer",
        todoTitle: "Progress",
        todoToolLabel: "Update steps",
        thinking: "Thinking",
        toolOpenFile: "Open file",
        toolOpenDiff: "View diff",
        toolRunning: "Running",
        toolOk: "Done",
        toolFailed: "Failed",
        toolPending: "Waiting for output…",
        toolNoOutput: "No output",
        activityThinking: "{n} thoughts",
        activityRead: "Read {n}",
        activitySearch: "Searched {n}",
        activityEdit: "Edited {n}",
        activityCommand: "Ran {n} cmds",
        activityOther: "{n} tools",
        activitySteps: "{n} steps",
        activityRunning: "Running",
        activityFailed: "{n} failed",
        toolInput: "Input",
        toolOutput: "Output",
        toolLines: "{n} lines",
        toolExit: "exit {code}",
        toolShell: "shell {id}",
        toolHiddenLines: "{n} earlier lines",
        toolDiffWorkingTree: "View working-tree diff",
        subagentPrompt: "Prompt",
        subagentResult: "Result",
        copy: "Copy",
        copied: "Copied",
        interactionBadge: "Needs your confirmation · never auto-approved",
        interactionAnswered: "Answered",
        interactionDeclined: "Declined",
        interactionCustomPlaceholder: "Or type a custom reply…",
        interactionConfirm: "Confirm & continue",
        interactionDecline: "Decline",
        permissionBadge: "Tool permission request",
        permissionAllowOnce: "Allow once",
        permissionAllowSession: "Allow for session",
        permissionDeny: "Deny",
        composerPlaceholder: "Ask {runtime} or describe a change… (Enter to send, Shift+Enter for newline)",
        steerPlaceholder: "Add instructions while running…",
        send: "Send",
        steer: "Steer",
        stop: "Stop",
        telemetryContext: "Context {pct}%",
        telemetryCache: "Cache {pct}%",
        telemetryTurns: "{turns} turns · {tools} tools",
        telemetryQuota: "Quota {pct}%",
        telemetryDetails: "Telemetry",
        telemetryHide: "Hide telemetry",
        telemetryContextTitle: "Context window",
        telemetryCacheTitle: "Prompt cache & tools",
        telemetryQuotaTitle: "Environment quota",
        telemetryCached: "Cached",
        telemetryUncached: "Uncached",
        telemetryOutput: "Output",
        telemetryReasoning: "Reasoning",
        telemetryQuotaUnavailable: "Quota window not reported by this environment.",
        runtimesFailed: "Couldn't load the environments: {why}. Trying again shortly.",
        sendFailed: "Send failed: {why}",
        configFailed: "Failed to update config: {why}",
        respondFailed: "Failed to submit reply: {why}",
        stopFailed: "Failed to stop session: {why}",
        attachFile: "Attach file",
        removeFile: "Remove {name}",
        chooseModel: "Switch environment & model",
        permissionMode: "Permission mode",
        modeBypass: "Auto",
        modeBypassHint: "Edits files and runs commands without asking",
        modeAsk: "Ask first",
        modeAskHint: "Asks before editing files or running commands",
        modePlan: "Plan",
        modePlanHint: "Read-only; proposes a plan and acts once you approve it",
        modeFailed: "Could not switch the permission mode: {why}",
        planBadge: "Plan",
        planApprove: "Approve and start",
        planKeep: "Keep planning",
        planKeepPlaceholder: "What should change (optional)",
        interactionMulti: "Pick any",
        compacted: "Context compacted",
        compactedManual: "manual",
        compactedAuto: "auto",
        compactedLeft: "{tokens} left",
        compactFailed: "Could not compact: {why}",
        slashTitle: "Commands",
        slashCompact: "Summarize the conversation to free context",
        slashClear: "Start a new conversation",
        slashModel: "Switch model",
        slashPlan: "Switch to plan mode",
        slashEmpty: "No matching command",
        hookNotice: "Hook",
        hookBlocked: "Hook {hook} blocked this step",
        hookFailed: "Hook {hook} failed",
        planApproved: "Plan approved",
        planKept: "Kept planning",
        planWaiting: "Plan awaiting approval",
        planFeedback: "Your words: {words}",
        telemetryCost: "Cost",
        telemetryCostValue: "Session {total} · last turn {last}",
        turnCost: "This turn {cost}",
        pasteFailed: "Could not paste the image: {why}",
        webExcerpt: "What came back",
        pastedImage: "Pasted image",
        thinkingBeforeReply: "Thinking…",
        startingSession: "Starting session…",
        turnDuration: "Turn {duration}",
        copyMarkdown: "Copy Markdown",
        retryMessage: "Retry",
        editMessage: "Edit",
        jumpToLatest: "Jump to latest",
        unreadCount: "{n} new",
        errorCategoryNetwork: "Network error",
        errorCategoryModel: "Model error",
        errorCategoryRateLimit: "Rate limited",
        errorCategoryQuota: "Quota exceeded",
        errorCategoryUnknown: "Error",
        retryCountdown: "Retrying in {s}s",
        nonImageDropped: "Skipped non-image file: {name} (use Attach file instead)",
        mentionTitle: "Workspace files",
        mentionEmpty: "No matching files",
        permissionDenyReasonPlaceholder: "Reason for denying (optional)",
        permissionDenied: "Denied",
        permissionAllowed: "Allowed",
        sendDisabledSending: "Sending…",
        sendDisabledEmpty: "Type a message or attach a file to send",
        composerHints: "Enter send · Shift+Enter newline · / commands · @ files · ↑ edit last",
        steerHints: "Enter steer · Esc stop",
        branchLines: "Uncommitted +{added} −{removed}",
        branchClean: "No uncommitted changes",
        branchLastCommit: "Last commit {ago}",
        emptyExample1: "Explain how this module works",
        emptyExample2: "Find and fix any edge-case bugs",
        emptyExample3: "Write unit tests for recent changes",
        runtimeReady: "Ready",
        runtimeUnavailable: "Unavailable",
        renameTab: "Rename tab",
        tabTitlePlaceholder: "Session title…",
      },
      swarm: {
        pill: "Swarm · {working}/{active}",
        openDrawer: "Open Swarm panel",
        closeDrawer: "Close Swarm panel",
        tabOverview: "Overview",
        tabRoster: "Roster",
        tabBoard: "Board",
        overviewEmpty: "No threads recorded yet.",
        roleCoordinator: "Coordinator",
        roleWorker: "Member",
        stateWorking: "Working",
        stateWaiting: "Waiting",
        stateWaitingMentions: "Waiting @mention #{seq}",
        stateWaitingAll: "Waiting all #{seq}",
        stateStopped: "Stopped",
        stateKilled: "Ended",
        rosterSelectHint: "Select a member to inspect recent transcript steps.",
        transcriptTitle: "Recent transcript",
        transcriptRefresh: "Refresh transcript",
        transcriptEmpty: "No transcript steps yet.",
        transcriptFailed: "Failed to load transcript: {why}",
        transcriptThinking: "Thinking",
        boardAll: "All",
        boardFilterPlaceholder: "Filter board messages…",
        boardEmpty: "No board messages yet.",
        boardBrief: "Brief",
        boardJumpLatest: "Latest",
        boardCount: "{shown}/{total}",
      },
      repoDetail: {
        badgeManaged: "VibeValley repo",
        badgeMounted: "Local mount",
        badgeFolder: "Local folder",
        openFullPage: "Open full repository page",
        copied: "Path copied",
        newChat: "New chat",
        newTerminal: "New terminal",
        sectionOverview: "Overview",
        branch: "Branch",
        repoType: "Type",
        typeGit: "Git repository",
        typeFolder: "Folder",
        activity: "Project",
        activitySummary: "{worktrees} worktrees · {tabs} tabs",
        openIssues: "Open issues",
        runningSessions: "Running sessions",
        maxSessions: "Max sessions",
        pullRequest: "Pull Request",
        prReady: "Available",
        prUnavailable: "Unavailable",
        commits: "Commits",
        languages: "Languages",
        worktrees: "Worktrees",
        tabsCount: "{n} tabs",
        closeFolder: "Close folder from project",
      },
    },
    "web.voice": {
      voice: {
        section: { label: "Voice" },
        noSettings: "The server's settings cannot be asked ({why}).",
        saved: "Saved: the next call uses it.",
        persona: {
          intro: "How the assistant opens a call. MOSS Live connection and verification are on the",
          page: "page.",
          open: "Opening",
          openParts: "Persona · greeting",
          persona: "Persona",
          personaHint:
            "Who the model that answers first on the call is, and how it speaks. It cannot see how things are; the assistant on this computer sends work. Tell it not to make up progress.",
          greeting: "Greeting",
          greetingHint: "The first thing said when the call connects.",
        },
        moss: { verify: "Check that it connects", checking: "Connecting…", ok: "Connected" },
        dictate: {
          start: "Dictate",
          stop: "Stop dictating",
          connecting: "Connecting…",
          listening: "Listening…",
          finishing: "Transcribing…",
          polishing: "Polishing…",
        },
      },
      moss: {
        intro:
          "Talk live with MOSS Live or configure the MOSS key and models used for calls, speech, and dictation; audio runs through this machine's server and the key never leaves it.",
        talk: "Start call",
        connecting: "Connecting…",
        hangUp: "Hang up",
        mute: "Mute",
        unmute: "Unmute",
        mutedLabel: "Microphone muted",
        readyPrompt: "Click Start call to begin a live voice session",
        listeningPrompt: "Listening — speak naturally",
        youLabel: "You",
        orchestratorLabel: "Assistant",
        nativeCall: "MOSS Live call",
        nativeNotice:
          "Starting captures your microphone and sends audio to the configured MOSS account; charges may apply. Final transcripts are recorded in chat. Leaving this page hangs up.",
        liveModel: "Live Call Model",
        liveModelHint: "Used for MOSS Live calls and streaming dictation",
        speechModel: "Speech Synthesis Model",
        speechModelHint: "Used for agent voices and channel report playback",
        transcriptionModel: "Transcription Model (ASR)",
        transcriptionModelHint: "Fallback batch model for composer dictation",
        unbound: "Not in use",
        voicesTitle: "Available voices",
        voicesHint: "Loaded from the saved Speech connection",
        voicesCount: "{n} voices available",
        voicesEmpty: "No voices returned by this connection",
        manageAll: "Adjust models in Model Providers",
        bindingSummaryTitle: "Active Voice Bindings",
        bindingSummaryNote: "Models and API keys are managed under Model Providers",
      },
    },
  },
};

/** Every key, and the params its zh message names (undefined: none). */
export interface Messages {
  "shared.act.acknowledge": undefined;
  "shared.act.answer": undefined;
  "shared.act.close": undefined;
  "shared.act.complete": undefined;
  "shared.act.cure": undefined;
  "shared.act.reject": undefined;
  "shared.act.reopen": undefined;
  "shared.act.resolve": undefined;
  "shared.act.resume": undefined;
  "shared.act.start": undefined;
  "shared.act.stop": undefined;
  "shared.act.tell": undefined;
  "shared.action.edit_file": undefined;
  "shared.action.mcp": undefined;
  "shared.action.none": undefined;
  "shared.action.other": undefined;
  "shared.action.read_file": undefined;
  "shared.action.run_command": undefined;
  "shared.action.search": undefined;
  "shared.action.speaking_text": undefined;
  "shared.action.thinking": undefined;
  "shared.action.wait": undefined;
  "shared.action.web": undefined;
  "shared.canceled.dismissed": undefined;
  "shared.canceled.lost": undefined;
  "shared.canceledFor": { readonly why: string | number };
  "shared.deliverable.answer": undefined;
  "shared.deliverable.branch": undefined;
  "shared.deliverable.change": undefined;
  "shared.deliverable.pull_request": undefined;
  "shared.delivered.kept": undefined;
  "shared.delivered.merged": undefined;
  "shared.delivered.none": undefined;
  "shared.delivered.pull_request": undefined;
  "shared.delivered.submitted": undefined;
  "shared.doneWith": { readonly what: string | number };
  "shared.greeting": undefined;
  "shared.join.aside": { readonly aside: string | number; readonly text: string | number };
  "shared.join.labeled": { readonly label: string | number; readonly text: string | number };
  "shared.join.sentence": { readonly text: string | number };
  "shared.join.separator": undefined;
  "shared.minutes": { readonly n: string | number };
  "shared.order.invalid": undefined;
  "shared.order.unordered": { readonly a: string | number; readonly b: string | number };
  "shared.outcome.completed": undefined;
  "shared.outcome.failed": undefined;
  "shared.outcome.interrupted": undefined;
  "shared.phase.conflict": { readonly base: string | number; readonly files: string | number };
  "shared.phase.done": { readonly conflict: string | number };
  "shared.phase.failed": undefined;
  "shared.phase.quiet": { readonly span: string | number; readonly what: string | number };
  "shared.phase.rested": { readonly conflict: string | number };
  "shared.phase.resting": { readonly conflict: string | number; readonly last: string | number };
  "shared.phase.retrying": { readonly attempt: string | number; readonly what: string | number };
  "shared.phase.retryingOf": { readonly attempt: string | number; readonly of: string | number; readonly what: string | number };
  "shared.phase.working": { readonly action: string | number };
  "shared.phase.workingOn": { readonly action: string | number; readonly label: string | number };
  "shared.priority.high": undefined;
  "shared.priority.low": undefined;
  "shared.priority.medium": undefined;
  "shared.priority.urgent": undefined;
  "shared.repoHealth.at_risk": undefined;
  "shared.repoHealth.off_track": undefined;
  "shared.repoHealth.on_track": undefined;
  "shared.repoHealthReason.asking_user": undefined;
  "shared.repoHealthReason.blocked_issues": undefined;
  "shared.repoHealthReason.failed_checks": undefined;
  "shared.repoHealthReason.healthy": undefined;
  "shared.repoHealthReason.no_active_progress": undefined;
  "shared.repoHealthReason.overdue_issues": undefined;
  "shared.repoHealthReason.stale_activity": undefined;
  "shared.repoHealthReason.stuck_issues": undefined;
  "shared.scope.active": undefined;
  "shared.scope.all": undefined;
  "shared.scope.backlog": undefined;
  "shared.scope.closed": undefined;
  "shared.scope.review": undefined;
  "shared.seconds": { readonly n: string | number };
  "shared.stage.asking": undefined;
  "shared.stage.canceled": undefined;
  "shared.stage.done": undefined;
  "shared.stage.draft": undefined;
  "shared.stage.queued": undefined;
  "shared.stage.reviewing": undefined;
  "shared.stage.stuck": undefined;
  "shared.stage.working": undefined;
  "shared.status.backlog": undefined;
  "shared.status.canceled": undefined;
  "shared.status.done": undefined;
  "shared.status.in_progress": undefined;
  "shared.status.in_review": undefined;
  "shared.status.todo": undefined;
  "shared.stuck.conflict": undefined;
  "shared.stuck.failed": undefined;
  "shared.stuck.interrupted": undefined;
  "shared.stuck.quiet": undefined;
  "web.agent.add": undefined;
  "web.agent.all": undefined;
  "web.agent.available": undefined;
  "web.agent.avatar": undefined;
  "web.agent.avatarAnimal": undefined;
  "web.agent.avatarHint": undefined;
  "web.agent.avatarLabels.architect": undefined;
  "web.agent.avatarLabels.backend": undefined;
  "web.agent.avatarLabels.collector": undefined;
  "web.agent.avatarLabels.designer": undefined;
  "web.agent.avatarLabels.docs": undefined;
  "web.agent.avatarLabels.frontend": undefined;
  "web.agent.avatarLabels.fullstack": undefined;
  "web.agent.avatarLabels.orchestrator": undefined;
  "web.agent.avatarLabels.pages": undefined;
  "web.agent.avatarLabels.product": undefined;
  "web.agent.avatarLabels.reviewer": undefined;
  "web.agent.avatarLabels.scout": undefined;
  "web.agent.avatarLabels.slides": undefined;
  "web.agent.avatarLabels.tester": undefined;
  "web.agent.backToAll": undefined;
  "web.agent.can": { readonly runtime: string | number };
  "web.agent.cannot": undefined;
  "web.agent.checking": undefined;
  "web.agent.colon": undefined;
  "web.agent.create": undefined;
  "web.agent.defaultEffort": undefined;
  "web.agent.disabled": undefined;
  "web.agent.disallowed": undefined;
  "web.agent.disallowedExample": undefined;
  "web.agent.disallowedHint": undefined;
  "web.agent.discard": undefined;
  "web.agent.duty": undefined;
  "web.agent.dutyTip": undefined;
  "web.agent.effort": undefined;
  "web.agent.effortDefault": undefined;
  "web.agent.enabled": undefined;
  "web.agent.enabledHint": undefined;
  "web.agent.env": undefined;
  "web.agent.envHint": undefined;
  "web.agent.fine": undefined;
  "web.agent.inProcess": undefined;
  "web.agent.isNew": undefined;
  "web.agent.library": undefined;
  "web.agent.libraryTip": undefined;
  "web.agent.list.all": undefined;
  "web.agent.list.alwaysOn": undefined;
  "web.agent.list.clearFilter": undefined;
  "web.agent.list.defaultBadge": undefined;
  "web.agent.list.disable": undefined;
  "web.agent.list.disabledBadge": undefined;
  "web.agent.list.emptySearch": undefined;
  "web.agent.list.enable": undefined;
  "web.agent.list.filterLabel": undefined;
  "web.agent.list.helpers": undefined;
  "web.agent.list.make": undefined;
  "web.agent.list.makeOrchestrator": undefined;
  "web.agent.list.orchestratorLine": undefined;
  "web.agent.list.orchestratorSummary": undefined;
  "web.agent.list.orchestrators": undefined;
  "web.agent.list.search": undefined;
  "web.agent.list.searchHint": undefined;
  "web.agent.list.toggle": { readonly act: string | number; readonly name: string | number };
  "web.agent.loading": undefined;
  "web.agent.loadingModels": undefined;
  "web.agent.looksAs": undefined;
  "web.agent.looksHint": undefined;
  "web.agent.machine": undefined;
  "web.agent.machineTip": undefined;
  "web.agent.manageLibrary": undefined;
  "web.agent.mcp": undefined;
  "web.agent.mcpHint": undefined;
  "web.agent.mcpKind": undefined;
  "web.agent.mcpName": undefined;
  "web.agent.mcpTarget": undefined;
  "web.agent.mode.external": undefined;
  "web.agent.mode.externalNotice": { readonly code: string | number };
  "web.agent.mode.managed": undefined;
  "web.agent.model": undefined;
  "web.agent.modelLevels": { readonly n: string | number; readonly name: string | number };
  "web.agent.name": undefined;
  "web.agent.nameTaken": undefined;
  "web.agent.nameTip": undefined;
  "web.agent.newName": { readonly runtime: string | number };
  "web.agent.noEffort": undefined;
  "web.agent.noEffortModel": { readonly model: string | number };
  "web.agent.noModels": undefined;
  "web.agent.noProfiles": undefined;
  "web.agent.noRuntimes": { readonly why: string | number };
  "web.agent.noSteer": undefined;
  "web.agent.noSuch": undefined;
  "web.agent.none": undefined;
  "web.agent.notHere": undefined;
  "web.agent.orchestrator.dutyTip": undefined;
  "web.agent.orchestrator.intro": undefined;
  "web.agent.orchestrator.look": undefined;
  "web.agent.orchestrator.model": undefined;
  "web.agent.orchestrator.modelHint": undefined;
  "web.agent.orchestrator.modelTip": undefined;
  "web.agent.orchestrator.nameTip": undefined;
  "web.agent.orchestrator.newName": undefined;
  "web.agent.orchestrator.page": undefined;
  "web.agent.orchestrator.personaHint": undefined;
  "web.agent.orchestrator.personaTip": undefined;
  "web.agent.ownMcp": { readonly runtime: string | number };
  "web.agent.ownMcpTip": undefined;
  "web.agent.ownProcess": undefined;
  "web.agent.ownSkills": { readonly runtime: string | number };
  "web.agent.ownSkillsTip": undefined;
  "web.agent.persona.append.detail": undefined;
  "web.agent.persona.append.label": undefined;
  "web.agent.persona.prompt.detail": undefined;
  "web.agent.persona.prompt.label": undefined;
  "web.agent.persona.replace.detail": undefined;
  "web.agent.persona.replace.label": undefined;
  "web.agent.personaHint": undefined;
  "web.agent.personaLabel": undefined;
  "web.agent.personaMode": undefined;
  "web.agent.personaTip": undefined;
  "web.agent.problems": undefined;
  "web.agent.random": undefined;
  "web.agent.readingMachines": undefined;
  "web.agent.refreshModels": undefined;
  "web.agent.refuses": undefined;
  "web.agent.remove": undefined;
  "web.agent.removeNamed": { readonly name: string | number };
  "web.agent.removeWhich": { readonly name: string | number };
  "web.agent.role.orchestrator": undefined;
  "web.agent.role.worker": undefined;
  "web.agent.roleHint": undefined;
  "web.agent.runsLink": undefined;
  "web.agent.runtimeDefault": undefined;
  "web.agent.runtimeDefaultModel": { readonly model: string | number };
  "web.agent.runtimePinned": { readonly runtime: string | number };
  "web.agent.save": undefined;
  "web.agent.saved": undefined;
  "web.agent.saving": undefined;
  "web.agent.selector.checking": undefined;
  "web.agent.selector.error": undefined;
  "web.agent.selector.fix": undefined;
  "web.agent.selector.ready": undefined;
  "web.agent.selector.warn": undefined;
  "web.agent.steer": undefined;
  "web.agent.tab.env": undefined;
  "web.agent.tab.memory": undefined;
  "web.agent.tab.persona": undefined;
  "web.agent.tab.runtime": undefined;
  "web.agent.tab.skills": undefined;
  "web.agent.tab.tools": undefined;
  "web.agent.tab.who": undefined;
  "web.agent.tabs": undefined;
  "web.agent.tags": undefined;
  "web.agent.tagsHint": undefined;
  "web.agent.tagsTip": undefined;
  "web.agent.talk": undefined;
  "web.agent.targetMachine": undefined;
  "web.agent.targetMachineAuto": undefined;
  "web.agent.targetMachineDraining": { readonly name: string | number };
  "web.agent.targetMachineOffline": { readonly name: string | number };
  "web.agent.targetMachineTip": undefined;
  "web.agent.templates.add": undefined;
  "web.agent.templates.added": { readonly name: string | number };
  "web.agent.templates.addedHere": undefined;
  "web.agent.templates.adopt": undefined;
  "web.agent.templates.adopted": { readonly n: string | number };
  "web.agent.templates.adoptedToast": { readonly name: string | number };
  "web.agent.templates.category.all": undefined;
  "web.agent.templates.category.engineering": undefined;
  "web.agent.templates.category.orchestration": undefined;
  "web.agent.templates.category.product": undefined;
  "web.agent.templates.category.research": undefined;
  "web.agent.templates.fold": undefined;
  "web.agent.templates.folder": undefined;
  "web.agent.templates.folderHint": undefined;
  "web.agent.templates.from": { readonly name: string | number; readonly version: string | number };
  "web.agent.templates.galleryIntro": undefined;
  "web.agent.templates.galleryTitle": undefined;
  "web.agent.templates.hideGallery": undefined;
  "web.agent.templates.intro": undefined;
  "web.agent.templates.noPersona": undefined;
  "web.agent.templates.notHere": { readonly runtime: string | number };
  "web.agent.templates.onServer": undefined;
  "web.agent.templates.open": undefined;
  "web.agent.templates.openLine": undefined;
  "web.agent.templates.preview": undefined;
  "web.agent.templates.removeAsk": { readonly name: string | number };
  "web.agent.templates.showGallery": undefined;
  "web.agent.templates.skill": { readonly description: string | number; readonly name: string | number };
  "web.agent.templates.style": { readonly style: string | number };
  "web.agent.templates.title": undefined;
  "web.agent.templates.update": { readonly version: string | number };
  "web.agent.templates.updateHint": undefined;
  "web.agent.templates.updated": undefined;
  "web.agent.templates.willUse": { readonly runtime: string | number };
  "web.agent.toolset.channel": undefined;
  "web.agent.toolset.cron": undefined;
  "web.agent.toolset.issue": undefined;
  "web.agent.toolset.library": undefined;
  "web.agent.toolset.media": undefined;
  "web.agent.toolset.memory": undefined;
  "web.agent.toolset.note": undefined;
  "web.agent.toolset.repo": undefined;
  "web.agent.toolset.resource": undefined;
  "web.agent.toolset.session": undefined;
  "web.agent.toolsets": undefined;
  "web.agent.toolsetsTip": undefined;
  "web.agent.unnamed": undefined;
  "web.agent.unnamedAgent": undefined;
  "web.agent.unreported": undefined;
  "web.agent.unsaved": undefined;
  "web.agent.voice": undefined;
  "web.agent.voiceNoSpeech": undefined;
  "web.agent.voiceNone": undefined;
  "web.agent.voiceSettingsAfter": undefined;
  "web.agent.voiceSettingsLink": undefined;
  "web.agent.voiceTip": undefined;
  "web.agent.wears": undefined;
  "web.agent.workdir": undefined;
  "web.agent.workdirHint": undefined;
  "web.agent.workdirTip": undefined;
  "web.audio.account": undefined;
  "web.audio.addSpeaker": undefined;
  "web.audio.addTurn": undefined;
  "web.audio.check": undefined;
  "web.audio.chooseAccount": undefined;
  "web.audio.chooseFile": undefined;
  "web.audio.chooseVoice": undefined;
  "web.audio.cleanup": undefined;
  "web.audio.cleanupAsk": undefined;
  "web.audio.cleanupPreview": undefined;
  "web.audio.clone": undefined;
  "web.audio.cloneHint": undefined;
  "web.audio.cloneTitle": undefined;
  "web.audio.configure": undefined;
  "web.audio.consent": undefined;
  "web.audio.copyPartialTranscript": undefined;
  "web.audio.copyTranscript": undefined;
  "web.audio.designHint": undefined;
  "web.audio.designTitle": undefined;
  "web.audio.dialogue": undefined;
  "web.audio.diarize": undefined;
  "web.audio.downloadAudio": undefined;
  "web.audio.empty": undefined;
  "web.audio.emptyVoices": undefined;
  "web.audio.execution": undefined;
  "web.audio.executionAsync": undefined;
  "web.audio.executionHint": undefined;
  "web.audio.executionStreaming": undefined;
  "web.audio.first": undefined;
  "web.audio.flashDraining": undefined;
  "web.audio.flashNotice": undefined;
  "web.audio.flashStart": undefined;
  "web.audio.flashStop": undefined;
  "web.audio.flashTitle": undefined;
  "web.audio.format": undefined;
  "web.audio.generate": undefined;
  "web.audio.history": undefined;
  "web.audio.input": undefined;
  "web.audio.instructions": undefined;
  "web.audio.metadataBits": { readonly value: string | number };
  "web.audio.metadataChannels": { readonly value: string | number };
  "web.audio.metadataDuration": { readonly value: string | number };
  "web.audio.metadataFile": undefined;
  "web.audio.metadataProvider": undefined;
  "web.audio.metadataRate": { readonly value: string | number };
  "web.audio.new": undefined;
  "web.audio.newAsk": undefined;
  "web.audio.next": undefined;
  "web.audio.noTimestamps": undefined;
  "web.audio.notice": undefined;
  "web.audio.openTranscript": undefined;
  "web.audio.partialTitle": undefined;
  "web.audio.partialTranscript": undefined;
  "web.audio.pending": undefined;
  "web.audio.preview": undefined;
  "web.audio.previewText": undefined;
  "web.audio.queryHint": undefined;
  "web.audio.queryVoice": undefined;
  "web.audio.refresh": undefined;
  "web.audio.remove": undefined;
  "web.audio.resume": undefined;
  "web.audio.savePartialTranscript": undefined;
  "web.audio.saveTranscript": undefined;
  "web.audio.saveVoice": undefined;
  "web.audio.savedVoice": { readonly voice: string | number };
  "web.audio.speaker": undefined;
  "web.audio.speakerHint": undefined;
  "web.audio.speakerTitle": undefined;
  "web.audio.stopUpload": undefined;
  "web.audio.text": undefined;
  "web.audio.timeline": undefined;
  "web.audio.title": undefined;
  "web.audio.transcribe": undefined;
  "web.audio.transcript": undefined;
  "web.audio.transcriptionHint": undefined;
  "web.audio.transcriptionTitle": undefined;
  "web.audio.unknownSpeaker": undefined;
  "web.audio.uploading": undefined;
  "web.audio.usageAudioSeconds": { readonly value: string | number };
  "web.audio.usageCharacters": { readonly value: string | number };
  "web.audio.usageCompletion": { readonly value: string | number };
  "web.audio.usagePrompt": { readonly value: string | number };
  "web.audio.usageTotal": { readonly value: string | number };
  "web.audio.voice": undefined;
  "web.audio.voiceName": undefined;
  "web.audio.voices": undefined;
  "web.base.big": { readonly n: string | number };
  "web.base.cast.outfit.farmer": undefined;
  "web.base.cast.outfit.gardener": undefined;
  "web.base.cast.outfit.rain": undefined;
  "web.base.cast.outfit.winter": undefined;
  "web.base.cast.pose.cheer": undefined;
  "web.base.cast.pose.idle": undefined;
  "web.base.cast.pose.think": undefined;
  "web.base.cast.pose.walk": undefined;
  "web.base.cast.pose.work": undefined;
  "web.base.cast.pose.worry": undefined;
  "web.base.cast.species.bear": undefined;
  "web.base.cast.species.cat": undefined;
  "web.base.cast.species.fox": undefined;
  "web.base.cast.species.hedgehog": undefined;
  "web.base.cast.species.owl": undefined;
  "web.base.cast.species.rabbit": undefined;
  "web.base.cast.species.raccoon": undefined;
  "web.base.chips.add": undefined;
  "web.base.chips.drop": { readonly v: string | number };
  "web.base.chips.name": undefined;
  "web.base.chips.nameFirst": undefined;
  "web.base.chips.remove": undefined;
  "web.base.chips.removeKey": { readonly k: string | number };
  "web.base.chips.value": undefined;
  "web.base.chips.valueHint": undefined;
  "web.base.chips.valueOf": { readonly k: string | number };
  "web.base.compare.addAction": undefined;
  "web.base.compare.addAnnotation": undefined;
  "web.base.compare.after": undefined;
  "web.base.compare.annotationNote": undefined;
  "web.base.compare.annotationNotePlaceholder": undefined;
  "web.base.compare.annotations": undefined;
  "web.base.compare.before": undefined;
  "web.base.compare.cancel": undefined;
  "web.base.compare.clear": undefined;
  "web.base.compare.dialogTitle": undefined;
  "web.base.compare.modeLabel": undefined;
  "web.base.compare.pickHint": undefined;
  "web.base.compare.removeAnnotation": undefined;
  "web.base.compare.replace": undefined;
  "web.base.compare.sideBoth": undefined;
  "web.base.compare.sideBySide": undefined;
  "web.base.compare.sideLabel": undefined;
  "web.base.compare.slider": undefined;
  "web.base.compare.sliderPosition": undefined;
  "web.base.compare.submit": undefined;
  "web.base.compare.title": undefined;
  "web.base.compare.titleLabel": undefined;
  "web.base.compare.titlePlaceholder": undefined;
  "web.base.compare.toneFixed": undefined;
  "web.base.compare.toneIssue": undefined;
  "web.base.compare.toneLabel": undefined;
  "web.base.compare.toneNote": undefined;
  "web.base.compare.uploadFailed": { readonly why: string | number };
  "web.base.compare.uploading": undefined;
  "web.base.compare.zoom": { readonly label: string | number };
  "web.base.confirm.final": undefined;
  "web.base.dashboard.pending.empty": undefined;
  "web.base.dashboard.pending.inReview": undefined;
  "web.base.dashboard.pending.openIssues": undefined;
  "web.base.dashboard.pending.title": undefined;
  "web.base.dashboard.pending.todo": undefined;
  "web.base.dashboard.pending.waiting": undefined;
  "web.base.dashboard.pending.zeroTitle": undefined;
  "web.base.dashboard.pulse.active": { readonly n: string | number };
  "web.base.dashboard.pulse.empty": undefined;
  "web.base.dashboard.pulse.openRuns": undefined;
  "web.base.dashboard.pulse.title": undefined;
  "web.base.dashboard.quick.title": undefined;
  "web.base.dashboard.recent.empty": undefined;
  "web.base.dashboard.recent.title": undefined;
  "web.base.dashboard.retro.breakdown.bucketMeta": { readonly done: string | number; readonly overdue: string | number; readonly rework: string | number };
  "web.base.dashboard.retro.breakdown.byAgent": undefined;
  "web.base.dashboard.retro.breakdown.byRepo": undefined;
  "web.base.dashboard.retro.breakdown.byTag": undefined;
  "web.base.dashboard.retro.breakdown.empty": undefined;
  "web.base.dashboard.retro.breakdown.medianShort": { readonly median: string | number };
  "web.base.dashboard.retro.breakdown.noRepo": undefined;
  "web.base.dashboard.retro.breakdown.showAll": { readonly n: string | number };
  "web.base.dashboard.retro.breakdown.showLess": undefined;
  "web.base.dashboard.retro.breakdown.unassigned": undefined;
  "web.base.dashboard.retro.breakdown.untagged": undefined;
  "web.base.dashboard.retro.copiedReport": undefined;
  "web.base.dashboard.retro.copiedToast": undefined;
  "web.base.dashboard.retro.copyReport": undefined;
  "web.base.dashboard.retro.empty": undefined;
  "web.base.dashboard.retro.kpi.completionRate": { readonly pct: string | number };
  "web.base.dashboard.retro.kpi.cycleTime": undefined;
  "web.base.dashboard.retro.kpi.dueSla": undefined;
  "web.base.dashboard.retro.kpi.dueSub": { readonly noDue: string | number; readonly onTime: string | number; readonly overdue: string | number };
  "web.base.dashboard.retro.kpi.medianP90": { readonly median: string | number; readonly p90: string | number };
  "web.base.dashboard.retro.kpi.reviewWait": undefined;
  "web.base.dashboard.retro.kpi.rework": undefined;
  "web.base.dashboard.retro.kpi.reworkSub": { readonly findings: string | number; readonly issues: string | number; readonly unresolved: string | number };
  "web.base.dashboard.retro.kpi.samples": { readonly n: string | number };
  "web.base.dashboard.retro.kpi.throughput": undefined;
  "web.base.dashboard.retro.kpi.throughputSub": { readonly canceled: string | number; readonly done: string | number; readonly open: string | number };
  "web.base.dashboard.retro.markdown.cycleLine": { readonly median: string | number; readonly n: string | number; readonly p90: string | number };
  "web.base.dashboard.retro.markdown.dueLine": {
    readonly noDue: string | number;
    readonly onTime: string | number;
    readonly onTimeRate: string | number;
    readonly overdue: string | number;
  };
  "web.base.dashboard.retro.markdown.heading": { readonly window: string | number };
  "web.base.dashboard.retro.markdown.reviewLine": { readonly median: string | number; readonly n: string | number; readonly p90: string | number };
  "web.base.dashboard.retro.markdown.reworkLine": {
    readonly findings: string | number;
    readonly issues: string | number;
    readonly reworkRate: string | number;
    readonly unresolved: string | number;
  };
  "web.base.dashboard.retro.markdown.summary": undefined;
  "web.base.dashboard.retro.markdown.throughputLine": {
    readonly canceled: string | number;
    readonly done: string | number;
    readonly open: string | number;
    readonly total: string | number;
  };
  "web.base.dashboard.retro.overdue.delay": undefined;
  "web.base.dashboard.retro.overdue.empty": undefined;
  "web.base.dashboard.retro.overdue.issue": undefined;
  "web.base.dashboard.retro.overdue.owner": undefined;
  "web.base.dashboard.retro.overdue.status": undefined;
  "web.base.dashboard.retro.overdue.title": undefined;
  "web.base.dashboard.retro.retry": undefined;
  "web.base.dashboard.retro.rework.allResolved": undefined;
  "web.base.dashboard.retro.rework.empty": undefined;
  "web.base.dashboard.retro.rework.findings": undefined;
  "web.base.dashboard.retro.rework.issue": undefined;
  "web.base.dashboard.retro.rework.owner": undefined;
  "web.base.dashboard.retro.rework.status": undefined;
  "web.base.dashboard.retro.rework.title": undefined;
  "web.base.dashboard.retro.rework.unresolved": { readonly n: string | number };
  "web.base.dashboard.retro.subtitle": { readonly n: string | number };
  "web.base.dashboard.retro.title": undefined;
  "web.base.dashboard.retro.window.14d": undefined;
  "web.base.dashboard.retro.window.30d": undefined;
  "web.base.dashboard.retro.window.7d": undefined;
  "web.base.dashboard.retro.window.all": undefined;
  "web.base.dashboard.retro.windowLabel": undefined;
  "web.base.dashboard.stats.issues": undefined;
  "web.base.dashboard.stats.review": undefined;
  "web.base.dashboard.stats.waiting": undefined;
  "web.base.dashboard.stats.working": undefined;
  "web.base.dashboard.tab.overview": undefined;
  "web.base.dashboard.tab.retro": undefined;
  "web.base.dashboard.tab.runs": undefined;
  "web.base.dashboard.tabsLabel": undefined;
  "web.base.dashboard.title": undefined;
  "web.base.farm": undefined;
  "web.base.file.pdf": undefined;
  "web.base.file.remove": { readonly name: string | number };
  "web.base.form.asking": undefined;
  "web.base.form.deliveryUnknown": undefined;
  "web.base.form.example": { readonly value: string | number };
  "web.base.form.from.config": undefined;
  "web.base.form.from.settings": undefined;
  "web.base.form.fromOnly": { readonly from: string | number };
  "web.base.form.inUse": { readonly from: string | number; readonly hint: string | number };
  "web.base.form.invalid": undefined;
  "web.base.form.keepEmpty": undefined;
  "web.base.form.keepKey": { readonly label: string | number };
  "web.base.form.none": undefined;
  "web.base.form.remove": undefined;
  "web.base.form.removeKey": { readonly label: string | number };
  "web.base.form.removeOnSave": undefined;
  "web.base.form.reset": undefined;
  "web.base.form.save": undefined;
  "web.base.form.undo": undefined;
  "web.base.form.unreachable": { readonly why: string | number };
  "web.base.form.unset": undefined;
  "web.base.form.validationUnavailable": undefined;
  "web.base.intent.offline": undefined;
  "web.base.intent.timedOut": undefined;
  "web.base.lightbox.close": undefined;
  "web.base.lightbox.label": undefined;
  "web.base.lightbox.next": undefined;
  "web.base.lightbox.original": undefined;
  "web.base.lightbox.prev": undefined;
  "web.base.link.connecting": undefined;
  "web.base.link.lost": undefined;
  "web.base.link.open": undefined;
  "web.base.money.about": { readonly yuan: string | number };
  "web.base.money.spent": { readonly yuan: string | number };
  "web.base.money.underCent": undefined;
  "web.base.openTerminal": undefined;
  "web.base.orchestrator": undefined;
  "web.base.pickTooLarge": { readonly name: string | number };
  "web.base.place.chat.hint": undefined;
  "web.base.place.chat.label": undefined;
  "web.base.place.code.hint": undefined;
  "web.base.place.code.label": undefined;
  "web.base.place.content.hint": undefined;
  "web.base.place.content.label": undefined;
  "web.base.place.dashboard.hint": undefined;
  "web.base.place.dashboard.label": undefined;
  "web.base.place.farm.hint": undefined;
  "web.base.place.farm.label": undefined;
  "web.base.place.issues.hint": undefined;
  "web.base.place.issues.label": undefined;
  "web.base.place.runtimes.hint": undefined;
  "web.base.place.runtimes.label": undefined;
  "web.base.place.settings.hint": undefined;
  "web.base.place.settings.label": undefined;
  "web.base.place.team.hint": undefined;
  "web.base.place.team.label": undefined;
  "web.base.place.workspace.hint": undefined;
  "web.base.place.workspace.name": undefined;
  "web.base.play": undefined;
  "web.base.rail": undefined;
  "web.base.reading": undefined;
  "web.base.rich.copied": undefined;
  "web.base.rich.copy": undefined;
  "web.base.rich.diagram": undefined;
  "web.base.rich.diagramFailed": { readonly why: string | number };
  "web.base.rich.expand": undefined;
  "web.base.rich.less": undefined;
  "web.base.rich.lines": { readonly n: string | number };
  "web.base.rich.longLess": undefined;
  "web.base.rich.longMore": undefined;
  "web.base.rich.more": undefined;
  "web.base.rich.viewDiagram": undefined;
  "web.base.rich.viewSource": undefined;
  "web.base.rich.zoomIn": undefined;
  "web.base.rich.zoomOut": undefined;
  "web.base.rich.zoomReset": undefined;
  "web.base.route.home": undefined;
  "web.base.route.invalid": undefined;
  "web.base.route.missing": undefined;
  "web.base.runtime": { readonly name: string | number };
  "web.base.secret.hide": undefined;
  "web.base.secret.peek": undefined;
  "web.base.shortcuts.place.composer": undefined;
  "web.base.shortcuts.place.desktop": undefined;
  "web.base.shortcuts.place.everywhere": undefined;
  "web.base.shortcuts.place.farm": undefined;
  "web.base.shortcuts.place.issues": undefined;
  "web.base.shortcuts.place.library": undefined;
  "web.base.shortcuts.place.lists": undefined;
  "web.base.shortcuts.place.pictures": undefined;
  "web.base.shortcuts.say.close": undefined;
  "web.base.shortcuts.say.command": undefined;
  "web.base.shortcuts.say.debug": undefined;
  "web.base.shortcuts.say.dropReply": undefined;
  "web.base.shortcuts.say.editLast": undefined;
  "web.base.shortcuts.say.farmMenu": undefined;
  "web.base.shortcuts.say.flip": undefined;
  "web.base.shortcuts.say.issueNext": undefined;
  "web.base.shortcuts.say.issueOpen": undefined;
  "web.base.shortcuts.say.issuePeek": undefined;
  "web.base.shortcuts.say.issuePrev": undefined;
  "web.base.shortcuts.say.issueStatus": undefined;
  "web.base.shortcuts.say.libraryLook": undefined;
  "web.base.shortcuts.say.libraryMove": undefined;
  "web.base.shortcuts.say.libraryRemove": undefined;
  "web.base.shortcuts.say.mention": undefined;
  "web.base.shortcuts.say.move": undefined;
  "web.base.shortcuts.say.names": undefined;
  "web.base.shortcuts.say.newIssue": undefined;
  "web.base.shortcuts.say.newline": undefined;
  "web.base.shortcuts.say.palette": undefined;
  "web.base.shortcuts.say.pick": undefined;
  "web.base.shortcuts.say.send": undefined;
  "web.base.shortcuts.say.sheet": undefined;
  "web.base.shortcuts.say.switcher": undefined;
  "web.base.shortcuts.say.tool": undefined;
  "web.base.shortcuts.say.undo": undefined;
  "web.base.shortcuts.say.voice": undefined;
  "web.base.shortcuts.title": undefined;
  "web.base.stop": undefined;
  "web.base.table.empty": undefined;
  "web.base.time.clock": { readonly am: boolean; readonly hh: string | number; readonly mm: string | number };
  "web.base.time.date": { readonly d: string | number; readonly m: string | number; readonly y: string | number };
  "web.base.time.day": { readonly d: string | number; readonly m: string | number; readonly weekday: string | number };
  "web.base.time.daysAgo": { readonly d: number };
  "web.base.time.hours": { readonly h: string | number; readonly m: string | number };
  "web.base.time.hoursAgo": { readonly h: number };
  "web.base.time.justNow": undefined;
  "web.base.time.minutes": { readonly m: string | number; readonly s: string | number };
  "web.base.time.minutesAgo": { readonly m: string | number };
  "web.base.time.month": { readonly month: string | number };
  "web.base.time.monthDay": { readonly day: string | number; readonly month: string | number };
  "web.base.time.monthsAgo": { readonly m: number };
  "web.base.time.round.days": { readonly d: number };
  "web.base.time.round.hours": { readonly h: number };
  "web.base.time.round.minutes": { readonly m: string | number };
  "web.base.time.round.underMinute": undefined;
  "web.base.time.seconds": { readonly s: string | number };
  "web.base.time.secondsAgo": { readonly s: string | number };
  "web.base.time.tenths": { readonly s: string | number };
  "web.base.time.today": undefined;
  "web.base.time.weekdays.0": undefined;
  "web.base.time.weekdays.1": undefined;
  "web.base.time.weekdays.2": undefined;
  "web.base.time.weekdays.3": undefined;
  "web.base.time.weekdays.4": undefined;
  "web.base.time.weekdays.5": undefined;
  "web.base.time.weekdays.6": undefined;
  "web.base.time.yearsAgo": { readonly y: string | number };
  "web.base.time.yesterday": undefined;
  "web.base.toasts": undefined;
  "web.base.unreachable": undefined;
  "web.base.update": undefined;
  "web.base.updateInstall": undefined;
  "web.base.updateInstalling": undefined;
  "web.base.updateLaterOnQuit": undefined;
  "web.base.updateNotesTitle": undefined;
  "web.base.updateReadyHint": undefined;
  "web.base.updateReadyOneClick": { readonly next: string | number };
  "web.base.updateReadyTitle": { readonly next: string | number };
  "web.base.updateReleasePage": undefined;
  "web.base.updateVerifying": undefined;
  "web.base.user": undefined;
  "web.base.verb.cancel": undefined;
  "web.base.verb.create": undefined;
  "web.base.verb.delete": undefined;
  "web.base.verb.dismiss": undefined;
  "web.base.verb.save": undefined;
  "web.base.working": { readonly n: string | number };
  "web.base.write": undefined;
  "web.channel.channels": undefined;
  "web.channel.channelsTitle": undefined;
  "web.channel.closeThread": undefined;
  "web.channel.commands.dm.args": undefined;
  "web.channel.commands.dm.name": undefined;
  "web.channel.commands.dm.needs": undefined;
  "web.channel.commands.dm.note": undefined;
  "web.channel.commands.done.imagegen": undefined;
  "web.channel.commands.done.issue": { readonly n: string | number };
  "web.channel.commands.done.remember": undefined;
  "web.channel.commands.done.stop": undefined;
  "web.channel.commands.imagegen.args": undefined;
  "web.channel.commands.imagegen.name": undefined;
  "web.channel.commands.imagegen.needs": undefined;
  "web.channel.commands.imagegen.notReady": { readonly why: string | number };
  "web.channel.commands.imagegen.note": undefined;
  "web.channel.commands.imagegen.nowhere": undefined;
  "web.channel.commands.issue.args": undefined;
  "web.channel.commands.issue.name": undefined;
  "web.channel.commands.issue.needs": undefined;
  "web.channel.commands.issue.note": undefined;
  "web.channel.commands.remember.args": undefined;
  "web.channel.commands.remember.name": undefined;
  "web.channel.commands.remember.needs": undefined;
  "web.channel.commands.remember.note": undefined;
  "web.channel.commands.skillArgs": undefined;
  "web.channel.commands.skillNote": undefined;
  "web.channel.commands.stop.args": undefined;
  "web.channel.commands.stop.name": undefined;
  "web.channel.commands.stop.needs": undefined;
  "web.channel.commands.stop.note": undefined;
  "web.channel.composer.attach": undefined;
  "web.channel.composer.cancelReply": undefined;
  "web.channel.composer.clearContext": undefined;
  "web.channel.composer.command": undefined;
  "web.channel.composer.dictateConnecting": undefined;
  "web.channel.composer.dictateFinishing": undefined;
  "web.channel.composer.dictateListening": undefined;
  "web.channel.composer.dictatePolishing": undefined;
  "web.channel.composer.dictateRevertRaw": undefined;
  "web.channel.composer.dictateStart": undefined;
  "web.channel.composer.dictateStop": undefined;
  "web.channel.composer.mention": undefined;
  "web.channel.composer.notSent": { readonly why: string | number };
  "web.channel.composer.noteContext": { readonly title: string | number };
  "web.channel.composer.noteSelected": { readonly n: string | number };
  "web.channel.composer.noteSlide": { readonly n: string | number };
  "web.channel.composer.replying": { readonly name: string | number };
  "web.channel.composer.runningHint": undefined;
  "web.channel.composer.send": undefined;
  "web.channel.composer.sendHint": undefined;
  "web.channel.composer.stopHint": undefined;
  "web.channel.composer.uploadFailed": { readonly why: string | number };
  "web.channel.composer.who": undefined;
  "web.channel.crons.approve": undefined;
  "web.channel.crons.approveWhich": { readonly name: string | number };
  "web.channel.crons.byOrchestrator": undefined;
  "web.channel.crons.direct": { readonly agent: string | number };
  "web.channel.crons.empty": undefined;
  "web.channel.crons.emptyTitle": undefined;
  "web.channel.crons.example": undefined;
  "web.channel.crons.label": { readonly name: string | number };
  "web.channel.crons.next": { readonly next: string | number };
  "web.channel.crons.off": undefined;
  "web.channel.crons.on": undefined;
  "web.channel.crons.refuseWhich": { readonly name: string | number };
  "web.channel.crons.removeAsk": { readonly name: string | number };
  "web.channel.crons.removeWhich": { readonly name: string | number };
  "web.channel.defaultHint": undefined;
  "web.channel.defaultRepo": { readonly repo: string | number };
  "web.channel.dialog.cancel": undefined;
  "web.channel.dialog.description": undefined;
  "web.channel.dialog.descriptionHint": undefined;
  "web.channel.dialog.name": undefined;
  "web.channel.dialog.nameExample": undefined;
  "web.channel.dialog.nameHint": undefined;
  "web.channel.dialog.repo": undefined;
  "web.channel.dialog.repoExample": undefined;
  "web.channel.dialog.repoHint": undefined;
  "web.channel.dialog.repoNone": undefined;
  "web.channel.dialog.save": undefined;
  "web.channel.dialog.settingsOf": { readonly name: string | number };
  "web.channel.direct.localAgentReady": undefined;
  "web.channel.direct.localAgentWorking": undefined;
  "web.channel.direct.localAgents": undefined;
  "web.channel.direct.none": undefined;
  "web.channel.direct.open": { readonly name: string | number };
  "web.channel.direct.pick": undefined;
  "web.channel.directsTitle": undefined;
  "web.channel.emoji.groups.faces": undefined;
  "web.channel.emoji.groups.frequent": undefined;
  "web.channel.emoji.groups.hands": undefined;
  "web.channel.emoji.groups.nature": undefined;
  "web.channel.emoji.groups.signs": undefined;
  "web.channel.emoji.groups.things": undefined;
  "web.channel.emoji.more": undefined;
  "web.channel.emoji.open": undefined;
  "web.channel.empty": { readonly label: string | number };
  "web.channel.emptyList": undefined;
  "web.channel.emptyPreview": undefined;
  "web.channel.farmSearch.failed": { readonly why: string | number };
  "web.channel.farmSearch.filters": undefined;
  "web.channel.farmSearch.hint": undefined;
  "web.channel.farmSearch.none": undefined;
  "web.channel.farmSearch.searching": undefined;
  "web.channel.farmSearch.title": undefined;
  "web.channel.filter.all": undefined;
  "web.channel.filter.direct": undefined;
  "web.channel.filter.group": undefined;
  "web.channel.filter.label": undefined;
  "web.channel.find": undefined;
  "web.channel.findHint": undefined;
  "web.channel.findMessages": undefined;
  "web.channel.inChannel": undefined;
  "web.channel.issues.empty": undefined;
  "web.channel.issues.emptyTitle": undefined;
  "web.channel.issues.openBoard": undefined;
  "web.channel.issues.thread": undefined;
  "web.channel.lacks": { readonly why: string | number };
  "web.channel.lacksFix": undefined;
  "web.channel.listenReports": undefined;
  "web.channel.listenReportsActive": undefined;
  "web.channel.manage.archive": undefined;
  "web.channel.manage.archiveHint": undefined;
  "web.channel.manage.archivedTitle": undefined;
  "web.channel.manage.category": undefined;
  "web.channel.manage.categoryHint": undefined;
  "web.channel.manage.members": undefined;
  "web.channel.manage.membersHint": undefined;
  "web.channel.manage.mentionsOnly": undefined;
  "web.channel.manage.muted": undefined;
  "web.channel.manage.name": undefined;
  "web.channel.manage.notify": undefined;
  "web.channel.manage.notifyAll": undefined;
  "web.channel.manage.notifyHint": undefined;
  "web.channel.manage.notifyMentions": undefined;
  "web.channel.manage.notifyNone": undefined;
  "web.channel.manage.remove": undefined;
  "web.channel.manage.removeSure": undefined;
  "web.channel.manage.removeWill": undefined;
  "web.channel.manage.unarchive": undefined;
  "web.channel.media.drop": undefined;
  "web.channel.media.keep": { readonly name: string | number };
  "web.channel.media.pdf": undefined;
  "web.channel.media.preview": undefined;
  "web.channel.media.takeOff": { readonly name: string | number };
  "web.channel.media.uploadingFile": { readonly name: string | number; readonly percent: string | number };
  "web.channel.members.inChannel": undefined;
  "web.channel.members.none": undefined;
  "web.channel.members.open": undefined;
  "web.channel.members.title": undefined;
  "web.channel.members.user": undefined;
  "web.channel.messages.containingCount": { readonly n: string | number; readonly text: string | number };
  "web.channel.messages.deleted": undefined;
  "web.channel.messages.dispatch": undefined;
  "web.channel.messages.dropSend": undefined;
  "web.channel.messages.edited": undefined;
  "web.channel.messages.file": { readonly size: string | number };
  "web.channel.messages.foldDispatch": undefined;
  "web.channel.messages.handedTo": { readonly names: string | number };
  "web.channel.messages.inThread": { readonly address: string | number };
  "web.channel.messages.label": undefined;
  "web.channel.messages.linked": { readonly number: string | number; readonly where: string | number };
  "web.channel.messages.loadingOlder": undefined;
  "web.channel.messages.newBelow": { readonly n: string | number };
  "web.channel.messages.newMessages": undefined;
  "web.channel.messages.notFound": undefined;
  "web.channel.messages.notSent": undefined;
  "web.channel.messages.older": undefined;
  "web.channel.messages.pinned": undefined;
  "web.channel.messages.reactedBy": { readonly emoji: string | number; readonly names: string | number };
  "web.channel.messages.readFailed": { readonly why: string | number };
  "web.channel.messages.replyGone": undefined;
  "web.channel.messages.retrySend": undefined;
  "web.channel.messages.roundFor": { readonly took: string | number; readonly what: string | number };
  "web.channel.messages.searchFailed": { readonly why: string | number };
  "web.channel.messages.searching": undefined;
  "web.channel.messages.sending": undefined;
  "web.channel.messages.sentTo": { readonly who: string | number };
  "web.channel.messages.spent": { readonly spent: string | number };
  "web.channel.messages.start": undefined;
  "web.channel.messages.thinking": undefined;
  "web.channel.messages.toLatest": undefined;
  "web.channel.messages.typing": undefined;
  "web.channel.messages.unfoldDispatch": undefined;
  "web.channel.messages.unread": { readonly n: string | number };
  "web.channel.messages.user": undefined;
  "web.channel.mood.idle": undefined;
  "web.channel.mood.listening": undefined;
  "web.channel.mood.speaking": undefined;
  "web.channel.mood.thinking": undefined;
  "web.channel.mood.unavailable": undefined;
  "web.channel.more.copied": undefined;
  "web.channel.more.copyLink": undefined;
  "web.channel.more.jump": undefined;
  "web.channel.more.label": undefined;
  "web.channel.more.markUnread": undefined;
  "web.channel.more.promoteIssue": undefined;
  "web.channel.more.saveNote": undefined;
  "web.channel.names.everyone": undefined;
  "web.channel.names.everyoneNote": undefined;
  "web.channel.names.issueThread": undefined;
  "web.channel.names.mention.everyone": undefined;
  "web.channel.names.mention.orchestrator": undefined;
  "web.channel.names.mention.user": undefined;
  "web.channel.names.noteRef": undefined;
  "web.channel.names.orchestratorNote": undefined;
  "web.channel.names.talkThread": { readonly who: string | number };
  "web.channel.names.teammateNote": { readonly code: string | number };
  "web.channel.names.thread": undefined;
  "web.channel.newChannel": undefined;
  "web.channel.newChat": undefined;
  "web.channel.nobodyOnIt": undefined;
  "web.channel.noteWidth": undefined;
  "web.channel.orchestrator": undefined;
  "web.channel.orchestratorUnavailable": { readonly why: string | number };
  "web.channel.pins.failed": { readonly why: string | number };
  "web.channel.pins.none": undefined;
  "web.channel.pins.open": undefined;
  "web.channel.pins.title": undefined;
  "web.channel.promote.fallbackTitle": { readonly number: string | number };
  "web.channel.promote.noteContent": undefined;
  "web.channel.promote.noteNote": { readonly where: string | number };
  "web.channel.promote.noteSave": undefined;
  "web.channel.promote.noteSaved": { readonly title: string | number };
  "web.channel.promote.noteTitle": undefined;
  "web.channel.promote.noteType": undefined;
  "web.channel.promote.saveTitle": undefined;
  "web.channel.promote.source": { readonly where: string | number };
  "web.channel.replies": { readonly n: number };
  "web.channel.reply": undefined;
  "web.channel.runsEntry": undefined;
  "web.channel.sayInThread": { readonly name: string | number };
  "web.channel.sendTo": { readonly label: string | number };
  "web.channel.sendToPeople": { readonly label: string | number };
  "web.channel.settings": undefined;
  "web.channel.side": undefined;
  "web.channel.starterFix": undefined;
  "web.channel.starterReview": undefined;
  "web.channel.starterTitle": undefined;
  "web.channel.starterWeekly": undefined;
  "web.channel.switcher.direct": undefined;
  "web.channel.switcher.hint": undefined;
  "web.channel.switcher.newDirect": undefined;
  "web.channel.switcher.none": undefined;
  "web.channel.switcher.open": undefined;
  "web.channel.switcher.title": undefined;
  "web.channel.tab.chat": undefined;
  "web.channel.tab.crons": undefined;
  "web.channel.tab.issues": undefined;
  "web.channel.thread": undefined;
  "web.channel.threadEmpty": undefined;
  "web.channel.threadList.archive": { readonly title: string | number };
  "web.channel.threadList.archived": { readonly n: string | number };
  "web.channel.threadList.none": undefined;
  "web.channel.threadList.notify": undefined;
  "web.channel.threadList.rename": { readonly title: string | number };
  "web.channel.threadList.title": undefined;
  "web.channel.threadList.unarchive": { readonly title: string | number };
  "web.channel.threadWidth": undefined;
  "web.channel.tools.edit": undefined;
  "web.channel.tools.editHint": undefined;
  "web.channel.tools.label": undefined;
  "web.channel.tools.pick": undefined;
  "web.channel.tools.pin": undefined;
  "web.channel.tools.react": undefined;
  "web.channel.tools.removeAsk": undefined;
  "web.channel.tools.reply": undefined;
  "web.channel.tools.thread": undefined;
  "web.channel.tools.unpin": undefined;
  "web.code.filter.added": undefined;
  "web.code.filter.all": undefined;
  "web.code.filter.changesPlaceholder": undefined;
  "web.code.filter.deleted": undefined;
  "web.code.filter.filesPlaceholder": undefined;
  "web.code.filter.historyPlaceholder": undefined;
  "web.code.filter.modified": undefined;
  "web.code.filter.staged": undefined;
  "web.code.list.changedFileSingle": undefined;
  "web.code.list.changedFiles": { readonly n: string | number };
  "web.code.list.loadingCommitFiles": undefined;
  "web.code.list.noChanges": undefined;
  "web.code.list.noChangesHint": undefined;
  "web.code.list.noCommitMatches": undefined;
  "web.code.list.noCommits": undefined;
  "web.code.list.noFiles": undefined;
  "web.code.list.noFilterMatches": undefined;
  "web.code.list.searchResults": { readonly n: string | number };
  "web.code.list.searchingFiles": undefined;
  "web.code.slot.branch": undefined;
  "web.code.slot.detachedHead": undefined;
  "web.code.slot.fetch": undefined;
  "web.code.slot.fetchedAgo": { readonly time: string | number };
  "web.code.slot.fetching": undefined;
  "web.code.slot.filterBranches": undefined;
  "web.code.slot.filterRepos": undefined;
  "web.code.slot.justNow": undefined;
  "web.code.slot.mainWorktree": undefined;
  "web.code.slot.neverFetched": undefined;
  "web.code.slot.noBranches": undefined;
  "web.code.slot.noRepo": undefined;
  "web.code.slot.noWorktrees": undefined;
  "web.code.slot.pull": undefined;
  "web.code.slot.pulling": undefined;
  "web.code.slot.repo": undefined;
  "web.code.slot.sync": undefined;
  "web.code.slot.worktree": undefined;
  "web.code.tab.changes": undefined;
  "web.code.tab.files": undefined;
  "web.code.tab.history": undefined;
  "web.code.title": undefined;
  "web.code.viewer.copiedPath": undefined;
  "web.code.viewer.emptyHint": undefined;
  "web.code.viewer.emptyTitle": undefined;
  "web.code.viewer.ignoreWhitespace": undefined;
  "web.code.viewer.nativeCommitHint": { readonly sha: string | number };
  "web.code.viewer.nativeDiffHint": { readonly path: string | number };
  "web.code.viewer.nativeFileHint": { readonly path: string | number };
  "web.code.viewer.noRepoHint": undefined;
  "web.code.viewer.noRepoTitle": undefined;
  "web.code.viewer.split": undefined;
  "web.code.viewer.unified": undefined;
  "web.code.viewer.viewDiff": undefined;
  "web.code.viewer.viewOptions": undefined;
  "web.code.viewer.viewSource": undefined;
  "web.code.viewer.wordWrap": undefined;
  "web.connector.connectors.always": undefined;
  "web.connector.connectors.cannotScan": undefined;
  "web.connector.connectors.channel": undefined;
  "web.connector.connectors.connectQq": undefined;
  "web.connector.connectors.digits": undefined;
  "web.connector.connectors.disconnect": undefined;
  "web.connector.connectors.feishuIntro": undefined;
  "web.connector.connectors.gettingQr": undefined;
  "web.connector.connectors.how.feishu": undefined;
  "web.connector.connectors.how.qq": undefined;
  "web.connector.connectors.how.weixin": undefined;
  "web.connector.connectors.intro": undefined;
  "web.connector.connectors.know": undefined;
  "web.connector.connectors.label.feishu": undefined;
  "web.connector.connectors.label.weixin": undefined;
  "web.connector.connectors.lastInbound": undefined;
  "web.connector.connectors.list": undefined;
  "web.connector.connectors.newCode": undefined;
  "web.connector.connectors.noPending": undefined;
  "web.connector.connectors.notes.feishu.0": undefined;
  "web.connector.connectors.notes.feishu.1": undefined;
  "web.connector.connectors.notes.feishu.2": undefined;
  "web.connector.connectors.notes.qq.0": undefined;
  "web.connector.connectors.notes.qq.1": undefined;
  "web.connector.connectors.notes.qq.2": undefined;
  "web.connector.connectors.notes.weixin.0": undefined;
  "web.connector.connectors.notes.weixin.1": undefined;
  "web.connector.connectors.notes.weixin.2": undefined;
  "web.connector.connectors.ok": undefined;
  "web.connector.connectors.pairing": { readonly app: string | number };
  "web.connector.connectors.pairingNote": undefined;
  "web.connector.connectors.paused": { readonly clock: string | number };
  "web.connector.connectors.pending": undefined;
  "web.connector.connectors.pendingCount": { readonly n: string | number };
  "web.connector.connectors.phoneDigits": undefined;
  "web.connector.connectors.qqIntro": undefined;
  "web.connector.connectors.qqPlatform": undefined;
  "web.connector.connectors.qr": { readonly app: string | number };
  "web.connector.connectors.scan": { readonly app: string | number };
  "web.connector.connectors.scanWith": { readonly app: string | number };
  "web.connector.connectors.scanned": undefined;
  "web.connector.connectors.secret": undefined;
  "web.connector.connectors.secretHint": undefined;
  "web.connector.connectors.section.label": undefined;
  "web.connector.connectors.since": undefined;
  "web.connector.connectors.state.connected": undefined;
  "web.connector.connectors.state.off": undefined;
  "web.connector.connectors.state.pairing": undefined;
  "web.connector.connectors.state.paused": undefined;
  "web.connector.connectors.state.scanned": undefined;
  "web.connector.connectors.state.verify": undefined;
  "web.connector.connectors.state.waiting": undefined;
  "web.connector.connectors.user": undefined;
  "web.connector.connectors.weixinIntro": undefined;
  "web.connector.connectors.whichChannel": undefined;
  "web.devtools.actions.apply": undefined;
  "web.devtools.actions.autoRefresh": undefined;
  "web.devtools.actions.clear": undefined;
  "web.devtools.actions.clearHighlight": undefined;
  "web.devtools.actions.close": undefined;
  "web.devtools.actions.copied": undefined;
  "web.devtools.actions.copy": undefined;
  "web.devtools.actions.detach": undefined;
  "web.devtools.actions.disconnect": undefined;
  "web.devtools.actions.exportBundle": undefined;
  "web.devtools.actions.exportTrajectory": undefined;
  "web.devtools.actions.exporting": undefined;
  "web.devtools.actions.inspect": undefined;
  "web.devtools.actions.inspectCancel": undefined;
  "web.devtools.actions.jumpToSource": undefined;
  "web.devtools.actions.jumpToTimeline": undefined;
  "web.devtools.actions.jumpToTrajectory": undefined;
  "web.devtools.actions.pause": undefined;
  "web.devtools.actions.refresh": undefined;
  "web.devtools.actions.reset": undefined;
  "web.devtools.actions.resume": undefined;
  "web.devtools.inspector.active": undefined;
  "web.devtools.inspector.noSource": undefined;
  "web.devtools.inspector.surface": undefined;
  "web.devtools.inspector.title": undefined;
  "web.devtools.lab.applied": undefined;
  "web.devtools.lab.disconnectTopic": undefined;
  "web.devtools.lab.disconnectTopicPlaceholder": undefined;
  "web.devtools.lab.resetDone": undefined;
  "web.devtools.lab.rpcDelayMs": undefined;
  "web.devtools.lab.sliceDelayMs": undefined;
  "web.devtools.lab.targetFilter": undefined;
  "web.devtools.lab.targetFilterPlaceholder": undefined;
  "web.devtools.lab.warning": undefined;
  "web.devtools.lanes.all": undefined;
  "web.devtools.lanes.bridgeRpc": undefined;
  "web.devtools.lanes.coreApply": undefined;
  "web.devtools.lanes.gpuiFrame": undefined;
  "web.devtools.lanes.oarWire": undefined;
  "web.devtools.overview.activeClients": undefined;
  "web.devtools.overview.activeSessions": undefined;
  "web.devtools.overview.activeSubscriptions": undefined;
  "web.devtools.overview.bootTime": undefined;
  "web.devtools.overview.bundleExported": { readonly path: string | number; readonly redacted: string | number };
  "web.devtools.overview.bundleMode": undefined;
  "web.devtools.overview.channel": undefined;
  "web.devtools.overview.clients": undefined;
  "web.devtools.overview.dbPath": undefined;
  "web.devtools.overview.graph": undefined;
  "web.devtools.overview.homePath": undefined;
  "web.devtools.overview.installed": undefined;
  "web.devtools.overview.lastFrameMs": undefined;
  "web.devtools.overview.latestSeq": undefined;
  "web.devtools.overview.loopbackUrl": undefined;
  "web.devtools.overview.notInstalled": undefined;
  "web.devtools.overview.notReady": undefined;
  "web.devtools.overview.ready": undefined;
  "web.devtools.overview.runtimes": undefined;
  "web.devtools.overview.sessions": undefined;
  "web.devtools.overview.subscriptions": undefined;
  "web.devtools.overview.version": undefined;
  "web.devtools.overview.watches": undefined;
  "web.devtools.overview.workRoot": undefined;
  "web.devtools.remote.attach": undefined;
  "web.devtools.remote.attaching": undefined;
  "web.devtools.remote.captureShell": undefined;
  "web.devtools.remote.captureWebView": undefined;
  "web.devtools.remote.capturing": undefined;
  "web.devtools.remote.connect": undefined;
  "web.devtools.remote.connected": undefined;
  "web.devtools.remote.disconnect": undefined;
  "web.devtools.remote.discover": undefined;
  "web.devtools.remote.emptyDiscover": undefined;
  "web.devtools.remote.emptyLogs": undefined;
  "web.devtools.remote.emptyTargets": undefined;
  "web.devtools.remote.emptyUi": undefined;
  "web.devtools.remote.height": undefined;
  "web.devtools.remote.invalidJson": undefined;
  "web.devtools.remote.invalidPort": undefined;
  "web.devtools.remote.logsDisable": undefined;
  "web.devtools.remote.logsEnable": undefined;
  "web.devtools.remote.logsTitle": undefined;
  "web.devtools.remote.manualTitle": undefined;
  "web.devtools.remote.navigate": undefined;
  "web.devtools.remote.port": undefined;
  "web.devtools.remote.portPlaceholder": undefined;
  "web.devtools.remote.press": undefined;
  "web.devtools.remote.pressedFeedback": { readonly testId: string | number };
  "web.devtools.remote.query": undefined;
  "web.devtools.remote.resize": undefined;
  "web.devtools.remote.rolePlaceholder": undefined;
  "web.devtools.remote.route": undefined;
  "web.devtools.remote.routePlaceholder": undefined;
  "web.devtools.remote.rpcMethod": undefined;
  "web.devtools.remote.rpcMethodPlaceholder": undefined;
  "web.devtools.remote.rpcParams": undefined;
  "web.devtools.remote.rpcSend": undefined;
  "web.devtools.remote.rpcTitle": undefined;
  "web.devtools.remote.scan": undefined;
  "web.devtools.remote.scanning": undefined;
  "web.devtools.remote.screenshot": undefined;
  "web.devtools.remote.shellTitle": undefined;
  "web.devtools.remote.targets": undefined;
  "web.devtools.remote.testIdPlaceholder": undefined;
  "web.devtools.remote.textPlaceholder": undefined;
  "web.devtools.remote.theme": undefined;
  "web.devtools.remote.themeDark": undefined;
  "web.devtools.remote.themeLight": undefined;
  "web.devtools.remote.toggleTheme": undefined;
  "web.devtools.remote.token": undefined;
  "web.devtools.remote.tokenPlaceholder": undefined;
  "web.devtools.remote.tree": undefined;
  "web.devtools.remote.uiProbeTitle": undefined;
  "web.devtools.remote.viewport": undefined;
  "web.devtools.remote.width": undefined;
  "web.devtools.routes.empty": undefined;
  "web.devtools.routes.searchPlaceholder": undefined;
  "web.devtools.state.agents": undefined;
  "web.devtools.state.caches": undefined;
  "web.devtools.state.channels": undefined;
  "web.devtools.state.collab": undefined;
  "web.devtools.state.counts": undefined;
  "web.devtools.state.emptyCaches": undefined;
  "web.devtools.state.emptyCollab": undefined;
  "web.devtools.state.entries": { readonly count: string | number };
  "web.devtools.state.frontiers": undefined;
  "web.devtools.state.inbox": undefined;
  "web.devtools.state.issues": undefined;
  "web.devtools.state.mediaJobs": undefined;
  "web.devtools.state.noPeers": undefined;
  "web.devtools.state.notes": undefined;
  "web.devtools.state.presence": undefined;
  "web.devtools.state.repos": undefined;
  "web.devtools.state.seq": undefined;
  "web.devtools.state.sessions": undefined;
  "web.devtools.state.slices": undefined;
  "web.devtools.state.ttl": { readonly ms: string | number };
  "web.devtools.state.watchers": { readonly count: string | number };
  "web.devtools.status.disabled": undefined;
  "web.devtools.status.empty": undefined;
  "web.devtools.status.error": { readonly reason: string | number };
  "web.devtools.status.loading": undefined;
  "web.devtools.tabs.lab": undefined;
  "web.devtools.tabs.overview": undefined;
  "web.devtools.tabs.remote": undefined;
  "web.devtools.tabs.routes": undefined;
  "web.devtools.tabs.state": undefined;
  "web.devtools.tabs.timeline": undefined;
  "web.devtools.tabs.trajectory": undefined;
  "web.devtools.timeline.correlationId": { readonly id: string | number };
  "web.devtools.timeline.dropped": { readonly count: string | number };
  "web.devtools.timeline.durationUs": { readonly us: string | number };
  "web.devtools.timeline.empty": undefined;
  "web.devtools.timeline.searchPlaceholder": undefined;
  "web.devtools.timeline.slow": undefined;
  "web.devtools.timeline.slowOnly": undefined;
  "web.devtools.title": undefined;
  "web.devtools.trajectory.allAgents": undefined;
  "web.devtools.trajectory.emptyList": undefined;
  "web.devtools.trajectory.events": undefined;
  "web.devtools.trajectory.exported": { readonly dir: string | number };
  "web.devtools.trajectory.inspectCmd": undefined;
  "web.devtools.trajectory.kind.issueSession": undefined;
  "web.devtools.trajectory.kind.orchestrator": undefined;
  "web.devtools.trajectory.kind.workspaceChat": undefined;
  "web.devtools.trajectory.prompt": undefined;
  "web.devtools.trajectory.rawEntries": undefined;
  "web.devtools.trajectory.rawPayload": undefined;
  "web.devtools.trajectory.replayCmd": undefined;
  "web.devtools.trajectory.selectPrompt": undefined;
  "web.devtools.trajectory.silentError": undefined;
  "web.devtools.trajectory.subagentTree": undefined;
  "web.devtools.trajectory.subagents": undefined;
  "web.devtools.trajectory.systemPrompt": undefined;
  "web.devtools.trajectory.tokens": undefined;
  "web.devtools.trajectory.truncated": { readonly bytes: string | number };
  "web.devtools.trajectory.turnIndex": { readonly index: string | number };
  "web.devtools.trajectory.turns": undefined;
  "web.devtools.trajectory.voyageRecords": undefined;
  "web.farm.chat.channels": undefined;
  "web.farm.chat.enlarge": undefined;
  "web.farm.chat.fold": undefined;
  "web.farm.chat.greeting": undefined;
  "web.farm.chat.send": undefined;
  "web.farm.daily.progress": { readonly progress: string | number; readonly reward: string | number; readonly target: string | number };
  "web.farm.daily.settled": { readonly n: string | number };
  "web.farm.harvest.counts": { readonly commits: string | number; readonly files: string | number };
  "web.farm.harvest.letGo": undefined;
  "web.farm.harvest.repo": { readonly repo: string | number };
  "web.farm.harvest.resolve": undefined;
  "web.farm.harvest.take": { readonly base: string | number };
  "web.farm.helper.askingYou": undefined;
  "web.farm.helper.goReview": undefined;
  "web.farm.helper.idle": { readonly role: string | number };
  "web.farm.helper.openAgents": undefined;
  "web.farm.helper.openChat": undefined;
  "web.farm.helper.openIssue": undefined;
  "web.farm.helper.orchestratorIdle": undefined;
  "web.farm.helper.reviewReady": undefined;
  "web.farm.helper.sowWith": undefined;
  "web.farm.helper.workingOn": undefined;
  "web.farm.hud.backToYard": undefined;
  "web.farm.hud.closeRoof": undefined;
  "web.farm.hud.coins": { readonly n: string | number };
  "web.farm.hud.daily": { readonly done: string | number; readonly total: string | number };
  "web.farm.hud.dawn": undefined;
  "web.farm.hud.dusk": undefined;
  "web.farm.hud.enter": undefined;
  "web.farm.hud.liftRoof": undefined;
  "web.farm.hud.night": undefined;
  "web.farm.hud.noon": undefined;
  "web.farm.hud.overview": undefined;
  "web.farm.hud.phone": undefined;
  "web.farm.hud.resetCamera": undefined;
  "web.farm.hud.shop": undefined;
  "web.farm.hud.town": undefined;
  "web.farm.hud.village": undefined;
  "web.farm.hud.workbench": undefined;
  "web.farm.menu.issues": undefined;
  "web.farm.menu.repos": undefined;
  "web.farm.native.close": undefined;
  "web.farm.native.loading": undefined;
  "web.farm.panel.harvest": { readonly name: string | number };
  "web.farm.panel.helper": { readonly name: string | number };
  "web.farm.panel.shop": undefined;
  "web.farm.panel.sow": { readonly plot: string | number };
  "web.farm.panel.water": { readonly name: string | number };
  "web.farm.phone.again": undefined;
  "web.farm.phone.answer": undefined;
  "web.farm.phone.answered": undefined;
  "web.farm.phone.app.channels": undefined;
  "web.farm.phone.app.games": undefined;
  "web.farm.phone.app.missed": undefined;
  "web.farm.phone.blocks.best": undefined;
  "web.farm.phone.blocks.help": undefined;
  "web.farm.phone.blocks.help2": undefined;
  "web.farm.phone.blocks.help3": undefined;
  "web.farm.phone.blocks.level": undefined;
  "web.farm.phone.blocks.lines": undefined;
  "web.farm.phone.blocks.next": undefined;
  "web.farm.phone.blocks.noRoom": undefined;
  "web.farm.phone.blocks.score": undefined;
  "web.farm.phone.blocks.well": undefined;
  "web.farm.phone.brand": undefined;
  "web.farm.phone.bugs.ended.full": undefined;
  "web.farm.phone.bugs.ended.self": undefined;
  "web.farm.phone.bugs.ended.wall": undefined;
  "web.farm.phone.bugs.field": undefined;
  "web.farm.phone.bugs.help": undefined;
  "web.farm.phone.bugs.help2": undefined;
  "web.farm.phone.bugs.tally": { readonly bugs: string | number; readonly seeds: string | number };
  "web.farm.phone.callOrchestrator": undefined;
  "web.farm.phone.chatTab": undefined;
  "web.farm.phone.decline": undefined;
  "web.farm.phone.declined": undefined;
  "web.farm.phone.dino.crashed": undefined;
  "web.farm.phone.dino.help": undefined;
  "web.farm.phone.dino.help2": undefined;
  "web.farm.phone.dino.road": undefined;
  "web.farm.phone.game.blocks": undefined;
  "web.farm.phone.game.bugs": undefined;
  "web.farm.phone.game.dino": undefined;
  "web.farm.phone.game.merge": undefined;
  "web.farm.phone.game.sokoban": undefined;
  "web.farm.phone.hangUp": undefined;
  "web.farm.phone.key.down": undefined;
  "web.farm.phone.key.left": undefined;
  "web.farm.phone.key.right": undefined;
  "web.farm.phone.key.up": undefined;
  "web.farm.phone.log": undefined;
  "web.farm.phone.manager": undefined;
  "web.farm.phone.merge.field": { readonly n: string | number; readonly top: string | number };
  "web.farm.phone.merge.full": { readonly score: string | number };
  "web.farm.phone.merge.goOn": undefined;
  "web.farm.phone.merge.harvest": undefined;
  "web.farm.phone.merge.help": undefined;
  "web.farm.phone.merge.help2": undefined;
  "web.farm.phone.merge.overKeys": undefined;
  "web.farm.phone.merge.past": { readonly n: string | number };
  "web.farm.phone.merge.reached": { readonly stage: string | number };
  "web.farm.phone.merge.restartAsk": undefined;
  "web.farm.phone.merge.restartKeys": undefined;
  "web.farm.phone.merge.stage.0": undefined;
  "web.farm.phone.merge.stage.1": undefined;
  "web.farm.phone.merge.stage.10": undefined;
  "web.farm.phone.merge.stage.2": undefined;
  "web.farm.phone.merge.stage.3": undefined;
  "web.farm.phone.merge.stage.4": undefined;
  "web.farm.phone.merge.stage.5": undefined;
  "web.farm.phone.merge.stage.6": undefined;
  "web.farm.phone.merge.stage.7": undefined;
  "web.farm.phone.merge.stage.8": undefined;
  "web.farm.phone.merge.stage.9": undefined;
  "web.farm.phone.merge.stages": undefined;
  "web.farm.phone.merge.start": undefined;
  "web.farm.phone.missed": { readonly n: string | number };
  "web.farm.phone.noCalls": undefined;
  "web.farm.phone.noMissed": undefined;
  "web.farm.phone.openChat": undefined;
  "web.farm.phone.paused": undefined;
  "web.farm.phone.phase.idle": undefined;
  "web.farm.phone.phase.live": undefined;
  "web.farm.phone.pressA": { readonly what: string | number };
  "web.farm.phone.resume": undefined;
  "web.farm.phone.ringing": undefined;
  "web.farm.phone.sokoban.again": undefined;
  "web.farm.phone.sokoban.allIn": undefined;
  "web.farm.phone.sokoban.board": { readonly of: string | number; readonly placed: string | number };
  "web.farm.phone.sokoban.done": undefined;
  "web.farm.phone.sokoban.goal": undefined;
  "web.farm.phone.sokoban.help": undefined;
  "web.farm.phone.sokoban.levels.0": undefined;
  "web.farm.phone.sokoban.levels.1": undefined;
  "web.farm.phone.sokoban.levels.2": undefined;
  "web.farm.phone.sokoban.levels.3": undefined;
  "web.farm.phone.sokoban.levels.4": undefined;
  "web.farm.phone.sokoban.moves": { readonly moves: string | number; readonly pushes: string | number };
  "web.farm.phone.sokoban.next": undefined;
  "web.farm.phone.sokoban.restart": undefined;
  "web.farm.phone.sokoban.title": { readonly level: string | number; readonly of: string | number };
  "web.farm.phone.sokoban.undo": undefined;
  "web.farm.phone.start": undefined;
  "web.farm.plotOf": { readonly name: string | number };
  "web.farm.shop.buy": undefined;
  "web.farm.shop.coins": { readonly n: string | number };
  "web.farm.shop.decorations": undefined;
  "web.farm.shop.decorationsNote": undefined;
  "web.farm.shop.owned": undefined;
  "web.farm.shop.price": { readonly n: string | number };
  "web.farm.shop.retry": undefined;
  "web.farm.shop.settledToday": { readonly n: string | number };
  "web.farm.shop.templates": undefined;
  "web.farm.shop.templatesNote": undefined;
  "web.farm.shop.todayTasks": undefined;
  "web.farm.shop.useNow": undefined;
  "web.farm.sow.draft": undefined;
  "web.farm.sow.homeless": undefined;
  "web.farm.sow.how": { readonly repo: string | number };
  "web.farm.sow.jobHint": undefined;
  "web.farm.sow.kinds": undefined;
  "web.farm.sow.makeRepo": undefined;
  "web.farm.sow.noRepos": undefined;
  "web.farm.sow.orchestratorPicks": undefined;
  "web.farm.sow.own": undefined;
  "web.farm.sow.plantIn": { readonly repo: string | number };
  "web.farm.sow.recent": undefined;
  "web.farm.sow.retry": undefined;
  "web.farm.sow.start": undefined;
  "web.farm.sow.toMap": undefined;
  "web.farm.sow.who": undefined;
  "web.farm.water.drops.0": undefined;
  "web.farm.water.drops.1": undefined;
  "web.farm.water.drops.2": undefined;
  "web.farm.water.drops.3": undefined;
  "web.farm.water.hint": undefined;
  "web.farm.water.idle": undefined;
  "web.farm.water.moved": undefined;
  "web.farm.water.thread": undefined;
  "web.farm.water.water": undefined;
  "web.farm.water.working": undefined;
  "web.inbox.tray.idle": undefined;
  "web.inbox.tray.off": undefined;
  "web.inbox.tray.unread": { readonly n: string | number };
  "web.inbox.tray.working": { readonly n: number };
  "web.issue.acceptance.beforeSet": { readonly row: string | number };
  "web.issue.acceptance.failed": { readonly n: string | number };
  "web.issue.acceptance.passed": { readonly passed: string | number; readonly total: string | number };
  "web.issue.acceptance.pending": { readonly n: string | number };
  "web.issue.acceptance.pickRow": undefined;
  "web.issue.acceptance.setBefore": undefined;
  "web.issue.acceptance.title": undefined;
  "web.issue.activity.date": { readonly d: string | number; readonly m: string | number };
  "web.issue.activity.dateYear": { readonly d: string | number; readonly m: string | number; readonly y: string | number };
  "web.issue.activity.empty": undefined;
  "web.issue.activity.emptyComments": undefined;
  "web.issue.activity.filterAll": undefined;
  "web.issue.activity.filterComments": undefined;
  "web.issue.activity.folded": { readonly n: string | number };
  "web.issue.activity.title": undefined;
  "web.issue.activity.today": undefined;
  "web.issue.activity.yesterday": undefined;
  "web.issue.acts.carry": undefined;
  "web.issue.acts.goesOn": { readonly helper: string | number };
  "web.issue.acts.moving": undefined;
  "web.issue.acts.notSaid": undefined;
  "web.issue.acts.rejectWith": undefined;
  "web.issue.acts.reopened": undefined;
  "web.issue.acts.sayAgain": undefined;
  "web.issue.acts.sending": undefined;
  "web.issue.acts.takeBack": undefined;
  "web.issue.attachments.attachFile": undefined;
  "web.issue.attachments.count": { readonly n: number };
  "web.issue.attachments.remove": { readonly name: string | number };
  "web.issue.attachments.title": undefined;
  "web.issue.attachments.uploadFailed": { readonly why: string | number };
  "web.issue.attachments.uploading": { readonly name: string | number };
  "web.issue.board.earlier": { readonly n: string | number };
  "web.issue.board.empty.backlog": undefined;
  "web.issue.board.empty.canceled": undefined;
  "web.issue.board.empty.done": undefined;
  "web.issue.board.empty.in_progress": undefined;
  "web.issue.board.empty.in_review": undefined;
  "web.issue.board.empty.todo": undefined;
  "web.issue.board.emptyGuide.backlogBody": undefined;
  "web.issue.board.emptyGuide.backlogTitle": undefined;
  "web.issue.board.emptyGuide.canceledBody": undefined;
  "web.issue.board.emptyGuide.canceledTitle": undefined;
  "web.issue.board.emptyGuide.doneBody": undefined;
  "web.issue.board.emptyGuide.doneTitle": undefined;
  "web.issue.board.emptyGuide.filtered": undefined;
  "web.issue.board.emptyGuide.in_progressBody": undefined;
  "web.issue.board.emptyGuide.in_progressTitle": undefined;
  "web.issue.board.emptyGuide.in_reviewBody": undefined;
  "web.issue.board.emptyGuide.in_reviewTitle": undefined;
  "web.issue.board.emptyGuide.todoBody": undefined;
  "web.issue.board.emptyGuide.todoTitle": undefined;
  "web.issue.board.moveFailed": undefined;
  "web.issue.board.putBack": undefined;
  "web.issue.board.recent": undefined;
  "web.issue.board.retryMove": undefined;
  "web.issue.board.whichLane": undefined;
  "web.issue.boardLabels.grouping.agent": undefined;
  "web.issue.boardLabels.grouping.none": undefined;
  "web.issue.boardLabels.grouping.repo": undefined;
  "web.issue.boardLabels.grouping.status": undefined;
  "web.issue.boardLabels.newIssue": undefined;
  "web.issue.boardLabels.ordering.created": undefined;
  "web.issue.boardLabels.ordering.manual": undefined;
  "web.issue.boardLabels.ordering.priority": undefined;
  "web.issue.boardLabels.ordering.updated": undefined;
  "web.issue.boardLabels.view.board": undefined;
  "web.issue.boardLabels.view.calendar": undefined;
  "web.issue.boardLabels.view.list": undefined;
  "web.issue.boardLabels.view.timeline": undefined;
  "web.issue.calendar.collapseDay": undefined;
  "web.issue.calendar.monthTitle": { readonly month: string | number; readonly year: string | number };
  "web.issue.calendar.moreItems": { readonly n: string | number };
  "web.issue.calendar.newOnDate": { readonly date: string | number };
  "web.issue.calendar.nextMonth": undefined;
  "web.issue.calendar.prevMonth": undefined;
  "web.issue.card.assignHelper": undefined;
  "web.issue.card.cron": undefined;
  "web.issue.card.liveChat": { readonly name: string | number };
  "web.issue.card.liveTerminal": { readonly name: string | number };
  "web.issue.card.lost": undefined;
  "web.issue.card.missing": { readonly what: string | number };
  "web.issue.card.missingFlag": undefined;
  "web.issue.card.noHelper": undefined;
  "web.issue.card.nth": { readonly n: string | number };
  "web.issue.card.open": { readonly took: string | number };
  "web.issue.card.orchestrator": undefined;
  "web.issue.card.orchestratorWorking": undefined;
  "web.issue.card.pickFirst": undefined;
  "web.issue.card.queued": undefined;
  "web.issue.card.quiet": { readonly took: string | number };
  "web.issue.card.refining": { readonly name: string | number };
  "web.issue.card.run": { readonly n: string | number };
  "web.issue.card.runs": { readonly n: number };
  "web.issue.card.used": { readonly took: string | number };
  "web.issue.card.waiting": { readonly ago: string | number };
  "web.issue.card.written": { readonly ago: string | number };
  "web.issue.changedTo": { readonly field: string | number; readonly value: string | number };
  "web.issue.changes.behind": { readonly base: string | number; readonly n: string | number };
  "web.issue.changes.binary": undefined;
  "web.issue.changes.check.failed": undefined;
  "web.issue.changes.check.not_configured": undefined;
  "web.issue.changes.check.passed": undefined;
  "web.issue.changes.checkOutput": undefined;
  "web.issue.changes.commits": { readonly n: string | number };
  "web.issue.changes.conflict": { readonly base: string | number };
  "web.issue.changes.conflictMark": undefined;
  "web.issue.changes.counts": { readonly commits: string | number; readonly files: string | number };
  "web.issue.changes.files": { readonly n: string | number };
  "web.issue.changes.mergedCommit": undefined;
  "web.issue.changes.moved": undefined;
  "web.issue.changes.none": undefined;
  "web.issue.changes.projectCheck": undefined;
  "web.issue.changes.reading": undefined;
  "web.issue.changes.resolve": undefined;
  "web.issue.changes.resolveHow": { readonly base: string | number };
  "web.issue.changes.reviewVersion": undefined;
  "web.issue.changes.sinceReview": undefined;
  "web.issue.changes.uncommitted": { readonly n: string | number };
  "web.issue.changes.unreadable": undefined;
  "web.issue.close.cancel": undefined;
  "web.issue.close.completable": undefined;
  "web.issue.close.completeWithoutDiff": undefined;
  "web.issue.close.notCompletable": { readonly who: string | number };
  "web.issue.close.review": undefined;
  "web.issue.close.stopAndCancel": undefined;
  "web.issue.close.title": { readonly issue: string | number };
  "web.issue.close.working": { readonly who: string | number };
  "web.issue.conversation.closedHint": undefined;
  "web.issue.conversation.closedPlaceholder": undefined;
  "web.issue.conversation.placeholder": undefined;
  "web.issue.conversation.postComment": undefined;
  "web.issue.conversation.sendHint": undefined;
  "web.issue.dates.clearDate": undefined;
  "web.issue.dates.dueAt": undefined;
  "web.issue.dates.notSet": undefined;
  "web.issue.dates.startAt": undefined;
  "web.issue.deps.blockedBy": undefined;
  "web.issue.deps.blockedByChip": { readonly n: string | number };
  "web.issue.deps.clear": undefined;
  "web.issue.deps.none": undefined;
  "web.issue.deps.pick": undefined;
  "web.issue.detail.answer": undefined;
  "web.issue.detail.answerTo": { readonly question: string | number };
  "web.issue.detail.answered": undefined;
  "web.issue.detail.changedFiles": undefined;
  "web.issue.detail.changesUnread": undefined;
  "web.issue.detail.closedAt": undefined;
  "web.issue.detail.conflict": { readonly base: string | number; readonly files: string | number };
  "web.issue.detail.copyPath": undefined;
  "web.issue.detail.crew": undefined;
  "web.issue.detail.cwd": undefined;
  "web.issue.detail.deleteIssue": undefined;
  "web.issue.detail.deliver": undefined;
  "web.issue.detail.discardIssue": undefined;
  "web.issue.detail.discardQuestion": { readonly n: string | number };
  "web.issue.detail.evidence": undefined;
  "web.issue.detail.fileCount": { readonly n: string | number };
  "web.issue.detail.from": undefined;
  "web.issue.detail.fromCron": undefined;
  "web.issue.detail.full": undefined;
  "web.issue.detail.helper": undefined;
  "web.issue.detail.job": undefined;
  "web.issue.detail.made": undefined;
  "web.issue.detail.model": undefined;
  "web.issue.detail.next": undefined;
  "web.issue.detail.noAnswer": undefined;
  "web.issue.detail.noChanges": undefined;
  "web.issue.detail.noCriteria": { readonly answer: boolean };
  "web.issue.detail.noRepo": undefined;
  "web.issue.detail.noRuns": undefined;
  "web.issue.detail.nothingToSee": undefined;
  "web.issue.detail.now": undefined;
  "web.issue.detail.openTrajectory": undefined;
  "web.issue.detail.opened": undefined;
  "web.issue.detail.orchestratorStuck": undefined;
  "web.issue.detail.priority": undefined;
  "web.issue.detail.profile": undefined;
  "web.issue.detail.progress": undefined;
  "web.issue.detail.properties": undefined;
  "web.issue.detail.rejectLabel": undefined;
  "web.issue.detail.rejectWhere": undefined;
  "web.issue.detail.rejected": undefined;
  "web.issue.detail.rename": undefined;
  "web.issue.detail.repo": undefined;
  "web.issue.detail.resolved": undefined;
  "web.issue.detail.reviewed": undefined;
  "web.issue.detail.runCount": { readonly n: number };
  "web.issue.detail.runs": undefined;
  "web.issue.detail.sayIt": undefined;
  "web.issue.detail.since": { readonly clock: string | number };
  "web.issue.detail.started": undefined;
  "web.issue.detail.status": undefined;
  "web.issue.detail.tell": { readonly who: string | number };
  "web.issue.detail.tellIdle": undefined;
  "web.issue.detail.tellSection": undefined;
  "web.issue.detail.tellWorking": undefined;
  "web.issue.detail.time": undefined;
  "web.issue.detail.took": undefined;
  "web.issue.detail.trail": undefined;
  "web.issue.detail.unsure": undefined;
  "web.issue.detail.waiting": undefined;
  "web.issue.detail.who": undefined;
  "web.issue.detail.yours": undefined;
  "web.issue.digest.emptyHealth": undefined;
  "web.issue.digest.healthLastCommit": { readonly ago: string | number };
  "web.issue.digest.healthProgress": { readonly review: string | number; readonly working: string | number };
  "web.issue.digest.healthTitle": undefined;
  "web.issue.digest.pendingCount": { readonly n: string | number };
  "web.issue.digest.progressTitle": undefined;
  "web.issue.digest.quiet": undefined;
  "web.issue.digest.refresh": undefined;
  "web.issue.digest.runsLine": {
    readonly completed: string | number;
    readonly failed: string | number;
    readonly interrupted: string | number;
    readonly total: string | number;
  };
  "web.issue.digest.subtitle": undefined;
  "web.issue.digest.title": undefined;
  "web.issue.digest.triageApply": undefined;
  "web.issue.digest.triageConfirm": undefined;
  "web.issue.digest.triageConfirmAll": undefined;
  "web.issue.digest.triageDismiss": undefined;
  "web.issue.digest.triageEmpty": undefined;
  "web.issue.digest.triageTitle": undefined;
  "web.issue.display.boardNote": undefined;
  "web.issue.display.defaultNote": undefined;
  "web.issue.display.densities.comfortable": undefined;
  "web.issue.display.densities.compact": undefined;
  "web.issue.display.density": undefined;
  "web.issue.display.field.agent": undefined;
  "web.issue.display.field.dates": undefined;
  "web.issue.display.field.number": undefined;
  "web.issue.display.field.owner": undefined;
  "web.issue.display.field.preview": undefined;
  "web.issue.display.field.priority": undefined;
  "web.issue.display.field.progress": undefined;
  "web.issue.display.field.repo": undefined;
  "web.issue.display.field.tags": undefined;
  "web.issue.display.fields": undefined;
  "web.issue.display.keyAll": undefined;
  "web.issue.display.keyMove": undefined;
  "web.issue.display.keyNew": undefined;
  "web.issue.display.keyOpen": undefined;
  "web.issue.display.keyPeek": undefined;
  "web.issue.display.keys": undefined;
  "web.issue.display.listGroup": undefined;
  "web.issue.display.order": undefined;
  "web.issue.display.orderNote": undefined;
  "web.issue.display.reset": undefined;
  "web.issue.display.show": undefined;
  "web.issue.error.goSettings": undefined;
  "web.issue.error.missingApiKey": undefined;
  "web.issue.family.addChildAction": undefined;
  "web.issue.family.addChildPlaceholder": undefined;
  "web.issue.family.children": undefined;
  "web.issue.family.compactProgress": { readonly done: string | number; readonly total: string | number };
  "web.issue.family.dagTitle": undefined;
  "web.issue.family.filterAll": undefined;
  "web.issue.family.groupByBlocker": undefined;
  "web.issue.family.groupByOwner": undefined;
  "web.issue.family.groupByStatus": undefined;
  "web.issue.family.noParent": undefined;
  "web.issue.family.openInFull": undefined;
  "web.issue.family.parent": undefined;
  "web.issue.family.subProgress": { readonly done: string | number; readonly total: string | number };
  "web.issue.github.branches": { readonly base: string | number; readonly head: string | number };
  "web.issue.github.checksLabel": { readonly failed: string | number; readonly passed: string | number; readonly pending: string | number };
  "web.issue.github.group": undefined;
  "web.issue.github.kinds.issue": undefined;
  "web.issue.github.kinds.pull_request": undefined;
  "web.issue.github.open": { readonly ref: string | number };
  "web.issue.github.ref": { readonly n: string | number; readonly repo: string | number };
  "web.issue.github.states.closed": undefined;
  "web.issue.github.states.completed": undefined;
  "web.issue.github.states.draft": undefined;
  "web.issue.github.states.merged": undefined;
  "web.issue.github.states.open": undefined;
  "web.issue.groupBy.agent": undefined;
  "web.issue.groupBy.label": undefined;
  "web.issue.groupBy.noParent": undefined;
  "web.issue.groupBy.none": undefined;
  "web.issue.groupBy.owner": undefined;
  "web.issue.groupBy.parent": undefined;
  "web.issue.groupBy.priority": undefined;
  "web.issue.groupBy.repo": undefined;
  "web.issue.hierarchy.all": undefined;
  "web.issue.hierarchy.label": undefined;
  "web.issue.hierarchy.parents_only": undefined;
  "web.issue.hierarchy.top_level": undefined;
  "web.issue.issue.and": undefined;
  "web.issue.issue.asking": { readonly n: number; readonly who: string | number };
  "web.issue.issue.askingLine": undefined;
  "web.issue.issue.canceled": undefined;
  "web.issue.issue.change.A.label": undefined;
  "web.issue.issue.change.A.mark": undefined;
  "web.issue.issue.change.D.label": undefined;
  "web.issue.issue.change.D.mark": undefined;
  "web.issue.issue.change.M.label": undefined;
  "web.issue.issue.change.M.mark": undefined;
  "web.issue.issue.changes": {
    readonly added: string | number;
    readonly base: string | number;
    readonly branch: string | number;
    readonly commits: string | number;
    readonly removed: string | number;
  };
  "web.issue.issue.changesUncommitted": {
    readonly added: string | number;
    readonly base: string | number;
    readonly branch: string | number;
    readonly commits: string | number;
    readonly removed: string | number;
    readonly uncommitted: string | number;
  };
  "web.issue.issue.conflict": { readonly base: string | number };
  "web.issue.issue.doing": { readonly action: string | number };
  "web.issue.issue.doingLabel": { readonly action: string | number; readonly label: string | number };
  "web.issue.issue.editing": { readonly who: string | number };
  "web.issue.issue.failed": undefined;
  "web.issue.issue.handedBack": { readonly who: string | number };
  "web.issue.issue.history": { readonly line: string | number; readonly n: string | number };
  "web.issue.issue.historyItem": { readonly id: string | number; readonly name: string | number };
  "web.issue.issue.interrupted": undefined;
  "web.issue.issue.justNow": undefined;
  "web.issue.issue.main": undefined;
  "web.issue.issue.quiet": { readonly who: string | number };
  "web.issue.issue.quietLine": undefined;
  "web.issue.issue.ran": { readonly n: string | number };
  "web.issue.issue.reopenLine": undefined;
  "web.issue.issue.reviewAfterFailedCheck": undefined;
  "web.issue.issue.reviewed": undefined;
  "web.issue.issue.since": { readonly span: string | number };
  "web.issue.issue.stuck": undefined;
  "web.issue.issue.used": { readonly span: string | number };
  "web.issue.issue.who": { readonly name: string | number };
  "web.issue.issue.whoRuntime": { readonly name: string | number; readonly runtime: string | number };
  "web.issue.later": undefined;
  "web.issue.list.all": undefined;
  "web.issue.list.empty": undefined;
  "web.issue.list.emptyFiltered": undefined;
  "web.issue.list.emptyFilteredTitle": undefined;
  "web.issue.list.emptyTitle": undefined;
  "web.issue.list.fold": { readonly group: string | number };
  "web.issue.list.noRepo": undefined;
  "web.issue.list.unfold": { readonly group: string | number };
  "web.issue.list.writeIn": { readonly group: string | number };
  "web.issue.marks.priority": { readonly word: string | number };
  "web.issue.never": undefined;
  "web.issue.new.card": undefined;
  "web.issue.new.discardAgain": undefined;
  "web.issue.new.editsKept": undefined;
  "web.issue.new.goRepos": undefined;
  "web.issue.new.goRuntimes": undefined;
  "web.issue.new.machine": undefined;
  "web.issue.new.machineAuto": undefined;
  "web.issue.new.missingRepo": undefined;
  "web.issue.new.missingRuntime": undefined;
  "web.issue.new.placeholder": undefined;
  "web.issue.new.title": undefined;
  "web.issue.new.words": undefined;
  "web.issue.noHelper": undefined;
  "web.issue.orchestrator": undefined;
  "web.issue.owner.anyone": undefined;
  "web.issue.owner.expertsGroup": undefined;
  "web.issue.owner.label": undefined;
  "web.issue.owner.mine": undefined;
  "web.issue.owner.peopleGroup": undefined;
  "web.issue.owner.pick": undefined;
  "web.issue.owner.search": undefined;
  "web.issue.owner.self": undefined;
  "web.issue.owner.selfNamed": { readonly name: string | number };
  "web.issue.owner.unassigned": undefined;
  "web.issue.page.allHelpers": undefined;
  "web.issue.page.allRepos": undefined;
  "web.issue.page.allStatuses": undefined;
  "web.issue.page.backToBoard": undefined;
  "web.issue.page.byHelper": undefined;
  "web.issue.page.byRepo": undefined;
  "web.issue.page.byStatus": undefined;
  "web.issue.page.clear": undefined;
  "web.issue.page.filter": undefined;
  "web.issue.page.find": undefined;
  "web.issue.page.findLabel": undefined;
  "web.issue.page.historyUnread": undefined;
  "web.issue.page.missing": { readonly what: string | number };
  "web.issue.page.notDrafted": { readonly why: string | number };
  "web.issue.page.notFound": undefined;
  "web.issue.page.notFoundLine": { readonly id: string | number };
  "web.issue.page.pickFirst": undefined;
  "web.issue.page.refresh": undefined;
  "web.issue.page.refreshing": undefined;
  "web.issue.page.shown": { readonly of: string | number; readonly shown: string | number };
  "web.issue.page.todoAndInProgress": undefined;
  "web.issue.page.view": undefined;
  "web.issue.peek.close": undefined;
  "web.issue.peek.compareBadge": undefined;
  "web.issue.peek.expand": undefined;
  "web.issue.reading": undefined;
  "web.issue.receipt.branch": undefined;
  "web.issue.receipt.branchPlaceholder": undefined;
  "web.issue.receipt.hint": undefined;
  "web.issue.receipt.kind": undefined;
  "web.issue.receipt.kinds.answer": undefined;
  "web.issue.receipt.kinds.commit": undefined;
  "web.issue.receipt.kinds.none": undefined;
  "web.issue.receipt.kinds.note": undefined;
  "web.issue.receipt.kinds.pull_request": undefined;
  "web.issue.receipt.missing.noteId": undefined;
  "web.issue.receipt.missing.sha": undefined;
  "web.issue.receipt.missing.summary": undefined;
  "web.issue.receipt.missing.url": undefined;
  "web.issue.receipt.noteId": undefined;
  "web.issue.receipt.noteIdPlaceholder": undefined;
  "web.issue.receipt.noteTitle": undefined;
  "web.issue.receipt.noteTitlePlaceholder": undefined;
  "web.issue.receipt.number": undefined;
  "web.issue.receipt.numberPlaceholder": undefined;
  "web.issue.receipt.openNote": undefined;
  "web.issue.receipt.openPr": undefined;
  "web.issue.receipt.sha": undefined;
  "web.issue.receipt.shaPlaceholder": undefined;
  "web.issue.receipt.summary": undefined;
  "web.issue.receipt.summaryOptional": undefined;
  "web.issue.receipt.summaryPlaceholder": undefined;
  "web.issue.receipt.title": undefined;
  "web.issue.receipt.url": undefined;
  "web.issue.receipt.urlPlaceholder": undefined;
  "web.issue.relations.channels": undefined;
  "web.issue.relations.clear": undefined;
  "web.issue.relations.duplicate": undefined;
  "web.issue.relations.duplicateChip": { readonly n: string | number };
  "web.issue.relations.extraProjects": undefined;
  "web.issue.relations.none": undefined;
  "web.issue.relations.pick": undefined;
  "web.issue.relations.related": undefined;
  "web.issue.relations.relatedChip": { readonly n: string | number };
  "web.issue.relations.title": undefined;
  "web.issue.reopen.line": { readonly issue: string | number };
  "web.issue.reopen.reopen": undefined;
  "web.issue.reopen.title": undefined;
  "web.issue.reopen.what": undefined;
  "web.issue.reopen.whatLabel": undefined;
  "web.issue.run.heard": { readonly n: number };
  "web.issue.run.working": undefined;
  "web.issue.scope.label": undefined;
  "web.issue.sheet.less": undefined;
  "web.issue.sheet.more": undefined;
  "web.issue.tags.add": undefined;
  "web.issue.tags.allTags": undefined;
  "web.issue.tags.byTag": undefined;
  "web.issue.tags.create": { readonly tag: string | number };
  "web.issue.tags.empty": undefined;
  "web.issue.tags.label": undefined;
  "web.issue.tags.placeholder": undefined;
  "web.issue.tags.remove": { readonly tag: string | number };
  "web.issue.task.repo": undefined;
  "web.issue.task.written": undefined;
  "web.issue.timeline.collapseChildren": undefined;
  "web.issue.timeline.emptyScheduled": undefined;
  "web.issue.timeline.emptyScheduledHint": undefined;
  "web.issue.timeline.expandChildren": undefined;
  "web.issue.timeline.issuesColumn": undefined;
  "web.issue.timeline.overdue": undefined;
  "web.issue.timeline.rolledUp": undefined;
  "web.issue.timeline.scale.label": undefined;
  "web.issue.timeline.scale.month": undefined;
  "web.issue.timeline.scale.quarter": undefined;
  "web.issue.timeline.scale.week": undefined;
  "web.issue.timeline.scheduleFilter": undefined;
  "web.issue.timeline.scheduleToday": undefined;
  "web.issue.timeline.scheduled": undefined;
  "web.issue.timeline.scheduledCount": { readonly n: string | number };
  "web.issue.timeline.today": undefined;
  "web.issue.timeline.unscheduled": undefined;
  "web.issue.timeline.unscheduledTitle": undefined;
  "web.issue.timeline.weekday.fri": undefined;
  "web.issue.timeline.weekday.mon": undefined;
  "web.issue.timeline.weekday.sat": undefined;
  "web.issue.timeline.weekday.sun": undefined;
  "web.issue.timeline.weekday.thu": undefined;
  "web.issue.timeline.weekday.tue": undefined;
  "web.issue.timeline.weekday.wed": undefined;
  "web.issue.todo.addDescription": undefined;
  "web.issue.todo.againHint": undefined;
  "web.issue.todo.answerHint": undefined;
  "web.issue.todo.answerTo": { readonly question: string | number };
  "web.issue.todo.create": undefined;
  "web.issue.todo.description": undefined;
  "web.issue.todo.descriptionHint": undefined;
  "web.issue.todo.doneEditing": undefined;
  "web.issue.todo.draft": undefined;
  "web.issue.todo.edit": undefined;
  "web.issue.todo.firstRepo": undefined;
  "web.issue.todo.inQueue": { readonly ago: string | number };
  "web.issue.todo.markReady": undefined;
  "web.issue.todo.mountLocalLink": undefined;
  "web.issue.todo.newRepo": undefined;
  "web.issue.todo.newRepoLink": undefined;
  "web.issue.todo.pickForMe": undefined;
  "web.issue.todo.pickHelper": undefined;
  "web.issue.todo.polish": undefined;
  "web.issue.todo.priority": undefined;
  "web.issue.todo.questions": { readonly n: number };
  "web.issue.todo.questionsLine": undefined;
  "web.issue.todo.queued": undefined;
  "web.issue.todo.readOnly.canceled": undefined;
  "web.issue.todo.readOnly.done": undefined;
  "web.issue.todo.redraft": undefined;
  "web.issue.todo.refining": { readonly who: string | number };
  "web.issue.todo.refiningLine": undefined;
  "web.issue.todo.removeAttachments": { readonly n: string | number };
  "web.issue.todo.removeBody": undefined;
  "web.issue.todo.removeChildren": { readonly n: string | number };
  "web.issue.todo.removeQuestion": { readonly n: string | number };
  "web.issue.todo.reopen": undefined;
  "web.issue.todo.reopenTo": { readonly status: string | number };
  "web.issue.todo.reopenWhere": undefined;
  "web.issue.todo.repoActions": undefined;
  "web.issue.todo.repoHint": undefined;
  "web.issue.todo.repoName": undefined;
  "web.issue.todo.save": undefined;
  "web.issue.todo.status": undefined;
  "web.issue.todo.talk": undefined;
  "web.issue.todo.title": undefined;
  "web.issue.todo.titleHint": undefined;
  "web.issue.todo.unqueue": undefined;
  "web.issue.todo.whatHint": undefined;
  "web.issue.todo.whatLabel": undefined;
  "web.issue.todo.whichRepo": undefined;
  "web.issue.trigger.comment": undefined;
  "web.issue.trigger.commentNumbered": { readonly id: string | number };
  "web.issue.trigger.cron": undefined;
  "web.issue.trigger.issue": undefined;
  "web.issue.trigger.missed": undefined;
  "web.issue.trigger.refine": undefined;
  "web.issue.trigger.runtime": undefined;
  "web.library.content.artifactType.all": undefined;
  "web.library.content.artifacts": undefined;
  "web.library.content.emptyHint": undefined;
  "web.library.content.emptyTitle": undefined;
  "web.library.content.exportArtifact": undefined;
  "web.library.content.inspector.copiedPath": undefined;
  "web.library.content.inspector.copyPath": undefined;
  "web.library.content.inspector.openExternal": undefined;
  "web.library.content.inspector.reveal": undefined;
  "web.library.content.inspector.saveAs": undefined;
  "web.library.content.inspector.stopAudio": undefined;
  "web.library.content.installedApps": undefined;
  "web.library.content.installedAppsEmpty": undefined;
  "web.library.content.issueCreated": undefined;
  "web.library.content.media": undefined;
  "web.library.content.new": undefined;
  "web.library.content.newFromTemplate": undefined;
  "web.library.content.noteTypeHint.base": undefined;
  "web.library.content.noteTypeHint.canvas": undefined;
  "web.library.content.noteTypeHint.doc": undefined;
  "web.library.content.noteTypeHint.media": undefined;
  "web.library.content.pin": undefined;
  "web.library.content.pinned": undefined;
  "web.library.content.pinnedEmpty": undefined;
  "web.library.content.pinnedToast": undefined;
  "web.library.content.recent": undefined;
  "web.library.content.search.empty": undefined;
  "web.library.content.search.placeholder": undefined;
  "web.library.content.search.scopeAll": undefined;
  "web.library.content.search.scopeArtifacts": undefined;
  "web.library.content.search.scopeMedia": undefined;
  "web.library.content.search.title": undefined;
  "web.library.content.search.typeMedia": undefined;
  "web.library.content.searchAll": undefined;
  "web.library.content.sidebarToggle": undefined;
  "web.library.content.templates.cat.ai": undefined;
  "web.library.content.templates.cat.apps": undefined;
  "web.library.content.templates.cat.deliverable": undefined;
  "web.library.content.templates.cat.engineering": undefined;
  "web.library.content.templates.cat.note": undefined;
  "web.library.content.templates.cat.recommended": undefined;
  "web.library.content.templates.cat.whiteboard": undefined;
  "web.library.content.templates.empty": undefined;
  "web.library.content.templates.items.aiAudio.desc": undefined;
  "web.library.content.templates.items.aiAudio.name": undefined;
  "web.library.content.templates.items.aiImage.desc": undefined;
  "web.library.content.templates.items.aiImage.name": undefined;
  "web.library.content.templates.items.aiSpeech.desc": undefined;
  "web.library.content.templates.items.aiSpeech.name": undefined;
  "web.library.content.templates.items.artDashboard.desc": undefined;
  "web.library.content.templates.items.artDashboard.name": undefined;
  "web.library.content.templates.items.artDesign.desc": undefined;
  "web.library.content.templates.items.artDesign.name": undefined;
  "web.library.content.templates.items.artDesignSystem.desc": undefined;
  "web.library.content.templates.items.artDesignSystem.name": undefined;
  "web.library.content.templates.items.artDiagram.desc": undefined;
  "web.library.content.templates.items.artDiagram.name": undefined;
  "web.library.content.templates.items.artDocs.desc": undefined;
  "web.library.content.templates.items.artDocs.name": undefined;
  "web.library.content.templates.items.artHtml.desc": undefined;
  "web.library.content.templates.items.artHtml.name": undefined;
  "web.library.content.templates.items.artMotion.desc": undefined;
  "web.library.content.templates.items.artMotion.name": undefined;
  "web.library.content.templates.items.artSheet.desc": undefined;
  "web.library.content.templates.items.artSheet.name": undefined;
  "web.library.content.templates.items.artSlides.desc": undefined;
  "web.library.content.templates.items.artSlides.name": undefined;
  "web.library.content.templates.items.artStoryboard.desc": undefined;
  "web.library.content.templates.items.artStoryboard.name": undefined;
  "web.library.content.templates.items.dashDora.desc": undefined;
  "web.library.content.templates.items.dashDora.name": undefined;
  "web.library.content.templates.items.dashSlo.desc": undefined;
  "web.library.content.templates.items.dashSlo.name": undefined;
  "web.library.content.templates.items.designWorkspaceUi.desc": undefined;
  "web.library.content.templates.items.designWorkspaceUi.name": undefined;
  "web.library.content.templates.items.diagCicd.desc": undefined;
  "web.library.content.templates.items.diagCicd.name": undefined;
  "web.library.content.templates.items.diagErd.desc": undefined;
  "web.library.content.templates.items.diagErd.name": undefined;
  "web.library.content.templates.items.diagMicroservices.desc": undefined;
  "web.library.content.templates.items.diagMicroservices.name": undefined;
  "web.library.content.templates.items.diagSequence.desc": undefined;
  "web.library.content.templates.items.diagSequence.name": undefined;
  "web.library.content.templates.items.diagStateMachine.desc": undefined;
  "web.library.content.templates.items.diagStateMachine.name": undefined;
  "web.library.content.templates.items.docAdr.desc": undefined;
  "web.library.content.templates.items.docAdr.name": undefined;
  "web.library.content.templates.items.docApiSpec.desc": undefined;
  "web.library.content.templates.items.docApiSpec.name": undefined;
  "web.library.content.templates.items.docMigration.desc": undefined;
  "web.library.content.templates.items.docMigration.name": undefined;
  "web.library.content.templates.items.docPerf.desc": undefined;
  "web.library.content.templates.items.docPerf.name": undefined;
  "web.library.content.templates.items.docPostmortem.desc": undefined;
  "web.library.content.templates.items.docPostmortem.name": undefined;
  "web.library.content.templates.items.docRfc.desc": undefined;
  "web.library.content.templates.items.docRfc.name": undefined;
  "web.library.content.templates.items.docRunbook.desc": undefined;
  "web.library.content.templates.items.docRunbook.name": undefined;
  "web.library.content.templates.items.docSecurity.desc": undefined;
  "web.library.content.templates.items.docSecurity.name": undefined;
  "web.library.content.templates.items.dsPapertrails.desc": undefined;
  "web.library.content.templates.items.dsPapertrails.name": undefined;
  "web.library.content.templates.items.motionLaunchReel.desc": undefined;
  "web.library.content.templates.items.motionLaunchReel.name": undefined;
  "web.library.content.templates.items.noteBlank.desc": undefined;
  "web.library.content.templates.items.noteBlank.name": undefined;
  "web.library.content.templates.items.noteDaily.desc": undefined;
  "web.library.content.templates.items.noteDaily.name": undefined;
  "web.library.content.templates.items.noteDebug.desc": undefined;
  "web.library.content.templates.items.noteDebug.name": undefined;
  "web.library.content.templates.items.noteMeeting.desc": undefined;
  "web.library.content.templates.items.noteMeeting.name": undefined;
  "web.library.content.templates.items.noteOnboarding.desc": undefined;
  "web.library.content.templates.items.noteOnboarding.name": undefined;
  "web.library.content.templates.items.noteOncall.desc": undefined;
  "web.library.content.templates.items.noteOncall.name": undefined;
  "web.library.content.templates.items.notePrReview.desc": undefined;
  "web.library.content.templates.items.notePrReview.name": undefined;
  "web.library.content.templates.items.noteRelease.desc": undefined;
  "web.library.content.templates.items.noteRelease.name": undefined;
  "web.library.content.templates.items.noteSprintRetro.desc": undefined;
  "web.library.content.templates.items.noteSprintRetro.name": undefined;
  "web.library.content.templates.items.noteTech.desc": undefined;
  "web.library.content.templates.items.noteTech.name": undefined;
  "web.library.content.templates.items.protoApiPlayground.desc": undefined;
  "web.library.content.templates.items.protoApiPlayground.name": undefined;
  "web.library.content.templates.items.protoComponentLab.desc": undefined;
  "web.library.content.templates.items.protoComponentLab.name": undefined;
  "web.library.content.templates.items.protoCssGlassStudio.desc": undefined;
  "web.library.content.templates.items.protoCssGlassStudio.name": undefined;
  "web.library.content.templates.items.protoDeskKanban.desc": undefined;
  "web.library.content.templates.items.protoDeskKanban.name": undefined;
  "web.library.content.templates.items.protoFocusStudio.desc": undefined;
  "web.library.content.templates.items.protoFocusStudio.name": undefined;
  "web.library.content.templates.items.protoParticleLab.desc": undefined;
  "web.library.content.templates.items.protoParticleLab.name": undefined;
  "web.library.content.templates.items.protoSynthPad.desc": undefined;
  "web.library.content.templates.items.protoSynthPad.name": undefined;
  "web.library.content.templates.items.protoTokenCalculator.desc": undefined;
  "web.library.content.templates.items.protoTokenCalculator.name": undefined;
  "web.library.content.templates.items.sheetApiInventory.desc": undefined;
  "web.library.content.templates.items.sheetApiInventory.name": undefined;
  "web.library.content.templates.items.sheetBenchmark.desc": undefined;
  "web.library.content.templates.items.sheetBenchmark.name": undefined;
  "web.library.content.templates.items.sheetTechMatrix.desc": undefined;
  "web.library.content.templates.items.sheetTechMatrix.name": undefined;
  "web.library.content.templates.items.sheetTestMatrix.desc": undefined;
  "web.library.content.templates.items.sheetTestMatrix.name": undefined;
  "web.library.content.templates.items.sheetUiReview.desc": undefined;
  "web.library.content.templates.items.sheetUiReview.name": undefined;
  "web.library.content.templates.items.slidesArchReview.desc": undefined;
  "web.library.content.templates.items.slidesArchReview.name": undefined;
  "web.library.content.templates.items.slidesReleaseDemo.desc": undefined;
  "web.library.content.templates.items.slidesReleaseDemo.name": undefined;
  "web.library.content.templates.items.storyboardProductFilm.desc": undefined;
  "web.library.content.templates.items.storyboardProductFilm.name": undefined;
  "web.library.content.templates.items.wbArch.desc": undefined;
  "web.library.content.templates.items.wbArch.name": undefined;
  "web.library.content.templates.items.wbBlank.desc": undefined;
  "web.library.content.templates.items.wbBlank.name": undefined;
  "web.library.content.templates.items.wbC4.desc": undefined;
  "web.library.content.templates.items.wbC4.name": undefined;
  "web.library.content.templates.items.wbEventStorming.desc": undefined;
  "web.library.content.templates.items.wbEventStorming.name": undefined;
  "web.library.content.templates.items.wbIncidentMap.desc": undefined;
  "web.library.content.templates.items.wbIncidentMap.name": undefined;
  "web.library.content.templates.items.wbJourney.desc": undefined;
  "web.library.content.templates.items.wbJourney.name": undefined;
  "web.library.content.templates.items.wbTimeline.desc": undefined;
  "web.library.content.templates.items.wbTimeline.name": undefined;
  "web.library.content.templates.items.wbTradeoff.desc": undefined;
  "web.library.content.templates.items.wbTradeoff.name": undefined;
  "web.library.content.templates.items.wbWorkshop.desc": undefined;
  "web.library.content.templates.items.wbWorkshop.name": undefined;
  "web.library.content.templates.search": undefined;
  "web.library.content.templates.searchCount": { readonly n: string | number };
  "web.library.content.templates.seed.artDocCalloutTitle": undefined;
  "web.library.content.templates.seed.artDocColItem": undefined;
  "web.library.content.templates.seed.artDocColOwner": undefined;
  "web.library.content.templates.seed.artDocColStatus": undefined;
  "web.library.content.templates.seed.artDocLead": undefined;
  "web.library.content.templates.seed.artDocRow1": undefined;
  "web.library.content.templates.seed.artDocRow2": undefined;
  "web.library.content.templates.seed.artDocTodo": undefined;
  "web.library.content.templates.seed.artProtoBadge": undefined;
  "web.library.content.templates.seed.artProtoCta": undefined;
  "web.library.content.templates.seed.dashDoraCfrCol": undefined;
  "web.library.content.templates.seed.dashDoraDeployCol": undefined;
  "web.library.content.templates.seed.dashDoraLeadCol": undefined;
  "web.library.content.templates.seed.dashDoraMttrCol": undefined;
  "web.library.content.templates.seed.dashDoraP1": undefined;
  "web.library.content.templates.seed.dashDoraP2": undefined;
  "web.library.content.templates.seed.dashDoraP3": undefined;
  "web.library.content.templates.seed.dashDoraP4": undefined;
  "web.library.content.templates.seed.dashDoraWeekCol": undefined;
  "web.library.content.templates.seed.dashSloAlertsCol": undefined;
  "web.library.content.templates.seed.dashSloAvailCol": undefined;
  "web.library.content.templates.seed.dashSloBudgetCol": undefined;
  "web.library.content.templates.seed.dashSloP1": undefined;
  "web.library.content.templates.seed.dashSloP2": undefined;
  "web.library.content.templates.seed.dashSloP3": undefined;
  "web.library.content.templates.seed.dashSloP4": undefined;
  "web.library.content.templates.seed.dashSloP99Col": undefined;
  "web.library.content.templates.seed.dashSloR1": undefined;
  "web.library.content.templates.seed.dashSloR2": undefined;
  "web.library.content.templates.seed.dashSloR3": undefined;
  "web.library.content.templates.seed.dashSloR4": undefined;
  "web.library.content.templates.seed.dashSloServiceCol": undefined;
  "web.library.content.templates.seed.designActionTitle": undefined;
  "web.library.content.templates.seed.designDesktopName": undefined;
  "web.library.content.templates.seed.designHeroSub": undefined;
  "web.library.content.templates.seed.designMetricsTitle": undefined;
  "web.library.content.templates.seed.designMobileName": undefined;
  "web.library.content.templates.seed.designPropBanner": undefined;
  "web.library.content.templates.seed.designPropCta": undefined;
  "web.library.content.templates.seed.designPropCtaDefault": undefined;
  "web.library.content.templates.seed.designPropDensity": undefined;
  "web.library.content.templates.seed.diagCiBuild": undefined;
  "web.library.content.templates.seed.diagCiCanary": undefined;
  "web.library.content.templates.seed.diagCiE1": undefined;
  "web.library.content.templates.seed.diagCiE2": undefined;
  "web.library.content.templates.seed.diagCiE3": undefined;
  "web.library.content.templates.seed.diagCiE4": undefined;
  "web.library.content.templates.seed.diagCiE5": undefined;
  "web.library.content.templates.seed.diagCiLint": undefined;
  "web.library.content.templates.seed.diagCiProd": undefined;
  "web.library.content.templates.seed.diagCiSmoke": undefined;
  "web.library.content.templates.seed.diagCiUnit": undefined;
  "web.library.content.templates.seed.diagErdArtifact": undefined;
  "web.library.content.templates.seed.diagErdE1": undefined;
  "web.library.content.templates.seed.diagErdE2": undefined;
  "web.library.content.templates.seed.diagErdE3": undefined;
  "web.library.content.templates.seed.diagErdE4": undefined;
  "web.library.content.templates.seed.diagErdE5": undefined;
  "web.library.content.templates.seed.diagErdIssue": undefined;
  "web.library.content.templates.seed.diagErdRepo": undefined;
  "web.library.content.templates.seed.diagErdSession": undefined;
  "web.library.content.templates.seed.diagErdUser": undefined;
  "web.library.content.templates.seed.diagErdVersion": undefined;
  "web.library.content.templates.seed.diagMsEdgeAuth": undefined;
  "web.library.content.templates.seed.diagMsEdgeEmit": undefined;
  "web.library.content.templates.seed.diagMsEdgeRead": undefined;
  "web.library.content.templates.seed.diagMsEdgeRpc": undefined;
  "web.library.content.templates.seed.diagMsEdgeStore": undefined;
  "web.library.content.templates.seed.diagMsNodeAuth": undefined;
  "web.library.content.templates.seed.diagMsNodeCore": undefined;
  "web.library.content.templates.seed.diagMsNodeDb": undefined;
  "web.library.content.templates.seed.diagMsNodeGateway": undefined;
  "web.library.content.templates.seed.diagMsNodeMedia": undefined;
  "web.library.content.templates.seed.diagMsNodeQueue": undefined;
  "web.library.content.templates.seed.diagSeqApi": undefined;
  "web.library.content.templates.seed.diagSeqBus": undefined;
  "web.library.content.templates.seed.diagSeqClient": undefined;
  "web.library.content.templates.seed.diagSeqDomain": undefined;
  "web.library.content.templates.seed.diagSeqE1": undefined;
  "web.library.content.templates.seed.diagSeqE2": undefined;
  "web.library.content.templates.seed.diagSeqE3": undefined;
  "web.library.content.templates.seed.diagSeqE4": undefined;
  "web.library.content.templates.seed.diagSeqE5": undefined;
  "web.library.content.templates.seed.diagSeqGuard": undefined;
  "web.library.content.templates.seed.diagSeqOutbox": undefined;
  "web.library.content.templates.seed.diagSmCanceled": undefined;
  "web.library.content.templates.seed.diagSmDone": undefined;
  "web.library.content.templates.seed.diagSmDraft": undefined;
  "web.library.content.templates.seed.diagSmE1": undefined;
  "web.library.content.templates.seed.diagSmE2": undefined;
  "web.library.content.templates.seed.diagSmE3": undefined;
  "web.library.content.templates.seed.diagSmE4": undefined;
  "web.library.content.templates.seed.diagSmE5": undefined;
  "web.library.content.templates.seed.diagSmE6": undefined;
  "web.library.content.templates.seed.diagSmQueued": undefined;
  "web.library.content.templates.seed.diagSmReview": undefined;
  "web.library.content.templates.seed.diagSmRunning": undefined;
  "web.library.content.templates.seed.docAdrBody": { readonly title: string | number };
  "web.library.content.templates.seed.docApiSpecBody": { readonly title: string | number };
  "web.library.content.templates.seed.docMigrationBody": { readonly title: string | number };
  "web.library.content.templates.seed.docPerfBody": { readonly title: string | number };
  "web.library.content.templates.seed.docPostmortemBody": { readonly title: string | number };
  "web.library.content.templates.seed.docRfcBody": { readonly title: string | number };
  "web.library.content.templates.seed.docRunbookBody": { readonly title: string | number };
  "web.library.content.templates.seed.docSecurityBody": { readonly title: string | number };
  "web.library.content.templates.seed.dsBadgeDo": undefined;
  "web.library.content.templates.seed.dsBadgeSummary": undefined;
  "web.library.content.templates.seed.dsBadgeTitle": undefined;
  "web.library.content.templates.seed.dsButtonDo": undefined;
  "web.library.content.templates.seed.dsButtonDont": undefined;
  "web.library.content.templates.seed.dsButtonSummary": undefined;
  "web.library.content.templates.seed.dsButtonTitle": undefined;
  "web.library.content.templates.seed.motionCh1": undefined;
  "web.library.content.templates.seed.motionCh2": undefined;
  "web.library.content.templates.seed.motionCh3": undefined;
  "web.library.content.templates.seed.motionSc2CardBody": undefined;
  "web.library.content.templates.seed.motionSc2CardTitle": undefined;
  "web.library.content.templates.seed.motionSc2Headline": undefined;
  "web.library.content.templates.seed.motionSc3Headline": undefined;
  "web.library.content.templates.seed.noteDaily": undefined;
  "web.library.content.templates.seed.noteDebug": undefined;
  "web.library.content.templates.seed.noteMeeting": undefined;
  "web.library.content.templates.seed.noteOnboarding": undefined;
  "web.library.content.templates.seed.noteOncall": undefined;
  "web.library.content.templates.seed.notePrReview": undefined;
  "web.library.content.templates.seed.noteRelease": undefined;
  "web.library.content.templates.seed.noteSprintRetro": undefined;
  "web.library.content.templates.seed.noteTech": undefined;
  "web.library.content.templates.seed.protoApiBtnCopy": undefined;
  "web.library.content.templates.seed.protoApiBtnMinify": undefined;
  "web.library.content.templates.seed.protoApiBtnPretty": undefined;
  "web.library.content.templates.seed.protoApiCurlLabel": undefined;
  "web.library.content.templates.seed.protoApiInvalid": undefined;
  "web.library.content.templates.seed.protoApiPayloadLabel": undefined;
  "web.library.content.templates.seed.protoApiSub": undefined;
  "web.library.content.templates.seed.protoApiTitle": undefined;
  "web.library.content.templates.seed.protoApiValid": undefined;
  "web.library.content.templates.seed.protoCompCardBody": undefined;
  "web.library.content.templates.seed.protoCompCardTitle": undefined;
  "web.library.content.templates.seed.protoCompEmptyText": undefined;
  "web.library.content.templates.seed.protoCompErrorText": undefined;
  "web.library.content.templates.seed.protoCompLoadingText": undefined;
  "web.library.content.templates.seed.protoCompStateDefault": undefined;
  "web.library.content.templates.seed.protoCompStateEmpty": undefined;
  "web.library.content.templates.seed.protoCompStateError": undefined;
  "web.library.content.templates.seed.protoCompStateLabel": undefined;
  "web.library.content.templates.seed.protoCompStateLoading": undefined;
  "web.library.content.templates.seed.protoCompSub": undefined;
  "web.library.content.templates.seed.protoCompThemeDark": undefined;
  "web.library.content.templates.seed.protoCompThemeLabel": undefined;
  "web.library.content.templates.seed.protoCompThemeLight": undefined;
  "web.library.content.templates.seed.protoCompTitle": undefined;
  "web.library.content.templates.seed.protoCompWidthLabel": undefined;
  "web.library.content.templates.seed.sbS1Dialogue": undefined;
  "web.library.content.templates.seed.sbS1Scene": undefined;
  "web.library.content.templates.seed.sbS1Visual": undefined;
  "web.library.content.templates.seed.sbS2Dialogue": undefined;
  "web.library.content.templates.seed.sbS2Scene": undefined;
  "web.library.content.templates.seed.sbS2Visual": undefined;
  "web.library.content.templates.seed.sbS3Dialogue": undefined;
  "web.library.content.templates.seed.sbS3Scene": undefined;
  "web.library.content.templates.seed.sbS3Visual": undefined;
  "web.library.content.templates.seed.sbTone": undefined;
  "web.library.content.templates.seed.sheetApiColAuth": undefined;
  "web.library.content.templates.seed.sheetApiColMethod": undefined;
  "web.library.content.templates.seed.sheetApiColOwner": undefined;
  "web.library.content.templates.seed.sheetApiColPath": undefined;
  "web.library.content.templates.seed.sheetApiColRate": undefined;
  "web.library.content.templates.seed.sheetApiColStability": undefined;
  "web.library.content.templates.seed.sheetApiR1Auth": undefined;
  "web.library.content.templates.seed.sheetApiR1Owner": undefined;
  "web.library.content.templates.seed.sheetApiR1Rate": undefined;
  "web.library.content.templates.seed.sheetApiR1Stab": undefined;
  "web.library.content.templates.seed.sheetApiR2Auth": undefined;
  "web.library.content.templates.seed.sheetApiR2Owner": undefined;
  "web.library.content.templates.seed.sheetApiR2Rate": undefined;
  "web.library.content.templates.seed.sheetApiR2Stab": undefined;
  "web.library.content.templates.seed.sheetApiR3Auth": undefined;
  "web.library.content.templates.seed.sheetApiR3Owner": undefined;
  "web.library.content.templates.seed.sheetApiR3Rate": undefined;
  "web.library.content.templates.seed.sheetApiR3Stab": undefined;
  "web.library.content.templates.seed.sheetApiR4Auth": undefined;
  "web.library.content.templates.seed.sheetApiR4Owner": undefined;
  "web.library.content.templates.seed.sheetApiR4Rate": undefined;
  "web.library.content.templates.seed.sheetApiR4Stab": undefined;
  "web.library.content.templates.seed.sheetApiTab": undefined;
  "web.library.content.templates.seed.sheetBenchColBaseline": undefined;
  "web.library.content.templates.seed.sheetBenchColCase": undefined;
  "web.library.content.templates.seed.sheetBenchColCurrent": undefined;
  "web.library.content.templates.seed.sheetBenchColMem": undefined;
  "web.library.content.templates.seed.sheetBenchColP99": undefined;
  "web.library.content.templates.seed.sheetBenchColStatus": undefined;
  "web.library.content.templates.seed.sheetBenchEnvKey": undefined;
  "web.library.content.templates.seed.sheetBenchEnvR1": undefined;
  "web.library.content.templates.seed.sheetBenchEnvR2": undefined;
  "web.library.content.templates.seed.sheetBenchEnvR3": undefined;
  "web.library.content.templates.seed.sheetBenchEnvVal": undefined;
  "web.library.content.templates.seed.sheetBenchR1Case": undefined;
  "web.library.content.templates.seed.sheetBenchR1Status": undefined;
  "web.library.content.templates.seed.sheetBenchR2Case": undefined;
  "web.library.content.templates.seed.sheetBenchR2Status": undefined;
  "web.library.content.templates.seed.sheetBenchR3Case": undefined;
  "web.library.content.templates.seed.sheetBenchR3Status": undefined;
  "web.library.content.templates.seed.sheetBenchR4Case": undefined;
  "web.library.content.templates.seed.sheetBenchR4Status": undefined;
  "web.library.content.templates.seed.sheetBenchTab1": undefined;
  "web.library.content.templates.seed.sheetBenchTab2": undefined;
  "web.library.content.templates.seed.sheetTechColDim": undefined;
  "web.library.content.templates.seed.sheetTechColNote": undefined;
  "web.library.content.templates.seed.sheetTechColOptA": undefined;
  "web.library.content.templates.seed.sheetTechColOptB": undefined;
  "web.library.content.templates.seed.sheetTechColWeight": undefined;
  "web.library.content.templates.seed.sheetTechR1Dim": undefined;
  "web.library.content.templates.seed.sheetTechR1Note": undefined;
  "web.library.content.templates.seed.sheetTechR2Dim": undefined;
  "web.library.content.templates.seed.sheetTechR2Note": undefined;
  "web.library.content.templates.seed.sheetTechR3Dim": undefined;
  "web.library.content.templates.seed.sheetTechR3Note": undefined;
  "web.library.content.templates.seed.sheetTechR4Dim": undefined;
  "web.library.content.templates.seed.sheetTechR4Note": undefined;
  "web.library.content.templates.seed.sheetTechR5Dim": undefined;
  "web.library.content.templates.seed.sheetTechR5Note": undefined;
  "web.library.content.templates.seed.sheetTechTab": undefined;
  "web.library.content.templates.seed.sheetTestColArea": undefined;
  "web.library.content.templates.seed.sheetTestColCase": undefined;
  "web.library.content.templates.seed.sheetTestColEnv": undefined;
  "web.library.content.templates.seed.sheetTestColId": undefined;
  "web.library.content.templates.seed.sheetTestColOwner": undefined;
  "web.library.content.templates.seed.sheetTestColResult": undefined;
  "web.library.content.templates.seed.sheetTestR1Area": undefined;
  "web.library.content.templates.seed.sheetTestR1Case": undefined;
  "web.library.content.templates.seed.sheetTestR1Env": undefined;
  "web.library.content.templates.seed.sheetTestR1Owner": undefined;
  "web.library.content.templates.seed.sheetTestR1Res": undefined;
  "web.library.content.templates.seed.sheetTestR2Area": undefined;
  "web.library.content.templates.seed.sheetTestR2Case": undefined;
  "web.library.content.templates.seed.sheetTestR2Env": undefined;
  "web.library.content.templates.seed.sheetTestR2Owner": undefined;
  "web.library.content.templates.seed.sheetTestR2Res": undefined;
  "web.library.content.templates.seed.sheetTestR3Area": undefined;
  "web.library.content.templates.seed.sheetTestR3Case": undefined;
  "web.library.content.templates.seed.sheetTestR3Env": undefined;
  "web.library.content.templates.seed.sheetTestR3Owner": undefined;
  "web.library.content.templates.seed.sheetTestR3Res": undefined;
  "web.library.content.templates.seed.sheetTestR4Area": undefined;
  "web.library.content.templates.seed.sheetTestR4Case": undefined;
  "web.library.content.templates.seed.sheetTestR4Env": undefined;
  "web.library.content.templates.seed.sheetTestR4Owner": undefined;
  "web.library.content.templates.seed.sheetTestR4Res": undefined;
  "web.library.content.templates.seed.sheetTestTab": undefined;
  "web.library.content.templates.seed.sheetUiReviewColAgent": undefined;
  "web.library.content.templates.seed.sheetUiReviewColIssue": undefined;
  "web.library.content.templates.seed.sheetUiReviewColModule": undefined;
  "web.library.content.templates.seed.sheetUiReviewColSeverity": undefined;
  "web.library.content.templates.seed.sheetUiReviewColStatus": undefined;
  "web.library.content.templates.seed.sheetUiReviewColTitle": undefined;
  "web.library.content.templates.seed.sheetUiReviewR1Mod": undefined;
  "web.library.content.templates.seed.sheetUiReviewR1Title": undefined;
  "web.library.content.templates.seed.sheetUiReviewR2Mod": undefined;
  "web.library.content.templates.seed.sheetUiReviewR2Title": undefined;
  "web.library.content.templates.seed.sheetUiReviewR3Mod": undefined;
  "web.library.content.templates.seed.sheetUiReviewR3Title": undefined;
  "web.library.content.templates.seed.sheetUiReviewSevP0": undefined;
  "web.library.content.templates.seed.sheetUiReviewSevP1": undefined;
  "web.library.content.templates.seed.sheetUiReviewSevP2": undefined;
  "web.library.content.templates.seed.sheetUiReviewSevUx": undefined;
  "web.library.content.templates.seed.sheetUiReviewStFixing": undefined;
  "web.library.content.templates.seed.sheetUiReviewStOpen": undefined;
  "web.library.content.templates.seed.sheetUiReviewStResolved": undefined;
  "web.library.content.templates.seed.sheetUiReviewTab": undefined;
  "web.library.content.templates.seed.slidesArchS1Notes": undefined;
  "web.library.content.templates.seed.slidesArchS1Sub": undefined;
  "web.library.content.templates.seed.slidesArchS2B1": undefined;
  "web.library.content.templates.seed.slidesArchS2B2": undefined;
  "web.library.content.templates.seed.slidesArchS2B3": undefined;
  "web.library.content.templates.seed.slidesArchS2Notes": undefined;
  "web.library.content.templates.seed.slidesArchS2Sub": undefined;
  "web.library.content.templates.seed.slidesArchS2Title": undefined;
  "web.library.content.templates.seed.slidesArchS3B1": undefined;
  "web.library.content.templates.seed.slidesArchS3B2": undefined;
  "web.library.content.templates.seed.slidesArchS3B3": undefined;
  "web.library.content.templates.seed.slidesArchS3Notes": undefined;
  "web.library.content.templates.seed.slidesArchS3Sub": undefined;
  "web.library.content.templates.seed.slidesArchS3Title": undefined;
  "web.library.content.templates.seed.slidesArchS4B1": undefined;
  "web.library.content.templates.seed.slidesArchS4B2": undefined;
  "web.library.content.templates.seed.slidesArchS4B3": undefined;
  "web.library.content.templates.seed.slidesArchS4Notes": undefined;
  "web.library.content.templates.seed.slidesArchS4Sub": undefined;
  "web.library.content.templates.seed.slidesArchS4Title": undefined;
  "web.library.content.templates.seed.slidesArchS5B1": undefined;
  "web.library.content.templates.seed.slidesArchS5B2": undefined;
  "web.library.content.templates.seed.slidesArchS5B3": undefined;
  "web.library.content.templates.seed.slidesArchS5Notes": undefined;
  "web.library.content.templates.seed.slidesArchS5Sub": undefined;
  "web.library.content.templates.seed.slidesArchS5Title": undefined;
  "web.library.content.templates.seed.slidesRelS1Notes": undefined;
  "web.library.content.templates.seed.slidesRelS1Sub": undefined;
  "web.library.content.templates.seed.slidesRelS2B1": undefined;
  "web.library.content.templates.seed.slidesRelS2B2": undefined;
  "web.library.content.templates.seed.slidesRelS2B3": undefined;
  "web.library.content.templates.seed.slidesRelS2Notes": undefined;
  "web.library.content.templates.seed.slidesRelS2Sub": undefined;
  "web.library.content.templates.seed.slidesRelS2Title": undefined;
  "web.library.content.templates.seed.slidesRelS3B1": undefined;
  "web.library.content.templates.seed.slidesRelS3B2": undefined;
  "web.library.content.templates.seed.slidesRelS3B3": undefined;
  "web.library.content.templates.seed.slidesRelS3Notes": undefined;
  "web.library.content.templates.seed.slidesRelS3Sub": undefined;
  "web.library.content.templates.seed.slidesRelS3Title": undefined;
  "web.library.content.templates.seed.slidesRelS4B1": undefined;
  "web.library.content.templates.seed.slidesRelS4B2": undefined;
  "web.library.content.templates.seed.slidesRelS4B3": undefined;
  "web.library.content.templates.seed.slidesRelS4Notes": undefined;
  "web.library.content.templates.seed.slidesRelS4Sub": undefined;
  "web.library.content.templates.seed.slidesRelS4Title": undefined;
  "web.library.content.templates.seed.slidesRelS5B1": undefined;
  "web.library.content.templates.seed.slidesRelS5B2": undefined;
  "web.library.content.templates.seed.slidesRelS5B3": undefined;
  "web.library.content.templates.seed.slidesRelS5Notes": undefined;
  "web.library.content.templates.seed.slidesRelS5Sub": undefined;
  "web.library.content.templates.seed.slidesRelS5Title": undefined;
  "web.library.content.templates.seed.wbArchE1": undefined;
  "web.library.content.templates.seed.wbArchE2": undefined;
  "web.library.content.templates.seed.wbArchN1Body": undefined;
  "web.library.content.templates.seed.wbArchN1Title": undefined;
  "web.library.content.templates.seed.wbArchN2Body": undefined;
  "web.library.content.templates.seed.wbArchN2Title": undefined;
  "web.library.content.templates.seed.wbArchN3Body": undefined;
  "web.library.content.templates.seed.wbArchN3Title": undefined;
  "web.library.content.templates.seed.wbBlankBody": undefined;
  "web.library.content.templates.seed.wbBlankTitle": undefined;
  "web.library.content.templates.seed.wbC4AppBody": undefined;
  "web.library.content.templates.seed.wbC4AppTitle": undefined;
  "web.library.content.templates.seed.wbC4DbBody": undefined;
  "web.library.content.templates.seed.wbC4DbTitle": undefined;
  "web.library.content.templates.seed.wbC4E1": undefined;
  "web.library.content.templates.seed.wbC4E2": undefined;
  "web.library.content.templates.seed.wbC4E3": undefined;
  "web.library.content.templates.seed.wbC4EdgeBody": undefined;
  "web.library.content.templates.seed.wbC4EdgeTitle": undefined;
  "web.library.content.templates.seed.wbC4QueueBody": undefined;
  "web.library.content.templates.seed.wbC4QueueTitle": undefined;
  "web.library.content.templates.seed.wbEsAggBody": undefined;
  "web.library.content.templates.seed.wbEsAggTitle": undefined;
  "web.library.content.templates.seed.wbEsCmdBody": undefined;
  "web.library.content.templates.seed.wbEsCmdTitle": undefined;
  "web.library.content.templates.seed.wbEsE1": undefined;
  "web.library.content.templates.seed.wbEsE2": undefined;
  "web.library.content.templates.seed.wbEsE3": undefined;
  "web.library.content.templates.seed.wbEsEvtBody": undefined;
  "web.library.content.templates.seed.wbEsEvtTitle": undefined;
  "web.library.content.templates.seed.wbEsReadBody": undefined;
  "web.library.content.templates.seed.wbEsReadTitle": undefined;
  "web.library.content.templates.seed.wbIncE1": undefined;
  "web.library.content.templates.seed.wbIncE2": undefined;
  "web.library.content.templates.seed.wbIncE3": undefined;
  "web.library.content.templates.seed.wbIncFixBody": undefined;
  "web.library.content.templates.seed.wbIncFixTitle": undefined;
  "web.library.content.templates.seed.wbIncHyp1Body": undefined;
  "web.library.content.templates.seed.wbIncHyp1Title": undefined;
  "web.library.content.templates.seed.wbIncHyp2Body": undefined;
  "web.library.content.templates.seed.wbIncHyp2Title": undefined;
  "web.library.content.templates.seed.wbIncSymBody": undefined;
  "web.library.content.templates.seed.wbIncSymTitle": undefined;
  "web.library.content.templates.seed.wbJourneyE1": undefined;
  "web.library.content.templates.seed.wbJourneyE2": undefined;
  "web.library.content.templates.seed.wbJourneyJ1Body": undefined;
  "web.library.content.templates.seed.wbJourneyJ1Title": undefined;
  "web.library.content.templates.seed.wbJourneyJ2Body": undefined;
  "web.library.content.templates.seed.wbJourneyJ2Title": undefined;
  "web.library.content.templates.seed.wbJourneyJ3Body": undefined;
  "web.library.content.templates.seed.wbJourneyJ3Title": undefined;
  "web.library.content.templates.seed.wbJourneyS1Body": undefined;
  "web.library.content.templates.seed.wbJourneyS1Title": undefined;
  "web.library.content.templates.seed.wbTlP1Body": undefined;
  "web.library.content.templates.seed.wbTlP1Title": undefined;
  "web.library.content.templates.seed.wbTlP2Body": undefined;
  "web.library.content.templates.seed.wbTlP2Title": undefined;
  "web.library.content.templates.seed.wbTlP3Body": undefined;
  "web.library.content.templates.seed.wbTlP3Title": undefined;
  "web.library.content.templates.seed.wbToDecBody": undefined;
  "web.library.content.templates.seed.wbToDecTitle": undefined;
  "web.library.content.templates.seed.wbToE1": undefined;
  "web.library.content.templates.seed.wbToE2": undefined;
  "web.library.content.templates.seed.wbToE3": undefined;
  "web.library.content.templates.seed.wbToOptABody": undefined;
  "web.library.content.templates.seed.wbToOptATitle": undefined;
  "web.library.content.templates.seed.wbToOptBBody": undefined;
  "web.library.content.templates.seed.wbToOptBTitle": undefined;
  "web.library.content.templates.seed.wbToReqBody": undefined;
  "web.library.content.templates.seed.wbToReqTitle": undefined;
  "web.library.content.templates.seed.wbWorkE1": undefined;
  "web.library.content.templates.seed.wbWorkE2": undefined;
  "web.library.content.templates.seed.wbWorkW1Body": undefined;
  "web.library.content.templates.seed.wbWorkW1Title": undefined;
  "web.library.content.templates.seed.wbWorkW2Body": undefined;
  "web.library.content.templates.seed.wbWorkW2Title": undefined;
  "web.library.content.templates.seed.wbWorkW3Body": undefined;
  "web.library.content.templates.seed.wbWorkW3Title": undefined;
  "web.library.content.templates.title": undefined;
  "web.library.content.title": undefined;
  "web.library.content.turnIntoIssue": undefined;
  "web.library.content.unpin": undefined;
  "web.library.content.unpinnedToast": undefined;
  "web.library.drop": undefined;
  "web.library.empty": undefined;
  "web.library.from.fetchedPath": { readonly agent: string | number; readonly path: string | number };
  "web.library.from.fetchedUrl": { readonly agent: string | number; readonly url: string | number };
  "web.library.from.generated": { readonly job: string | number };
  "web.library.from.uploadedHere": undefined;
  "web.library.from.uploadedIn": { readonly channel: string | number };
  "web.library.inspector.added": undefined;
  "web.library.inspector.bytes": undefined;
  "web.library.inspector.clear": undefined;
  "web.library.inspector.from": undefined;
  "web.library.inspector.kind": undefined;
  "web.library.inspector.length": undefined;
  "web.library.inspector.more": undefined;
  "web.library.inspector.openChannel": { readonly channel: string | number };
  "web.library.inspector.pixels": undefined;
  "web.library.inspector.selected": { readonly n: string | number };
  "web.library.inspector.versionBadge": { readonly version: string | number };
  "web.library.job.clone": undefined;
  "web.library.job.image": undefined;
  "web.library.job.speakers": undefined;
  "web.library.job.speech": undefined;
  "web.library.job.transcription": undefined;
  "web.library.job.understanding": undefined;
  "web.library.job.voiceDesign": undefined;
  "web.library.kind.all": undefined;
  "web.library.kind.audio": undefined;
  "web.library.kind.image": undefined;
  "web.library.kind.other": undefined;
  "web.library.kind.video": undefined;
  "web.library.make": undefined;
  "web.library.makeTabs.audio": undefined;
  "web.library.makeTabs.image": undefined;
  "web.library.makeTabs.speech": undefined;
  "web.library.makeTitle": undefined;
  "web.library.nothingShown": undefined;
  "web.library.remove": undefined;
  "web.library.removeAsk": { readonly name: string | number };
  "web.library.removeSome": { readonly n: string | number };
  "web.library.sendTo": undefined;
  "web.library.sentTo": { readonly channel: string | number };
  "web.library.sort.name": undefined;
  "web.library.sort.recent": undefined;
  "web.library.sort.size": undefined;
  "web.library.sortLabel": undefined;
  "web.library.tileSize": undefined;
  "web.library.understand": undefined;
  "web.library.understandTitle": { readonly name: string | number };
  "web.library.understood": undefined;
  "web.library.upload": undefined;
  "web.media.advanced": undefined;
  "web.media.cancel": undefined;
  "web.media.cancelAsk": undefined;
  "web.media.channel": undefined;
  "web.media.chooseChannel": undefined;
  "web.media.empty": undefined;
  "web.media.enhance": undefined;
  "web.media.format": undefined;
  "web.media.generate": undefined;
  "web.media.guidance": undefined;
  "web.media.height": undefined;
  "web.media.history": undefined;
  "web.media.layout": undefined;
  "web.media.negative": undefined;
  "web.media.new": undefined;
  "web.media.newAsk": undefined;
  "web.media.notice": undefined;
  "web.media.pending": undefined;
  "web.media.prompt": undefined;
  "web.media.publish": undefined;
  "web.media.published": undefined;
  "web.media.release": undefined;
  "web.media.releaseAsk": undefined;
  "web.media.releasePreview": undefined;
  "web.media.resubmit": undefined;
  "web.media.retry": undefined;
  "web.media.save": undefined;
  "web.media.seed": undefined;
  "web.media.sourceAgent": { readonly agent: string | number; readonly channel: string | number };
  "web.media.sourceUser": undefined;
  "web.media.speech.asynchronous": undefined;
  "web.media.speech.binding": {
    readonly account: string | number;
    readonly connection: string | number;
    readonly model: string | number;
    readonly revision: string | number;
  };
  "web.media.speech.chooseVoice": undefined;
  "web.media.speech.configure": undefined;
  "web.media.speech.downloadOnly": undefined;
  "web.media.speech.empty": undefined;
  "web.media.speech.emptyVoices": undefined;
  "web.media.speech.execution": undefined;
  "web.media.speech.firstVoices": undefined;
  "web.media.speech.format": undefined;
  "web.media.speech.history": undefined;
  "web.media.speech.new": undefined;
  "web.media.speech.nextVoices": undefined;
  "web.media.speech.notice": undefined;
  "web.media.speech.pending": undefined;
  "web.media.speech.publish": undefined;
  "web.media.speech.refresh": undefined;
  "web.media.speech.resume": undefined;
  "web.media.speech.save": undefined;
  "web.media.speech.submit": undefined;
  "web.media.speech.synchronous": undefined;
  "web.media.speech.text": undefined;
  "web.media.speech.title": undefined;
  "web.media.speech.voice": undefined;
  "web.media.speech.voiceHint": undefined;
  "web.media.steps": undefined;
  "web.media.text": undefined;
  "web.media.understanding.authorization": { readonly channel: string | number };
  "web.media.understanding.authorizationNotice": undefined;
  "web.media.understanding.authorize": undefined;
  "web.media.understanding.cleanup": undefined;
  "web.media.understanding.cleanupAsk": undefined;
  "web.media.understanding.configure": undefined;
  "web.media.understanding.consent": undefined;
  "web.media.understanding.delegate": undefined;
  "web.media.understanding.delegated": undefined;
  "web.media.understanding.delegation": { readonly id: string | number };
  "web.media.understanding.direct": undefined;
  "web.media.understanding.executor": undefined;
  "web.media.understanding.history": undefined;
  "web.media.understanding.new": undefined;
  "web.media.understanding.newAsk": undefined;
  "web.media.understanding.notice": undefined;
  "web.media.understanding.open": undefined;
  "web.media.understanding.pending": undefined;
  "web.media.understanding.prompt": undefined;
  "web.media.understanding.save": undefined;
  "web.media.understanding.stopUpload": undefined;
  "web.media.understanding.submit": undefined;
  "web.media.understanding.title": undefined;
  "web.media.understanding.tokens": undefined;
  "web.media.understanding.truncated": undefined;
  "web.media.understanding.uploading": undefined;
  "web.media.understanding.usage": { readonly input: string | number; readonly output: string | number; readonly total: string | number };
  "web.media.usage": { readonly height: string | number; readonly images: string | number; readonly width: string | number };
  "web.media.usageUnknown": undefined;
  "web.media.watermark": undefined;
  "web.media.width": undefined;
  "web.memory.memory.all": undefined;
  "web.memory.memory.allRepos": undefined;
  "web.memory.memory.blank": undefined;
  "web.memory.memory.emptyHere": undefined;
  "web.memory.memory.fading": { readonly keep: string | number };
  "web.memory.memory.forget": undefined;
  "web.memory.memory.forgetElsewhere": undefined;
  "web.memory.memory.forgetThere": { readonly source: string | number };
  "web.memory.memory.forgettable": undefined;
  "web.memory.memory.helper": undefined;
  "web.memory.memory.inSource": { readonly source: string | number };
  "web.memory.memory.intro": undefined;
  "web.memory.memory.issues": undefined;
  "web.memory.memory.listed": undefined;
  "web.memory.memory.neverRecalled": undefined;
  "web.memory.memory.next": undefined;
  "web.memory.memory.noIssues": undefined;
  "web.memory.memory.noRepos": undefined;
  "web.memory.memory.note": undefined;
  "web.memory.memory.noteHint": undefined;
  "web.memory.memory.noteHintRepo": undefined;
  "web.memory.memory.noteOrchestrator": undefined;
  "web.memory.memory.noteRepo": undefined;
  "web.memory.memory.notes": undefined;
  "web.memory.memory.nothing": undefined;
  "web.memory.memory.off": { readonly why: string | number };
  "web.memory.memory.on": undefined;
  "web.memory.memory.orchestratorIntro": undefined;
  "web.memory.memory.orchestratorNothing": undefined;
  "web.memory.memory.orchestratorOwn": undefined;
  "web.memory.memory.orchestratorReading": undefined;
  "web.memory.memory.orchestrators": undefined;
  "web.memory.memory.own": undefined;
  "web.memory.memory.pick": undefined;
  "web.memory.memory.preview": { readonly chars: string | number; readonly limit: string | number; readonly n: string | number };
  "web.memory.memory.recalled": { readonly n: string | number };
  "web.memory.memory.recalledLast": { readonly last: string | number; readonly n: string | number };
  "web.memory.memory.repo": undefined;
  "web.memory.memory.repoHint": undefined;
  "web.memory.memory.retry": undefined;
  "web.memory.memory.sessions": { readonly name: string | number };
  "web.memory.memory.sources": undefined;
  "web.memory.memory.sourcesNote": undefined;
  "web.memory.memory.told": undefined;
  "web.memory.memory.transcripts": undefined;
  "web.memory.memory.unavailable": { readonly why: string | number };
  "web.memory.memory.unlisted": undefined;
  "web.memory.memory.where": undefined;
  "web.memory.memory.words": undefined;
  "web.memory.memory.wordsHint": undefined;
  "web.memory.memory.yours": undefined;
  "web.note.aiImage.autoImport": undefined;
  "web.note.aiImage.cancel": undefined;
  "web.note.aiImage.dismiss": undefined;
  "web.note.aiImage.failed": undefined;
  "web.note.aiImage.generate": undefined;
  "web.note.aiImage.generating": undefined;
  "web.note.aiImage.importBlock": undefined;
  "web.note.aiImage.imported": undefined;
  "web.note.aiImage.promptPlaceholder": undefined;
  "web.note.aiImage.queued": undefined;
  "web.note.aiImage.retry": undefined;
  "web.note.aiImage.setAsCover": undefined;
  "web.note.aiImage.title": undefined;
  "web.note.annotation.addMode": undefined;
  "web.note.annotation.addModeHint": undefined;
  "web.note.annotation.bodyPlaceholder": undefined;
  "web.note.annotation.createIssue": undefined;
  "web.note.annotation.defaultTitle": { readonly n: string | number };
  "web.note.annotation.delete": undefined;
  "web.note.annotation.edit": undefined;
  "web.note.annotation.hide": undefined;
  "web.note.annotation.jumpToPin": { readonly n: string | number };
  "web.note.annotation.jumpToRow": undefined;
  "web.note.annotation.openCount": { readonly open: string | number; readonly total: string | number };
  "web.note.annotation.openIssue": undefined;
  "web.note.annotation.reopen": undefined;
  "web.note.annotation.resolve": undefined;
  "web.note.annotation.save": undefined;
  "web.note.annotation.severity.p0": undefined;
  "web.note.annotation.severity.p1": undefined;
  "web.note.annotation.severity.p2": undefined;
  "web.note.annotation.severity.ux": undefined;
  "web.note.annotation.show": undefined;
  "web.note.annotation.status.open": undefined;
  "web.note.annotation.status.resolved": undefined;
  "web.note.annotation.titlePlaceholder": undefined;
  "web.note.annotation.unresolvedOnly": undefined;
  "web.note.annotation.zoom": undefined;
  "web.note.applet.alwaysOnTopHint": undefined;
  "web.note.applet.alwaysOnTopLabel": undefined;
  "web.note.applet.appNameLabel": undefined;
  "web.note.applet.appNamePlaceholder": undefined;
  "web.note.applet.badgeInstalled": undefined;
  "web.note.applet.bundleIdLabel": undefined;
  "web.note.applet.bundlePathLabel": undefined;
  "web.note.applet.button": undefined;
  "web.note.applet.install": undefined;
  "web.note.applet.installedToast": { readonly name: string | number };
  "web.note.applet.installing": undefined;
  "web.note.applet.manageApp": undefined;
  "web.note.applet.modalTitle": undefined;
  "web.note.applet.nameRequired": undefined;
  "web.note.applet.open": undefined;
  "web.note.applet.openApp": undefined;
  "web.note.applet.openedToast": { readonly name: string | number };
  "web.note.applet.reinstall": undefined;
  "web.note.applet.statusInstalled": undefined;
  "web.note.applet.statusNotInstalled": undefined;
  "web.note.applet.subtitle": undefined;
  "web.note.applet.unavailable": undefined;
  "web.note.applet.uninstall": undefined;
  "web.note.applet.uninstalledToast": { readonly name: string | number };
  "web.note.base.addColumn": undefined;
  "web.note.base.addFilterRule": undefined;
  "web.note.base.addOption": undefined;
  "web.note.base.addOptionPlaceholder": undefined;
  "web.note.base.addRow": undefined;
  "web.note.base.addRowInline": undefined;
  "web.note.base.addSortRule": undefined;
  "web.note.base.addSummary": undefined;
  "web.note.base.addView": undefined;
  "web.note.base.agentPrompt": undefined;
  "web.note.base.agentRanToast": { readonly n: string | number };
  "web.note.base.agentStatus.completed": undefined;
  "web.note.base.agentStatus.done": undefined;
  "web.note.base.agentStatus.error": undefined;
  "web.note.base.agentStatus.failed": undefined;
  "web.note.base.agentStatus.idle": undefined;
  "web.note.base.agentStatus.queued": undefined;
  "web.note.base.agentStatus.running": undefined;
  "web.note.base.agentStatus.spawned": undefined;
  "web.note.base.agentStatus.working": undefined;
  "web.note.base.allowCreateHint": undefined;
  "web.note.base.allowCreateOption": undefined;
  "web.note.base.ascending": undefined;
  "web.note.base.aspect16x9": undefined;
  "web.note.base.aspect1x1": undefined;
  "web.note.base.aspect2x3": undefined;
  "web.note.base.aspectAuto": undefined;
  "web.note.base.aspectRatio": undefined;
  "web.note.base.board": undefined;
  "web.note.base.cardFit": undefined;
  "web.note.base.clearValue": undefined;
  "web.note.base.colMenu.edit": undefined;
  "web.note.base.colMenu.freeze": undefined;
  "web.note.base.colMenu.group": undefined;
  "web.note.base.colMenu.hide": undefined;
  "web.note.base.colMenu.sortAsc": undefined;
  "web.note.base.colMenu.sortDesc": undefined;
  "web.note.base.colMenu.unfreeze": undefined;
  "web.note.base.columnDesc": undefined;
  "web.note.base.columnKind": undefined;
  "web.note.base.columnName": undefined;
  "web.note.base.confirmKindChange": undefined;
  "web.note.base.conjunctionAnd": undefined;
  "web.note.base.conjunctionOr": undefined;
  "web.note.base.constraintsTitle": undefined;
  "web.note.base.coverColumn": undefined;
  "web.note.base.createOption": { readonly value: string | number };
  "web.note.base.deleteColumn": undefined;
  "web.note.base.deleteColumnAsk": { readonly name: string | number };
  "web.note.base.deleteColumnDetail": undefined;
  "web.note.base.deleteRow": undefined;
  "web.note.base.deleteRowAsk": { readonly title: string | number };
  "web.note.base.deleteRowConfirm": undefined;
  "web.note.base.deleteRowPlain": undefined;
  "web.note.base.descending": undefined;
  "web.note.base.drawerFull": undefined;
  "web.note.base.drawerLayout": { readonly mode: string | number };
  "web.note.base.drawerModal": undefined;
  "web.note.base.drawerSide": undefined;
  "web.note.base.editValue": undefined;
  "web.note.base.empty": undefined;
  "web.note.base.filterPlaceholder": undefined;
  "web.note.base.filterSummary": { readonly n: string | number };
  "web.note.base.fitContain": undefined;
  "web.note.base.fitCover": undefined;
  "web.note.base.formulaPlaceholder": { readonly Price: string | number; readonly Qty: string | number };
  "web.note.base.gallery": undefined;
  "web.note.base.gallerySettings": undefined;
  "web.note.base.groupSummary": { readonly field: string | number };
  "web.note.base.hideEmptyGroups": undefined;
  "web.note.base.hideFromTree": undefined;
  "web.note.base.kindChangeWarning": { readonly from: string | number; readonly to: string | number };
  "web.note.base.kinds.agentAction": undefined;
  "web.note.base.kinds.agentRef": undefined;
  "web.note.base.kinds.checkbox": undefined;
  "web.note.base.kinds.compare": undefined;
  "web.note.base.kinds.date": undefined;
  "web.note.base.kinds.formula": undefined;
  "web.note.base.kinds.issueRef": undefined;
  "web.note.base.kinds.media": undefined;
  "web.note.base.kinds.multiSelect": undefined;
  "web.note.base.kinds.noteRef": undefined;
  "web.note.base.kinds.number": undefined;
  "web.note.base.kinds.progress": undefined;
  "web.note.base.kinds.rating": undefined;
  "web.note.base.kinds.select": undefined;
  "web.note.base.kinds.text": undefined;
  "web.note.base.kinds.url": undefined;
  "web.note.base.maxValue": undefined;
  "web.note.base.minValue": undefined;
  "web.note.base.noFilters": undefined;
  "web.note.base.noSorts": undefined;
  "web.note.base.optionsList": undefined;
  "web.note.base.pattern": undefined;
  "web.note.base.promoteToTree": undefined;
  "web.note.base.ratingStar": { readonly n: string | number };
  "web.note.base.requiredField": undefined;
  "web.note.base.requiredHint": undefined;
  "web.note.base.rowHeight": undefined;
  "web.note.base.rowHeightComfortable": undefined;
  "web.note.base.rowHeightCompact": undefined;
  "web.note.base.rowHeightDefault": undefined;
  "web.note.base.rowsCount": { readonly n: string | number };
  "web.note.base.runAgentColumn": undefined;
  "web.note.base.runningAgentColumn": undefined;
  "web.note.base.showEmptyFields": undefined;
  "web.note.base.sortAsc": undefined;
  "web.note.base.sortCount": { readonly n: string | number };
  "web.note.base.sortDesc": undefined;
  "web.note.base.sortSummary": { readonly dir: string | number; readonly field: string | number };
  "web.note.base.summary.avg": undefined;
  "web.note.base.summary.count": undefined;
  "web.note.base.summary.countEmpty": undefined;
  "web.note.base.summary.countFilled": undefined;
  "web.note.base.summary.max": undefined;
  "web.note.base.summary.min": undefined;
  "web.note.base.summary.percentFilled": undefined;
  "web.note.base.summary.sum": undefined;
  "web.note.base.summary.unique": undefined;
  "web.note.base.table": undefined;
  "web.note.base.timeline": undefined;
  "web.note.base.toolbarFields": undefined;
  "web.note.base.toolbarFilter": undefined;
  "web.note.base.toolbarGroup": undefined;
  "web.note.base.toolbarSearch": undefined;
  "web.note.base.toolbarSort": undefined;
  "web.note.base.uncategorized": undefined;
  "web.note.base.uniqueField": undefined;
  "web.note.base.uniqueHint": undefined;
  "web.note.blocks.saved": undefined;
  "web.note.blocks.start": undefined;
  "web.note.blocks.user": undefined;
  "web.note.canvas.close": undefined;
  "web.note.canvas.label": undefined;
  "web.note.canvas.openPage": undefined;
  "web.note.card.open": { readonly title: string | number };
  "web.note.card.version": { readonly version: string | number };
  "web.note.compareReview.after": undefined;
  "web.note.compareReview.before": undefined;
  "web.note.compareReview.changed": { readonly pct: string | number };
  "web.note.compareReview.close": undefined;
  "web.note.compareReview.counter": { readonly n: string | number; readonly total: string | number };
  "web.note.compareReview.diffUnavailable": { readonly reason: string | number };
  "web.note.compareReview.drawHint": undefined;
  "web.note.compareReview.fail": undefined;
  "web.note.compareReview.finding": undefined;
  "web.note.compareReview.findingPlaceholder": undefined;
  "web.note.compareReview.holdHint": undefined;
  "web.note.compareReview.keys": undefined;
  "web.note.compareReview.modes.diff": undefined;
  "web.note.compareReview.modes.side": undefined;
  "web.note.compareReview.modes.slider": undefined;
  "web.note.compareReview.modes.toggle": undefined;
  "web.note.compareReview.next": undefined;
  "web.note.compareReview.noBefore": undefined;
  "web.note.compareReview.noShots": undefined;
  "web.note.compareReview.note": undefined;
  "web.note.compareReview.notePlaceholder": undefined;
  "web.note.compareReview.pass": undefined;
  "web.note.compareReview.prev": undefined;
  "web.note.compareReview.save": undefined;
  "web.note.compareReview.shots": { readonly n: string | number };
  "web.note.compareReview.sizes": { readonly ah: string | number; readonly aw: string | number; readonly bh: string | number; readonly bw: string | number };
  "web.note.compareReview.start": undefined;
  "web.note.compareReview.title": undefined;
  "web.note.compareReview.zoomIn": undefined;
  "web.note.compareReview.zoomOut": undefined;
  "web.note.cover.add": undefined;
  "web.note.cover.change": undefined;
  "web.note.cover.fromAi": undefined;
  "web.note.cover.fromLibrary": undefined;
  "web.note.cover.presetDay": undefined;
  "web.note.cover.presetEvening": undefined;
  "web.note.cover.presetMorning": undefined;
  "web.note.cover.presetNight": undefined;
  "web.note.cover.presetPaper": undefined;
  "web.note.cover.presets": undefined;
  "web.note.cover.remove": undefined;
  "web.note.cover.removed": undefined;
  "web.note.cover.reposition": undefined;
  "web.note.cover.repositionDone": undefined;
  "web.note.cover.saved": undefined;
  "web.note.cover.upload": undefined;
  "web.note.doc.add": undefined;
  "web.note.doc.addBlock": undefined;
  "web.note.doc.addCol": undefined;
  "web.note.doc.addRow": undefined;
  "web.note.doc.attributionPlaceholder": undefined;
  "web.note.doc.baseRowsAll": undefined;
  "web.note.doc.baseRowsLimit": { readonly n: string | number };
  "web.note.doc.batchCopyMd": undefined;
  "web.note.doc.batchDelete": undefined;
  "web.note.doc.batchDeleted": { readonly n: string | number };
  "web.note.doc.batchDuplicate": undefined;
  "web.note.doc.batchMoveDown": undefined;
  "web.note.doc.batchMoveUp": undefined;
  "web.note.doc.batchSelected": { readonly n: string | number };
  "web.note.doc.blockEdit": undefined;
  "web.note.doc.bold": undefined;
  "web.note.doc.bookmarkEdit": undefined;
  "web.note.doc.bookmarkOpen": undefined;
  "web.note.doc.calloutPlaceholder": undefined;
  "web.note.doc.calloutTones.danger": undefined;
  "web.note.doc.calloutTones.info": undefined;
  "web.note.doc.calloutTones.note": undefined;
  "web.note.doc.calloutTones.tip": undefined;
  "web.note.doc.calloutTones.warn": undefined;
  "web.note.doc.chartAddSeries": undefined;
  "web.note.doc.chartBindBase": undefined;
  "web.note.doc.chartExportCsv": undefined;
  "web.note.doc.chartExportPng": undefined;
  "web.note.doc.chartExportSvg": undefined;
  "web.note.doc.chartKindArea": undefined;
  "web.note.doc.chartKindBar": undefined;
  "web.note.doc.chartKindLine": undefined;
  "web.note.doc.chartLabels": undefined;
  "web.note.doc.chartLegendSolo": undefined;
  "web.note.doc.chartNoBase": undefined;
  "web.note.doc.chartPasteCsv": undefined;
  "web.note.doc.chartSeriesName": undefined;
  "web.note.doc.chartTabChart": undefined;
  "web.note.doc.chartTabTable": undefined;
  "web.note.doc.collapseChildren": undefined;
  "web.note.doc.columnsCount": { readonly n: string | number };
  "web.note.doc.columnsDropHere": undefined;
  "web.note.doc.columnsInsertLeft": undefined;
  "web.note.doc.columnsInsertRight": undefined;
  "web.note.doc.columnsRemoveCol": undefined;
  "web.note.doc.columnsResetRatio": undefined;
  "web.note.doc.columnsUnstack": undefined;
  "web.note.doc.convertToIssue": undefined;
  "web.note.doc.descOptional": undefined;
  "web.note.doc.diagramCopySource": undefined;
  "web.note.doc.diagramEditSplit": undefined;
  "web.note.doc.diagramEmpty": undefined;
  "web.note.doc.diagramFitView": undefined;
  "web.note.doc.diagramPreviewError": undefined;
  "web.note.doc.duplicate": undefined;
  "web.note.doc.empty": undefined;
  "web.note.doc.emptyHint": undefined;
  "web.note.doc.expandChildren": undefined;
  "web.note.doc.groupActions": undefined;
  "web.note.doc.groupBlockOptions": undefined;
  "web.note.doc.groupInsert": undefined;
  "web.note.doc.headingPlaceholder": { readonly level: string | number };
  "web.note.doc.hiddenChildren": { readonly n: string | number };
  "web.note.doc.inlineCode": undefined;
  "web.note.doc.insertAfter": undefined;
  "web.note.doc.insertBefore": undefined;
  "web.note.doc.issueListFilter": undefined;
  "web.note.doc.issuesTitle": { readonly n: string | number };
  "web.note.doc.italic": undefined;
  "web.note.doc.kpiDelta": undefined;
  "web.note.doc.kpiTones.bad": undefined;
  "web.note.doc.kpiTones.info": undefined;
  "web.note.doc.kpiTones.ok": undefined;
  "web.note.doc.kpiTones.warn": undefined;
  "web.note.doc.link": undefined;
  "web.note.doc.listItemPlaceholder": undefined;
  "web.note.doc.mathDisplay": undefined;
  "web.note.doc.mathEmpty": undefined;
  "web.note.doc.mathInline": undefined;
  "web.note.doc.mathRenderError": { readonly error: string | number };
  "web.note.doc.mediaKind.audio": undefined;
  "web.note.doc.mediaKind.image": undefined;
  "web.note.doc.mediaKind.video": undefined;
  "web.note.doc.moveDown": undefined;
  "web.note.doc.moveUp": undefined;
  "web.note.doc.noAfterAsset": undefined;
  "web.note.doc.noBeforeAsset": undefined;
  "web.note.doc.outline": undefined;
  "web.note.doc.presenter": undefined;
  "web.note.doc.previewEmpty": { readonly entry: string | number };
  "web.note.doc.previewTitle": undefined;
  "web.note.doc.quotePlaceholder": undefined;
  "web.note.doc.repoFilter": undefined;
  "web.note.doc.reviewDefaultColAfter": undefined;
  "web.note.doc.reviewDefaultColBefore": undefined;
  "web.note.doc.reviewDefaultColProposed": undefined;
  "web.note.doc.reviewDefaultColSolution": undefined;
  "web.note.doc.reviewEmptyStage": undefined;
  "web.note.doc.reviewModeSideBySide": undefined;
  "web.note.doc.reviewModeSlider": undefined;
  "web.note.doc.reviewNextRow": undefined;
  "web.note.doc.reviewPrevRow": undefined;
  "web.note.doc.reviewTemplateTitle": undefined;
  "web.note.doc.selectBase": undefined;
  "web.note.doc.selectIssue": undefined;
  "web.note.doc.slash.aiImage.desc": undefined;
  "web.note.doc.slash.aiImage.label": undefined;
  "web.note.doc.slash.baseEmbed.desc": undefined;
  "web.note.doc.slash.baseEmbed.label": undefined;
  "web.note.doc.slash.bookmark.desc": undefined;
  "web.note.doc.slash.bookmark.label": undefined;
  "web.note.doc.slash.callout.desc": undefined;
  "web.note.doc.slash.callout.label": undefined;
  "web.note.doc.slash.chart.desc": undefined;
  "web.note.doc.slash.chart.label": undefined;
  "web.note.doc.slash.code.desc": undefined;
  "web.note.doc.slash.code.label": undefined;
  "web.note.doc.slash.columns.desc": undefined;
  "web.note.doc.slash.columns.label": undefined;
  "web.note.doc.slash.columns3.desc": undefined;
  "web.note.doc.slash.columns3.label": undefined;
  "web.note.doc.slash.columns4.desc": undefined;
  "web.note.doc.slash.columns4.label": undefined;
  "web.note.doc.slash.compare.desc": undefined;
  "web.note.doc.slash.compare.label": undefined;
  "web.note.doc.slash.diagram.desc": undefined;
  "web.note.doc.slash.diagram.label": undefined;
  "web.note.doc.slash.divider.desc": undefined;
  "web.note.doc.slash.divider.label": undefined;
  "web.note.doc.slash.embed.desc": undefined;
  "web.note.doc.slash.embed.label": undefined;
  "web.note.doc.slash.heading1.desc": undefined;
  "web.note.doc.slash.heading1.label": undefined;
  "web.note.doc.slash.heading2.desc": undefined;
  "web.note.doc.slash.heading2.label": undefined;
  "web.note.doc.slash.heading3.desc": undefined;
  "web.note.doc.slash.heading3.label": undefined;
  "web.note.doc.slash.issueCard.desc": undefined;
  "web.note.doc.slash.issueCard.label": undefined;
  "web.note.doc.slash.issueList.desc": undefined;
  "web.note.doc.slash.issueList.label": undefined;
  "web.note.doc.slash.kpi.desc": undefined;
  "web.note.doc.slash.kpi.label": undefined;
  "web.note.doc.slash.listBullet.desc": undefined;
  "web.note.doc.slash.listBullet.label": undefined;
  "web.note.doc.slash.listOrdered.desc": undefined;
  "web.note.doc.slash.listOrdered.label": undefined;
  "web.note.doc.slash.math.desc": undefined;
  "web.note.doc.slash.math.label": undefined;
  "web.note.doc.slash.media.desc": undefined;
  "web.note.doc.slash.media.label": undefined;
  "web.note.doc.slash.motionScene.desc": undefined;
  "web.note.doc.slash.motionScene.label": undefined;
  "web.note.doc.slash.pageBreak.desc": undefined;
  "web.note.doc.slash.pageBreak.label": undefined;
  "web.note.doc.slash.preview.desc": undefined;
  "web.note.doc.slash.preview.label": undefined;
  "web.note.doc.slash.prose.desc": undefined;
  "web.note.doc.slash.prose.label": undefined;
  "web.note.doc.slash.quote.desc": undefined;
  "web.note.doc.slash.quote.label": undefined;
  "web.note.doc.slash.reviewTable.desc": undefined;
  "web.note.doc.slash.reviewTable.label": undefined;
  "web.note.doc.slash.svgArtifact.desc": undefined;
  "web.note.doc.slash.svgArtifact.label": undefined;
  "web.note.doc.slash.table.desc": undefined;
  "web.note.doc.slash.table.label": undefined;
  "web.note.doc.slash.toc.desc": undefined;
  "web.note.doc.slash.toc.label": undefined;
  "web.note.doc.slash.todo.desc": undefined;
  "web.note.doc.slash.todo.label": undefined;
  "web.note.doc.slash.toggle.desc": undefined;
  "web.note.doc.slash.toggle.label": undefined;
  "web.note.doc.slash.widget.desc": undefined;
  "web.note.doc.slash.widget.label": undefined;
  "web.note.doc.slashFamily.entity": undefined;
  "web.note.doc.slashFamily.layout": undefined;
  "web.note.doc.slashFamily.link": undefined;
  "web.note.doc.slashFamily.media": undefined;
  "web.note.doc.slashFamily.render": undefined;
  "web.note.doc.slashFamily.text": undefined;
  "web.note.doc.slashLess": undefined;
  "web.note.doc.slashMore": { readonly n: string | number };
  "web.note.doc.slideLabel": { readonly n: string | number };
  "web.note.doc.slideTitlePlaceholder": undefined;
  "web.note.doc.slidesCount": { readonly n: string | number };
  "web.note.doc.speakerNotesPlaceholder": undefined;
  "web.note.doc.statusFilter": undefined;
  "web.note.doc.strike": undefined;
  "web.note.doc.suggestionAccept": undefined;
  "web.note.doc.suggestionDiffLabel": undefined;
  "web.note.doc.suggestionReject": undefined;
  "web.note.doc.suggestionSameText": undefined;
  "web.note.doc.suggestionWithdraw": undefined;
  "web.note.doc.suggestionYours": undefined;
  "web.note.doc.tableAlign": undefined;
  "web.note.doc.tableDeleteCol": undefined;
  "web.note.doc.tableDeleteRow": undefined;
  "web.note.doc.tableInsertColAfter": undefined;
  "web.note.doc.tableInsertRowBelow": undefined;
  "web.note.doc.tableMoveColLeft": undefined;
  "web.note.doc.tableMoveColRight": undefined;
  "web.note.doc.tagFilter": undefined;
  "web.note.doc.titleOptional": undefined;
  "web.note.doc.tocEmpty": undefined;
  "web.note.doc.tocTitle": undefined;
  "web.note.doc.todoPlaceholder": undefined;
  "web.note.doc.toggleBodyPlaceholder": undefined;
  "web.note.doc.toggleTitlePlaceholder": undefined;
  "web.note.doc.turnInto": undefined;
  "web.note.dolly.done": undefined;
  "web.note.dolly.editScene": undefined;
  "web.note.dolly.invalidScene": undefined;
  "web.note.dolly.loop": undefined;
  "web.note.dolly.pause": undefined;
  "web.note.dolly.play": undefined;
  "web.note.dolly.replay": undefined;
  "web.note.dolly.templateFlow": undefined;
  "web.note.dolly.templateSpring": undefined;
  "web.note.dolly.templateSvgDraw": undefined;
  "web.note.dolly.timeReadout": { readonly current: string | number; readonly total: string | number };
  "web.note.dolly.titlePlaceholder": undefined;
  "web.note.edit.save": undefined;
  "web.note.edit.saved": { readonly version: string | number };
  "web.note.embed.facadeNotice": undefined;
  "web.note.embed.keepLink": undefined;
  "web.note.embed.loadPlayer": undefined;
  "web.note.embed.loadingMeta": undefined;
  "web.note.embed.openExternal": undefined;
  "web.note.embed.pasteHint": undefined;
  "web.note.embed.refreshMeta": undefined;
  "web.note.embed.unloadPlayer": undefined;
  "web.note.embed.upgradeCard": undefined;
  "web.note.embed.upgradePlayer": undefined;
  "web.note.export.html": undefined;
  "web.note.export.htmlReady": undefined;
  "web.note.export.longPng": undefined;
  "web.note.export.markdown": undefined;
  "web.note.export.pdfDoc": undefined;
  "web.note.export.pdfSlides": undefined;
  "web.note.export.pngReady": undefined;
  "web.note.export.printReady": undefined;
  "web.note.fallback.retry": undefined;
  "web.note.fallback.title": undefined;
  "web.note.files.codeMode": undefined;
  "web.note.files.htmlPreviewMode": undefined;
  "web.note.issue.linkPlaceholder": undefined;
  "web.note.issue.new": undefined;
  "web.note.links.agentDiscovered": { readonly reason: string | number };
  "web.note.links.backlinks": { readonly n: string | number };
  "web.note.links.missingEntity": undefined;
  "web.note.links.missingIssue": undefined;
  "web.note.links.missingNote": undefined;
  "web.note.links.outgoing": { readonly n: string | number };
  "web.note.links.relation.discusses": undefined;
  "web.note.links.relation.duplicate": undefined;
  "web.note.links.relation.embed": undefined;
  "web.note.links.relation.helper_session": undefined;
  "web.note.links.relation.in_project": undefined;
  "web.note.links.relation.link": undefined;
  "web.note.links.relation.mentions": undefined;
  "web.note.links.relation.primary_project": undefined;
  "web.note.links.relation.primary_thread": undefined;
  "web.note.links.relation.related": undefined;
  "web.note.media.animatic": undefined;
  "web.note.media.grid": undefined;
  "web.note.media.loop": undefined;
  "web.note.media.motion": undefined;
  "web.note.media.shot": undefined;
  "web.note.media.storyboard": undefined;
  "web.note.media.transcriptPreview": undefined;
  "web.note.media.videoPreview": undefined;
  "web.note.page.all": undefined;
  "web.note.page.backToLibrary": undefined;
  "web.note.page.delete": undefined;
  "web.note.page.deleteAsk": { readonly title: string | number };
  "web.note.page.deleteDetail": undefined;
  "web.note.page.deleteFileAsk": { readonly path: string | number };
  "web.note.page.deleteFileTitle": undefined;
  "web.note.page.deleted": { readonly title: string | number };
  "web.note.page.directory": undefined;
  "web.note.page.discard": undefined;
  "web.note.page.filesTab": undefined;
  "web.note.page.gone": undefined;
  "web.note.page.liveVersion": undefined;
  "web.note.page.more": undefined;
  "web.note.page.new": undefined;
  "web.note.page.newFileLabel": undefined;
  "web.note.page.none": undefined;
  "web.note.page.previewTab": undefined;
  "web.note.page.rail": undefined;
  "web.note.page.railHide": undefined;
  "web.note.page.railShow": undefined;
  "web.note.page.snapshotNote": undefined;
  "web.note.page.suggestMode": undefined;
  "web.note.page.suggestModeHint": undefined;
  "web.note.page.syncPending": undefined;
  "web.note.page.syncing": undefined;
  "web.note.page.title": undefined;
  "web.note.page.unsaved": undefined;
  "web.note.page.viewMode": undefined;
  "web.note.preview.blocks": { readonly n: string | number };
  "web.note.preview.slides": { readonly n: string | number };
  "web.note.standalone.live": undefined;
  "web.note.standalone.missing": undefined;
  "web.note.standalone.version": { readonly version: string | number };
  "web.note.suggestions.accept": undefined;
  "web.note.suggestions.agentSession": undefined;
  "web.note.suggestions.by": { readonly name: string | number };
  "web.note.suggestions.delete": undefined;
  "web.note.suggestions.title": { readonly n: string | number };
  "web.note.suggestions.you": undefined;
  "web.note.svgStage.allSteps": undefined;
  "web.note.svgStage.done": undefined;
  "web.note.svgStage.editSource": undefined;
  "web.note.svgStage.linkedControl": undefined;
  "web.note.svgStage.selectNodeHint": undefined;
  "web.note.svgStage.stepLabel": { readonly step: string | number };
  "web.note.svgStage.stepPrefix": { readonly step: string | number; readonly title: string | number };
  "web.note.svgStage.svgLabel": undefined;
  "web.note.svgStage.titlePlaceholder": undefined;
  "web.note.svgStage.widgetLabel": undefined;
  "web.note.timeline.backToLive": undefined;
  "web.note.timeline.commits": undefined;
  "web.note.timeline.compact": undefined;
  "web.note.timeline.compacted": undefined;
  "web.note.timeline.empty": undefined;
  "web.note.timeline.fork": undefined;
  "web.note.timeline.forkTitle": { readonly title: string | number };
  "web.note.timeline.forked": { readonly title: string | number };
  "web.note.timeline.loading": undefined;
  "web.note.timeline.previewBanner": { readonly summary: string | number };
  "web.note.timeline.restore": undefined;
  "web.note.timeline.restored": undefined;
  "web.note.timeline.savedVersions": undefined;
  "web.note.timeline.title": undefined;
  "web.note.timeline.turn": { readonly n: string | number };
  "web.note.timeline.undoTurn": undefined;
  "web.note.timeline.undoneOrigin": undefined;
  "web.note.timeline.versionBanner": { readonly note: string | number; readonly version: string | number };
  "web.note.tree.empty": undefined;
  "web.note.tree.moveToRoot": undefined;
  "web.note.tree.newChild": undefined;
  "web.note.tree.newRoot": undefined;
  "web.note.tree.title": undefined;
  "web.note.types.base": undefined;
  "web.note.types.canvas": undefined;
  "web.note.types.doc": undefined;
  "web.note.types.media": undefined;
  "web.note.whiteboard.arrow": undefined;
  "web.note.whiteboard.body": undefined;
  "web.note.whiteboard.card": undefined;
  "web.note.whiteboard.chatWithOrchestrator": undefined;
  "web.note.whiteboard.container": undefined;
  "web.note.whiteboard.curveOrthogonal": undefined;
  "web.note.whiteboard.curveSmooth": undefined;
  "web.note.whiteboard.curveStraight": undefined;
  "web.note.whiteboard.deleteSelected": undefined;
  "web.note.whiteboard.diamond": undefined;
  "web.note.whiteboard.duplicate": undefined;
  "web.note.whiteboard.elements": { readonly n: string | number };
  "web.note.whiteboard.emptyHint": undefined;
  "web.note.whiteboard.entryJson": undefined;
  "web.note.whiteboard.exportedJson": undefined;
  "web.note.whiteboard.exportedJsonCanvas": undefined;
  "web.note.whiteboard.exportedPng": undefined;
  "web.note.whiteboard.exportedSvg": undefined;
  "web.note.whiteboard.fillBerry": undefined;
  "web.note.whiteboard.fillDefault": undefined;
  "web.note.whiteboard.fillLavender": undefined;
  "web.note.whiteboard.fillLeaf": undefined;
  "web.note.whiteboard.fillPeach": undefined;
  "web.note.whiteboard.fillSide": undefined;
  "web.note.whiteboard.fillSun": undefined;
  "web.note.whiteboard.fillWater": undefined;
  "web.note.whiteboard.fitView": undefined;
  "web.note.whiteboard.inspector": undefined;
  "web.note.whiteboard.label": undefined;
  "web.note.whiteboard.meeting.agentsCount": { readonly n: string | number };
  "web.note.whiteboard.meeting.demo.act1": undefined;
  "web.note.whiteboard.meeting.demo.act2": undefined;
  "web.note.whiteboard.meeting.demo.act3": undefined;
  "web.note.whiteboard.meeting.demo.act4": undefined;
  "web.note.whiteboard.meeting.demo.act5": undefined;
  "web.note.whiteboard.meeting.demo.eClientGw": undefined;
  "web.note.whiteboard.meeting.demo.eGwLock": undefined;
  "web.note.whiteboard.meeting.demo.eGwQueue": undefined;
  "web.note.whiteboard.meeting.demo.eIdpStore": undefined;
  "web.note.whiteboard.meeting.demo.eLockIdp": undefined;
  "web.note.whiteboard.meeting.demo.eQueueStore": undefined;
  "web.note.whiteboard.meeting.demo.hostName": undefined;
  "web.note.whiteboard.meeting.demo.nClient": undefined;
  "web.note.whiteboard.meeting.demo.nClientBody": undefined;
  "web.note.whiteboard.meeting.demo.nGw": undefined;
  "web.note.whiteboard.meeting.demo.nGwBody": undefined;
  "web.note.whiteboard.meeting.demo.nIdp": undefined;
  "web.note.whiteboard.meeting.demo.nIdpBody": undefined;
  "web.note.whiteboard.meeting.demo.nLock": undefined;
  "web.note.whiteboard.meeting.demo.nLockBody": undefined;
  "web.note.whiteboard.meeting.demo.nQueue": undefined;
  "web.note.whiteboard.meeting.demo.nQueueBody": undefined;
  "web.note.whiteboard.meeting.demo.nStore": undefined;
  "web.note.whiteboard.meeting.demo.nStoreBody": undefined;
  "web.note.whiteboard.meeting.demo.s1Body": undefined;
  "web.note.whiteboard.meeting.demo.s1Status": undefined;
  "web.note.whiteboard.meeting.demo.s1Text": undefined;
  "web.note.whiteboard.meeting.demo.s1Title": undefined;
  "web.note.whiteboard.meeting.demo.s2Body": undefined;
  "web.note.whiteboard.meeting.demo.s2Status": undefined;
  "web.note.whiteboard.meeting.demo.s2Text": undefined;
  "web.note.whiteboard.meeting.demo.s2Title": undefined;
  "web.note.whiteboard.meeting.demo.s3Status": undefined;
  "web.note.whiteboard.meeting.demo.s3Text": undefined;
  "web.note.whiteboard.meeting.demo.s4Status": undefined;
  "web.note.whiteboard.meeting.demo.s4Text": undefined;
  "web.note.whiteboard.meeting.demo.s5Body": undefined;
  "web.note.whiteboard.meeting.demo.s5Body2": undefined;
  "web.note.whiteboard.meeting.demo.s5Body3": undefined;
  "web.note.whiteboard.meeting.demo.s5Status": undefined;
  "web.note.whiteboard.meeting.demo.s5Text": undefined;
  "web.note.whiteboard.meeting.demo.s5Title": undefined;
  "web.note.whiteboard.meeting.demo.s5Title2": undefined;
  "web.note.whiteboard.meeting.demo.s5Title3": undefined;
  "web.note.whiteboard.meeting.demo.s6Dec": undefined;
  "web.note.whiteboard.meeting.demo.s6DecBody": undefined;
  "web.note.whiteboard.meeting.demo.s6Status": undefined;
  "web.note.whiteboard.meeting.demo.s6Text": undefined;
  "web.note.whiteboard.meeting.demo.s6Todo1": undefined;
  "web.note.whiteboard.meeting.demo.s6Todo1Body": undefined;
  "web.note.whiteboard.meeting.demo.s6Todo2": undefined;
  "web.note.whiteboard.meeting.demo.s6Todo2Body": undefined;
  "web.note.whiteboard.meeting.demo.s6Todo3": undefined;
  "web.note.whiteboard.meeting.demo.s6Todo3Body": undefined;
  "web.note.whiteboard.meeting.demo.s7Status": undefined;
  "web.note.whiteboard.meeting.demo.s7Text": undefined;
  "web.note.whiteboard.meeting.demo.s8Text": undefined;
  "web.note.whiteboard.meeting.demoPause": undefined;
  "web.note.whiteboard.meeting.demoPlay": undefined;
  "web.note.whiteboard.meeting.demoResume": undefined;
  "web.note.whiteboard.meeting.demoStop": undefined;
  "web.note.whiteboard.meeting.exit": undefined;
  "web.note.whiteboard.meeting.liveAssistant": undefined;
  "web.note.whiteboard.meeting.openMinutes": undefined;
  "web.note.whiteboard.meeting.statusListening": undefined;
  "web.note.whiteboard.meeting.statusMuted": undefined;
  "web.note.whiteboard.meeting.templates.appliedToast": { readonly n: string | number; readonly name: string | number };
  "web.note.whiteboard.meeting.templates.apply": undefined;
  "web.note.whiteboard.meeting.templates.architecture.desc": undefined;
  "web.note.whiteboard.meeting.templates.architecture.name": undefined;
  "web.note.whiteboard.meeting.templates.brainstorm.desc": undefined;
  "web.note.whiteboard.meeting.templates.brainstorm.name": undefined;
  "web.note.whiteboard.meeting.templates.button": undefined;
  "web.note.whiteboard.meeting.templates.emptyStarterHint": undefined;
  "web.note.whiteboard.meeting.templates.emptyStarterTitle": undefined;
  "web.note.whiteboard.meeting.templates.kickoff.desc": undefined;
  "web.note.whiteboard.meeting.templates.kickoff.name": undefined;
  "web.note.whiteboard.meeting.templates.organize": undefined;
  "web.note.whiteboard.meeting.templates.organizedToast": { readonly n: string | number; readonly name: string | number };
  "web.note.whiteboard.meeting.templates.retro.desc": undefined;
  "web.note.whiteboard.meeting.templates.retro.name": undefined;
  "web.note.whiteboard.meeting.templates.subtitle": undefined;
  "web.note.whiteboard.meeting.templates.title": undefined;
  "web.note.whiteboard.meeting.toggle": undefined;
  "web.note.whiteboard.meeting.trajectoryButton": undefined;
  "web.note.whiteboard.meeting.trajectoryEmpty": undefined;
  "web.note.whiteboard.meeting.transcriptAct": { readonly act: string | number; readonly title: string | number };
  "web.note.whiteboard.meeting.transcriptTitle": undefined;
  "web.note.whiteboard.meeting.wrapUp": undefined;
  "web.note.whiteboard.meeting.wrapUpDone": { readonly title: string | number };
  "web.note.whiteboard.meeting.wrapUpDoneWithIssues": { readonly n: string | number; readonly title: string | number };
  "web.note.whiteboard.meeting.wrappingUp": undefined;
  "web.note.whiteboard.noSticker": undefined;
  "web.note.whiteboard.pan": undefined;
  "web.note.whiteboard.pen": undefined;
  "web.note.whiteboard.rect": undefined;
  "web.note.whiteboard.redo": undefined;
  "web.note.whiteboard.save": undefined;
  "web.note.whiteboard.saveJson": undefined;
  "web.note.whiteboard.select": undefined;
  "web.note.whiteboard.sticker": undefined;
  "web.note.whiteboard.sticky": undefined;
  "web.note.whiteboard.styleDashed": undefined;
  "web.note.whiteboard.styleSolid": undefined;
  "web.note.whiteboard.templateArchitecture": undefined;
  "web.note.whiteboard.templateTimeline": undefined;
  "web.note.whiteboard.text": undefined;
  "web.note.whiteboard.timeline": undefined;
  "web.note.whiteboard.undo": undefined;
  "web.note.whiteboard.zoomIn": undefined;
  "web.note.whiteboard.zoomOut": undefined;
  "web.note.widget.askAgentFix": undefined;
  "web.note.widget.emptySource": undefined;
  "web.note.widget.faultTitle": undefined;
  "web.note.widget.modePreview": undefined;
  "web.note.widget.modeSource": undefined;
  "web.note.widget.modeState": undefined;
  "web.note.widget.oomError": undefined;
  "web.note.widget.resetState": undefined;
  "web.note.widget.saveSource": undefined;
  "web.note.widget.stateEmpty": undefined;
  "web.note.widget.timeoutError": undefined;
  "web.orchestrator.approval.allow": undefined;
  "web.orchestrator.approval.deny": undefined;
  "web.orchestrator.approval.retry": undefined;
  "web.orchestrator.approval.title": undefined;
  "web.orchestrator.approval.unavailable": { readonly why: string | number };
  "web.orchestrator.looks.auntie.blurb": undefined;
  "web.orchestrator.looks.auntie.name": undefined;
  "web.orchestrator.looks.farmer.blurb": undefined;
  "web.orchestrator.looks.farmer.name": undefined;
  "web.orchestrator.looks.foreman.blurb": undefined;
  "web.orchestrator.looks.foreman.name": undefined;
  "web.orchestrator.looks.gardener.blurb": undefined;
  "web.orchestrator.looks.gardener.name": undefined;
  "web.orchestrator.looks.grandpa.blurb": undefined;
  "web.orchestrator.looks.grandpa.name": undefined;
  "web.orchestrator.looks.robot.blurb": undefined;
  "web.orchestrator.looks.robot.name": undefined;
  "web.orchestrator.orchestrator.about": undefined;
  "web.orchestrator.orchestrator.all": undefined;
  "web.orchestrator.orchestrator.heard": undefined;
  "web.orchestrator.orchestrator.intro": undefined;
  "web.orchestrator.orchestrator.profile": undefined;
  "web.orchestrator.orchestrator.quiet": undefined;
  "web.orchestrator.orchestrator.runsLink": undefined;
  "web.orchestrator.orchestrator.tab.memory": undefined;
  "web.orchestrator.orchestrator.tab.voice": undefined;
  "web.orchestrator.orchestrator.tabs": undefined;
  "web.orchestrator.orchestrator.title": undefined;
  "web.orchestrator.orchestrator.trajectory": undefined;
  "web.provider.adapted": undefined;
  "web.provider.add": undefined;
  "web.provider.addConnection": undefined;
  "web.provider.addFallback": undefined;
  "web.provider.addProvider": undefined;
  "web.provider.addProviderFirst": undefined;
  "web.provider.apiKey": undefined;
  "web.provider.baseUrl": undefined;
  "web.provider.baseUrlPlaceholder": { readonly url: string | number };
  "web.provider.baseUrlToggle": undefined;
  "web.provider.bindingHint": undefined;
  "web.provider.capability.asr": undefined;
  "web.provider.capability.chat": undefined;
  "web.provider.capability.image": undefined;
  "web.provider.capability.realtime": undefined;
  "web.provider.capability.tts": undefined;
  "web.provider.capability.vision": undefined;
  "web.provider.connect": undefined;
  "web.provider.connectionFor": { readonly use: string | number };
  "web.provider.connectionName": undefined;
  "web.provider.connectionNamePlaceholder": undefined;
  "web.provider.connections": undefined;
  "web.provider.console": undefined;
  "web.provider.discover": undefined;
  "web.provider.discoveredModels": { readonly n: string | number };
  "web.provider.discoveryHint": undefined;
  "web.provider.empty": undefined;
  "web.provider.emptyCta": undefined;
  "web.provider.emptyScene": { readonly capability: string | number };
  "web.provider.enabled": undefined;
  "web.provider.failedBadge": undefined;
  "web.provider.fallbackEmpty": undefined;
  "web.provider.fallbackSelect": undefined;
  "web.provider.fallbackTitle": undefined;
  "web.provider.fromConfigBadge": undefined;
  "web.provider.groupChat": undefined;
  "web.provider.groupImage": undefined;
  "web.provider.groupLive": undefined;
  "web.provider.groupVoice": undefined;
  "web.provider.imageNotice": undefined;
  "web.provider.intro": undefined;
  "web.provider.keyFromConfig": { readonly hint: string | number };
  "web.provider.keyFromConfigNoHint": undefined;
  "web.provider.listSeparator": undefined;
  "web.provider.liveHint": undefined;
  "web.provider.manage": undefined;
  "web.provider.manageProviders": undefined;
  "web.provider.modelFor": { readonly use: string | number };
  "web.provider.moveFallbackDown": undefined;
  "web.provider.moveFallbackUp": undefined;
  "web.provider.name": undefined;
  "web.provider.noModels": undefined;
  "web.provider.notConfiguredBadge": undefined;
  "web.provider.openSpeechShort": undefined;
  "web.provider.orchestratorHint": undefined;
  "web.provider.polishHint": undefined;
  "web.provider.reload": undefined;
  "web.provider.reloadAsk": undefined;
  "web.provider.remove": undefined;
  "web.provider.removeAsk": undefined;
  "web.provider.removeConnection": undefined;
  "web.provider.removeFallback": undefined;
  "web.provider.saveAndVerify": undefined;
  "web.provider.saveFirst": undefined;
  "web.provider.sceneGroupTitle": { readonly capabilities: string | number; readonly group: string | number };
  "web.provider.scenesLater": undefined;
  "web.provider.searchBaseUrl": undefined;
  "web.provider.searchEngine.auto": undefined;
  "web.provider.searchEngine.bocha": undefined;
  "web.provider.searchEngine.brave": undefined;
  "web.provider.searchEngine.exa": undefined;
  "web.provider.searchEngine.searxng": undefined;
  "web.provider.searchEngine.tavily": undefined;
  "web.provider.searchEngineLabel": undefined;
  "web.provider.searchSectionIntro": undefined;
  "web.provider.searchSectionTitle": undefined;
  "web.provider.speakersHint": undefined;
  "web.provider.speechNotice": undefined;
  "web.provider.title": undefined;
  "web.provider.transcriptionHint": undefined;
  "web.provider.unbound": undefined;
  "web.provider.understandingNotice": undefined;
  "web.provider.unverifiedBadge": undefined;
  "web.provider.unverifiedModelTag": undefined;
  "web.provider.use.image": undefined;
  "web.provider.use.live": undefined;
  "web.provider.use.orchestrator": undefined;
  "web.provider.use.polish": undefined;
  "web.provider.use.speakers": undefined;
  "web.provider.use.speech": undefined;
  "web.provider.use.transcription": undefined;
  "web.provider.use.understanding": undefined;
  "web.provider.use.vision": undefined;
  "web.provider.use.voiceDesign": undefined;
  "web.provider.uses": undefined;
  "web.provider.usesIntro": undefined;
  "web.provider.vendorHint.anthropic": undefined;
  "web.provider.vendorHint.custom": undefined;
  "web.provider.vendorHint.deepseek": undefined;
  "web.provider.vendorHint.doubao": undefined;
  "web.provider.vendorHint.gemini": undefined;
  "web.provider.vendorHint.grok": undefined;
  "web.provider.vendorHint.kimi": undefined;
  "web.provider.vendorHint.minimax": undefined;
  "web.provider.vendorHint.moss": undefined;
  "web.provider.vendorHint.openai": undefined;
  "web.provider.vendorHint.openrouter": undefined;
  "web.provider.vendorHint.qwen": undefined;
  "web.provider.vendorHint.siliconflow": undefined;
  "web.provider.vendorHint.zhipu": undefined;
  "web.provider.verifiedBadge": { readonly n: string | number };
  "web.provider.verifyNeedsKey": undefined;
  "web.provider.verifyToPick": undefined;
  "web.provider.verifying": undefined;
  "web.provider.visionHint": undefined;
  "web.provider.voiceDesignHint": undefined;
  "web.provider.webSearchHint": undefined;
  "web.provider.webSearchToggle": undefined;
  "web.provider.words": undefined;
  "web.remote.channel.empty": undefined;
  "web.remote.channel.replyPlaceholder": undefined;
  "web.remote.channel.send": undefined;
  "web.remote.controlPlane.cancel": undefined;
  "web.remote.controlPlane.changeAction": undefined;
  "web.remote.controlPlane.codeLabel": undefined;
  "web.remote.controlPlane.codePlaceholder": undefined;
  "web.remote.controlPlane.envOverride": undefined;
  "web.remote.controlPlane.labelField": undefined;
  "web.remote.controlPlane.labelPlaceholder": undefined;
  "web.remote.controlPlane.method.pair": undefined;
  "web.remote.controlPlane.method.token": undefined;
  "web.remote.controlPlane.methodLabel": undefined;
  "web.remote.controlPlane.mode.embedded": undefined;
  "web.remote.controlPlane.mode.remote": undefined;
  "web.remote.controlPlane.modeLabel": undefined;
  "web.remote.controlPlane.resetAction": undefined;
  "web.remote.controlPlane.restartToEmbedded": undefined;
  "web.remote.controlPlane.restartToRemote": { readonly url: string | number };
  "web.remote.controlPlane.save": undefined;
  "web.remote.controlPlane.subtitle": undefined;
  "web.remote.controlPlane.switchAction": undefined;
  "web.remote.controlPlane.title": undefined;
  "web.remote.controlPlane.tokenHint": { readonly hint: string | number };
  "web.remote.controlPlane.tokenLabel": undefined;
  "web.remote.controlPlane.tokenPlaceholder": undefined;
  "web.remote.controlPlane.urlLabel": undefined;
  "web.remote.controlPlane.urlPlaceholder": undefined;
  "web.remote.devices.empty": undefined;
  "web.remote.devices.lastSeen": { readonly time: string | number };
  "web.remote.devices.platform.android": undefined;
  "web.remote.devices.platform.cli": undefined;
  "web.remote.devices.platform.ios": undefined;
  "web.remote.devices.platform.machine": undefined;
  "web.remote.devices.platform.other": undefined;
  "web.remote.devices.platform.sandbox": undefined;
  "web.remote.devices.revoke": undefined;
  "web.remote.devices.title": undefined;
  "web.remote.inbox.accept": undefined;
  "web.remote.inbox.answer": undefined;
  "web.remote.inbox.approve": undefined;
  "web.remote.inbox.deny": undefined;
  "web.remote.inbox.empty": undefined;
  "web.remote.inbox.reject": undefined;
  "web.remote.inbox.rejectReasonPlaceholder": undefined;
  "web.remote.inbox.resume": undefined;
  "web.remote.inbox.retry": undefined;
  "web.remote.issue.approve": undefined;
  "web.remote.issue.changes": undefined;
  "web.remote.issue.comment": undefined;
  "web.remote.issue.empty": undefined;
  "web.remote.issue.status": undefined;
  "web.remote.lan.active": undefined;
  "web.remote.lan.hint": undefined;
  "web.remote.lan.label": undefined;
  "web.remote.lan.ready": undefined;
  "web.remote.lan.unavailable": undefined;
  "web.remote.mobile.codeLabel": undefined;
  "web.remote.mobile.deviceNameLabel": undefined;
  "web.remote.mobile.invalidInput": undefined;
  "web.remote.mobile.pairAction": undefined;
  "web.remote.mobile.pairSubtitle": undefined;
  "web.remote.mobile.pairTitle": undefined;
  "web.remote.mobile.pairing": undefined;
  "web.remote.mobile.urlLabel": undefined;
  "web.remote.mode.label": undefined;
  "web.remote.mode.lan": undefined;
  "web.remote.mode.lanHint": undefined;
  "web.remote.mode.tailscale": undefined;
  "web.remote.mode.tailscaleHint": undefined;
  "web.remote.pair.action": undefined;
  "web.remote.pair.code": undefined;
  "web.remote.pair.copied": undefined;
  "web.remote.pair.copy": undefined;
  "web.remote.pair.expires": { readonly time: string | number };
  "web.remote.pair.qrHint": undefined;
  "web.remote.session.empty": undefined;
  "web.remote.session.events": undefined;
  "web.remote.session.promptPlaceholder": undefined;
  "web.remote.session.send": undefined;
  "web.remote.session.stop": undefined;
  "web.remote.state.connected": undefined;
  "web.remote.state.connecting": undefined;
  "web.remote.state.disconnect": undefined;
  "web.remote.state.offline": undefined;
  "web.remote.state.reconnecting": undefined;
  "web.remote.state.unauthorized": undefined;
  "web.remote.subtitle": undefined;
  "web.remote.tabs.channels": undefined;
  "web.remote.tabs.inbox": undefined;
  "web.remote.tabs.issues": undefined;
  "web.remote.tabs.sessions": undefined;
  "web.remote.tailscale.ip": undefined;
  "web.remote.tailscale.offline": undefined;
  "web.remote.tailscale.online": undefined;
  "web.remote.tailscale.optionalHint": undefined;
  "web.remote.tailscale.url": undefined;
  "web.remote.title": undefined;
  "web.remote.toggle.disable": undefined;
  "web.remote.toggle.disabled": undefined;
  "web.remote.toggle.enable": undefined;
  "web.remote.toggle.enabled": undefined;
  "web.repo.add": undefined;
  "web.repo.all": undefined;
  "web.repo.allLine": undefined;
  "web.repo.badgeLocal": undefined;
  "web.repo.badgeManaged": undefined;
  "web.repo.busiest": { readonly day: string | number; readonly n: string | number };
  "web.repo.busy": undefined;
  "web.repo.byLines": undefined;
  "web.repo.calendar": undefined;
  "web.repo.cancel": undefined;
  "web.repo.code": undefined;
  "web.repo.commitCount": undefined;
  "web.repo.commits": { readonly n: string | number };
  "web.repo.copied": { readonly path: string | number };
  "web.repo.copyPath": undefined;
  "web.repo.countedAgo": { readonly ago: string | number };
  "web.repo.counting": undefined;
  "web.repo.create": undefined;
  "web.repo.current": undefined;
  "web.repo.dayCommits": { readonly level: string | number; readonly n: string | number };
  "web.repo.days": { readonly n: number };
  "web.repo.daysWorked": undefined;
  "web.repo.download": undefined;
  "web.repo.downloading": undefined;
  "web.repo.empty": undefined;
  "web.repo.fewer": undefined;
  "web.repo.finding": undefined;
  "web.repo.firstCommit": undefined;
  "web.repo.fresh": undefined;
  "web.repo.github": undefined;
  "web.repo.githubAddress": undefined;
  "web.repo.githubHint": undefined;
  "web.repo.health.asking": undefined;
  "web.repo.health.blocked": undefined;
  "web.repo.health.failedChecks": undefined;
  "web.repo.health.inProgress": undefined;
  "web.repo.health.inReview": undefined;
  "web.repo.health.open": undefined;
  "web.repo.health.overdue": undefined;
  "web.repo.health.showIssues": { readonly label: string | number; readonly n: string | number };
  "web.repo.health.stuck": undefined;
  "web.repo.health.title": undefined;
  "web.repo.how": undefined;
  "web.repo.inYear": undefined;
  "web.repo.initGit": undefined;
  "web.repo.initGitHint": undefined;
  "web.repo.kinds": { readonly n: string | number };
  "web.repo.languages": undefined;
  "web.repo.level.0": undefined;
  "web.repo.level.1": undefined;
  "web.repo.level.2": undefined;
  "web.repo.level.3": undefined;
  "web.repo.level.4": undefined;
  "web.repo.lines": { readonly n: string | number };
  "web.repo.linesAndFiles": { readonly files: string | number; readonly lines: string | number };
  "web.repo.list": undefined;
  "web.repo.local": undefined;
  "web.repo.localPath": undefined;
  "web.repo.localPathHint": undefined;
  "web.repo.localPathPlaceholder": undefined;
  "web.repo.longest": undefined;
  "web.repo.making": undefined;
  "web.repo.more": undefined;
  "web.repo.mount": undefined;
  "web.repo.mountLocal": undefined;
  "web.repo.mounting": undefined;
  "web.repo.name": undefined;
  "web.repo.nameExample": undefined;
  "web.repo.nameHint": undefined;
  "web.repo.nameOptionalHint": undefined;
  "web.repo.noCommits": undefined;
  "web.repo.noCommitsThatDay": undefined;
  "web.repo.none": undefined;
  "web.repo.notCopied": undefined;
  "web.repo.notGit": undefined;
  "web.repo.openWorkspace": undefined;
  "web.repo.otherLang": undefined;
  "web.repo.pickFolder": undefined;
  "web.repo.readingCommits": undefined;
  "web.repo.recency.day": undefined;
  "web.repo.recency.label": { readonly label: string | number };
  "web.repo.recency.month": undefined;
  "web.repo.recency.never": undefined;
  "web.repo.recency.older": undefined;
  "web.repo.recency.quarter": undefined;
  "web.repo.recency.week": undefined;
  "web.repo.recount": undefined;
  "web.repo.repos": undefined;
  "web.repo.rest": { readonly commits: string | number; readonly people: string | number };
  "web.repo.rows.0": undefined;
  "web.repo.rows.1": undefined;
  "web.repo.rows.2": undefined;
  "web.repo.rows.3": undefined;
  "web.repo.rows.4": undefined;
  "web.repo.rows.5": undefined;
  "web.repo.rows.6": undefined;
  "web.repo.selectPrompt": undefined;
  "web.repo.times": { readonly n: string | number };
  "web.repo.uncounted": undefined;
  "web.repo.unmount": undefined;
  "web.repo.unmountTip": undefined;
  "web.repo.unmounted": { readonly name: string | number };
  "web.repo.unmounting": undefined;
  "web.repo.whatLanguages": undefined;
  "web.repo.who": undefined;
  "web.repo.whoWhen": undefined;
  "web.repo.year": undefined;
  "web.repo.yearLabel": { readonly commits: string | number; readonly days: string | number };
  "web.runtime.acceptsAll": undefined;
  "web.runtime.account": undefined;
  "web.runtime.afterInstall": undefined;
  "web.runtime.agents": undefined;
  "web.runtime.auto": undefined;
  "web.runtime.available": undefined;
  "web.runtime.balance": { readonly enough: boolean; readonly provider: string | number };
  "web.runtime.binPath": undefined;
  "web.runtime.binPathHint": undefined;
  "web.runtime.binPathResolved": { readonly path: string | number };
  "web.runtime.budget": undefined;
  "web.runtime.budgetHint": { readonly pi: boolean; readonly spent: string | number };
  "web.runtime.budgetLabel": undefined;
  "web.runtime.builtInSkills.collector.description": undefined;
  "web.runtime.builtInSkills.collector.name": undefined;
  "web.runtime.builtInSkills.collector.summary": undefined;
  "web.runtime.builtInSkills.notes.description": undefined;
  "web.runtime.builtInSkills.notes.name": undefined;
  "web.runtime.builtInSkills.notes.summary": undefined;
  "web.runtime.builtInSkills.pages.description": undefined;
  "web.runtime.builtInSkills.pages.name": undefined;
  "web.runtime.builtInSkills.pages.summary": undefined;
  "web.runtime.builtInSkills.reviewer.description": undefined;
  "web.runtime.builtInSkills.reviewer.name": undefined;
  "web.runtime.builtInSkills.reviewer.summary": undefined;
  "web.runtime.builtInSkills.slides.description": undefined;
  "web.runtime.builtInSkills.slides.name": undefined;
  "web.runtime.builtInSkills.slides.summary": undefined;
  "web.runtime.can": undefined;
  "web.runtime.capability.accountUsage": undefined;
  "web.runtime.capability.checkUpdate": undefined;
  "web.runtime.capability.codeMode": undefined;
  "web.runtime.capability.compact": undefined;
  "web.runtime.capability.listModels": undefined;
  "web.runtime.capability.mcpServers": undefined;
  "web.runtime.capability.skills": undefined;
  "web.runtime.capability.tools": undefined;
  "web.runtime.capability.upgrade": undefined;
  "web.runtime.checkedAt": { readonly clock: string | number };
  "web.runtime.checking": undefined;
  "web.runtime.default": undefined;
  "web.runtime.defaultEffort": undefined;
  "web.runtime.defaultModel": undefined;
  "web.runtime.defaultModelHint": undefined;
  "web.runtime.disabled": undefined;
  "web.runtime.discard": undefined;
  "web.runtime.effort": undefined;
  "web.runtime.enabled": undefined;
  "web.runtime.enabledHint": undefined;
  "web.runtime.env": undefined;
  "web.runtime.envHint": undefined;
  "web.runtime.inProcess": undefined;
  "web.runtime.inspectorHide": undefined;
  "web.runtime.inspectorShow": undefined;
  "web.runtime.inspectorTitle": undefined;
  "web.runtime.installation": undefined;
  "web.runtime.library.body": undefined;
  "web.runtime.library.bodyExample": undefined;
  "web.runtime.library.bodyHint": undefined;
  "web.runtime.library.book": undefined;
  "web.runtime.library.builtIn": { readonly count: string | number };
  "web.runtime.library.builtInNote": undefined;
  "web.runtime.library.builtInTag": undefined;
  "web.runtime.library.description": undefined;
  "web.runtime.library.descriptionHint": undefined;
  "web.runtime.library.inUse": { readonly n: string | number };
  "web.runtime.library.installed": { readonly count: string | number };
  "web.runtime.library.installedNote": undefined;
  "web.runtime.library.name": undefined;
  "web.runtime.library.nameHint": undefined;
  "web.runtime.library.nameLabel": undefined;
  "web.runtime.library.newSkill": undefined;
  "web.runtime.library.noMatch": undefined;
  "web.runtime.library.noRuntimes": undefined;
  "web.runtime.library.noSkills": undefined;
  "web.runtime.library.nobody": undefined;
  "web.runtime.library.noneReported": undefined;
  "web.runtime.library.own": { readonly count: string | number };
  "web.runtime.library.removeIt": undefined;
  "web.runtime.library.search": undefined;
  "web.runtime.library.searchHint": undefined;
  "web.runtime.library.when": undefined;
  "web.runtime.library.whenHint": undefined;
  "web.runtime.library.where": undefined;
  "web.runtime.library.who": undefined;
  "web.runtime.machines.installedCount": undefined;
  "web.runtime.machines.kind.local": undefined;
  "web.runtime.machines.kind.remote": undefined;
  "web.runtime.machines.kind.sandbox": undefined;
  "web.runtime.machines.lastSeen": undefined;
  "web.runtime.machines.machineId": undefined;
  "web.runtime.machines.platform.container": undefined;
  "web.runtime.machines.platform.linux": undefined;
  "web.runtime.machines.platform.macos": undefined;
  "web.runtime.machines.platform.other": undefined;
  "web.runtime.machines.status.draining": undefined;
  "web.runtime.machines.status.offline": undefined;
  "web.runtime.machines.status.online": undefined;
  "web.runtime.machines.title": undefined;
  "web.runtime.makeAgent": undefined;
  "web.runtime.maxWorking": undefined;
  "web.runtime.maxWorkingHint": undefined;
  "web.runtime.mcp": undefined;
  "web.runtime.mcpServer.add": undefined;
  "web.runtime.mcpServer.addTitle": undefined;
  "web.runtime.mcpServer.args": undefined;
  "web.runtime.mcpServer.argsHint": undefined;
  "web.runtime.mcpServer.cancel": undefined;
  "web.runtime.mcpServer.command": undefined;
  "web.runtime.mcpServer.disabledTag": undefined;
  "web.runtime.mcpServer.edit": { readonly name: string | number };
  "web.runtime.mcpServer.editTitle": undefined;
  "web.runtime.mcpServer.enabled": undefined;
  "web.runtime.mcpServer.enabledTag": undefined;
  "web.runtime.mcpServer.env": undefined;
  "web.runtime.mcpServer.headers": undefined;
  "web.runtime.mcpServer.name": undefined;
  "web.runtime.mcpServer.nameHint": undefined;
  "web.runtime.mcpServer.remove": { readonly name: string | number };
  "web.runtime.mcpServer.removedToast": { readonly name: string | number };
  "web.runtime.mcpServer.save": undefined;
  "web.runtime.mcpServer.savedToast": { readonly name: string | number };
  "web.runtime.mcpServer.toggle": { readonly name: string | number };
  "web.runtime.mcpServer.toggledToast": { readonly enabled: boolean; readonly name: string | number };
  "web.runtime.mcpServer.transport": undefined;
  "web.runtime.mcpServer.url": undefined;
  "web.runtime.modelCount": { readonly n: string | number };
  "web.runtime.models": undefined;
  "web.runtime.noEffort": undefined;
  "web.runtime.noLimit": undefined;
  "web.runtime.noModels": undefined;
  "web.runtime.noRuntimes": undefined;
  "web.runtime.noSessions": undefined;
  "web.runtime.noSteer": undefined;
  "web.runtime.noUsage": undefined;
  "web.runtime.none": undefined;
  "web.runtime.noneInstalled": undefined;
  "web.runtime.noneInstalledHint": undefined;
  "web.runtime.noneYet": undefined;
  "web.runtime.notFound": undefined;
  "web.runtime.ownDefault": undefined;
  "web.runtime.ownProcess": undefined;
  "web.runtime.queries": undefined;
  "web.runtime.quickActions": undefined;
  "web.runtime.quota.allModels": undefined;
  "web.runtime.quota.oauthApps": undefined;
  "web.runtime.quota.oneWeek": undefined;
  "web.runtime.quota.session": undefined;
  "web.runtime.quota.signedOut": undefined;
  "web.runtime.quota.unreported": undefined;
  "web.runtime.quota.week": { readonly models: string | number };
  "web.runtime.quota.weekly": undefined;
  "web.runtime.reading": undefined;
  "web.runtime.recheck": undefined;
  "web.runtime.refreshAll": undefined;
  "web.runtime.refused": undefined;
  "web.runtime.remoteSummary": { readonly machine: string | number };
  "web.runtime.resets": { readonly moment: string | number };
  "web.runtime.save": undefined;
  "web.runtime.sessions": undefined;
  "web.runtime.settings": undefined;
  "web.runtime.sidebarToggle": undefined;
  "web.runtime.signInTerminal": undefined;
  "web.runtime.signedOut": { readonly runtime: string | number };
  "web.runtime.skills": undefined;
  "web.runtime.spentToday": { readonly spent: string | number };
  "web.runtime.spentTodayBudget": { readonly budget: string | number; readonly spent: string | number };
  "web.runtime.stats.cumulativeSpend": undefined;
  "web.runtime.stats.empty": undefined;
  "web.runtime.stats.failureRate": undefined;
  "web.runtime.stats.failuresDetail": { readonly errors: string | number; readonly failed: string | number };
  "web.runtime.stats.retriesDetail": { readonly retried: string | number; readonly retries: string | number };
  "web.runtime.stats.retryRate": undefined;
  "web.runtime.stats.runs": undefined;
  "web.runtime.stats.sessions": { readonly n: number };
  "web.runtime.stats.title": undefined;
  "web.runtime.steer": undefined;
  "web.runtime.subscription": { readonly tier: string | number };
  "web.runtime.tools": undefined;
  "web.runtime.unlimited": undefined;
  "web.runtime.unreadable": { readonly why: string | number };
  "web.runtime.unreported": undefined;
  "web.runtime.unsupported": undefined;
  "web.runtime.unsupportedWhy": { readonly why: string | number };
  "web.runtime.usedAndLeft": { readonly left: string | number; readonly used: string | number };
  "web.runtime.usedBy": { readonly n: string | number };
  "web.runtime.windowUsedAndLeft": { readonly label: string | number; readonly left: string | number; readonly used: string | number };
  "web.session.hub.back": undefined;
  "web.session.hub.clear": undefined;
  "web.session.hub.clearFilter": undefined;
  "web.session.hub.codemode.button": undefined;
  "web.session.hub.codemode.description": undefined;
  "web.session.hub.codemode.outputLabel": undefined;
  "web.session.hub.codemode.run": undefined;
  "web.session.hub.codemode.scriptLabel": undefined;
  "web.session.hub.codemode.scriptPlaceholder": undefined;
  "web.session.hub.codemode.stats": { readonly calls: string | number; readonly sleeps: string | number; readonly steps: string | number };
  "web.session.hub.codemode.title": undefined;
  "web.session.hub.compact.button": undefined;
  "web.session.hub.compact.compacted": undefined;
  "web.session.hub.compact.skipped": undefined;
  "web.session.hub.copyId": undefined;
  "web.session.hub.empty": undefined;
  "web.session.hub.emptyFiltered": undefined;
  "web.session.hub.filterAgent": { readonly name: string | number };
  "web.session.hub.filterIssue": { readonly label: string | number };
  "web.session.hub.list": undefined;
  "web.session.hub.more": undefined;
  "web.session.hub.openIssue": undefined;
  "web.session.hub.openProfile": undefined;
  "web.session.hub.orchestratorRole": undefined;
  "web.session.hub.pick": undefined;
  "web.session.hub.recovery.groupEngines": undefined;
  "web.session.hub.recovery.groupExperts": undefined;
  "web.session.hub.recovery.noWorktree": undefined;
  "web.session.hub.recovery.openWorktree": undefined;
  "web.session.hub.recovery.rerunConfirm": undefined;
  "web.session.hub.recovery.rerunNote": undefined;
  "web.session.hub.recovery.rerunNotePlaceholder": undefined;
  "web.session.hub.recovery.rerunOther": undefined;
  "web.session.hub.recovery.rerunStartedToast": { readonly target: string | number };
  "web.session.hub.recovery.rerunTarget": undefined;
  "web.session.hub.recovery.rerunTargetPlaceholder": undefined;
  "web.session.hub.recovery.rerunTitle": undefined;
  "web.session.hub.recovery.resumePrompt": undefined;
  "web.session.hub.recovery.resumeSame": undefined;
  "web.session.hub.recovery.resumedToast": undefined;
  "web.session.hub.recovery.retrySame": undefined;
  "web.session.hub.scope.active": undefined;
  "web.session.hub.scope.all": undefined;
  "web.session.hub.scope.orchestrator": undefined;
  "web.session.hub.scope.worker": undefined;
  "web.session.hub.scopeLabel": undefined;
  "web.session.hub.search": undefined;
  "web.session.hub.searchHint": undefined;
  "web.session.hub.status.closed": undefined;
  "web.session.hub.status.done": undefined;
  "web.session.hub.status.failed": undefined;
  "web.session.hub.status.interrupted": undefined;
  "web.session.hub.status.listening": undefined;
  "web.session.hub.status.resting": undefined;
  "web.session.hub.status.unavailable": undefined;
  "web.session.hub.status.working": undefined;
  "web.session.hub.telemetry.context": { readonly pct: string | number; readonly used: string | number; readonly window: string | number };
  "web.session.hub.telemetry.contextCompact": { readonly pct: string | number };
  "web.session.hub.telemetry.errors": { readonly n: number };
  "web.session.hub.telemetry.retries": { readonly n: number };
  "web.session.hub.telemetry.tokenBreakdown": { readonly cached: string | number; readonly input: string | number; readonly output: string | number };
  "web.session.log.all": undefined;
  "web.session.log.failed": undefined;
  "web.session.log.farm": undefined;
  "web.session.log.fold": undefined;
  "web.session.log.heard": undefined;
  "web.session.log.less": undefined;
  "web.session.log.live": undefined;
  "web.session.log.noOutput": undefined;
  "web.session.log.ok": undefined;
  "web.session.log.pending": undefined;
  "web.session.log.process": undefined;
  "web.session.log.recalled": undefined;
  "web.session.log.running": undefined;
  "web.session.log.said": undefined;
  "web.session.log.see": { readonly n: string | number };
  "web.session.log.steps": { readonly n: string | number; readonly took: string | number };
  "web.session.log.subagentGot": undefined;
  "web.session.log.subagentSaid": undefined;
  "web.session.log.subagentThought": undefined;
  "web.session.log.thought": undefined;
  "web.session.log.told": undefined;
  "web.session.log.tool": { readonly name: string | number };
  "web.session.log.unfold": undefined;
  "web.session.runs.earlier": undefined;
  "web.session.runs.farm.channel_message_list": undefined;
  "web.session.runs.farm.channel_message_send": undefined;
  "web.session.runs.farm.channel_unread_list": undefined;
  "web.session.runs.farm.other": { readonly tool: string | number };
  "web.session.runs.farm.session_list": undefined;
  "web.session.runs.issue": undefined;
  "web.session.runs.process": undefined;
  "web.session.runs.span.cache": undefined;
  "web.session.runs.span.error": undefined;
  "web.session.runs.span.farm": undefined;
  "web.session.runs.span.heard": undefined;
  "web.session.runs.span.recalled": undefined;
  "web.session.runs.span.retry": undefined;
  "web.session.runs.span.said": undefined;
  "web.session.runs.span.thinking": undefined;
  "web.session.runs.span.tool": undefined;
  "web.session.runs.subagentGot": undefined;
  "web.session.runs.tag.said": undefined;
  "web.session.runs.tag.subagentSaid": undefined;
  "web.session.runs.tag.subagentThought": undefined;
  "web.session.runs.tag.thought": undefined;
  "web.session.runs.tag.usage": undefined;
  "web.session.runs.thoughtFor": { readonly n: string | number; readonly took: string | number };
  "web.session.runs.told": undefined;
  "web.session.runs.unasked": undefined;
  "web.session.runs.usedTools": { readonly n: number };
  "web.session.subagents.creator": { readonly who: string | number };
  "web.session.subagents.disconnected": { readonly ago: string | number };
  "web.session.subagents.heading": undefined;
  "web.session.subagents.lastMailbox": { readonly who: string | number };
  "web.session.subagents.lastWait": { readonly targets: string | number; readonly who: string | number };
  "web.session.subagents.mailbox": { readonly who: string | number };
  "web.session.subagents.noLog": undefined;
  "web.session.subagents.observed": { readonly ago: string | number; readonly status: string | number };
  "web.session.subagents.openLog": { readonly task: string | number };
  "web.session.subagents.root": undefined;
  "web.session.subagents.status.completed": undefined;
  "web.session.subagents.status.errored": undefined;
  "web.session.subagents.status.interrupted": undefined;
  "web.session.subagents.status.notFound": undefined;
  "web.session.subagents.status.pendingInit": undefined;
  "web.session.subagents.status.running": undefined;
  "web.session.subagents.status.shutdown": undefined;
  "web.session.subagents.status.unknown": undefined;
  "web.session.subagents.steps.completed": undefined;
  "web.session.subagents.steps.inProgress": undefined;
  "web.session.subagents.steps.pending": undefined;
  "web.session.subagents.steps.title": undefined;
  "web.session.subagents.wait": { readonly targets: string | number; readonly who: string | number };
  "web.session.trajectory.cacheHit": { readonly pct: string | number };
  "web.session.trajectory.collapseAll": undefined;
  "web.session.trajectory.contextUpdate": undefined;
  "web.session.trajectory.copyRawError": undefined;
  "web.session.trajectory.earlier": undefined;
  "web.session.trajectory.expandAll": undefined;
  "web.session.trajectory.failed": undefined;
  "web.session.trajectory.hideDetail": undefined;
  "web.session.trajectory.hired": { readonly ago: string | number };
  "web.session.trajectory.hiredAndLeft": { readonly hired: string | number; readonly left: string | number };
  "web.session.trajectory.input": undefined;
  "web.session.trajectory.lane.asked": undefined;
  "web.session.trajectory.lane.model": undefined;
  "web.session.trajectory.lane.tool": undefined;
  "web.session.trajectory.laneNoModel": undefined;
  "web.session.trajectory.laneNoTool": undefined;
  "web.session.trajectory.marked": undefined;
  "web.session.trajectory.modelTime": { readonly took: string | number };
  "web.session.trajectory.noMatch": undefined;
  "web.session.trajectory.noOutput": undefined;
  "web.session.trajectory.ok": undefined;
  "web.session.trajectory.openSettings": undefined;
  "web.session.trajectory.output": undefined;
  "web.session.trajectory.pending": undefined;
  "web.session.trajectory.quiet": undefined;
  "web.session.trajectory.run": { readonly n: string | number };
  "web.session.trajectory.running": undefined;
  "web.session.trajectory.runs": { readonly n: number };
  "web.session.trajectory.search": undefined;
  "web.session.trajectory.searchHint": undefined;
  "web.session.trajectory.steps": { readonly n: number };
  "web.session.trajectory.tokens": { readonly input: string | number; readonly output: string | number };
  "web.session.trajectory.tool": { readonly name: string | number };
  "web.session.trajectory.toolTime": { readonly took: string | number };
  "web.session.trajectory.want": undefined;
  "web.session.trajectory.wantHint": undefined;
  "web.session.trajectory.wrong": undefined;
  "web.setting.about.check": undefined;
  "web.setting.about.checking": undefined;
  "web.setting.about.cli": undefined;
  "web.setting.about.cliHint": { readonly command: string | number };
  "web.setting.about.cliInstall": undefined;
  "web.setting.about.cliNotOnPath": { readonly link: string | number };
  "web.setting.about.cliReady": { readonly command: string | number };
  "web.setting.about.cliRemove": undefined;
  "web.setting.about.cliReplace": undefined;
  "web.setting.about.cliReplaceConsequence": { readonly link: string | number };
  "web.setting.about.cliReplaceQuestion": undefined;
  "web.setting.about.cliTaken": { readonly link: string | number };
  "web.setting.about.copied": undefined;
  "web.setting.about.copy": undefined;
  "web.setting.about.details": undefined;
  "web.setting.about.dialogTitle": undefined;
  "web.setting.about.disabled": undefined;
  "web.setting.about.download": undefined;
  "web.setting.about.downloading": { readonly next: string | number; readonly percent: string | number };
  "web.setting.about.failedKind.install": undefined;
  "web.setting.about.failedKind.integrity": undefined;
  "web.setting.about.failedKind.network": undefined;
  "web.setting.about.failedKind.permission": undefined;
  "web.setting.about.failedKind.rateLimit": undefined;
  "web.setting.about.failedKind.signature": undefined;
  "web.setting.about.failedKind.unknown": undefined;
  "web.setting.about.files": undefined;
  "web.setting.about.home": undefined;
  "web.setting.about.homeHint": undefined;
  "web.setting.about.installing": { readonly next: string | number };
  "web.setting.about.lastChecked": { readonly time: string | number };
  "web.setting.about.manual.diskImage": { readonly next: string | number };
  "web.setting.about.manual.noBuild": { readonly next: string | number };
  "web.setting.about.manual.readOnly": { readonly next: string | number };
  "web.setting.about.manual.translocated": { readonly next: string | number };
  "web.setting.about.manualDownload": undefined;
  "web.setting.about.newFarmQuestion": undefined;
  "web.setting.about.ready": { readonly next: string | number };
  "web.setting.about.readyNewFarm": { readonly next: string | number };
  "web.setting.about.releaseNotesLink": undefined;
  "web.setting.about.repos": undefined;
  "web.setting.about.reposHint": undefined;
  "web.setting.about.restart": undefined;
  "web.setting.about.retry": undefined;
  "web.setting.about.reveal": undefined;
  "web.setting.about.settings": undefined;
  "web.setting.about.settingsHint": undefined;
  "web.setting.about.upToDate": undefined;
  "web.setting.about.update": undefined;
  "web.setting.about.updateHint": undefined;
  "web.setting.about.verifying": { readonly next: string | number };
  "web.setting.about.version": undefined;
  "web.setting.about.versionHint": undefined;
  "web.setting.about.workingQuestion": { readonly n: string | number };
  "web.setting.appearance.fontApplyFailed": undefined;
  "web.setting.appearance.fontEmpty": undefined;
  "web.setting.appearance.fontFallbackBadge": undefined;
  "web.setting.appearance.fontGroupFallback": undefined;
  "web.setting.appearance.fontGroupInstalled": undefined;
  "web.setting.appearance.fontLoadFailed": undefined;
  "web.setting.appearance.fontSearch": undefined;
  "web.setting.appearance.monoFont": undefined;
  "web.setting.appearance.monoFontHint": undefined;
  "web.setting.appearance.monoFontRow": undefined;
  "web.setting.appearance.motion": undefined;
  "web.setting.appearance.motionHint": undefined;
  "web.setting.appearance.motionOption.off": undefined;
  "web.setting.appearance.motionOption.on": undefined;
  "web.setting.appearance.motionOption.system": undefined;
  "web.setting.appearance.previewCodeHeading": undefined;
  "web.setting.appearance.previewNote": undefined;
  "web.setting.appearance.previewTitle": undefined;
  "web.setting.appearance.previewUiBody": undefined;
  "web.setting.appearance.previewUiHeading": undefined;
  "web.setting.appearance.scale": undefined;
  "web.setting.appearance.scaleHint": undefined;
  "web.setting.appearance.terminalFontSize": undefined;
  "web.setting.appearance.terminalFontSizeHint": undefined;
  "web.setting.appearance.theme": undefined;
  "web.setting.appearance.themeHint": undefined;
  "web.setting.appearance.themes.dark": undefined;
  "web.setting.appearance.themes.light": undefined;
  "web.setting.appearance.themes.system": undefined;
  "web.setting.capabilitiesSection.tabMemory": undefined;
  "web.setting.capabilitiesSection.tabSkills": undefined;
  "web.setting.data.backend": undefined;
  "web.setting.data.backendHint": undefined;
  "web.setting.data.backendLocalFs": undefined;
  "web.setting.data.backendMemory": undefined;
  "web.setting.data.backendS3": undefined;
  "web.setting.data.storageTitle": undefined;
  "web.setting.dataAboutSection.intro": undefined;
  "web.setting.feature.call": undefined;
  "web.setting.feature.image": undefined;
  "web.setting.feature.live": undefined;
  "web.setting.feature.orchestrator": undefined;
  "web.setting.feature.speakers": undefined;
  "web.setting.feature.speech": undefined;
  "web.setting.feature.transcription": undefined;
  "web.setting.feature.understanding": undefined;
  "web.setting.feature.vision": undefined;
  "web.setting.feature.voiceDesign": undefined;
  "web.setting.general.island": undefined;
  "web.setting.general.islandAgentsHint": undefined;
  "web.setting.general.islandAgentsTitle": undefined;
  "web.setting.general.islandColAgent": undefined;
  "web.setting.general.islandColRing": undefined;
  "web.setting.general.islandColVisibility": undefined;
  "web.setting.general.islandHint": undefined;
  "web.setting.general.islandPolicyAlertsOnly": undefined;
  "web.setting.general.islandPolicyMuted": undefined;
  "web.setting.general.islandPolicyNormal": undefined;
  "web.setting.general.islandPolicyPinned": undefined;
  "web.setting.general.islandPreview": undefined;
  "web.setting.general.islandRedact": undefined;
  "web.setting.general.islandRedactHint": undefined;
  "web.setting.general.islandShowEngineBadge": undefined;
  "web.setting.general.islandStyle": undefined;
  "web.setting.general.islandStyleAvatars": undefined;
  "web.setting.general.islandStyleBar": undefined;
  "web.setting.general.islandStyleDots": undefined;
  "web.setting.general.islandTitle": undefined;
  "web.setting.general.islandTrigger": undefined;
  "web.setting.general.islandTriggerActive": undefined;
  "web.setting.general.islandTriggerAlerts": undefined;
  "web.setting.general.islandTriggerAlways": undefined;
  "web.setting.general.languageHint": undefined;
  "web.setting.general.ringAuto": undefined;
  "web.setting.general.ringBerry": undefined;
  "web.setting.general.ringLeaf": undefined;
  "web.setting.general.ringWater": undefined;
  "web.setting.general.ringWheat": undefined;
  "web.setting.general.start": undefined;
  "web.setting.general.startHint": undefined;
  "web.setting.general.starts.farm": undefined;
  "web.setting.general.starts.workbench": undefined;
  "web.setting.general.startupTitle": undefined;
  "web.setting.github.cli": undefined;
  "web.setting.github.cliHint": undefined;
  "web.setting.github.login": undefined;
  "web.setting.github.loginHint": undefined;
  "web.setting.github.mode.gh": undefined;
  "web.setting.github.mode.none": undefined;
  "web.setting.github.mode.token": undefined;
  "web.setting.github.noGh": undefined;
  "web.setting.github.notLoggedIn": undefined;
  "web.setting.github.recheck": undefined;
  "web.setting.github.status": undefined;
  "web.setting.github.statusHint": undefined;
  "web.setting.github.token": undefined;
  "web.setting.github.tokenConfigured": undefined;
  "web.setting.github.tokenHint": undefined;
  "web.setting.github.tokenInput": undefined;
  "web.setting.github.tokenPlaceholder": undefined;
  "web.setting.integrations.chatHint": undefined;
  "web.setting.integrations.githubHint": undefined;
  "web.setting.integrations.mcpHint": undefined;
  "web.setting.integrations.remoteHint": undefined;
  "web.setting.keys.saved": undefined;
  "web.setting.language.en": undefined;
  "web.setting.language.label": undefined;
  "web.setting.language.line": undefined;
  "web.setting.language.title": undefined;
  "web.setting.language.zh": undefined;
  "web.setting.mcp.cleanedLegacyToast": { readonly count: string | number };
  "web.setting.mcp.cleanupLegacyGlobal": undefined;
  "web.setting.mcp.configPath": undefined;
  "web.setting.mcp.copiedSnippet": undefined;
  "web.setting.mcp.copySnippet": undefined;
  "web.setting.mcp.gitExcludeHint": undefined;
  "web.setting.mcp.gitExcludeLabel": undefined;
  "web.setting.mcp.hideSnippet": undefined;
  "web.setting.mcp.hostsTitle": undefined;
  "web.setting.mcp.httpEndpoint": undefined;
  "web.setting.mcp.install": undefined;
  "web.setting.mcp.installedToast": { readonly label: string | number };
  "web.setting.mcp.intro": undefined;
  "web.setting.mcp.legacyGlobalBody": undefined;
  "web.setting.mcp.legacyGlobalTitle": undefined;
  "web.setting.mcp.noRepoSelected": undefined;
  "web.setting.mcp.notDetected": undefined;
  "web.setting.mcp.params": undefined;
  "web.setting.mcp.projectScopeHint": undefined;
  "web.setting.mcp.projectScopeTitle": undefined;
  "web.setting.mcp.refresh": undefined;
  "web.setting.mcp.reinstall": undefined;
  "web.setting.mcp.selectRepo": undefined;
  "web.setting.mcp.showSnippet": undefined;
  "web.setting.mcp.snippet": undefined;
  "web.setting.mcp.statusInstalled": { readonly transport: string | number };
  "web.setting.mcp.statusNotInstalled": undefined;
  "web.setting.mcp.statusOutdated": { readonly current: string | number };
  "web.setting.mcp.statusUnsupported": undefined;
  "web.setting.mcp.uninstall": undefined;
  "web.setting.mcp.uninstalledToast": { readonly label: string | number };
  "web.setting.mcp.update": undefined;
  "web.setting.memory.intro": undefined;
  "web.setting.missing.binding": undefined;
  "web.setting.missing.deepseekKey": undefined;
  "web.setting.missing.mossAccount": undefined;
  "web.setting.missing.mossKey": undefined;
  "web.setting.missing.mossOff": undefined;
  "web.setting.models.intro": undefined;
  "web.setting.nav.appearance": undefined;
  "web.setting.nav.capabilities": undefined;
  "web.setting.nav.chat": undefined;
  "web.setting.nav.dataAbout": undefined;
  "web.setting.nav.general": undefined;
  "web.setting.nav.generalAppearance": undefined;
  "web.setting.nav.groupAgent": undefined;
  "web.setting.nav.groupConnect": undefined;
  "web.setting.nav.groupGeneral": undefined;
  "web.setting.nav.groupModels": undefined;
  "web.setting.nav.groupPersonal": undefined;
  "web.setting.nav.groupSystem": undefined;
  "web.setting.nav.integrations": undefined;
  "web.setting.nav.label": undefined;
  "web.setting.nav.mcp": undefined;
  "web.setting.nav.memory": undefined;
  "web.setting.nav.models": undefined;
  "web.setting.nav.profile": undefined;
  "web.setting.nav.providers": undefined;
  "web.setting.nav.remote": undefined;
  "web.setting.nav.search": undefined;
  "web.setting.nav.searchEmpty": undefined;
  "web.setting.nav.searchResults": undefined;
  "web.setting.nav.skills": undefined;
  "web.setting.nav.voice": undefined;
  "web.setting.nav.width": undefined;
  "web.setting.pages.appearance": undefined;
  "web.setting.pages.general": undefined;
  "web.setting.pages.memory": undefined;
  "web.setting.pages.models": undefined;
  "web.setting.pages.profile": undefined;
  "web.setting.pages.providers": undefined;
  "web.setting.pages.skills": undefined;
  "web.setting.pages.voice": undefined;
  "web.setting.profile.avatar": undefined;
  "web.setting.profile.avatarHint": undefined;
  "web.setting.profile.clearCustom": undefined;
  "web.setting.profile.displayName": undefined;
  "web.setting.profile.displayNameHint": undefined;
  "web.setting.profile.displayNamePlaceholder": undefined;
  "web.setting.profile.identity": undefined;
  "web.setting.profile.monogram": undefined;
  "web.setting.profile.preview": undefined;
  "web.setting.profile.previewGuide": undefined;
  "web.setting.profile.previewName": undefined;
  "web.setting.profile.previewTaglineEmpty": undefined;
  "web.setting.profile.saved": undefined;
  "web.setting.profile.tagline": undefined;
  "web.setting.profile.taglineHint": undefined;
  "web.setting.profile.taglinePlaceholder": undefined;
  "web.setting.profile.upload": undefined;
  "web.setting.profile.uploading": undefined;
  "web.setting.providers.intro": undefined;
  "web.setting.readiness.fix": undefined;
  "web.setting.readiness.lacks": { readonly feature: string | number; readonly why: string | number };
  "web.setting.readiness.ready": { readonly feature: string | number };
  "web.setting.remote.toggleHint": undefined;
  "web.setting.remote.toggleLabel": undefined;
  "web.setting.scope.device": undefined;
  "web.setting.scope.farm": undefined;
  "web.setting.source.address": { readonly label: string | number };
  "web.setting.source.closed": undefined;
  "web.setting.source.configure": { readonly label: string | number };
  "web.setting.source.enable": { readonly label: string | number };
  "web.setting.source.everything": undefined;
  "web.setting.source.everythingHint": undefined;
  "web.setting.source.key": { readonly label: string | number };
  "web.setting.source.keyHint": undefined;
  "web.setting.source.noKey": undefined;
  "web.setting.source.off": undefined;
  "web.setting.source.on": undefined;
  "web.setting.source.read": undefined;
  "web.setting.source.readHint": undefined;
  "web.setting.source.user": { readonly label: string | number };
  "web.setting.source.userHint": undefined;
  "web.setting.source.write": undefined;
  "web.setting.source.writeHint": undefined;
  "web.setting.words.about": undefined;
  "web.setting.words.appearance": undefined;
  "web.setting.words.chat": undefined;
  "web.setting.words.data": undefined;
  "web.setting.words.general": undefined;
  "web.setting.words.github": undefined;
  "web.setting.words.mcp": undefined;
  "web.setting.words.memory": undefined;
  "web.setting.words.models": undefined;
  "web.setting.words.profile": undefined;
  "web.setting.words.providerKey": undefined;
  "web.setting.words.remote": undefined;
  "web.setting.words.skills": undefined;
  "web.setting.words.voice": undefined;
  "web.shell.chat.activityCommand": { readonly n: string | number };
  "web.shell.chat.activityEdit": { readonly n: string | number };
  "web.shell.chat.activityFailed": { readonly n: string | number };
  "web.shell.chat.activityOther": { readonly n: string | number };
  "web.shell.chat.activityRead": { readonly n: string | number };
  "web.shell.chat.activityRunning": undefined;
  "web.shell.chat.activitySearch": { readonly n: string | number };
  "web.shell.chat.activitySteps": { readonly n: string | number };
  "web.shell.chat.activityThinking": { readonly n: string | number };
  "web.shell.chat.agent": undefined;
  "web.shell.chat.attachFile": undefined;
  "web.shell.chat.branchClean": undefined;
  "web.shell.chat.branchLastCommit": { readonly ago: string | number };
  "web.shell.chat.branchLines": { readonly added: string | number; readonly removed: string | number };
  "web.shell.chat.chooseModel": undefined;
  "web.shell.chat.compactFailed": { readonly why: string | number };
  "web.shell.chat.compacted": undefined;
  "web.shell.chat.compactedAuto": undefined;
  "web.shell.chat.compactedLeft": { readonly tokens: string | number };
  "web.shell.chat.compactedManual": undefined;
  "web.shell.chat.composerHints": undefined;
  "web.shell.chat.composerPlaceholder": { readonly runtime: string | number };
  "web.shell.chat.configFailed": { readonly why: string | number };
  "web.shell.chat.copied": undefined;
  "web.shell.chat.copy": undefined;
  "web.shell.chat.copyMarkdown": undefined;
  "web.shell.chat.editMessage": undefined;
  "web.shell.chat.emptyExample1": undefined;
  "web.shell.chat.emptyExample2": undefined;
  "web.shell.chat.emptyExample3": undefined;
  "web.shell.chat.emptyHint": undefined;
  "web.shell.chat.emptyTitle": undefined;
  "web.shell.chat.errorCategoryModel": undefined;
  "web.shell.chat.errorCategoryNetwork": undefined;
  "web.shell.chat.errorCategoryQuota": undefined;
  "web.shell.chat.errorCategoryRateLimit": undefined;
  "web.shell.chat.errorCategoryUnknown": undefined;
  "web.shell.chat.hookBlocked": { readonly hook: string | number };
  "web.shell.chat.hookFailed": { readonly hook: string | number };
  "web.shell.chat.hookNotice": undefined;
  "web.shell.chat.interactionAnswered": undefined;
  "web.shell.chat.interactionBadge": undefined;
  "web.shell.chat.interactionConfirm": undefined;
  "web.shell.chat.interactionCustomPlaceholder": undefined;
  "web.shell.chat.interactionDecline": undefined;
  "web.shell.chat.interactionDeclined": undefined;
  "web.shell.chat.interactionMulti": undefined;
  "web.shell.chat.jumpToLatest": undefined;
  "web.shell.chat.loadingModels": undefined;
  "web.shell.chat.mentionEmpty": undefined;
  "web.shell.chat.mentionTitle": undefined;
  "web.shell.chat.modeAsk": undefined;
  "web.shell.chat.modeAskHint": undefined;
  "web.shell.chat.modeBypass": undefined;
  "web.shell.chat.modeBypassHint": undefined;
  "web.shell.chat.modeFailed": { readonly why: string | number };
  "web.shell.chat.modePlan": undefined;
  "web.shell.chat.modePlanHint": undefined;
  "web.shell.chat.model": undefined;
  "web.shell.chat.noModels": undefined;
  "web.shell.chat.nonImageDropped": { readonly name: string | number };
  "web.shell.chat.notInstalled": undefined;
  "web.shell.chat.orchestrator": undefined;
  "web.shell.chat.pasteFailed": { readonly why: string | number };
  "web.shell.chat.pastedImage": undefined;
  "web.shell.chat.permissionAllowOnce": undefined;
  "web.shell.chat.permissionAllowSession": undefined;
  "web.shell.chat.permissionAllowed": undefined;
  "web.shell.chat.permissionBadge": undefined;
  "web.shell.chat.permissionDenied": undefined;
  "web.shell.chat.permissionDeny": undefined;
  "web.shell.chat.permissionDenyReasonPlaceholder": undefined;
  "web.shell.chat.permissionMode": undefined;
  "web.shell.chat.planApprove": undefined;
  "web.shell.chat.planApproved": undefined;
  "web.shell.chat.planBadge": undefined;
  "web.shell.chat.planFeedback": { readonly words: string | number };
  "web.shell.chat.planKeep": undefined;
  "web.shell.chat.planKeepPlaceholder": undefined;
  "web.shell.chat.planKept": undefined;
  "web.shell.chat.planWaiting": undefined;
  "web.shell.chat.refreshModels": undefined;
  "web.shell.chat.removeFile": { readonly name: string | number };
  "web.shell.chat.renameTab": undefined;
  "web.shell.chat.respondFailed": { readonly why: string | number };
  "web.shell.chat.retryCountdown": { readonly s: string | number };
  "web.shell.chat.retryMessage": undefined;
  "web.shell.chat.runtimeReady": undefined;
  "web.shell.chat.runtimeUnavailable": undefined;
  "web.shell.chat.runtimesFailed": { readonly why: string | number };
  "web.shell.chat.send": undefined;
  "web.shell.chat.sendDisabledEmpty": undefined;
  "web.shell.chat.sendDisabledSending": undefined;
  "web.shell.chat.sendFailed": { readonly why: string | number };
  "web.shell.chat.slashClear": undefined;
  "web.shell.chat.slashCompact": undefined;
  "web.shell.chat.slashEmpty": undefined;
  "web.shell.chat.slashModel": undefined;
  "web.shell.chat.slashPlan": undefined;
  "web.shell.chat.slashTitle": undefined;
  "web.shell.chat.startingSession": undefined;
  "web.shell.chat.statusWaiting": undefined;
  "web.shell.chat.steer": undefined;
  "web.shell.chat.steerHints": undefined;
  "web.shell.chat.steerPlaceholder": undefined;
  "web.shell.chat.steerTag": undefined;
  "web.shell.chat.stop": undefined;
  "web.shell.chat.stopFailed": { readonly why: string | number };
  "web.shell.chat.subagentPrompt": undefined;
  "web.shell.chat.subagentResult": undefined;
  "web.shell.chat.tabTitlePlaceholder": undefined;
  "web.shell.chat.telemetryCache": { readonly pct: string | number };
  "web.shell.chat.telemetryCacheTitle": undefined;
  "web.shell.chat.telemetryCached": undefined;
  "web.shell.chat.telemetryContext": { readonly pct: string | number };
  "web.shell.chat.telemetryContextTitle": undefined;
  "web.shell.chat.telemetryCost": undefined;
  "web.shell.chat.telemetryCostValue": { readonly last: string | number; readonly total: string | number };
  "web.shell.chat.telemetryDetails": undefined;
  "web.shell.chat.telemetryHide": undefined;
  "web.shell.chat.telemetryOutput": undefined;
  "web.shell.chat.telemetryQuota": { readonly pct: string | number };
  "web.shell.chat.telemetryQuotaTitle": undefined;
  "web.shell.chat.telemetryQuotaUnavailable": undefined;
  "web.shell.chat.telemetryReasoning": undefined;
  "web.shell.chat.telemetryTurns": { readonly tools: string | number; readonly turns: string | number };
  "web.shell.chat.telemetryUncached": undefined;
  "web.shell.chat.thinking": undefined;
  "web.shell.chat.thinkingBeforeReply": undefined;
  "web.shell.chat.thoughtHigh": undefined;
  "web.shell.chat.thoughtLevel": undefined;
  "web.shell.chat.thoughtLow": undefined;
  "web.shell.chat.thoughtMax": undefined;
  "web.shell.chat.thoughtMedium": undefined;
  "web.shell.chat.thoughtMinimal": undefined;
  "web.shell.chat.thoughtXhigh": undefined;
  "web.shell.chat.title": undefined;
  "web.shell.chat.todoTitle": undefined;
  "web.shell.chat.todoToolLabel": undefined;
  "web.shell.chat.toolDiffWorkingTree": undefined;
  "web.shell.chat.toolExit": { readonly code: string | number };
  "web.shell.chat.toolFailed": undefined;
  "web.shell.chat.toolHiddenLines": { readonly n: string | number };
  "web.shell.chat.toolInput": undefined;
  "web.shell.chat.toolLines": { readonly n: string | number };
  "web.shell.chat.toolNoOutput": undefined;
  "web.shell.chat.toolOk": undefined;
  "web.shell.chat.toolOpenDiff": undefined;
  "web.shell.chat.toolOpenFile": undefined;
  "web.shell.chat.toolOutput": undefined;
  "web.shell.chat.toolPending": undefined;
  "web.shell.chat.toolRunning": undefined;
  "web.shell.chat.toolShell": { readonly id: string | number };
  "web.shell.chat.turnCost": { readonly cost: string | number };
  "web.shell.chat.turnDuration": { readonly duration: string | number };
  "web.shell.chat.unreadCount": { readonly n: string | number };
  "web.shell.chat.webExcerpt": undefined;
  "web.shell.fileTree.collapseAllDirs": undefined;
  "web.shell.fileTree.copyAbsPath": undefined;
  "web.shell.fileTree.copyRelPath": undefined;
  "web.shell.fileTree.empty": undefined;
  "web.shell.fileTree.loading": undefined;
  "web.shell.fileTree.newTerminalInDir": undefined;
  "web.shell.fileTree.openInApp": undefined;
  "web.shell.fileTree.openWithDefault": undefined;
  "web.shell.fileTree.revealInFinder": undefined;
  "web.shell.fileTree.title": undefined;
  "web.shell.fileTree.unsupportedHint": undefined;
  "web.shell.git.branches": undefined;
  "web.shell.git.cancel": undefined;
  "web.shell.git.changes": undefined;
  "web.shell.git.clean": undefined;
  "web.shell.git.commitPlaceholder": undefined;
  "web.shell.git.commitStaged": { readonly count: string | number };
  "web.shell.git.commitSuccess": undefined;
  "web.shell.git.commits": undefined;
  "web.shell.git.committing": undefined;
  "web.shell.git.confirmDiscard": undefined;
  "web.shell.git.conflicts": undefined;
  "web.shell.git.createBtn": undefined;
  "web.shell.git.creatingWorktree": undefined;
  "web.shell.git.currentBranch": { readonly name: string | number };
  "web.shell.git.discardPath": { readonly path: string | number };
  "web.shell.git.filterBranches": undefined;
  "web.shell.git.loading": undefined;
  "web.shell.git.mainLabel": undefined;
  "web.shell.git.newBranchPlaceholder": undefined;
  "web.shell.git.newWorktree": undefined;
  "web.shell.git.noBranches": undefined;
  "web.shell.git.noCommits": undefined;
  "web.shell.git.noMatchingBranches": undefined;
  "web.shell.git.noStaged": undefined;
  "web.shell.git.notRepo": undefined;
  "web.shell.git.refresh": undefined;
  "web.shell.git.removeFailed": { readonly why: string | number };
  "web.shell.git.removedWorktree": { readonly label: string | number };
  "web.shell.git.removing": undefined;
  "web.shell.git.stageAll": undefined;
  "web.shell.git.stageAllCount": { readonly count: string | number };
  "web.shell.git.stagePath": { readonly path: string | number };
  "web.shell.git.staged": undefined;
  "web.shell.git.stagedEmpty": undefined;
  "web.shell.git.switchBranch": { readonly name: string | number };
  "web.shell.git.switching": undefined;
  "web.shell.git.tab.branches": { readonly count: string | number };
  "web.shell.git.tab.changes": undefined;
  "web.shell.git.tab.changesCount": { readonly count: string | number };
  "web.shell.git.tab.commits": undefined;
  "web.shell.git.title": undefined;
  "web.shell.git.unstageAll": undefined;
  "web.shell.git.unstagePath": { readonly path: string | number };
  "web.shell.git.worktrees": undefined;
  "web.shell.git.wtChangedCount": { readonly n: string | number };
  "web.shell.git.wtClean": undefined;
  "web.shell.git.wtConfirmDelete": undefined;
  "web.shell.git.wtConfirmDeletePrompt": undefined;
  "web.shell.git.wtConflictsCount": { readonly n: string | number };
  "web.shell.git.wtDirtyPrompt": undefined;
  "web.shell.git.wtForceDelete": undefined;
  "web.shell.git.wtRemoveMenu": undefined;
  "web.shell.git.wtRunning": undefined;
  "web.shell.palette.a11y.commands": undefined;
  "web.shell.palette.a11y.files": undefined;
  "web.shell.palette.a11y.search": undefined;
  "web.shell.palette.empty.commands": undefined;
  "web.shell.palette.empty.files": undefined;
  "web.shell.palette.empty.search": undefined;
  "web.shell.palette.footer.close": undefined;
  "web.shell.palette.footer.run": undefined;
  "web.shell.palette.footer.select": undefined;
  "web.shell.palette.groups.artifacts": undefined;
  "web.shell.palette.groups.issues": undefined;
  "web.shell.palette.groups.recent": undefined;
  "web.shell.palette.groups.runs": undefined;
  "web.shell.palette.mode.commands": undefined;
  "web.shell.palette.mode.files": undefined;
  "web.shell.palette.mode.search": undefined;
  "web.shell.palette.placeholder.commands": undefined;
  "web.shell.palette.placeholder.files": undefined;
  "web.shell.palette.placeholder.search": undefined;
  "web.shell.palette.searching": undefined;
  "web.shell.repoDetail.activity": undefined;
  "web.shell.repoDetail.activitySummary": { readonly tabs: string | number; readonly worktrees: string | number };
  "web.shell.repoDetail.badgeFolder": undefined;
  "web.shell.repoDetail.badgeManaged": undefined;
  "web.shell.repoDetail.badgeMounted": undefined;
  "web.shell.repoDetail.branch": undefined;
  "web.shell.repoDetail.closeFolder": undefined;
  "web.shell.repoDetail.commits": undefined;
  "web.shell.repoDetail.copied": undefined;
  "web.shell.repoDetail.languages": undefined;
  "web.shell.repoDetail.maxSessions": undefined;
  "web.shell.repoDetail.newChat": undefined;
  "web.shell.repoDetail.newTerminal": undefined;
  "web.shell.repoDetail.openFullPage": undefined;
  "web.shell.repoDetail.openIssues": undefined;
  "web.shell.repoDetail.prReady": undefined;
  "web.shell.repoDetail.prUnavailable": undefined;
  "web.shell.repoDetail.pullRequest": undefined;
  "web.shell.repoDetail.repoType": undefined;
  "web.shell.repoDetail.runningSessions": undefined;
  "web.shell.repoDetail.sectionOverview": undefined;
  "web.shell.repoDetail.tabsCount": { readonly n: string | number };
  "web.shell.repoDetail.typeFolder": undefined;
  "web.shell.repoDetail.typeGit": undefined;
  "web.shell.repoDetail.worktrees": undefined;
  "web.shell.section.collapse": { readonly title: string | number };
  "web.shell.section.expand": { readonly title: string | number };
  "web.shell.sidebar.addRepo": undefined;
  "web.shell.sidebar.addRepoTooltip": undefined;
  "web.shell.sidebar.attentionCount": { readonly n: string | number };
  "web.shell.sidebar.backToRepos": undefined;
  "web.shell.sidebar.chatWaiting": undefined;
  "web.shell.sidebar.closeFolder": { readonly name: string | number };
  "web.shell.sidebar.closeFolderMenu": undefined;
  "web.shell.sidebar.closeTab": undefined;
  "web.shell.sidebar.collapseAll": undefined;
  "web.shell.sidebar.collapseAllTooltip": undefined;
  "web.shell.sidebar.copyPath": undefined;
  "web.shell.sidebar.expandCurrent": undefined;
  "web.shell.sidebar.expandCurrentTooltip": undefined;
  "web.shell.sidebar.files": undefined;
  "web.shell.sidebar.gitBranches": undefined;
  "web.shell.sidebar.gitChanges": undefined;
  "web.shell.sidebar.gitCommits": undefined;
  "web.shell.sidebar.mainLabel": undefined;
  "web.shell.sidebar.mainWorktree": { readonly label: string | number };
  "web.shell.sidebar.needsAttention": undefined;
  "web.shell.sidebar.newChatHere": undefined;
  "web.shell.sidebar.newMenu": { readonly name: string | number };
  "web.shell.sidebar.newTerminalHere": undefined;
  "web.shell.sidebar.ready": undefined;
  "web.shell.sidebar.readyAgent": { readonly agent: string | number };
  "web.shell.sidebar.readyCount": { readonly n: string | number };
  "web.shell.sidebar.removeWorktree": undefined;
  "web.shell.sidebar.repoDetails": undefined;
  "web.shell.sidebar.revealInFinder": undefined;
  "web.shell.sidebar.running": undefined;
  "web.shell.sidebar.runningAgent": { readonly agent: string | number };
  "web.shell.sidebar.tabMore": undefined;
  "web.shell.sidebar.terminalCount": { readonly n: string | number };
  "web.shell.sidebar.title": undefined;
  "web.shell.sidebar.toggleSidebar": undefined;
  "web.shell.sidebar.toggleSidebarTooltip": undefined;
  "web.shell.sidebar.workingCount": { readonly n: string | number };
  "web.shell.swarm.boardAll": undefined;
  "web.shell.swarm.boardBrief": undefined;
  "web.shell.swarm.boardCount": { readonly shown: string | number; readonly total: string | number };
  "web.shell.swarm.boardEmpty": undefined;
  "web.shell.swarm.boardFilterPlaceholder": undefined;
  "web.shell.swarm.boardJumpLatest": undefined;
  "web.shell.swarm.closeDrawer": undefined;
  "web.shell.swarm.openDrawer": undefined;
  "web.shell.swarm.overviewEmpty": undefined;
  "web.shell.swarm.pill": { readonly active: string | number; readonly working: string | number };
  "web.shell.swarm.roleCoordinator": undefined;
  "web.shell.swarm.roleWorker": undefined;
  "web.shell.swarm.rosterSelectHint": undefined;
  "web.shell.swarm.stateKilled": undefined;
  "web.shell.swarm.stateStopped": undefined;
  "web.shell.swarm.stateWaiting": undefined;
  "web.shell.swarm.stateWaitingAll": { readonly seq: string | number };
  "web.shell.swarm.stateWaitingMentions": { readonly seq: string | number };
  "web.shell.swarm.stateWorking": undefined;
  "web.shell.swarm.tabBoard": undefined;
  "web.shell.swarm.tabOverview": undefined;
  "web.shell.swarm.tabRoster": undefined;
  "web.shell.swarm.transcriptEmpty": undefined;
  "web.shell.swarm.transcriptFailed": { readonly why: string | number };
  "web.shell.swarm.transcriptRefresh": undefined;
  "web.shell.swarm.transcriptThinking": undefined;
  "web.shell.swarm.transcriptTitle": undefined;
  "web.voice.moss.bindingSummaryNote": undefined;
  "web.voice.moss.bindingSummaryTitle": undefined;
  "web.voice.moss.connecting": undefined;
  "web.voice.moss.hangUp": undefined;
  "web.voice.moss.intro": undefined;
  "web.voice.moss.listeningPrompt": undefined;
  "web.voice.moss.liveModel": undefined;
  "web.voice.moss.liveModelHint": undefined;
  "web.voice.moss.manageAll": undefined;
  "web.voice.moss.mute": undefined;
  "web.voice.moss.mutedLabel": undefined;
  "web.voice.moss.nativeCall": undefined;
  "web.voice.moss.nativeNotice": undefined;
  "web.voice.moss.orchestratorLabel": undefined;
  "web.voice.moss.readyPrompt": undefined;
  "web.voice.moss.speechModel": undefined;
  "web.voice.moss.speechModelHint": undefined;
  "web.voice.moss.talk": undefined;
  "web.voice.moss.transcriptionModel": undefined;
  "web.voice.moss.transcriptionModelHint": undefined;
  "web.voice.moss.unbound": undefined;
  "web.voice.moss.unmute": undefined;
  "web.voice.moss.voicesCount": { readonly n: string | number };
  "web.voice.moss.voicesEmpty": undefined;
  "web.voice.moss.voicesHint": undefined;
  "web.voice.moss.voicesTitle": undefined;
  "web.voice.moss.youLabel": undefined;
  "web.voice.voice.dictate.connecting": undefined;
  "web.voice.voice.dictate.finishing": undefined;
  "web.voice.voice.dictate.listening": undefined;
  "web.voice.voice.dictate.polishing": undefined;
  "web.voice.voice.dictate.start": undefined;
  "web.voice.voice.dictate.stop": undefined;
  "web.voice.voice.moss.checking": undefined;
  "web.voice.voice.moss.ok": undefined;
  "web.voice.voice.moss.verify": undefined;
  "web.voice.voice.noSettings": { readonly why: string | number };
  "web.voice.voice.persona.greeting": undefined;
  "web.voice.voice.persona.greetingHint": undefined;
  "web.voice.voice.persona.intro": undefined;
  "web.voice.voice.persona.open": undefined;
  "web.voice.voice.persona.openParts": undefined;
  "web.voice.voice.persona.page": undefined;
  "web.voice.voice.persona.persona": undefined;
  "web.voice.voice.persona.personaHint": undefined;
  "web.voice.voice.saved": undefined;
  "web.voice.voice.section.label": undefined;
}
