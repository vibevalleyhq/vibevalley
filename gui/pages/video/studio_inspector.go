package video

import (
	"maps"
	"math"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
)

func renderMotionInspectorPanel(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	proj *motionCatalogEntry,
	activeTab string,
	selectedNodeID string,
	activeFile string,
	activeScript string,
	exportDigest string,
	exportBytes int,
	logs []motionActivityEntry,
) {
	actLogs := make([]InspectorActivityEntry, 0, len(logs))
	for _, entry := range logs {
		actLogs = append(actLogs, InspectorActivityEntry{
			Message: entry.Message,
			AtSecs:  entry.AtSecs,
		})
	}

	readRows := func() []InspectorOutlineRow {
		if proj.motionProject() == nil {
			return nil
		}
		curT, _, _ := st.LivePlayhead()
		mRows := proj.outlineAtLocked(curT)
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

	applyMotionProp := func(row InspectorOutlineRow, fn func(ov *nodePropOverride)) {
		if proj.motionProject() == nil {
			return
		}
		st.mu.Lock()
		if proj.NodeOverrides == nil {
			proj.NodeOverrides = make(map[string]nodePropOverride)
		}
		ov := proj.NodeOverrides[row.ID]
		fn(&ov)
		proj.NodeOverrides[row.ID] = ov
		st.mu.Unlock()
		st.bumpDomains(s, VideoDomainInspector)
		st.RepaintPlayhead()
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
			st.layout.InspectorTab = next
			st.mu.Unlock()
			st.bumpDomains(s, VideoDomainInspector)
		},
		OutlineSearch:  st.OutlineSearch,
		PropFillInput:  st.PropFillInput,
		PropTextInput:  st.PropTextInput,
		Rev:            st.inspectorRev,
		NodesScroll:    s.ScrollState("video:inspector:nodes:" + proj.ID),
		ScriptScroll:   s.ScrollState("video:inspector:script:" + proj.ID + ":" + activeFile),
		ActivityScroll: s.ScrollState("video:inspector:activity:" + proj.ID),
		ReadRows:       readRows,
		SelectedNodeID: selectedNodeID,
		ReadSelectedNodeID: func() string {
			return st.selectedNodeFast()
		},
		FoldedNodes: foldedCopy,
		OnToggleFold: func(id string) {
			st.mu.Lock()
			if st.FoldedNodes == nil {
				st.FoldedNodes = make(map[string]bool)
			}
			st.FoldedNodes[id] = !st.FoldedNodes[id]
			st.mu.Unlock()
			st.bumpDomains(s, VideoDomainInspector)
		},
		OnSelectNode: func(row InspectorOutlineRow) {
			st.mu.Lock()
			st.setSelectedNodeLocked(row.ID)
			st.PropFillInput.Set(row.FillHex)
			st.PropTextInput.Set(row.TextOrLabel)
			st.mu.Unlock()
			st.bumpDomains(s, VideoDomainInspector)
			st.RepaintPlayhead()
		},
		OnClearSelection: func() {
			st.mu.Lock()
			st.setSelectedNodeLocked("")
			st.mu.Unlock()
			st.bumpDomains(s, VideoDomainInspector)
			st.RepaintPlayhead()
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
			applyMotionProp(row, func(ov *nodePropOverride) {
				ov.HasX = true
				ov.X = next
			})
		},
		OnStepY: func(row InspectorOutlineRow, delta float64) {
			next := row.Y + delta*10
			applyMotionProp(row, func(ov *nodePropOverride) {
				ov.HasY = true
				ov.Y = next
			})
		},
		OnStepWH: func(row InspectorOutlineRow, delta float64) {
			nw := math.Max(10, row.W+delta*10)
			nh := math.Max(10, row.H+delta*10)
			applyMotionProp(row, func(ov *nodePropOverride) {
				ov.HasW, ov.W = true, nw
				ov.HasH, ov.H = true, nh
			})
		},
		OnStepOpacity: func(row InspectorOutlineRow, delta float64) {
			next := math.Max(0.05, math.Min(1.0, row.Opacity+delta*0.1))
			applyMotionProp(row, func(ov *nodePropOverride) {
				ov.HasOpacity = true
				ov.Opacity = next
			})
		},
		OnStepRotation: func(row InspectorOutlineRow, delta float64) {
			next := row.Rotation + delta*15
			applyMotionProp(row, func(ov *nodePropOverride) {
				ov.HasRot = true
				ov.Rotation = next
			})
		},
		OnApplyFill: func(row InspectorOutlineRow, hex string) {
			applyMotionProp(row, func(ov *nodePropOverride) {
				ov.FillHex = hex
			})
		},
		OnApplyText: func(row InspectorOutlineRow, text string) {
			applyMotionProp(row, func(ov *nodePropOverride) {
				ov.Text = text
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
