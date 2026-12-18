package board

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// RichIssueDraft holds all fields supported by the upgraded NewIssue composer (I2).
type RichIssueDraft struct {
	RequestKey       string
	Title            string
	Description      string
	Priority         protocol.Priority
	Status           protocol.IssueStatus
	Repo             string
	Owner            *protocol.ActorRef
	Parent           protocol.IssueId
	Tags             []string
	StartAt          *int64
	DueAt            *int64
	AcceptancePreset protocol.AcceptancePreset
	AttachmentIDs    []string
}

// CreateRichBoardIssue creates a new issue with full metadata (priority, status, repo, owner, parent, tags, dates, template, attachments).
func (pg *Page) CreateRichBoardIssue(s *shell.Shell, draft RichIssueDraft) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	title := strings.TrimSpace(draft.Title)
	if title == "" {
		return nil
	}
	repo := strings.TrimSpace(draft.Repo)
	if repo == "" {
		pg.mu.RLock()
		repo = pg.RepoFilter
		pg.mu.RUnlock()
	}
	status := draft.Status
	if status == "" {
		status = pg.currentCreateStatus()
	}
	prio := draft.Priority
	if prio == "" {
		prio = protocol.PriorityMedium
	}
	reqKey := draft.RequestKey
	if reqKey == "" {
		reqKey = "board:create:" + rand.Text()
	}
	req := protocol.IssueRequest{
		Title:      title,
		Priority:   &prio,
		RequestKey: &reqKey,
	}
	if d := strings.TrimSpace(draft.Description); d != "" {
		req.Description = &d
	}
	if repo != "" {
		req.Repo = &repo
	}
	if draft.Owner != nil && draft.Owner.Id != "" {
		ownerCopy := *draft.Owner
		req.Owner = &ownerCopy
		if ownerCopy.Kind == protocol.ActorRefKindAgent {
			ag := ownerCopy.Id
			req.Agent = &ag
		}
	}
	if draft.Parent != "" {
		pID := draft.Parent
		req.Parent = &pID
	}
	if len(draft.Tags) > 0 {
		tags := append([]string(nil), draft.Tags...)
		req.Tags = &tags
	}
	if draft.StartAt != nil && *draft.StartAt > 0 {
		v := protocol.JsNumber(*draft.StartAt)
		req.StartAt = &v
	}
	if draft.DueAt != nil && *draft.DueAt > 0 {
		v := protocol.JsNumber(*draft.DueAt)
		req.DueAt = &v
	}
	if draft.AcceptancePreset != "" {
		preset := draft.AcceptancePreset
		req.AcceptancePreset = &preset
	}
	if len(draft.AttachmentIDs) > 0 {
		atts := append([]string(nil), draft.AttachmentIDs...)
		req.Attachments = &atts
	}

	type createdIssueResp struct {
		Id     protocol.IssueId     `json:"id"`
		Status protocol.IssueStatus `json:"status"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	created, err := shell.CallServer[createdIssueResp](ctx, s, protocol.EndpointIssueCreate, req)
	if err == nil && created.Id == "" {
		err = errors.New(locales.BoardResultUnknown())
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardCreateFailed() + err.Error()
	} else {
		ex.statusNotice = locales.BoardIssueCreated()
		ext := ensureBoardExtLocked(ex)
		ext.richCreate = boardRichCreateState{
			Priority: protocol.PriorityMedium,
			Status:   protocol.IssueStatusTodo,
		}
	}
	pg.extraMu.Unlock()
	if err != nil && !ex.createOpenSig.Peek() {
		s.NotifyError(locales.BoardCreateFailed(), err)
	}
	if err == nil {
		ex.createOpenSig.Set(false)
		ex.createTitle.Set("")
		ex.createDesc.Set("")
	}
	if err == nil && status != "" && status != protocol.IssueStatusBacklog && created.Id != "" && created.Status != status {
		pg.moveIssueOptimistic(s, created.Id, created.Status, status, "", false)
	}
	ex.bumpChrome(s)
	return err
}

func (pg *Page) uploadDraftAttachment(s *shell.Shell, name, mimeType string, data []byte) {
	if s == nil || s.Bridge == nil {
		return
	}
	type uploadResp struct {
		Id string `json:"id"`
	}
	uploaded, err := shell.CallServer[uploadResp](context.Background(), s, protocol.EndpointAttachmentCreate, protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	if err != nil || uploaded.Id == "" {
		return
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ext.richCreate.AttachmentIDs = append(ext.richCreate.AttachmentIDs, uploaded.Id)
	ext.richCreate.AttachmentNames = append(ext.richCreate.AttachmentNames, name)
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

func prioLabel(pr protocol.Priority) string {
	switch pr {
	case protocol.PriorityUrgent:
		return locales.SharedPriorityUrgent()
	case protocol.PriorityHigh:
		return locales.SharedPriorityHigh()
	case protocol.PriorityLow:
		return locales.SharedPriorityLow()
	default:
		return locales.SharedPriorityMedium()
	}
}

func (pg *Page) renderRichNewIssueComposer(s *shell.Shell, p design.Palette, repoFilter string) {
	ex := pg.boardState()
	cancelCreate := func() {
		ex.createOpenSig.Set(false)
		ex.bumpChrome(s)
	}
	escape := func() {
		if !s.Env.Layers.HandleEscape() {
			cancelCreate()
		}
	}
	problem := myui.NewSignal("")
	var lastAttempt RichIssueDraft
	var requestKey string
	submitCreate := func() {
		submitRichNewIssue(pg, s, ex, repoFilter, problem, &lastAttempt, &requestKey)
	}

	design.OnKeyOutsideText(myui.Column(), 0, myui.KeyEscape, escape).
		Label("board-create-bar").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.PaddingY(10),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			renderRichCreateInputs(p, ex, escape, submitCreate)
			renderRichCreateToolbar(pg, s, p, ex, repoFilter, cancelCreate, submitCreate)
			myui.DynamicOn(problem.Get, func(message string) {
				renderRichCreateErrorRow(p, ex, message, submitCreate)
			})
			myui.Show(func() bool { return readRichCreateProperties(pg, ex, repoFilter).Expanded }, func() {
				renderRichCreateExpandedSection(pg, s, p, ex, repoFilter)
			})
		})
}

func submitRichNewIssue(
	pg *Page,
	s *shell.Shell,
	ex *boardUIState,
	repoFilter string,
	problem *myui.Signal[string],
	lastAttempt *RichIssueDraft,
	requestKey *string,
) {
	draft, errMsg := buildRichIssueDraft(pg, s, ex, repoFilter)
	if errMsg != "" {
		problem.Set(errMsg)
		return
	}
	problem.Set("")
	// A timeout can arrive after the server accepted the original request.
	if *requestKey == "" || !reflect.DeepEqual(*lastAttempt, draft) {
		*lastAttempt = draft
		*requestKey = "board:create:" + rand.Text()
	}
	draft.RequestKey = *requestKey
	if err := pg.CreateRichBoardIssue(s, draft); err != nil {
		problem.Set(locales.BoardCreateFailed() + err.Error())
	}
}

func buildRichIssueDraft(pg *Page, s *shell.Shell, ex *boardUIState, repoFilter string) (RichIssueDraft, string) {
	if strings.TrimSpace(ex.createTitle.Peek()) == "" {
		return RichIssueDraft{}, s.Text("请填写标题", "Add a title first")
	}
	pg.extraMu.Lock()
	cur := ensureBoardExtLocked(ex).richCreate
	pg.extraMu.Unlock()
	if cur.StartAt != nil && cur.DueAt != nil && *cur.StartAt > *cur.DueAt {
		return RichIssueDraft{}, locales.BoardInvalidRange()
	}
	st := cur.Status
	if st == "" {
		st = pg.currentCreateStatus()
	}
	repo := cur.Repo
	if repo == "" {
		repo = repoFilter
	}
	return RichIssueDraft{
		Title:            ex.createTitle.Peek(),
		Description:      ex.createDesc.Peek(),
		Priority:         cur.Priority,
		Status:           st,
		Repo:             repo,
		Owner:            cur.Owner,
		Parent:           cur.Parent,
		Tags:             slices.Clone(cur.Tags),
		StartAt:          cur.StartAt,
		DueAt:            cur.DueAt,
		AcceptancePreset: cur.AcceptancePreset,
		AttachmentIDs:    slices.Clone(cur.AttachmentIDs),
	}, ""
}

func readRichCreateProperties(pg *Page, ex *boardUIState, repoFilter string) boardRichCreateState {
	_ = ex.chromeRev.Get()
	pg.extraMu.Lock()
	rc := ensureBoardExtLocked(ex).richCreate
	pg.extraMu.Unlock()
	if rc.Repo == "" {
		rc.Repo = repoFilter
	}
	if rc.Priority == "" {
		rc.Priority = protocol.PriorityMedium
	}
	if rc.Status == "" {
		rc.Status = pg.currentCreateStatus()
	}
	return rc
}

func renderRichCreateInputs(p design.Palette, ex *boardUIState, escape, submitCreate func()) {
	title := design.TextField(ex.createTitle, locales.BoardNewIssueTitle(), p)
	title.Label(locales.BoardNewIssueTitle()).Key("board-create-title")
	title.Style(style.Width(style.Fill), style.MinWidth(0), style.Height(38), style.BorderWidth(0), style.Background(p.Page), style.FontSize(19), style.FontWeight(design.FontWeightSemibold), style.PaddingX(8))
	title.AutoFocus(myui.FocusOptions{PreventScroll: true})

	desc := design.HeadlessTextArea(ex.createDesc)
	desc.Placeholder(locales.BoardOptionalDescription())
	desc.Label(locales.BoardOptionalDescription()).Key("board-create-desc")
	desc.Lines(2, 7)
	desc.Style(style.Width(style.Fill), style.MinHeight(54), style.Padding(6, 8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.TextColor(p.Ink), design.FontSans(), style.FontSize(14), style.LineHeight(1.5))

	key := func(k myui.TextKey) bool {
		if title.Composing() || desc.Composing() {
			return false
		}
		if k.Key == myui.KeyEscape && k.Mods == 0 {
			escape()
			return true
		}
		if k.Key == myui.KeyEnter && (k.Mods == myui.Cmd || k.Mods == myui.Ctrl) {
			submitCreate()
			return true
		}
		return false
	}
	title.OnTextKey(key)
	title.OnSubmit(func() {
		if !title.Composing() {
			desc.Focus()
		}
	})
	desc.OnTextKey(key)
}

func renderRichCreateToolbar(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	repoFilter string,
	cancelCreate, submitCreate func(),
) {
	myui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		myui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			myui.Dynamic(func() {
				renderRichCreateExpandToggle(pg, s, p, ex)
			})
			myui.Dynamic(func() {
				renderRichCreateSummaryChips(pg, s, p, ex, repoFilter)
			})
			myui.Box().Style(style.Grow(1))
			design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(cancelCreate)
			design.ActionButton(locales.BoardCreate()+"   ⌘↵", design.ButtonPrimary, p).Label(locales.BoardCreate()).Key("board-create-submit").
				Disabled(func() bool { return strings.TrimSpace(ex.createTitle.Get()) == "" }).OnClick(submitCreate)
		})
	})
}

func renderRichCreateExpandToggle(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState) {
	_ = ex.chromeRev.Get()
	pg.extraMu.Lock()
	expanded := ensureBoardExtLocked(ex).richCreate.Expanded
	pg.extraMu.Unlock()
	label := locales.BoardMoreProperties()
	if expanded {
		label = locales.BoardFewerProperties()
	}
	design.ActionButton(label, design.ButtonGhost, p).Key("board-create-more-toggle").OnClick(func() {
		pg.extraMu.Lock()
		ensureBoardExtLocked(ex).richCreate.Expanded = !expanded
		pg.extraMu.Unlock()
		if !expanded {
			pg.LoadBoardRepos(s)
		}
		ex.bumpChrome(s)
	})
}

func renderRichCreateSummaryChips(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState, repoFilter string) {
	rc := readRichCreateProperties(pg, ex, repoFilter)
	if rc.Expanded {
		return
	}
	expand := func() {
		pg.extraMu.Lock()
		ensureBoardExtLocked(ex).richCreate.Expanded = true
		pg.extraMu.Unlock()
		pg.LoadBoardRepos(s)
		ex.bumpChrome(s)
	}
	myui.Row().Style(style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
		design.ActionButtonWithIcon("issues", issueStatusLabel(s, rc.Status), design.ButtonGhost, p).Label("create-status-summary").OnClick(expand)
		design.ActionButtonWithIcon("priority", prioLabel(rc.Priority), design.ButtonGhost, p).Label("create-priority-summary").OnClick(expand)
		if rc.Repo != "" {
			design.Ellipsis(rc.Repo, design.RoleCode, p, style.MinWidth(0), style.MaxWidth(180))
		}
	})
}

func renderRichCreateErrorRow(p design.Palette, ex *boardUIState, message string, submitCreate func()) {
	if message == "" {
		return
	}
	myui.Row().Label("board-create-error").Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.End), style.Gap(8), style.PaddingX(4), style.Background(p.BadSoft), style.Radius(design.DefaultRadii.MD)).Children(func() {
		design.Text(message, design.RoleBody, p, style.TextColor(p.Berry), style.MinWidth(0)).Role(myui.RoleAlert)
		design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).Label("board-create-retry").Disabled(func() bool { return strings.TrimSpace(ex.createTitle.Get()) == "" }).OnClick(submitCreate)
	})
}

func renderRichCreateExpandedSection(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState, repoFilter string) {
	myui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(240)).Children(func() {
		myui.Dynamic(func() {
			rc := readRichCreateProperties(pg, ex, repoFilter)
			board := s.Bridge.Board()
			allIssues := pg.effectiveBoardIssues(board)
			repos := collectRichCreateRepos(pg, ex, allIssues, repoFilter)
			renderRichCreatePropGroups(pg, s, p, ex, rc, repoFilter, repos)
			pg.renderRichNewIssueExpanded(s, p, ex, board, allIssues, rc)
		})
	})
}

func collectRichCreateRepos(pg *Page, ex *boardUIState, allIssues []protocol.Issue, repoFilter string) []string {
	repos := collectBoardRepos(allIssues)
	pg.extraMu.Lock()
	for _, repo := range ensureBoardParityLocked(ex).repos {
		if repo.Name != "" && !slices.Contains(repos, repo.Name) {
			repos = append(repos, repo.Name)
		}
	}
	pg.extraMu.Unlock()
	slices.Sort(repos)
	if repoFilter != "" && !slices.Contains(repos, repoFilter) {
		repos = append(repos, repoFilter)
	}
	return repos
}

func renderRichCreatePropGroups(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	rc boardRichCreateState,
	repoFilter string,
	repos []string,
) {
	myui.Row().Label("board-create-props-row").Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
		renderRichCreatePropGroup(p, locales.BoardPriority(), func() {
			for _, pr := range []protocol.Priority{protocol.PriorityUrgent, protocol.PriorityHigh, protocol.PriorityMedium, protocol.PriorityLow} {
				renderRichCreateOption(pg, s, p, ex, "create-prio-"+string(pr), prioLabel(pr), rc.Priority == pr, func(next *boardRichCreateState) { next.Priority = pr })
			}
		})
		renderRichCreatePropGroup(p, locales.BoardLookStatus(), func() {
			for _, st := range []protocol.IssueStatus{protocol.IssueStatusBacklog, protocol.IssueStatusTodo, protocol.IssueStatusInProgress, protocol.IssueStatusInReview} {
				renderRichCreateOption(pg, s, p, ex, "create-status-"+string(st), issueStatusLabel(s, st), rc.Status == st, func(next *boardRichCreateState) { next.Status = st })
			}
		})
		renderRichCreateRepoGroup(pg, s, p, ex, rc.Repo, repoFilter, repos)
		renderRichCreateTemplateGroup(pg, s, p, ex, rc.AcceptancePreset)
	})
}

func renderRichCreateRepoGroup(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	currentRepo, repoFilter string,
	repos []string,
) {
	renderRichCreatePropGroup(p, locales.BoardLookRepo(), func() {
		if repoFilter == "" {
			renderRichCreateOption(pg, s, p, ex, "create-repo-none", locales.DashboardNoRepo(), currentRepo == "", func(next *boardRichCreateState) { next.Repo = "" })
		}
		for _, repo := range repos {
			renderRichCreateOption(pg, s, p, ex, "create-repo-"+repo, repo, currentRepo == repo, func(next *boardRichCreateState) {
				if next.Repo == repo {
					next.Repo = ""
				} else {
					next.Repo = repo
				}
			})
		}
	})
}

func renderRichCreateTemplateGroup(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	currentPreset protocol.AcceptancePreset,
) {
	renderRichCreatePropGroup(p, locales.BoardAcceptanceTemplate(), func() {
		for _, preset := range []protocol.AcceptancePreset{"", protocol.AcceptancePresetGeneral, protocol.AcceptancePresetUiReview} {
			renderRichCreateOption(pg, s, p, ex, "create-template-"+string(preset), acceptancePresetLabel(s, preset), currentPreset == preset, func(next *boardRichCreateState) {
				if next.AcceptancePreset == preset {
					next.AcceptancePreset = ""
				} else {
					next.AcceptancePreset = preset
				}
			})
		}
	})
}

func renderRichCreatePropGroup(p design.Palette, title string, body func()) {
	myui.Row().Style(style.MaxWidth(style.Percent(100)), style.Gap(3), style.Wrap(true), style.Padding(3, 6), style.Align(style.Center), style.Background(p.Page), style.Radius(design.DefaultRadii.MD)).Children(func() {
		design.Text(title, design.RoleCaption, p, style.PaddingX(3), style.TextColor(p.Muted))
		body()
	})
}

func renderRichCreateOption(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState, key, label string, selected bool, update func(*boardRichCreateState)) {
	icon := ""
	if selected {
		icon = "check"
	}
	design.Button(label, design.ButtonOptions{Size: design.ControlSizeSM, Tone: design.ButtonGhost, Active: selected, LeadingIcon: icon}, p).Key(key).OnClick(func() {
		pg.extraMu.Lock()
		update(&ensureBoardExtLocked(ex).richCreate)
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
	})
}

func acceptancePresetLabel(s *shell.Shell, preset protocol.AcceptancePreset) string {
	switch preset {
	case protocol.AcceptancePresetGeneral:
		return locales.BoardTemplateGeneral()
	case protocol.AcceptancePresetUiReview:
		return locales.BoardTemplateUI()
	default:
		return s.Text("不使用", "None")
	}
}

func (pg *Page) renderRichNewIssueExpanded(
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	board *protocol.BoardSlice,
	allIssues []protocol.Issue,
	rc boardRichCreateState,
) {
	myui.Row().Label("board-create-expanded").Style(style.Width(style.Percent(100)), style.Gap(12), style.Wrap(true), style.Align(style.Start)).Children(func() {
		myui.Box().Style(style.Width(210)).Children(func() {
			bizboard.OwnerPicker(p, bizboard.OwnerPickerProps{
				Current: rc.Owner,
				Options: pg.collectOwnerOptions(s, board),
				OnSelect: func(next *protocol.ActorRef) {
					pg.extraMu.Lock()
					ensureBoardExtLocked(ex).richCreate.Owner = next
					pg.extraMu.Unlock()
					ex.bumpChrome(s)
				},
			})
		})

		myui.Box().Style(style.Width(210)).Children(func() {
			bizboard.TagEditor(p, bizboard.TagEditorProps{
				Tags:        rc.Tags,
				Placeholder: s.Text("添加标签...", "Add tag..."),
				OnAdd: func(tag string) {
					tag = strings.TrimSpace(tag)
					if tag == "" {
						return
					}
					pg.extraMu.Lock()
					e := ensureBoardExtLocked(ex)
					if !slices.Contains(e.richCreate.Tags, tag) {
						e.richCreate.Tags = append(e.richCreate.Tags, tag)
					}
					pg.extraMu.Unlock()
					ex.bumpChrome(s)
				},
				OnRemove: func(tag string) {
					pg.extraMu.Lock()
					e := ensureBoardExtLocked(ex)
					next := make([]string, 0, len(e.richCreate.Tags))
					for _, t := range e.richCreate.Tags {
						if t != tag {
							next = append(next, t)
						}
					}
					e.richCreate.Tags = next
					pg.extraMu.Unlock()
					ex.bumpChrome(s)
				},
			})
		})

		myui.Box().Style(style.Width(220)).Children(func() {
			bizboard.DatePropertyEditor(p, bizboard.DatePropertyEditorProps{
				Label:        s.Text("开始日期", "Start Date"),
				Value:        rc.StartAt,
				TestIDPrefix: "create-start",
				OnChange: func(next *int64) {
					pg.extraMu.Lock()
					ensureBoardExtLocked(ex).richCreate.StartAt = next
					pg.extraMu.Unlock()
					ex.bumpChrome(s)
				},
			})
		})

		myui.Box().Style(style.Width(220)).Children(func() {
			bizboard.DatePropertyEditor(p, bizboard.DatePropertyEditorProps{
				Label:        s.Text("截止日期", "Due Date"),
				Value:        rc.DueAt,
				TestIDPrefix: "create-due",
				OnChange: func(next *int64) {
					pg.extraMu.Lock()
					ensureBoardExtLocked(ex).richCreate.DueAt = next
					pg.extraMu.Unlock()
					ex.bumpChrome(s)
				},
			})
		})

		// Parent & Attachments mini-column
		myui.Column().Style(style.Gap(6), style.MinWidth(180)).Children(func() {
			if len(allIssues) > 0 {
				myui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
					myui.Text(s.Text("父工单:", "Parent:")).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Muted))
					limit := min(len(allIssues), 4)
					for i := range limit {
						cand := allIssues[i]
						variant := design.ButtonGhost
						if rc.Parent == cand.Id {
							variant = design.ButtonSecondary
						}
						design.ActionButton(fmt.Sprintf("#%d", cand.Number), variant, p).
							Key("create-parent-" + string(cand.Id)).
							OnClick(func() {
								pg.extraMu.Lock()
								e := ensureBoardExtLocked(ex)
								if e.richCreate.Parent == cand.Id {
									e.richCreate.Parent = ""
								} else {
									e.richCreate.Parent = cand.Id
								}
								pg.extraMu.Unlock()
								ex.bumpChrome(s)
							})
					}
				})
			}

			myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
				design.ActionButtonWithIcon("attach", locales.BoardAttach(), design.ButtonSecondary, p).
					Key("create-attach-btn").
					OnClick(func() {
						if s.PickFilesAsync(locales.BoardAttachFiles(), true, func(paths []string) {
							for _, fp := range paths {
								if raw, err := os.ReadFile(fp); err == nil {
									mime := http.DetectContentType(raw)
									pg.uploadDraftAttachment(s, filepath.Base(fp), mime, raw)
								}
							}
						}) {
							return
						}
						s.NotifyError(locales.BoardAttachFiles(), nil)
					})
				for _, name := range rc.AttachmentNames {
					design.TagWithIcon("attach", name, design.TagToneNeutral, p)
				}
			})
		})
	})
}
