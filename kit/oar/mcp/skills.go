package mcp

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SkillURIScheme is the URI scheme for SEP-2640 Skills over MCP.
const SkillURIScheme = "skill://"

// SkillDef is the skill metadata entry returned by `skills/list`.
type SkillDef struct {
	URI         string   `json:"uri"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags,omitempty"`
	Files       []string `json:"files,omitempty"`
}

// SkillDocument is the full skill document returned by `skills/get`.
type SkillDocument struct {
	URI     string   `json:"uri"`
	Name    string   `json:"name"`
	Content string   `json:"content"`
	Files   []string `json:"files,omitempty"`
}

// SkillListParams carries optional parameters for `skills/list`.
type SkillListParams struct {
	Tag string `json:"tag,omitempty"`
}

// SkillGetParams carries parameters for `skills/get`.
type SkillGetParams struct {
	URI  string `json:"uri,omitempty"`
	Name string `json:"name,omitempty"`
	File string `json:"file,omitempty"`
}

// EmbeddedSkillEntry represents a `(relative_path, content)` pair for FromEmbeddedEntries.
type EmbeddedSkillEntry struct {
	Path    string
	Content string
}

type storedSkill struct {
	def     SkillDef
	content string
	files   map[string]string
}

// SkillCatalog is an in-memory catalog of SEP-2640 skills loaded from embedded
// assets or disk directories.
type SkillCatalog struct {
	// Keyed by canonical skill URI (`skill://<namespace>/<slug>` or `skill://<slug>`).
	skills     map[string]storedSkill
	namespaces []string
}

// NewSkillCatalog returns an empty SkillCatalog.
func NewSkillCatalog() *SkillCatalog {
	return &SkillCatalog{
		skills: make(map[string]storedSkill),
	}
}

// IsEmpty reports whether the catalog has no registered skills.
func (c *SkillCatalog) IsEmpty() bool {
	return c == nil || len(c.skills) == 0
}

// Len returns the number of registered skills.
func (c *SkillCatalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.skills)
}

// Merge merges entries from other into c, overwriting any skill with the same URI.
func (c *SkillCatalog) Merge(other *SkillCatalog) {
	if c == nil || other == nil {
		return
	}
	if c.skills == nil {
		c.skills = make(map[string]storedSkill, len(other.skills))
	}
	for uri, stored := range other.skills {
		if ns := extractNamespace(uri); ns != "" && !slices.Contains(c.namespaces, ns) {
			c.namespaces = append(c.namespaces, ns)
		}
		c.skills[uri] = cloneStoredSkill(stored)
	}
	slices.Sort(c.namespaces)
}

// IsSkillURI returns true when uri uses the `skill://` scheme.
func IsSkillURI(uri string) bool {
	return strings.HasPrefix(strings.TrimSpace(uri), SkillURIScheme)
}

// Register adds or replaces one skill directly in the catalog.
func (c *SkillCatalog) Register(def SkillDef, content string, fileContents map[string]string) {
	if c == nil {
		return
	}
	if c.skills == nil {
		c.skills = make(map[string]storedSkill)
	}
	files := make(map[string]string, len(fileContents)+1)
	for k, v := range fileContents {
		files[k] = v
	}
	if _, ok := files["SKILL.md"]; !ok {
		files["SKILL.md"] = content
	}
	if len(def.Files) == 0 {
		def.Files = sortedMapKeys(files)
	} else {
		def.Files = slices.Clone(def.Files)
		slices.Sort(def.Files)
		def.Files = slices.Compact(def.Files)
	}
	if len(def.Tags) > 0 {
		def.Tags = slices.Clone(def.Tags)
	}
	if ns := extractNamespace(def.URI); ns != "" && !slices.Contains(c.namespaces, ns) {
		c.namespaces = append(c.namespaces, ns)
		slices.Sort(c.namespaces)
	}
	c.skills[def.URI] = storedSkill{
		def:     def,
		content: content,
		files:   files,
	}
}

// FromEmbeddedEntries builds a skill catalog from embedded `(Path, Content)` entries.
//
// Expects entries organized as `<slug>/SKILL.md`, `<slug>/references/<file>.md`, etc.
// Each `<slug>` containing a `SKILL.md` becomes `skill://<namespace>/<slug>` (or
// `skill://<slug>` when namespace is empty).
func FromEmbeddedEntries(namespace string, entries []EmbeddedSkillEntry) *SkillCatalog {
	grouped := make(map[string]map[string]string)
	for _, entry := range entries {
		clean, ok := normalizeRelPath(entry.Path)
		if !ok {
			continue
		}
		slug, rel, found := strings.Cut(clean, "/")
		if !found || slug == "" || rel == "" {
			continue
		}
		bucket := grouped[slug]
		if bucket == nil {
			bucket = make(map[string]string)
			grouped[slug] = bucket
		}
		bucket[rel] = entry.Content
	}
	return fromGroupedFiles(namespace, grouped)
}

// FromDirectory loads a skill catalog from a directory where each immediate child
// directory containing a `SKILL.md` defines one skill.
func FromDirectory(namespace, root string) (*SkillCatalog, error) {
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return NewSkillCatalog(), nil
		}
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	grouped := make(map[string]map[string]string)
	for _, entry := range entries {
		childPath := filepath.Join(root, entry.Name())
		info, err := os.Stat(childPath)
		if err != nil || !info.IsDir() {
			continue
		}
		skillFile := filepath.Join(childPath, "SKILL.md")
		skillInfo, err := os.Stat(skillFile)
		if err != nil || !skillInfo.Mode().IsRegular() {
			continue
		}
		files := make(map[string]string)
		if err := collectDirFiles(childPath, childPath, files); err != nil {
			return nil, err
		}
		grouped[entry.Name()] = files
	}
	return fromGroupedFiles(namespace, grouped), nil
}

func fromGroupedFiles(namespace string, grouped map[string]map[string]string) *SkillCatalog {
	ns := strings.Trim(strings.TrimSpace(namespace), "/")
	catalog := NewSkillCatalog()
	slugs := make([]string, 0, len(grouped))
	for slug := range grouped {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)
	for _, slug := range slugs {
		files := grouped[slug]
		mainContent, ok := files["SKILL.md"]
		if !ok {
			continue
		}
		parsed := parseSkillMarkdown(mainContent)
		uri := SkillURIScheme + slug
		if ns != "" {
			uri = SkillURIScheme + ns + "/" + slug
		}
		name := parsed.name
		if name == "" {
			name = slug
		}
		description := parsed.description
		if description == "" {
			description = name
		}
		tags := parsed.tags
		if ns != "" && !slices.Contains(tags, ns) {
			tags = append([]string{ns}, tags...)
		}
		def := SkillDef{
			URI:         uri,
			Name:        name,
			Description: description,
			Tags:        tags,
			Files:       sortedMapKeys(files),
		}
		catalog.Register(def, mainContent, files)
	}
	return catalog
}

// List returns registered skills in URI order, optionally filtered by tag (case-insensitive).
func (c *SkillCatalog) List(tag string) []SkillDef {
	out := []SkillDef{}
	if c == nil || len(c.skills) == 0 {
		return out
	}
	filter := strings.TrimSpace(tag)
	for _, uri := range c.sortedURIs() {
		stored := c.skills[uri]
		if filter != "" && !hasTagFold(stored.def.Tags, filter) {
			continue
		}
		out = append(out, cloneSkillDef(stored.def))
	}
	return out
}

// Get fetches a skill document by full `skill://` URI (optionally including a sub-file
// path) or by skill name/slug, with an optional explicit file selector.
func (c *SkillCatalog) Get(uriOrName, file string) (SkillDocument, bool) {
	if c == nil || len(c.skills) == 0 {
		return SkillDocument{}, false
	}
	key := strings.TrimSpace(uriOrName)
	if key == "" {
		return SkillDocument{}, false
	}
	explicitFile := strings.TrimSpace(file)

	// 1. Direct skill URI lookup (exact or with sub-file path).
	if stored, uriSubfile, ok := c.resolveByURI(key); ok {
		chosen := explicitFile
		if chosen == "" {
			chosen = uriSubfile
		}
		return buildDocument(stored, chosen)
	}

	// 2. Lookup by skill name, `<namespace>/<slug>`, or `<slug>`.
	for _, uri := range c.sortedURIs() {
		stored := c.skills[uri]
		if stored.def.Name == key {
			return buildDocument(stored, explicitFile)
		}
		if withoutScheme, ok := strings.CutPrefix(stored.def.URI, SkillURIScheme); ok && withoutScheme == key {
			return buildDocument(stored, explicitFile)
		}
		if lastSegment(stored.def.URI) == key {
			return buildDocument(stored, explicitFile)
		}
	}
	return SkillDocument{}, false
}

// ReadResource reads a `skill://` URI as an MCP ResourceContent.
func (c *SkillCatalog) ReadResource(uri string) (ResourceContent, bool) {
	if c == nil || len(c.skills) == 0 {
		return ResourceContent{}, false
	}
	trimmed := strings.TrimSpace(uri)
	stored, subfile, ok := c.resolveByURI(trimmed)
	if !ok {
		return ResourceContent{}, false
	}
	if subfile == "" {
		return TextResourceContent(stored.def.URI, "text/markdown", stored.content), true
	}
	norm, ok := normalizeRelPath(subfile)
	if !ok {
		return ResourceContent{}, false
	}
	body, ok := stored.files[norm]
	if !ok {
		return ResourceContent{}, false
	}
	return TextResourceContent(stored.def.URI+"/"+norm, guessSkillMime(norm), body), true
}

// AsResources exposes registered skills as standard MCP ResourceDef entries for `resources/list`.
func (c *SkillCatalog) AsResources() []ResourceDef {
	out := []ResourceDef{}
	if c == nil || len(c.skills) == 0 {
		return out
	}
	for _, uri := range c.sortedURIs() {
		stored := c.skills[uri]
		out = append(out, ResourceDef{
			URI:         stored.def.URI,
			Name:        stored.def.Name,
			Description: stored.def.Description,
			MimeType:    "text/markdown",
		})
	}
	return out
}

// AsResourceTemplates exposes `skill://` URI templates for `resources/templates/list`.
func (c *SkillCatalog) AsResourceTemplates() []ResourceTemplateDef {
	if c.IsEmpty() {
		return []ResourceTemplateDef{}
	}
	if len(c.namespaces) == 0 {
		return []ResourceTemplateDef{
			{
				URITemplate: "skill://{name}",
				Name:        "Skill Guide",
				Description: "Read an MCP skill guide or one of its supporting files",
				MimeType:    "text/markdown",
			},
		}
	}
	return []ResourceTemplateDef{
		{
			URITemplate: "skill://{namespace}/{name}",
			Name:        "Skill Guide",
			Description: "Read an MCP skill guide by namespace and name",
			MimeType:    "text/markdown",
		},
		{
			URITemplate: "skill://{namespace}/{name}/{path}",
			Name:        "Skill Supporting File",
			Description: "Read a progressive-disclosure file inside an MCP skill directory",
			MimeType:    "text/markdown",
		},
	}
}

func (c *SkillCatalog) sortedURIs() []string {
	uris := make([]string, 0, len(c.skills))
	for uri := range c.skills {
		uris = append(uris, uri)
	}
	slices.Sort(uris)
	return uris
}

func (c *SkillCatalog) resolveByURI(uri string) (storedSkill, string, bool) {
	if !strings.HasPrefix(uri, SkillURIScheme) {
		return storedSkill{}, "", false
	}
	clean := strings.TrimRight(uri, "/")
	if exact, ok := c.skills[clean]; ok {
		return exact, "", true
	}
	// Match longest/reverse-ordered skill URI prefix followed by `/<subfile>`.
	uris := c.sortedURIs()
	for i := len(uris) - 1; i >= 0; i-- {
		baseURI := uris[i]
		after, ok := strings.CutPrefix(clean, baseURI)
		if !ok {
			continue
		}
		sub, ok := strings.CutPrefix(after, "/")
		if ok && sub != "" {
			return c.skills[baseURI], sub, true
		}
	}
	return storedSkill{}, "", false
}

func buildDocument(stored storedSkill, file string) (SkillDocument, bool) {
	if file == "" {
		return SkillDocument{
			URI:     stored.def.URI,
			Name:    stored.def.Name,
			Content: stored.content,
			Files:   slices.Clone(stored.def.Files),
		}, true
	}
	norm, ok := normalizeRelPath(file)
	if !ok {
		return SkillDocument{}, false
	}
	body, ok := stored.files[norm]
	if !ok {
		return SkillDocument{}, false
	}
	return SkillDocument{
		URI:     stored.def.URI + "/" + norm,
		Name:    stored.def.Name,
		Content: body,
		Files:   slices.Clone(stored.def.Files),
	}, true
}

func extractNamespace(uri string) string {
	rest, ok := strings.CutPrefix(uri, SkillURIScheme)
	if !ok {
		return ""
	}
	ns, _, found := strings.Cut(rest, "/")
	if !found || ns == "" {
		return ""
	}
	return ns
}

func normalizeRelPath(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, `\`) || strings.ContainsRune(trimmed, '\x00') {
		return "", false
	}
	parts := make([]string, 0, 4)
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", false
		}
		parts = append(parts, seg)
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "/"), true
}

func guessSkillMime(relPath string) string {
	lower := strings.ToLower(relPath)
	switch {
	case strings.HasSuffix(lower, ".md"), strings.HasSuffix(lower, ".markdown"):
		return "text/markdown"
	case strings.HasSuffix(lower, ".json"):
		return "application/json"
	case strings.HasSuffix(lower, ".yaml"), strings.HasSuffix(lower, ".yml"):
		return "text/yaml"
	default:
		return "text/plain"
	}
}

func collectDirFiles(root, dir string, out map[string]string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		if info.IsDir() {
			if err := collectDirFiles(root, path, out); err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			continue
		}
		norm, ok := normalizeRelPath(filepath.ToSlash(rel))
		if !ok {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil || !utf8.Valid(raw) {
			continue
		}
		out[norm] = string(raw)
	}
	return nil
}

func hasTagFold(tags []string, wanted string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, wanted) {
			return true
		}
	}
	return false
}

func lastSegment(s string) string {
	if idx := strings.LastIndexByte(s, '/'); idx >= 0 {
		return s[idx+1:]
	}
	return s
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func cloneSkillDef(d SkillDef) SkillDef {
	d.Tags = slices.Clone(d.Tags)
	d.Files = slices.Clone(d.Files)
	return d
}

func cloneStoredSkill(s storedSkill) storedSkill {
	files := make(map[string]string, len(s.files))
	for k, v := range s.files {
		files[k] = v
	}
	return storedSkill{
		def:     cloneSkillDef(s.def),
		content: s.content,
		files:   files,
	}
}

type parsedSkillMeta struct {
	name        string
	description string
	tags        []string
}

// parseSkillMarkdown parses optional YAML frontmatter (`name`, `description`, `tags`)
// or falls back to the first Markdown heading / paragraph.
func parseSkillMarkdown(raw string) parsedSkillMeta {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	var meta parsedSkillMeta

	body := normalized
	if afterOpen, ok := strings.CutPrefix(normalized, "---\n"); ok {
		if endIdx := strings.Index(afterOpen, "\n---\n"); endIdx >= 0 {
			fm := afterOpen[:endIdx]
			parseFrontmatter(fm, &meta)
			body = afterOpen[endIdx+5:]
		} else if fm, ok := strings.CutSuffix(afterOpen, "\n---"); ok {
			parseFrontmatter(fm, &meta)
			body = ""
		}
	}

	if meta.description == "" {
		for _, line := range strings.Split(body, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if heading, ok := strings.CutPrefix(trimmed, "#"); ok {
				text := strings.TrimSpace(strings.TrimLeft(heading, "#"))
				if text != "" {
					meta.description = text
					break
				}
			} else {
				meta.description = trimmed
				break
			}
		}
	}

	return meta
}

func stripUnquotedComment(raw string) string {
	var quote rune
	escaped := false
	prevSpace := true
	for idx, ch := range raw {
		if quote != 0 {
			if quote == '"' {
				if escaped {
					escaped = false
				} else if ch == '\\' {
					escaped = true
				} else if ch == '"' {
					quote = 0
				}
			} else if ch == '\'' {
				quote = 0
			}
			prevSpace = false
			continue
		}
		switch {
		case ch == '"' || ch == '\'':
			quote = ch
			prevSpace = false
		case ch == '#' && prevSpace:
			return strings.TrimRightFunc(raw[:idx], unicode.IsSpace)
		default:
			prevSpace = unicode.IsSpace(ch)
		}
	}
	return strings.TrimRightFunc(raw, unicode.IsSpace)
}

func unquoteYAMLScalar(raw string) string {
	trimmed := strings.TrimSpace(stripUnquotedComment(strings.TrimSpace(raw)))
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		inner := trimmed[1 : len(trimmed)-1]
		var out strings.Builder
		out.Grow(len(inner))
		runes := []rune(inner)
		for i := 0; i < len(runes); i++ {
			if runes[i] == '\\' {
				if i+1 < len(runes) {
					i++
					switch runes[i] {
					case '"':
						out.WriteRune('"')
					case '\\':
						out.WriteRune('\\')
					case 'n':
						out.WriteRune('\n')
					case 't':
						out.WriteRune('\t')
					case 'r':
						out.WriteRune('\r')
					default:
						out.WriteRune('\\')
						out.WriteRune(runes[i])
					}
				} else {
					out.WriteRune('\\')
				}
			} else {
				out.WriteRune(runes[i])
			}
		}
		return out.String()
	}
	if len(trimmed) >= 2 && trimmed[0] == '\'' && trimmed[len(trimmed)-1] == '\'' {
		inner := trimmed[1 : len(trimmed)-1]
		return strings.ReplaceAll(inner, "''", "'")
	}
	return trimmed
}

func parseFlowList(inner string) []string {
	var items []string
	start := 0
	var quote rune
	escaped := false

	for idx, ch := range inner {
		if quote != 0 {
			if quote == '"' {
				if escaped {
					escaped = false
				} else if ch == '\\' {
					escaped = true
				} else if ch == '"' {
					quote = 0
				}
			} else if ch == '\'' {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case ',':
			if clean := unquoteYAMLScalar(inner[start:idx]); clean != "" {
				items = append(items, clean)
			}
			start = idx + 1
		}
	}
	if clean := unquoteYAMLScalar(inner[start:]); clean != "" {
		items = append(items, clean)
	}
	return items
}

func parseFrontmatter(fm string, meta *parsedSkillMeta) {
	activeListKey := ""

	for _, line := range strings.Split(fm, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if rest, ok := strings.CutPrefix(trimmed, "-"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			if activeListKey == "tags" {
				if item := unquoteYAMLScalar(rest); item != "" {
					meta.tags = append(meta.tags, item)
				}
			}
			continue
		}

		if (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) && activeListKey != "" {
			if !strings.Contains(trimmed, ":") {
				continue
			}
		}
		activeListKey = ""

		rawKey, rawVal, found := strings.Cut(trimmed, ":")
		if !found {
			continue
		}
		key := strings.TrimSpace(rawKey)
		valNoComment := strings.TrimSpace(stripUnquotedComment(strings.TrimSpace(rawVal)))

		switch key {
		case "name":
			if clean := unquoteYAMLScalar(valNoComment); clean != "" {
				meta.name = clean
			}
		case "description":
			if clean := unquoteYAMLScalar(valNoComment); clean != "" {
				meta.description = clean
			}
		case "tags":
			if valNoComment == "" {
				activeListKey = "tags"
			} else if len(valNoComment) >= 2 && valNoComment[0] == '[' && valNoComment[len(valNoComment)-1] == ']' {
				meta.tags = append(meta.tags, parseFlowList(valNoComment[1:len(valNoComment)-1])...)
			} else if clean := unquoteYAMLScalar(valNoComment); clean != "" {
				meta.tags = append(meta.tags, clean)
			}
		}
	}
}
