package board

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// RichIssueDraft holds all fields supported by the upgraded NewIssue composer (I2).
type RichIssueDraft struct {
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
	seq := pg.nextSeq()
	reqKey := fmt.Sprintf("board:create:%d", seq)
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

	reply, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCreate.Op(), req)
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardCreateFailed() + err.Error()
	} else {
		ex.createOpen = false
		ex.statusNotice = locales.BoardIssueCreated()
		ext := ensureBoardExtLocked(ex)
		ext.richCreate = boardRichCreateState{
			Priority: protocol.PriorityMedium,
			Status:   protocol.IssueStatusTodo,
		}
	}
	pg.extraMu.Unlock()
	if err == nil {
		ex.createTitle.Set("")
		ex.createDesc.Set("")
	}
	if err == nil && status != "" && status != protocol.IssueStatusBacklog && len(reply.Payload) > 0 {
		var created struct {
			Id     protocol.IssueId     `json:"id"`
			Status protocol.IssueStatus `json:"status"`
		}
		if json.Unmarshal(reply.Payload, &created) == nil && created.Id != "" && created.Status != status {
			pg.moveIssueOptimistic(s, created.Id, created.Status, status, "", false)
		}
	}
	ex.bumpChrome(s)
	s.Bump()
	return err
}

func (pg *Page) uploadDraftAttachment(s *shell.Shell, name, mimeType string, data []byte) {
	if s == nil || s.Bridge == nil {
		return
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	if err != nil {
		return
	}
	var uploaded struct {
		Id string `json:"id"`
	}
	if len(raw.Payload) > 0 {
		_ = json.Unmarshal(raw.Payload, &uploaded)
	}
	if uploaded.Id == "" {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ext.richCreate.AttachmentIDs = append(ext.richCreate.AttachmentIDs, uploaded.Id)
	ext.richCreate.AttachmentNames = append(ext.richCreate.AttachmentNames, name)
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

func (pg *Page) renderRichNewIssueComposer(s *shell.Shell, p components.Palette, repoFilter string) {
	ex := pg.ensureExtra()
	var board *protocol.BoardSlice
	if s != nil && s.Bridge != nil {
		board = s.Bridge.Board()
	}
	var allIssues []protocol.Issue
	if board != nil {
		allIssues = pg.effectiveBoardIssues(board)
	}
	repos := collectBoardRepos(allIssues)

	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	rc := ext.richCreate
	pg.extraMu.Unlock()

	if rc.Status == "" {
		rc.Status = pg.currentCreateStatus()
	}
	if rc.Priority == "" {
		rc.Priority = protocol.PriorityMedium
	}
	if rc.Repo == "" && repoFilter != "" {
		rc.Repo = repoFilter
	}

	submitCreate := func() {
		pg.extraMu.Lock()
		cur := ensureBoardExtLocked(ex).richCreate
		pg.extraMu.Unlock()
		st := cur.Status
		if st == "" {
			st = pg.currentCreateStatus()
		}
		repo := cur.Repo
		if repo == "" {
			repo = repoFilter
		}
		_ = pg.CreateRichBoardIssue(s, RichIssueDraft{
			Title:            ex.createTitle.Peek(),
			Description:      ex.createDesc.Peek(),
			Priority:         cur.Priority,
			Status:           st,
			Repo:             repo,
			Owner:            cur.Owner,
			Parent:           cur.Parent,
			Tags:             cur.Tags,
			StartAt:          cur.StartAt,
			DueAt:            cur.DueAt,
			AcceptancePreset: cur.AcceptancePreset,
			AttachmentIDs:    cur.AttachmentIDs,
		})
	}

	myui.Column().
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
			// Primary row: Title + Description + Expand + Create + Cancel
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				tIn := myui.TextInput(ex.createTitle)
				tIn.Label("board-create-title")
				tIn.Placeholder(locales.BoardNewIssueTitle())
				tIn.Style(style.Width(240), style.Height(28), style.FontSize(12))
				tIn.AutoFocus(myui.FocusOptions{PreventScroll: true})
				tIn.OnSubmit(submitCreate)

				dIn := myui.TextInput(ex.createDesc)
				dIn.Label("board-create-desc")
				dIn.Placeholder(locales.BoardOptionalDescription())
				dIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
				dIn.OnSubmit(submitCreate)

				if rc.Repo != "" {
					ui.SoftChip(rc.Repo, p.OkSoft, p.Accent.Alpha(0.35), p.OkInk, "repos", p.OkInk)
				}
				ui.SoftChip(issueStatusLabel(s, rc.Status), p.Side, p.Line, p.Muted, "issues", p.Muted)

				moreLbl := uxText(s, "更多属性", "More")
				if rc.Expanded {
					moreLbl = uxText(s, "收起属性", "Less")
				}
				components.ActionButton(moreLbl, components.ButtonGhost, p).Label("board-create-more-toggle").OnClick(func() {
					pg.extraMu.Lock()
					e := ensureBoardExtLocked(ex)
					e.richCreate.Expanded = !e.richCreate.Expanded
					pg.extraMu.Unlock()
					ex.bumpChrome(s)
				})
				components.ActionButton(locales.BoardCreate(), components.ButtonPrimary, p).Label("board-create-submit").OnClick(submitCreate)
				components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
					pg.extraMu.Lock()
					ex.createOpen = false
					pg.extraMu.Unlock()
					ex.bumpChrome(s)
				})
			})

			// Quick property chips row: Priority, Status, Repo, Template
			myui.Row().Label("board-create-props-row").Style(style.Width(style.Percent(100)), style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
				// Priority selector
				for _, prOpt := range []protocol.Priority{protocol.PriorityUrgent, protocol.PriorityHigh, protocol.PriorityMedium, protocol.PriorityLow} {
					prVal := prOpt
					variant := components.ButtonGhost
					if rc.Priority == prVal {
						variant = components.ButtonSecondary
					}
					components.ActionButton(strings.ToUpper(string(prVal)), variant, p).
						Label("create-prio-" + string(prVal)).
						OnClick(func() {
							pg.extraMu.Lock()
							ensureBoardExtLocked(ex).richCreate.Priority = prVal
							pg.extraMu.Unlock()
							ex.bumpChrome(s)
						})
				}

				// Status selector
				for _, stOpt := range []protocol.IssueStatus{protocol.IssueStatusBacklog, protocol.IssueStatusTodo, protocol.IssueStatusInProgress, protocol.IssueStatusInReview} {
					stVal := stOpt
					variant := components.ButtonGhost
					if rc.Status == stVal {
						variant = components.ButtonSecondary
					}
					components.ActionButton(issueStatusLabel(s, stVal), variant, p).
						Label("create-status-" + string(stVal)).
						OnClick(func() {
							pg.extraMu.Lock()
							ensureBoardExtLocked(ex).richCreate.Status = stVal
							pg.extraMu.Unlock()
							ex.bumpChrome(s)
						})
				}

				// Repo pills
				for _, rName := range repos {
					rn := rName
					variant := components.ButtonGhost
					if rc.Repo == rn {
						variant = components.ButtonSecondary
					}
					components.ActionButton(rn, variant, p).Label("create-repo-" + rn).OnClick(func() {
						pg.extraMu.Lock()
						e := ensureBoardExtLocked(ex)
						if e.richCreate.Repo == rn {
							e.richCreate.Repo = ""
						} else {
							e.richCreate.Repo = rn
						}
						pg.extraMu.Unlock()
						ex.bumpChrome(s)
					})
				}

				// Acceptance preset template selector
				for _, preset := range []protocol.AcceptancePreset{
					protocol.AcceptancePresetGeneral,
					protocol.AcceptancePresetUiReview,
				} {
					pr := preset
					variant := components.ButtonGhost
					if rc.AcceptancePreset == pr {
						variant = components.ButtonSecondary
					}
					components.ActionButton("tpl:"+string(pr), variant, p).Label("create-template-" + string(pr)).OnClick(func() {
						pg.extraMu.Lock()
						e := ensureBoardExtLocked(ex)
						if e.richCreate.AcceptancePreset == pr {
							e.richCreate.AcceptancePreset = ""
						} else {
							e.richCreate.AcceptancePreset = pr
						}
						pg.extraMu.Unlock()
						ex.bumpChrome(s)
					})
				}
			})

			// Expanded rich fields: Owner, Parent, Tags, Schedule Dates, Attachments
			if rc.Expanded {
				pg.renderRichNewIssueExpanded(s, p, ex, board, allIssues, rc)
			}
		})
}

func (pg *Page) renderRichNewIssueExpanded(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	board *protocol.BoardSlice,
	allIssues []protocol.Issue,
	rc boardRichCreateState,
) {
	nowMs := time.Now().UnixMilli()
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
				Placeholder: uxText(s, "添加标签...", "Add tag..."),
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
				Label:        uxText(s, "开始日期", "Start Date"),
				Value:        rc.StartAt,
				NowMs:        nowMs,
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
				Label:        uxText(s, "截止日期", "Due Date"),
				Value:        rc.DueAt,
				NowMs:        nowMs,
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
					myui.Text(uxText(s, "父工单:", "Parent:")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
					limit := min(len(allIssues), 4)
					for i := range limit {
						cand := allIssues[i]
						variant := components.ButtonGhost
						if rc.Parent == cand.Id {
							variant = components.ButtonSecondary
						}
						components.ActionButton(fmt.Sprintf("#%d", cand.Number), variant, p).
							Label("create-parent-" + string(cand.Id)).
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
				components.ActionButtonWithIcon("attach", locales.BoardAttach(), components.ButtonSecondary, p).
					Label("create-attach-btn").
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
						pg.uploadDraftAttachment(s, "draft-spec.md", "text/markdown", []byte("# Draft\n"))
					})
				for _, name := range rc.AttachmentNames {
					ui.SoftChip(name, p.Page, p.Line, p.Ink, "attach", p.Muted)
				}
			})
		})
	})
}
