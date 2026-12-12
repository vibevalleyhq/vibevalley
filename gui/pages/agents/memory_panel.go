package agents

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderAgentMemoryPanel(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent) {
	ensureAgentMemoryLoaded(s, st, ag.Id, false, true)

	zh := s != nil && s.LocaleCode() == "zh"
	m := st.memState()
	m.mu.Lock()
	memories := slices.Clone(m.memories)
	sources := slices.Clone(m.sources)
	listErr := m.listErr
	loading := m.loading
	scopeFilter := m.scopeFilter
	queryMode := m.queryMode
	if queryMode == "" {
		queryMode = "search"
	}
	searchRes := m.searchResult
	recallRes := m.recallResult
	queryErr := m.queryErr
	noteKind := m.noteKind
	if noteKind == "" {
		noteKind = protocol.MemoryKindNote
	}
	createErr := m.createErr
	confirmDelID := m.confirmDeleteID
	confirmPreview := m.confirmDeletePreview
	deleteErr := m.deleteErr
	m.mu.Unlock()

	sourceMap := make(map[string]protocol.MemorySourceInfo, len(sources))
	for _, src := range sources {
		sourceMap[src.Name] = src
	}

	repos := collectMemoryRepos(memories)
	filtered := filterMemoriesByScope(memories, scopeFilter)

	myui.Column().
		Label("memory-panel").
		Style(
			style.Width(style.Percent(100)),
			style.Gap(10),
			style.PaddingTop(10),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Text(locales.SettingsMemory(), design.RoleHeading, p)
					design.Tag(fmt.Sprintf("%d", len(memories)), design.TagToneNeutral, p)
				})
				design.ActionButtonWithIcon("refresh", design.PickLocale(zh, "刷新", "Refresh"), design.ButtonGhost, p).
					Label("memory-refresh").
					OnClick(func() {
						ensureAgentMemoryLoaded(s, st, ag.Id, true, false)
					})
			})

			if listErr != "" {
				myui.Column().
					Label("memory-error").
					Style(
						style.Width(style.Percent(100)),
						style.Gap(6),
						style.Padding(8, 10, 8, 10),
						style.Radius(8),
						style.Background(p.BadSoft),
						style.BorderWidth(1),
						style.BorderColor(p.Berry),
					).
					Children(func() {
						design.Text(design.PickLocale(zh, "记忆暂不可用：", "Memory unavailable: ")+listErr, design.RoleMuted, p, style.TextColor(p.Berry))
						myui.Row().Children(func() {
							design.ActionButtonWithIcon("refresh", design.PickLocale(zh, "重试", "Retry"), design.ButtonSecondary, p).
								Label("memory-retry").
								Disabled(loading).
								OnClick(func() {
									ensureAgentMemoryLoaded(s, st, ag.Id, true, false)
								})
						})
					})
			}

			renderMemoryScopePills(s, p, m, zh, scopeFilter, repos)
			renderMemoryQueryBar(s, p, st, m, ag.Id, zh, queryMode, searchRes, recallRes, queryErr)
			renderMemoryComposer(s, p, st, m, ag.Id, zh, noteKind, createErr)

			if deleteErr != "" {
				myui.Text(deleteErr).
					Label("memory-delete-error").
					Style(design.FontSans(), style.FontSize(11.5), style.TextColor(p.Berry))
			}

			if listErr == "" {
				if len(filtered) == 0 {
					emptyTxt := design.PickLocale(zh, "暂无记忆条目。", "No memories recorded yet.")
					if len(memories) > 0 {
						emptyTxt = design.PickLocale(zh, "当前作用域下暂无记忆。", "No memories in this scope.")
					}
					myui.Text(emptyTxt).
						Label("memory-empty").
						Style(design.FontSans(), style.FontSize(12), style.TextColor(p.Muted))
				} else {
					myui.Column().Label("memory-list").Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
						for _, mem := range filtered {
							renderMemoryCard(s, p, st, ag.Id, mem, sourceMap, confirmDelID, confirmPreview, zh)
						}
					})
				}
			}
		})
}

func renderMemoryScopePills(s *shell.Shell, p design.Palette, m *agentMemoryState, zh bool, active string, repos []string) {
	renderPill := func(id, label, value string) {
		on := active == value
		bg := p.Hover
		fg := p.Muted
		border := p.Line
		if on {
			bg = p.Selected
			fg = p.Ink
			border = p.Accent
		}
		myui.Row().
			Label(id).
			Style(
				style.Padding(3, 9, 3, 9),
				style.Radius(999),
				style.Background(bg),
				style.BorderWidth(1),
				style.BorderColor(border),
				style.Cursor(style.CursorPointer),
			).
			OnClick(func() {
				m.mu.Lock()
				m.scopeFilter = value
				m.mu.Unlock()
				s.Bump()
			}).
			Children(func() {
				design.Text(label, design.RoleCaption, p, style.TextColor(fg))
			})
	}
	myui.Row().Label("memory-scope-pills").Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
		renderPill("memory-scope-all", design.PickLocale(zh, "全部", "All"), "")
		renderPill("memory-scope-global", design.PickLocale(zh, "全局 (*)", "Everywhere (*)"), memoryScopeEverywhere)
		for _, repo := range repos {
			renderPill("memory-scope-"+repo, repo, repo)
		}
	})
}

func renderMemoryQueryBar(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	m *agentMemoryState,
	agentID string,
	zh bool,
	mode string,
	searchRes *protocol.MemorySearch,
	recallRes *protocol.RecallPreview,
	queryErr string,
) {
	myui.Column().Label("memory-query-bar").Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
			searchTone := design.ButtonGhost
			recallTone := design.ButtonGhost
			if mode == "search" {
				searchTone = design.ButtonSecondary
			} else {
				recallTone = design.ButtonSecondary
			}
			design.ActionButton(design.PickLocale(zh, "关键词检索", "Search"), searchTone, p).
				Label("memory-mode-search").
				OnClick(func() {
					m.mu.Lock()
					m.queryMode = "search"
					m.mu.Unlock()
					s.Bump()
				})
			design.ActionButton(design.PickLocale(zh, "语义召回", "Recall"), recallTone, p).
				Label("memory-mode-recall").
				OnClick(func() {
					m.mu.Lock()
					m.queryMode = "recall"
					m.mu.Unlock()
					s.Bump()
				})
			ph := design.PickLocale(zh, "检索记忆内容…", "Search memories...")
			if mode == "recall" {
				ph = design.PickLocale(zh, "输入上下文预览召回结果…", "Preview recall for context...")
			}
			qInp := design.TextField(m.queryInput, ph, p)
			qInp.Label("memory-query-input").Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.FontSize(12))
			runLbl := design.PickLocale(zh, "搜索", "Run")
			if mode == "recall" {
				runLbl = design.PickLocale(zh, "召回预览", "Recall")
			}
			design.ActionButtonWithIcon("search", runLbl, design.ButtonPrimary, p).
				Label("memory-query-run").
				OnClick(func() {
					runAgentMemoryQuery(s, st, agentID)
				})
			if searchRes != nil || recallRes != nil {
				design.ActionButton(design.PickLocale(zh, "清除", "Clear"), design.ButtonGhost, p).
					Label("memory-query-clear").
					OnClick(func() {
						m.mu.Lock()
						m.searchResult = nil
						m.recallResult = nil
						m.queryErr = ""
						m.mu.Unlock()
						s.Bump()
					})
			}
		})

		if queryErr != "" {
			myui.Text(queryErr).Label("memory-query-error").Style(design.FontSans(), style.FontSize(11.5), style.TextColor(p.Berry))
		}
		if searchRes != nil {
			myui.Column().
				Label("memory-search-results").
				Style(style.Width(style.Percent(100)), style.Gap(4), style.Padding(8), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					design.Text(fmt.Sprintf(design.PickLocale(zh, "检索命中 %d 条", "Search matches (%d)"), len(searchRes.Found)), design.RoleHeading, p, style.TextColor(p.Muted))
					for _, hit := range searchRes.Found {
						myui.Row().Label("memory-hit-"+hit.Id).Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
							design.Tag(string(hit.Kind), memoryKindTone(hit.Kind), p)
							design.Text(hit.Text, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1))
							design.Text(fmt.Sprintf("%.2f", float64(hit.Score)), design.RoleCode, p, style.TextColor(p.Muted))
						})
					}
				})
		}
		if recallRes != nil {
			myui.Column().
				Label("memory-recall-results").
				Style(style.Width(style.Percent(100)), style.Gap(4), style.Padding(8), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					design.Text(fmt.Sprintf(design.PickLocale(zh, "召回预览：%d 条 · %d/%d 字符", "Recall preview: %d lines · %d/%d chars"), len(recallRes.Lines), recallRes.Chars, recallRes.Limit), design.RoleHeading, p, style.TextColor(p.Muted))
					if len(recallRes.Lines) > 0 {
						myui.Text(strings.Join(recallRes.Lines, "\n")).
							Label("memory-recall-lines").
							Style(design.FontSans(), style.FontSize(12), style.TextColor(p.Ink))
					}
				})
		}
	})
}

func renderMemoryComposer(s *shell.Shell, p design.Palette, st *Page, m *agentMemoryState, agentID string, zh bool, activeKind protocol.MemoryKind, createErr string) {
	myui.Column().
		Label("memory-composer").
		Style(style.Width(style.Percent(100)), style.Gap(6), style.Padding(8), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
				tInp := design.TextField(m.noteText, design.PickLocale(zh, "写入一条新记忆…", "Add a memory note..."), p)
				tInp.Label("memory-note-input").Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.FontSize(12))
				rInp := design.TextField(m.noteRepo, design.PickLocale(zh, "作用域（留空为 *）", "Scope (blank = *)"), p)
				rInp.Label("memory-note-repo").Style(style.Width(140), style.Height(28), style.FontSize(12))
				design.ActionButton(locales.CommonSave2(), design.ButtonPrimary, p).
					Label("memory-note-write").
					OnClick(func() {
						createAgentMemory(s, st, agentID)
					})
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				for _, k := range protocol.AllMemoryKinds {
					kind := k
					variant := design.ButtonGhost
					if activeKind == kind {
						variant = design.ButtonSecondary
					}
					design.ActionButton(string(kind), variant, p).
						Label("memory-kind-" + string(kind)).
						OnClick(func() {
							m.mu.Lock()
							m.noteKind = kind
							m.mu.Unlock()
							s.Bump()
						})
				}
			})
			if createErr != "" {
				myui.Text(createErr).Label("memory-create-error").Style(design.FontSans(), style.FontSize(11.5), style.TextColor(p.Berry))
			}
		})
}

func renderMemoryCard(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	agentID string,
	mem protocol.Memory,
	sourceMap map[string]protocol.MemorySourceInfo,
	confirmDelID string,
	confirmPreview *protocol.Preview,
	zh bool,
) {
	canForget := true
	if mem.Source != nil && *mem.Source != "" {
		if src, ok := sourceMap[*mem.Source]; ok && !src.CanForget {
			canForget = false
		}
	}
	scopeLabel := memoryScopeLabel(mem, zh)
	recallLabel := formatMemoryRecallCounter(mem.Recalled, mem.RecalledAt, zh)
	textColor := p.Ink
	if mem.Fading {
		textColor = p.Muted
	}

	myui.Column().
		Label("memory-"+mem.Id).
		Style(
			style.Width(style.Percent(100)),
			style.Gap(6),
			style.Padding(8, 10, 8, 10),
			style.Radius(8),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Start), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
					design.Text(mem.Text, design.RoleBody, p, style.TextColor(textColor))
					myui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
						design.Tag(string(mem.Kind), memoryKindTone(mem.Kind), p)
						design.Tag(scopeLabel, design.TagToneNeutral, p)
						design.Text(recallLabel, design.RoleCaption, p, style.TextColor(p.Muted))
					})
				})
				if canForget && confirmDelID != mem.Id {
					design.ActionButton(design.PickLocale(zh, "遗忘", "Forget"), design.ButtonGhost, p).
						Label("memory-forget-" + mem.Id).
						OnClick(func() {
							previewDeleteAgentMemory(s, st, agentID, mem.Id)
						})
				}
			})

			if confirmDelID == mem.Id {
				myui.Column().
					Label("memory-delete-preview-"+mem.Id).
					Style(style.Width(style.Percent(100)), style.Gap(6), style.Padding(6, 8, 6, 8), style.Radius(6), style.Background(p.BadSoft), style.BorderWidth(1), style.BorderColor(p.Berry)).
					Children(func() {
						if confirmPreview != nil && len(confirmPreview.Does) > 0 {
							for _, line := range confirmPreview.Does {
								design.Text(line, design.RoleMuted, p, style.TextColor(p.Berry))
							}
						} else {
							design.Text(design.PickLocale(zh, "确认删除该条记忆？", "Confirm forgetting this memory?"), design.RoleMuted, p, style.TextColor(p.Berry))
						}
						myui.Row().Style(style.Gap(6)).Children(func() {
							design.ActionButton(locales.CommonConfirmDelete(), design.ButtonDanger, p).
								Label("memory-delete-confirm-" + mem.Id).
								OnClick(func() {
									confirmDeleteAgentMemory(s, st, agentID, mem.Id)
								})
							design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).
								Label("memory-delete-cancel-" + mem.Id).
								OnClick(func() {
									m := st.memState()
									m.mu.Lock()
									m.confirmDeleteID = ""
									m.confirmDeletePreview = nil
									m.deleteErr = ""
									m.mu.Unlock()
									s.Bump()
								})
						})
					})
			}
		})
}
