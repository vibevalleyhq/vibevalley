package farm

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Page owns all reactive UI state and the retained 3D courtyard surface for the Farm route.
type Page struct {
	hudRev         *myui.Signal[uint64]
	ShopOpen       *myui.Signal[bool]
	Paused         bool
	AudioEnabled   bool
	selectedWorker string

	stageEl       myui.Element
	world         *engine.World
	surface       *engine.Surface
	lastFrame     *protocol.FarmFrame
	hover         string
	focus         engine.Plot
	focusIssueID  protocol.IssueId
	callout       myui.Rect
	lastMsg       string
	shopScroll    *myui.ScrollState
	shopView      protocol.FarmShopView
	shopBusy      bool
	repoTemplates []string
}

// New constructs a Farm page initialized with an empty courtyard and GPU surface.
func New() *Page {
	return newPage()
}
