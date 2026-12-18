package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	domainmedia "vibevalley.dev/vibevalley/internal/media"
	mediavoice "vibevalley.dev/vibevalley/internal/media/voice"
	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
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
	kitcore "vibevalley.dev/vibevalley/pkg/core"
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
	LiveRuntime      svcagent.LiveRuntimePort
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
	svcs := &serverServices{}
	coord := newDomainCoordinator(svcs)
	issueSvc := svcissue.Open(ctx, svcissue.Deps{
		IssueRepo:         sqlSvc.Issue,
		LinkRepo:          sqlSvc.Link,
		SessionRepo:       sqlSvc.Session,
		Pool:              sqlSvc.Pool(),
		SessionsForIssues: sqlSvc.SessionsForIssues,
		Clock:             clock,
		WorkRoot:          cfg.WorkRoot,
		ListRepos:         repoSvc.List,
		OnDone:            coord.OnIssueDone,
		SyncBodyNote:      coord.SyncIssueBodyNote,
		NextSeq:           store.NextSeq,
		SyncSlices:        store.SyncSlices,
	})
	svcs.issue = issueSvc
	channelSvc := svcchannel.Open(ctx, svcchannel.Deps{
		ChannelRepo:   sqlSvc.Channel,
		UserRepo:      sqlSvc.User,
		StorageRepo:   sqlSvc.Storage,
		KV:            sqlSvc.KV,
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
		SQL:               sqlSvc,
		Storage:           backend,
		Clock:             clock,
		Home:              cfg.Home,
		Tasks:             tasks,
		Feed:              stateFeed,
		IssueBodyNoteID:   coord.IssueBodyNoteID,
		CreateWrapUpIssue: coord.CreateWrapUpIssue,
		SetIssueBodyNote:  coord.SetIssueBodyNote,
	})
	svcs.note = noteSvc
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
	mediaSvc, err := svcmedia.Open(ctx, svcmedia.Deps{
		MediaRepo:           sqlSvc.Media,
		StorageRepo:         sqlSvc.Storage,
		Storage:             backend,
		Clock:               clock,
		Home:                cfg.Home,
		SyncSlices:          store.SyncSlices,
		SceneAccount:        providerSvc.SceneAccount,
		ConnectionAccount:   providerSvc.ConnectionAccount,
		ResolveChannelAgent: coord.ResolveChannelAgent,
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
	var liveRT svcagent.LiveRuntimePort = rtBridge
	if overrides.LiveRuntime != nil {
		liveRT = overrides.LiveRuntime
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
		LiveRuntime:    liveRT,
		RemoteMachines: remoteMachinesProvider(rtBridge),
		MCPURL: func() string {
			if ep := mcpEP.Load(); ep != nil {
				return ep.url
			}
			return ""
		},
		SyncSlices: store.SyncSlices,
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
	gatewayExt.Gateway().AddSource(mcpSvc.CrewGatewaySource())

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
		coord:          coord,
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

// Config holds server startup configuration read from environment, CLI flags, or test harnesses.
type Config struct {
	Home                string
	WorkRoot            string
	Version             string
	Channel             string
	DeepSeekAPIKey      protocol.Secret
	DeepSeekBaseURL     string
	MossAPIKey          protocol.Secret
	GitHubToken         *protocol.Secret
	Starters            []string
	ProbeRuntimes       bool
	PollPullsSeconds    uint64
	TickCrons           bool
	LinkPreviews        bool
	GitEmails           []string
	OrchestratorListens bool
	DebugEnabled        bool
	FakeMode            bool
	DatabaseURL         string
	WeixinBaseURL       string
	TeamMode            bool
}

// ConfigUnder returns a default server Config rooted under a single directory.
func ConfigUnder(dir string) Config {
	return Config{
		Home:                dir,
		WorkRoot:            dir,
		Version:             "0.1.0-go",
		Channel:             string(env.ReleaseChannelDev),
		ProbeRuntimes:       true,
		TickCrons:           true,
		LinkPreviews:        true,
		OrchestratorListens: true,
	}
}

// ConfigForTest returns a test-oriented Config under dir with background pollers disabled.
func ConfigForTest(dir string) Config {
	cfg := ConfigUnder(dir)
	cfg.ProbeRuntimes = false
	cfg.TickCrons = false
	cfg.LinkPreviews = false
	cfg.OrchestratorListens = false
	return cfg
}

// ConfigFromEnv decodes process environment variables into a server Config.
func ConfigFromEnv(home, version string) (Config, error) {
	if home == "" {
		home = env.Home()
	}
	if version == "" {
		version = "0.1.0-go"
	}
	parsed, err := env.FromProcess()
	if err != nil {
		return Config{}, err
	}
	userHome, _ := os.UserHomeDir()
	envWorkRoot, _ := env.VarTrimmed("VIBEVALLEY_WORK_ROOT")
	cfg := ConfigUnder(home)
	cfg.WorkRoot = env.WorkRootFrom(envWorkRoot, userHome)
	cfg.Version = version
	cfg.DeepSeekAPIKey = parsed.DeepSeekAPIKey
	if parsed.DeepSeekBaseURL != nil {
		cfg.DeepSeekBaseURL = strings.TrimSpace(*parsed.DeepSeekBaseURL)
	}
	if mossKey, ok := env.VarTrimmed("MOSS_API_KEY"); ok {
		cfg.MossAPIKey = protocol.NewSecret(mossKey)
	}
	cfg.GitHubToken = parsed.GitHubToken
	cfg.Starters = parsed.AgentStarters
	cfg.GitEmails = parsed.GitEmails
	cfg.PollPullsSeconds = parsed.GitHubPRPollSeconds
	cfg.DebugEnabled = parsed.Debug
	cfg.FakeMode = env.VarFlag("VIBEVALLEY_FAKE_SERVER")
	if parsed.DatabaseURL != nil {
		cfg.DatabaseURL = *parsed.DatabaseURL
	}
	cfg.TeamMode = env.VarFlag("VIBEVALLEY_TEAM")
	if ch, ok := env.VarTrimmed("VIBEVALLEY_CHANNEL"); ok {
		cfg.Channel = ch
	}
	if wxURL, ok := env.VarTrimmed("VIBEVALLEY_WEIXIN_BASE_URL"); ok {
		cfg.WeixinBaseURL = wxURL
	}
	return cfg, nil
}

func openSQLService(ctx context.Context, cfg Config) (*store.Service, string, error) {
	rawURL := strings.TrimSpace(cfg.DatabaseURL)
	if rawURL != "" {
		svc, err := store.OpenServiceURL(ctx, rawURL)
		return svc, rawURL, err
	}
	dbPath := filepath.Join(cfg.Home, "server.db")
	svc, err := store.OpenService(ctx, cfg.Home)
	return svc, dbPath, err
}

// StartErrorKind classifies fatal server startup failures.
type StartErrorKind string

const (
	StartErrorKindAlreadyRunning StartErrorKind = "already_running"
	StartErrorKindDatabaseSchema StartErrorKind = "database_schema"
	StartErrorKindDatabase       StartErrorKind = "database"
	StartErrorKindStorage        StartErrorKind = "storage"
	StartErrorKindBoot           StartErrorKind = "boot"
)

// StartError is returned by CreateApp / CreateAppWithOverrides on boot failure.
type StartError struct {
	Kind    StartErrorKind
	Message string
	Detail  string
	DBPath  string
	Cause   error
}

func (e *StartError) Error() string {
	return fmt.Sprintf("the server did not start (%s): %s", e.Kind, e.Message)
}

func (e *StartError) Unwrap() error { return e.Cause }

func startErrFromLock(err error) *StartError {
	var le *env.HomeLockError
	if errors.As(err, &le) && le.AlreadyLocked {
		msg := "already running"
		if le.Pid != nil {
			msg = fmt.Sprintf("already running (pid %d)", *le.Pid)
		}
		return &StartError{
			Kind:    StartErrorKindAlreadyRunning,
			Message: msg,
			Detail:  fmt.Sprintf("exclusive lock held on %s", le.Path),
			Cause:   err,
		}
	}
	return &StartError{
		Kind:    StartErrorKindBoot,
		Message: err.Error(),
		Cause:   err,
	}
}

func startErrFromDB(err error, dbPath string) *StartError {
	if report := store.SchemaMismatch(err); report != nil {
		return &StartError{
			Kind:    StartErrorKindDatabaseSchema,
			Message: report.Error(),
			Detail:  report.Error(),
			DBPath:  dbPath,
			Cause:   err,
		}
	}
	return &StartError{
		Kind:    StartErrorKindDatabase,
		Message: err.Error(),
		DBPath:  dbPath,
		Cause:   err,
	}
}

func ensureHomeDirs(home string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	for _, sub := range env.AllHomeSubdirs {
		if err := os.MkdirAll(sub.PathUnder(home), 0o755); err != nil {
			return fmt.Errorf("create %s: %w", filepath.Clean(sub.RelPath()), err)
		}
	}
	return nil
}

// serverServices is the single immutable L4 assembly of all 13 isolated L3 services.
// It is shared across L4 fan-in components (App, Projector, Orchestration, Router) and
// is NEVER passed down into L3 services or smuggled through context.Context.
type serverServices struct {
	setting   *svcsetting.Service
	provider  *svcsetting.ProviderService
	repo      *svcrepo.Service
	project   *svcproject.Service
	user      *svcuser.Service
	game      *svcgame.Service
	issue     *svcissue.Service
	channel   *svcchannel.Service
	connector *svcconnector.Service
	cron      *svccron.Service
	voice     *svcvoice.Service
	note      *svcnote.Service
	media     *svcmedia.Service
	agent     *svcagent.Service
	computer  *computerTakeoverTracker
}

func remoteMachinesProvider(rtBridge *runtimebridge.Bridge) func() []protocol.Machine {
	return func() []protocol.Machine {
		infos := rtBridge.MachineList()
		out := make([]protocol.Machine, 0, len(infos))
		for _, info := range infos {
			if info.Here || info.Id == protocol.LocalMachineId {
				continue
			}
			plat := info.Platform
			st := info.Status
			rts := make([]string, 0, len(info.Runtimes))
			for _, rt := range info.Runtimes {
				if rt.Available {
					rts = append(rts, rt.Id)
				}
			}
			out = append(out, protocol.Machine{
				Id:       info.Id,
				Name:     info.Name,
				Here:     false,
				Online:   info.Status == protocol.MachineStatusOnline,
				JoinedAt: info.JoinedAt,
				Platform: &plat,
				Status:   &st,
				Runtimes: rts,
			})
		}
		return out
	}
}

func buildDebugSources(ctx context.Context, sqlSvc *store.Service, agentSvc *svcagent.Service) DebugSources {
	return DebugSources{
		Counts: func(c context.Context) debugproto.DebugStateCounts {
			cnt := func(tbl string) uint32 {
				n, _ := sqlSvc.Database.TableCount(c, tbl)
				return n
			}
			return debugproto.DebugStateCounts{
				Issues:    cnt("issue"),
				Sessions:  cnt("session"),
				Channels:  cnt("channel"),
				Agents:    cnt("agent"),
				Repos:     cnt("repo"),
				Notes:     cnt("note"),
				MediaJobs: cnt("media_job"),
			}
		},
		Runtimes: func() []debugproto.DebugRuntimeSummary {
			rts := agentSvc.RuntimeList(ctx)
			out := make([]debugproto.DebugRuntimeSummary, 0, len(rts))
			for _, rt := range rts {
				installed := rt.Installation.Status == protocol.InstallationStatusAvailable
				var ver *string
				if rt.Installation.Available != nil {
					ver = rt.Installation.Available.Version
				}
				out = append(out, debugproto.DebugRuntimeSummary{
					Id:        rt.Id,
					Name:      rt.Id,
					Installed: installed,
					Ready:     installed,
					Version:   ver,
				})
			}
			return out
		},
		Sessions: func() []debugproto.DebugGraphSession {
			ss := agentSvc.SessionList(ctx, protocol.SessionListInput{})
			out := make([]debugproto.DebugGraphSession, 0, len(ss))
			for _, s := range ss {
				out = append(out, debugproto.DebugGraphSession{
					SessionId: s.Id,
					Title:     s.Name,
					Runtime:   s.Runtime,
					Status:    string(s.Phase.Tag),
					Cwd:       s.Cwd,
					Kind:      debugproto.DebugTrajectoryKindIssueSession,
				})
			}
			return out
		},
	}
}

// serverEnv holds the shared L4 server composition-root infrastructure (SQLite/PG, Clock,
// StateFeed, CAS backend, TaskGroup, and monotonic sequence counter).
// L3 services under internal/server/svc/* NEVER receive serverEnv; they receive only their
// narrow explicit Deps fields.
type serverEnv struct {
	SQL      *store.Service
	Clock    core.Clock
	Home     string
	WorkRoot string
	Version  string
	Feed     *feed.StateFeed
	Storage  storage.Backend
	Tasks    *core.TaskGroup

	fallbackSeq atomic.Int64
}

func newServerEnv(sqlSvc *store.Service, clock core.Clock, home, workRoot, version string, stateFeed *feed.StateFeed, backend storage.Backend, tasks *core.TaskGroup) *serverEnv {
	if clock == nil {
		clock = core.SystemClock{}
	}
	if stateFeed == nil {
		stateFeed = feed.NewStateFeed()
	}
	if backend == nil {
		backend = storage.NewMemoryBackend(clock)
	}
	if tasks == nil {
		tasks = core.NewTaskGroup(context.Background())
	}
	env := &serverEnv{
		SQL:      sqlSvc,
		Clock:    clock,
		Home:     home,
		WorkRoot: workRoot,
		Version:  version,
		Feed:     stateFeed,
		Storage:  backend,
		Tasks:    tasks,
	}
	if sqlSvc != nil && sqlSvc.Database != nil {
		if maxSeq := sqlSvc.Database.MaxSeqValue(context.Background()); maxSeq > 0 {
			env.fallbackSeq.Store(maxSeq)
		}
	}
	return env
}

func (e *serverEnv) NowMS() int64 {
	return e.Clock.Now().UnixMilli()
}

func (e *serverEnv) NextSeq(ctx context.Context) int64 {
	if e.SQL != nil && e.SQL.Database != nil {
		if seq, err := e.SQL.Database.NextSeq(ctx, "server", 1); err == nil {
			for {
				cur := e.fallbackSeq.Load()
				if seq <= cur {
					break
				}
				if e.fallbackSeq.CompareAndSwap(cur, seq) {
					break
				}
			}
			return seq
		}
	}
	return e.fallbackSeq.Add(1)
}

func (e *serverEnv) NextSliceSeq() int64 {
	return e.fallbackSeq.Add(1)
}

func (e *serverEnv) CurrentSeq() int64 {
	return e.fallbackSeq.Load()
}

func (e *serverEnv) SyncSlices(ctx context.Context, mask protocol.SliceMask) {
	if e == nil || e.Feed == nil || mask.IsEmpty() {
		return
	}
	e.Feed.FlushSync(ctx, mask)
}

func newServerID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	if prefix == "" {
		return hex.EncodeToString(buf[:])
	}
	return prefix + "_" + hex.EncodeToString(buf[:])
}

// mediaPortAdapter is the L4 HTTP adapter implementing gateway.MediaPort by combining
// svc/media (attachments & media inputs) and svc/note (note covers & HTML export)
// without coupling svc/media to note callbacks.
type mediaPortAdapter struct {
	media *svcmedia.Service
	note  *svcnote.Service
}

var _ gateway.MediaPort = mediaPortAdapter{}

func (a mediaPortAdapter) OpenAttachment(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	return a.media.OpenAttachment(ctx, id)
}

func (a mediaPortAdapter) OpenMediaInput(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	return a.media.OpenMediaInput(ctx, id)
}

func (a mediaPortAdapter) UploadMediaInput(ctx context.Context, id, contentType string, body io.Reader) (json.RawMessage, *protocol.ApiError) {
	return a.media.UploadMediaInput(ctx, id, contentType, body)
}

func (a mediaPortAdapter) OpenNoteCover(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	if a.note == nil {
		return nil, protocol.NewApiError(protocol.BizCodeNoteNotFound, "note service unavailable")
	}
	return a.note.OpenCover(ctx, id)
}

func (a mediaPortAdapter) ExportNoteHTML(ctx context.Context, id string) (string, *protocol.ApiError) {
	if a.note == nil {
		return "", protocol.NewApiError(protocol.BizCodeNoteNotFound, "note service unavailable")
	}
	return a.note.ExportHTMLContent(ctx, id)
}

const pluginKVNamespacePrefix = "vivian.plugin."

type sqlPluginKVStore struct {
	kv    *store.KVService
	clock kitcore.Clock
}

func newSQLPluginKVStore(kv *store.KVService, clock kitcore.Clock) vivianplugin.KVStore {
	if kv == nil {
		return vivianplugin.NewMemoryKVStore()
	}
	if clock == nil {
		clock = kitcore.SystemClock{}
	}
	return &sqlPluginKVStore{kv: kv, clock: clock}
}

func (s *sqlPluginKVStore) namespace(plugin string) string {
	return pluginKVNamespacePrefix + plugin
}

func (s *sqlPluginKVStore) Get(plugin, key string) (string, bool) {
	val, ok, err := s.kv.Get(context.Background(), s.namespace(plugin), key)
	if err != nil || !ok {
		return "", false
	}
	return val, true
}

func (s *sqlPluginKVStore) Set(plugin, key, value string) error {
	return s.kv.Put(context.Background(), s.namespace(plugin), key, value, s.clock.Now().UnixMilli())
}

func (s *sqlPluginKVStore) Delete(plugin, key string) error {
	return s.kv.Delete(context.Background(), s.namespace(plugin), key)
}

func (s *sqlPluginKVStore) Keys(plugin string) []string {
	entries, err := s.kv.ListNamespace(context.Background(), s.namespace(plugin))
	if err != nil || len(entries) == 0 {
		return []string{}
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SQLRemoteStore adapts store.RemoteService (real `remote_device` table)
// and store.KVService (`domain_kv` namespace "remote", key "config") to gateway.RemoteStore.
type SQLRemoteStore struct {
	mu  sync.Mutex
	sql *store.RemoteService
	kv  *store.KVService
	cfg gateway.RemoteConfig
}

// NewSQLRemoteStore creates a gateway.RemoteStore backed by store.RemoteService and store.KVService.
func NewSQLRemoteStore(sqlRemote *store.RemoteService, kv *store.KVService) *SQLRemoteStore {
	s := &SQLRemoteStore{
		sql: sqlRemote,
		kv:  kv,
	}
	if kv != nil {
		if raw, ok, err := kv.Get(context.Background(), "remote", "config"); err == nil && ok {
			_ = json.Unmarshal([]byte(raw), &s.cfg)
		}
	}
	return s
}

func (s *SQLRemoteStore) GetConfig(_ context.Context) (gateway.RemoteConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.cfg
	if len(s.cfg.SigningKey) > 0 {
		cp.SigningKey = append([]byte(nil), s.cfg.SigningKey...)
	}
	return cp, nil
}

func (s *SQLRemoteStore) SaveConfig(ctx context.Context, cfg gateway.RemoteConfig) error {
	s.mu.Lock()
	s.cfg = cfg
	kv := s.kv
	s.mu.Unlock()
	if kv == nil {
		return nil
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return kv.Put(ctx, "remote", "config", string(raw), time.Now().UnixMilli())
}

func summaryToRecord(d protocol.RemoteDeviceSummary) gateway.RemoteDeviceRecord {
	var lastUsed, expires, revoked int64
	if d.LastSeenAt != nil {
		lastUsed = *d.LastSeenAt
	}
	if d.ExpiresAt != nil {
		expires = *d.ExpiresAt
	}
	if d.RevokedAt != nil {
		revoked = *d.RevokedAt
	}
	return gateway.RemoteDeviceRecord{
		ID:           d.Id,
		Name:         d.Name,
		Platform:     d.Platform,
		Scope:        d.Scope,
		CreatedAtMS:  d.CreatedAt,
		LastUsedAtMS: lastUsed,
		ExpiresAtMS:  expires,
		RevokedAtMS:  revoked,
	}
}

func recordToSummary(r gateway.RemoteDeviceRecord) protocol.RemoteDeviceSummary {
	var lastSeen, expires, revoked *int64
	if r.LastUsedAtMS > 0 {
		v := r.LastUsedAtMS
		lastSeen = &v
	}
	if r.ExpiresAtMS > 0 {
		v := r.ExpiresAtMS
		expires = &v
	}
	if r.RevokedAtMS > 0 {
		v := r.RevokedAtMS
		revoked = &v
	}
	return protocol.RemoteDeviceSummary{
		Id:         r.ID,
		Name:       r.Name,
		Platform:   r.Platform,
		Scope:      r.Scope,
		CreatedAt:  r.CreatedAtMS,
		LastSeenAt: lastSeen,
		ExpiresAt:  expires,
		RevokedAt:  revoked,
	}
}

func (s *SQLRemoteStore) ListDevices(ctx context.Context) ([]gateway.RemoteDeviceRecord, error) {
	items, err := s.sql.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]gateway.RemoteDeviceRecord, 0, len(items))
	for _, it := range items {
		out = append(out, summaryToRecord(it))
	}
	return out, nil
}

func (s *SQLRemoteStore) UpsertDevice(ctx context.Context, rec gateway.RemoteDeviceRecord) error {
	existing, err := s.sql.FindDeviceByID(ctx, rec.ID)
	if err == nil && existing != nil {
		_, err = s.sql.RotateDeviceToken(ctx, rec.ID, rec.TokenHash, rec.ExpiresAtMS, rec.LastUsedAtMS)
		return err
	}
	return s.sql.InsertDevice(ctx, recordToSummary(rec), rec.TokenHash)
}

func (s *SQLRemoteStore) FindByTokenHash(ctx context.Context, tokenHash string) (gateway.RemoteDeviceRecord, bool, error) {
	d, err := s.sql.FindDeviceByTokenHash(ctx, tokenHash)
	if err != nil {
		return gateway.RemoteDeviceRecord{}, false, err
	}
	if d == nil {
		return gateway.RemoteDeviceRecord{}, false, nil
	}
	rec := summaryToRecord(*d)
	rec.TokenHash = tokenHash
	return rec, true, nil
}

func (s *SQLRemoteStore) RevokeDevice(ctx context.Context, id string, revokedAtMS int64) (bool, error) {
	return s.sql.RevokeDevice(ctx, id, revokedAtMS)
}

func (s *SQLRemoteStore) UpdateLastUsed(ctx context.Context, id string, lastUsedAtMS int64) error {
	return s.sql.TouchDeviceLastSeen(ctx, id, lastUsedAtMS)
}
