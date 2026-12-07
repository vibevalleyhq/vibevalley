package core

import (
	"fmt"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// SidebarWorktreeInput is a minimal git worktree descriptor passed from the workspace rail / git panel.
type SidebarWorktreeInput struct {
	Path   string
	Branch *string
	Main   bool
}

// SidebarProjectInput is a minimal host rail project descriptor.
type SidebarProjectInput struct {
	Id        uint32
	Name      string
	Path      string
	MainRoot  *string
	Branch    *string
	Worktrees []SidebarWorktreeInput // nil means absent (None); non-nil means present (Some)
}

// SidebarWorktreeGroup is one projected worktree or session group under a SidebarRepoNode.
type SidebarWorktreeGroup struct {
	Id             string
	Label          string
	Branch         *string
	Path           string
	IsMain         bool
	Active         bool
	SessionAgent   *string
	SessionRunning bool
	AgentName      *string
	IssueLabel     *string
	ShortHash      *string
}

// SidebarRepoNode is one projected top-level repository node in the workspace sidebar.
type SidebarRepoNode struct {
	ProjectId  *uint32
	Name       string
	Path       string
	Branch     *string
	Active     bool
	Groups     []SidebarWorktreeGroup
	VibeValley bool
}

// SidebarRepoPair pairs a repository basename and its filesystem path for disambiguation.
type SidebarRepoPair struct {
	Name string
	Path string
}

// normSidebarPath normalizes a filesystem path by stripping trailing slashes while preserving "/".
func normSidebarPath(p string) string {
	if p == "" {
		return ""
	}
	trimmed := strings.TrimRight(p, "/")
	if trimmed == "" {
		return "/"
	}
	return trimmed
}

func isASCIIHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// worktreeShortHash extracts an up-to-8-char hex short hash from a `worktree-agent-<hex6+>` branch or path segment.
func worktreeShortHash(branchOrPath string) *string {
	const prefix = "worktree-agent-"
	for _, seg := range strings.Split(branchOrPath, "/") {
		if len(seg) >= len(prefix)+6 && strings.EqualFold(seg[:len(prefix)], prefix) {
			rest := seg[len(prefix):]
			hexLen := 0
			for hexLen < len(rest) && isASCIIHexDigit(rest[hexLen]) {
				hexLen++
			}
			if hexLen >= 6 {
				if hexLen > 8 {
					hexLen = 8
				}
				h := rest[:hexLen]
				return &h
			}
		}
	}
	return nil
}

func splitNonEmptySlash(p string) []string {
	raw := strings.Split(p, "/")
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// DisambiguateRepoPaths computes parent (or `grandparent/parent`) path hints for repositories that share the same basename.
func DisambiguateRepoPaths(repos []SidebarRepoPair) map[string]string {
	byName := make(map[string][]string)
	for _, r := range repos {
		byName[r.Name] = append(byName[r.Name], r.Path)
	}
	result := make(map[string]string)
	for _, paths := range byName {
		if len(paths) < 2 {
			continue
		}
		parents := make([]string, len(paths))
		parentCounts := make(map[string]int, len(paths))
		for i, p := range paths {
			segs := splitNonEmptySlash(p)
			if len(segs) >= 2 {
				parents[i] = segs[len(segs)-2]
			} else {
				parents[i] = p
			}
			parentCounts[parents[i]]++
		}
		for i, path := range paths {
			parent := parents[i]
			if parentCounts[parent] > 1 {
				segs := splitNonEmptySlash(path)
				if len(segs) >= 3 {
					result[path] = segs[len(segs)-3] + "/" + segs[len(segs)-2]
				} else {
					result[path] = parent
				}
			} else {
				result[path] = parent
			}
		}
	}
	return result
}

func sidebarBelongsTo(
	rootPath string,
	repoPathByName map[string]string,
	seenRoots map[string]bool,
	worktreeOwnerByPath map[string]string,
	repo *string,
	cwd *string,
) bool {
	dir := ""
	if cwd != nil {
		dir = normSidebarPath(*cwd)
	}
	if dir != "" {
		if dir == rootPath {
			return true
		}
		if seenRoots[dir] {
			return false
		}
		if owner, ok := worktreeOwnerByPath[dir]; ok {
			return owner == rootPath
		}
		if strings.HasPrefix(dir, rootPath) && len(dir) > len(rootPath) && dir[len(rootPath)] == '/' {
			for other := range seenRoots {
				if other != rootPath &&
					strings.HasPrefix(other, rootPath) && len(other) > len(rootPath) && other[len(rootPath)] == '/' &&
					(dir == other || (strings.HasPrefix(dir, other) && len(dir) > len(other) && dir[len(other)] == '/')) {
					return false
				}
			}
			return true
		}
	}
	if repo != nil {
		if p, ok := repoPathByName[*repo]; ok && p == rootPath {
			return true
		}
	}
	return false
}

func asciiLower(s string) string {
	b := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
}

func lastPathSegment(p, fallback string) string {
	idx := strings.LastIndexByte(p, '/')
	if idx >= 0 && idx+1 < len(p) {
		return p[idx+1:]
	}
	if idx < 0 && p != "" {
		return p
	}
	return fallback
}

func cloneStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// ProjectSidebarTree projects the workspace sidebar repository & worktree tree from host projects,
// registered repos, active sessions, issues, and git worktrees.
func ProjectSidebarTree(
	projects []SidebarProjectInput,
	vvRepos []protocol.RepoSummary,
	sessions []protocol.SessionView,
	issues []protocol.Issue,
	gitWorktrees []SidebarWorktreeInput,
	activePath string,
) []SidebarRepoNode {
	byPath := make(map[string]*SidebarProjectInput, len(projects))
	for idx := range projects {
		proj := &projects[idx]
		byPath[normSidebarPath(proj.Path)] = proj
	}

	worktreePaths := make(map[string]bool)
	worktreeOwnerByPath := make(map[string]string)
	for idx := range projects {
		proj := &projects[idx]
		projPath := normSidebarPath(proj.Path)
		mainPath := projPath
		if proj.MainRoot != nil {
			if nm := normSidebarPath(*proj.MainRoot); nm != "" {
				mainPath = nm
			}
		}
		for _, w := range proj.Worktrees {
			if !w.Main && w.Path != "" {
				wp := normSidebarPath(w.Path)
				worktreePaths[wp] = true
				if mainPath != "" {
					worktreeOwnerByPath[wp] = mainPath
				}
			}
		}
		if proj.MainRoot != nil {
			nmr := normSidebarPath(*proj.MainRoot)
			if nmr != "" && nmr != projPath {
				worktreePaths[projPath] = true
				worktreeOwnerByPath[projPath] = nmr
			}
		}
	}

	vvPaths := make(map[string]bool, len(vvRepos))
	repoPathByName := make(map[string]string, len(vvRepos))
	vvNameByPath := make(map[string]string, len(vvRepos))
	vvBranchByPath := make(map[string]string, len(vvRepos))
	for _, r := range vvRepos {
		rp := normSidebarPath(r.Path)
		if rp == "" {
			continue
		}
		vvPaths[rp] = true
		repoPathByName[r.Name] = rp
		vvNameByPath[rp] = r.Name
		if r.Branch != nil {
			if b := strings.TrimSpace(*r.Branch); b != "" {
				vvBranchByPath[rp] = b
			}
		}
	}

	type rootEntry struct {
		name string
		path string
	}
	roots := make([]rootEntry, 0, len(projects)+len(vvRepos))
	seenRoots := make(map[string]bool)

	for idx := range projects {
		proj := &projects[idx]
		hasMainRoot := proj.MainRoot != nil && *proj.MainRoot != ""
		var mainPath string
		if hasMainRoot {
			mainPath = normSidebarPath(*proj.MainRoot)
		} else {
			mainPath = normSidebarPath(proj.Path)
		}
		if mainPath == "" || seenRoots[mainPath] {
			continue
		}
		if !hasMainRoot && worktreePaths[mainPath] {
			continue
		}
		name, ok := vvNameByPath[mainPath]
		if !ok {
			name = lastPathSegment(mainPath, proj.Name)
		}
		seenRoots[mainPath] = true
		roots = append(roots, rootEntry{name: name, path: mainPath})
	}

	for _, r := range vvRepos {
		rp := normSidebarPath(r.Path)
		if rp != "" && !seenRoots[rp] {
			seenRoots[rp] = true
			roots = append(roots, rootEntry{name: r.Name, path: rp})
		}
	}

	// Keep project order strictly stable regardless of whether a repo has been clicked/opened or auto-mounted.
	sort.Slice(roots, func(i, j int) bool {
		la, lb := asciiLower(roots[i].name), asciiLower(roots[j].name)
		if la != lb {
			return la < lb
		}
		if roots[i].name != roots[j].name {
			return roots[i].name < roots[j].name
		}
		return roots[i].path < roots[j].path
	})

	issueMap := make(map[string]*protocol.Issue, len(issues))
	for idx := range issues {
		issueMap[issues[idx].Id] = &issues[idx]
	}

	out := make([]SidebarRepoNode, 0, len(roots))
	for _, root := range roots {
		rootName, rootPath := root.name, root.path
		mainProj := byPath[rootPath]

		var mainSession *protocol.SessionView
		for idx := range sessions {
			s := &sessions[idx]
			if s.FreeUser || s.Orchestrator || s.Phase.Tag == protocol.PhaseKindClosed {
				continue
			}
			if !sidebarBelongsTo(rootPath, repoPathByName, seenRoots, worktreeOwnerByPath, s.Repo, s.Cwd) {
				continue
			}
			cwd := ""
			if s.Cwd != nil {
				cwd = normSidebarPath(*s.Cwd)
			}
			if cwd == "" || cwd == rootPath {
				mainSession = s
				break
			}
		}

		var resolvedBranch *string
		if mainProj != nil && mainProj.Branch != nil {
			if b := strings.TrimSpace(*mainProj.Branch); b != "" {
				resolvedBranch = &b
			}
		}
		if resolvedBranch == nil {
			if b, ok := vvBranchByPath[rootPath]; ok {
				cp := b
				resolvedBranch = &cp
			}
		}

		defaultLabel := "main"
		if resolvedBranch != nil {
			defaultLabel = *resolvedBranch
		}
		var mainSessionAgent *string
		mainSessionRunning := false
		if mainSession != nil {
			rt := mainSession.Runtime
			mainSessionAgent = &rt
			mainSessionRunning = mainSession.Phase.Tag == protocol.PhaseKindWorking
		}

		defaultGroup := SidebarWorktreeGroup{
			Id:             "main:" + rootPath,
			Label:          defaultLabel,
			Branch:         cloneStrPtr(resolvedBranch),
			Path:           rootPath,
			IsMain:         true,
			Active:         activePath == rootPath,
			SessionAgent:   mainSessionAgent,
			SessionRunning: mainSessionRunning,
		}

		extraGroups := make([]SidebarWorktreeGroup, 0)
		seenGroupPaths := map[string]bool{rootPath: true}

		sessionByPath := make(map[string]*protocol.SessionView)
		for idx := range sessions {
			s := &sessions[idx]
			if !sidebarBelongsTo(rootPath, repoPathByName, seenRoots, worktreeOwnerByPath, s.Repo, s.Cwd) {
				continue
			}
			wp := ""
			if s.Cwd != nil {
				wp = normSidebarPath(*s.Cwd)
			}
			if wp == "" || wp == rootPath {
				continue
			}
			prev, exists := sessionByPath[wp]
			if !exists || (prev.Phase.Tag == protocol.PhaseKindClosed && s.Phase.Tag != protocol.PhaseKindClosed) {
				sessionByPath[wp] = s
			}
		}

		for idx := range sessions {
			s := &sessions[idx]
			if s.Phase.Tag == protocol.PhaseKindClosed ||
				!sidebarBelongsTo(rootPath, repoPathByName, seenRoots, worktreeOwnerByPath, s.Repo, s.Cwd) {
				continue
			}
			wp := ""
			if s.Cwd != nil {
				wp = normSidebarPath(*s.Cwd)
			}
			if wp == "" || seenGroupPaths[wp] || seenRoots[wp] {
				continue
			}
			seenGroupPaths[wp] = true
			wtProj := byPath[wp]
			var iss *protocol.Issue
			if s.Issue != nil {
				iss = issueMap[*s.Issue]
			}
			var branch *string
			if wtProj != nil {
				branch = cloneStrPtr(wtProj.Branch)
			}
			var issueLabel *string
			if iss != nil {
				il := fmt.Sprintf("#%d %s", iss.Number, iss.Title)
				issueLabel = &il
			}
			var agentName *string
			if s.Name != "" {
				an := s.Name
				agentName = &an
			}
			var shortHash *string
			if branch != nil {
				shortHash = worktreeShortHash(*branch)
			}
			if shortHash == nil {
				shortHash = worktreeShortHash(wp)
			}
			var label string
			switch {
			case agentName != nil && issueLabel != nil:
				label = *agentName + " · " + *issueLabel
			case issueLabel != nil:
				label = *issueLabel
			case branch != nil:
				label = *branch
			case s.Brief != "":
				label = s.Brief
			case agentName != nil:
				label = *agentName
			default:
				label = wp
			}
			rt := s.Runtime
			extraGroups = append(extraGroups, SidebarWorktreeGroup{
				Id:             "session:" + s.Id,
				Label:          label,
				Branch:         branch,
				Path:           wp,
				IsMain:         false,
				Active:         activePath == wp,
				SessionAgent:   &rt,
				SessionRunning: s.Phase.Tag == protocol.PhaseKindWorking,
				AgentName:      agentName,
				IssueLabel:     issueLabel,
				ShortHash:      shortHash,
			})
		}

		var knownWorktrees []SidebarWorktreeInput
		if mainProj != nil && mainProj.Worktrees != nil {
			knownWorktrees = mainProj.Worktrees
		} else if activePath == rootPath && gitWorktrees != nil {
			knownWorktrees = gitWorktrees
		}
		for _, w := range knownWorktrees {
			wp := normSidebarPath(w.Path)
			if w.Main || wp == "" || seenGroupPaths[wp] {
				continue
			}
			seenGroupPaths[wp] = true
			folder := lastPathSegment(wp, wp)
			matchedSession := sessionByPath[wp]
			var iss *protocol.Issue
			if matchedSession != nil && matchedSession.Issue != nil {
				iss = issueMap[*matchedSession.Issue]
			}
			var issueLabel *string
			if iss != nil {
				il := fmt.Sprintf("#%d %s", iss.Number, iss.Title)
				issueLabel = &il
			}
			var agentName *string
			if matchedSession != nil && matchedSession.Name != "" {
				an := matchedSession.Name
				agentName = &an
			}
			var shortHash *string
			if w.Branch != nil {
				shortHash = worktreeShortHash(*w.Branch)
			}
			if shortHash == nil {
				shortHash = worktreeShortHash(folder)
			}
			var label string
			switch {
			case agentName != nil && issueLabel != nil:
				label = *agentName + " · " + *issueLabel
			case issueLabel != nil:
				label = *issueLabel
			case agentName != nil:
				label = *agentName
			case w.Branch != nil:
				label = *w.Branch
			default:
				label = folder
			}
			var sessionAgent *string
			sessionRunning := false
			if matchedSession != nil {
				rt := matchedSession.Runtime
				sessionAgent = &rt
				sessionRunning = matchedSession.Phase.Tag == protocol.PhaseKindWorking
			}
			extraGroups = append(extraGroups, SidebarWorktreeGroup{
				Id:             "wt:" + wp,
				Label:          label,
				Branch:         cloneStrPtr(w.Branch),
				Path:           wp,
				IsMain:         false,
				Active:         activePath == wp,
				SessionAgent:   sessionAgent,
				SessionRunning: sessionRunning,
				AgentName:      agentName,
				IssueLabel:     issueLabel,
				ShortHash:      shortHash,
			})
		}

		for idx := range projects {
			proj := &projects[idx]
			pp := normSidebarPath(proj.Path)
			if proj.MainRoot != nil && normSidebarPath(*proj.MainRoot) == rootPath && !seenGroupPaths[pp] {
				seenGroupPaths[pp] = true
				label := proj.Name
				if proj.Branch != nil && *proj.Branch != "" {
					label = *proj.Branch
				}
				extraGroups = append(extraGroups, SidebarWorktreeGroup{
					Id:     fmt.Sprintf("proj:%d", proj.Id),
					Label:  label,
					Branch: cloneStrPtr(proj.Branch),
					Path:   pp,
					IsMain: false,
					Active: activePath == pp,
				})
			}
		}

		groups := make([]SidebarWorktreeGroup, 0, 1+len(extraGroups))
		groups = append(groups, defaultGroup)
		groups = append(groups, extraGroups...)
		active := false
		for _, g := range groups {
			if g.Active {
				active = true
				break
			}
		}
		var projectId *uint32
		if mainProj != nil {
			pid := mainProj.Id
			projectId = &pid
		}

		out = append(out, SidebarRepoNode{
			ProjectId:  projectId,
			Name:       rootName,
			Path:       rootPath,
			Branch:     resolvedBranch,
			Active:     active,
			Groups:     groups,
			VibeValley: vvPaths[rootPath],
		})
	}
	return out
}
