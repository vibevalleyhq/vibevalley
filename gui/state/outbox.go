package state

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type outboxPreview struct {
	id, counts string
	total      int64
}

type outboxConfirmation struct {
	open      *myui.Signal[bool]
	busy      bool
	preview   outboxPreview
	onCleared func(protocol.ConnectorOutboxClearResult)
}

func (s *App) outboxPreview(id string) (outboxPreview, bool) {
	preview := outboxPreview{id: id}
	if s.Bridge == nil || s.Store == nil || s.Store.Collab == nil {
		return preview, false
	}
	if status, _ := s.Bridge.Status(); status != bridge.ConnReady {
		return preview, false
	}
	c := s.Store.Collab.Peek()
	var counts []string
	for _, cs := range c.Connectors {
		if id != "all" && id != string(cs.Id) {
			continue
		}
		if cs.Pending < 0 {
			return preview, false
		}
		preview.total += cs.Pending
		counts = append(counts, fmt.Sprintf("%s (%d)", cs.Id, cs.Pending))
	}
	preview.counts = strings.Join(counts, " · ")
	return preview, len(counts) > 0 && (id != "all" || len(counts) == len(protocol.AllConnectorIDs))
}

const clearLayer = "confirm-outbox-clear"

// RequestClearOutbox is the only entry to clearing a queue, including from the command palette.
func (s *App) RequestClearOutbox(id string, onCleared func(protocol.ConnectorOutboxClearResult)) {
	if s == nil {
		return
	}
	if s.Port.RequestClearOutbox != nil {
		s.Port.RequestClearOutbox(id, onCleared)
		return
	}
	c := &s.outbox
	if c.open == nil {
		c.open = myui.NewSignal(false)
	}
	if c.busy || c.open.Peek() {
		return
	}
	preview, known := s.outboxPreview(id)
	if !known || preview.total == 0 {
		title := "没有待清理的消息"
		if !known {
			title = "无法确认待发条数，请刷新后重试"
		}
		if s.LocaleCode() == "en" {
			title = "No pending messages"
			if !known {
				title = "Message counts unavailable. Refresh and try again."
			}
		}
		s.NotifyInfo(title, "")
		return
	}
	c.preview, c.onCleared = preview, onCleared
	s.Env.Layers.Push(design.LayerEntry{ID: clearLayer, Kind: design.LayerModal, CloseOnEscape: true, CloseOnOutside: true, TrapFocus: true, OnDismiss: func() { c.open.Set(false) }})
	c.open.Set(true)
}

// RenderClearOutbox mounts the connector outbox confirmation dialog.
func (s *App) RenderClearOutbox(p design.Palette) {
	c := &s.outbox
	if c.open == nil {
		c.open = myui.NewSignal(false)
	}
	en := s.LocaleCode() == "en"
	title, confirm := "清理未投递消息", "确认清理"
	if en {
		title, confirm = "Clear undelivered messages", "Confirm clear"
	}
	design.Dialog(c.open, design.DialogOptions{
		ID: clearLayer, Title: title, CloseLabel: locales.CommonClose(),
		OnClose: func() {
			s.Env.Layers.Remove(clearLayer)
			c.onCleared = nil
		},
		Body: func() {
			preview := c.preview
			scope := "此渠道"
			if preview.id == "all" {
				scope = "全部渠道"
			}
			msg := fmt.Sprintf("将永久删除%s的 %d 条待发消息。删除后将无法投递或恢复。", scope, preview.total)
			if en {
				scope = "this connector"
				if preview.id == "all" {
					scope = "all connectors"
				}
				msg = fmt.Sprintf("Permanently delete %d pending messages from %s? They cannot be delivered or restored.", preview.total, scope)
			}
			design.Text(msg, design.RoleBody, p)
			design.Text(preview.counts, design.RoleMuted, p)
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End), style.Gap(8), style.MarginTop(12)).Children(func() {
				design.ActionButton(locales.CommonCancel(), design.ButtonSecondary, p).AutoFocus().OnClick(func() { c.open.Set(false) })
				design.ActionButton(confirm, design.ButtonDanger, p).OnClick(func() {
					if c.busy || !c.open.Peek() {
						return
					}
					done := c.onCleared
					c.open.Set(false)
					if now, known := s.outboxPreview(preview.id); !known || now != preview {
						msg := "队列状态已变化，请重新确认。"
						if en {
							msg = "The queue changed. Review it again."
						}
						s.NotifyInfo(title, msg)
						return
					}
					c.busy = true
					s.RunAsync("connector-clear-outbox", func(parentCtx context.Context) {
						ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
						result, err := s.Bridge.Call(ctx, protocol.OpConnectorOutboxClear, protocol.ConnectorOutboxClearInput{Id: preview.id})
						cancel()
						s.UpdateOnMain(func() {
							c.busy = false
							if err == nil && result.Id != preview.id {
								msg := "未收到清理回执，请刷新队列。"
								if en {
									msg = "No confirmation received. Refresh the queue."
								}
								err = errors.New(msg)
							}
							if err != nil {
								s.NotifyError(title, err)
								return
							}
							if done != nil {
								done(result)
							}
							msg := fmt.Sprintf("已清理 %d 条未投递消息", result.Dropped)
							if en {
								msg = fmt.Sprintf("Cleared %d undelivered messages", result.Dropped)
							}
							s.NotifyInfo(msg, "")
						})
					})
				})
			})
		},
	}, p)
}
