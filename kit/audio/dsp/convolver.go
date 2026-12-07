package dsp

import "math"

// ConvolverNormalizationScale computes the Web Audio ConvolverNode normalization scale
// per https://www.w3.org/TR/webaudio/#dfn-calculatenormalizationscale.
func ConvolverNormalizationScale(channels [][]float32, sampleRate float64) float32 {
	const (
		gainCalibration           = float32(0.00125)
		gainCalibrationSampleRate = float32(44100.0)
		minPower                  = float32(0.000125)
	)
	var power float32
	for _, ch := range channels {
		var chPower float32
		for _, x := range ch {
			chPower += x * x
		}
		power += chPower
	}
	length := float32(1)
	if len(channels) > 0 {
		length = float32(len(channels[0]))
	}
	power = float32(math.Sqrt(float64(power / (float32(len(channels)) * length))))
	if !compIsFinite(power) || power < minPower {
		power = minPower
	}
	scale := 1.0 / power
	scale *= gainCalibration
	if sampleRate > 0.0 {
		scale *= gainCalibrationSampleRate / float32(sampleRate)
	}
	if len(channels) == 4 {
		scale *= 0.5
	}
	return scale
}

// ConvolutionEngine convolves one input channel with one impulse response channel
// using UPOLS (uniformly-partitioned overlap-save) FFT convolution.
type ConvolutionEngine struct {
	blockSize  int
	fftSize    int
	fft        *RealFftPlan32
	partitions int

	tileCount      int
	tilePartStride int
	hTiled         [][4]float32
	histTiled      [][4]float32
	hDC            []float32
	hNyq           []float32
	xDC            []float32
	xNyq           []float32
	histNonZero    []bool
	newestSlot     int

	inputAccum      []float32
	accumCount      int
	accumNonZero    bool
	pendingOutput   []float32
	pendingReadPos  int
	pendingWritePos int
	tail            []float32

	paddedBuf              []float32
	fftScratch             []Complex32
	binsBuf                []Complex32
	activeHPart            []int
	activeXPart            []int
	timeDomain             []float32
	nonZeroBlocksRemaining int
}

// NewConvolutionEngine constructs a partitioned convolution engine for impulse with power-of-2 blockSize >= 4.
func NewConvolutionEngine(impulse []float32, blockSize int) *ConvolutionEngine {
	if !isPowerOfTwo(blockSize) || blockSize < 4 {
		panic("dsp: ConvolutionEngine blockSize must be a power of 2 >= 4")
	}
	fftSize := blockSize * 2
	fftPlan := NewRealFftPlan32(fftSize)
	partitions := max(int(math.Ceil(float64(len(impulse))/float64(blockSize))), 1)

	tileCount := blockSize / 4
	tilePartStride := partitions * 2
	totalVecs := tileCount * tilePartStride

	engine := &ConvolutionEngine{
		blockSize:      blockSize,
		fftSize:        fftSize,
		fft:            fftPlan,
		partitions:     partitions,
		tileCount:      tileCount,
		tilePartStride: tilePartStride,
		hTiled:         make([][4]float32, totalVecs),
		histTiled:      make([][4]float32, totalVecs),
		hDC:            make([]float32, partitions),
		hNyq:           make([]float32, partitions),
		xDC:            make([]float32, partitions),
		xNyq:           make([]float32, partitions),
		histNonZero:    make([]bool, partitions),
		inputAccum:     make([]float32, blockSize),
		pendingOutput:  make([]float32, blockSize),
		tail:           make([]float32, blockSize),
		paddedBuf:      make([]float32, fftSize),
		fftScratch:     make([]Complex32, blockSize),
		binsBuf:        make([]Complex32, blockSize+1),
		activeHPart:    make([]int, partitions),
		activeXPart:    make([]int, partitions),
		timeDomain:     make([]float32, fftSize),
	}

	padded := make([]float32, fftSize)
	for p := 0; p < partitions; p++ {
		clear(padded)
		start := p * blockSize
		end := min(len(impulse), start+blockSize)
		if start < end {
			copy(padded[:end-start], impulse[start:end])
		}
		engine.fft.Forward(padded, engine.fftScratch, engine.binsBuf)
		engine.hDC[p] = engine.binsBuf[0].Re
		engine.hNyq[p] = engine.binsBuf[blockSize].Re
		packBinsIntoTiled(engine.binsBuf, blockSize, engine.tileCount, engine.tilePartStride, engine.hTiled, p)
	}
	return engine
}

func packBinsIntoTiled(bins []Complex32, blockSize, tileCount, tilePartStride int, tiledOut [][4]float32, partition int) {
	pOff := partition * 2
	for t := 0; t < tileCount; t++ {
		kBase := t * 4
		var re, im [4]float32
		for lane := 0; lane < 4; lane++ {
			k := kBase + lane
			if k > 0 && k < blockSize {
				re[lane] = bins[k].Re
				im[lane] = bins[k].Im
			}
		}
		dst := t*tilePartStride + pOff
		tiledOut[dst] = re
		tiledOut[dst+1] = im
	}
}

// IsIdle reports whether no active impulse tail or pending output remains.
func (e *ConvolutionEngine) IsIdle() bool {
	return e.nonZeroBlocksRemaining == 0 && !e.accumNonZero && e.pendingReadPos == e.pendingWritePos
}

// Process convolves input into out over min(len(input), len(out)) samples.
func (e *ConvolutionEngine) Process(input, out []float32) {
	count := min(len(input), len(out))
	e.ProcessRaw(input[:count], false, count, out[:count])
}

// ProcessRaw processes count samples with silence fast-path. Returns true when output is silent.
func (e *ConvolutionEngine) ProcessRaw(srcBase []float32, isSilent bool, count int, outBase []float32) bool {
	if isSilent && e.IsIdle() {
		total := e.accumCount + count
		if total >= e.blockSize {
			blocks := total / e.blockSize
			for b := 0; b < blocks; b++ {
				e.histNonZero[e.newestSlot] = false
				e.newestSlot++
				if e.newestSlot == e.partitions {
					e.newestSlot = 0
				}
			}
			e.accumCount = total % e.blockSize
		} else {
			e.accumCount = total
		}
		return true
	}

	inOffset := 0
	remaining := count
	for remaining > 0 {
		take := min(e.blockSize-e.accumCount, remaining)
		if isSilent || srcBase == nil {
			clear(e.inputAccum[e.accumCount : e.accumCount+take])
		} else {
			copy(e.inputAccum[e.accumCount:e.accumCount+take], srcBase[inOffset:inOffset+take])
			e.accumNonZero = true
		}
		e.accumCount += take
		inOffset += take
		remaining -= take
		if e.accumCount == e.blockSize {
			e.runBlock()
			e.accumCount = 0
			e.accumNonZero = false
		}
	}

	avail := min(count, e.pendingWritePos-e.pendingReadPos)
	if avail > 0 {
		copy(outBase[:avail], e.pendingOutput[e.pendingReadPos:e.pendingReadPos+avail])
		e.pendingReadPos += avail
		if e.pendingReadPos == e.pendingWritePos {
			e.pendingReadPos = 0
			e.pendingWritePos = 0
		}
	}
	if avail < count {
		clear(outBase[avail:count])
	}
	return false
}

func (e *ConvolutionEngine) ensurePendingCapacity(extra int) {
	unread := e.pendingWritePos - e.pendingReadPos
	if e.pendingWritePos+extra <= len(e.pendingOutput) {
		return
	}
	if unread == 0 {
		e.pendingReadPos = 0
		e.pendingWritePos = 0
		if extra > len(e.pendingOutput) {
			e.pendingOutput = make([]float32, extra)
		}
		return
	}
	needed := unread + extra
	if needed <= len(e.pendingOutput) {
		copy(e.pendingOutput[:unread], e.pendingOutput[e.pendingReadPos:e.pendingWritePos])
		e.pendingReadPos = 0
		e.pendingWritePos = unread
	} else {
		newLen := max(needed, len(e.pendingOutput)*2)
		grown := make([]float32, newLen)
		copy(grown[:unread], e.pendingOutput[e.pendingReadPos:e.pendingWritePos])
		e.pendingOutput = grown
		e.pendingReadPos = 0
		e.pendingWritePos = unread
	}
}

func (e *ConvolutionEngine) runBlock() {
	var peak float32
	if e.accumNonZero {
		peak = PeakAbsF32(e.inputAccum)
	}
	if peak > 0.0 {
		e.nonZeroBlocksRemaining = e.partitions + 1
		e.histNonZero[e.newestSlot] = true
	} else if e.nonZeroBlocksRemaining == 0 {
		e.histNonZero[e.newestSlot] = false
		e.ensurePendingCapacity(e.blockSize)
		clear(e.pendingOutput[e.pendingWritePos : e.pendingWritePos+e.blockSize])
		e.pendingWritePos += e.blockSize
		e.newestSlot++
		if e.newestSlot == e.partitions {
			e.newestSlot = 0
		}
		return
	} else {
		e.histNonZero[e.newestSlot] = false
		e.nonZeroBlocksRemaining--
	}

	if e.histNonZero[e.newestSlot] {
		copy(e.paddedBuf[:e.blockSize], e.inputAccum)
		clear(e.paddedBuf[e.blockSize:])
		e.fft.Forward(e.paddedBuf, e.fftScratch, e.binsBuf)
		e.xDC[e.newestSlot] = e.binsBuf[0].Re
		e.xNyq[e.newestSlot] = e.binsBuf[e.blockSize].Re
		packBinsIntoTiled(e.binsBuf, e.blockSize, e.tileCount, e.tilePartStride, e.histTiled, e.newestSlot)
	}

	activeCount := 0
	var dc, nyq float32
	slot := e.newestSlot
	for p := 0; p < e.partitions; p++ {
		if e.histNonZero[slot] {
			dc += e.hDC[p] * e.xDC[slot]
			nyq += e.hNyq[p] * e.xNyq[slot]
			e.activeHPart[activeCount] = p * 2
			e.activeXPart[activeCount] = slot * 2
			activeCount++
		}
		if slot == 0 {
			slot = e.partitions - 1
		} else {
			slot--
		}
	}

	if activeCount == 0 {
		e.ensurePendingCapacity(e.blockSize)
		copy(e.pendingOutput[e.pendingWritePos:e.pendingWritePos+e.blockSize], e.tail)
		clear(e.tail)
		e.pendingWritePos += e.blockSize
		e.newestSlot++
		if e.newestSlot == e.partitions {
			e.newestSlot = 0
		}
		return
	}

	e.runBlockMAC(activeCount)

	e.binsBuf[0] = Complex32{Re: dc, Im: 0}
	e.binsBuf[e.blockSize] = Complex32{Re: nyq, Im: 0}

	e.fft.Inverse(e.binsBuf, e.fftScratch, e.timeDomain)

	e.ensurePendingCapacity(e.blockSize)
	outSlice := e.pendingOutput[e.pendingWritePos : e.pendingWritePos+e.blockSize]
	AddArraysIntoF32(outSlice, e.timeDomain[:e.blockSize], e.tail)
	copy(e.tail, e.timeDomain[e.blockSize:e.fftSize])
	e.pendingWritePos += e.blockSize
	e.newestSlot++
	if e.newestSlot == e.partitions {
		e.newestSlot = 0
	}
}

func (e *ConvolutionEngine) runBlockMAC(activeCount int) {
	for t := 0; t < e.tileCount; t++ {
		tileOff := t * e.tilePartStride
		var accRP, accRN, accI [4]float32
		for a := 0; a < activeCount; a++ {
			hIdx := tileOff + e.activeHPart[a]
			xIdx := tileOff + e.activeXPart[a]
			hr := e.hTiled[hIdx]
			hi := e.hTiled[hIdx+1]
			xr := e.histTiled[xIdx]
			xi := e.histTiled[xIdx+1]
			accRP[0] += hr[0] * xr[0]
			accRN[0] += hi[0] * xi[0]
			accI[0] += hr[0]*xi[0] + hi[0]*xr[0]

			accRP[1] += hr[1] * xr[1]
			accRN[1] += hi[1] * xi[1]
			accI[1] += hr[1]*xi[1] + hi[1]*xr[1]

			accRP[2] += hr[2] * xr[2]
			accRN[2] += hi[2] * xi[2]
			accI[2] += hr[2]*xi[2] + hi[2]*xr[2]

			accRP[3] += hr[3] * xr[3]
			accRN[3] += hi[3] * xi[3]
			accI[3] += hr[3]*xi[3] + hi[3]*xr[3]
		}
		kBase := t * 4
		e.binsBuf[kBase] = Complex32{Re: accRP[0] - accRN[0], Im: accI[0]}
		e.binsBuf[kBase+1] = Complex32{Re: accRP[1] - accRN[1], Im: accI[1]}
		e.binsBuf[kBase+2] = Complex32{Re: accRP[2] - accRN[2], Im: accI[2]}
		e.binsBuf[kBase+3] = Complex32{Re: accRP[3] - accRN[3], Im: accI[3]}
	}
}

type convolverChannelEngine struct {
	srcChannel int
	engine     *ConvolutionEngine
}

// ConvolverDSP performs mono/stereo Web Audio ConvolverNode DSP processing.
type ConvolverDSP struct {
	engines            []convolverChannelEngine
	OutputChannelCount int
}

// NewConvolverDSP constructs a ConvolverDSP from an impulse response buffer, returning nil if empty.
func NewConvolverDSP(impulse [][]float32, normalize bool, sampleRate float64, inputChannels, blockSize int) *ConvolverDSP {
	if len(impulse) == 0 || len(impulse[0]) == 0 {
		return nil
	}
	scale := float32(1.0)
	if normalize {
		scale = ConvolverNormalizationScale(impulse, sampleRate)
	}
	scaled := make([][]float32, len(impulse))
	for c, ch := range impulse {
		buf := make([]float32, len(ch))
		if scale == 1.0 {
			copy(buf, ch)
		} else {
			for i, x := range ch {
				buf[i] = x * scale
			}
		}
		scaled[c] = buf
	}
	irChannels := len(scaled)
	makeEngine := func(ch int) *ConvolutionEngine {
		idx := min(ch, irChannels-1)
		return NewConvolutionEngine(scaled[idx], blockSize)
	}

	var engines []convolverChannelEngine
	var outCh int
	switch {
	case inputChannels <= 1 && irChannels <= 1:
		engines = []convolverChannelEngine{{srcChannel: 0, engine: makeEngine(0)}}
		outCh = 1
	case inputChannels <= 1:
		engines = []convolverChannelEngine{
			{srcChannel: 0, engine: makeEngine(0)},
			{srcChannel: 0, engine: makeEngine(1)},
		}
		outCh = 2
	case irChannels <= 1:
		engines = []convolverChannelEngine{
			{srcChannel: 0, engine: makeEngine(0)},
			{srcChannel: 1, engine: makeEngine(0)},
		}
		outCh = 2
	default:
		engines = []convolverChannelEngine{
			{srcChannel: 0, engine: makeEngine(0)},
			{srcChannel: 1, engine: makeEngine(1)},
		}
		outCh = 2
	}
	return &ConvolverDSP{
		engines:            engines,
		OutputChannelCount: outCh,
	}
}

// ProcessBlock convolves planar input into planar output. Returns true when all output channels are silent.
func (d *ConvolverDSP) ProcessBlock(
	inBase []float32,
	inStride int,
	inChannels int,
	isSilent bool,
	outBase []float32,
	outStride int,
	count int,
) bool {
	allSilent := true
	for i := range d.engines {
		srcCh := d.engines[i].srcChannel
		if srcCh >= inChannels {
			srcCh = 0
		}
		var srcSlice []float32
		if !isSilent && inBase != nil {
			srcSlice = inBase[srcCh*inStride : srcCh*inStride+count]
		}
		outSlice := outBase[i*outStride : i*outStride+count]
		if !d.engines[i].engine.ProcessRaw(srcSlice, isSilent, count, outSlice) {
			allSilent = false
		}
	}
	return allSilent
}

// ConvolverNode implements a Web Audio ConvolverNode.
type ConvolverNode struct {
	Normalize          bool
	Buffer             *SampleBuffer
	dsp                *ConvolverDSP
	boundInputChannels int
}

// NewConvolverNode creates a ConvolverNode with Normalize enabled by default.
func NewConvolverNode() *ConvolverNode {
	return &ConvolverNode{
		Normalize:          true,
		boundInputChannels: -1,
	}
}

// Prepare initializes or re-binds the underlying ConvolverDSP for inputChannels and sampleRate.
func (n *ConvolverNode) Prepare(inputChannels int, sampleRate float64) *ConvolverDSP {
	if n.Buffer == nil {
		return nil
	}
	if n.dsp == nil || n.boundInputChannels != inputChannels {
		n.Buffer.mu.RLock()
		channels := n.Buffer.channels
		n.dsp = NewConvolverDSP(channels, n.Normalize, sampleRate, inputChannels, 2048)
		n.Buffer.mu.RUnlock()
		n.boundInputChannels = inputChannels
	}
	return n.dsp
}
