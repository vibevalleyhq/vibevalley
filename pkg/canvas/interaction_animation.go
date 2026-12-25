package canvas

import "math"

const (
	poseEps                 = 0.4
	zoomEps                 = 0.002
	staggerStepSecs         = float32(0.095)
	maxStaggerSpanSecs      = float32(1.10)
	popInDurationSecs       = float32(0.38)
	strokeRevealDurationSec = float32(0.44)
	presenceGlideDuration   = 0.28
)

// EaseOutCubic maps t in [0, 1] along a smooth cubic ease-out curve.
func easeOutCubicImpl(t float32) float32 {
	t = clampF32(t, 0, 1)
	u := 1.0 - t
	return 1.0 - u*u*u
}

// EaseOutSpring maps t in [0, 1] with a gentle spring settle overshoot.
func easeOutSpringImpl(t float32) float32 {
	t = clampF32(t, 0, 1)
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	const c1 = float32(1.15)
	const c3 = c1 + 1.0
	u := t - 1.0
	return 1.0 + c3*u*u*u + c1*u*u
}

func easeOutCubicF64(t float64) float64 {
	t = clampF64(t, 0, 1)
	u := 1.0 - t
	return 1.0 - u*u*u
}

// CancelFollow clears active camera follow and emits EffectFollowChanged(nil) if previously following.
func (c *WhiteboardController) CancelFollow(effects *[]ControllerEffect) bool {
	c.cameraTarget = nil
	if c.FollowActor != nil {
		c.FollowActor = nil
		*effects = append(*effects, ControllerEffect{Kind: EffectFollowChanged, Follow: nil})
		return true
	}
	return false
}

// PanCameraTo moves the camera to target, smoothly gliding when animate && SmoothAnimations are enabled.
func (c *WhiteboardController) PanCameraTo(target Camera, animate bool) []ControllerEffect {
	var effects []ControllerEffect
	c.MarkUserMovedCamera()
	c.CancelFollow(&effects)
	if animate && c.SmoothAnimations && !cameraClose(c.Camera, target) {
		cp := target
		c.cameraTarget = &cp
	} else {
		c.Camera = target
		c.cameraTarget = nil
		effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	}
	return effects
}

// DisplayedPose returns the current animated pose of presence p.
func (c *WhiteboardController) DisplayedPose(p *Presence) AnimatedPresencePose {
	if pose, ok := c.PresencePoses[p.ID]; ok {
		return pose
	}
	return animatedPresencePoseFromPresence(p)
}

// ComputeFollowCamera computes the target camera framing presence p.
func (c *WhiteboardController) ComputeFollowCamera(p *Presence) Camera {
	vw := math.Max(c.ViewportW, 120.0)
	vh := math.Max(c.ViewportH, 120.0)
	if p.Viewport != nil {
		if rect, ok := p.Viewport.Rect(); ok {
			cam := c.Camera
			maxZoom := 2.0
			if p.Viewport.Zoom != nil && isFinite(*p.Viewport.Zoom) && *p.Viewport.Zoom > 0 {
				maxZoom = clampF64(*p.Viewport.Zoom, MinZoom, MaxZoom)
			}
			cam.FitBounds(rect, vw, vh, 24.0, maxZoom)
			return cam
		}
	}
	if rect, ok := p.RegionRect(); ok {
		cam := c.Camera
		maxZoom := clampF64(cam.Zoom, MinZoom, MaxZoom)
		if rect.W*maxZoom > math.Max(vw-96.0, 40.0) || rect.H*maxZoom > math.Max(vh-96.0, 40.0) {
			cam.FitBounds(rect, vw, vh, 48.0, maxZoom)
		} else {
			center := rect.Center()
			cam.PanX = vw*0.5 - center.X*cam.Zoom
			cam.PanY = vh*0.5 - center.Y*cam.Zoom
		}
		return cam
	}
	cam := c.Camera
	if p.Viewport != nil && p.Viewport.Zoom != nil && isFinite(*p.Viewport.Zoom) && *p.Viewport.Zoom > 0 {
		cam.Zoom = clampF64(*p.Viewport.Zoom, MinZoom, MaxZoom)
	}
	focus := p.FocusPoint()
	cam.PanX = vw*0.5 - focus.X*cam.Zoom
	cam.PanY = vh*0.5 - focus.Y*cam.Zoom
	return cam
}

// SyncPresenceTargets synchronizes animated presence poses with c.Doc.Presences.
func (c *WhiteboardController) SyncPresenceTargets(instant bool) {
	activeIDs := make(map[string]struct{}, len(c.Doc.Presences))
	for i := range c.Doc.Presences {
		activeIDs[c.Doc.Presences[i].ID] = struct{}{}
	}
	for id := range c.PresencePoses {
		if _, ok := activeIDs[id]; !ok {
			delete(c.PresencePoses, id)
		}
	}
	for id := range c.presenceGlides {
		if _, ok := activeIDs[id]; !ok {
			delete(c.presenceGlides, id)
		}
	}
	for i := range c.Doc.Presences {
		p := &c.Doc.Presences[i]
		target := animatedPresencePoseFromPresence(p)
		if instant {
			c.PresencePoses[p.ID] = target
			delete(c.presenceGlides, p.ID)
			continue
		}
		current, exists := c.PresencePoses[p.ID]
		if !exists {
			// Initial spawn snaps cleanly without gliding from origin.
			c.PresencePoses[p.ID] = target
			continue
		}
		if existing, hasGlide := c.presenceGlides[p.ID]; hasGlide && poseClose(existing.to, target) {
			continue
		}
		if poseClose(current, target) {
			c.PresencePoses[p.ID] = target
			delete(c.presenceGlides, p.ID)
		} else {
			c.presenceGlides[p.ID] = presenceGlide{
				from:     current,
				to:       target,
				elapsed:  0,
				duration: presenceGlideDuration,
			}
		}
	}
}

// NeedsAnimation reports whether camera glide, element entrance, or presence glide animations are active.
func (c *WhiteboardController) NeedsAnimation() bool {
	return c.cameraTarget != nil || len(c.ElementAppear) > 0 || len(c.presenceGlides) > 0
}

// StepAnimations advances all active animations by dtSecs (or snaps immediately when instant is true).
func (c *WhiteboardController) StepAnimations(dtSecs float64, instant bool) AnimationStepResult {
	dt := clampF64(dtSecs, 0.001, 0.1)
	alphaCam := 1.0
	if !instant {
		alphaCam = clampF64(1.0-math.Exp(-dt/0.10), 0.08, 1.0)
	}

	presenceMoved := false
	if instant {
		if len(c.ElementAppear) > 0 {
			clear(c.ElementAppear)
			presenceMoved = true
		}
		if len(c.presenceGlides) > 0 {
			for id, glide := range c.presenceGlides {
				c.PresencePoses[id] = glide.to
			}
			clear(c.presenceGlides)
			presenceMoved = true
		}
		for i := range c.Doc.Presences {
			p := &c.Doc.Presences[i]
			target := animatedPresencePoseFromPresence(p)
			cur, exists := c.PresencePoses[p.ID]
			if !exists {
				c.PresencePoses[p.ID] = target
			} else if !poseClose(cur, target) {
				c.PresencePoses[p.ID] = target
				presenceMoved = true
			}
		}
	} else {
		if len(c.ElementAppear) > 0 {
			dt32 := float32(dt)
			for id, st := range c.ElementAppear {
				if st.Advance(dt32) {
					presenceMoved = true
				}
				if st.IsFinished() {
					delete(c.ElementAppear, id)
				} else {
					c.ElementAppear[id] = st
				}
			}
		}

		if len(c.presenceGlides) > 0 {
			var settledIDs []string
			for id, glide := range c.presenceGlides {
				glide.elapsed += dt
				rawT := clampF64(glide.elapsed/glide.duration, 0, 1)
				eased := easeOutCubicF64(rawT)
				next := glide.to
				if rawT < 1.0 {
					next = lerpPose(glide.from, glide.to, eased)
				}
				settled := rawT >= 1.0 || poseClose(next, glide.to)
				if settled {
					c.PresencePoses[id] = glide.to
					settledIDs = append(settledIDs, id)
				} else {
					c.PresencePoses[id] = next
					c.presenceGlides[id] = glide
				}
				presenceMoved = true
			}
			for _, id := range settledIDs {
				delete(c.presenceGlides, id)
			}
		}
	}

	cameraMoved := false
	if c.cameraTarget != nil {
		targetCam := *c.cameraTarget
		if instant || cameraClose(c.Camera, targetCam) {
			if !cameraClose(c.Camera, targetCam) {
				cameraMoved = true
			}
			c.Camera = targetCam
			c.cameraTarget = nil
		} else {
			next := lerpCamera(c.Camera, targetCam, alphaCam)
			if cameraClose(next, targetCam) {
				c.Camera = targetCam
				c.cameraTarget = nil
			} else {
				c.Camera = next
			}
			cameraMoved = true
		}
	}

	return AnimationStepResult{
		PresenceMoved:  presenceMoved,
		CameraMoved:    cameraMoved,
		StillAnimating: c.NeedsAnimation(),
	}
}

func (c *WhiteboardController) syncFollowCamera(effects *[]ControllerEffect) {
	if c.FollowActor == nil {
		return
	}
	actor := *c.FollowActor
	var found *Presence
	for i := range c.Doc.Presences {
		if c.Doc.Presences[i].ID == actor || c.Doc.Presences[i].Name == actor {
			cp := c.Doc.Presences[i].Clone()
			found = &cp
			break
		}
	}
	if found == nil {
		c.FollowActor = nil
		c.cameraTarget = nil
		*effects = append(*effects, ControllerEffect{Kind: EffectFollowChanged, Follow: nil})
		return
	}
	target := c.ComputeFollowCamera(found)
	if cameraClose(c.Camera, target) {
		c.cameraTarget = nil
	} else if c.SmoothAnimations {
		cp := target
		c.cameraTarget = &cp
	} else {
		c.Camera = target
		c.cameraTarget = nil
		*effects = append(*effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	}
}

// ApplyLivePresences replaces stored presences, merges live updates, and updates follow/glides.
func (c *WhiteboardController) ApplyLivePresences(storePresences, live []Presence) []ControllerEffect {
	c.Doc.Presences = make([]Presence, len(storePresences))
	for i := range storePresences {
		c.Doc.Presences[i] = storePresences[i].Clone()
	}
	mergeLivePresences(&c.Doc, live)
	c.SyncPresenceTargets(!c.SmoothAnimations)
	var effects []ControllerEffect
	c.syncFollowCamera(&effects)
	return effects
}

// SetViewportSize updates viewport dimensions and fits untouched cameras or followed actors.
func (c *WhiteboardController) SetViewportSize(w, h float64) {
	c.ViewportW = math.Max(w, 120.0)
	c.ViewportH = math.Max(h, 120.0)
	if !c.userMovedCamera && len(c.Doc.Elements) > 0 {
		if bounds, ok := c.Doc.ContentBounds(); ok {
			c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, 68.0, 1.0)
			return
		}
	}
	if c.FollowActor != nil {
		actor := *c.FollowActor
		for i := range c.Doc.Presences {
			if c.Doc.Presences[i].ID == actor || c.Doc.Presences[i].Name == actor {
				p := c.Doc.Presences[i].Clone()
				target := c.ComputeFollowCamera(&p)
				if c.SmoothAnimations {
					cp := target
					c.cameraTarget = &cp
				} else {
					c.Camera = target
					c.cameraTarget = nil
				}
				break
			}
		}
	}
}

// ApplyRemoteSnapshot replaces c.Doc with nextDoc while preserving local tool, camera, and valid selection.
func (c *WhiteboardController) ApplyRemoteSnapshot(nextDoc BoardDoc) []ControllerEffect {
	c.Doc = nextDoc
	clear(c.ElementAppear)
	c.cameraTarget = nil
	existing := make(map[ElementID]struct{}, len(c.Doc.Elements))
	for i := range c.Doc.Elements {
		existing[c.Doc.Elements[i].ID] = struct{}{}
	}
	kept := c.Selection[:0]
	for _, id := range c.Selection {
		if _, ok := existing[id]; ok {
			kept = append(kept, id)
		}
	}
	c.Selection = kept
	if c.Hovered != nil {
		if _, ok := existing[*c.Hovered]; !ok {
			c.Hovered = nil
		}
	}
	c.RebuildIndex()
	c.SyncPresenceTargets(!c.SmoothAnimations)

	var effects []ControllerEffect
	if !c.userMovedCamera && len(c.Doc.Elements) > 0 {
		if bounds, ok := c.Doc.ContentBounds(); ok {
			c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, 68.0, 1.0)
			effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
		}
	}
	c.syncFollowCamera(&effects)
	return effects
}

// ApplyRemoteDelta applies incremental remote entry updates/deletes, triggers staggered entrance animations, and refits untouched cameras.
func (c *WhiteboardController) ApplyRemoteDelta(updated []WhiteboardEntry, deleted []string, seq int64) []ControllerEffect {
	prevIDs := make(map[ElementID]struct{}, len(c.Doc.Elements))
	for i := range c.Doc.Elements {
		prevIDs[c.Doc.Elements[i].ID] = struct{}{}
	}
	removed := applyRemoteEntries(&c.Doc, updated, deleted, seq)
	hadRemovals := len(removed) > 0
	if hadRemovals {
		remSet := idSet(removed)
		kept := c.Selection[:0]
		for _, id := range c.Selection {
			if _, del := remSet[id]; !del {
				kept = append(kept, id)
			}
		}
		c.Selection = kept
		if c.Hovered != nil {
			if _, del := remSet[*c.Hovered]; del {
				c.Hovered = nil
			}
		}
		for id := range c.ElementAppear {
			if _, del := remSet[id]; del {
				delete(c.ElementAppear, id)
			}
		}
	}

	type newElInfo struct {
		id       ElementID
		isStroke bool
	}
	var newElements []newElInfo
	for i := range c.Doc.Elements {
		el := &c.Doc.Elements[i]
		if _, existed := prevIDs[el.ID]; !existed {
			_, isArr := el.Kind.(*ArrowElement)
			_, isPath := el.Kind.(*PathElement)
			newElements = append(newElements, newElInfo{id: el.ID, isStroke: isArr || isPath})
		}
	}

	if c.SmoothAnimations && len(newElements) > 0 {
		count := len(newElements)
		staggerStep := float32(0)
		if count > 1 {
			staggerStep = maxStaggerSpanSecs / float32(count-1)
			if staggerStep > staggerStepSecs {
				staggerStep = staggerStepSecs
			}
		}
		for idx, info := range newElements {
			delay := float32(idx) * staggerStep
			dur := popInDurationSecs
			if info.isStroke {
				dur = strokeRevealDurationSec
			}
			c.ElementAppear[info.id] = NewElementAppearState(delay, dur)
		}
	}

	c.RebuildIndex()

	hasNewBounds := false
	var newBounds Rect2
	for i := range c.Doc.Elements {
		el := &c.Doc.Elements[i]
		if _, existed := prevIDs[el.ID]; existed || el.IsArrow() {
			continue
		}
		b := el.VisualBBox(c.Lookup)
		if !hasNewBounds {
			newBounds = b
			hasNewBounds = true
		} else {
			newBounds = newBounds.Union(b)
		}
	}
	newCount := len(newElements)

	c.SyncPresenceTargets(!c.SmoothAnimations)
	var effects []ControllerEffect
	if !c.userMovedCamera && c.FollowActor == nil && len(c.Doc.Elements) > 0 {
		if allBounds, ok := c.Doc.ContentBounds(); ok {
			target := c.Camera
			if c.SmoothAnimations && !hadRemovals && newCount >= 1 && newCount <= 6 && hasNewBounds {
				target.FitBounds(newBounds, c.ViewportW, c.ViewportH, 160.0, 0.92)
			} else {
				target.FitBounds(allBounds, c.ViewportW, c.ViewportH, 68.0, 1.0)
			}
			if !cameraClose(c.Camera, target) {
				if c.SmoothAnimations {
					cp := target
					c.cameraTarget = &cp
				} else {
					c.Camera = target
					effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
				}
			}
		}
	}
	c.syncFollowCamera(&effects)
	return effects
}

func lerpF64(a, b, alpha float64) float64 { return a + (b-a)*alpha }

func optF64Close(a, b *float64, eps float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a != nil && b != nil {
		return math.Abs(*a-*b) <= eps
	}
	return false
}

func lerpOptF64(a, b *float64, alpha float64) *float64 {
	if a != nil && b != nil {
		v := lerpF64(*a, *b, alpha)
		return &v
	}
	return cloneF64Ptr(b)
}

func viewportClose(a, b *PresenceViewport) bool {
	if a == nil && b == nil {
		return true
	}
	if a != nil && b != nil {
		return math.Abs(a.X-b.X) <= poseEps &&
			math.Abs(a.Y-b.Y) <= poseEps &&
			math.Abs(a.W-b.W) <= poseEps &&
			math.Abs(a.H-b.H) <= poseEps &&
			optF64Close(a.Zoom, b.Zoom, zoomEps)
	}
	return false
}

func lerpViewport(a, b *PresenceViewport, alpha float64) *PresenceViewport {
	if a != nil && b != nil {
		return &PresenceViewport{
			X:    lerpF64(a.X, b.X, alpha),
			Y:    lerpF64(a.Y, b.Y, alpha),
			W:    lerpF64(a.W, b.W, alpha),
			H:    lerpF64(a.H, b.H, alpha),
			Zoom: lerpOptF64(a.Zoom, b.Zoom, alpha),
		}
	}
	if b == nil {
		return nil
	}
	cp := b.Clone()
	return &cp
}

func poseClose(a, b AnimatedPresencePose) bool {
	return math.Abs(a.X-b.X) <= poseEps &&
		math.Abs(a.Y-b.Y) <= poseEps &&
		optF64Close(a.W, b.W, poseEps) &&
		optF64Close(a.H, b.H, poseEps) &&
		viewportClose(a.Viewport, b.Viewport)
}

func lerpPose(a, b AnimatedPresencePose, alpha float64) AnimatedPresencePose {
	return AnimatedPresencePose{
		X:        lerpF64(a.X, b.X, alpha),
		Y:        lerpF64(a.Y, b.Y, alpha),
		W:        lerpOptF64(a.W, b.W, alpha),
		H:        lerpOptF64(a.H, b.H, alpha),
		Viewport: lerpViewport(a.Viewport, b.Viewport, alpha),
	}
}

func cameraClose(a, b Camera) bool {
	return math.Abs(a.PanX-b.PanX) <= 0.5 &&
		math.Abs(a.PanY-b.PanY) <= 0.5 &&
		math.Abs(a.Zoom-b.Zoom) <= zoomEps
}

func lerpCamera(a, b Camera, alpha float64) Camera {
	return Camera{
		PanX: lerpF64(a.PanX, b.PanX, alpha),
		PanY: lerpF64(a.PanY, b.PanY, alpha),
		Zoom: clampF64(lerpF64(a.Zoom, b.Zoom, alpha), MinZoom, MaxZoom),
	}
}
