package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/agent"
	"vibevalley.dev/vibevalley/internal/connector"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/media/storage"
	noteengine "vibevalley.dev/vibevalley/internal/note/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/servertest"
	"vibevalley.dev/vibevalley/internal/setting"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/plugin"
	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/genui"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
)

// TestOverrides allows tests and CLI flag overrides to inject storage, clock,
// offline voice port, or scripted runtime without mutating process globals.
type TestOverrides struct {
	Storage          *storage.Config
	Clock            core.Clock
	VoicePort        media.VoiceCallPort
	FakeRuntime      *servertest.FakeRuntime
	Runtime          agent.RuntimePort
	ConnectorOptions *connector.Options
	Browser          *browser.Engine
	Computer         *computer.Engine
	MediaHTTP        media.Fetcher
	MediaDownload    media.Fetcher
	SkipHomeLock     bool
}

func offlineFakeMediaFetcher() media.Fetcher {
	return media.FetchFunc(func(_ context.Context, _ media.HTTPRequest) (*media.HTTPResponse, error) {
		return nil, errors.New("offline fake-mode media fetcher: external provider calls disabled")
	})
}

type mcpEndpoint struct {
	url   string
	token string
	port  int
}

// App is the immutable composition root returned by CreateApp / CreateAppWithOverrides.
type App struct {
	router        *Router
	orch          *Orchestration
	inproc        *gateway.InProcBridge
	homeLock      *env.HomeLock
	sql           *store.Store
	store         *serverEnv
	runtimeBridge *agent.Bridge
	plugins       *plugin.Manager
	gatewayExt    *plugin.GatewayExtension
	browser       *browser.Engine
	remote        *gateway.RemoteManager
	tasks         *core.TaskGroup
	ports         gateway.GatewayPorts
	mcpEP         *atomic.Pointer[mcpEndpoint]
	closeOnce     sync.Once
}

// Server returns the gateway.Server interface implemented by Router.
func (a *App) Server() gateway.Server { return a.router }

// Router returns the concrete Router.
func (a *App) Router() *Router { return a.router }

// InProc returns the zero-serialization in-process bridge for the desktop client.
func (a *App) InProc() *gateway.InProcBridge { return a.inproc }

// Feed returns the lock-free 6-slice StateFeed.
func (a *App) Feed() *feed.StateFeed { return a.store.Feed }

// SQL returns the verified 37-table store.Store.
func (a *App) SQL() *store.Store { return a.sql }

// Ports returns the assembled non-RPC gateway ports (MCP, RemoteAuth, Media, Storage).
func (a *App) Ports() gateway.GatewayPorts { return a.ports }

func storageAttachmentReader(backend storage.Backend) func(context.Context, string) ([]byte, bool, error) {
	return func(ctx context.Context, id string) ([]byte, bool, error) {
		if backend == nil {
			return nil, false, nil
		}
		data, _, ok, err := backend.Get(ctx, storage.AttachmentKey(id))
		return data, ok, err
	}
}

// RuntimeBridge returns the integrated OAR / Vivian / Durable / MachineBus bridge.
func (a *App) RuntimeBridge() *agent.Bridge { return a.runtimeBridge }

// Gateway returns the in-process 2-tool progressive GatewayExtension attached to Vivian.
func (a *App) Gateway() *plugin.GatewayExtension { return a.gatewayExt }

// ServeLoopback starts the authenticated 127.0.0.1 HTTP/SSE/MCP listener.
func (a *App) ServeLoopback(addr string) (*gateway.Listener, error) {
	ln, err := gateway.Serve(a.router, a.ports, addr)
	if err != nil {
		return nil, err
	}
	if a.mcpEP != nil {
		var port int
		if u, pErr := url.Parse(ln.URL()); pErr == nil {
			port, _ = strconv.Atoi(u.Port())
		}
		a.mcpEP.Store(&mcpEndpoint{
			url:   ln.URL() + "/mcp",
			token: ln.LocalToken(),
			port:  port,
		})
	}
	return ln, nil
}

// Handler builds an http.Handler for in-memory / httptest integration tests.
func (a *App) Handler(localToken string) http.Handler {
	return gateway.Handler(a.router, a.ports, false, localToken)
}

// Close cooperatively drains subscriptions, remote listener, background tasks,
// StateFeed, database pools, and releases the home directory lock.
func (a *App) Close(ctx context.Context) error {
	var firstErr error
	a.closeOnce.Do(func() {
		a.router.CloseSubscriptions()
		if a.remote != nil {
			_ = a.remote.Close(ctx)
		}
		if a.router != nil && a.router.d.note != nil {
			a.router.d.note.FlushCollab(ctx)
		}
		if a.router != nil && a.router.d.connector != nil {
			a.router.d.connector.Close()
		}
		if a.router != nil && a.router.d.media != nil {
			a.router.d.media.Close()
		}
		if a.router != nil && a.router.d.voice != nil {
			if st, _ := a.router.d.voice.State(); st != protocol.CallStateIdle {
				_ = a.router.d.voice.Stop(ctx, "server shutdown")
			}
		}
		if a.plugins != nil {
			a.plugins.Close()
		}
		if a.browser != nil {
			_ = a.browser.Close()
		}
		if a.runtimeBridge != nil {
			_ = a.runtimeBridge.Close(ctx)
		}
		if a.tasks != nil {
			_ = a.tasks.Shutdown(5 * time.Second)
		}
		if a.store != nil && a.store.Feed != nil {
			a.store.Feed.Close()
		}
		if a.sql != nil {
			if err := a.sql.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if closer, ok := a.ports.Storage.(io.Closer); ok {
			if err := closer.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if a.homeLock != nil {
			if err := a.homeLock.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	})
	return firstErr
}

// CreateApp boots the full server with default environment-derived storage and locking.
func CreateApp(ctx context.Context, cfg Config) (*App, error) {
	return CreateAppWithOverrides(ctx, cfg, TestOverrides{})
}

// CreateAppWithOverrides boots the full server with explicit dependency overrides.
func CreateAppWithOverrides(ctx context.Context, cfg Config, overrides TestOverrides) (*App, error) {
	bootStarted := time.Now()
	agent.EnsureUserToolPath()
	if err := ensureHomeDirs(cfg.Home); err != nil {
		return nil, &StartError{Kind: StartErrorKindBoot, Message: err.Error(), Cause: err}
	}

	var homeLock *env.HomeLock
	if !overrides.SkipHomeLock {
		lk, err := env.AcquireLock(cfg.Home)
		if err != nil {
			return nil, startErrFromLock(err)
		}
		homeLock = lk
	}
	releaseLock := func() {
		if homeLock != nil {
			_ = homeLock.Close()
		}
	}

	clock := overrides.Clock
	if clock == nil {
		clock = core.SystemClock{}
	}

	sqlSvc, dbPath, err := openSQLService(ctx, cfg)
	if err != nil {
		releaseLock()
		return nil, startErrFromDB(err, dbPath)
	}

	storageCfg := storage.LocalConfig(env.HomeSubdirAttachments.PathUnder(cfg.Home))
	if overrides.Storage != nil {
		storageCfg = *overrides.Storage
	}
	backend, err := storage.Open(storageCfg, clock)
	if err != nil {
		_ = sqlSvc.Close()
		releaseLock()
		return nil, &StartError{Kind: StartErrorKindStorage, Message: err.Error(), Cause: err}
	}

	stateFeed := feed.NewStateFeed()
	sqlSvc.SetOnDomainDirty(func(mask protocol.SliceMask, stamps []protocol.DomainStampKind) {
		if mask != 0 {
			stateFeed.MarkDirty(mask)
		}
		if len(stamps) > 0 {
			stateFeed.BumpDomain(stamps...)
		}
	})
	tasks := core.NewTaskGroup(context.Background())
	store := newServerEnv(sqlSvc, clock, cfg.Home, cfg.WorkRoot, cfg.Version, stateFeed, backend, tasks)

	ghTok := ""
	if cfg.GitHubToken != nil {
		ghTok = cfg.GitHubToken.Expose()
	}
	settingSvc := setting.Open(ctx, setting.Deps{
		Home:               cfg.Home,
		WorkRoot:           cfg.WorkRoot,
		Version:            cfg.Version,
		Clock:              clock,
		EnvDeepSeekKey:     cfg.DeepSeekAPIKey.Expose(),
		EnvDeepSeekBaseURL: cfg.DeepSeekBaseURL,
		EnvMossKey:         cfg.MossAPIKey.Expose(),
		EnvGitHubToken:     ghTok,
		StorageBackendID:   string(backend.Kind()),
		BumpDomain:         stateFeed.BumpDomain,
	})
	providerSvc := setting.NewProvider(settingSvc)
	if !cfg.FakeMode {
		providerSvc.WithLiveDiscovery(ai.BuildHTTPClient())
	}
	repoSvc := openRepoService(ctx, repoDeps{
		KV:          sqlSvc.KV,
		Clock:       clock,
		WorkRoot:    cfg.WorkRoot,
		GitHubToken: settingSvc.EffectiveGitHubToken,
		BumpDomain:  stateFeed.BumpDomain,
	})
	projectSvc := openProjectService(ctx, projectDeps{
		Repo:      sqlSvc.Project,
		Clock:     clock,
		ListRepos: repoSvc.List,
	})
	userSvc, err := openUserService(ctx, userDeps{
		Repo:     sqlSvc.User,
		Clock:    clock,
		Version:  cfg.Version,
		Channel:  cfg.Channel,
		TeamMode: cfg.TeamMode,
	})
	if err != nil {
		_ = tasks.Shutdown(2 * time.Second)
		if closer, ok := backend.(io.Closer); ok {
			_ = closer.Close()
		}
		_ = sqlSvc.Close()
		releaseLock()
		return nil, &StartError{Kind: StartErrorKindDatabase, Message: err.Error(), Cause: err}
	}
	gameSvc := openGameService(ctx, gameDeps{
		KV:    sqlSvc.KV,
		Clock: clock,
	})
	svcs := &serverServices{}
	orch := newOrchestration(store, svcs)
	issueSvc := openIssueService(ctx, issueDeps{
		IssueRepo:         sqlSvc.Issue,
		LinkRepo:          sqlSvc.Link,
		SessionRepo:       sqlSvc.Session,
		OutboxRepo:        sqlSvc.Outbox,
		SessionsForIssues: sqlSvc.SessionsForIssues,
		Clock:             clock,
		WorkRoot:          cfg.WorkRoot,
		ListRepos:         repoSvc.List,
		OnDone:            orch.OnIssueDone,
		OnIssueAssigned:   orch.WakeIssueOutbox,
		OnIssueComment:    orch.HandleIssueComment,
		CreateBodyNote:    orch.CreateIssueBodyNote,
		AttachBodyNote:    orch.AttachIssueBodyNote,
		DeleteBodyNote:    orch.DeleteIssueBodyNote,
		SyncBodyNote:      orch.SyncIssueBodyNote,
		NextSeq:           store.NextSeq,
	})
	svcs.issue = issueSvc
	channelSvc := openChannelService(ctx, channelDeps{
		ChannelRepo:   sqlSvc.Channel,
		UserRepo:      sqlSvc.User,
		StorageRepo:   sqlSvc.Storage,
		InboxRepo:     sqlSvc.Inbox,
		Storage:       backend,
		Clock:         clock,
		ResolveHandle: userSvc.ResolveHandle,
	})
	connOpts := connector.DefaultOptions()
	if cfg.WeixinBaseURL != "" {
		connOpts.WeixinBaseURL = cfg.WeixinBaseURL
	}
	if overrides.ConnectorOptions != nil {
		connOpts = *overrides.ConnectorOptions
		if connOpts.WeixinBaseURL == "" && cfg.WeixinBaseURL != "" {
			connOpts.WeixinBaseURL = cfg.WeixinBaseURL
		}
	}
	connectorSvc := connector.New(connector.Deps{
		Repo:           sqlSvc.Connector,
		Clock:          clock,
		Tasks:          tasks,
		Options:        connOpts,
		OutboxSettings: settingSvc.ConnectorOutboxSettings,
		MarkDirty:      stateFeed.MarkDirty,
		BumpDomain:     stateFeed.BumpDomain,
	})
	cronSvc := newCronService(cronDeps{
		Repo:  sqlSvc.Cron,
		Clock: clock,
	})

	voicePort := overrides.VoicePort
	if voicePort == nil && cfg.FakeMode {
		voicePort = servertest.NewFakeVoicePort()
	}
	var mossAccountFn func() (string, string, string, bool)
	if !cfg.FakeMode {
		mossAccountFn = providerSvc.EffectiveMossLiveAccount
	}
	voiceSvc := media.NewVoiceService(media.VoiceDeps{
		Readiness:   func() map[protocol.Feature]protocol.Readiness { return settingSvc.Get().Readiness },
		MossAccount: mossAccountFn,
		Clock:       clock,
		Port:        voicePort,
		NextSeq:     store.NextSeq,
		MarkDirty:   stateFeed.MarkDirty,
	})

	noteSvc := noteengine.Open(ctx, noteengine.Deps{
		SQL:     sqlSvc,
		Storage: backend,
		Clock:   clock,
		Home:    cfg.Home,
		Tasks:   tasks,
		ActorOf: func(ctx context.Context) noteengine.Actor {
			act := ActorFrom(ctx)
			return noteengine.Actor{
				UserID:      act.UserID,
				Handle:      act.Handle,
				DisplayName: act.DisplayName,
				Kind:        act.ActorKind(),
				BotID:       act.AgentID,
				SessionID:   act.SessionID,
			}
		},
		IssueBodyNoteID:   orch.IssueBodyNoteID,
		CreateWrapUpIssue: orch.CreateWrapUpIssue,
		SetIssueBodyNote:  orch.SetIssueBodyNote,
	})
	svcs.note = noteSvc
	if _, repairErr := repairSyntheticBodyNotes(ctx, sqlSvc, noteSvc, issueSvc); repairErr != nil {
		slog.Warn("synthetic body note repair failed during startup", "err", repairErr)
	}
	svcs.channel = channelSvc
	svcs.game = gameSvc
	mediaHTTP := overrides.MediaHTTP
	if mediaHTTP == nil && cfg.FakeMode {
		mediaHTTP = offlineFakeMediaFetcher()
	}
	mediaDownload := overrides.MediaDownload
	if mediaDownload == nil && cfg.FakeMode {
		mediaDownload = offlineFakeMediaFetcher()
	}
	mediaSvc, err := media.Open(ctx, media.Deps{
		MediaRepo:           sqlSvc.Media,
		StorageRepo:         sqlSvc.Storage,
		Storage:             backend,
		Clock:               clock,
		Home:                cfg.Home,
		MarkDirty:           stateFeed.MarkDirty,
		BumpDomain:          stateFeed.BumpDomain,
		SceneAccount:        providerSvc.SceneAccount,
		ProviderAccount:     providerSvc.ProviderAccount,
		ResolveChannelAgent: orch.ResolveChannelAgent,
		HTTPFetcher:         mediaHTTP,
		DownloadFetcher:     mediaDownload,
	})
	if err != nil {
		_ = tasks.Shutdown(2 * time.Second)
		if closer, ok := backend.(io.Closer); ok {
			_ = closer.Close()
		}
		_ = sqlSvc.Close()
		releaseLock()
		return nil, &StartError{Kind: StartErrorKindDatabase, Message: err.Error(), Cause: err}
	}

	mcpEP := &atomic.Pointer[mcpEndpoint]{}
	artifactDir := filepath.Join(cfg.Home, "captures")

	browserEng := overrides.Browser
	if browserEng == nil {
		browserEng = browser.NewEngine(browser.Options{
			ProfileDir: filepath.Join(cfg.Home, "browser-profiles", "default"),
			Headless:   true,
			Policy: browser.Policy{
				AllowLocalDev: true,
				BlockedLoopbackPorts: func() []int {
					if ep := mcpEP.Load(); ep != nil && ep.port > 0 {
						return []int{ep.port}
					}
					return nil
				},
			},
		})
	}
	computerEng := overrides.Computer
	if computerEng == nil {
		// Full-desktop scope by default (AllowedApps empty), protected by KillSwitch, TCC preflight,
		// SecureEventInput password fuse, voice barge-in hold gate, and physical HID mouse/Esc yield.
		computerEng = computer.NewEngine(computer.Options{
			Policy: computer.Policy{
				RequirePermissions:   true,
				YieldOnPhysicalInput: true,
				BeforeActionGate: func(gateCtx context.Context, _ string) error {
					return voiceSvc.Runtime().WaitForSpeechHoldClear(gateCtx)
				},
			},
		})
	}

	computerTracker := newComputerTakeoverTracker(computerEng, clock, stateFeed.FlushSync)
	tasks.Go("computer-activity-expiry", computerTracker.runExpiry)

	pluginDirs := []string{filepath.Join(cfg.Home, "plugins")}
	if wr := filepath.Clean(cfg.WorkRoot); wr != "" && wr != "." {
		wsPlugins := filepath.Join(wr, ".vibevalley", "plugins")
		if wsPlugins != pluginDirs[0] {
			pluginDirs = append(pluginDirs, wsPlugins)
		}
	}
	pluginMgr := plugin.NewManager(nil, pluginDirs, plugin.HostConfig{
		WorkspaceRoot:       cfg.WorkRoot,
		AllowedCapabilities: plugin.AllCapabilities,
		KV:                  newSQLPluginKVStore(sqlSvc.KV, clock),
		Browser:             browserEng,
		Computer:            computerEng,
	})
	pluginMgr.Reload(ctx)
	gatewayExt := plugin.NewGatewayExtension(
		pluginMgr,
		plugin.NewBrowserGatewaySource(browserEng, artifactDir),
		plugin.NewComputerGatewaySource(computerEng, artifactDir),
	)

	mcpTokens := NewMCPTokenRegistry()
	rtBridge, err := agent.OpenBridge(ctx, agent.Options{
		Home:             cfg.Home,
		Store:            sqlSvc,
		Clock:            clock,
		Tasks:            tasks,
		ServerVersion:    cfg.Version,
		FakeMode:         cfg.FakeMode,
		ChatRouting:      providerSvc.EffectiveChatRouting(),
		SearchResolver:   providerSvc.EffectiveWebSearch,
		AttachmentReader: mediaSvc.AttachmentReadBytes,
		Gateway:          gatewayExt,
		MCPServerProvider: func(sessionID, runtimeID string) *oarcore.McpServer {
			return mintMCPServerSpec(mcpEP, mcpTokens, sessionID, runtimeID, "")
		},
		MCPServerForBot: func(tokenKey, runtimeID, botID string) *oarcore.McpServer {
			return mintMCPServerSpec(mcpEP, mcpTokens, tokenKey, runtimeID, botID)
		},
		OnSessionClosed: func(sessionID string) {
			mcpTokens.RevokeSession(sessionID)
		},
		OnSessionPrefixClosed: func(prefix string) {
			mcpTokens.RevokeSessionPrefix(prefix)
		},
		OnMachineChange: func(_ protocol.Machine, _ bool) {
			store.Feed.MarkDirty(protocol.SliceMaskSessions)
		},
	})
	if err != nil {
		pluginMgr.Close()
		_ = browserEng.Close()
		_ = tasks.Shutdown(2 * time.Second)
		_ = sqlSvc.Close()
		releaseLock()
		return nil, &StartError{Kind: StartErrorKindBoot, Message: err.Error(), Cause: err}
	}

	var runtimePort agent.RuntimePort
	switch {
	case overrides.Runtime != nil:
		runtimePort = overrides.Runtime
	case overrides.FakeRuntime != nil:
		runtimePort = agent.NewFakeRuntimePort(overrides.FakeRuntime.NextReplyForPrompt, cfg.Version, rtBridge)
	case cfg.FakeMode:
		runtimePort = agent.NewFakeRuntimePort(servertest.NewFakeRuntime().NextReplyForPrompt, cfg.Version, rtBridge)
	default:
		runtimePort = rtBridge
	}
	agentSvc := agent.Open(ctx, agent.Deps{
		SessionRepo:        sqlSvc.Session,
		BotRepo:            sqlSvc.Bot,
		InboxRepo:          sqlSvc.Inbox,
		MemoryRepo:         sqlSvc.Memory,
		KVRepo:             sqlSvc.KV,
		StorageRepo:        sqlSvc.Storage,
		ReadAttachment:     storageAttachmentReader(backend),
		DefaultMCPPort:     uint16(env.DefaultPort()),
		MCPAuthHeader:      env.MCPAuthHeaderCommand,
		InteractivePrompt:  genui.InteractivePrompt(),
		Clock:              clock,
		Home:               cfg.Home,
		Version:            cfg.Version,
		Tasks:              tasks,
		BumpDomain:         stateFeed.BumpDomain,
		MarkDirty:          stateFeed.MarkDirty,
		NotifySessionEvent: stateFeed.NotifySessionEvent,
		Runtime:            runtimePort,
		MCPURL: func() string {
			if ep := mcpEP.Load(); ep != nil {
				return ep.url
			}
			return ""
		},
		ActorKindOf: func(ctx context.Context) protocol.ActorKind {
			return ActorFrom(ctx).ActorKind()
		},
	})

	svcs.setting = settingSvc
	svcs.provider = providerSvc
	svcs.repo = repoSvc
	svcs.project = projectSvc
	svcs.user = userSvc
	svcs.connector = connectorSvc
	svcs.cron = cronSvc
	svcs.voice = voiceSvc
	svcs.media = mediaSvc
	svcs.agent = agentSvc
	svcs.computer = computerTracker

	projector := newProjector(store, svcs)
	stateFeed.BindFlusher(projector.Flush)
	orch.Start(cfg.TickCrons)
	if overrides.VoicePort == nil && !cfg.FakeMode {
		if _, hostErr := media.InstalledAudioHost(); hostErr != nil {
			media.InstallAudioHost(media.NewEngineAudioHost(nil))
		}
		prodVoicePort := newMossLivePort(mossLivePortDeps{
			Tasks:           tasks,
			WorkRoot:        cfg.WorkRoot,
			Setting:         settingSvc,
			Provider:        providerSvc,
			Voice:           voiceSvc,
			Issue:           issueSvc,
			Agent:           agentSvc,
			Runtime:         runtimePort,
			Browser:         browserEng,
			Computer:        computerEng,
			ComputerTracker: computerTracker,
			ExecuteFastTool: orch.ExecuteTool,
		})
		voiceSvc.SetPort(prodVoicePort)
		pol := computerEng.Policy()
		prevYield := pol.OnPhysicalYield
		pol.OnPhysicalYield = func(reason string) {
			if prevYield != nil {
				prevYield(reason)
			}
			prodVoicePort.OnPhysicalYield(reason)
		}
		computerEng.SetPolicy(pol)
	}
	projector.Flush(ctx, protocol.SliceMaskAll)

	bootMS := time.Since(bootStarted).Milliseconds()
	debugSvc := NewDebugService(store, cfg.DebugEnabled, cfg.Channel, dbPath, bootMS, buildDebugSources(ctx, sqlSvc, svcs.agent))

	remoteStore := NewSQLRemoteStore(sqlSvc.Remote, sqlSvc.KV)
	remoteMgr := gateway.NewRemoteManager(clock, remoteStore, nil, gateway.GatewayPorts{}, cfg.Version)

	meta := &gateway.GatewayMeta{
		FaultGate: debugSvc,
		Observer:  debugSvc,
	}

	router := newRouter(routerDeps{
		serverServices: svcs,
		store:          store,
		meta:           meta,
		debug:          debugSvc,
		remote:         remoteMgr,
		projector:      projector,
		orch:           orch,
	})

	mcpSvc := NewMcpService(McpDeps{
		Version:     cfg.Version,
		Router:      router,
		Issues:      svcs.issue,
		Channels:    svcs.channel,
		Crons:       svcs.cron,
		Notes:       svcs.note,
		Agents:      svcs.agent,
		Setting:     svcs.setting,
		Plugins:     pluginMgr,
		Browser:     browserEng,
		Computer:    computerEng,
		Tokens:      mcpTokens,
		ArtifactDir: artifactDir,
	})
	gatewayExt.Gateway().SetContextBinder(func(ctx context.Context, sessionKey string) (context.Context, string) {
		sqlSessID := rtBridge.ResolveSQLiteSessionID(sessionKey)
		bound := mcpSvc.BindBotSessionContext(ctx, sqlSessID, "vivian")
		if sqlSessID != "" {
			return bound, sqlSessID
		}
		return bound, sessionKey
	})
	gatewayExt.Gateway().AddSource(mcpSvc.NativeGatewaySource())
	gatewayExt.Gateway().AddSource(mcpSvc.CrewGatewaySource())

	ports := gateway.GatewayPorts{
		MCP:                  mcpSvc,
		AuthenticateMCPToken: mcpSvc.AuthenticateMCPToken,
		RemoteAuth:           remoteMgr,
		UserAuth:   userAuthAdapter{svc: svcs.user},
		Media:      mediaPortAdapter{media: svcs.media, note: svcs.note},
		Storage:    backend,
		MachineWS: rtBridge.MachineWSHandler(func(ctx context.Context, token string) (bool, bool) {
			ident, ok := remoteMgr.AuthenticateDevice(ctx, token)
			if !ok {
				return false, false
			}
			scope, valid := gateway.ParseRemoteScope(ident.Scope)
			return true, valid && scope == gateway.RemoteScopeMachine
		}),
		DictateWS: newVoiceDictationProxy(providerSvc, mediaHTTP).HTTPHandler(),
	}
	remoteMgr.SetServer(router, ports)

	return &App{
		router:        router,
		orch:          orch,
		inproc:        gateway.NewInProcBridge(router),
		homeLock:      homeLock,
		sql:           sqlSvc,
		store:         store,
		runtimeBridge: rtBridge,
		plugins:       pluginMgr,
		gatewayExt:    gatewayExt,
		browser:       browserEng,
		remote:        remoteMgr,
		tasks:         tasks,
		ports:         ports,
		mcpEP:         mcpEP,
	}, nil
}

func mintMCPServerSpec(mcpEP *atomic.Pointer[mcpEndpoint], mcpTokens *MCPTokenRegistry, tokenKey, runtimeID, botID string) *oarcore.McpServer {
	ep := mcpEP.Load()
	if ep == nil || ep.url == "" {
		return nil
	}
	tok := mcpTokens.MintBotSession(tokenKey, runtimeID, botID)
	if tok == "" {
		return nil
	}
	mcfg := oarmcp.NewStreamableHTTPConfig("vibevalley", ep.url, true).
		WithHeader("Authorization", "Bearer "+tok)
	srv := oarcore.McpServerFromConfig(&mcfg)
	return &srv
}
