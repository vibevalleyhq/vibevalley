package server

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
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
	"vibevalley.dev/vibevalley/kit/core"
)

// TestOverrides allows tests and CLI flag overrides to inject storage, clock,
// offline voice port, or scripted runtime without mutating process globals.
type TestOverrides struct {
	Storage          *storage.Config
	Clock            core.Clock
	VoicePort        svcvoice.LiveVoicePort
	FakeRuntime      *servertest.FakeRuntime
	ConnectorOptions *svcconnector.ConnectorOptions
	SkipHomeLock     bool
}

// App is the immutable composition root returned by CreateApp / CreateAppWithOverrides.
type App struct {
	router        *Router
	inproc        *gateway.InProcBridge
	homeLock      *env.HomeLock
	sql           *store.Service
	store         *serverEnv
	runtimeBridge *runtimebridge.Bridge
	remote        *gateway.RemoteManager
	tasks         *core.TaskGroup
	ports         gateway.GatewayPorts
	mcpURL        *atomic.Pointer[string]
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

// ServeLoopback starts the authenticated 127.0.0.1 HTTP/SSE/MCP listener.
func (a *App) ServeLoopback(addr string) (*gateway.Listener, error) {
	ln, err := gateway.Serve(a.router, a.ports, addr)
	if err != nil {
		return nil, err
	}
	if a.mcpURL != nil {
		u := ln.URL() + "/mcp"
		a.mcpURL.Store(&u)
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
	tasks := core.NewTaskGroup(context.Background())
	store := newServerEnv(sqlSvc, clock, cfg.Home, cfg.WorkRoot, cfg.Version, stateFeed, backend, tasks)

	ghTok := ""
	if cfg.GitHubToken != nil {
		ghTok = cfg.GitHubToken.Expose()
	}
	settingSvc := svcsetting.Open(svcsetting.Deps{
		Home:             cfg.Home,
		WorkRoot:         cfg.WorkRoot,
		Version:          cfg.Version,
		Clock:            clock,
		EnvDeepSeekKey:   cfg.DeepSeekAPIKey.Expose(),
		EnvGitHubToken:   ghTok,
		StorageBackendID: string(backend.Kind()),
	})
	providerSvc := svcsetting.NewProvider(settingSvc)
	repoSvc := svcrepo.Open(svcrepo.Deps{
		KV:          sqlSvc.KV,
		Clock:       clock,
		WorkRoot:    cfg.WorkRoot,
		GitHubToken: settingSvc.EffectiveGitHubToken,
	})
	projectSvc := svcproject.New(svcproject.Deps{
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
		_ = sqlSvc.Close()
		releaseLock()
		return nil, &StartError{Kind: StartErrorKindDatabase, Message: err.Error(), Cause: err}
	}
	gameSvc := svcgame.Open(ctx, svcgame.Deps{
		KV:      sqlSvc.KV,
		Clock:   clock,
		Feed:    stateFeed,
		NextSeq: store.NextSliceSeq,
	})
	issueSvc := svcissue.Open(ctx, svcissue.Deps{
		IssueRepo:         sqlSvc.Issue,
		SessionRepo:       sqlSvc.Session,
		Pool:              sqlSvc.Pool(),
		SessionsForIssues: sqlSvc.SessionsForIssues,
		Clock:             clock,
		WorkRoot:          cfg.WorkRoot,
		ListRepos:         repoSvc.List,
		OnDone: func(c context.Context, _ protocol.Issue) {
			gameSvc.AwardCoins(c, 25, 30, "issues_done")
		},
		NextSeq:    store.NextSeq,
		SyncSlices: store.SyncSlices,
	})
	channelSvc := svcchannel.Open(ctx, svcchannel.Deps{
		ChannelRepo:   sqlSvc.Channel,
		UserRepo:      sqlSvc.User,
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
	voiceSvc := svcvoice.New(svcvoice.Deps{
		Readiness:  func() map[protocol.Feature]protocol.Readiness { return settingSvc.Get().Readiness },
		Port:       voicePort,
		NextSeq:    store.NextSeq,
		SyncSlices: store.SyncSlices,
	})

	noteSvc := svcnote.Open(ctx, svcnote.Deps{
		SQL:              sqlSvc,
		Storage:          backend,
		Clock:            clock,
		Home:             cfg.Home,
		Tasks:            tasks,
		Feed:             stateFeed,
		GetIssue:         issueSvc.Get,
		CreateIssue:      issueSvc.Create,
		SetIssueBodyNote: issueSvc.SetBodyNote,
	})
	mediaSvc := svcmedia.New(svcmedia.Deps{
		MediaRepo:      sqlSvc.Media,
		StorageRepo:    sqlSvc.Storage,
		Storage:        backend,
		Clock:          clock,
		Home:           cfg.Home,
		SyncSlices:     store.SyncSlices,
		OpenNoteCover:  noteSvc.OpenCover,
		ExportNoteHTML: noteSvc.ExportHTMLContent,
	})

	rtBridge, err := runtimebridge.OpenBridge(ctx, runtimebridge.Options{
		Home:             cfg.Home,
		Store:            sqlSvc,
		Clock:            clock,
		Tasks:            tasks,
		ServerVersion:    cfg.Version,
		FakeMode:         cfg.FakeMode,
		KeySource:        settingSvc.EffectiveDeepSeekKey,
		AttachmentReader: mediaSvc.AttachmentReadBytes,
		OnMachineChange: func(_ protocol.Machine, _ bool) {
			store.Feed.MarkDirty(protocol.SliceMaskSessions)
		},
	})
	if err != nil {
		_ = tasks.Shutdown(2 * time.Second)
		_ = sqlSvc.Close()
		releaseLock()
		return nil, &StartError{Kind: StartErrorKindBoot, Message: err.Error(), Cause: err}
	}

	fakeRT := overrides.FakeRuntime
	if fakeRT == nil && cfg.FakeMode {
		fakeRT = servertest.NewFakeRuntime()
	}
	mcpURL := &atomic.Pointer[string]{}
	agentSvc := svcagent.Open(ctx, svcagent.Deps{
		SessionRepo: sqlSvc.Session,
		MemoryRepo:  sqlSvc.Memory,
		KVRepo:      sqlSvc.KV,
		StorageRepo: sqlSvc.Storage,
		Storage:     backend,
		Clock:       clock,
		Home:        cfg.Home,
		Version:     cfg.Version,
		Tasks:       tasks,
		Feed:        stateFeed,
		FakeRuntime: fakeRT,
		LiveRuntime: rtBridge,
		RemoteMachines: func() []protocol.Machine {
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
		},
		MCPURL: func() string {
			if p := mcpURL.Load(); p != nil {
				return *p
			}
			return ""
		},
		SyncSlices: store.SyncSlices,
	})
	mcpSvc := NewMcpService(McpDeps{
		Version:  cfg.Version,
		Issues:   issueSvc,
		Channels: channelSvc,
		Notes:    noteSvc,
		Agents:   agentSvc,
		Setting:  settingSvc,
	})

	projector := newProjector(projectorDeps{
		store:     store,
		issues:    issueSvc,
		repos:     repoSvc,
		projects:  projectSvc,
		channels:  channelSvc,
		users:     userSvc,
		connector: connectorSvc,
		voice:     voiceSvc,
		crons:     cronSvc,
		media:     mediaSvc,
		agents:    agentSvc,
		game:      gameSvc,
	})
	stateFeed.BindFlusher(projector.Flush)

	orch := StartOrchestration(
		store,
		projector,
		issueSvc,
		channelSvc,
		connectorSvc,
		cronSvc,
		voiceSvc,
		gameSvc,
		agentSvc,
		noteSvc,
		mediaSvc,
		cfg.TickCrons,
	)
	projector.Flush(ctx, protocol.SliceMaskAll)

	bootMS := time.Since(bootStarted).Milliseconds()
	debugSvc := NewDebugService(store, cfg.DebugEnabled, cfg.Channel, dbPath, bootMS, DebugSources{
		Counts: func(c context.Context) protocol.DebugStateCounts {
			cnt := func(tbl string) uint32 {
				n, _ := sqlSvc.Database.TableCount(c, tbl)
				return n
			}
			return protocol.DebugStateCounts{
				Issues:    cnt("issue"),
				Sessions:  cnt("session"),
				Channels:  cnt("channel"),
				Agents:    cnt("agent"),
				Repos:     cnt("repo"),
				Notes:     cnt("note"),
				MediaJobs: cnt("media_job"),
			}
		},
		Runtimes: func() []protocol.DebugRuntimeSummary {
			rts := agentSvc.RuntimeList(ctx)
			out := make([]protocol.DebugRuntimeSummary, 0, len(rts))
			for _, rt := range rts {
				installed := rt.Installation.Status == protocol.InstallationStatusAvailable
				var ver *string
				if rt.Installation.Available != nil {
					ver = rt.Installation.Available.Version
				}
				out = append(out, protocol.DebugRuntimeSummary{
					Id:        rt.Id,
					Name:      rt.Id,
					Installed: installed,
					Ready:     installed,
					Version:   ver,
				})
			}
			return out
		},
		Sessions: func() []protocol.DebugGraphSession {
			ss := agentSvc.SessionList(ctx, protocol.SessionListInput{})
			out := make([]protocol.DebugGraphSession, 0, len(ss))
			for _, s := range ss {
				out = append(out, protocol.DebugGraphSession{
					SessionId: s.Id,
					Title:     s.Name,
					Runtime:   s.Runtime,
					Status:    string(s.Phase.Tag),
					Cwd:       s.Cwd,
					Kind:      protocol.DebugTrajectoryKindIssueSession,
				})
			}
			return out
		},
	})

	remoteStore := NewSQLRemoteStore(sqlSvc.Remote, sqlSvc.KV)
	remoteMgr := gateway.NewRemoteManager(clock, remoteStore, nil, gateway.GatewayPorts{}, cfg.Version)

	ports := gateway.GatewayPorts{
		MCP:        mcpSvc,
		RemoteAuth: remoteMgr,
		UserAuth:   userAuthAdapter{svc: userSvc},
		Media:      mediaSvc,
		Storage:    backend,
		MachineWS:  rtBridge.MachineWSHandler(remoteMgr),
	}
	meta := &gateway.GatewayMeta{
		FaultGate: debugSvc,
		Observer:  debugSvc,
	}

	router := newRouter(routerDeps{
		store:     store,
		meta:      meta,
		setting:   settingSvc,
		provider:  providerSvc,
		repo:      repoSvc,
		project:   projectSvc,
		issue:     issueSvc,
		channel:   channelSvc,
		connector: connectorSvc,
		cron:      cronSvc,
		voice:     voiceSvc,
		game:      gameSvc,
		debug:     debugSvc,
		agent:     agentSvc,
		note:      noteSvc,
		media:     mediaSvc,
		user:      userSvc,
		remote:    remoteMgr,
		projector: projector,
		orch:      orch,
	})
	remoteMgr.SetServer(router, ports)

	return &App{
		router:        router,
		inproc:        gateway.NewInProcBridge(router),
		homeLock:      homeLock,
		sql:           sqlSvc,
		store:         store,
		runtimeBridge: rtBridge,
		remote:        remoteMgr,
		tasks:         tasks,
		ports:         ports,
		mcpURL:        mcpURL,
	}, nil
}

//go:fix inline
func boolPtr(v bool) *bool { return new(v) }
