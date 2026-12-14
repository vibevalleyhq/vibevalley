package board

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderIssueInspectorExtendedFacts(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
	closeModal func(),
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

	// Secondary facts folded cleanly behind SheetMore so the default right rail fits without clutter.
	bizboard.SheetMore(p, func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4)).Children(func() {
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

			// 2. ExtraProjects chips.
			if len(iss.Projects) > 0 {
				bizboard.Property(p, bizboard.PropertyProps{
					Label:      uxText(s, "关联项目", "Projects"),
					Icon:       "repos",
					AlignStart: true,
					Value: func() {
						myui.Row().Label("issue-extra-projects").Style(style.Wrap(true), style.Gap(4)).Children(func() {
							for _, proj := range iss.Projects {
								design.Tag(proj, design.TagToneNeutral, p)
							}
						})
					},
				})
			}

			// 3. Helper + Model (agent readiness).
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
								design.StatusDot(6, p.Leaf)
								design.Text(helperName, design.RoleMuted, p, style.TextColor(p.Ink))
							}
							if modelName != "" {
								design.Tag(modelName, design.TagToneNeutral, p)
							}
						})
					},
				})
			}

			// 4. Discusses (channel/note backlinks via EndpointNoteLinkList).
			if len(backlinks) > 0 {
				bizboard.Property(p, bizboard.PropertyProps{
					Label:      uxText(s, "讨论", "Discusses"),
					Icon:       "chat",
					AlignStart: true,
					Value: func() {
						myui.Column().Label("issue-discusses-links").Style(style.Gap(2), style.Width(style.Percent(100))).Children(func() {
							for _, lnk := range backlinks {
								cur := lnk
								lbl := cur.SourceId
								if cur.Title != nil && strings.TrimSpace(*cur.Title) != "" {
									lbl = strings.TrimSpace(*cur.Title)
								}
								design.ActionButton(lbl, design.ButtonGhost, p).
									Label("issue-backlink-" + cur.ID).
									OnClick(func() {
										if cur.SourceKind == protocol.EntityKindNote {
											s.OpenTarget(shell.RouteNotes, cur.SourceId)
										} else {
											s.OpenTarget(shell.RouteChannels, cur.SourceId)
										}
									})
							}
						})
					},
				})
			}

			// 5. Lifecycle timestamps: Opened / Started / Waiting / MergedCommit / Reviewed / ClosedAt.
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

			// 6. Crew / Profile / Cwd / Took / Resolved findings.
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
							design.Ellipsis(cwd, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.FontSize(10), style.TextColor(p.Muted))
							design.IconButton("copy", "Copy cwd", false, p).Label("issue-copy-cwd").OnClick(func() {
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
									design.Icon("check", 11, p.Leaf)
									design.Text(rf.Text, design.RoleCaption, p, style.TextColor(p.Muted))
								})
							}
						})
					},
				})
			}

			// 7. Workspace Terminal + Delete Issue.
			if cwd != "" || s.OnOpenTerminal != nil {
				targetCwd := cwd
				design.ActionButtonWithIcon("terminal", uxText(s, "打开工作区终端", "Open Workspace Terminal"), design.ButtonGhost, p).
					Label("issue-open-terminal").
					Style(style.Width(style.Percent(100)), style.Justify(style.Start)).
					OnClick(func() {
						if s != nil && s.OnOpenTerminal != nil {
							s.OnOpenTerminal(targetCwd)
						}
					})
			}
			issSnap := iss
			design.ActionButtonWithIcon("delete", locales.BoardDeleteIssue(), design.ButtonGhost, p).
				Label("issue-delete").
				Style(style.Width(style.Percent(100)), style.Justify(style.Start)).
				OnClick(func() {
					_ = pg.PreviewDeleteIssue(s, issSnap)
					if closeModal != nil {
						closeModal()
					}
				})
		})
	})
}

func (pg *Page) renderIssueRepoPickerProperty(
	s *shell.Shell,
	p design.Palette,
	iss protocol.Issue,
	repos []protocol.RepoSummary,
) {
	open := myui.NewSignal(false)
	curRepo := ""
	if iss.Repo != nil {
		curRepo = strings.TrimSpace(*iss.Repo)
	}
	bizboard.Property(p, bizboard.PropertyProps{
		Label: uxText(s, "仓库", "Repo"),
		Icon:  "repos",
		Inset: true,
		Value: func() {
			trigger := myui.ButtonBase().
				Label("issue-repo-picker").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.MinWidth(0),
					style.MinHeight(28),
					style.PaddingX(6),
					style.PaddingY(4),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.Start),
					style.Radius(design.DefaultRadii.MD),
					style.Background(style.Transparent),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					next := !open.Peek()
					open.Set(next)
					if next && len(repos) == 0 {
						pg.LoadBoardRepos(s)
					}
				}).
				Children(func() {
					if curRepo != "" {
						design.Ellipsis(curRepo, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
					} else {
						design.Ellipsis(uxText(s, "未绑定", "None"), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Faint))
					}
				})

			place := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(trigger, open, design.PopoverOptions{Width: 224, Placement: &place}, func() {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
					for _, r := range repos {
						rName := r.Name
						active := rName == curRepo
						bg := style.Transparent
						if active {
							bg = p.Selected
						}
						myui.ButtonBase().
							Label("issue-repo-opt-"+rName).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(28),
								style.PaddingX(8),
								style.Gap(6),
								style.Align(style.Center),
								style.Justify(style.Start),
								style.Radius(design.DefaultRadii.MD),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								open.Set(false)
								_ = pg.UpdateIssueRepo(s, iss.Id, rName)
							}).
							Children(func() {
								design.Icon("repos", 12, p.Muted)
								design.Ellipsis(rName, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
								if active {
									design.Icon("check", 12, p.Accent)
								}
							})
					}
					design.ActionButtonWithIcon("refresh", uxText(s, "刷新仓库", "Refresh repos"), design.ButtonGhost, p).
						Label("issue-repo-refresh").
						Style(style.Width(style.Percent(100)), style.Justify(style.Start), style.Height(26)).
						OnClick(func() { pg.LoadBoardRepos(s) })
				})
			}, p)
		},
	})
}

func inspectorMonoProp(p design.Palette, label, val string) {
	bizboard.Property(p, bizboard.PropertyProps{
		Label: label,
		Value: func() {
			design.Ellipsis(val, design.RoleCode, p, style.FontSize(11), style.TextColor(p.Muted)).Label("prop-val-" + strings.ToLower(label))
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
	pg.ensureExtra().bumpAll(s)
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
	pg.ensureExtra().bumpAll(s)
	return err
}

// LoadBoardRepos fetches available repos via EndpointRepoList.
func (pg *Page) LoadBoardRepos(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	var repos []protocol.RepoSummary
	var err error
	if s.Store != nil && s.Store.Catalog != nil {
		repos, err = s.Store.Catalog.LoadRepos(context.Background())
	} else {
		repos, err = shell.CallRPC[[]protocol.RepoSummary](context.Background(), s, protocol.EndpointRepoList, struct{}{})
	}
	if err != nil {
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
		if s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.Invalidate(state.CatalogRepos)
		}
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
	res, err := shell.CallRPC[protocol.EntityLinkListResult](context.Background(), s, protocol.EndpointNoteLinkList, protocol.EntityLinkListRequest{
		EntityKind: protocol.EntityKindIssue,
		EntityId:   string(issueID),
	})
	if err != nil {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardParityLocked(ex).backlinksByIssue[issueID] = res.Backlinks
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}
