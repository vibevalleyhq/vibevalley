package board

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func (pg *Page) renderIssueInspectorExtendedFacts(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
) {
	nowMs := time.Now().UnixMilli()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	repos := append([]protocol.RepoSummary(nil), ps.repos...)
	backlinks := append([]protocol.EntityLink(nil), ps.backlinksByIssue[iss.Id]...)
	runs := append([]protocol.Run(nil), ext.runsByIssue[iss.Id]...)
	pg.extraMu.Unlock()

	sess := pg.activeSessionForIssue(s, iss.Id)
	cwd := pg.resolveIssueCwd(iss, sess, repos)

	// 1. Deliverable picker (IssueDeliverProperty).
	deliverVal := iss.Deliver
	if deliverVal == "" {
		deliverVal = protocol.DeliverableChange
	}
	bizboard.IssueDeliverProperty(p, bizboard.IssueDeliverPropertyProps{
		Value:    deliverVal,
		Disabled: isClosedIssueStatus(iss.Status),
		OnSetDelivery: func(next protocol.Deliverable) {
			_ = pg.UpdateIssueDeliverable(s, iss.Id, next)
		},
	})

	// 2. Repo picker + Create/Mount triggers.
	pg.renderIssueRepoPickerProperty(s, p, iss, repos)

	// 3. ExtraProjects chips.
	if len(iss.Projects) > 0 {
		bizboard.Property(p, bizboard.PropertyProps{
			Label:      uxText(s, "关联项目", "Projects"),
			Icon:       "repos",
			AlignStart: true,
			Value: func() {
				myui.Row().Label("issue-extra-projects").Style(style.Wrap(true), style.Gap(4)).Children(func() {
					for _, proj := range iss.Projects {
						ui.SoftChip(proj, p.Side, p.Line, p.Ink, "", p.Muted)
					}
				})
			},
		})
	}

	// 4. Helper + Model (agent readiness).
	helperName := ""
	if iss.AssignedAgent != nil && strings.TrimSpace(*iss.AssignedAgent) != "" {
		helperName = strings.TrimSpace(*iss.AssignedAgent)
	} else if sess != nil {
		helperName = sess.Name
	}
	modelName := ""
	if sess != nil && strings.TrimSpace(sess.Runtime) != "" {
		modelName = sess.Runtime
	}
	if helperName != "" || modelName != "" {
		bizboard.Property(p, bizboard.PropertyProps{
			Label: uxText(s, "助手", "Helper"),
			Icon:  "agents",
			Value: func() {
				myui.Row().Label("issue-helper-prop").Style(style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
					if helperName != "" {
						components.StatusDot(6, p.Leaf)
						myui.Text(helperName).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
					}
					if modelName != "" {
						components.PillBadge(modelName, p)
					}
				})
			},
		})
	}

	// 5. Discusses (channel/note backlinks via EndpointNoteLinkList).
	if len(backlinks) > 0 {
		bizboard.Property(p, bizboard.PropertyProps{
			Label:      uxText(s, "讨论", "Discusses"),
			Icon:       "chat",
			AlignStart: true,
			Value: func() {
				myui.Column().Label("issue-discusses-links").Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					for _, lnk := range backlinks {
						cur := lnk
						lbl := cur.SourceId
						if cur.Title != nil && strings.TrimSpace(*cur.Title) != "" {
							lbl = strings.TrimSpace(*cur.Title)
						}
						components.ActionButton(lbl, components.ButtonGhost, p).
							Label("issue-backlink-" + cur.ID).
							OnClick(func() {
								pg.SetSelectedIssue("")
								pg.ExitFullPageIssue(s)
								if cur.SourceKind == protocol.EntityKindNote {
									s.Navigate("/notes/" + cur.SourceId)
								} else {
									s.Navigate("/chat/" + cur.SourceId)
								}
							})
					}
				})
			},
		})
	}

	// 6. Lifecycle timestamps: Opened / Started / Waiting / MergedCommit / Reviewed / ClosedAt.
	bizboard.SheetLabel(p, uxText(s, "时间线", "Lifecycle"), false, true)
	if iss.CreatedAt > 0 {
		inspectorMonoProp(p, "Opened", bizboard.UnifiedShortMoment(iss.CreatedAt, nowMs, nil))
	}
	if iss.LastRun != nil && iss.LastRun.StartedAt > 0 {
		inspectorMonoProp(p, "Started", bizboard.UnifiedShortMoment(iss.LastRun.StartedAt, nowMs, nil))
	}
	if iss.Stage.State == protocol.IssueStageKindAsking && iss.Stage.Since != nil && *iss.Stage.Since > 0 {
		inspectorMonoProp(p, "Waiting", bizboard.UnifiedShortMoment(*iss.Stage.Since, nowMs, nil))
	}
	if iss.DeliveryEvidence != nil && iss.DeliveryEvidence.MergedCommit != nil && *iss.DeliveryEvidence.MergedCommit != "" {
		inspectorMonoProp(p, "Merged", bizboard.DeliveryShortSha(*iss.DeliveryEvidence.MergedCommit))
	}
	if iss.ReviewedAt != nil && *iss.ReviewedAt > 0 {
		inspectorMonoProp(p, "Reviewed", bizboard.UnifiedShortMoment(*iss.ReviewedAt, nowMs, nil))
	}
	if iss.ClosedAt != nil && *iss.ClosedAt > 0 {
		inspectorMonoProp(p, "Closed", bizboard.UnifiedShortMoment(*iss.ClosedAt, nowMs, nil))
	}

	// 7. Open Workspace Terminal button.
	if cwd != "" || s.OnOpenTerminal != nil {
		targetCwd := cwd
		components.ActionButtonWithIcon("terminal", uxText(s, "打开工作区终端", "Open Workspace Terminal"), components.ButtonSecondary, p).
			Label("issue-open-terminal").
			OnClick(func() {
				if s != nil && s.OnOpenTerminal != nil {
					s.OnOpenTerminal(targetCwd)
				}
			})
	}

	// 8. SheetMore disclosure: Crew / Profile / Cwd copy / Took / Resolved findings.
	bizboard.SheetMore(p, func() {
		if len(iss.Assignments) > 0 {
			crew := make([]string, 0, len(iss.Assignments))
			for _, a := range iss.Assignments {
				crew = append(crew, a.Agent)
			}
			inspectorMonoProp(p, "Crew", strings.Join(crew, ", "))
		}
		if sess != nil && sess.Profile != nil && *sess.Profile != "" {
			inspectorMonoProp(p, "Profile", *sess.Profile)
		}
		if cwd != "" {
			bizboard.Property(p, bizboard.PropertyProps{
				Label: "Cwd",
				Icon:  "folder",
				Value: func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(4), style.MinWidth(0)).Children(func() {
						components.EllipsisText(cwd, style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Muted))
						components.IconButton("copy", "Copy cwd", false, p).Label("issue-copy-cwd").OnClick(func() {
							pg.copyBoardText(s, cwd)
						})
					})
				},
			})
		}
		if took := formatIssueTook(runs, sess, nowMs); took != "" {
			inspectorMonoProp(p, "Took", took)
		}
		var resolved []protocol.Finding
		for _, f := range iss.Findings {
			if f.Resolved {
				resolved = append(resolved, f)
			}
		}
		if len(resolved) > 0 {
			bizboard.Property(p, bizboard.PropertyProps{
				Label:      "Resolved",
				Icon:       "check",
				AlignStart: true,
				Value: func() {
					myui.Column().Label("issue-resolved-findings").Style(style.Gap(4)).Children(func() {
						for _, rf := range resolved {
							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								components.Icon("check", 11, p.Leaf)
								myui.Text(rf.Text).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						}
					})
				},
			})
		}
	})
}

func (pg *Page) renderIssueRepoPickerProperty(
	s *shell.Shell,
	p components.Palette,
	iss protocol.Issue,
	repos []protocol.RepoSummary,
) {
	curRepo := ""
	if iss.Repo != nil {
		curRepo = strings.TrimSpace(*iss.Repo)
	}
	bizboard.Property(p, bizboard.PropertyProps{
		Label:      uxText(s, "仓库", "Repo"),
		Icon:       "repos",
		AlignStart: true,
		Value: func() {
			myui.Column().Label("issue-repo-picker").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
					if curRepo != "" {
						ui.SoftChip(curRepo, p.Selected, p.Accent, p.Ink, "repos", p.Accent)
					} else {
						myui.Text(uxText(s, "未绑定", "None")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
					}
					for _, r := range repos {
						if r.Name == curRepo {
							continue
						}
						rName := r.Name
						components.ActionButton(rName, components.ButtonGhost, p).
							Label("issue-repo-opt-" + rName).
							OnClick(func() {
								_ = pg.UpdateIssueRepo(s, iss.Id, rName)
							})
					}
				})
				myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
					components.ActionButton(uxText(s, "加载仓库", "Repos"), components.ButtonGhost, p).
						Label("issue-repo-refresh").
						OnClick(func() { pg.LoadBoardRepos(s) })
				})
			})
		},
	})
}

func inspectorMonoProp(p components.Palette, label, val string) {
	bizboard.Property(p, bizboard.PropertyProps{
		Label: label,
		Value: func() {
			myui.Text(val).Label("prop-val-"+strings.ToLower(label)).Style(
				style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
		},
	})
}

func (pg *Page) resolveIssueCwd(iss protocol.Issue, sess *protocol.SessionView, repos []protocol.RepoSummary) string {
	if sess != nil && sess.Cwd != nil && strings.TrimSpace(*sess.Cwd) != "" {
		return strings.TrimSpace(*sess.Cwd)
	}
	if iss.Repo != nil && *iss.Repo != "" {
		for _, r := range repos {
			if r.Name == *iss.Repo && strings.TrimSpace(r.Path) != "" {
				return strings.TrimSpace(r.Path)
			}
		}
		return *iss.Repo
	}
	return ""
}

func formatIssueTook(runs []protocol.Run, sess *protocol.SessionView, nowMs int64) string {
	var totalMs int64
	var totalCny float64
	var totalTok int64
	for _, r := range runs {
		end := nowMs
		if r.EndedAt != nil {
			end = *r.EndedAt
		}
		if end > r.StartedAt {
			totalMs += end - r.StartedAt
		}
		if r.Spent != nil {
			if r.Spent.Cny != nil {
				totalCny += r.Spent.Cny.Get()
			}
			totalTok += r.Spent.Tokens
		}
	}
	if sess != nil && sess.Spent != nil && len(runs) == 0 {
		if sess.Spent.Cny != nil {
			totalCny = sess.Spent.Cny.Get()
		}
		totalTok = sess.Spent.Tokens
	}
	if len(runs) == 0 && totalCny == 0 && totalTok == 0 {
		return ""
	}
	var parts []string
	if len(runs) > 0 {
		parts = append(parts, fmt.Sprintf("%d runs", len(runs)))
	}
	if totalMs > 0 {
		parts = append(parts, bizboard.UnifiedTookText(totalMs))
	}
	if totalCny > 0 {
		parts = append(parts, fmt.Sprintf("¥%.2f", totalCny))
	}
	if totalTok > 0 {
		parts = append(parts, fmt.Sprintf("%d tok", totalTok))
	}
	return strings.Join(parts, " · ")
}

// UpdateIssueDeliverable persists iss.Deliver via EndpointIssueUpdate.
func (pg *Page) UpdateIssueDeliverable(s *shell.Shell, id protocol.IssueId, next protocol.Deliverable) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	d := next
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:      string(id),
		Deliver: &d,
	})
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
	return err
}

// UpdateIssueRepo persists iss.Repo via EndpointIssueUpdate.
func (pg *Page) UpdateIssueRepo(s *shell.Shell, id protocol.IssueId, repo string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	r := strings.TrimSpace(repo)
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:   string(id),
		Repo: &r,
	})
	pg.ensureExtra().bumpModalMeta(s)
	s.Bump()
	return err
}

// LoadBoardRepos fetches available repos via EndpointRepoList.
func (pg *Page) LoadBoardRepos(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRepoList.Op(), struct{}{})
	if err != nil || len(raw.Payload) == 0 {
		return
	}
	var repos []protocol.RepoSummary
	if json.Unmarshal(raw.Payload, &repos) != nil {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	ps.repos = repos
	ps.reposLoaded = true
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

// CreateBoardRepo creates a new repo via EndpointRepoCreate and reloads the repo list.
func (pg *Page) CreateBoardRepo(s *shell.Shell, name string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(name) == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRepoCreate.Op(), protocol.NewRepo{Name: strings.TrimSpace(name)})
	if err == nil {
		pg.LoadBoardRepos(s)
	}
	return err
}

// MountBoardRepo mounts an existing local repo path via EndpointRepoMount and reloads the repo list.
func (pg *Page) MountBoardRepo(s *shell.Shell, path string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(path) == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRepoMount.Op(), protocol.MountRepo{Path: strings.TrimSpace(path)})
	if err == nil {
		pg.LoadBoardRepos(s)
	}
	return err
}

// LoadIssueBacklinks fetches channel/note backlinks for issueID via EndpointNoteLinkList.
func (pg *Page) LoadIssueBacklinks(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointNoteLinkList.Op(), protocol.EntityLinkListRequest{
		EntityKind: protocol.EntityKindIssue,
		EntityId:   string(issueID),
	})
	if err != nil || len(raw.Payload) == 0 {
		return
	}
	var res protocol.EntityLinkListResult
	if json.Unmarshal(raw.Payload, &res) != nil {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardParityLocked(ex).backlinksByIssue[issueID] = res.Backlinks
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}
