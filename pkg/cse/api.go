package cse

import (
	"go/ast"
	"go/token"
	"golang.org/x/tools/go/packages"
)

// FuncMetric records cyclomatic complexity, max control-flow nesting depth,
// and line span for one Go function or method.
type FuncMetric struct {
	Key        string `json:"key"`
	Package    string `json:"package"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Name       string `json:"name"`
	Lines      int    `json:"lines"`
	Cyclomatic int    `json:"cyclomatic"`
	MaxNesting int    `json:"maxNesting"`
}

// PkgSizeMetric summarizes total non-test lines and file count for a Go package directory.
type PkgSizeMetric struct {
	Package string `json:"package"`
	Files   int    `json:"files"`
	Lines   int    `json:"lines"`
}

// ReceiverScatterMetric records how many files in one package define methods on a single struct receiver.
type ReceiverScatterMetric struct {
	Key      string `json:"key"`
	Package  string `json:"package"`
	Receiver string `json:"receiver"`
	Files    int    `json:"files"`
	Methods  int    `json:"methods"`
}

// ComplexitySummary aggregates file, package, receiver-scatter, global-state, and function complexity metrics.
type ComplexitySummary struct {
	TotalFiles         int                     `json:"totalFiles"`
	TotalLines         int                     `json:"totalLines"`
	UIRawFontCalls     int                     `json:"uiRawFontCalls,omitempty"`
	OversizedFiles     []FileMetric            `json:"oversizedFiles,omitempty"`
	OversizedPkgs      []PkgSizeMetric         `json:"oversizedPackages,omitempty"`
	OversizedPkgFiles  []PkgSizeMetric         `json:"oversizedPackageFiles,omitempty"`
	ScatteredReceivers []ReceiverScatterMetric `json:"scatteredReceivers,omitempty"`
	MutableGlobals     map[string]int          `json:"mutableGlobals,omitempty"`
	ComplexFuncs       []FuncMetric            `json:"complexFuncs,omitempty"`
	DeepFuncs          []FuncMetric            `json:"deepFuncs,omitempty"`
	AllPkgSizes        []PkgSizeMetric         `json:"-"`
	AllFuncs           []FuncMetric            `json:"-"`
}

// Config holds the declarative self-examination configuration loaded from cse.toml.
type Config struct {
	ModulePrefix string            `toml:"module_prefix" json:"modulePrefix"`
	Thresholds   ThresholdConfig   `toml:"thresholds" json:"thresholds"`
	Budgets      BudgetConfig      `toml:"budgets" json:"budgets"`
	Topology     TopologyConfig    `toml:"topology" json:"topology"`
	Layers       LayerMapConfig    `toml:"layers" json:"layers"`
	DeepModules  []DeepModuleSpec  `toml:"deep_modules" json:"deepModules,omitempty"`
	Lexicon      LexiconConfig     `toml:"lexicon" json:"lexicon"`
	Docs         DocsConfig        `toml:"docs" json:"docs"`
	PackageDocs  map[string]string `toml:"package_docs" json:"packageDocs,omitempty"`
}

// DeepModuleSpec declares one deep module, its facade contract (doc.go + api.go),
// anti-penetration boundaries, and optional scoped complexity envelopes.
type DeepModuleSpec struct {
	Path              string   `toml:"path" json:"path"`
	StrictFacade      bool     `toml:"strict_facade" json:"strictFacade,omitempty"`
	MaxFacadeLines    int      `toml:"max_facade_lines" json:"maxFacadeLines,omitempty"`
	PublicSubpackages []string `toml:"public_subpackages" json:"publicSubpackages,omitempty"`
	Encapsulates      []string `toml:"encapsulates" json:"encapsulates,omitempty"`
	MaxFuncCC         int      `toml:"max_func_cc" json:"maxFuncCC,omitempty"`
	MaxPkgLines       int      `toml:"max_pkg_lines" json:"maxPkgLines,omitempty"`
	MaxPkgFiles       int      `toml:"max_pkg_files" json:"maxPkgFiles,omitempty"`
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
	BannedImports           []string            `toml:"banned_imports" json:"bannedImports,omitempty"`
	EntrypointPrefixes      []string            `toml:"entrypoint_prefixes" json:"entrypointPrefixes,omitempty"`
	CompositionRoots        []string            `toml:"composition_roots" json:"compositionRoots,omitempty"`
	TestSupportPackages     []string            `toml:"test_support_packages" json:"testSupportPackages,omitempty"`
	AllowedSeamPrefixes     []string            `toml:"allowed_seam_prefixes" json:"allowedSeamPrefixes,omitempty"`
	AdvocatedC4SeamPrefixes []string            `toml:"advocated_c4_seam_prefixes" json:"advocatedC4SeamPrefixes,omitempty"`
	ContractVocabPrefixes   []string            `toml:"contract_vocab_prefixes" json:"contractVocabPrefixes,omitempty"`
	GlobalUtilityPrefixes   []string            `toml:"global_utility_prefixes" json:"globalUtilityPrefixes,omitempty"`
	Encapsulated            []EncapsulationRule `toml:"encapsulated" json:"encapsulated,omitempty"`
	PeerGroups              []PeerIsolationRule `toml:"peer_groups" json:"peerGroups,omitempty"`
	ForbiddenEdges          []ForbiddenEdgeRule `toml:"forbidden_edges" json:"forbiddenEdges,omitempty"`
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

// DeepModuleMetric summarizes facade compliance, penetration leaks, and export depth for one deep module.
type DeepModuleMetric struct {
	Package          string `json:"package"`
	StrictFacade     bool   `json:"strictFacade"`
	HasDocGo         bool   `json:"hasDocGo"`
	HasAPIGo         bool   `json:"hasApiGo"`
	FacadeExports    int    `json:"facadeExports"`
	NonFacadeExports int    `json:"nonFacadeExports"`
	UnusedExports    int    `json:"unusedExports"`
	SignatureLeaks   int    `json:"signatureLeaks"`
}

// DeepModuleSummary aggregates deep-module facade compliance and anti-penetration ratchets.
type DeepModuleSummary struct {
	CertifiedCount   int                `json:"certifiedCount"`
	TotalDeclared    int                `json:"totalDeclared"`
	Modules          []DeepModuleMetric `json:"modules,omitempty"`
	NonFacadeExports map[string]int     `json:"nonFacadeExports,omitempty"`
	SignatureLeaks   map[string]int     `json:"signatureLeaks,omitempty"`
}

// DocsReport summarizes documentation governance findings, soft warnings, and L3 byte metrics.
type DocsReport struct {
	FilesScanned  int            `json:"filesScanned"`
	LinksChecked  int            `json:"linksChecked"`
	DirsChecked   int            `json:"dirsChecked"`
	SkillsBytes   int64          `json:"skillsBytes"`
	Findings      []Finding      `json:"findings"`
	Warnings      []Finding      `json:"warnings,omitempty"`
	OversizedDocs map[string]int `json:"oversizedDocs,omitempty"`
}

// UberNamingSummary aggregates per-package legacy Uber Go Style naming findings for downward ratcheting.
type UberNamingSummary struct {
	TotalByPkg map[string]int `json:"totalByPkg,omitempty"`
}

// Ratchet namespace keys stored in cse.lock.
const (
	RatchetFileLines       = "file_lines"
	RatchetPkgLines        = "pkg_lines"
	RatchetPkgFiles        = "pkg_files"
	RatchetReceiverScatter = "receiver_scatter"
	RatchetMutableGlobals  = "mutable_globals"
	RatchetFuncCC          = "func_cc"
	RatchetFuncNesting     = "func_nesting"
	RatchetPkgFanOut       = "pkg_fanout"
	RatchetBlastExports    = "high_blast_exports"
	RatchetSingleImpl      = "single_impl_interfaces"
	RatchetSubsysCycles    = "subsystem_cycles"
	RatchetDeepNonFacade   = "deep_non_facade_exports"
	RatchetDeepSigLeaks    = "deep_signature_leaks"
	RatchetUberNaming      = "uber_naming"
	RatchetDocBytes        = "doc_bytes"
	RatchetLegacySort      = "legacy_sort_slice"
	RatchetUIRawFont       = "ui_raw_font"
)

// LockFile stores multi-dimensional high-water-mark ratchets in cse.lock.
type LockFile struct {
	Thresholds ThresholdConfig           `json:"thresholds"`
	Ratchets   map[string]map[string]int `json:"ratchets"`
}

// MetricsReport provides the 7-dimension quantitative health dashboard (`cse metrics` / `cse doctor`).
type MetricsReport struct {
	TotalPackages      int                     `json:"totalPackages"`
	TotalFiles         int                     `json:"totalFiles"`
	TotalLines         int                     `json:"totalLines"`
	UIRawFontCalls     int                     `json:"uiRawFontCalls,omitempty"`
	Thresholds         ThresholdConfig         `json:"thresholds"`
	SubsystemCycles    []SubsystemCycle        `json:"subsystemCycles,omitempty"`
	OversizedFiles     []FileMetric            `json:"oversizedFiles,omitempty"`
	OversizedPkgs      []PkgSizeMetric         `json:"oversizedPackages,omitempty"`
	OversizedPkgFiles  []PkgSizeMetric         `json:"oversizedPackageFiles,omitempty"`
	ScatteredReceivers []ReceiverScatterMetric `json:"scatteredReceivers,omitempty"`
	MutableGlobalCount int                     `json:"mutableGlobalCount"`
	MutableGlobals     map[string]int          `json:"mutableGlobals,omitempty"`
	ComplexFuncs       []FuncMetric            `json:"complexFuncs,omitempty"`
	DeepFuncs          []FuncMetric            `json:"deepFuncs,omitempty"`
	HighFanOut         []PackageSeamMetric     `json:"highFanOut,omitempty"`
	HighBlast          []PackageSeamMetric     `json:"highBlast,omitempty"`
	AdvocatedHighFanIn []PackageSeamMetric     `json:"advocatedHighFanIn,omitempty"`
	DeepModules        DeepModuleSummary       `json:"deepModules"`
	UberNamingCount    int                     `json:"uberNamingCount"`
	UberNamingByPkg    map[string]int          `json:"uberNamingByPkg,omitempty"`
	SingleImplCount    int                     `json:"singleImplInterfaceCount"`
	SingleImpls        []FakeInterfaceMetric   `json:"singleImplInterfaces,omitempty"`
	OversizedDocs      map[string]int          `json:"oversizedDocs,omitempty"`
	LegacySortCalls    int                     `json:"legacySortSliceCalls"`
	LegacySortByPkg    map[string]int          `json:"legacySortSliceByPkg,omitempty"`
	Violations         []Finding               `json:"violations,omitempty"`
}

// PackageSeamMetric captures coupling, blast radius, and module depth for one package.
type PackageSeamMetric struct {
	Package       string  `json:"package"`
	Subsystem     string  `json:"subsystem,omitempty"`
	Lines         int     `json:"lines"`
	ExportedDecls int     `json:"exportedDecls"`
	DepthRatio    float64 `json:"depthRatio"`
	FanIn         int     `json:"fanIn"`
	FanOut        int     `json:"fanOut"`
	Instability   float64 `json:"instability"`
	BlastCount    int     `json:"blastCount"`
	BlastRatio    float64 `json:"blastRatio"`
	IsCompRoot    bool    `json:"isCompositionRoot,omitempty"`
}

// FakeInterfaceMetric records an internal interface implemented by <= 1 concrete workspace type.
type FakeInterfaceMetric struct {
	Key        string `json:"key"`
	Package    string `json:"package"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Name       string `json:"name"`
	Methods    int    `json:"methods"`
	ImplCount  int    `json:"implCount"`
	SingleImpl string `json:"singleCore,omitempty"`
}

// SeamSummary aggregates fan-in/out, blast radius, exported surface, advocated patterns, and fake interface seams.
type SeamSummary struct {
	Packages           []PackageSeamMetric   `json:"packages"`
	HighFanOut         []PackageSeamMetric   `json:"highFanOut,omitempty"`
	HighBlast          []PackageSeamMetric   `json:"highBlast,omitempty"`
	AdvocatedHighFanIn []PackageSeamMetric   `json:"advocatedHighFanIn,omitempty"`
	SingleImplIfaces   []FakeInterfaceMetric `json:"singleImplInterfaces,omitempty"`
}

// DefaultPatterns lists the standard repository package roots scanned when none are specified.
var DefaultPatterns = []string{"./pkg/...", "./gui/...", "./internal/...", "./cmd/..."}

// ParsedDiskFile represents a Go file parsed directly from disk (e.g. OS build-tagged or *_test.go).
type ParsedDiskFile struct {
	AbsPath string
	RelPath string
	PkgDir  string
	Fset    *token.FileSet
	File    *ast.File
}

// FileMetric records line and raw token counts for a single non-test, non-generated Go file.
type FileMetric struct {
	RelPath  string `json:"path"`
	PkgDir   string `json:"package"`
	Lines    int    `json:"lines"`
	RawFonts int    `json:"rawFonts,omitempty"`
}

// Snapshot holds the immutable single-pass workspace facts shared across all self-examination engines.
type Snapshot struct {
	AbsRoot          string
	ModulePrefix     string
	ResolvedPatterns []string
	Packages         []*packages.Package
	LoadedFiles      map[string]bool
	UnloadedGoFiles  []ParsedDiskFile
	TestGoFiles      []ParsedDiskFile
	FileMetrics      []FileMetric
}

// LoadOptions controls which workspace artifacts Snapshot loads.
type LoadOptions struct {
	NeedPackages bool
	NeedDiskGo   bool
	NeedTests    bool
}

// ModernizeReport summarizes Go 1.27 modernize, deprecated API, and legacy stdlib findings.
type ModernizeReport struct {
	PackagesScanned int            `json:"packagesScanned"`
	FilesScanned    int            `json:"filesScanned"`
	AnalyzersRun    int            `json:"analyzersRun"`
	Findings        []Finding      `json:"findings"`
	LegacySortSlice map[string]int `json:"legacySortSlice,omitempty"`
}

// GraphEdge represents a directed local package dependency From -> To.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// GraphNodeMetrics summarizes coupling and blast-radius metrics for one package node.
type GraphNodeMetrics struct {
	Package    string  `json:"package"`
	Subsystem  string  `json:"subsystem,omitempty"`
	FanIn      int     `json:"fanIn"`
	FanOut     int     `json:"fanOut"`
	BlastCount int     `json:"blastCount"`
	BlastRatio float64 `json:"blastRatio"`
	Reachable  bool    `json:"reachable"`
}

// SubsystemCycle describes a strongly connected component or bidirectional pair among subsystems.
type SubsystemCycle struct {
	Key        string      `json:"key"`
	Subsystems []string    `json:"subsystems"`
	SampleEdge []GraphEdge `json:"sampleEdges"`
	EdgeCount  int         `json:"edgeCount"`
}

// DepGraph holds the repository's directed package dependency graph and derived coupling metrics.
type DepGraph struct {
	Module          string                      `json:"module"`
	Nodes           []string                    `json:"nodes"`
	Edges           []GraphEdge                 `json:"edges"`
	NodeMetrics     map[string]GraphNodeMetrics `json:"nodeMetrics"`
	Unreachable     []string                    `json:"unreachable,omitempty"`
	SubsystemCycles []SubsystemCycle            `json:"subsystemCycles,omitempty"`
}

// Dimension classifies each self-examination rule and metric into one of the
// seven structural anti-entropy dimensions.
type Dimension string

const (
	DimTopology   Dimension = "topology"
	DimComplexity Dimension = "complexity"
	DimSeams      Dimension = "seams"
	DimLexicon    Dimension = "lexicon"
	DimSyntax     Dimension = "syntax"
	DimRuntime    Dimension = "runtime"
	DimContext    Dimension = "context"
)

// Finding represents a single rule breach, warning, or ratchet regression.
type Finding struct {
	Rule      string    `json:"rule"`
	Dimension Dimension `json:"dimension,omitempty"`
	Package   string    `json:"package,omitempty"`
	File      string    `json:"file,omitempty"`
	Line      int       `json:"line,omitempty"`
	Message   string    `json:"message"`
	Fix       string    `json:"fix,omitempty"`
}

// RuleSpec describes one enforced rule in the self-examination catalog.
type RuleSpec struct {
	ID          string    `json:"id"`
	Dimension   Dimension `json:"dimension"`
	Scope       string    `json:"scope"`
	AllowTag    string    `json:"allowTag,omitempty"`
	Description string    `json:"description"`
}

// RulesReport is emitted by `cse rules --json`.
type RulesReport struct {
	Config    Config     `json:"config"`
	AllowTags []string   `json:"allowTags"`
	Rules     []RuleSpec `json:"rules"`
}

// Registry maintains the single source of truth for rules and //cse:allow tags.
type Registry struct {
	rules     []RuleSpec
	ruleIDs   map[string]bool
	allowTags map[string]bool
}

// AllowSet holds parsed //cse:allow and //cse:allow-file directives for one Go file.
type AllowSet struct {
	FileAll      map[string]bool
	FileAllLines map[string]int
	ByLine       map[int]map[string]bool
}

// RegisterComplexityRules registers complexity, sprawl, receiver-scatter, and global-state rules into reg.
func RegisterComplexityRules(reg *Registry) {
	registerComplexityRulesCore(reg)
}

// AnalyzeComplexity computes file, package, and function complexity metrics from snap.
func AnalyzeComplexity(snap *Snapshot, cfg Config) ComplexitySummary {
	return analyzeComplexityCore(snap, cfg)
}

// DefaultConfig returns baseline self-examination defaults before merging cse.toml.
func DefaultConfig() Config {
	return defaultConfigCore()
}

// LoadConfigStrict reads and validates <root>/cse.toml when present, merging onto base.
func LoadConfigStrict(root string, base Config) (Config, error) {
	return loadConfigStrictCore(root, base)
}

// RegisterDeepModuleRules registers doc.go purity, api.go facade, and anti-penetration rules.
func RegisterDeepModuleRules(reg *Registry) {
	registerDeepModuleRulesCore(reg)
}

// CheckDeepModules verifies global doc.go purity and declared deep-module anti-penetration invariants.
func CheckDeepModules(snap *Snapshot, graph DepGraph, cfg Config) ([]Finding, DeepModuleSummary) {
	return checkDeepModulesCore(snap, graph, cfg)
}

// RegisterContextRules registers documentation, budget, orphan, and package-map rules into reg.
func RegisterContextRules(reg *Registry) {
	registerContextRulesCore(reg)
}

// RunDocs executes all documentation and context-explosion governance checks under root.
func RunDocs(root string, cfg Config) (DocsReport, error) {
	return runDocsCore(root, cfg)
}

// RegisterLexiconRules registers terminology, skin-fence, glyph, filename, and retired-symbol rules.
func RegisterLexiconRules(reg *Registry) {
	registerLexiconRulesCore(reg)
}

// CheckLexicon evaluates filename discipline, terminology purity, skin metaphor fences, retired symbols, and locale glyphs.
func CheckLexicon(snap *Snapshot, cfg Config) []Finding {
	return checkLexiconCore(snap, cfg)
}

// FindForbiddenUIGlyph returns the first disallowed pseudo-icon Unicode glyph in s.
func FindForbiddenUIGlyph(s string) (rune, bool) {
	return findForbiddenUIGlyphCore(s)
}

// RegisterNamingRules registers Uber Go Style naming rules into reg.
func RegisterNamingRules(reg *Registry) {
	registerNamingRulesCore(reg)
}

// CheckUberNaming enforces zero-tolerance Uber Go Style rules and collects legacy naming counts for ratcheting.
func CheckUberNaming(snap *Snapshot, cfg Config) ([]Finding, UberNamingSummary) {
	return checkUberNamingCore(snap, cfg)
}

// BuildMetricsReport assembles the unified 7-dimension metrics report.
func BuildMetricsReport(
	cfg Config,
	graph DepGraph,
	comp ComplexitySummary,
	seams SeamSummary,
	deep DeepModuleSummary,
	naming UberNamingSummary,
	mod *ModernizeReport,
	docs DocsReport,
) MetricsReport {
	return buildMetricsReportCore(cfg, graph, comp, seams, deep, naming, mod, docs)
}

// BuildLockFromMetrics extracts current high-water marks from m into a deterministic LockFile.
func BuildLockFromMetrics(cfg Config, m MetricsReport) LockFile {
	return buildLockFromMetricsCore(cfg, m)
}

// LoadLock reads <root>/cse.lock.
func LoadLock(root string) (LockFile, error) {
	return loadLockCore(root)
}

// WriteLock atomically writes lock to <root>/cse.lock.
func WriteLock(root string, lock LockFile) error {
	return writeLockCore(root, lock)
}

// CheckRatchet compares current metrics m against lock high-water marks across all 7 dimensions.
func CheckRatchet(cfg Config, m *MetricsReport, lock LockFile) []Finding {
	return checkRatchetCore(cfg, m, lock)
}

// RegisterSeamRules registers fan-out, blast-radius, and fake-interface rules into reg.
func RegisterSeamRules(reg *Registry) {
	registerSeamRulesCore(reg)
}

// AnalyzeSeams computes package fan-in/out, blast radius, module depth, and 1-impl fake interfaces.
func AnalyzeSeams(snap *Snapshot, graph DepGraph, comp ComplexitySummary, cfg Config) SeamSummary {
	return analyzeSeamsCore(snap, graph, comp, cfg)
}

// LoadSnapshot builds an immutable workspace Snapshot in one pass.
func LoadSnapshot(root string, patterns []string, cfg Config, opts LoadOptions) (*Snapshot, error) {
	return loadSnapshotCore(root, patterns, cfg, opts)
}

// FilterExistingPatterns retains only package patterns whose root directory exists under absRoot.
func FilterExistingPatterns(absRoot string, patterns []string) []string {
	return filterExistingPatternsCore(absRoot, patterns)
}

// CollectScanDirs resolves package patterns to existing root directories on disk.
func CollectScanDirs(absRoot string, patterns []string) []string {
	return collectScanDirsCore(absRoot, patterns)
}

// NormalizeGoToolchainEnv aligns the process PATH/GOROOT with the module toolchain in root.
func NormalizeGoToolchainEnv(root string) {
	normalizeGoToolchainEnvCore(root)
}

// GoPackagesEnv constructs a clean CGO_ENABLED=0 environment for x/tools/go/packages.
func GoPackagesEnv(absRoot string) []string {
	return goPackagesEnvCore(absRoot)
}

// RegisterSyntaxRules registers modernization and stdlib syntax rules into reg.
func RegisterSyntaxRules(reg *Registry) {
	registerSyntaxRulesCore(reg)
}

// RunModernize executes the modernize suite, deprecated analyzer, build-tagged syntax scan,
// and legacy sort.Slice census over snap.
func RunModernize(snap *Snapshot) (*ModernizeReport, error) {
	return runModernizeCore(snap)
}

// RegisterTopologyRules registers the built-in topology and cycle rules into reg.
func RegisterTopologyRules(reg *Registry) {
	registerTopologyRulesCore(reg)
}

// BuildDepGraphFromPackages computes DepGraph directly from preloaded go/packages.
func BuildDepGraphFromPackages(snap *Snapshot, cfg Config) DepGraph {
	return buildDepGraphFromPackagesCore(snap, cfg)
}

// BuildDepGraphFast computes DepGraph via `go list -json` for standalone `cse graph`.
func BuildDepGraphFast(root string, patterns []string, cfg Config) (DepGraph, error) {
	return buildDepGraphFastCore(root, patterns, cfg)
}

// SubsystemOfPackage maps relPkg to its owning subsystem basename via longest prefix in packageDocs.
func SubsystemOfPackage(relPkg string, packageDocs map[string]string) string {
	return subsystemOfPackageCore(relPkg, packageDocs)
}

// CheckTopology evaluates zero-CGO, banned deps, declarative DAG/isolation rules, and dead packages.
func CheckTopology(snap *Snapshot, graph DepGraph, cfg Config) []Finding {
	return checkTopologyCore(snap, graph, cfg)
}

// SortFindings sorts findings deterministically by file, line, rule, and message.
func SortFindings(fs []Finding) {
	sortFindingsCore(fs)
}

// NewRegistry creates a new rule and allow-tag registry.
func NewRegistry() *Registry {
	return newRegistryCore()
}

// ParseAllowComments extracts //cse:allow <tag> and //cse:allow-file <tags...> directives.
func ParseAllowComments(fset *token.FileSet, file *ast.File) AllowSet {
	return parseAllowCommentsCore(fset, file)
}

// RelPath formats file relative to root using forward slashes.
func RelPath(root, file string) string {
	return relPathCore(root, file)
}

// RelPkg strips modPrefix from pkgPath, returning "" for the module root itself.
func RelPkg(pkgPath, modPrefix string) string {
	return relPkgCore(pkgPath, modPrefix)
}

// IsPkgOrSub reports whether pkg equals prefix or lies under prefix/.
func IsPkgOrSub(pkg, prefix string) bool {
	return isPkgOrSubCore(pkg, prefix)
}
