package main

import "vibevalley.dev/vibevalley/pkg/cse"

// BuildVibeValleyRegistry constructs the unified rule and allow-tag registry across all 7 dimensions.
func BuildVibeValleyRegistry() *cse.Registry {
	reg := cse.NewRegistry()
	cse.RegisterTopologyRules(reg)
	cse.RegisterComplexityRules(reg)
	cse.RegisterSeamRules(reg)
	cse.RegisterDeepModuleRules(reg)
	cse.RegisterLexiconRules(reg)
	cse.RegisterNamingRules(reg)
	cse.RegisterSyntaxRules(reg)
	registerVibeValleyCoreRules(reg)
	registerVibeValleyUIRules(reg)
	registerVibeValleyMyGoRules(reg)
	cse.RegisterContextRules(reg)
	reg.Register(cse.RuleSpec{
		ID:          "deep-capability-bypass",
		Dimension:   cse.DimTopology,
		Scope:       "gui/design, gui/components/*, gui/pages/*",
		Description: "Forbids UI design, component, and page layers from bypassing gui/host/* to call os/exec, database/sql, or fsnotify directly.",
	})
	return reg
}

// VibeValleyDefaultConfig returns baseline VibeValley defaults merged when cse.toml omits sections
// (such as in synthetic unit-test fixtures).
func VibeValleyDefaultConfig() cse.Config {
	cfg := cse.DefaultConfig()
	cfg.ModulePrefix = "vibevalley.dev/vibevalley"
	cfg.Topology = defaultVibeValleyTopology()
	cfg.Lexicon = defaultVibeValleyLexicon()
	return cfg
}

func defaultVibeValleyTopology() cse.TopologyConfig {
	return cse.TopologyConfig{
		BannedImports: []string{
			"gorm.io/gorm",
			"entgo.io/ent",
			"github.com/mattn/go-sqlite3",
			"github.com/gin-gonic/gin",
			"github.com/gofiber/fiber",
			"github.com/spf13/cobra",
			"github.com/spf13/viper",
			"go.uber.org/zap",
			"github.com/rs/zerolog",
			"github.com/aws/aws-sdk-go-v2",
			"github.com/jackc/pgx",
		},
		EntrypointPrefixes:      []string{"cmd"},
		CompositionRoots:        []string{"internal/server", "internal/cli", "gui/desktop", "gui/mobile", "cmd"},
		TestSupportPackages:     []string{"gui/testkit", "internal/server/servertest"},
		AllowedSeamPrefixes:     []string{"pkg", "internal/protocol", "gui/design", "gui/engine", "gui/testkit"},
		AdvocatedC4SeamPrefixes: []string{"pkg/voiceio", "pkg/dictation", "pkg/browser", "pkg/computer", "pkg/oar", "pkg/agent/ai", "internal/client/bridge", "internal/media/storage", "gui/host"},
		ContractVocabPrefixes:   []string{"internal/protocol", "pkg/sessionmodel", "gui/design", "gui/components", "gui/state"},
		GlobalUtilityPrefixes:   []string{"pkg/x", "locales"},
		Encapsulated: []cse.EncapsulationRule{
			{
				Rule:             "pkg-db-encapsulation",
				TargetPrefixes:   []string{"internal/store/sqlite", "internal/store/postgres"},
				ExactImporters:   []string{"internal/store"},
				AllowedImporters: []string{"internal/store/client"},
				Fix:              "Access SQL persistence through internal/store (server) or internal/store/client (desktop state.db).",
			},
		},
		PeerGroups: []cse.PeerIsolationRule{
			{
				Name:          "domain-engines",
				Members:       []string{"internal/agent", "internal/note", "internal/media", "internal/connector", "internal/setting"},
				AllowedShared: []string{"internal/media/storage"},
				Fix:           "Coordinate multiple domain engines from internal/server instead of importing sibling domains.",
			},
			{
				Name:         "gui-pages",
				ParentPrefix: "gui/pages",
				Fix:          "Extract shared UI into gui/components/* or coordinate navigation via gui/state.App.",
			},
		},
		ForbiddenEdges: defaultForbiddenEdges(),
	}
}

func defaultForbiddenEdges() []cse.ForbiddenEdgeRule {
	return []cse.ForbiddenEdgeRule{
		{
			Rule:            "pkg-x-purity",
			FromPrefixes:    []string{"pkg/x"},
			OnlyAllowLocal:  []string{"pkg/x"},
			ExternalImports: []string{"net/http", "database/sql", "os/exec"},
			Message:         "global utility package pkg/x/* must remain pure stateless with zero dependencies outside pkg/x/*",
			Fix:             "Keep pkg/x/* 100% pure stateless functions (zero local dependencies outside pkg/x/*, zero HTTP/SQL/exec).",
		},
		{
			FromPrefixes:   []string{"pkg"},
			OnlyAllowLocal: []string{"pkg"},
			Message:        "Ring 0 pkg/* must not import higher product layers",
			Fix:            "Keep pkg/* domain-agnostic with zero dependencies on internal/*, gui/*, or cmd/*.",
		},
		{
			FromPrefixes:    []string{"pkg/cache", "pkg/audio"},
			ToPrefixes:      []string{"pkg/core", "pkg/db", "pkg/git", "pkg/net"},
			ExternalImports: []string{"net/http", "database/sql"},
			Message:         "pure leaf package must stay free of runtime/HTTP/DB dependencies",
			Fix:             "Keep leaf pkg packages pure synchronous primitives.",
		},
		{
			FromPrefixes:    []string{"pkg/core"},
			ToPrefixes:      []string{"pkg/telemetry", "pkg/db", "pkg/git", "pkg/net"},
			ExternalImports: []string{"net/http", "database/sql"},
			Message:         "pkg/core must stay below telemetry, net, and db layers",
			Fix:             "Keep pkg/core below telemetry, net, and db layers.",
		},
		{
			Rule:            "core-purity",
			FromPrefixes:    []string{"internal/protocol", "internal/game", "internal/core"},
			ToPrefixes:      []string{"pkg/db", "pkg/git", "pkg/net", "internal/store", "internal/server", "internal/note", "internal/media", "internal/agent", "internal/connector", "internal/setting", "internal/client", "internal/cli"},
			ExternalImports: []string{"net/http", "database/sql", "os/exec"},
			Message:         "L0 pure package must not import IO/SQL/HTTP or higher layers",
			Fix:             "Keep internal/protocol, internal/game, and internal/core pure deterministic.",
		},
		{
			FromPrefixes: []string{"internal/protocol"},
			ToPrefixes:   []string{"internal/core", "internal/game"},
			Message:      "internal/protocol must stay below internal/game and internal/core",
			Fix:          "Keep internal/protocol as a pure data leaf.",
		},
		{
			FromPrefixes: []string{"internal/game"},
			ToPrefixes:   []string{"internal/core"},
			Message:      "internal/game must not import internal/core",
			Fix:          "Keep internal/game as a pure deterministic leaf below internal/core.",
		},
		{
			FromPrefixes: []string{"internal/env"},
			ToPrefixes:   []string{"internal/store", "internal/server", "internal/client", "internal/cli", "internal/note", "internal/media", "internal/agent", "internal/connector", "internal/setting", "internal/game"},
			Message:      "L1 internal/env must stay below domains, store, server, and clients",
			Fix:          "Keep internal/env as a low-level home/channel discovery leaf.",
		},
		{
			ExactFrom:  []string{"internal/note"},
			ToPrefixes: []string{"internal/store", "internal/server", "internal/note/engine"},
			Message:    "headless leaf internal/note must stay below store, server, and note/engine",
			Fix:        "Put server-side note orchestration in internal/note/engine.",
		},
		{
			FromPrefixes: []string{"internal/agent/pool"},
			ToPrefixes:   []string{"internal/store", "internal/server", "pkg/agent"},
			Message:      "headless leaf internal/agent/pool must stay isolated from store, server, and pkg/agent",
			Fix:          "Keep internal/agent/pool lean for CLI reuse.",
		},
		{
			FromPrefixes: []string{"internal/media/storage"},
			ToPrefixes:   []string{"internal/store", "internal/server"},
			Message:      "CAS leaf internal/media/storage must stay below store and server",
			Fix:          "Keep internal/media/storage as a pure CAS leaf.",
		},
		{
			FromPrefixes: []string{"internal/store"},
			ToPrefixes:   []string{"internal/server", "internal/agent", "internal/media", "internal/connector", "internal/setting", "internal/note/engine"},
			Message:      "L2 internal/store must stay strictly below domain engines and server",
			Fix:          "Keep internal/store isolated from domain engines and internal/server.",
		},
		{
			FromPrefixes: []string{"internal/agent", "internal/note", "internal/media", "internal/connector", "internal/setting"},
			ToPrefixes:   []string{"internal/server"},
			Message:      "domain engine must not import internal/server",
			Fix:          "Inject narrow callbacks into the domain engine from internal/server.",
		},
		{
			FromPrefixes: []string{"*"},
			ToPrefixes:   []string{"internal/server/domains", "internal/server/svc", "kit/ui"},
			Message:      "import of retired legacy package is forbidden",
			Fix:          "Use converged domain engines, flat handlers in internal/server, and gui/design.",
		},
		{
			FromPrefixes:    []string{"internal"},
			ToPrefixes:      []string{"gui"},
			ExternalImports: []string{"github.com/egoist/mygo"},
			Message:         "headless internal/* package must not import MyGo or gui/*",
			Fix:             "Keep internal/* 100% headless; place UI and native bridges under gui/*.",
		},
		{
			FromPrefixes: []string{"internal/cli", "internal/client"},
			ToPrefixes:   []string{"internal/store"},
			Message:      "headless client/CLI must not import server internal/store",
			Fix:          "Communicate via protocol/transport instead of importing internal/store.",
		},
		{
			FromPrefixes: []string{"internal/client"},
			ToPrefixes:   []string{"internal/server", "internal/store", "internal/cli", "pkg/oar", "pkg/db", "pkg/git"},
			Message:      "cross-platform internal/client must stay free of server/PTY/DB dependencies",
			Fix:          "Keep internal/client portable across desktop and mobile.",
		},
		{
			FromPrefixes: []string{"*"},
			ExceptFrom:   []string{"internal/protocol/host", "gui/desktop", "gui/host/platform", "gui/host/island", "gui/host/updater", "gui/host/workspace", "gui/pages", "cmd/vibevalley", "tests"},
			ToPrefixes:   []string{"internal/protocol/host"},
			Message:      "desktop-only internal/protocol/host imported outside desktop packages",
			Fix:          "Restrict internal/protocol/host to desktop host, pages, and cmd/vibevalley.",
		},
		{
			FromPrefixes:    []string{"gui/mobile", "gui/host/device", "cmd/vibevalley-mobile"},
			ToPrefixes:      []string{"gui/desktop", "gui/host/platform", "gui/host/island", "gui/host/updater", "gui/host/workspace", "internal/server", "internal/store", "internal/cli", "pkg/oar", "pkg/db", "pkg/git"},
			ExternalImports: []string{"github.com/egoist/mygo/plugins/terminal", "github.com/egoist/mygo/plugins/updater"},
			Message:         "mobile package must not import desktop/server/PTY/DB/updater packages",
			Fix:             "Keep mobile packages pure remote clients.",
		},
		{
			FromPrefixes: []string{"gui/desktop", "gui/host/platform", "gui/host/island", "gui/host/updater", "gui/host/workspace", "internal/cli"},
			ToPrefixes:   []string{"gui/mobile", "gui/host/device"},
			Message:      "desktop/CLI package must not import mobile packages",
			Fix:          "Share cross-platform logic via gui/state, gui/components/*, or internal/client.",
		},
		{
			FromPrefixes: []string{"gui"},
			ToPrefixes:   []string{"internal/server", "internal/cli"},
			Message:      "gui/* must not import internal/server or internal/cli",
			Fix:          "Access backend state exclusively via bridge and protocol.",
		},
		{
			FromPrefixes: []string{"gui"},
			ExceptFrom:   []string{"gui/host/workspace"},
			ToPrefixes:   []string{"internal/store"},
			Message:      "gui/* must not import internal/store (only gui/host/workspace may use internal/store/client)",
			Fix:          "Access backend state via bridge/protocol.",
		},
		{
			FromPrefixes: []string{"gui/design"},
			ToPrefixes:   []string{"gui/components", "gui/pages", "gui/engine", "gui/state", "gui/host", "gui/desktop", "gui/mobile", "internal", "cmd", "pkg/git"},
			Message:      "Ring-0 gui/design must stay free of higher GUI, internal, and cmd layers",
			Fix:          "Keep gui/design self-contained.",
		},
		{
			FromPrefixes: []string{"gui/engine"},
			ToPrefixes:   []string{"gui/components", "gui/pages", "gui/state", "gui/host", "gui/desktop", "gui/mobile", "internal", "cmd"},
			Message:      "Ring-0 gui/engine must stay free of higher GUI, internal, and cmd layers",
			Fix:          "Keep gui/engine self-contained.",
		},
		{
			FromPrefixes: []string{"gui/components"},
			ToPrefixes:   []string{"gui/pages", "gui/desktop", "gui/mobile", "gui/host", "gui/state", "cmd", "internal/client/bridge", "internal/client/vdp", "pkg/git"},
			Message:      "gui/components/* must stay stateless/reactive below state, host, pages, and shells",
			Fix:          "Pass Props/Signals/Callbacks into gui/components/* instead.",
		},
		{
			Rule:         "gui-components-zero-wire",
			FromPrefixes: []string{"gui/components/charts", "gui/components/chat", "gui/components/ide", "gui/components/sharecard"},
			ToPrefixes:   []string{"internal"},
			Message:      "pure UI component package must not import internal/* wire types",
			Fix:          "Pass plain component Props/Callbacks instead of internal/* wire structs.",
		},
		{
			FromPrefixes: []string{"gui/state"},
			ToPrefixes:   []string{"gui/components", "gui/pages", "gui/desktop", "gui/mobile", "gui/host", "cmd"},
			Message:      "gui/state must stay below components, host, pages, and shells",
			Fix:          "Keep gui/state as a shared cross-platform reactive store.",
		},
		{
			Rule:            "deep-capability-bypass",
			FromPrefixes:    []string{"internal/server"},
			ToPrefixes:      []string{"pkg/db"},
			ExternalImports: []string{"database/sql"},
			Message:         "internal/server must access SQL persistence exclusively through internal/store",
			Fix:             "Use internal/store (*store.Tx, store.Store, *Repo) instead of importing pkg/db or database/sql in internal/server.",
		},
		{
			Rule:            "deep-capability-bypass",
			FromPrefixes:    []string{"gui/design", "gui/components", "gui/pages"},
			ExternalImports: []string{"os/exec", "database/sql", "github.com/fsnotify/fsnotify"},
			Message:         "UI package must not bypass gui/host/* to invoke OS subprocesses, SQL, or fsnotify directly",
			Fix:             "Route local Git, filesystem watching, and OS process execution through gui/host/workspace or gui/host/platform.",
		},
		{
			FromPrefixes: []string{"gui/pages"},
			ToPrefixes:   []string{"gui/desktop"},
			Message:      "gui/pages/* must not import gui/desktop",
			Fix:          "Coordinate via gui/state.App and Router.",
		},
	}
}

func defaultVibeValleyLexicon() cse.LexiconConfig {
	return cse.LexiconConfig{
		ForbiddenLocaleZH:     []string{"群聊", "素材库", "管家", "工头", "子 agent", "私信"},
		AllowedShardFilenames: []string{"gui/engine/mesh/helper.go", "pkg/markdown/blocks_ext.go"},
		RetiredIdents: []string{
			"SpaceState", "BoardSliceOf", "SessionViewOf", "MediaSummaryOf",
			"ProjectLiveFarm", "ProjectLiveSessionView", "NativeEndpoints",
			"InvokeTyped", "CallOptimistic", "OptimisticTracker",
			"FakeRuntimePort", "LiveRuntimePort", "domainCoordinator",
			"defaultVoiceRuntime", "AdvanceSlice", "ProtocolLegacy",
			"PillTabs", "CardBox", "SegmentedControl", "SegmentedControlBlock",
			"ToggleSwitch", "SwitchControl", "PopoverSurface", "TooltipBox",
			"ModalDialog", "ProgressDial", "RunTxWithEvents", "OpenAiClient",
			"SyncSlices", "HasConfiguredProvider", "RenderNoProviderBanner",
		},
		RetiredStoreIdents: []string{"DurableStore"},
		RetiredCommentPaths: []string{
			"kit/ui", "gui/components/biz", "gui/components/ui", "gui/layouts",
			"gui/desktop/views", "gui/shell/desktop", "gui/shell/mobile",
			"gui/pages/mobile", "internal/desktop", "internal/mobile",
		},
		LegacyDocsTokens: []string{
			"crates/", "v-ward", "vp install", "cargo run", "router.rs",
			"Cargo.toml", "packages/protocol", "apps/mac", "apps/mobile",
		},
		SkinFences: []cse.SkinFenceRule{
			{
				Name: "farm",
				AllowedPrefixes: []string{
					"internal/game", "internal/protocol/game.go", "internal/server/domain_game",
					"gui/pages/farm", "gui/engine", "gui/design/icons_data.go",
					"pkg/cse", "cmd/cse",
				},
				AllowedLocaleKeys: []string{"farm", "plot", "crop", "harvest", "seed", "stall", "achieve", "ledger", "game", "story", "weed"},
				GoTokens:          []string{"SeedBag", "Stubble", "Weeding", "Fertilize"},
				ZHTokens:          []string{"缺肥", "施肥", "除草", "麦茬", "种子袋", "收成清单", "田头"},
				Fix:               "Keep farming metaphors inside internal/game, gui/pages/farm, and gui/engine; use real business terms elsewhere (docs/README.md#用语).",
			},
		},
	}
}
