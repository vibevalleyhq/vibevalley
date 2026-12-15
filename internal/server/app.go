package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	domainmedia "vibevalley.dev/vibevalley/internal/media"
	mediavoice "vibevalley.dev/vibevalley/internal/media/voice"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/runtimebridge"
	"vibevalley.dev/vibevalley/internal/server/servertest"
	"vibevalley.dev/vibevalley/internal/server/storage"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	svcchannel "vibevalley.dev/vibevalley/internal/server/svc/channel"
	svcconnector "vibevalley.dev/vibevalley/internal/server/svc/connector"
	svccron "vibevalley.dev/vibevalley/internal/server/svc/cron"
	svcgame "vibevalley.dev/vibevalley/internal/server/svc/game"
	svcissue "vibevalley.dev/vibevalley/internal/server/svc/issue"
	svcmedia "vibevalley.dev/vibevalley/internal/server/svc/media"
	svcnote "vibevalley.dev/vibevalley/internal/server/svc/note"
	svcproject "vibevalley.dev/vibevalley/internal/server/svc/project"
	svcrepo "vibevalley.dev/vibevalley/internal/server/svc/repo"
	svcsetting "vibevalley.dev/vibevalley/internal/server/svc/setting"
	svcuser "vibevalley.dev/vibevalley/internal/server/svc/user"
	svcvoice "vibevalley.dev/vibevalley/internal/server/svc/voice"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
	"vibevalley.dev/vibevalley/pkg/core"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
)

// TestOverrides allows tests and CLI flag overrides to inject storage, clock,
// offline voice port, or scripted runtime without mutating process globals.
type TestOverrides struct {
	Storage          *storage.Config
	Clock            core.Clock
	VoicePort        svcvoice.LiveVoicePort
	FakeRuntime      *servertest.FakeRuntime
	ConnectorOptions *svcconnector.ConnectorOptions
	Browser          *browser.Engine
	Computer         *computer.Engine
	MediaHTTP        domainmedia.Fetcher
	MediaDownload    domainmedia.Fetcher
	SkipHomeLock     bool
}

func offlineFakeMediaFetcher() domainmedia.Fetcher {
	return domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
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
	sql           *store.Service
	store         *serverEnv
	runtimeBridge *runtimebridge.Bridge
	plugins       *vivianplugin.Manager
	gatewayExt    *vivianplugin.GatewayExtension
	browser       *browser.Engine
	computer      *computer.Engine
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

// SQL returns the verified 37-table store.Service.
func (a *App) SQL() *store.Service { return a.sql }

// Ports returns the assembled non-RPC gateway ports (MCP, RemoteAuth, Media, Storage).
func (a *App) Ports() gateway.GatewayPorts { return a.ports }

// RuntimeBridge returns the integrated OAR / Vivian / Durable / MachineBus bridge.
func (a *App) RuntimeBridge() *runtimebridge.Bridge { return a.runtimeBridge }

// Plugins returns the Vivian JS/TS plugin manager bound to <home>/plugins and exposed via MCP.
func (a *App) Plugins() *vivianplugin.Manager { return a.plugins }

// Gateway returns the in-process 2-tool progressive GatewayExtension attached to Vivian.
func (a *App) Gateway() *vivianplugin.GatewayExtension { return a.gatewayExt }

// Browser returns the pure-Go CDP Browser Use engine attached to the gateway and plugin host.
func (a *App) Browser() *browser.Engine { return a.browser }

// Computer returns the pure-Go desktop Computer Use engine attached to the gateway and plugin host.
func (a *App) Computer() *computer.Engine { return a.computer }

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
	runtimebridge.EnsureUserToolPath()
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
	sqlSvc.SetOnDirty(stateFeed.MarkDirty)
	tasks := core.NewTaskGroup(context.Background())
	store := newServerEnv(sqlSvc, clock, cfg.Home, cfg.WorkRoot, cfg.Version, stateFeed, backend, tasks)

	ghTok := ""
	if cfg.GitHubToken != nil {
		ghTok = cfg.GitHubToken.Expose()
	}
	settingSvc := svcsetting.Open(ctx, svcsetting.Deps{
		Home:               cfg.Home,
		WorkRoot:           cfg.WorkRoot,
		Version:            cfg.Version,
		Clock:              clock,
		EnvDeepSeekKey:     cfg.DeepSeekAPIKey.Expose(),
		EnvDeepSeekBaseURL: cfg.DeepSeekBaseURL,
		EnvMossKey:         cfg.MossAPIKey.Expose(),
		EnvGitHubToken:     ghTok,
		StorageBackendID:   string(backend.Kind()),
	})
	providerSvc := svcsetting.NewProvider(settingSvc)
	repoSvc := svcrepo.Open(ctx, svcrepo.Deps{
		KV:          sqlSvc.KV,
		Clock:       clock,
		WorkRoot:    cfg.WorkRoot,
		GitHubToken: settingSvc.EffectiveGitHubToken,
	})
	projectSvc := svcproject.Open(ctx, svcproject.Deps{
		KV:         sqlSvc.KV,
		Clock:      clock,
		ListRepos:  repoSvc.List,
		SyncSlices: store.SyncSlices,
	})
	userSvc, err := svcuser.Open(ctx, svcuser.Deps{
		Repo:       sqlSvc.User,
		Clock:      clock,
		Version:    cfg.Version,
		Channel:    cfg.Channel,
		TeamMode:   cfg.TeamMode,
		SyncSlices: store.SyncSlices,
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
	gameSvc := svcgame.Open(ctx, svcgame.Deps{
		KV:         sqlSvc.KV,
		Clock:      clock,
		SyncSlices: store.SyncSlices,
	})
	issueSvc := svcissue.Open(ctx, svcissue.Deps{
		IssueRepo:         sqlSvc.Issue,
		LinkRepo:          sqlSvc.Link,
		SessionRepo:       sqlSvc.Session,
		Pool:              sqlSvc.Pool(),
		SessionsForIssues: sqlSvc.SessionsForIssues,
		Clock:             clock,
		WorkRoot:          cfg.WorkRoot,
		ListRepos:         repoSvc.List,
		OnDone: func(c context.Context, _ string) {
			gameSvc.AwardCoins(c, 25, 30, "issues_done")
		},
		NextSeq:    store.NextSeq,
		SyncSlices: store.SyncSlices,
	})
	channelSvc := svcchannel.Open(ctx, svcchannel.Deps{
		ChannelRepo:   sqlSvc.Channel,
		UserRepo:      sqlSvc.User,
		StorageRepo:   sqlSvc.Storage,
		Storage:       backend,
		BeginTx:       sqlSvc.BeginTx,
		Clock:         clock,
		ResolveHandle: userSvc.ResolveHandle,
		SyncSlices:    store.SyncSlices,
	})
	connOpts := svcconnector.DefaultConnectorOptions()
	if cfg.WeixinBaseURL != "" {
		connOpts.WeixinBaseURL = cfg.WeixinBaseURL
	}
	if overrides.ConnectorOptions != nil {
		connOpts = *overrides.ConnectorOptions
		if connOpts.WeixinBaseURL == "" && cfg.WeixinBaseURL != "" {
			connOpts.WeixinBaseURL = cfg.WeixinBaseURL
		}
	}
	connectorSvc := svcconnector.New(svcconnector.Deps{
		Repo:           sqlSvc.Connector,
		Clock:          clock,
		Tasks:          tasks,
		Options:        connOpts,
		OutboxSettings: settingSvc.ConnectorOutboxSettings,
		SyncSlices:     store.SyncSlices,
	})
	cronSvc := svccron.New(svccron.Deps{
		Repo:       sqlSvc.Cron,
		Clock:      clock,
		SyncSlices: store.SyncSlices,
	})

	voicePort := overrides.VoicePort
	if voicePort == nil && cfg.FakeMode {
		voicePort = servertest.NewFakeVoicePort()
	}
	var mossAccountFn func() (string, string, string, bool)
	if !cfg.FakeMode {
		mossAccountFn = providerSvc.EffectiveMossLiveAccount
	}
	voiceSvc := svcvoice.New(svcvoice.Deps{
		Readiness:   func() map[protocol.Feature]protocol.Readiness { return settingSvc.Get().Readiness },
		MossAccount: mossAccountFn,
		Clock:       clock,
		Port:        voicePort,
		NextSeq:     store.NextSeq,
		SyncSlices:  store.SyncSlices,
	})

	noteSvc := svcnote.Open(ctx, svcnote.Deps{
		SQL:     sqlSvc,
		Storage: backend,
		Clock:   clock,
		Home:    cfg.Home,
		Tasks:   tasks,
		Feed:    stateFeed,
		IssueBodyNoteID: func(c context.Context, issueRef string) (string, string, bool) {
			iss, apiErr := issueSvc.Get(c, issueRef)
			if apiErr != nil {
				return "", "", false
			}
			return iss.Id, iss.BodyNoteId, true
		},
		CreateWrapUpIssue: func(c context.Context, title string, repo *string) (string, int64, bool) {
			applied, apiErr := issueSvc.Create(c, protocol.IssueRequest{Title: title, Repo: repo})
			if apiErr != nil {
				return "", 0, false
			}
			return applied.Issue.Id, applied.Issue.Number, true
		},
		SetIssueBodyNote: func(c context.Context, issueID, noteID string) {
			_, _ = issueSvc.SetBodyNote(c, issueID, noteID)
		},
	})
	issueSvc.SetSyncBodyNote(noteSvc.SyncIssueBodyNote)
	mediaHTTP := overrides.MediaHTTP
	if mediaHTTP == nil && cfg.FakeMode {
		mediaHTTP = offlineFakeMediaFetcher()
	}
	mediaDownload := overrides.MediaDownload
	if mediaDownload == nil && cfg.FakeMode {
		mediaDownload = offlineFakeMediaFetcher()
	}
	mediaSvc, err := svcmedia.Open(ctx, svcmedia.Deps{
		MediaRepo:         sqlSvc.Media,
		StorageRepo:       sqlSvc.Storage,
		Storage:           backend,
		Clock:             clock,
		Home:              cfg.Home,
		SyncSlices:        store.SyncSlices,
		SceneAccount:      providerSvc.SceneAccount,
		ConnectionAccount: providerSvc.ConnectionAccount,
		ResolveChannelAgent: func(c context.Context, channelID string) string {
			row, rerr := channelSvc.GetChannelRow(c, channelID)
			if rerr == nil && row != nil && row.Orchestrator != nil {
				if ag := strings.TrimSpace(*row.Orchestrator); ag != "" {
					return ag
				}
			}
			return protocol.DefaultOrchestrator
		},
		HTTPFetcher:     mediaHTTP,
		DownloadFetcher: mediaDownload,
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
					return mediavoice.WaitForSpeechHoldClear(gateCtx)
				},
			},
		})
	}

	computerTracker := newComputerTakeoverTracker(computerEng, clock, store.SyncSlices)
	tasks.Go("computer-activity-expiry", computerTracker.runExpiry)

	pluginDirs := []string{filepath.Join(cfg.Home, "plugins")}
	if wr := filepath.Clean(cfg.WorkRoot); wr != "" && wr != "." {
		wsPlugins := filepath.Join(wr, ".vibevalley", "plugins")
		if wsPlugins != pluginDirs[0] {
			pluginDirs = append(pluginDirs, wsPlugins)
		}
	}
	pluginMgr := vivianplugin.NewManager(nil, pluginDirs, vivianplugin.HostConfig{
		WorkspaceRoot:       cfg.WorkRoot,
		AllowedCapabilities: vivianplugin.AllCapabilities,
		KV:                  newSQLPluginKVStore(sqlSvc.KV, clock),
		Browser:             browserEng,
		Computer:            computerEng,
	})
	pluginMgr.Reload(ctx)
	gatewayExt := vivianplugin.NewGatewayExtension(
		pluginMgr,
		vivianplugin.NewBrowserGatewaySource(browserEng, artifactDir),
		vivianplugin.NewComputerGatewaySource(computerEng, artifactDir),
	)

	rtBridge, err := runtimebridge.OpenBridge(ctx, runtimebridge.Options{
		Home:             cfg.Home,
		Store:            sqlSvc,
		Clock:            clock,
		Tasks:            tasks,
		ServerVersion:    cfg.Version,
		FakeMode:         cfg.FakeMode,
		KeySource:        settingSvc.EffectiveDeepSeekKey,
		ChatRouting:      providerSvc.EffectiveChatRouting(),
		SearchResolver:   providerSvc.EffectiveWebSearch,
		AttachmentReader: mediaSvc.AttachmentReadBytes,
		Gateway:          gatewayExt,
		MCPServerProvider: func(sessionID, _ string) *oarcore.McpServer {
			ep := mcpEP.Load()
			if ep == nil || ep.url == "" {
				return nil
			}
			mcfg := oarmcp.NewStreamableHTTPConfig("vibevalley", ep.url, true).
				WithHeader("X-VibeValley-Caller", "session")
			if sessionID != "" {
				mcfg = mcfg.WithHeader("X-VibeValley-Session-Id", sessionID)
			}
			if ep.token != "" {
				mcfg = mcfg.WithHeader("Authorization", "Bearer "+ep.token)
			}
			srv := oarcore.McpServerFromConfig(&mcfg)
			return &srv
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

	fakeRT := overrides.FakeRuntime
	if fakeRT == nil && cfg.FakeMode {
		fakeRT = servertest.NewFakeRuntime()
	}
	agentSvc := svcagent.Open(ctx, svcagent.Deps{
		SessionRepo:    sqlSvc.Session,
		MemoryRepo:     sqlSvc.Memory,
		KVRepo:         sqlSvc.KV,
		StorageRepo:    sqlSvc.Storage,
		Storage:        backend,
		Clock:          clock,
		Home:           cfg.Home,
		Version:        cfg.Version,
		Tasks:          tasks,
		Feed:           stateFeed,
		FakeRuntime:    fakeRT,
		LiveRuntime:    rtBridge,
		RemoteMachines: remoteMachinesProvider(rtBridge),
		MCPURL: func() string {
			if ep := mcpEP.Load(); ep != nil {
				return ep.url
			}
			return ""
		},
		SyncSlices: store.SyncSlices,
	})

	svcs := &serverServices{
		setting:   settingSvc,
		provider:  providerSvc,
		repo:      repoSvc,
		project:   projectSvc,
		user:      userSvc,
		game:      gameSvc,
		issue:     issueSvc,
		channel:   channelSvc,
		connector: connectorSvc,
		cron:      cronSvc,
		voice:     voiceSvc,
		note:      noteSvc,
		media:     mediaSvc,
		agent:     agentSvc,
		computer:  computerTracker,
	}

	mcpSvc := NewMcpService(McpDeps{
		Version:     cfg.Version,
		Issues:      svcs.issue,
		Channels:    svcs.channel,
		Crons:       svcs.cron,
		Notes:       svcs.note,
		Agents:      svcs.agent,
		Setting:     svcs.setting,
		Plugins:     pluginMgr,
		Browser:     browserEng,
		Computer:    computerEng,
		ArtifactDir: artifactDir,
	})
	gatewayExt.Gateway().AddSource(mcpSvc.NativeGatewaySource())

	projector := newProjector(store, svcs)
	stateFeed.BindFlusher(projector.Flush)
	orch := StartOrchestration(store, svcs, projector, cfg.TickCrons)
	if overrides.VoicePort == nil && !cfg.FakeMode {
		if _, hostErr := mediavoice.InstalledAudioHost(); hostErr != nil {
			mediavoice.InstallAudioHost(mediavoice.NewEngineAudioHost(nil))
		}
		prodVoicePort := newMossLivePort(mossLivePortDeps{
			Tasks:           tasks,
			WorkRoot:        cfg.WorkRoot,
			Setting:         settingSvc,
			Provider:        providerSvc,
			Voice:           voiceSvc,
			Issue:           issueSvc,
			Agent:           agentSvc,
			RuntimeBridge:   rtBridge,
			FakeRuntime:     fakeRT,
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

	ports := gateway.GatewayPorts{
		MCP:        mcpSvc,
		RemoteAuth: remoteMgr,
		UserAuth:   userAuthAdapter{svc: svcs.user},
		Media:      mediaPortAdapter{media: svcs.media, note: svcs.note},
		Storage:    backend,
		MachineWS:  rtBridge.MachineWSHandler(remoteMgr),
	}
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
		computer:      computerEng,
		remote:        remoteMgr,
		tasks:         tasks,
		ports:         ports,
		mcpEP:         mcpEP,
	}, nil
}
