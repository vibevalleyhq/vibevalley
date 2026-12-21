package protocol

import "encoding/json"

// ProjectId uniquely identifies a first-class logical Project.
type ProjectId = string

// Project is a lightweight logical workspace container decoupled from disk/Git repositories.
// A Project may attach 0..N Repositories as optional code carriers and hosts independent Sessions.
type Project struct {
	Id                ProjectId `json:"id"`
	Name              string    `json:"name"`
	Description       string    `json:"description,omitempty"`
	Repositories      []string  `json:"repositories"`
	DefaultRepository *string   `json:"defaultRepository,omitempty"`
	Archived          bool      `json:"archived,omitempty"`
	CreatedAt         int64     `json:"createdAt"`
	UpdatedAt         int64     `json:"updatedAt"`
}

func (p Project) MarshalJSON() ([]byte, error) {
	type alias Project
	cp := alias(p)
	cp.Repositories = NonNilSlice(cp.Repositories)
	return json.Marshal(cp)
}

// ProjectCreateInput creates a new logical Project with optional Repository attachments.
type ProjectCreateInput struct {
	Id                *ProjectId `json:"id,omitempty"`
	Name              string     `json:"name"`
	Description       *string    `json:"description,omitempty"`
	Repositories      []string   `json:"repositories,omitempty"`
	DefaultRepository *string    `json:"defaultRepository,omitempty"`
}

// ProjectUpdateInput updates logical Project metadata and its attached Repositories.
type ProjectUpdateInput struct {
	Id                ProjectId `json:"id"`
	Name              *string   `json:"name,omitempty"`
	Description       *string   `json:"description,omitempty"`
	Repositories      *[]string `json:"repositories,omitempty"`
	DefaultRepository *string   `json:"defaultRepository,omitempty"`
	Archived          *bool     `json:"archived,omitempty"`
}

// ProjectDeleteInput deletes a logical Project without touching any attached Repository on disk.
type ProjectDeleteInput struct {
	Id ProjectId `json:"id"`
}

type ContextRefKind string

const (
	ContextRefKindChannel    ContextRefKind = "channel"
	ContextRefKindProject    ContextRefKind = "project"
	ContextRefKindRepository ContextRefKind = "repository"
)

type ContextRef struct {
	Kind ContextRefKind `json:"kind"`
	Id   string         `json:"id"`
}

func ContextRefChannel(id string) ContextRef {
	return ContextRef{Kind: ContextRefKindChannel, Id: id}
}

func ContextRefProject(projectId ProjectId) ContextRef {
	return ContextRef{Kind: ContextRefKindProject, Id: projectId}
}
func ContextRefRepository(repository string) ContextRef {
	return ContextRef{Kind: ContextRefKindRepository, Id: repository}
}

func SessionSubjectProject(projectId ProjectId) SessionSubject {
	return SessionSubject{Kind: SessionSubjectKindProject, Id: projectId}
}

// ProjectId returns the logical Project this session belongs to, if any.
func (s Session) ProjectId() (ProjectId, bool) {
	if s.Subject != nil && s.Subject.Kind == SessionSubjectKindProject && s.Subject.Id != "" {
		return s.Subject.Id, true
	}
	for _, b := range s.Bindings {
		if b.Kind == ContextRefKindProject && b.Id != "" {
			return b.Id, true
		}
	}
	return "", false
}

// Repositories returns the deduplicated list of Repository carriers attached to this session.
func (s Session) Repositories() []string {
	var out []string
	seen := make(map[string]struct{}, 2)
	add := func(name string) {
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	for _, b := range s.Bindings {
		if b.Kind == ContextRefKindRepository {
			add(b.Id)
		}
	}
	if s.Subject != nil && s.Subject.Kind == SessionSubjectKindWorkspace {
		add(s.Subject.Repo)
	}
	if s.Policy.Repo != nil {
		add(*s.Policy.Repo)
	}
	return out
}
