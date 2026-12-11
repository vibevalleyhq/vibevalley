package video

import (
	"maps"
	"math"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/pkg/motion"
)

func renderDollyInspectorPanel(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	proj *dollyCatalogEntry,
	activeTab string,
	selectedNodeID string,
	activeFile string,
	activeScript string,
	exportDigest string,
	exportBytes int,
	logs []dollyActivityEntry,
) {
	actLogs := make([]InspectorActivityEntry, 0, len(logs))
	for _, entry := range logs {
		actLogs = append(actLogs, InspectorActivityEntry{
			Message: entry.Message,
			AtSecs:  entry.AtSecs,
		})
	}

	readRows := func() []InspectorOutlineRow {
		if proj.Motion == nil {
			return nil
		}
		st.mu.Lock()
		curT := st.CurrentTime
		mRows := proj.outlineAtLocked(curT)
		st.mu.Unlock()
		out := make([]InspectorOutlineRow, 0, len(mRows))
		for _, r := range mRows {
			out = append(out, InspectorOutlineRow{
				ID:          r.ID,
				Kind:        r.Kind,
				Summary:     r.Summary,
				SourceLoc:   r.SourceLoc,
				Depth:       r.Depth,
				X:           r.X,
				Y:           r.Y,
				W:           r.W,
				H:           r.H,
				Opacity:     r.Opacity,
				Rotation:    r.Rotation,
				FillHex:     r.FillHex,
				TextOrLabel: r.Summary,
			})
		}
		return out
	}

	applyMotionProp := func(row InspectorOutlineRow, fn func(ov *nodePropOverride, node *motion.Node)) {
		if proj.Motion == nil {
			return
		}
		st.mu.Lock()
		if proj.NodeOverrides == nil {
			proj.NodeOverrides = make(map[string]nodePropOverride)
		}
		ov := proj.NodeOverrides[row.ID]
		node := findMotionNodeByID(proj.Motion, st.CurrentTime, row.ID)
		fn(&ov, node)
		proj.NodeOverrides[row.ID] = ov
		st.mu.Unlock()
		st.bump(s)
	}

	audioLbl := ""
	if len(proj.AudioTracks) > 0 {
		audioLbl = proj.AudioTracks[0].Label
	}
	st.mu.Lock()
	foldedCopy := make(map[string]bool, len(st.FoldedNodes))
	maps.Copy(foldedCopy, st.FoldedNodes)
	st.mu.Unlock()

	InspectorPanel(p, InspectorProps{
		ActiveTab: activeTab,
		OnSelectTab: func(next string) {
			st.mu.Lock()
			st.InspectorTab = next
			st.mu.Unlock()
			st.bump(s)
		},
		OutlineSearch:  st.OutlineSearch,
		PropFillInput:  st.PropFillInput,
		PropTextInput:  st.PropTextInput,
		Rev:            st.rev,
		ReadRows:       readRows,
		SelectedNodeID: selectedNodeID,
		ReadSelectedNodeID: func() string {
			st.mu.Lock()
			id := st.SelectedNodeID
			st.mu.Unlock()
			return id
		},
		FoldedNodes: foldedCopy,
		OnToggleFold: func(id string) {
			st.mu.Lock()
			if st.FoldedNodes == nil {
				st.FoldedNodes = make(map[string]bool)
			}
			st.FoldedNodes[id] = !st.FoldedNodes[id]
			st.mu.Unlock()
			st.bump(s)
		},
		OnSelectNode: func(row InspectorOutlineRow) {
			st.mu.Lock()
			st.SelectedNodeID = row.ID
			st.SyncedPropNodeID = row.ID
			st.PropFillInput.Set(row.FillHex)
			st.PropTextInput.Set(row.TextOrLabel)
			st.mu.Unlock()
			st.bump(s)
		},
		OnClearSelection: func() {
			st.mu.Lock()
			st.SelectedNodeID = ""
			st.mu.Unlock()
			st.bump(s)
		},
		Project: InspectorProjectSummary{
			Width:        proj.Width,
			Height:       proj.Height,
			RenderWidth:  proj.RenderWidth,
			RenderHeight: proj.RenderHeight,
			FPS:          EffectiveProjectFPS(proj),
			DurationSecs: proj.DurationSecs,
			SceneCount:   len(proj.Scenes),
			AudioLabel:   audioLbl,
		},
		OnStepX: func(row InspectorOutlineRow, delta float64) {
			next := row.X + delta*10
			applyMotionProp(row, func(ov *nodePropOverride, n *motion.Node) {
				ov.HasX = true
				ov.X = next
				if n != nil {
					n.Props.HasX = true
					n.Props.X = next
				}
			})
		},
		OnStepY: func(row InspectorOutlineRow, delta float64) {
			next := row.Y + delta*10
			applyMotionProp(row, func(ov *nodePropOverride, n *motion.Node) {
				ov.HasY = true
				ov.Y = next
				if n != nil {
					n.Props.HasY = true
					n.Props.Y = next
				}
			})
		},
		OnStepWH: func(row InspectorOutlineRow, delta float64) {
			nw := math.Max(10, row.W+delta*10)
			nh := math.Max(10, row.H+delta*10)
			applyMotionProp(row, func(ov *nodePropOverride, n *motion.Node) {
				ov.HasW, ov.W = true, nw
				ov.HasH, ov.H = true, nh
				if n != nil {
					n.Props.Width = nw
					n.Props.Height = nh
				}
			})
		},
		OnStepOpacity: func(row InspectorOutlineRow, delta float64) {
			next := math.Max(0.05, math.Min(1.0, row.Opacity+delta*0.1))
			applyMotionProp(row, func(ov *nodePropOverride, n *motion.Node) {
				ov.HasOpacity = true
				ov.Opacity = next
				if n != nil {
					n.Props.HasOpacity = true
					n.Props.Opacity = next
				}
			})
		},
		OnStepRotation: func(row InspectorOutlineRow, delta float64) {
			next := row.Rotation + delta*15
			applyMotionProp(row, func(ov *nodePropOverride, n *motion.Node) {
				ov.HasRot = true
				ov.Rotation = next
				if n != nil {
					n.Props.Rotation = next
				}
			})
		},
		OnApplyFill: func(row InspectorOutlineRow, hex string) {
			applyMotionProp(row, func(ov *nodePropOverride, n *motion.Node) {
				ov.FillHex = hex
				if n != nil {
					n.Props.Fill = hex
					if n.Kind == motion.KindTxt {
						n.Props.Color = hex
					}
				}
			})
		},
		OnApplyText: func(row InspectorOutlineRow, text string) {
			applyMotionProp(row, func(ov *nodePropOverride, n *motion.Node) {
				ov.Text = text
				if n != nil {
					n.Props.Text = text
				}
			})
		},
		ActiveFile:   activeFile,
		ScriptLang:   widgets.DetectCodeLanguage(activeFile),
		ActiveScript: activeScript,
		OnEvaluateScript: func() {
			st.evaluateProjectScript(s, proj, p.Dark)
		},
		OnCopyScript: func(code string) {
			platform.ClipboardWrite(code)
		},
		ExportDigest: exportDigest,
		ExportBytes:  exportBytes,
		ActivityLogs: actLogs,
		OnSeekActivity: func(atSecs float64) {
			st.seekTo(s, proj, atSecs)
		},
	})
}

func findMotionNodeByID(proj *motion.Project, tSecs float64, id string) *motion.Node {
	if proj == nil || id == "" {
		return nil
	}
	var walk func(n *motion.Node) *motion.Node
	walk = func(n *motion.Node) *motion.Node {
		if n == nil {
			return nil
		}
		if n.ID == id {
			return n
		}
		for _, ch := range n.Children {
			if hit := walk(ch); hit != nil {
				return hit
			}
		}
		return nil
	}
	for _, sc := range proj.Scenes {
		if tSecs >= sc.Start && tSecs <= sc.Start+sc.Duration {
			if sc.NodeByID != nil {
				if hit := sc.NodeByID[id]; hit != nil {
					return hit
				}
			}
			if hit := walk(sc.Root); hit != nil {
				return hit
			}
		}
	}
	for _, sc := range proj.Scenes {
		if sc.NodeByID != nil {
			if hit := sc.NodeByID[id]; hit != nil {
				return hit
			}
		}
		if hit := walk(sc.Root); hit != nil {
			return hit
		}
	}
	return nil
}
