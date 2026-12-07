package dsp

import (
	"fmt"
	"math"
	"slices"
)

const (
	// MaxChannels is the maximum number of channels permitted in an AudioGraph or buffer.
	MaxChannels = 32
	// MinSampleRate is the minimum permitted AudioGraph sample rate in Hz.
	MinSampleRate = 3000.0
	// MaxSampleRate is the maximum permitted AudioGraph sample rate in Hz.
	MaxSampleRate = 768000.0
	// MaxBufferBytes is the maximum permitted byte size of a single audio buffer (512 MiB).
	MaxBufferBytes = 512 * 1024 * 1024
	// DestinationID is the fixed node ID of the graph's output destination.
	DestinationID = 0

	renderQuantum = 128
)

// AudioGraphError reports validation or graph wiring errors matching v/audio/src/dsp/graph.rs.
type AudioGraphError struct {
	Description string
}

// NewAudioGraphError constructs an AudioGraphError.
func NewAudioGraphError(description string) *AudioGraphError {
	return &AudioGraphError{Description: description}
}

// Error implements the error interface.
func (e *AudioGraphError) Error() string {
	return e.Description
}

// GainNode implements a Web Audio GainNode.
type GainNode struct {
	Gain    *AudioParam
	scratch []float32
}

// NewGainNode creates a GainNode with unity default gain.
func NewGainNode() *GainNode {
	return &GainNode{
		Gain:    NewAudioParam(DefaultGainGain),
		scratch: make([]float32, renderQuantum),
	}
}

// ProcessBlock scales planar input by Gain into planar output. Returns true when silent.
func (g *GainNode) ProcessBlock(
	inBase []float32,
	inStride int,
	inChannels int,
	isSilent bool,
	outBase []float32,
	outStride int,
	count int,
	startFrame int,
	sampleRate float64,
	gainEval *ParamEvaluator,
) bool {
	if inBase == nil || isSilent || count == 0 {
		return true
	}
	t0 := float64(startFrame) / sampleRate
	if constant, ok := gainEval.ConstantValue(t0, count, sampleRate); ok {
		if constant == 0.0 {
			return true
		}
		if constant == 1.0 {
			for c := 0; c < inChannels; c++ {
				copy(outBase[c*outStride:c*outStride+count], inBase[c*inStride:c*inStride+count])
			}
			return false
		}
		factor := float32(constant)
		for c := 0; c < inChannels; c++ {
			src := inBase[c*inStride : c*inStride+count]
			dst := outBase[c*outStride : c*outStride+count]
			for i := 0; i < count; i++ {
				dst[i] = src[i] * factor
			}
		}
		return false
	}
	if len(g.scratch) < count {
		g.scratch = make([]float32, count)
	}
	gainEval.Render(t0, count, sampleRate, g.scratch[:count])
	for c := 0; c < inChannels; c++ {
		src := inBase[c*inStride : c*inStride+count]
		dst := outBase[c*outStride : c*outStride+count]
		for i := 0; i < count; i++ {
			dst[i] = src[i] * g.scratch[i]
		}
	}
	return false
}

type graphNodeKind int

const (
	gnDestination graphNodeKind = iota
	gnGain
	gnOscillator
	gnBiquad
	gnPanner
	gnCompressor
	gnConvolver
	gnBufferSource
	gnDelay
)

type graphNode struct {
	kind         graphNodeKind
	gain         *GainNode
	oscillator   *OscillatorNode
	biquad       *BiquadNode
	panner       *PannerNode
	compressor   *CompressorNode
	convolver    *ConvolverNode
	bufferSource *BufferSourceNode
	delay        *DelayNode
}

func (n *graphNode) typeName() string {
	switch n.kind {
	case gnDestination:
		return "DestinationGraphNode"
	case gnGain:
		return "GainGraphNode"
	case gnOscillator:
		return "OscillatorGraphNode"
	case gnBiquad:
		return "BiquadGraphNode"
	case gnPanner:
		return "PannerGraphNode"
	case gnCompressor:
		return "CompressorGraphNode"
	case gnConvolver:
		return "ConvolverGraphNode"
	case gnBufferSource:
		return "BufferSourceGraphNode"
	case gnDelay:
		return "DelayGraphNode"
	default:
		return "UnknownGraphNode"
	}
}

func (n *graphNode) clampChannels() (int, bool) {
	switch n.kind {
	case gnPanner, gnCompressor, gnDestination:
		return 2, true
	default:
		return 0, false
	}
}

func (n *graphNode) audioParam(code ParamCode) *AudioParam {
	switch n.kind {
	case gnGain:
		if code == ParamGain {
			return n.gain.Gain
		}
	case gnOscillator:
		switch code {
		case ParamFrequency:
			return n.oscillator.Frequency
		case ParamDetune:
			return n.oscillator.Detune
		}
	case gnBiquad:
		switch code {
		case ParamFrequency:
			return n.biquad.Frequency
		case ParamQ:
			return n.biquad.Q
		case ParamGain:
			return n.biquad.Gain
		case ParamDetune:
			return n.biquad.Detune
		}
	case gnPanner:
		if code == ParamPan {
			return n.panner.Pan
		}
	case gnCompressor:
		switch code {
		case ParamThreshold:
			return n.compressor.Threshold
		case ParamKnee:
			return n.compressor.Knee
		case ParamRatio:
			return n.compressor.Ratio
		case ParamAttack:
			return n.compressor.Attack
		case ParamRelease:
			return n.compressor.Release
		}
	case gnBufferSource:
		switch code {
		case ParamPlaybackRate:
			return n.bufferSource.PlaybackRate
		case ParamDetune:
			return n.bufferSource.Detune
		}
	case gnDelay:
		if code == ParamDelayTime {
			return n.delay.DelayTime
		}
	}
	return nil
}

type paramEdge struct {
	code ParamCode
	from int
}

// AudioGraph is an offline Web Audio DSP graph with cycle breaking at DelayNode
// and 128-frame quantum execution.
type AudioGraph struct {
	SampleRate       float64
	Length           int
	NumberOfChannels int

	nodes        map[int]*graphNode
	nextNodeID   int
	inputs       map[int][]int
	paramInputs  map[int][]paramEdge
	buffers      map[int]*SampleBuffer
	nextBufferID int
}

// ValidateGraphSpec validates channel count, frame length, sample rate, and buffer memory ceiling.
func ValidateGraphSpec(numberOfChannels, length int, sampleRate float64, what string) error {
	if numberOfChannels < 1 || numberOfChannels > MaxChannels {
		return NewAudioGraphError(fmt.Sprintf("%s: numberOfChannels (%d) must be in 1...%d", what, numberOfChannels, MaxChannels))
	}
	if math.IsNaN(sampleRate) || math.IsInf(sampleRate, 0) || sampleRate < MinSampleRate || sampleRate > MaxSampleRate {
		return NewAudioGraphError(fmt.Sprintf("%s: sampleRate (%g) must be in %.1f...%.1f", what, sampleRate, MinSampleRate, MaxSampleRate))
	}
	if length < 1 {
		return NewAudioGraphError(fmt.Sprintf("%s: length (%d) must be >= 1", what, length))
	}
	ch64 := uint64(numberOfChannels)
	len64 := uint64(length)
	if len64 > uint64(MaxBufferBytes)/4/ch64 {
		return NewAudioGraphError(fmt.Sprintf("%s: %dch x %d frames exceeds %d byte limit", what, numberOfChannels, length, MaxBufferBytes))
	}
	return nil
}

// NewAudioGraph constructs an offline AudioGraph with a Destination node at DestinationID.
func NewAudioGraph(numberOfChannels, length int, sampleRate float64) *AudioGraph {
	nodes := make(map[int]*graphNode)
	nodes[DestinationID] = &graphNode{kind: gnDestination}
	return &AudioGraph{
		SampleRate:       sampleRate,
		Length:           length,
		NumberOfChannels: numberOfChannels,
		nodes:            nodes,
		nextNodeID:       1,
		inputs:           make(map[int][]int),
		paramInputs:      make(map[int][]paramEdge),
		buffers:          make(map[int]*SampleBuffer),
		nextBufferID:     1,
	}
}

// CreateNode creates a new node of kind and returns its ID.
func (g *AudioGraph) CreateNode(kind NodeKind) int {
	id := g.nextNodeID
	g.nextNodeID++
	var node *graphNode
	switch kind {
	case NodeGain:
		node = &graphNode{kind: gnGain, gain: NewGainNode()}
	case NodeOscillator:
		node = &graphNode{kind: gnOscillator, oscillator: NewOscillatorNode()}
	case NodeBiquad:
		node = &graphNode{kind: gnBiquad, biquad: NewBiquadNode()}
	case NodePanner:
		node = &graphNode{kind: gnPanner, panner: NewPannerNode()}
	case NodeCompressor:
		node = &graphNode{kind: gnCompressor, compressor: NewCompressorNode()}
	case NodeConvolver:
		node = &graphNode{kind: gnConvolver, convolver: NewConvolverNode()}
	case NodeBufferSource:
		node = &graphNode{kind: gnBufferSource, bufferSource: NewBufferSourceNode()}
	case NodeDelay:
		node = &graphNode{kind: gnDelay, delay: NewDelayNode(DefaultMaxDelayTime, g.SampleRate)}
	default:
		node = &graphNode{kind: gnGain, gain: NewGainNode()}
	}
	g.nodes[id] = node
	return id
}

// CreateDelay creates a DelayNode with custom maxDelayTime in seconds.
func (g *AudioGraph) CreateDelay(maxDelayTime float64) (int, error) {
	if math.IsNaN(maxDelayTime) || math.IsInf(maxDelayTime, 0) || maxDelayTime <= 0.0 || maxDelayTime > MaxAllowedDelayTime {
		return 0, NewAudioGraphError(fmt.Sprintf("createDelay: maxDelayTime (%g) must be > 0 and <= %.1f", maxDelayTime, MaxAllowedDelayTime))
	}
	id := g.nextNodeID
	g.nextNodeID++
	g.nodes[id] = &graphNode{kind: gnDelay, delay: NewDelayNode(maxDelayTime, g.SampleRate)}
	return id, nil
}

func (g *AudioGraph) requireNode(id int, what string) (*graphNode, error) {
	n, ok := g.nodes[id]
	if !ok {
		return nil, NewAudioGraphError(fmt.Sprintf("%s: no node %d", what, id))
	}
	return n, nil
}

// Connect wires the audio output of node `from` into node `to`.
func (g *AudioGraph) Connect(from, to int) error {
	if _, err := g.requireNode(from, "connect"); err != nil {
		return err
	}
	if _, err := g.requireNode(to, "connect"); err != nil {
		return err
	}
	g.inputs[to] = append(g.inputs[to], from)
	return nil
}

// ConnectParam wires the audio output of node `from` as an audio-rate modulator of `to`'s parameter `code`.
func (g *AudioGraph) ConnectParam(from, to int, code ParamCode) error {
	if _, err := g.requireNode(from, "connect"); err != nil {
		return err
	}
	target, err := g.requireNode(to, "connect")
	if err != nil {
		return err
	}
	p := target.audioParam(code)
	if p == nil {
		return NewAudioGraphError(fmt.Sprintf("connect: node %d (a %s) has no param %s", to, target.typeName(), code.String()))
	}
	g.paramInputs[to] = append(g.paramInputs[to], paramEdge{code: code, from: from})
	p.SetHasModulators(true)
	return nil
}

// DisconnectAll removes all outgoing audio and modulation connections from node `from`.
func (g *AudioGraph) DisconnectAll(from int) error {
	if _, err := g.requireNode(from, "disconnect"); err != nil {
		return err
	}
	for to, list := range g.inputs {
		g.inputs[to] = slices.DeleteFunc(list, func(id int) bool { return id == from })
	}
	for to, list := range g.paramInputs {
		var removed []ParamCode
		kept := list[:0]
		for _, edge := range list {
			if edge.from == from {
				removed = append(removed, edge.code)
			} else {
				kept = append(kept, edge)
			}
		}
		g.paramInputs[to] = kept
		if len(removed) > 0 {
			if target, ok := g.nodes[to]; ok {
				for _, code := range removed {
					stillModulated := false
					for _, edge := range kept {
						if edge.code == code {
							stillModulated = true
							break
						}
					}
					if !stillModulated {
						if p := target.audioParam(code); p != nil {
							p.SetHasModulators(false)
						}
					}
				}
			}
		}
	}
	return nil
}

// Param retrieves the AudioParam identified by code on nodeID.
func (g *AudioGraph) Param(nodeID int, code ParamCode) (*AudioParam, error) {
	n, err := g.requireNode(nodeID, "automate")
	if err != nil {
		return nil, err
	}
	p := n.audioParam(code)
	if p == nil {
		return nil, NewAudioGraphError(fmt.Sprintf("automate: node %d (a %s) has no param %s", nodeID, n.typeName(), code.String()))
	}
	return p, nil
}

// SetOscillatorType sets the waveform of an OscillatorNode.
func (g *AudioGraph) SetOscillatorType(nodeID int, oscType OscillatorType) error {
	n, err := g.requireNode(nodeID, "an oscillator's type")
	if err != nil {
		return err
	}
	if n.kind != gnOscillator {
		return NewAudioGraphError(fmt.Sprintf("an oscillator's type: node %d is a %s", nodeID, n.typeName()))
	}
	n.oscillator.OscType = oscType
	return nil
}

// SetBiquadType sets the filter type of a BiquadNode.
func (g *AudioGraph) SetBiquadType(nodeID int, filterType BiquadType) error {
	n, err := g.requireNode(nodeID, "a filter's type")
	if err != nil {
		return err
	}
	if n.kind != gnBiquad {
		return NewAudioGraphError(fmt.Sprintf("a filter's type: node %d is a %s", nodeID, n.typeName()))
	}
	n.biquad.FilterType = filterType
	return nil
}

// SetLoop sets looping on a BufferSourceNode.
func (g *AudioGraph) SetLoop(nodeID int, loopEnabled bool) error {
	n, err := g.requireNode(nodeID, "loop")
	if err != nil {
		return err
	}
	if n.kind != gnBufferSource {
		return NewAudioGraphError(fmt.Sprintf("loop: node %d is a %s", nodeID, n.typeName()))
	}
	n.bufferSource.LoopEnabled = loopEnabled
	return nil
}

// SetNormalize sets impulse normalization on a ConvolverNode.
func (g *AudioGraph) SetNormalize(nodeID int, normalize bool) error {
	n, err := g.requireNode(nodeID, "normalize")
	if err != nil {
		return err
	}
	if n.kind != gnConvolver {
		return NewAudioGraphError(fmt.Sprintf("normalize: node %d is a %s", nodeID, n.typeName()))
	}
	n.convolver.Normalize = normalize
	return nil
}

func (g *AudioGraph) frameIndex(when float64, what string) (int64, error) {
	if math.IsNaN(when) || math.IsInf(when, 0) {
		return 0, NewAudioGraphError(fmt.Sprintf("%s: time (%g) must be finite", what, when))
	}
	const limit = float64(int64(1) << 52)
	scaled := math.Round(when * g.SampleRate)
	if scaled >= limit {
		return int64(1) << 52, nil
	}
	if scaled <= -limit {
		return -(int64(1) << 52), nil
	}
	return int64(scaled), nil
}

// ScheduleStart schedules playback start at time `when` (seconds) and buffer offset `offset` (seconds).
func (g *AudioGraph) ScheduleStart(nodeID int, when, offset float64) error {
	if math.IsNaN(offset) || math.IsInf(offset, 0) {
		return NewAudioGraphError(fmt.Sprintf("start: offset (%g) must be finite", offset))
	}
	frame, err := g.frameIndex(when, "start")
	if err != nil {
		return err
	}
	n, err := g.requireNode(nodeID, "start")
	if err != nil {
		return err
	}
	switch n.kind {
	case gnOscillator:
		n.oscillator.ScheduleStart(frame)
		return nil
	case gnBufferSource:
		n.bufferSource.ScheduleStart(frame, offset, g.SampleRate)
		return nil
	default:
		return NewAudioGraphError(fmt.Sprintf("start: node %d (a %s) is not a source", nodeID, n.typeName()))
	}
}

// ScheduleStop schedules playback stop at time `when` (seconds).
func (g *AudioGraph) ScheduleStop(nodeID int, when float64) error {
	frame, err := g.frameIndex(when, "stop")
	if err != nil {
		return err
	}
	n, err := g.requireNode(nodeID, "stop")
	if err != nil {
		return err
	}
	switch n.kind {
	case gnOscillator:
		n.oscillator.ScheduleStop(frame)
		return nil
	case gnBufferSource:
		n.bufferSource.ScheduleStop(frame)
		return nil
	default:
		return NewAudioGraphError(fmt.Sprintf("stop: node %d (a %s) is not a source", nodeID, n.typeName()))
	}
}

// CreateBuffer allocates a zeroed SampleBuffer registered with the graph and returns its ID.
func (g *AudioGraph) CreateBuffer(numberOfChannels, length int, sampleRate float64) int {
	id := g.nextBufferID
	g.nextBufferID++
	g.buffers[id] = NewSampleBuffer(numberOfChannels, length, sampleRate)
	return id
}

// FillBufferChannel writes data into channel of bufferID.
func (g *AudioGraph) FillBufferChannel(bufferID, channel int, data []float32) error {
	buf, ok := g.buffers[bufferID]
	if !ok || !buf.FillChannel(channel, data) {
		return NewAudioGraphError(fmt.Sprintf("a buffer's channel: no channel %d of buffer %d", channel, bufferID))
	}
	return nil
}

// SetSourceBuffer assigns a SampleBuffer to a BufferSourceNode or ConvolverNode.
func (g *AudioGraph) SetSourceBuffer(nodeID int, buffer *SampleBuffer) error {
	n, err := g.requireNode(nodeID, "buffer")
	if err != nil {
		return err
	}
	switch n.kind {
	case gnBufferSource:
		n.bufferSource.Buffer = buffer
		return nil
	case gnConvolver:
		n.convolver.Buffer = buffer
		return nil
	default:
		return NewAudioGraphError(fmt.Sprintf("buffer: node %d (a %s) takes no buffer", nodeID, n.typeName()))
	}
}

// Buffer looks up a SampleBuffer by ID.
func (g *AudioGraph) Buffer(bufferID int) *SampleBuffer {
	return g.buffers[bufferID]
}

// ReserveBufferID reserves and returns the next buffer ID.
func (g *AudioGraph) ReserveBufferID() int {
	id := g.nextBufferID
	g.nextBufferID++
	return id
}

// StoreRenderedBuffer registers buffer under id.
func (g *AudioGraph) StoreRenderedBuffer(id int, buffer *SampleBuffer) {
	g.buffers[id] = buffer
}

// ReferencedBuffers returns all SampleBuffers currently referenced by BufferSource or Convolver nodes.
func (g *AudioGraph) ReferencedBuffers() []*SampleBuffer {
	var out []*SampleBuffer
	for _, node := range g.nodes {
		switch node.kind {
		case gnBufferSource:
			if node.bufferSource.Buffer != nil {
				out = append(out, node.bufferSource.Buffer)
			}
		case gnConvolver:
			if node.convolver.Buffer != nil {
				out = append(out, node.convolver.Buffer)
			}
		}
	}
	return out
}

// LiveBytes returns the total byte size of all SampleBuffers registered in the graph.
func (g *AudioGraph) LiveBytes() int {
	total := 0
	for _, b := range g.buffers {
		total += b.Bytes()
	}
	return total
}

func (g *AudioGraph) renderPlan() (order []int, cyclicList []int) {
	cyclicDelays := make(map[int]struct{})
	visiting := make(map[int]struct{})
	visited := make(map[int]struct{})
	var stack []int

	var detectCycles func(n int)
	detectCycles = func(n int) {
		if _, ok := visiting[n]; ok {
			for idx := len(stack) - 1; idx >= 0; idx-- {
				if stack[idx] == n {
					for _, nodeID := range stack[idx:] {
						if nd, exists := g.nodes[nodeID]; exists && nd.kind == gnDelay {
							cyclicDelays[nodeID] = struct{}{}
						}
					}
					break
				}
			}
			return
		}
		if _, ok := visited[n]; ok {
			return
		}
		visiting[n] = struct{}{}
		stack = append(stack, n)
		for _, dep := range g.inputs[n] {
			detectCycles(dep)
		}
		for _, edge := range g.paramInputs[n] {
			detectCycles(edge.from)
		}
		stack = stack[:len(stack)-1]
		delete(visiting, n)
		visited[n] = struct{}{}
	}
	detectCycles(DestinationID)

	orderVisited := make(map[int]struct{})
	var visit func(n int)
	visit = func(n int) {
		if _, ok := orderVisited[n]; ok {
			return
		}
		orderVisited[n] = struct{}{}
		for _, edge := range g.paramInputs[n] {
			visit(edge.from)
		}
		if _, isCyclic := cyclicDelays[n]; !isCyclic {
			for _, dep := range g.inputs[n] {
				visit(dep)
			}
		}
		order = append(order, n)
	}

	visit(DestinationID)
	cyclicList = make([]int, 0, len(cyclicDelays))
	for id := range cyclicDelays {
		cyclicList = append(cyclicList, id)
	}
	slices.Sort(cyclicList)
	for _, d := range cyclicList {
		for _, dep := range g.inputs[d] {
			visit(dep)
		}
	}
	return order, cyclicList
}

type modSlot struct {
	evalIdx       int
	sourceIndices []int
}

type compiledNode struct {
	kind             graphNodeKind
	nodeID           int
	evalOffset       int
	cyclic           bool
	inputIndices     []int
	clampChannels    int
	hasClamp         bool
	modulations      []modSlot
	audioConsumers   []int
	awakeInputs      []int
	liveNonDoneInput int
	inactiveCh2Count int
	inactiveHighCh   []int
	initialChannels  int
	wakeQuantum      int
	outBuf           []float32
	outChannels      int
	isSilent         bool
}

type cyclicWrite struct {
	nodeID        int
	inputIndices  []int
	clampChannels int
	hasClamp      bool
}

type wakeEntry struct {
	quantum int
	idx     int
}

type mixedInputKind int

const (
	mixedSilent mixedInputKind = iota
	mixedSingleSrc
	mixedScratch
)

type mixedInput struct {
	kind   mixedInputKind
	srcIdx int
	ch     int
}

// GraphStream executes a compiled AudioGraph incrementally in 128-frame quanta.
type GraphStream struct {
	g              *AudioGraph
	compiled       []compiledNode
	paramEvals     []ParamEvaluator
	cyclicWrites   []cyclicWrite
	destIndex      int
	wakeSchedule   []wakeEntry
	wakeCursor     int
	activeNodes    []int
	mergedNodes    []int
	wakingBatch    []int
	mixScratch     []float32
	nodeOutScratch []float32
	quantumStart   int
	quantumIdx     int
}

// NewStream compiles the graph into an incremental quantum renderer.
func (g *AudioGraph) NewStream() *GraphStream {
	order, cyclicDelays := g.renderPlan()
	cyclicSet := make(map[int]struct{}, len(cyclicDelays))
	for _, id := range cyclicDelays {
		cyclicSet[id] = struct{}{}
	}

	indexByID := make(map[int]int, len(order))
	for idx, nodeID := range order {
		indexByID[nodeID] = idx
	}

	paramEvals := make([]ParamEvaluator, 0, len(order)*2)
	compiled := make([]compiledNode, 0, len(order))

	type codeEval struct {
		code    ParamCode
		evalIdx int
	}

	for _, nodeID := range order {
		node, ok := g.nodes[nodeID]
		if !ok {
			continue
		}
		var inIndices []int
		for _, id := range g.inputs[nodeID] {
			if idx, found := indexByID[id]; found {
				inIndices = append(inIndices, idx)
			}
		}

		var evalOff int
		var cyclic bool
		var mods []codeEval

		switch node.kind {
		case gnOscillator:
			evalOff = len(paramEvals)
			paramEvals = append(paramEvals,
				node.oscillator.Frequency.MakeEvaluator(renderQuantum),
				node.oscillator.Detune.MakeEvaluator(renderQuantum),
			)
			mods = []codeEval{{ParamFrequency, evalOff}, {ParamDetune, evalOff + 1}}
		case gnBufferSource:
			evalOff = len(paramEvals)
			paramEvals = append(paramEvals,
				node.bufferSource.PlaybackRate.MakeEvaluator(renderQuantum),
				node.bufferSource.Detune.MakeEvaluator(renderQuantum),
			)
			mods = []codeEval{{ParamPlaybackRate, evalOff}, {ParamDetune, evalOff + 1}}
		case gnGain:
			evalOff = len(paramEvals)
			paramEvals = append(paramEvals, node.gain.Gain.MakeEvaluator(renderQuantum))
			mods = []codeEval{{ParamGain, evalOff}}
		case gnBiquad:
			evalOff = len(paramEvals)
			paramEvals = append(paramEvals,
				node.biquad.Frequency.MakeEvaluator(renderQuantum),
				node.biquad.Q.MakeEvaluator(renderQuantum),
				node.biquad.Gain.MakeEvaluator(renderQuantum),
				node.biquad.Detune.MakeEvaluator(renderQuantum),
			)
			mods = []codeEval{
				{ParamFrequency, evalOff},
				{ParamQ, evalOff + 1},
				{ParamGain, evalOff + 2},
				{ParamDetune, evalOff + 3},
			}
		case gnPanner:
			evalOff = len(paramEvals)
			paramEvals = append(paramEvals, node.panner.Pan.MakeEvaluator(renderQuantum))
			mods = []codeEval{{ParamPan, evalOff}}
		case gnCompressor:
			evalOff = len(paramEvals)
			paramEvals = append(paramEvals,
				node.compressor.Threshold.MakeEvaluator(renderQuantum),
				node.compressor.Knee.MakeEvaluator(renderQuantum),
				node.compressor.Ratio.MakeEvaluator(renderQuantum),
				node.compressor.Attack.MakeEvaluator(renderQuantum),
				node.compressor.Release.MakeEvaluator(renderQuantum),
			)
			mods = []codeEval{
				{ParamThreshold, evalOff},
				{ParamKnee, evalOff + 1},
				{ParamRatio, evalOff + 2},
				{ParamAttack, evalOff + 3},
				{ParamRelease, evalOff + 4},
			}
		case gnConvolver:
			// no params
		case gnDelay:
			evalOff = len(paramEvals)
			paramEvals = append(paramEvals, node.delay.DelayTime.MakeEvaluator(renderQuantum))
			_, cyclic = cyclicSet[nodeID]
			mods = []codeEval{{ParamDelayTime, evalOff}}
		case gnDestination:
			// no params
		}

		var modulations []modSlot
		for _, edge := range g.paramInputs[nodeID] {
			srcIdx, found := indexByID[edge.from]
			if !found {
				continue
			}
			for _, m := range mods {
				if m.code == edge.code {
					merged := false
					for si := range modulations {
						if modulations[si].evalIdx == m.evalIdx {
							modulations[si].sourceIndices = append(modulations[si].sourceIndices, srcIdx)
							merged = true
							break
						}
					}
					if !merged {
						modulations = append(modulations, modSlot{
							evalIdx:       m.evalIdx,
							sourceIndices: []int{srcIdx},
						})
					}
					break
				}
			}
		}

		clampCh, hasClamp := node.clampChannels()
		compiled = append(compiled, compiledNode{
			kind:            node.kind,
			nodeID:          nodeID,
			evalOffset:      evalOff,
			cyclic:          cyclic,
			inputIndices:    inIndices,
			clampChannels:   clampCh,
			hasClamp:        hasClamp,
			modulations:     modulations,
			initialChannels: 1,
			wakeQuantum:     math.MaxInt,
			outChannels:     1,
			isSilent:        true,
		})
	}

	nodeCount := len(compiled)
	destIndex := -1
	if di, ok := indexByID[DestinationID]; ok {
		destIndex = di
	}

	for i := 0; i < nodeCount; i++ {
		for _, src := range compiled[i].inputIndices {
			compiled[src].audioConsumers = append(compiled[src].audioConsumers, i)
		}
		initCh := 1
		wakeQ := math.MaxInt
		switch compiled[i].kind {
		case gnOscillator:
			osc := g.nodes[compiled[i].nodeID].oscillator
			if osc.StartFrame != nil {
				startF := *osc.StartFrame
				stopF := int64(math.MaxInt64)
				if osc.StopFrame != nil {
					stopF = *osc.StopFrame
				}
				if stopF > startF {
					wakeQ = int(max(startF, 0)) / renderQuantum
				}
			}
		case gnBufferSource:
			bs := g.nodes[compiled[i].nodeID].bufferSource
			if bs.Buffer != nil && bs.StartFrame != nil && bs.Buffer.Length() > 0 {
				initCh = bs.Buffer.NumberOfChannels()
				startF := *bs.StartFrame
				stopF := int64(math.MaxInt64)
				if bs.StopFrame != nil {
					stopF = *bs.StopFrame
				}
				if stopF > startF {
					wakeQ = int(max(startF, 0)) / renderQuantum
				}
			}
		case gnPanner, gnDestination:
			initCh = 2
			for _, src := range compiled[i].inputIndices {
				if compiled[src].wakeQuantum < wakeQ {
					wakeQ = compiled[src].wakeQuantum
				}
			}
		case gnCompressor:
			initCh = 2
			wakeQ = 0
		case gnConvolver:
			initCh = 1
			wakeQ = 0
		case gnDelay:
			for _, src := range compiled[i].inputIndices {
				if compiled[src].initialChannels > initCh {
					initCh = compiled[src].initialChannels
				}
				if compiled[src].wakeQuantum < wakeQ {
					wakeQ = compiled[src].wakeQuantum
				}
			}
			if compiled[i].cyclic {
				wakeQ = 0
			}
		case gnGain, gnBiquad:
			for _, src := range compiled[i].inputIndices {
				if compiled[src].initialChannels > initCh {
					initCh = compiled[src].initialChannels
				}
				if compiled[src].wakeQuantum < wakeQ {
					wakeQ = compiled[src].wakeQuantum
				}
			}
			if compiled[i].hasClamp && initCh > compiled[i].clampChannels {
				initCh = compiled[i].clampChannels
			}
			initCh = max(initCh, 1)
		}
		compiled[i].initialChannels = initCh
		compiled[i].outChannels = initCh
		compiled[i].wakeQuantum = wakeQ
	}

	for i := 0; i < nodeCount; i++ {
		ch2 := 0
		var highCh []int
		liveCount := 0
		for _, src := range compiled[i].inputIndices {
			ch := compiled[src].initialChannels
			if ch == 2 {
				ch2++
			} else if ch > 2 {
				highCh = append(highCh, ch)
			}
			if compiled[src].wakeQuantum < math.MaxInt {
				liveCount++
			}
		}
		compiled[i].inactiveCh2Count = ch2
		compiled[i].inactiveHighCh = highCh
		compiled[i].liveNonDoneInput = liveCount
	}

	var wakeSchedule []wakeEntry
	for i := range compiled {
		if compiled[i].wakeQuantum < math.MaxInt {
			wakeSchedule = append(wakeSchedule, wakeEntry{quantum: compiled[i].wakeQuantum, idx: i})
		}
	}
	slices.SortFunc(wakeSchedule, func(a, b wakeEntry) int {
		if a.quantum != b.quantum {
			if a.quantum < b.quantum {
				return -1
			}
			return 1
		}
		if a.idx < b.idx {
			return -1
		}
		if a.idx > b.idx {
			return 1
		}
		return 0
	})

	var cyclicWrites []cyclicWrite
	for _, nodeID := range cyclicDelays {
		nd, ok := g.nodes[nodeID]
		if !ok {
			continue
		}
		clampCh, hasClamp := nd.clampChannels()
		var inIdx []int
		for _, id := range g.inputs[nodeID] {
			if idx, found := indexByID[id]; found {
				inIdx = append(inIdx, idx)
			}
		}
		cyclicWrites = append(cyclicWrites, cyclicWrite{
			nodeID:        nodeID,
			inputIndices:  inIdx,
			clampChannels: clampCh,
			hasClamp:      hasClamp,
		})
	}

	capHint := min(nodeCount, 256)
	return &GraphStream{
		g:            g,
		compiled:     compiled,
		paramEvals:   paramEvals,
		cyclicWrites: cyclicWrites,
		destIndex:    destIndex,
		wakeSchedule: wakeSchedule,
		activeNodes:  make([]int, 0, capHint),
		mergedNodes:  make([]int, 0, capHint),
		mixScratch:   make([]float32, MaxChannels*renderQuantum),
	}
}

// Remaining returns the number of frames remaining to render.
func (s *GraphStream) Remaining() int {
	return max(s.g.Length-s.quantumStart, 0)
}

// Channels returns the output channel count of the graph.
func (s *GraphStream) Channels() int {
	return s.g.NumberOfChannels
}

// SampleRate returns the graph's sample rate in Hz.
func (s *GraphStream) SampleRate() float64 {
	return s.g.SampleRate
}

// Length returns the graph's total length in frames.
func (s *GraphStream) Length() int {
	return s.g.Length
}

func (s *GraphStream) mixInputs(indices []int, inactiveCh2Count int, inactiveHighCh []int, clamp int, hasClamp bool, count int) mixedInput {
	maxCh := 1
	if inactiveCh2Count > 0 {
		maxCh = 2
	}
	for _, h := range inactiveHighCh {
		if h > maxCh {
			maxCh = h
		}
	}
	activeCount := 0
	singleSrc := 0
	for _, src := range indices {
		ch := s.compiled[src].outChannels
		if ch > maxCh {
			maxCh = ch
		}
		if !s.compiled[src].isSilent {
			activeCount++
			singleSrc = src
		}
	}
	if hasClamp && maxCh > clamp {
		maxCh = clamp
	}
	maxCh = max(maxCh, 1)
	if activeCount == 0 {
		return mixedInput{kind: mixedSilent, ch: maxCh}
	}
	if activeCount == 1 {
		srcCh := s.compiled[singleSrc].outChannels
		if srcCh == maxCh {
			return mixedInput{kind: mixedSingleSrc, srcIdx: singleSrc, ch: maxCh}
		}
		srcBuf := s.compiled[singleSrc].outBuf
		for c := 0; c < maxCh; c++ {
			sCh := min(c, srcCh-1)
			copy(s.mixScratch[c*renderQuantum:c*renderQuantum+count], srcBuf[sCh*renderQuantum:sCh*renderQuantum+count])
		}
		return mixedInput{kind: mixedScratch, ch: maxCh}
	}
	copiedFirst := false
	for _, src := range indices {
		if s.compiled[src].isSilent {
			continue
		}
		srcCh := s.compiled[src].outChannels
		srcBuf := s.compiled[src].outBuf
		if !copiedFirst {
			for c := 0; c < maxCh; c++ {
				sCh := min(c, srcCh-1)
				copy(s.mixScratch[c*renderQuantum:c*renderQuantum+count], srcBuf[sCh*renderQuantum:sCh*renderQuantum+count])
			}
			copiedFirst = true
		} else {
			for c := 0; c < maxCh; c++ {
				sCh := min(c, srcCh-1)
				srcS := srcBuf[sCh*renderQuantum : sCh*renderQuantum+count]
				dstS := s.mixScratch[c*renderQuantum : c*renderQuantum+count]
				for i := 0; i < count; i++ {
					dstS[i] += srcS[i]
				}
			}
		}
	}
	return mixedInput{kind: mixedScratch, ch: maxCh}
}

func (s *GraphStream) resolveInput(mixed mixedInput) (base []float32, ch int, silent bool) {
	switch mixed.kind {
	case mixedSilent:
		return nil, mixed.ch, true
	case mixedSingleSrc:
		return s.compiled[mixed.srcIdx].outBuf, mixed.ch, false
	default:
		return s.mixScratch, mixed.ch, false
	}
}

func (s *GraphStream) retireNode(idx int) {
	s.compiled[idx].isSilent = true
	finalCh := s.compiled[idx].outChannels
	for _, dst := range s.compiled[idx].audioConsumers {
		awake := s.compiled[dst].awakeInputs
		for i, x := range awake {
			if x == idx {
				awake[i] = awake[len(awake)-1]
				s.compiled[dst].awakeInputs = awake[:len(awake)-1]
				break
			}
		}
		s.compiled[dst].liveNonDoneInput--
		if finalCh == 2 {
			s.compiled[dst].inactiveCh2Count++
		} else if finalCh > 2 {
			s.compiled[dst].inactiveHighCh = append(s.compiled[dst].inactiveHighCh, finalCh)
		}
	}
}

// NextQuantum renders the next quantum (up to 128 frames) into planar out[ch][:n].
// Each out[ch] must have length >= 128 (or >= Remaining()).
// Returns the number of frames rendered (0 when the graph has reached Length).
func (s *GraphStream) NextQuantum(out [][]float32) int {
	if s.quantumStart >= s.g.Length {
		return 0
	}
	count := min(renderQuantum, s.g.Length-s.quantumStart)

	if s.wakeCursor < len(s.wakeSchedule) && s.wakeSchedule[s.wakeCursor].quantum <= s.quantumIdx {
		s.wakingBatch = s.wakingBatch[:0]
		for s.wakeCursor < len(s.wakeSchedule) && s.wakeSchedule[s.wakeCursor].quantum <= s.quantumIdx {
			idx := s.wakeSchedule[s.wakeCursor].idx
			s.wakeCursor++
			s.wakingBatch = append(s.wakingBatch, idx)
			initCh := s.compiled[idx].initialChannels
			for _, dst := range s.compiled[idx].audioConsumers {
				s.compiled[dst].awakeInputs = append(s.compiled[dst].awakeInputs, idx)
				if initCh == 2 {
					s.compiled[dst].inactiveCh2Count--
				} else if initCh > 2 {
					hiList := s.compiled[dst].inactiveHighCh
					for hi, v := range hiList {
						if v == initCh {
							s.compiled[dst].inactiveHighCh = append(hiList[:hi], hiList[hi+1:]...)
							break
						}
					}
				}
			}
		}
		if len(s.activeNodes) == 0 {
			s.activeNodes = append(s.activeNodes, s.wakingBatch...)
		} else {
			s.mergedNodes = s.mergedNodes[:0]
			a, b := 0, 0
			for a < len(s.activeNodes) && b < len(s.wakingBatch) {
				if s.activeNodes[a] < s.wakingBatch[b] {
					s.mergedNodes = append(s.mergedNodes, s.activeNodes[a])
					a++
				} else {
					s.mergedNodes = append(s.mergedNodes, s.wakingBatch[b])
					b++
				}
			}
			s.mergedNodes = append(s.mergedNodes, s.activeNodes[a:]...)
			s.mergedNodes = append(s.mergedNodes, s.wakingBatch[b:]...)
			s.activeNodes, s.mergedNodes = s.mergedNodes, s.activeNodes
		}
	}

	var retiredPositions []int
	for pos := 0; pos < len(s.activeNodes); pos++ {
		idx := s.activeNodes[pos]
		cn := &s.compiled[idx]

		for mi := range cn.modulations {
			ms := &cn.modulations[mi]
			eval := &s.paramEvals[ms.evalIdx]
			eval.ClearModulation(count)
			for _, srcIdx := range ms.sourceIndices {
				if !s.compiled[srcIdx].isSilent && len(s.compiled[srcIdx].outBuf) > 0 {
					eval.AddModulationPlanar(s.compiled[srcIdx].outBuf, renderQuantum, s.compiled[srcIdx].outChannels, count)
				}
			}
		}

		switch cn.kind {
		case gnOscillator:
			osc := s.g.nodes[cn.nodeID].oscillator
			if osc.StopFrame != nil && int64(s.quantumStart) >= *osc.StopFrame {
				cn.outChannels = 1
				s.retireNode(idx)
				retiredPositions = append(retiredPositions, pos)
				continue
			}
			if len(cn.outBuf) < renderQuantum {
				cn.outBuf = make([]float32, renderQuantum)
			}
			silent := osc.ProcessBlock(
				cn.outBuf,
				count,
				int64(s.quantumStart),
				s.g.SampleRate,
				&s.paramEvals[cn.evalOffset],
				&s.paramEvals[cn.evalOffset+1],
			)
			cn.outChannels = 1
			cn.isSilent = silent

		case gnBufferSource:
			bs := s.g.nodes[cn.nodeID].bufferSource
			ch := 1
			if bs.Buffer != nil {
				ch = bs.Buffer.NumberOfChannels()
			}
			if (bs.StopFrame != nil && int64(s.quantumStart) >= *bs.StopFrame) || bs.IsExhausted {
				cn.outChannels = ch
				s.retireNode(idx)
				retiredPositions = append(retiredPositions, pos)
				continue
			}
			needLen := ch * renderQuantum
			if len(cn.outBuf) < needLen {
				cn.outBuf = make([]float32, needLen)
			}
			silent := bs.ProcessBlock(
				cn.outBuf,
				renderQuantum,
				count,
				int64(s.quantumStart),
				s.g.SampleRate,
				&s.paramEvals[cn.evalOffset],
				&s.paramEvals[cn.evalOffset+1],
			)
			cn.outChannels = ch
			cn.isSilent = silent
			if silent && bs.IsExhausted {
				s.retireNode(idx)
				retiredPositions = append(retiredPositions, pos)
			}

		case gnGain:
			if cn.liveNonDoneInput == 0 {
				s.retireNode(idx)
				retiredPositions = append(retiredPositions, pos)
				continue
			}
			mixed := s.mixInputs(cn.awakeInputs, cn.inactiveCh2Count, cn.inactiveHighCh, cn.clampChannels, cn.hasClamp, count)
			inBase, inCh, inSilent := s.resolveInput(mixed)
			if inSilent {
				cn.outChannels = inCh
				cn.isSilent = true
				continue
			}
			needLen := inCh * renderQuantum
			if len(s.nodeOutScratch) < needLen {
				s.nodeOutScratch = make([]float32, needLen)
			}
			gNode := s.g.nodes[cn.nodeID].gain
			silent := gNode.ProcessBlock(
				inBase,
				renderQuantum,
				inCh,
				false,
				s.nodeOutScratch[:needLen],
				renderQuantum,
				count,
				s.quantumStart,
				s.g.SampleRate,
				&s.paramEvals[cn.evalOffset],
			)
			cn.outChannels = inCh
			cn.isSilent = silent
			if !silent {
				if len(cn.outBuf) < needLen {
					cn.outBuf = make([]float32, needLen)
				}
				copy(cn.outBuf[:needLen], s.nodeOutScratch[:needLen])
			}

		case gnBiquad:
			mixed := s.mixInputs(cn.awakeInputs, cn.inactiveCh2Count, cn.inactiveHighCh, cn.clampChannels, cn.hasClamp, count)
			inBase, inCh, inSilent := s.resolveInput(mixed)
			bq := s.g.nodes[cn.nodeID].biquad
			if inSilent && bq.IsSettled() {
				cn.outChannels = inCh
				cn.isSilent = true
				if cn.liveNonDoneInput == 0 {
					s.retireNode(idx)
					retiredPositions = append(retiredPositions, pos)
				}
				continue
			}
			needLen := inCh * renderQuantum
			if len(s.nodeOutScratch) < needLen {
				s.nodeOutScratch = make([]float32, needLen)
			}
			silent := bq.ProcessBlock(
				inBase,
				renderQuantum,
				inCh,
				inSilent,
				s.nodeOutScratch[:needLen],
				renderQuantum,
				count,
				s.quantumStart,
				s.g.SampleRate,
				&s.paramEvals[cn.evalOffset],
				&s.paramEvals[cn.evalOffset+1],
				&s.paramEvals[cn.evalOffset+2],
				&s.paramEvals[cn.evalOffset+3],
			)
			cn.outChannels = inCh
			cn.isSilent = silent
			if !silent {
				if len(cn.outBuf) < needLen {
					cn.outBuf = make([]float32, needLen)
				}
				copy(cn.outBuf[:needLen], s.nodeOutScratch[:needLen])
			}

		case gnPanner:
			if cn.liveNonDoneInput == 0 {
				cn.outChannels = 2
				s.retireNode(idx)
				retiredPositions = append(retiredPositions, pos)
				continue
			}
			mixed := s.mixInputs(cn.awakeInputs, cn.inactiveCh2Count, cn.inactiveHighCh, cn.clampChannels, cn.hasClamp, count)
			inBase, inCh, inSilent := s.resolveInput(mixed)
			if inSilent {
				cn.outChannels = 2
				cn.isSilent = true
				continue
			}
			needLen := 2 * renderQuantum
			if len(s.nodeOutScratch) < needLen {
				s.nodeOutScratch = make([]float32, needLen)
			}
			panner := s.g.nodes[cn.nodeID].panner
			silent := panner.ProcessBlock(
				inBase,
				renderQuantum,
				inCh,
				false,
				s.nodeOutScratch[:needLen],
				renderQuantum,
				count,
				s.quantumStart,
				s.g.SampleRate,
				&s.paramEvals[cn.evalOffset],
			)
			cn.outChannels = 2
			cn.isSilent = silent
			if !silent {
				if len(cn.outBuf) < needLen {
					cn.outBuf = make([]float32, needLen)
				}
				copy(cn.outBuf[:needLen], s.nodeOutScratch[:needLen])
			}

		case gnCompressor:
			mixed := s.mixInputs(cn.awakeInputs, cn.inactiveCh2Count, cn.inactiveHighCh, cn.clampChannels, cn.hasClamp, count)
			inBase, inCh, inSilent := s.resolveInput(mixed)
			needLen := 2 * renderQuantum
			if len(s.nodeOutScratch) < needLen {
				s.nodeOutScratch = make([]float32, needLen)
			}
			comp := s.g.nodes[cn.nodeID].compressor
			silent := comp.ProcessBlock(
				inBase,
				renderQuantum,
				inCh,
				inSilent,
				s.nodeOutScratch[:needLen],
				renderQuantum,
				count,
				s.quantumStart,
				s.g.SampleRate,
				&s.paramEvals[cn.evalOffset],
				&s.paramEvals[cn.evalOffset+1],
				&s.paramEvals[cn.evalOffset+2],
				&s.paramEvals[cn.evalOffset+3],
				&s.paramEvals[cn.evalOffset+4],
			)
			cn.outChannels = 2
			cn.isSilent = silent
			if !silent {
				if len(cn.outBuf) < needLen {
					cn.outBuf = make([]float32, needLen)
				}
				copy(cn.outBuf[:needLen], s.nodeOutScratch[:needLen])
			}

		case gnConvolver:
			mixed := s.mixInputs(cn.awakeInputs, cn.inactiveCh2Count, cn.inactiveHighCh, cn.clampChannels, cn.hasClamp, count)
			inBase, inCh, inSilent := s.resolveInput(mixed)
			convNode := s.g.nodes[cn.nodeID].convolver
			conv := convNode.Prepare(inCh, s.g.SampleRate)
			if conv == nil {
				cn.outChannels = 1
				cn.isSilent = true
				continue
			}
			outCh := conv.OutputChannelCount
			needLen := outCh * renderQuantum
			if len(s.nodeOutScratch) < needLen {
				s.nodeOutScratch = make([]float32, needLen)
			}
			silent := conv.ProcessBlock(inBase, renderQuantum, inCh, inSilent, s.nodeOutScratch[:needLen], renderQuantum, count)
			cn.outChannels = outCh
			cn.isSilent = silent
			if !silent {
				if len(cn.outBuf) < needLen {
					cn.outBuf = make([]float32, needLen)
				}
				copy(cn.outBuf[:needLen], s.nodeOutScratch[:needLen])
			}

		case gnDelay:
			delay := s.g.nodes[cn.nodeID].delay
			if cn.cyclic {
				outCh := delay.OutputChannelCount()
				cn.outChannels = outCh
				needLen := outCh * renderQuantum
				if len(cn.outBuf) < needLen {
					cn.outBuf = make([]float32, needLen)
				}
				silent := delay.ReadCycleBlock(
					cn.outBuf,
					renderQuantum,
					count,
					s.quantumStart,
					s.g.SampleRate,
					&s.paramEvals[cn.evalOffset],
				)
				cn.isSilent = silent
			} else {
				mixed := s.mixInputs(cn.awakeInputs, cn.inactiveCh2Count, cn.inactiveHighCh, cn.clampChannels, cn.hasClamp, count)
				inBase, inCh, inSilent := s.resolveInput(mixed)
				if inSilent && delay.IsDrained() {
					cn.outChannels = inCh
					cn.isSilent = true
					if cn.liveNonDoneInput == 0 {
						s.retireNode(idx)
						retiredPositions = append(retiredPositions, pos)
					}
					continue
				}
				needLen := inCh * renderQuantum
				if len(s.nodeOutScratch) < needLen {
					s.nodeOutScratch = make([]float32, needLen)
				}
				silent := delay.ProcessBlock(
					inBase,
					renderQuantum,
					inCh,
					inSilent,
					s.nodeOutScratch[:needLen],
					renderQuantum,
					count,
					s.quantumStart,
					s.g.SampleRate,
					&s.paramEvals[cn.evalOffset],
				)
				cn.outChannels = inCh
				cn.isSilent = silent
				if !silent {
					if len(cn.outBuf) < needLen {
						cn.outBuf = make([]float32, needLen)
					}
					copy(cn.outBuf[:needLen], s.nodeOutScratch[:needLen])
				}
			}

		case gnDestination:
			mixed := s.mixInputs(cn.awakeInputs, cn.inactiveCh2Count, cn.inactiveHighCh, cn.clampChannels, cn.hasClamp, count)
			inBase, inCh, inSilent := s.resolveInput(mixed)
			if inSilent || inBase == nil {
				cn.outChannels = 2
				cn.isSilent = true
				continue
			}
			needLen := 2 * renderQuantum
			if len(s.nodeOutScratch) < needLen {
				s.nodeOutScratch = make([]float32, needLen)
			}
			copy(s.nodeOutScratch[:count], inBase[:count])
			rOff := 0
			if inCh >= 2 {
				rOff = renderQuantum
			}
			copy(s.nodeOutScratch[renderQuantum:renderQuantum+count], inBase[rOff:rOff+count])
			cn.outChannels = 2
			cn.isSilent = false
			if len(cn.outBuf) < needLen {
				cn.outBuf = make([]float32, needLen)
			}
			copy(cn.outBuf[:needLen], s.nodeOutScratch[:needLen])
		}
	}

	if len(retiredPositions) > 0 {
		for i := len(retiredPositions) - 1; i >= 0; i-- {
			p := retiredPositions[i]
			s.activeNodes = append(s.activeNodes[:p], s.activeNodes[p+1:]...)
		}
	}

	for _, cw := range s.cyclicWrites {
		mixed := s.mixInputs(cw.inputIndices, 0, nil, cw.clampChannels, cw.hasClamp, count)
		inBase, inCh, inSilent := s.resolveInput(mixed)
		if nd, ok := s.g.nodes[cw.nodeID]; ok && nd.kind == gnDelay {
			nd.delay.WriteCycleBlock(inBase, renderQuantum, inCh, inSilent, count)
		}
	}

	for c := 0; c < len(out); c++ {
		clear(out[c][:count])
	}
	if s.destIndex >= 0 && !s.compiled[s.destIndex].isSilent && len(s.compiled[s.destIndex].outBuf) > 0 {
		chCount := min(len(out), min(s.g.NumberOfChannels, s.compiled[s.destIndex].outChannels))
		for c := 0; c < chCount; c++ {
			copy(out[c][:count], s.compiled[s.destIndex].outBuf[c*renderQuantum:c*renderQuantum+count])
		}
	}

	s.quantumStart += count
	s.quantumIdx++
	return count
}

// Render renders the entire graph offline into NumberOfChannels x Length planar float32 slices.
func (g *AudioGraph) Render() [][]float32 {
	result := make([][]float32, g.NumberOfChannels)
	for c := range result {
		result[c] = make([]float32, g.Length)
	}
	stream := g.NewStream()
	qOut := make([][]float32, g.NumberOfChannels)
	offset := 0
	for offset < g.Length {
		for c := range qOut {
			qOut[c] = result[c][offset:]
		}
		n := stream.NextQuantum(qOut)
		if n == 0 {
			break
		}
		offset += n
	}
	return result
}

// RenderToBuffer renders the graph and registers the output as a SampleBuffer, returning its ID.
func (g *AudioGraph) RenderToBuffer() int {
	id := g.ReserveBufferID()
	channels := g.Render()
	g.StoreRenderedBuffer(id, NewSampleBufferFromChannels(channels, g.SampleRate))
	return id
}
