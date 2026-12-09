// Package mobile wires VibeValley Mobile's shell and 6 touch screen controllers
// statically (zero global init() registration) for iOS, iPadOS, Android, and headless tests.
package mobile

import (
	"vibevalley.dev/vibevalley/internal/mobile/screens/board"
	"vibevalley.dev/vibevalley/internal/mobile/screens/chat"
	"vibevalley.dev/vibevalley/internal/mobile/screens/farm"
	"vibevalley.dev/vibevalley/internal/mobile/screens/inbox"
	"vibevalley.dev/vibevalley/internal/mobile/screens/notes"
	"vibevalley.dev/vibevalley/internal/mobile/screens/pairing"
	"vibevalley.dev/vibevalley/internal/mobile/shell"
)

// App bundles the mobile Shell and its statically wired screen controllers.
type App struct {
	Shell *shell.Shell
	Inbox *inbox.Screen
	Chat  *chat.Screen
	Board *board.Screen
	Notes *notes.Screen
	Farm  *farm.Screen
}

// NewApp constructs a statically wired VibeValley Mobile App.
func NewApp(opts shell.Options) *App {
	sh := shell.New(opts)
	app := &App{
		Shell: sh,
		Inbox: inbox.New(),
		Chat:  chat.New(),
		Board: board.New(),
		Notes: notes.New(),
		Farm:  farm.New(),
	}
	sh.RenderPairing = pairing.Render
	sh.RenderTab = func(s *shell.Shell, tab int) {
		switch tab {
		case shell.TabInbox:
			app.Inbox.Render(s)
		case shell.TabChat:
			app.Chat.Render(s)
		case shell.TabBoard:
			app.Board.Render(s)
		case shell.TabNotes:
			app.Notes.Render(s)
		case shell.TabFarm:
			app.Farm.Render(s)
		default:
			app.Inbox.Render(s)
		}
	}
	return app
}

// Close stops background tasks and closes network transports.
func (a *App) Close() {
	if a != nil && a.Shell != nil {
		a.Shell.Close()
	}
}
