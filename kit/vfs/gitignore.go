package vfs

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

type ignoreRule struct {
	baseRel  string // '/'-separated relative path from repo/walk root to dir containing this rule ("" = root)
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
	hasSlash bool
}

type ignoreStack struct {
	parent *ignoreStack
	rules  []ignoreRule
}

type ignoreMatch uint8

const (
	ignoreNone ignoreMatch = iota
	ignoreExcluded
	ignoreIncluded
)

// match evaluates rules from bottom (most specific) to top (least specific),
// matching gitignore last-rule-wins semantics.
func (s *ignoreStack) match(relSlash string, isDir bool) ignoreMatch {
	for cur := s; cur != nil; cur = cur.parent {
		for i := len(cur.rules) - 1; i >= 0; i-- {
			r := cur.rules[i]
			if r.matches(relSlash, isDir) {
				if r.negated {
					return ignoreIncluded
				}
				return ignoreExcluded
			}
		}
	}
	return ignoreNone
}

func (s *ignoreStack) isIgnored(relSlash string, isDir bool) bool {
	return s.match(relSlash, isDir) == ignoreExcluded
}

// isIgnoredOrParent checks relSlash and every ancestor directory component.
func (s *ignoreStack) isIgnoredOrParent(relSlash string, isDir bool) bool {
	if s == nil || relSlash == "" {
		return false
	}
	// Check ancestor directories first.
	for i := 0; i < len(relSlash); i++ {
		if relSlash[i] == '/' {
			if s.isIgnored(relSlash[:i], true) {
				return true
			}
		}
	}
	return s.isIgnored(relSlash, isDir)
}

func (r ignoreRule) matches(relSlash string, isDir bool) bool {
	if r.dirOnly && !isDir {
		return false
	}
	target := relSlash
	if r.baseRel != "" {
		prefix := r.baseRel + "/"
		if !strings.HasPrefix(relSlash, prefix) {
			return false
		}
		target = relSlash[len(prefix):]
	}
	if target == "" {
		return false
	}
	if !r.hasSlash && !r.anchored {
		// Basename-only pattern matches the final path component.
		base := target
		if idx := strings.LastIndexByte(target, '/'); idx >= 0 {
			base = target[idx+1:]
		}
		return globMatch(r.pattern, base)
	}
	return globMatch(r.pattern, target)
}

// globMatch matches a gitignore glob pattern (supporting *, ?, [...], **, and \)
// against a '/'-separated path.
func globMatch(pat, name string) bool {
	return globMatchAt(pat, 0, name, 0)
}

func globMatchAt(pat string, pi int, name string, ni int) bool {
	for pi < len(pat) {
		// Handle **
		if pi+1 < len(pat) && pat[pi] == '*' && pat[pi+1] == '*' {
			// Skip consecutive stars.
			next := pi + 2
			for next < len(pat) && pat[next] == '*' {
				next++
			}
			// "**/..." can match zero directories.
			if next < len(pat) && pat[next] == '/' {
				if globMatchAt(pat, next+1, name, ni) {
					return true
				}
				// Or advance one path segment and retry.
				if slash := strings.IndexByte(name[ni:], '/'); slash >= 0 {
					return globMatchAt(pat, pi, name, ni+slash+1)
				}
				return false
			}
			// Trailing "**" matches everything remaining.
			if next == len(pat) {
				return true
			}
			// General "**" matches any number of characters including '/'.
			for k := ni; k <= len(name); k++ {
				if globMatchAt(pat, next, name, k) {
					return true
				}
			}
			return false
		}

		switch pat[pi] {
		case '*':
			pi++
			// Single '*' matches any characters except '/'.
			for k := ni; k <= len(name); k++ {
				if k > ni && name[k-1] == '/' {
					break
				}
				if globMatchAt(pat, pi, name, k) {
					return true
				}
			}
			return false
		case '?':
			if ni >= len(name) || name[ni] == '/' {
				return false
			}
			pi++
			ni++
		case '[':
			if ni >= len(name) || name[ni] == '/' {
				return false
			}
			ok, nextPi := matchCharClass(pat, pi+1, name[ni])
			if !ok {
				return false
			}
			pi = nextPi
			ni++
		case '\\':
			pi++
			if pi >= len(pat) {
				return false
			}
			if ni >= len(name) || pat[pi] != name[ni] {
				return false
			}
			pi++
			ni++
		default:
			if ni >= len(name) || pat[pi] != name[ni] {
				return false
			}
			pi++
			ni++
		}
	}
	return ni == len(name)
}

func matchCharClass(pat string, pi int, ch byte) (bool, int) {
	if pi >= len(pat) {
		return false, pi
	}
	negated := false
	if pat[pi] == '!' || pat[pi] == '^' {
		negated = true
		pi++
	}
	matched := false
	first := true
	for pi < len(pat) {
		if pat[pi] == ']' && !first {
			if negated {
				return !matched, pi + 1
			}
			return matched, pi + 1
		}
		first = false
		lo := pat[pi]
		if lo == '\\' && pi+1 < len(pat) {
			pi++
			lo = pat[pi]
		}
		if pi+2 < len(pat) && pat[pi+1] == '-' && pat[pi+2] != ']' {
			pi += 2
			hi := pat[pi]
			if hi == '\\' && pi+1 < len(pat) {
				pi++
				hi = pat[pi]
			}
			if ch >= lo && ch <= hi {
				matched = true
			}
			pi++
		} else {
			if ch == lo {
				matched = true
			}
			pi++
		}
	}
	return false, pi
}

func parseGitignoreFile(path, baseRel string) []ignoreRule {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var rules []ignoreRule
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if rule, ok := parseGitignoreLine(line, baseRel); ok {
			rules = append(rules, rule)
		}
	}
	return rules
}

func parseGitignoreLine(line, baseRel string) (ignoreRule, bool) {
	// Trim unescaped trailing spaces.
	for len(line) > 0 && line[len(line)-1] == ' ' {
		if len(line) >= 2 && line[len(line)-2] == '\\' {
			line = line[:len(line)-2] + " "
			break
		}
		line = line[:len(line)-1]
	}
	if line == "" || strings.HasPrefix(line, "#") {
		return ignoreRule{}, false
	}

	negated := false
	if strings.HasPrefix(line, "!") {
		negated = true
		line = line[1:]
	} else if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
		line = line[1:]
	}
	if line == "" {
		return ignoreRule{}, false
	}

	dirOnly := false
	if strings.HasSuffix(line, "/") {
		dirOnly = true
		line = strings.TrimRight(line, "/")
	}
	if line == "" {
		return ignoreRule{}, false
	}

	anchored := false
	if strings.HasPrefix(line, "/") {
		anchored = true
		line = strings.TrimLeft(line, "/")
	}
	if line == "" {
		return ignoreRule{}, false
	}
	hasSlash := strings.Contains(line, "/")
	if hasSlash {
		anchored = true
	}

	return ignoreRule{
		baseRel:  baseRel,
		pattern:  line,
		negated:  negated,
		dirOnly:  dirOnly,
		anchored: anchored,
		hasSlash: hasSlash,
	}, true
}

func loadGlobalExcludesRules() []ignoreRule {
	if p := globalExcludesPath(); p != "" {
		return parseGitignoreFile(p, "")
	}
	return nil
}

func globalExcludesPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	// Check ~/.gitconfig for core.excludesfile.
	if p := readGitconfigExcludesFile(filepath.Join(home, ".gitconfig"), home); p != "" {
		return p
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		cand := filepath.Join(xdg, "git", "ignore")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	cand := filepath.Join(home, ".config", "git", "ignore")
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return ""
}

func readGitconfigExcludesFile(cfgPath, home string) string {
	f, err := os.Open(cfgPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	inCore := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			inCore = sec == "core"
			continue
		}
		if inCore {
			k, v, ok := strings.Cut(line, "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "excludesfile") {
				val := strings.Trim(strings.TrimSpace(v), `"'`)
				if strings.HasPrefix(val, "~/") {
					val = filepath.Join(home, val[2:])
				}
				return val
			}
		}
	}
	return ""
}

// buildInitialIgnoreStack collects global excludes, enclosing repo .git/info/exclude,
// and parent .gitignore files from the enclosing repo root (or root itself) down to dir.
func buildInitialIgnoreStack(root, dir string) (*ignoreStack, string) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = root
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}

	// Find enclosing git repo root if any (walk up from absDir).
	baseAnchor := absRoot
	if rel, err := filepath.Rel(absRoot, absDir); err != nil || strings.HasPrefix(rel, "..") {
		baseAnchor = absDir
	}
	gitRoot := findEnclosingGitRoot(absDir)
	if gitRoot != "" {
		// Prefer gitRoot if it is an ancestor of baseAnchor.
		if rel, err := filepath.Rel(gitRoot, baseAnchor); err == nil && !strings.HasPrefix(rel, "..") {
			baseAnchor = gitRoot
		}
	}

	var stack *ignoreStack
	if global := loadGlobalExcludesRules(); len(global) > 0 {
		stack = &ignoreStack{parent: stack, rules: global}
	}
	if gitRoot != "" {
		gitDir := resolveGitDir(gitRoot)
		if gitDir != "" {
			if excl := parseGitignoreFile(filepath.Join(gitDir, "info", "exclude"), ""); len(excl) > 0 {
				stack = &ignoreStack{parent: stack, rules: excl}
			}
		}
	}

	// Collect .gitignore from every directory from baseAnchor down to absDir (inclusive).
	relToDir, err := filepath.Rel(baseAnchor, absDir)
	if err != nil || strings.HasPrefix(relToDir, "..") {
		if rules := parseGitignoreFile(filepath.Join(absDir, ".gitignore"), ""); len(rules) > 0 {
			stack = &ignoreStack{parent: stack, rules: rules}
		}
		return stack, absDir
	}

	cur := baseAnchor
	if rules := parseGitignoreFile(filepath.Join(cur, ".gitignore"), ""); len(rules) > 0 {
		stack = &ignoreStack{parent: stack, rules: rules}
	}
	if relToDir != "." {
		parts := strings.Split(filepath.ToSlash(relToDir), "/")
		var relPrefix strings.Builder
		for _, part := range parts {
			if part == "" || part == "." {
				continue
			}
			cur = filepath.Join(cur, part)
			if relPrefix.Len() > 0 {
				relPrefix.WriteByte('/')
			}
			relPrefix.WriteString(part)
			if rules := parseGitignoreFile(filepath.Join(cur, ".gitignore"), relPrefix.String()); len(rules) > 0 {
				stack = &ignoreStack{parent: stack, rules: rules}
			}
		}
	}
	return stack, baseAnchor
}

func findEnclosingGitRoot(dir string) string {
	cur := dir
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func resolveGitDir(repoRoot string) string {
	dotGit := filepath.Join(repoRoot, ".git")
	st, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}
	if st.IsDir() {
		return dotGit
	}
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:"); ok {
			target := strings.TrimSpace(rest)
			if !filepath.IsAbs(target) {
				target = filepath.Join(repoRoot, target)
			}
			return filepath.Clean(target)
		}
	}
	return ""
}
