package domains

import (
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func buildWorkspaceSessionSubject(req protocol.SessionOpenWorkspaceInput) (protocol.SessionSubject, []protocol.ContextRef, *string) {
	var repositories []string
	addRepo := func(raw string) {
		v := strings.TrimSpace(raw)
		if v == "" || slices.Contains(repositories, v) {
			return
		}
		repositories = append(repositories, v)
	}
	for _, r := range req.Repositories {
		addRepo(r)
	}
	if req.Repository != nil {
		addRepo(*req.Repository)
	}
	if req.Repo != nil {
		addRepo(*req.Repo)
	}
	var primaryRepo *string
	if len(repositories) > 0 {
		r0 := repositories[0]
		primaryRepo = &r0
	}

	var subj protocol.SessionSubject
	bindings := make([]protocol.ContextRef, 0, len(repositories)+1)
	if req.ProjectId != nil && strings.TrimSpace(*req.ProjectId) != "" {
		pid := strings.TrimSpace(*req.ProjectId)
		subj = protocol.SessionSubjectProject(pid)
		bindings = append(bindings, protocol.ContextRefProject(pid))
	} else {
		repoName := ""
		if primaryRepo != nil {
			repoName = *primaryRepo
		}
		subj = protocol.SessionSubjectWorkspace(repoName)
	}
	for _, r := range repositories {
		bindings = append(bindings, protocol.ContextRefRepository(r))
	}
	return subj, bindings, primaryRepo
}

func populateSessionProjectView(v *protocol.SessionView, s protocol.Session) {
	if pid, ok := s.ProjectId(); ok {
		v.ProjectId = &pid
	}
	if repos := s.Repositories(); len(repos) > 0 {
		v.Repositories = repos
		r0 := repos[0]
		v.Repo = &r0
	}
}
