// Package board implements VibeValley Mobile's Kanban Board screen with lane paging,
// quick issue creation, and a single-page Issue Inspector.
package board

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymobile "github.com/egoist/mygo/ui/mobile"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

var boardLanes = []protocol.IssueStatus{
	protocol.IssueStatusTodo,
	protocol.IssueStatusInProgress,
	protocol.IssueStatusInReview,
	protocol.IssueStatusDone,
}

// Screen holds retained mobile Board UI state (active lane page & new-issue composer).
type Screen struct {
	lanePage      *myui.Signal[int]
	newIssueTitle *myui.Signal[string]
	creating      *myui.Signal[bool]
	notice        *myui.Signal[string]
	drafts        map[string]*actionDraft
}

// New creates a mobile Board Screen controller.
func New() *Screen {
	return &Screen{
		lanePage:      myui.NewSignal(0),
		newIssueTitle: myui.NewSignal(""),
		creating:      myui.NewSignal(false), notice: myui.NewSignal(""), drafts: make(map[string]*actionDraft),
	}
}

// Render mounts the mobile Board lane selector, swipeable PageView lanes, quick creator, and Issue page.
func (sc *Screen) Render(s *shell.Shell) {
	p := s.Store.Env.Palette

	myui.Column().
		Label("mobile-board-screen").
		Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).
		Children(func() {
			myui.Show(s.IssueDetailOpen, func() { sc.renderIssueDetail(s, p) }, func() {
				myui.Row().
					Label("mobile-board-creator").
					Style(
						style.Width(style.Fill),
						style.Padding(10),
						style.Gap(8),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						input := shell.TextField(sc.newIssueTitle, locales.MobileNewIssuePlaceholder(), p)
						input.
							OnSubmit(func() {
								if input.Composing() {
									return
								}
								sc.createIssue(s)
							}).
							Key("mobile-new-issue-input").
							Style(style.Grow(1))
						shell.ActionButton(locales.MobileCreateIssueAction(), design.ButtonPrimary, p).
							Key("mobile-create-issue-btn").Disabled(func() bool { return sc.creating.Get() || strings.TrimSpace(sc.newIssueTitle.Get()) == "" }).
							OnClick(func() {
								sc.createIssue(s)
							})
					})

				shell.Notice(sc.notice, p)
				myui.Dynamic(func() {
					_ = s.Store.BoardSeq.Get()
					activeLaneIdx := sc.lanePage.Get()
					boardSlice := s.Store.Bridge.Board()
					var allIssues []protocol.Issue
					if boardSlice != nil {
						allIssues = boardSlice.Issues
					}

					myui.Row().
						Label("mobile-board-lane-tabs").
						Style(
							style.Width(style.Fill),
							style.PaddingX(10),
							style.PaddingY(4), style.Wrap(true),
							style.Gap(6),
							style.Align(style.Center),
							style.NoShrink(true),
						).
						Children(func() {
							for idx, st := range boardLanes {
								laneIdx := idx
								count := countByStatus(allIssues, st)
								lbl := fmt.Sprintf("%s · %d", blocks.IssueStatusLabel(st), count)
								shell.Choice(lbl, laneIdx == activeLaneIdx, p).Key("mobile-lane-tab-" + string(st)).
									OnClick(func() {
										sc.lanePage.Set(laneIdx)
										device.HapticSelection()
									})
							}
						})
				})

				mymobile.PageView(sc.lanePage, len(boardLanes), func(pageIdx int) {
					laneStatus := boardLanes[pageIdx]
					laneIssuesMemo := myui.NewMemoFunc(func() []protocol.Issue {
						_ = s.Store.BoardSeq.Get()
						_ = s.Store.Rev.Get()
						boardSlice := s.Store.Bridge.Board()
						var laneIssues []protocol.Issue
						if boardSlice != nil {
							for _, iss := range boardSlice.Issues {
								if iss.Status == laneStatus || (laneStatus == protocol.IssueStatusTodo && iss.Status == protocol.IssueStatusBacklog) {
									laneIssues = append(laneIssues, iss)
								}
							}
						}
						return laneIssues
					}, nil)
					hasIssues := myui.NewMemo(func() bool {
						return len(laneIssuesMemo.Get()) > 0
					})
					myui.Show(hasIssues, func() {
						design.ScrollContainer(p, func() {
							myui.Column().
								Label("mobile-lane-list-"+string(laneStatus)).
								Style(style.Width(style.Fill), style.Padding(12), style.Gap(10)).
								Children(func() {
									myui.For(laneIssuesMemo, func(iss protocol.Issue) protocol.IssueId {
										return iss.Id
									}, func(iss protocol.Issue) {
										sc.renderIssueCard(s, iss, p)
									})
								})
						}).TrackScroll(s.ScrollState("mobile:board:lane:" + string(laneStatus)))
					}, func() {
						myui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Width(style.Fill)).Children(func() {
							shell.EmptyState("issues", locales.BoardLaneEmpty(blocks.IssueStatusLabel(laneStatus)), p).Style(style.Grow(0), style.Padding(12))
							if laneStatus == protocol.IssueStatusTodo {
								myui.Dynamic(func() {
									_ = s.Store.BoardSeq.Get()
									if b := s.Store.Bridge.Board(); b != nil {
										if n := countByStatus(b.Issues, protocol.IssueStatusInReview); n > 0 {
											shell.ActionButton(locales.MobileViewReview(fmt.Sprint(n)), design.ButtonSecondary, p).OnClick(func() {
												sc.lanePage.Set(slices.Index(boardLanes, protocol.IssueStatusInReview))
												device.HapticSelection()
											})
										}
									}
								})
							}
						})
					})
				}).Style(style.Grow(1), style.Width(style.Fill))

			})
		})
}

func (sc *Screen) renderIssueCard(s *shell.Shell, iss protocol.Issue, p design.Palette) {
	shell.TapCard("mobile-issue-card-"+iss.Id, p, func() {
		myui.Row().
			Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
			Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					blocks.IssueStatusMark(iss.Status, 14, p)
					myui.Text(fmt.Sprintf("#%d", iss.Number)).Style(
						design.FontMono(),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
				})
				design.Tag(blocks.IssueStatusLabel(iss.Status), design.TagToneNeutral, p)
			})
		myui.Text(iss.Title).Style(
			design.FontSans(),
			style.FontSize(14),
			style.FontWeight(design.FontWeightMedium),
			style.TextColor(p.Ink),
		)
		if iss.Repo != nil && *iss.Repo != "" {
			myui.Text(*iss.Repo).Style(
				design.FontMono(),
				style.FontSize(11.5),
				style.TextColor(p.Muted),
			)
		}
	}).Label(iss.Title).OnClick(func() {
		s.OpenIssue(iss.Id)
	})
}

func (sc *Screen) renderIssueDetail(s *shell.Shell, p design.Palette) {
	shell.ActionButton(s.IssueBackLabel(), design.ButtonGhost, p).Key("mobile-issue-back").Style(style.AlignSelf(style.Start)).OnClick(s.CloseIssue)
	design.ScrollContainer(p, func() {
		myui.Dynamic(func() {
			_ = s.Store.BoardSeq.Get()
			selID := s.SelectedIssueID.Get()
			var found *protocol.Issue
			if b := s.Store.Bridge.Board(); b != nil {
				for i := range b.Issues {
					if b.Issues[i].Id == selID {
						found = &b.Issues[i]
						break
					}
				}
			}
			if found == nil {
				shell.EmptyState("issues", locales.MobileTargetUnavailable(), p)
				return
			}
			iss := *found
			bodyWidth := max(1, myui.Current().Size().Get().Width-32)
			myui.Column().
				Label("mobile-issue-detail").
				Style(style.Width(style.Fill), style.Padding(16), style.Gap(12)).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						blocks.IssueStatusMark(iss.Status, 16, p)
						myui.Text(fmt.Sprintf("#%d · %s", iss.Number, blocks.IssueStatusLabel(iss.Status))).Style(
							design.FontMono(),
							style.FontSize(12.5),
							style.TextColor(p.Muted),
						)
					})
					myui.Text(iss.Title).Style(
						design.FontSans(),
						style.FontSize(17),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
					)
					// Metadata chips: Assignee, Start/Due dates, Tags
					sc.renderIssueMetaChips(iss, p)
					// LiveHero / Stage status banner
					sc.renderIssueStageAndHero(iss, p)
					// 3-segment AcceptanceProgressMark
					if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
						myui.Box().Label("mobile-issue-acceptance").Style(
							style.Width(style.Fill),
							style.Padding(10),
							style.Radius(design.DefaultRadii.LG),
							style.Background(p.Side),
						).Children(func() {
							bizboard.AcceptanceProgressMark(p, *iss.Acceptance)
						})
					}
					// DeliveryReceipt & Answer summary
					if iss.DeliveryReceipt != nil {
						bizboard.DeliveryReceiptCard(p, bizboard.DeliveryReceiptCardProps{
							Receipt: *iss.DeliveryReceipt,
						})
					}
					if iss.Answer != nil {
						myui.Box().Label("mobile-issue-answer").Style(
							style.Width(style.Fill),
							style.Padding(12),
							style.Radius(design.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).Children(func() {
							bizboard.AnswerView(p, bizboard.AnswerViewProps{Answer: *iss.Answer})
						})
					}
					if strings.TrimSpace(iss.Description) != "" {
						myui.Box().Label("mobile-issue-body-preview").Style(style.Width(style.Fill)).Children(func() {
							rich.RenderMarkdown(p, rich.VvMarkdownProps{
								Source:    iss.Description,
								Width:     bodyWidth,
								Cache:     s.Store.Env.LayoutCache,
								Highlight: widgets.ShikiHighlight,
							})
						})
					}
					sc.renderIssueActions(s, iss, p)
				})
		})
	}).TrackScroll(s.ScrollState("mobile:board:detail:" + s.SelectedIssueID.Peek()))
}

func (sc *Screen) renderIssueStageAndHero(iss protocol.Issue, p design.Palette) {
	nowMs := time.Now().UnixMilli()
	var sinceMs int64
	if iss.Stage.Since != nil {
		sinceMs = *iss.Stage.Since
	} else if iss.LastRun != nil {
		sinceMs = iss.LastRun.StartedAt
	}
	agentName := ""
	if iss.AssignedAgent != nil {
		agentName = *iss.AssignedAgent
	}
	var mergedPRNum int64
	var mergedPRURL string
	if iss.PullRequest != nil && strings.EqualFold(string(iss.PullRequest.State), "merged") {
		mergedPRNum = iss.PullRequest.Number
		mergedPRURL = iss.PullRequest.Url
	}
	open := iss.Status != protocol.IssueStatusDone && iss.Status != protocol.IssueStatusCanceled
	if hero := bizboard.LiveHeroOf(bizboard.LiveHeroInput{
		NowMs:          nowMs,
		Open:           open,
		Working:        iss.Stage.State == protocol.IssueStageKindWorking,
		SinceMs:        sinceMs,
		AgentName:      agentName,
		MergedPRNumber: mergedPRNum,
		MergedPRURL:    mergedPRURL,
	}); hero != nil {
		bizboard.LiveHeroBanner(p, bizboard.LiveHeroBannerProps{
			Hero:  *hero,
			Stage: iss.Stage,
		})
		return
	}
	var stageLabel string
	var tone design.TagTone
	switch iss.Stage.State {
	case protocol.IssueStageKindAsking:
		stageLabel, tone = locales.CommonAsking(), design.TagToneWait
	case protocol.IssueStageKindStuck:
		stageLabel, tone = locales.BoardStuck(), design.TagToneBad
	case protocol.IssueStageKindReviewing:
		stageLabel, tone = locales.SharedStatusInReview(), design.TagToneWait
	}
	if stageLabel != "" {
		myui.Row().Label("mobile-issue-stage-status").Style(style.Align(style.Center), style.Gap(6)).Children(func() {
			design.Tag(stageLabel, tone, p)
		})
	}
}

func (sc *Screen) renderIssueMetaChips(iss protocol.Issue, p design.Palette) {
	assignee := ""
	if iss.Owner != nil && strings.TrimSpace(iss.Owner.Id) != "" {
		assignee = strings.TrimSpace(iss.Owner.Id)
	} else if iss.AssignedAgent != nil && strings.TrimSpace(*iss.AssignedAgent) != "" {
		assignee = strings.TrimSpace(*iss.AssignedAgent)
	}
	var startStr, dueStr string
	if iss.StartAt != nil && int64(*iss.StartAt) > 0 {
		startStr = bizboard.FormatISODate(int64(*iss.StartAt))
	}
	if iss.DueAt != nil && int64(*iss.DueAt) > 0 {
		dueStr = bizboard.FormatISODate(int64(*iss.DueAt))
	}
	if assignee == "" && startStr == "" && dueStr == "" && len(iss.Tags) == 0 {
		return
	}
	myui.Column().Label("mobile-issue-meta").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		if assignee != "" || startStr != "" || dueStr != "" {
			myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
				if assignee != "" {
					myui.Row().Label("mobile-issue-assignee").Style(
						style.Align(style.Center), style.Gap(5), style.PaddingX(8), style.PaddingY(3),
						style.Radius(design.DefaultRadii.Full), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line),
					).Children(func() {
						design.AgentAvatar(assignee, "worker", 16, p)
						myui.Text(assignee).Style(design.FontSans(), style.FontSize(11.5), style.TextColor(p.Ink))
					})
				}
				if startStr != "" || dueStr != "" {
					dateLbl := startStr
					if startStr != "" && dueStr != "" {
						dateLbl = startStr + " → " + dueStr
					} else if dueStr != "" {
						dateLbl = "→ " + dueStr
					}
					myui.Row().Label("mobile-issue-dates").Style(
						style.Align(style.Center), style.Gap(4), style.PaddingX(8), style.PaddingY(3),
						style.Radius(design.DefaultRadii.Full), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line),
					).Children(func() {
						design.Icon("calendar", 11, p.Muted)
						myui.Text(dateLbl).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
					})
				}
			})
		}
		if len(iss.Tags) > 0 {
			myui.Row().Label("mobile-issue-tags").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
				for _, tg := range iss.Tags {
					design.Tag(tg, design.TagToneNeutral, p)
				}
			})
		}
	})
}

func (sc *Screen) createIssue(s *shell.Shell) {
	title := strings.TrimSpace(sc.newIssueTitle.Peek())
	if title == "" || sc.creating.Peek() {
		return
	}
	sc.notice.Set("")
	sc.creating.Set(true)
	key := kitcore.PrefixedID("mobile")
	_ = s.Tasks.Go("mobile-issue-create", func(ctx context.Context) {
		_, err := s.Store.Bridge.Call(ctx, protocol.EndpointIssueCreate.Op(), protocol.IssueRequest{
			Title: title, RequestKey: &key,
		})
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			sc.creating.Set(false)
			if err != nil {
				sc.notice.Set(locales.MobileActionFailed())
				return
			}
			if strings.TrimSpace(sc.newIssueTitle.Peek()) == title {
				sc.newIssueTitle.Set("")
			}
			device.HapticSuccess()
			s.Store.Bump()
		})
	})
}

func countByStatus(issues []protocol.Issue, target protocol.IssueStatus) int {
	n := 0
	for _, iss := range issues {
		if iss.Status == target || (target == protocol.IssueStatusTodo && iss.Status == protocol.IssueStatusBacklog) {
			n++
		}
	}
	return n
}
