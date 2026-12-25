package cse

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// Config holds the declarative self-examination configuration loaded from cse.toml.
type Config struct {
	ModulePrefix string            `toml:"module_prefix" json:"modulePrefix"`
	Thresholds   ThresholdConfig   `toml:"thresholds" json:"thresholds"`
	Budgets      BudgetConfig      `toml:"budgets" json:"budgets"`
	Topology     TopologyConfig    `toml:"topology" json:"topology"`
	Layers       LayerMapConfig    `toml:"layers" json:"layers"`
	Lexicon      LexiconConfig     `toml:"lexicon" json:"lexicon"`
	Docs         DocsConfig        `toml:"docs" json:"docs"`
	PackageDocs  map[string]string `toml:"package_docs" json:"packageDocs,omitempty"`
}

// ThresholdConfig defines continuous complexity and coupling thresholds.
// Breaches in new code fail immediately; historical debt is ratcheted in cse.lock.
type ThresholdConfig struct {
	MaxFileLines     int     `toml:"max_file_lines" json:"maxFileLines"`
	MaxPkgLines      int     `toml:"max_pkg_lines" json:"maxPkgLines"`
	MaxPkgFiles      int     `toml:"max_pkg_files" json:"maxPkgFiles"`
	MaxReceiverFiles int     `toml:"max_receiver_files" json:"maxReceiverFiles"`
	MaxFuncCC        int     `toml:"max_func_cc" json:"maxFuncCC"`
	MaxFuncNesting   int     `toml:"max_func_nesting" json:"maxFuncNesting"`
	MaxPkgFanOut     int     `toml:"max_pkg_fanout" json:"maxPkgFanOut"`
	HighBlastRatio   float64 `toml:"high_blast_ratio" json:"highBlastRatio"`
}

// BudgetConfig defines 4-tier Markdown context byte budgets.
type BudgetConfig struct {
	AgentsMDMaxBytes     int `toml:"agents_md_max_bytes" json:"agentsMdMaxBytes"`
	DocsAgentsMDMaxBytes int `toml:"docs_agents_md_max_bytes" json:"docsAgentsMdMaxBytes"`
	SkillMDMaxBytes      int `toml:"skill_md_max_bytes" json:"skillMdMaxBytes"`
	SkillsTotalMaxBytes  int `toml:"skills_total_max_bytes" json:"skillsTotalMaxBytes"`
	SubsystemDocMaxBytes int `toml:"subsystem_doc_max_bytes" json:"subsystemDocMaxBytes"`
	DocMaxBytes          int `toml:"doc_max_bytes" json:"docMaxBytes"`
}

// LayerMapConfig declares the Ring 0 -> L4 architecture map for introspection.
type LayerMapConfig struct {
	Ring0Kit      []string `toml:"ring0_kit" json:"ring0Kit,omitempty"`
	L0Pure        []string `toml:"l0_pure" json:"l0Pure,omitempty"`
	L1Leaves      []string `toml:"l1_leaves" json:"l1Leaves,omitempty"`
	L2Storage     []string `toml:"l2_storage" json:"l2Storage,omitempty"`
	L3Domains     []string `toml:"l3_domains" json:"l3Domains,omitempty"`
	L3Clients     []string `toml:"l3_clients" json:"l3Clients,omitempty"`
	L4Entrypoints []string `toml:"l4_entrypoints" json:"l4Entrypoints,omitempty"`
}

// TopologyConfig defines declarative dependency, isolation, reachability, and seam boundaries.
type TopologyConfig struct {
	BannedImports         []string            `toml:"banned_imports" json:"bannedImports,omitempty"`
	EntrypointPrefixes    []string            `toml:"entrypoint_prefixes" json:"entrypointPrefixes,omitempty"`
	CompositionRoots      []string            `toml:"composition_roots" json:"compositionRoots,omitempty"`
	TestSupportPackages   []string            `toml:"test_support_packages" json:"testSupportPackages,omitempty"`
	AllowedSeamPrefixes   []string            `toml:"allowed_seam_prefixes" json:"allowedSeamPrefixes,omitempty"`
	GlobalUtilityPrefixes []string            `toml:"global_utility_prefixes" json:"globalUtilityPrefixes,omitempty"`
	Encapsulated          []EncapsulationRule `toml:"encapsulated" json:"encapsulated,omitempty"`
	PeerGroups            []PeerIsolationRule `toml:"peer_groups" json:"peerGroups,omitempty"`
	ForbiddenEdges        []ForbiddenEdgeRule `toml:"forbidden_edges" json:"forbiddenEdges,omitempty"`
}

// EncapsulationRule restricts importing TargetPrefixes exclusively to AllowedImporters.
type EncapsulationRule struct {
	Rule             string   `toml:"rule" json:"rule"`
	TargetPrefixes   []string `toml:"targets" json:"targets"`
	AllowedImporters []string `toml:"allowed_importers" json:"allowedImporters"`
	ExactImporters   []string `toml:"exact_importers" json:"exactImporters,omitempty"`
	Fix              string   `toml:"fix" json:"fix"`
}

// PeerIsolationRule forbids horizontal imports among sibling packages or members.
type PeerIsolationRule struct {
	Name          string   `toml:"name" json:"name"`
	ParentPrefix  string   `toml:"parent_prefix" json:"parentPrefix,omitempty"`
	Members       []string `toml:"members" json:"members,omitempty"`
	AllowedShared []string `toml:"allowed_shared" json:"allowedShared,omitempty"`
	Fix           string   `toml:"fix" json:"fix"`
}

// ForbiddenEdgeRule forbids packages matching FromPrefixes from importing ToPrefixes or ExternalImports.
type ForbiddenEdgeRule struct {
	Rule            string   `toml:"rule" json:"rule,omitempty"`
	FromPrefixes    []string `toml:"from" json:"from"`
	ExactFrom       []string `toml:"exact_from" json:"exactFrom,omitempty"`
	ExceptFrom      []string `toml:"except_from" json:"exceptFrom,omitempty"`
	ToPrefixes      []string `toml:"to" json:"to,omitempty"`
	OnlyAllowLocal  []string `toml:"only_allow_local" json:"onlyAllowLocal,omitempty"`
	ExternalImports []string `toml:"external_imports" json:"externalImports,omitempty"`
	Message         string   `toml:"message" json:"message"`
	Fix             string   `toml:"fix" json:"fix"`
}

// LexiconConfig defines terminology, metaphor skin fences, shard-filename exceptions, and retired symbol blacklists.
type LexiconConfig struct {
	ForbiddenLocaleZH     []string        `toml:"forbidden_locale_zh" json:"forbiddenLocaleZH,omitempty"`
	ForbiddenLocaleEN     []string        `toml:"forbidden_locale_en" json:"forbiddenLocaleEN,omitempty"`
	AllowedShardFilenames []string        `toml:"allowed_shard_filenames" json:"allowedShardFilenames,omitempty"`
	RetiredIdents         []string        `toml:"retired_idents" json:"retiredIdents,omitempty"`
	RetiredStoreIdents    []string        `toml:"retired_store_idents" json:"retiredStoreIdents,omitempty"`
	RetiredCommentPaths   []string        `toml:"retired_comment_paths" json:"retiredCommentPaths,omitempty"`
	LegacyDocsTokens      []string        `toml:"legacy_docs_tokens" json:"legacyDocsTokens,omitempty"`
	SkinFences            []SkinFenceRule `toml:"skin_fences" json:"skinFences,omitempty"`
}

// SkinFenceRule confines metaphor vocabulary (e.g. farm skin) to specific packages and locale keys.
type SkinFenceRule struct {
	Name              string   `toml:"name" json:"name"`
	AllowedPrefixes   []string `toml:"allowed_prefixes" json:"allowedPrefixes"`
	AllowedLocaleKeys []string `toml:"allowed_locale_keys" json:"allowedLocaleKeys"`
	GoTokens          []string `toml:"go_tokens" json:"goTokens"`
	ZHTokens          []string `toml:"zh_tokens" json:"zhTokens"`
	Fix               string   `toml:"fix" json:"fix"`
}

// DocsConfig controls documentation map and orphan checks.
type DocsConfig struct {
	IndexFile           string   `toml:"index_file" json:"indexFile"`
	SkipDirs            []string `toml:"skip_dirs" json:"skipDirs"`
	ExemptOrphans       []string `toml:"exempt_orphans" json:"exemptOrphans"`
	CheckOrphans        bool     `toml:"check_orphans" json:"checkOrphans"`
	CheckPackageMapping bool     `toml:"check_package_mapping" json:"checkPackageMapping"`
}

// DefaultConfig returns baseline self-examination defaults before merging cse.toml.
func DefaultConfig() Config {
	return Config{
		Thresholds: ThresholdConfig{
			MaxFileLines:     1500,
			MaxPkgLines:      15000,
			MaxPkgFiles:      30,
			MaxReceiverFiles: 10,
			MaxFuncCC:        25,
			MaxFuncNesting:   5,
			MaxPkgFanOut:     14,
			HighBlastRatio:   0.30,
		},
		Budgets: BudgetConfig{
			AgentsMDMaxBytes:     5120,
			DocsAgentsMDMaxBytes: 3072,
			SkillMDMaxBytes:      5120,
			SkillsTotalMaxBytes:  25600,
			SubsystemDocMaxBytes: 8192,
			DocMaxBytes:          15360,
		},
		Docs: DocsConfig{
			IndexFile:     "docs/README.md",
			SkipDirs:      []string{"docs/reports"},
			ExemptOrphans: []string{"docs/README.md", "docs/AGENTS.md", "docs/subsystems/README.md"},
		},
	}
}

// LoadConfigStrict reads and validates <root>/cse.toml when present, merging onto base.
func LoadConfigStrict(root string, base Config) (Config, error) {
	cfg := base
	applyMissingDefaults(&cfg)
	path := filepath.Join(root, "cse.toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read %s: %w", path, err)
	}
	if _, err := toml.Decode(string(raw), &cfg); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", path, err)
	}
	applyMissingDefaults(&cfg)
	return cfg, nil
}

func applyMissingDefaults(cfg *Config) {
	def := DefaultConfig()
	if cfg.Thresholds.MaxFileLines <= 0 {
		cfg.Thresholds.MaxFileLines = def.Thresholds.MaxFileLines
	}
	if cfg.Thresholds.MaxPkgLines <= 0 {
		cfg.Thresholds.MaxPkgLines = def.Thresholds.MaxPkgLines
	}
	if cfg.Thresholds.MaxPkgFiles <= 0 {
		cfg.Thresholds.MaxPkgFiles = def.Thresholds.MaxPkgFiles
	}
	if cfg.Thresholds.MaxReceiverFiles <= 0 {
		cfg.Thresholds.MaxReceiverFiles = def.Thresholds.MaxReceiverFiles
	}
	if cfg.Thresholds.MaxFuncCC <= 0 {
		cfg.Thresholds.MaxFuncCC = def.Thresholds.MaxFuncCC
	}
	if cfg.Thresholds.MaxFuncNesting <= 0 {
		cfg.Thresholds.MaxFuncNesting = def.Thresholds.MaxFuncNesting
	}
	if cfg.Thresholds.MaxPkgFanOut <= 0 {
		cfg.Thresholds.MaxPkgFanOut = def.Thresholds.MaxPkgFanOut
	}
	if cfg.Thresholds.HighBlastRatio <= 0 {
		cfg.Thresholds.HighBlastRatio = def.Thresholds.HighBlastRatio
	}
	applyBudgetDefaults(&cfg.Budgets, def.Budgets)
	if cfg.Docs.IndexFile == "" {
		cfg.Docs.IndexFile = def.Docs.IndexFile
	}
	if len(cfg.Docs.SkipDirs) == 0 {
		cfg.Docs.SkipDirs = def.Docs.SkipDirs
	}
	if len(cfg.Docs.ExemptOrphans) == 0 {
		cfg.Docs.ExemptOrphans = def.Docs.ExemptOrphans
	}
}

func applyBudgetDefaults(b *BudgetConfig, def BudgetConfig) {
	if b.AgentsMDMaxBytes <= 0 {
		b.AgentsMDMaxBytes = def.AgentsMDMaxBytes
	}
	if b.DocsAgentsMDMaxBytes <= 0 {
		b.DocsAgentsMDMaxBytes = def.DocsAgentsMDMaxBytes
	}
	if b.SkillMDMaxBytes <= 0 {
		b.SkillMDMaxBytes = def.SkillMDMaxBytes
	}
	if b.SkillsTotalMaxBytes <= 0 {
		b.SkillsTotalMaxBytes = def.SkillsTotalMaxBytes
	}
	if b.SubsystemDocMaxBytes <= 0 {
		b.SubsystemDocMaxBytes = def.SubsystemDocMaxBytes
	}
	if b.DocMaxBytes <= 0 {
		b.DocMaxBytes = def.DocMaxBytes
	}
}
