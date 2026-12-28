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
		title := locales.OutboxNothingToClean()
		if !known {
			title = locales.OutboxCountsUnavailable()
		}
		s.NotifyInfo(title, "")
		return
	}
	c.preview, c.onCleared = preview, onCleared
	c.open.Set(true)
}

// RenderClearOutbox mounts the connector outbox confirmation dialog.
func (s *App) RenderClearOutbox(p design.Palette) {
	c := &s.outbox
	if c.open == nil {
		c.open = myui.NewSignal(false)
	}
	title, confirm := locales.OutboxClearTitle(), locales.OutboxClearConfirm()
	design.Dialog(c.open, design.DialogOptions{
		ID: clearLayer, Title: title, CloseLabel: locales.CommonClose(),
		Layers: s.Env.Layers,
		OnClose: func() {
			c.onCleared = nil
		},
		Body: func() {
			preview := c.preview
			msg := locales.OutboxClearMsgThis(int(preview.total))
			if preview.id == "all" {
				msg = locales.OutboxClearMsgAll(int(preview.total))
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
						s.NotifyInfo(title, locales.OutboxQueueChanged())
						return
					}
					reqID := protocol.ConnectorIDWeixin
					if preview.id != "" && preview.id != "all" {
						reqID = protocol.ConnectorID(preview.id)
					}
					c.busy = true
					s.RunAsync("connector-clear-outbox", func(parentCtx context.Context) {
						ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
						result, err := s.Bridge.Call(ctx, protocol.OpConnectorOutboxClear, protocol.ConnectorOutboxClearInput{Id: reqID})
						cancel()
						s.UpdateOnMain(func() {
							c.busy = false
							if err == nil && result.Id != reqID {
								err = errors.New(locales.OutboxNoConfirmation())
							}
							if err != nil {
								s.NotifyError(title, err)
								return
							}
							if done != nil {
								done(result)
							}
							s.NotifyInfo(locales.OutboxCleared(int(result.Dropped)), "")
						})
					})
				})
			})
		},
	}, p)
}
