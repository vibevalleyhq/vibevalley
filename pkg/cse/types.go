// Package cse implements VibeValley's Ring-0 Code Self-Examination engine:
// static dependency topology, cyclomatic/nesting complexity, blast radius and
// seam depth, domain lexicon fences, Go 1.27 syntax modernization, Markdown
// context budgets, and a unified high-water-mark metric ratchet.
package cse

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
)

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

func (f Finding) String() string {
	loc := f.Location()
	if f.Fix != "" {
		return fmt.Sprintf("[%s] %s: %s (fix: %s)", f.Rule, loc, f.Message, f.Fix)
	}
	return fmt.Sprintf("[%s] %s: %s", f.Rule, loc, f.Message)
}

// Location formats the most specific file:line or package identifier for f.
func (f Finding) Location() string {
	if f.File == "" {
		return f.Package
	}
	if f.Line > 0 {
		return fmt.Sprintf("%s:%d", f.File, f.Line)
	}
	return f.File
}

// SortFindings sorts findings deterministically by file, line, rule, and message.
func SortFindings(fs []Finding) {
	slices.SortFunc(fs, func(a, b Finding) int {
		if c := cmp.Compare(a.File, b.File); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Rule, b.Rule); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Package, b.Package); c != 0 {
			return c
		}
		return cmp.Compare(a.Message, b.Message)
	})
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

// NewRegistry creates a new rule and allow-tag registry.
func NewRegistry() *Registry {
	return &Registry{
		ruleIDs:   make(map[string]bool),
		allowTags: make(map[string]bool),
	}
}

// Register adds specs to r and automatically indexes any comma-separated AllowTag tokens.
func (r *Registry) Register(specs ...RuleSpec) {
	for _, s := range specs {
		if !r.ruleIDs[s.ID] {
			r.ruleIDs[s.ID] = true
			r.rules = append(r.rules, s)
		}
		if s.AllowTag == "" {
			continue
		}
		for raw := range strings.SplitSeq(s.AllowTag, ",") {
			tag := strings.TrimSpace(raw)
			if tag != "" && !strings.HasPrefix(tag, "<") {
				r.allowTags[tag] = true
			}
		}
	}
}

// IsKnownAllowTag reports whether tag is registered for //cse:allow or //cse:allow-file.
func (r *Registry) IsKnownAllowTag(tag string) bool {
	return r.allowTags[tag]
}

// AllowTags returns all registered //cse:allow tags in sorted order.
func (r *Registry) AllowTags() []string {
	out := make([]string, 0, len(r.allowTags))
	for tag := range r.allowTags {
		out = append(out, tag)
	}
	slices.Sort(out)
	return out
}

// Specs returns a copy of all registered rule specifications.
func (r *Registry) Specs() []RuleSpec {
	return slices.Clone(r.rules)
}

// BuildReport produces the declarative RulesReport for agent introspection.
func (r *Registry) BuildReport(cfg Config) RulesReport {
	return RulesReport{
		Config:    cfg,
		AllowTags: r.AllowTags(),
		Rules:     r.Specs(),
	}
}

// AllowSet holds parsed //cse:allow and //cse:allow-file directives for one Go file.
type AllowSet struct {
	FileAll      map[string]bool
	FileAllLines map[string]int
	ByLine       map[int]map[string]bool
}

// ParseAllowComments extracts //cse:allow <tag> and //cse:allow-file <tags...> directives.
func ParseAllowComments(fset *token.FileSet, file *ast.File) AllowSet {
	out := AllowSet{
		FileAll:      make(map[string]bool),
		FileAllLines: make(map[string]int),
		ByLine:       make(map[int]map[string]bool),
	}
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			parseOneAllowComment(fset, c, &out)
		}
	}
	return out
}

func parseOneAllowComment(fset *token.FileSet, c *ast.Comment, out *AllowSet) {
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(c.Text, "//"), "/*"))
	text = strings.TrimSpace(strings.TrimSuffix(text, "*/"))
	line := fset.Position(c.Pos()).Line
	if after, ok := strings.CutPrefix(text, "cse:allow-file "); ok {
		for tag := range strings.FieldsSeq(after) {
			out.FileAll[tag] = true
			if _, exists := out.FileAllLines[tag]; !exists {
				out.FileAllLines[tag] = line
			}
		}
		return
	}
	if after, ok := strings.CutPrefix(text, "cse:allow "); ok {
		fields := strings.Fields(after)
		if len(fields) == 0 {
			return
		}
		if out.ByLine[line] == nil {
			out.ByLine[line] = make(map[string]bool)
		}
		out.ByLine[line][fields[0]] = true
	}
}

// Allows reports whether tag is exempted at line (via file-wide, same-line, or preceding-line directive).
func (a AllowSet) Allows(line int, tag string) bool {
	if a.FileAll[tag] {
		return true
	}
	if m := a.ByLine[line]; m != nil && m[tag] {
		return true
	}
	if m := a.ByLine[line-1]; m != nil && m[tag] {
		return true
	}
	return false
}

// CheckUnknownTags returns unknown-allow-tag findings for any unregistered directive in a.
func (a AllowSet) CheckUnknownTags(reg *Registry, pkgPath, relFile string) []Finding {
	var out []Finding
	for tag, line := range a.FileAllLines {
		if !reg.IsKnownAllowTag(tag) {
			out = append(out, unknownTagFinding(pkgPath, relFile, line, "cse:allow-file", tag))
		}
	}
	for line, tags := range a.ByLine {
		for tag := range tags {
			if !reg.IsKnownAllowTag(tag) {
				out = append(out, unknownTagFinding(pkgPath, relFile, line, "cse:allow", tag))
			}
		}
	}
	return out
}

func unknownTagFinding(pkgPath, relFile string, line int, directive, tag string) Finding {
	return Finding{
		Rule:      "unknown-allow-tag",
		Dimension: DimRuntime,
		Package:   pkgPath,
		File:      relFile,
		Line:      line,
		Message:   fmt.Sprintf("unrecognized //%s tag %q", directive, tag),
		Fix:       "Run `go run ./cmd/cse rules --json` for valid allow tags or remove the stale directive.",
	}
}

// RelPath formats file relative to root using forward slashes.
func RelPath(root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(rel)
}

// RelPkg strips modPrefix from pkgPath, returning "" for the module root itself.
func RelPkg(pkgPath, modPrefix string) string {
	if modPrefix == "" {
		return pkgPath
	}
	if pkgPath == modPrefix {
		return ""
	}
	return strings.TrimPrefix(pkgPath, modPrefix+"/")
}

// IsPkgOrSub reports whether pkg equals prefix or lies under prefix/.
func IsPkgOrSub(pkg, prefix string) bool {
	trimmed := strings.TrimSuffix(prefix, "/")
	if trimmed == "" {
		return false
	}
	return pkg == trimmed || strings.HasPrefix(pkg, trimmed+"/")
}
