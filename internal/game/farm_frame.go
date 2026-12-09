package game

import "vibevalley.dev/vibevalley/internal/protocol"

// SessionViewPlotKey returns the farm plot key for a SessionView (its issue, else itself).
func SessionViewPlotKey(s protocol.SessionView, issues []protocol.Issue) string {
	if id, ok := protocol.SessionIssueId(issues, s.Id); ok {
		return id
	}
	return s.Id
}

// SessionViewDoing returns the current action string of a working SessionView.
func SessionViewDoing(s protocol.SessionView) (string, bool) {
	if s.Phase.Tag == protocol.PhaseKindWorking && s.Phase.Working != nil {
		return string(s.Phase.Working.Doing.Action), true
	}
	return "", false
}

// SessionViewIsWorker reports whether s is a board or channel worker.
func SessionViewIsWorker(s protocol.SessionView) bool {
	return s.Controller == protocol.SessionControllerIssueBoard || s.Controller == protocol.SessionControllerChannel
}

// FarmSliceFrame assembles the multi-slice state for farm/diorama clients via shared pointers (zero copy).
type FarmSliceFrame struct {
	Seq      uint64
	Farm     *protocol.FarmFrame
	Board    *protocol.BoardSlice
	Sessions *protocol.SessionsSlice
	Inbox    *protocol.InboxSlice
	Collab   *protocol.CollabSlice
}

func NewFarmSliceFrame() FarmSliceFrame {
	return FarmSliceFrame{
		Farm: &protocol.FarmFrame{
			View: protocol.FarmView{
				Level: protocol.FarmLevel{Level: 1, Xp: 0, Need: 10},
				Plots: map[string]protocol.PlotView{},
				Plays: map[string]protocol.SessionPlayView{},
			},
			Effects: []protocol.GameEffect{},
		},
		Board:    &protocol.BoardSlice{Issues: []protocol.Issue{}},
		Sessions: &protocol.SessionsSlice{Sessions: []protocol.SessionView{}, Machines: []protocol.Machine{}},
		Inbox: &protocol.InboxSlice{
			Items: []protocol.InboxItem{},
			Call:  protocol.CallStateIdle,
		},
		Collab: &protocol.CollabSlice{Connectors: []protocol.ConnectorStatus{}},
	}
}

func FarmSliceFrameFromBundle(bundle protocol.SliceBundle) FarmSliceFrame {
	frame := NewFarmSliceFrame()
	if bundle.Seq > 0 {
		frame.Seq = uint64(bundle.Seq)
	}
	b := bundle.Board
	s := bundle.Sessions
	c := bundle.Collab
	i := bundle.Inbox
	f := bundle.Farm
	frame.ApplyBoard(&b)
	frame.ApplySessions(&s)
	frame.ApplyCollab(&c)
	frame.ApplyInbox(&i)
	frame.ApplyFarm(&f)
	return frame
}

func (f *FarmSliceFrame) ApplyBoard(board *protocol.BoardSlice) {
	if board.Seq > 0 && uint64(board.Seq) > f.Seq {
		f.Seq = uint64(board.Seq)
	}
	f.Board = board
}

func (f *FarmSliceFrame) ApplySessions(sessions *protocol.SessionsSlice) {
	if sessions.Seq > 0 && uint64(sessions.Seq) > f.Seq {
		f.Seq = uint64(sessions.Seq)
	}
	f.Sessions = sessions
}

func (f *FarmSliceFrame) ApplyCollab(collab *protocol.CollabSlice) {
	if collab.Seq > 0 && uint64(collab.Seq) > f.Seq {
		f.Seq = uint64(collab.Seq)
	}
	f.Collab = collab
}

func (f *FarmSliceFrame) ApplyInbox(inbox *protocol.InboxSlice) {
	if inbox.Seq > 0 && uint64(inbox.Seq) > f.Seq {
		f.Seq = uint64(inbox.Seq)
	}
	f.Inbox = inbox
}

func (f *FarmSliceFrame) ApplyFarm(farm *protocol.FarmFrame) {
	if farm.Seq > 0 && uint64(farm.Seq) > f.Seq {
		f.Seq = uint64(farm.Seq)
	}
	f.Farm = farm
}

func (f *FarmSliceFrame) Issues() []protocol.Issue             { return f.Board.Issues }
func (f *FarmSliceFrame) SessionViews() []protocol.SessionView { return f.Sessions.Sessions }
func (f *FarmSliceFrame) InboxItems() []protocol.InboxItem     { return f.Inbox.Items }
func (f *FarmSliceFrame) Call() protocol.CallState             { return f.Inbox.Call }
func (f *FarmSliceFrame) Effects() []protocol.GameEffect       { return f.Farm.Effects }
func (f *FarmSliceFrame) View() protocol.FarmView              { return f.Farm.View }
func (f *FarmSliceFrame) Progress() *protocol.Progress         { return f.Farm.Progress }
func (f *FarmSliceFrame) Chat() *protocol.Chat                 { return f.Collab.Chat }

func (f *FarmSliceFrame) StationOf(s protocol.SessionView) int32 {
	if p, ok := f.Farm.View.Plays[s.Id]; ok {
		return int32(p.Station)
	}
	return -1
}

func (f *FarmSliceFrame) PlotOf(s protocol.SessionView) (protocol.PlotView, bool) {
	p, ok := f.Farm.View.Plots[SessionViewPlotKey(s, f.Board.Issues)]
	return p, ok
}
