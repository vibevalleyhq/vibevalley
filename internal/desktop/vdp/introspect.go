package vdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	defaultVDPWidth      float32 = 1440
	defaultVDPHeight     float32 = 900
	defaultWaitTimeoutMS uint64  = 15000
	waitPollInterval             = 50 * time.Millisecond
)

// SetWindow binds the live MyGo window to the VDP gate for sizing, resize, and UI thread updates.
func (g *Gate) SetWindow(win *mygo.Window) {
	g.mu.Lock()
	g.window = win
	g.mu.Unlock()
}

// SetTester binds an explicit myui.Tester driver to the VDP gate (ideal for headless tests or embedded drivers).
func (g *Gate) SetTester(t *myui.Tester) {
	g.driverMu.Lock()
	g.tester = t
	g.driverMu.Unlock()
}

// SetRootProvider registers a dynamic provider returning the active myui.Tester for VDP commands.
func (g *Gate) SetRootProvider(fn func() *myui.Tester) {
	g.driverMu.Lock()
	g.rootProvider = fn
	g.driverMu.Unlock()
}

func (g *Gate) viewportSize() (float32, float32) {
	g.mu.RLock()
	w, h := g.width, g.height
	win := g.window
	g.mu.RUnlock()

	if win == nil && g.sh != nil && g.sh.Host != nil {
		win = g.sh.Host.MainWindow()
	}
	if win != nil && !win.IsDestroyed() {
		if cw, ch := win.ContentSize(); cw > 0 && ch > 0 {
			return float32(cw), float32(ch)
		}
	}
	if w <= 0 {
		w = defaultVDPWidth
	}
	if h <= 0 {
		h = defaultVDPHeight
	}
	return w, h
}

func (g *Gate) resolveDriverLocked() (*myui.Tester, error) {
	if g.rootProvider != nil {
		if t := g.rootProvider(); t != nil {
			return t, nil
		}
	}
	if g.sh != nil {
		if t := g.sh.VDPRoot(); t != nil {
			return t, nil
		}
	}
	if g.tester != nil {
		return g.tester, nil
	}
	if g.lazyTester == nil {
		if g.sh == nil {
			return nil, errors.New("vdp: shell is nil")
		}
		w, h := g.viewportSize()
		g.lazyTester = myui.NewTester(g.sh.View, w, h)
	}
	return g.lazyTester, nil
}

// withDriver executes fn with an up-to-date *myui.Tester, serialized and dispatched onto the UI thread when live.
func (g *Gate) withDriver(ctx context.Context, fn func(t *myui.Tester) error) error {
	g.driverMu.Lock()
	defer g.driverMu.Unlock()

	var fnErr error
	run := func() {
		t, err := g.resolveDriverLocked()
		if err != nil {
			fnErr = err
			return
		}
		t.Frame()
		fnErr = fn(t)
	}
	if g.sh != nil {
		if err := g.sh.RunOnUI(ctx, run); err != nil {
			return err
		}
		return fnErr
	}
	run()
	return fnErr
}

func (g *Gate) notifyUIUpdated(ctx context.Context) {
	if g.sh == nil {
		return
	}
	if g.sh.Host != nil {
		_ = g.sh.RunOnUI(ctx, func() {
			g.sh.Host.Invalidate()
		})
	}
}

func accessRoleName(r myui.AccessRole) string {
	switch r {
	case myui.RoleButton:
		return "button"
	case myui.RoleToggleButton:
		return "togglebutton"
	case myui.RoleTextField:
		return "textbox"
	case myui.RoleText:
		return "text"
	case myui.RoleCheckBox:
		return "checkbox"
	case myui.RoleSwitch:
		return "switch"
	case myui.RoleRadio:
		return "radio"
	case myui.RoleRadioGroup:
		return "radiogroup"
	case myui.RoleComboBox:
		return "combobox"
	case myui.RoleListBox:
		return "listbox"
	case myui.RoleOption:
		return "option"
	case myui.RoleList:
		return "list"
	case myui.RoleListItem:
		return "listitem"
	case myui.RoleMenu:
		return "menu"
	case myui.RoleMenuBar:
		return "menubar"
	case myui.RoleMenuButton:
		return "menubutton"
	case myui.RoleMenuItem:
		return "menuitem"
	case myui.RoleMenuItemCheckBox:
		return "menuitemcheckbox"
	case myui.RoleMenuItemRadio:
		return "menuitemradio"
	case myui.RoleDialog:
		return "dialog"
	case myui.RoleAlertDialog:
		return "alertdialog"
	case myui.RoleAlert:
		return "alert"
	case myui.RoleTab:
		return "tab"
	case myui.RoleTabList:
		return "tablist"
	case myui.RoleTabPanel:
		return "tabpanel"
	case myui.RoleToolbar:
		return "toolbar"
	case myui.RoleTooltip:
		return "tooltip"
	case myui.RoleHeading:
		return "heading"
	case myui.RoleLink:
		return "link"
	case myui.RoleImage:
		return "image"
	case myui.RoleTree:
		return "tree"
	case myui.RoleTreeItem:
		return "treeitem"
	case myui.RoleTable:
		return "table"
	case myui.RoleGrid:
		return "grid"
	case myui.RoleRow:
		return "row"
	case myui.RoleCell:
		return "cell"
	case myui.RoleSlider:
		return "slider"
	case myui.RoleMeter:
		return "meter"
	case myui.RoleSeparator:
		return "separator"
	case myui.RoleNavigation:
		return "navigation"
	case myui.RoleMain:
		return "main"
	case myui.RoleRegion:
		return "region"
	case myui.RoleForm:
		return "form"
	case myui.RoleDisclosure:
		return "disclosure"
	case myui.RoleGroup:
		return "group"
	default:
		return "node"
	}
}

func isAccessPressable(a myui.AccessInfo) bool {
	if a.Disabled {
		return false
	}
	switch a.Role {
	case myui.RoleButton,
		myui.RoleToggleButton,
		myui.RoleCheckBox,
		myui.RoleSwitch,
		myui.RoleRadio,
		myui.RoleLink,
		myui.RoleMenuItem,
		myui.RoleMenuItemCheckBox,
		myui.RoleMenuItemRadio,
		myui.RoleMenuButton,
		myui.RoleOption,
		myui.RoleTab,
		myui.RoleTreeItem,
		myui.RoleDisclosure,
		myui.RoleListItem:
		return true
	default:
		return a.Focusable
	}
}

type flatNode struct {
	testID      string
	role        string
	text        string
	value       string
	placeholder string
	description string
	bounds      protocol.VdpUiBounds
	pressable   bool
	focused     bool
	offscreen   bool
}

func collectFlatNodes(t *myui.Tester) []flatNode {
	infos := t.AccessAll()
	nodes := make([]flatNode, 0, len(infos)+16)
	seenTexts := make(map[string]bool, len(infos))

	for _, a := range infos {
		if a.Offscreen && a.Bounds.W <= 0 && a.Bounds.H <= 0 {
			continue
		}
		role := accessRoleName(a.Role)
		text := a.Value
		if text == "" {
			text = a.Name
		}
		if text == "" {
			text = a.Placeholder
		}
		if a.Name != "" {
			seenTexts[a.Name] = true
		}
		if a.Value != "" {
			seenTexts[a.Value] = true
		}
		nodes = append(nodes, flatNode{
			testID:      a.Name,
			role:        role,
			text:        text,
			value:       a.Value,
			placeholder: a.Placeholder,
			description: a.Description,
			bounds: protocol.VdpUiBounds{
				X:      a.Bounds.X,
				Y:      a.Bounds.Y,
				Width:  a.Bounds.W,
				Height: a.Bounds.H,
			},
			pressable: isAccessPressable(a),
			focused:   a.Focused,
			offscreen: a.Offscreen,
		})
	}

	// Include visible non-interactive text nodes from t.Texts() not already present in AccessAll().
	for _, txt := range t.Texts() {
		trimmed := strings.TrimSpace(txt)
		if trimmed == "" || seenTexts[txt] || seenTexts[trimmed] {
			continue
		}
		seenTexts[txt] = true
		r, ok := t.Find(txt)
		if !ok {
			continue
		}
		nodes = append(nodes, flatNode{
			role: "text",
			text: txt,
			bounds: protocol.VdpUiBounds{
				X:      r.X,
				Y:      r.Y,
				Width:  r.W,
				Height: r.H,
			},
		})
	}
	return nodes
}

func (n flatNode) toVdpUiNode(route string) protocol.VdpUiNode {
	role := n.role
	pressable := n.pressable
	b := n.bounds
	node := protocol.VdpUiNode{
		Role:      &role,
		Bounds:    &b,
		Pressable: &pressable,
	}
	if n.testID != "" {
		tid := n.testID
		node.TestId = &tid
	}
	if n.text != "" {
		txt := n.text
		node.Text = &txt
	}
	if route != "" {
		rt := route
		node.Route = &rt
	}
	return node
}

func (n flatNode) toVdpLayoutNode(idx int) protocol.VdpLayoutNode {
	id := n.testID
	if id == "" {
		id = fmt.Sprintf("%s-%d", n.role, idx)
	}
	surface := "main"
	b := n.bounds
	lb := n.bounds
	ln := protocol.VdpLayoutNode{
		ID:          id,
		Role:        n.role,
		Surface:     &surface,
		Bounds:      &b,
		LocalBounds: &lb,
		Pressable:   n.pressable,
	}
	if n.text != "" {
		txt := n.text
		ln.Text = &txt
	}
	if n.focused {
		f := true
		ln.Focused = &f
	}
	return ln
}

func boundsContains(outer, inner protocol.VdpUiBounds) bool {
	if outer.Width <= 0 || outer.Height <= 0 || inner.Width <= 0 || inner.Height <= 0 {
		return false
	}
	outerArea := outer.Width * outer.Height
	innerArea := inner.Width * inner.Height
	if outerArea <= innerArea {
		return false
	}
	const eps float32 = 1.0
	return inner.X >= outer.X-eps &&
		inner.Y >= outer.Y-eps &&
		inner.X+inner.Width <= outer.X+outer.Width+eps &&
		inner.Y+inner.Height <= outer.Y+outer.Height+eps
}

func buildHierarchy(nodes []flatNode, route string, maxDepth int) []protocol.VdpUiNode {
	if len(nodes) == 0 {
		return []protocol.VdpUiNode{}
	}
	parentIdx := make([]int, len(nodes))
	childrenIdx := make([][]int, len(nodes))
	for i := range nodes {
		parentIdx[i] = -1
		bestParent := -1
		var bestArea float32
		for j := range nodes {
			if i == j {
				continue
			}
			if boundsContains(nodes[j].bounds, nodes[i].bounds) {
				area := nodes[j].bounds.Width * nodes[j].bounds.Height
				if bestParent == -1 || area < bestArea {
					bestParent = j
					bestArea = area
				}
			}
		}
		if bestParent >= 0 {
			parentIdx[i] = bestParent
			childrenIdx[bestParent] = append(childrenIdx[bestParent], i)
		}
	}

	var build func(idx, depth int) protocol.VdpUiNode
	build = func(idx, depth int) protocol.VdpUiNode {
		out := nodes[idx].toVdpUiNode(route)
		if (maxDepth <= 0 || depth < maxDepth) && len(childrenIdx[idx]) > 0 {
			kids := make([]protocol.VdpUiNode, 0, len(childrenIdx[idx]))
			for _, ci := range childrenIdx[idx] {
				kids = append(kids, build(ci, depth+1))
			}
			out.Children = &kids
		}
		return out
	}

	roots := make([]protocol.VdpUiNode, 0)
	for i := range nodes {
		if parentIdx[i] == -1 {
			roots = append(roots, build(i, 1))
		}
	}
	return roots
}

func (g *Gate) currentRoute() string {
	if g.sh == nil {
		return ""
	}
	return string(g.sh.Route)
}

func (g *Gate) handleUIGetTree(ctx context.Context, req CommandRequest) CommandResponse {
	var p protocol.VdpUiGetTreeParams
	if len(req.Params) > 0 {
		_ = json.Unmarshal(req.Params, &p)
	}
	maxDepth := 0
	if p.MaxDepth != nil {
		maxDepth = int(*p.MaxDepth)
	}
	viewName := "main"
	if p.View != nil && *p.View != "" {
		viewName = *p.View
	}

	var nodes []protocol.VdpUiNode
	route := g.currentRoute()
	if err := g.withDriver(ctx, func(t *myui.Tester) error {
		flat := collectFlatNodes(t)
		nodes = buildHierarchy(flat, route, maxDepth)
		return nil
	}); err != nil {
		return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
	}
	return okResp(req.ID, protocol.VdpUiTreeResult{
		View:  viewName,
		Route: &route,
		Nodes: nodes,
	})
}

func (g *Gate) handleUIDumpLayout(ctx context.Context, req CommandRequest) CommandResponse {
	var p protocol.VdpUiDumpLayoutParams
	if len(req.Params) > 0 {
		_ = json.Unmarshal(req.Params, &p)
	}
	w, h := g.viewportSize()
	route := g.currentRoute()
	themeDark := g.sh != nil && g.sh.ThemeChoice == "dark"

	var children []protocol.VdpLayoutNode
	if err := g.withDriver(ctx, func(t *myui.Tester) error {
		flat := collectFlatNodes(t)
		children = make([]protocol.VdpLayoutNode, 0, len(flat))
		for i, fn := range flat {
			children = append(children, fn.toVdpLayoutNode(i))
		}
		return nil
	}); err != nil {
		return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
	}

	surface := "main"
	rootBounds := protocol.VdpUiBounds{X: 0, Y: 0, Width: w, Height: h}
	rootSurface := protocol.VdpLayoutNode{
		ID:          "main",
		Role:        "root",
		Surface:     &surface,
		Bounds:      &rootBounds,
		LocalBounds: &rootBounds,
		Children:    &children,
	}
	return okResp(req.ID, protocol.VdpUiDumpLayoutResult{
		Viewport:    rootBounds,
		ScaleFactor: 1.0,
		ThemeDark:   themeDark,
		Route:       &route,
		Surfaces:    []protocol.VdpLayoutNode{rootSurface},
	})
}

type uiQueryFilter struct {
	TestID string `json:"testId,omitempty"`
	Label  string `json:"label,omitempty"`
	Text   string `json:"text,omitempty"`
	Role   string `json:"role,omitempty"`
	View   string `json:"view,omitempty"`
}

func (f uiQueryFilter) effectiveTestID() string {
	if f.TestID != "" {
		return f.TestID
	}
	return f.Label
}

func queryNodesOnTester(t *myui.Tester, route string, f uiQueryFilter) []protocol.VdpUiNode {
	flat := collectFlatNodes(t)
	wantID := strings.ToLower(strings.TrimSpace(f.effectiveTestID()))
	wantText := strings.ToLower(strings.TrimSpace(f.Text))
	wantRole := strings.ToLower(strings.TrimSpace(f.Role))

	var exact, partial []protocol.VdpUiNode
	for _, fn := range flat {
		if wantRole != "" && strings.ToLower(fn.role) != wantRole {
			continue
		}
		if wantText != "" {
			hay := strings.ToLower(fn.text + "\n" + fn.value + "\n" + fn.placeholder + "\n" + fn.description)
			if !strings.Contains(hay, wantText) {
				continue
			}
		}
		if wantID != "" {
			lowID := strings.ToLower(fn.testID)
			if lowID == wantID {
				exact = append(exact, fn.toVdpUiNode(route))
				continue
			}
			if strings.Contains(lowID, wantID) {
				partial = append(partial, fn.toVdpUiNode(route))
			}
			continue
		}
		exact = append(exact, fn.toVdpUiNode(route))
	}

	out := append(exact, partial...)
	// Fallback to t.Find(label) so plain labeled layout containers (e.g. Column().Label("...")) are always discoverable.
	if len(out) == 0 && f.effectiveTestID() != "" && wantRole == "" {
		rawID := strings.TrimSpace(f.effectiveTestID())
		if r, ok := t.Find(rawID); ok {
			if wantText == "" || strings.Contains(strings.ToLower(rawID), wantText) {
				b := protocol.VdpUiBounds{X: r.X, Y: r.Y, Width: r.W, Height: r.H}
				role := "group"
				pressable := false
				node := protocol.VdpUiNode{
					TestId:    &rawID,
					Role:      &role,
					Bounds:    &b,
					Pressable: &pressable,
				}
				if route != "" {
					rt := route
					node.Route = &rt
				}
				out = append(out, node)
			}
		}
	}
	return out
}

func (g *Gate) handleUIQuery(ctx context.Context, req CommandRequest) CommandResponse {
	var f uiQueryFilter
	if len(req.Params) > 0 {
		_ = json.Unmarshal(req.Params, &f)
	}
	viewName := "main"
	if f.View != "" {
		viewName = f.View
	}
	route := g.currentRoute()
	var matched []protocol.VdpUiNode
	if err := g.withDriver(ctx, func(t *myui.Tester) error {
		matched = queryNodesOnTester(t, route, f)
		return nil
	}); err != nil {
		return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
	}
	if matched == nil {
		matched = []protocol.VdpUiNode{}
	}
	return okResp(req.ID, struct {
		View  string               `json:"view"`
		Route string               `json:"route,omitempty"`
		Count int                  `json:"count"`
		Nodes []protocol.VdpUiNode `json:"nodes"`
	}{
		View:  viewName,
		Route: route,
		Count: len(matched),
		Nodes: matched,
	})
}

func (g *Gate) handleUIPress(ctx context.Context, req CommandRequest) CommandResponse {
	var p struct {
		TestID string   `json:"testId,omitempty"`
		Label  string   `json:"label,omitempty"`
		View   string   `json:"view,omitempty"`
		X      *float32 `json:"x,omitempty"`
		Y      *float32 `json:"y,omitempty"`
	}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return CommandResponse{ID: req.ID, OK: false, Error: fmt.Sprintf("invalid UI.press params: %v", err)}
		}
	}
	target := strings.TrimSpace(p.TestID)
	if target == "" {
		target = strings.TrimSpace(p.Label)
	}
	viewName := "main"
	if p.View != "" {
		viewName = p.View
	}
	// Smoke probe with empty params succeeds gracefully.
	if target == "" && (p.X == nil || p.Y == nil) {
		return okResp(req.ID, protocol.VdpUiPressResult{
			View:    viewName,
			TestId:  "",
			Pressed: false,
		})
	}

	if err := g.withDriver(ctx, func(t *myui.Tester) error {
		if target != "" {
			if err := t.Click(target); err != nil {
				if r, ok := t.Find(target); ok && r.W > 0 && r.H > 0 {
					t.ClickAt(r.Center())
				} else {
					return fmt.Errorf("vdp: UI.press %q not found: %w", target, err)
				}
			}
			t.Frame()
			return nil
		}
		t.ClickAt(myui.Point{X: *p.X, Y: *p.Y})
		t.Frame()
		return nil
	}); err != nil {
		return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
	}
	g.notifyUIUpdated(ctx)
	return okResp(req.ID, protocol.VdpUiPressResult{
		View:    viewName,
		TestId:  target,
		Pressed: true,
	})
}

func (g *Gate) handleUIWaitFor(ctx context.Context, req CommandRequest) CommandResponse {
	var p struct {
		TestID    string  `json:"testId,omitempty"`
		Label     string  `json:"label,omitempty"`
		Text      string  `json:"text,omitempty"`
		Role      string  `json:"role,omitempty"`
		View      string  `json:"view,omitempty"`
		State     string  `json:"state,omitempty"`
		TimeoutMS *uint64 `json:"timeoutMs,omitempty"`
	}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return CommandResponse{ID: req.ID, OK: false, Error: fmt.Sprintf("invalid UI.waitFor params: %v", err)}
		}
	}
	viewName := "main"
	if p.View != "" {
		viewName = p.View
	}
	filter := uiQueryFilter{
		TestID: p.TestID,
		Label:  p.Label,
		Text:   p.Text,
		Role:   p.Role,
		View:   viewName,
	}
	if filter.effectiveTestID() == "" && strings.TrimSpace(filter.Text) == "" && strings.TrimSpace(filter.Role) == "" {
		return okResp(req.ID, protocol.VdpUiWaitForResult{
			View:      viewName,
			Matched:   true,
			ElapsedMs: 0,
		})
	}

	timeoutMS := defaultWaitTimeoutMS
	if p.TimeoutMS != nil && *p.TimeoutMS > 0 {
		timeoutMS = *p.TimeoutMS
	}
	wantHidden := strings.EqualFold(p.State, "hidden") || strings.EqualFold(p.State, "detached")
	start := time.Now()
	deadline := start.Add(time.Duration(timeoutMS) * time.Millisecond)

	for {
		var matched []protocol.VdpUiNode
		route := g.currentRoute()
		if err := g.withDriver(ctx, func(t *myui.Tester) error {
			matched = queryNodesOnTester(t, route, filter)
			return nil
		}); err != nil {
			return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
		}

		elapsed := uint64(time.Since(start).Milliseconds())
		if wantHidden {
			if len(matched) == 0 {
				return okResp(req.ID, protocol.VdpUiWaitForResult{
					View:      viewName,
					Matched:   true,
					ElapsedMs: elapsed,
				})
			}
		} else if len(matched) > 0 {
			first := matched[0]
			return okResp(req.ID, protocol.VdpUiWaitForResult{
				View:      viewName,
				Matched:   true,
				Node:      &first,
				ElapsedMs: elapsed,
			})
		}

		if time.Now().After(deadline) {
			return CommandResponse{
				ID:    req.ID,
				OK:    false,
				Error: fmt.Sprintf("vdp: UI.waitFor timed out after %dms (testId=%q text=%q state=%q)", timeoutMS, filter.effectiveTestID(), filter.Text, p.State),
			}
		}

		timer := time.NewTimer(waitPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return CommandResponse{ID: req.ID, OK: false, Error: ctx.Err().Error()}
		case <-timer.C:
		}
	}
}

func (g *Gate) handleUIInspectAt(ctx context.Context, req CommandRequest) CommandResponse {
	var p struct {
		X float32 `json:"x"`
		Y float32 `json:"y"`
	}
	if len(req.Params) > 0 {
		_ = json.Unmarshal(req.Params, &p)
	}
	route := g.currentRoute()
	var best *flatNode
	var bestArea float32

	if err := g.withDriver(ctx, func(t *myui.Tester) error {
		for _, fn := range collectFlatNodes(t) {
			b := fn.bounds
			if b.Width <= 0 || b.Height <= 0 {
				continue
			}
			if p.X >= b.X && p.X <= b.X+b.Width && p.Y >= b.Y && p.Y <= b.Y+b.Height {
				area := b.Width * b.Height
				if best == nil || area <= bestArea {
					cp := fn
					best = &cp
					bestArea = area
				}
			}
		}
		return nil
	}); err != nil {
		return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
	}

	if best == nil {
		return okResp(req.ID, protocol.VdpUiInspectAtResult{Hit: false})
	}
	surface := "main"
	role := best.role
	b := best.bounds
	res := protocol.VdpUiInspectAtResult{
		Hit:     true,
		Surface: &surface,
		Role:    &role,
		Route:   &route,
		Bounds:  &b,
	}
	if best.testID != "" {
		tid := best.testID
		res.TestId = &tid
	}
	if best.text != "" {
		txt := best.text
		res.Text = &txt
	}
	return okResp(req.ID, res)
}

func (g *Gate) handleInputTypeText(ctx context.Context, req CommandRequest) CommandResponse {
	var p struct {
		Text   string `json:"text"`
		TestID string `json:"testId,omitempty"`
		Label  string `json:"label,omitempty"`
		Clear  bool   `json:"clear,omitempty"`
		Submit bool   `json:"submit,omitempty"`
	}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return CommandResponse{ID: req.ID, OK: false, Error: fmt.Sprintf("invalid Input.typeText params: %v", err)}
		}
	}
	target := strings.TrimSpace(p.TestID)
	if target == "" {
		target = strings.TrimSpace(p.Label)
	}
	if p.Text == "" && target == "" && !p.Submit {
		return okResp(req.ID, protocol.VdpInputResult{Handled: false})
	}

	if err := g.withDriver(ctx, func(t *myui.Tester) error {
		if target != "" {
			if err := t.Focus(target); err != nil {
				if clickErr := t.Click(target); clickErr != nil {
					if r, ok := t.Find(target); ok && r.W > 0 && r.H > 0 {
						t.ClickAt(r.Center())
					} else {
						return fmt.Errorf("vdp: Input.typeText target %q not found: %w", target, err)
					}
				}
			}
			g.focusedTarget = target
		} else if active, _ := t.TextInputActive(); !active {
			// Auto-focus the last targeted input or the first visible focusable text field.
			if g.focusedTarget != "" && t.Focus(g.focusedTarget) == nil {
				// restored focus
			} else {
				for _, a := range t.AccessAll() {
					if a.Role == myui.RoleTextField && !a.Disabled && !a.Offscreen && a.Bounds.W > 0 && a.Bounds.H > 0 {
						if a.Name == "" || t.Focus(a.Name) != nil {
							t.ClickAt(a.Bounds.Center())
						} else {
							g.focusedTarget = a.Name
						}
						break
					}
				}
			}
		}
		if p.Clear {
			t.Key(myui.Cmd, myui.KeyA)
			t.Key(0, myui.KeyBackspace)
		}
		if p.Text != "" {
			t.Type(p.Text)
		}
		if p.Submit {
			t.Key(0, myui.KeyEnter)
		}
		t.Frame()
		return nil
	}); err != nil {
		return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
	}
	g.notifyUIUpdated(ctx)
	return okResp(req.ID, protocol.VdpInputResult{Handled: true})
}

func parseVDPKeyChord(spec string) (myui.Modifiers, myui.Key, bool) {
	raw := strings.TrimSpace(spec)
	if raw == "" {
		return 0, myui.KeyUnknown, false
	}
	parts := strings.Split(raw, "+")
	var mods myui.Modifiers
	keyToken := parts[len(parts)-1]
	for _, mod := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(mod)) {
		case "shift":
			mods |= myui.Shift
		case "ctrl", "control":
			mods |= myui.Ctrl
		case "alt", "opt", "option":
			mods |= myui.Alt
		case "cmd", "command", "meta", "super":
			mods |= myui.Super
		case "mod":
			mods |= myui.Cmd
		}
	}
	k, ok := parseSingleVDPKey(strings.TrimSpace(keyToken))
	return mods, k, ok
}

func parseSingleVDPKey(tok string) (myui.Key, bool) {
	switch strings.ToLower(tok) {
	case "enter", "return":
		return myui.KeyEnter, true
	case "escape", "esc":
		return myui.KeyEscape, true
	case "backspace":
		return myui.KeyBackspace, true
	case "tab":
		return myui.KeyTab, true
	case "space", " ":
		return myui.KeySpace, true
	case "delete", "del":
		return myui.KeyDelete, true
	case "insert":
		return myui.KeyInsert, true
	case "home":
		return myui.KeyHome, true
	case "end":
		return myui.KeyEnd, true
	case "pageup", "pgup":
		return myui.KeyPageUp, true
	case "pagedown", "pgdn":
		return myui.KeyPageDown, true
	case "left", "arrowleft":
		return myui.KeyLeft, true
	case "right", "arrowright":
		return myui.KeyRight, true
	case "up", "arrowup":
		return myui.KeyUp, true
	case "down", "arrowdown":
		return myui.KeyDown, true
	case "f1":
		return myui.KeyF1, true
	case "f2":
		return myui.KeyF2, true
	case "f3":
		return myui.KeyF3, true
	case "f4":
		return myui.KeyF4, true
	case "f5":
		return myui.KeyF5, true
	case "f6":
		return myui.KeyF6, true
	case "f7":
		return myui.KeyF7, true
	case "f8":
		return myui.KeyF8, true
	case "f9":
		return myui.KeyF9, true
	case "f10":
		return myui.KeyF10, true
	case "f11":
		return myui.KeyF11, true
	case "f12":
		return myui.KeyF12, true
	case "-":
		return myui.KeyMinus, true
	case "=":
		return myui.KeyEqual, true
	case ",":
		return myui.KeyComma, true
	case ".":
		return myui.KeyPeriod, true
	case "/":
		return myui.KeySlash, true
	case ";":
		return myui.KeySemicolon, true
	case "'":
		return myui.KeyQuote, true
	case "[":
		return myui.KeyBracketLeft, true
	case "]":
		return myui.KeyBracketRight, true
	case "\\":
		return myui.KeyBackslash, true
	case "`":
		return myui.KeyBackquote, true
	}
	if len(tok) == 1 {
		ch := tok[0]
		if ch >= 'a' && ch <= 'z' {
			return myui.KeyA + myui.Key(ch-'a'), true
		}
		if ch >= 'A' && ch <= 'Z' {
			return myui.KeyA + myui.Key(ch-'A'), true
		}
		if ch >= '0' && ch <= '9' {
			return myui.Key0 + myui.Key(ch-'0'), true
		}
	}
	return myui.KeyUnknown, false
}

func (g *Gate) handleInputDispatchKey(ctx context.Context, req CommandRequest) CommandResponse {
	var p struct {
		Keys   string `json:"keys"`
		TestID string `json:"testId,omitempty"`
		Label  string `json:"label,omitempty"`
	}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return CommandResponse{ID: req.ID, OK: false, Error: fmt.Sprintf("invalid Input.dispatchKey params: %v", err)}
		}
	}
	if strings.TrimSpace(p.Keys) == "" {
		return okResp(req.ID, protocol.VdpInputResult{Handled: false})
	}
	mods, key, ok := parseVDPKeyChord(p.Keys)
	if !ok {
		return CommandResponse{ID: req.ID, OK: false, Error: fmt.Sprintf("vdp: unknown key chord %q", p.Keys)}
	}
	target := strings.TrimSpace(p.TestID)
	if target == "" {
		target = strings.TrimSpace(p.Label)
	}
	if err := g.withDriver(ctx, func(t *myui.Tester) error {
		if target != "" {
			_ = t.Focus(target)
			g.focusedTarget = target
		} else if active, _ := t.TextInputActive(); !active && g.focusedTarget != "" {
			_ = t.Focus(g.focusedTarget)
		}
		t.Key(mods, key)
		t.Frame()
		return nil
	}); err != nil {
		return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
	}
	g.notifyUIUpdated(ctx)
	return okResp(req.ID, protocol.VdpInputResult{Handled: true})
}

func (g *Gate) handleInputDispatchMouse(ctx context.Context, req CommandRequest) CommandResponse {
	if len(req.Params) == 0 {
		return okResp(req.ID, protocol.VdpInputResult{Handled: false})
	}
	var p protocol.VdpDispatchMouseParams
	if err := json.Unmarshal(req.Params, &p); err != nil {
		return CommandResponse{ID: req.ID, OK: false, Error: fmt.Sprintf("invalid Input.dispatchMouse params: %v", err)}
	}

	var mods myui.Modifiers
	if p.Shift != nil && *p.Shift {
		mods |= myui.Shift
	}
	if p.Ctrl != nil && *p.Ctrl {
		mods |= myui.Ctrl
	}
	if p.Alt != nil && *p.Alt {
		mods |= myui.Alt
	}
	if p.Meta != nil && *p.Meta {
		mods |= myui.Super
	}
	pt := myui.Point{X: p.X, Y: p.Y}

	if err := g.withDriver(ctx, func(t *myui.Tester) error {
		switch p.Kind {
		case protocol.VdpMouseEventKindClick:
			if p.Button != nil && *p.Button == protocol.VdpMouseButtonRight {
				t.RightClickAt(pt)
			} else if p.ClickCount != nil && *p.ClickCount > 1 {
				t.ClickCount(pt, int(*p.ClickCount))
			} else {
				t.ClickAt(pt)
			}
		case protocol.VdpMouseEventKindDown:
			if p.Button != nil && *p.Button == protocol.VdpMouseButtonRight {
				t.PressButton(pt, 2, 1)
			} else if p.Button != nil && *p.Button == protocol.VdpMouseButtonMiddle {
				t.PressButton(pt, 1, 1)
			} else {
				t.Press(pt, mods)
			}
		case protocol.VdpMouseEventKindUp:
			if p.Button != nil && *p.Button == protocol.VdpMouseButtonRight {
				t.ReleaseButton(pt, 2)
			} else if p.Button != nil && *p.Button == protocol.VdpMouseButtonMiddle {
				t.ReleaseButton(pt, 1)
			} else {
				t.Release(pt)
			}
		case protocol.VdpMouseEventKindMove:
			t.MoveTo(pt)
		case protocol.VdpMouseEventKindDrag:
			end := pt
			if p.EndX != nil {
				end.X = *p.EndX
			}
			if p.EndY != nil {
				end.Y = *p.EndY
			}
			t.Drag(pt, end)
		case protocol.VdpMouseEventKindWheel:
			var dx, dy float32
			if p.DeltaX != nil {
				dx = *p.DeltaX
			}
			if p.DeltaY != nil {
				dy = *p.DeltaY
			}
			t.Wheel(pt, dx, dy, false, mods)
		}
		t.Frame()
		return nil
	}); err != nil {
		return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
	}
	g.notifyUIUpdated(ctx)
	return okResp(req.ID, protocol.VdpInputResult{Handled: true})
}

func (g *Gate) handleShellResize(ctx context.Context, req CommandRequest) CommandResponse {
	var p struct {
		Width  float32 `json:"width"`
		Height float32 `json:"height"`
	}
	if len(req.Params) > 0 {
		_ = json.Unmarshal(req.Params, &p)
	}
	if p.Width <= 0 || p.Height <= 0 {
		w, h := g.viewportSize()
		return okResp(req.ID, struct {
			Width  float32 `json:"width"`
			Height float32 `json:"height"`
		}{Width: w, Height: h})
	}
	g.mu.Lock()
	g.width = p.Width
	g.height = p.Height
	win := g.window
	g.mu.Unlock()

	if win == nil && g.sh != nil && g.sh.Host != nil {
		win = g.sh.Host.MainWindow()
	}
	if win != nil && !win.IsDestroyed() {
		win.SetSize(int(p.Width), int(p.Height))
	}
	_ = g.withDriver(ctx, func(t *myui.Tester) error {
		t.Resize(p.Width, p.Height)
		t.Frame()
		return nil
	})
	return okResp(req.ID, struct {
		Width  float32 `json:"width"`
		Height float32 `json:"height"`
	}{Width: p.Width, Height: p.Height})
}

func (g *Gate) handleShellGetTerminalGrid(req CommandRequest) CommandResponse {
	var p protocol.VdpShellGetTerminalGridParams
	if len(req.Params) > 0 {
		_ = json.Unmarshal(req.Params, &p)
	}
	termID := ""
	if p.TerminalId != nil {
		termID = *p.TerminalId
	}
	if g.sh != nil {
		if snap, ok := g.sh.TerminalGrid(termID); ok {
			return okResp(req.ID, snap)
		}
	}
	return okResp(req.ID, struct {
		Cols int      `json:"cols"`
		Rows int      `json:"rows"`
		Text []string `json:"text"`
	}{Cols: 80, Rows: 24, Text: []string{}})
}

func (g *Gate) handleShellSendTerminalInput(req CommandRequest) CommandResponse {
	var p struct {
		Text  string `json:"text"`
		Enter *bool  `json:"enter,omitempty"`
	}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return CommandResponse{ID: req.ID, OK: false, Error: fmt.Sprintf("invalid Shell.sendTerminalInput params: %v", err)}
		}
	}
	enter := true
	if p.Enter != nil {
		enter = *p.Enter
	}
	if g.sh != nil && (p.Text != "" || len(req.Params) > 0) {
		handled, err := g.sh.SendTerminalInput(p.Text, enter)
		if err != nil {
			return CommandResponse{ID: req.ID, OK: false, Error: err.Error()}
		}
		return okResp(req.ID, struct {
			Sent bool `json:"sent"`
		}{Sent: handled})
	}
	return okResp(req.ID, struct {
		Sent bool `json:"sent"`
	}{Sent: false})
}
