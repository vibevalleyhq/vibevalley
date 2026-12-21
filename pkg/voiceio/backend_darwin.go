//go:build darwin && !ios

package voiceio

import (
	"encoding/binary"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"vibevalley.dev/vibevalley/pkg/nativeabi"
)

// CoreAudio / AudioToolbox constants for kAudioUnitSubType_VoiceProcessingIO (VPIO).
const (
	kAudioUnitTypeOutput               uint32 = 0x61756F75 // 'auou'
	kAudioUnitSubTypeVoiceProcessingIO uint32 = 0x7670696F // 'vpio'
	kAudioUnitManufacturerApple        uint32 = 0x6170706C // 'appl'

	kAudioFormatLinearPCM         uint32 = 0x6C70636D // 'lpcm'
	kAudioFormatFlagIsSignedInt   uint32 = 1 << 2
	kAudioFormatFlagIsPacked      uint32 = 1 << 3
	kAudioFormatFlagsLinearPCMInt uint32 = kAudioFormatFlagIsSignedInt | kAudioFormatFlagIsPacked

	kAudioUnitScopeGlobal uint32 = 0
	kAudioUnitScopeInput  uint32 = 1
	kAudioUnitScopeOutput uint32 = 2

	kAudioUnitElementOutput uint32 = 0 // speaker / playback bus
	kAudioUnitElementInput  uint32 = 1 // microphone / capture bus

	kAudioUnitPropertyStreamFormat             uint32 = 8
	kAudioUnitPropertySetRenderCallback        uint32 = 23
	kAudioOutputUnitPropertyEnableIO           uint32 = 2003
	kAudioOutputUnitPropertySetInputCallback   uint32 = 2005
	kAUVoiceIOPropertyBypassVoiceProcessing    uint32 = 2100
	kAUVoiceIOPropertyVoiceProcessingEnableAGC uint32 = 2101
)

type audioComponentDescription struct {
	componentType         uint32
	componentSubType      uint32
	componentManufacturer uint32
	_                     uint32 // componentFlags (CoreAudio AudioComponentDescription ABI layout)
	_                     uint32 // componentFlagsMask (CoreAudio AudioComponentDescription ABI layout)
}

type audioStreamBasicDescription struct {
	sampleRate       float64
	formatID         uint32
	formatFlags      uint32
	bytesPerPacket   uint32
	framesPerPacket  uint32
	bytesPerFrame    uint32
	channelsPerFrame uint32
	bitsPerChannel   uint32
	reserved         uint32
}

type audioBuffer struct {
	numberChannels uint32
	dataByteSize   uint32
	data           unsafe.Pointer
}

type audioBufferList struct {
	numberBuffers uint32
	buffer        audioBuffer
}

type auRenderCallbackStruct struct {
	inputProc       uintptr
	inputProcRefCon uintptr
}

var (
	darwinAudioOnce sync.Once
	darwinAudioLib  *nativeabi.Library
	darwinAudioErr  error

	auComponentFindNext        func(comp uintptr, desc *audioComponentDescription) uintptr
	auComponentInstanceNew     func(comp uintptr, outInstance *uintptr) int32
	auComponentInstanceDispose func(unit uintptr) int32
	auUnitSetProperty          func(unit uintptr, propID, scope, element uint32, data unsafe.Pointer, dataSize uint32) int32
	auUnitGetProperty          func(unit uintptr, propID, scope, element uint32, outData unsafe.Pointer, ioDataSize *uint32) int32
	auUnitInitialize           func(unit uintptr) int32
	auUnitUninitialize         func(unit uintptr) int32
	auOutputUnitStart          func(unit uintptr) int32
	auOutputUnitStop           func(unit uintptr) int32
	auUnitRender               func(unit uintptr, flags *uint32, timeStamp unsafe.Pointer, busNumber, numberFrames uint32, ioData *audioBufferList) int32

	// Active VPIO instance table keyed by handle ID so purego callbacks stay allocation-free.
	darwinInstancesMu sync.RWMutex
	darwinInstances   = make(map[uintptr]*darwinVPIOBackend)
	darwinNextHandle  atomic.Uintptr

	darwinRenderCB uintptr
	darwinInputCB  uintptr
	darwinCBOnce   sync.Once
)

func init() {
	nativeabi.RegisterProbe("voiceio", func() nativeabi.ProbeReport {
		_ = LoadAudioToolbox()
		if darwinAudioLib == nil {
			rep := nativeabi.ProbeReport{Subsystem: "voiceio", Available: false, Degraded: true}
			if darwinAudioErr != nil {
				rep.Detail = darwinAudioErr.Error()
			}
			return rep
		}
		return nativeabi.Summarize("voiceio", darwinAudioLib)
	})
}

// LoadAudioToolbox dynamically resolves AudioToolbox VPIO symbols via nativeabi (CGO_ENABLED=0).
func LoadAudioToolbox() error {
	darwinAudioOnce.Do(func() {
		lib, err := nativeabi.Open("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox")
		if err != nil {
			darwinAudioErr = &DeviceError{Op: "dlopen", Message: "AudioToolbox.framework unavailable", Err: err}
			return
		}
		lib.Bind(&auComponentFindNext, "AudioComponentFindNext")
		lib.Bind(&auComponentInstanceNew, "AudioComponentInstanceNew")
		lib.Bind(&auComponentInstanceDispose, "AudioComponentInstanceDispose")
		lib.Bind(&auUnitSetProperty, "AudioUnitSetProperty")
		lib.Bind(&auUnitGetProperty, "AudioUnitGetProperty")
		lib.Bind(&auUnitInitialize, "AudioUnitInitialize")
		lib.Bind(&auUnitUninitialize, "AudioUnitUninitialize")
		lib.Bind(&auOutputUnitStart, "AudioOutputUnitStart")
		lib.Bind(&auOutputUnitStop, "AudioOutputUnitStop")
		lib.Bind(&auUnitRender, "AudioUnitRender")
		darwinAudioLib = lib
		if !lib.OK() {
			darwinAudioErr = lib.Err()
		}
	})
	return darwinAudioErr
}

func initDarwinCallbacks() {
	darwinCBOnce.Do(func() {
		darwinRenderCB = purego.NewCallback(darwinRenderCallback)
		darwinInputCB = purego.NewCallback(darwinInputCallback)
	})
}

func lookupDarwinInstance(handle uintptr) *darwinVPIOBackend {
	darwinInstancesMu.RLock()
	inst := darwinInstances[handle]
	darwinInstancesMu.RUnlock()
	return inst
}

// darwinRenderCallback supplies downlink PCM16 audio into VPIO bus 0 (speaker output).
func darwinRenderCallback(inRefCon uintptr, _ unsafe.Pointer, _ unsafe.Pointer, _ uint32, inNumberFrames uint32, ioData *audioBufferList) int32 {
	inst := lookupDarwinInstance(inRefCon)
	if inst == nil || ioData == nil {
		return 0
	}
	if ioData.numberBuffers == 0 || ioData.buffer.data == nil {
		return 0
	}
	byteLen := min(int(inNumberFrames)*int(ioData.buffer.numberChannels)*2, int(ioData.buffer.dataByteSize))
	if byteLen <= 0 {
		return 0
	}
	dst := unsafe.Slice((*byte)(ioData.buffer.data), byteLen)
	inst.playback.pullPCM(dst)
	return 0
}

// darwinInputCallback pulls hardware-AEC processed microphone PCM from VPIO bus 1 into CaptureRing.
func darwinInputCallback(inRefCon uintptr, ioActionFlags *uint32, inTimeStamp unsafe.Pointer, inBusNumber uint32, inNumberFrames uint32, _ unsafe.Pointer) int32 {
	inst := lookupDarwinInstance(inRefCon)
	if inst == nil || inNumberFrames == 0 {
		return 0
	}
	unit := inst.activeUnit.Load()
	if unit == 0 {
		return 0
	}
	byteLen := int(inNumberFrames) * 2
	inst.scratchMu.Lock()
	if len(inst.captureScratch) < byteLen {
		inst.captureScratch = make([]byte, byteLen)
	}
	buf := inst.captureScratch[:byteLen]
	abl := audioBufferList{
		numberBuffers: 1,
		buffer: audioBuffer{
			numberChannels: 1,
			dataByteSize:   uint32(byteLen),
			data:           unsafe.Pointer(&buf[0]),
		},
	}
	var flags uint32
	if ioActionFlags != nil {
		flags = *ioActionFlags
	}
	status := auUnitRender(unit, &flags, inTimeStamp, inBusNumber, inNumberFrames, &abl)
	if status == 0 && abl.buffer.dataByteSize > 0 {
		n := min(int(abl.buffer.dataByteSize), len(buf))
		if inst.captureRate == DefaultCaptureSampleRate {
			inst.captureRing.Write(buf[:n])
		} else {
			resampled := resampleMonoPCM16(buf[:n], inst.captureRate, DefaultCaptureSampleRate)
			inst.captureRing.Write(resampled)
		}
	}
	inst.scratchMu.Unlock()
	return status
}

func resampleMonoPCM16(src []byte, inRate, outRate uint32) []byte {
	inSamples := len(src) / 2
	if inSamples == 0 || inRate == 0 || outRate == 0 {
		return nil
	}
	if inRate == outRate {
		return src
	}
	ratio := float64(inRate) / float64(outRate)
	outSamples := int(math.Floor(float64(inSamples) / ratio))
	if outSamples <= 0 {
		return nil
	}
	out := make([]byte, outSamples*2)
	for i := range outSamples {
		pos := float64(i) * ratio
		idx := int(pos)
		frac := pos - float64(idx)
		s0 := float64(int16(binary.LittleEndian.Uint16(src[idx*2 : idx*2+2])))
		s1 := s0
		if idx+1 < inSamples {
			s1 = float64(int16(binary.LittleEndian.Uint16(src[(idx+1)*2 : (idx+1)*2+2])))
		}
		val := s0 + (s1-s0)*frac
		if val > 32767 {
			val = 32767
		} else if val < -32768 {
			val = -32768
		}
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(int16(math.Round(val))))
	}
	return out
}

type darwinVPIOBackend struct {
	mu             sync.Mutex
	handle         uintptr
	unit           uintptr
	activeUnit     atomic.Uintptr
	captureActive  bool
	duplexActive   bool
	captureRate    uint32
	playbackFormat PcmFormat
	captureRing    *CaptureRing
	playback       playbackFIFO

	scratchMu      sync.Mutex
	captureScratch []byte
}

// NewPlatformBackend returns the macOS AudioToolbox VoiceProcessingIO (VPIO) backend.
func NewPlatformBackend() Backend {
	handle := darwinNextHandle.Add(1)
	b := &darwinVPIOBackend{
		handle:      handle,
		captureRate: DefaultCaptureSampleRate,
		captureRing: NewCaptureRing(CaptureRingCapacity, CaptureFrameBytes),
	}
	darwinInstancesMu.Lock()
	darwinInstances[handle] = b
	darwinInstancesMu.Unlock()
	return b
}

func (b *darwinVPIOBackend) AECMode() AECMode {
	if err := LoadAudioToolbox(); err != nil {
		return AECModePTTFallback
	}
	return AECModeHardware
}

func (b *darwinVPIOBackend) startUnitLocked(enableInput, enableOutput bool, playFormat PcmFormat) error {
	if err := LoadAudioToolbox(); err != nil {
		return err
	}
	initDarwinCallbacks()

	desc := audioComponentDescription{
		componentType:         kAudioUnitTypeOutput,
		componentSubType:      kAudioUnitSubTypeVoiceProcessingIO,
		componentManufacturer: kAudioUnitManufacturerApple,
	}
	comp := auComponentFindNext(0, &desc)
	if comp == 0 {
		return &DeviceError{Op: "AudioComponentFindNext", Message: "kAudioUnitSubType_VoiceProcessingIO not found", Err: ErrDeviceUnavailable}
	}
	var unit uintptr
	if st := auComponentInstanceNew(comp, &unit); st != 0 || unit == 0 {
		return &DeviceError{Op: "AudioComponentInstanceNew", Message: fmt.Sprintf("OSStatus %d", st), Err: ErrDeviceUnavailable}
	}

	cleanup := func() {
		auOutputUnitStop(unit)
		auUnitUninitialize(unit)
		auComponentInstanceDispose(unit)
	}

	var inFlag uint32
	if enableInput {
		inFlag = 1
	}
	if st := auUnitSetProperty(unit, kAudioOutputUnitPropertyEnableIO, kAudioUnitScopeInput, kAudioUnitElementInput, unsafe.Pointer(&inFlag), uint32(unsafe.Sizeof(inFlag))); st != 0 {
		cleanup()
		return &DeviceError{Op: "EnableIO(input)", Message: fmt.Sprintf("OSStatus %d", st)}
	}

	var outFlag uint32
	if enableOutput {
		outFlag = 1
	}
	if st := auUnitSetProperty(unit, kAudioOutputUnitPropertyEnableIO, kAudioUnitScopeOutput, kAudioUnitElementOutput, unsafe.Pointer(&outFlag), uint32(unsafe.Sizeof(outFlag))); st != 0 {
		cleanup()
		return &DeviceError{Op: "EnableIO(output)", Message: fmt.Sprintf("OSStatus %d", st)}
	}

	// Ensure hardware AEC + AGC are enabled on the VoiceProcessingIO unit.
	var bypass uint32 = 0
	_ = auUnitSetProperty(unit, kAUVoiceIOPropertyBypassVoiceProcessing, kAudioUnitScopeGlobal, kAudioUnitElementInput, unsafe.Pointer(&bypass), uint32(unsafe.Sizeof(bypass)))
	var agc uint32 = 1
	_ = auUnitSetProperty(unit, kAUVoiceIOPropertyVoiceProcessingEnableAGC, kAudioUnitScopeGlobal, kAudioUnitElementInput, unsafe.Pointer(&agc), uint32(unsafe.Sizeof(agc)))

	if enableInput {
		capDesc := makePCM16ASBD(DefaultCaptureSampleRate, DefaultCaptureChannels)
		if st := auUnitSetProperty(unit, kAudioUnitPropertyStreamFormat, kAudioUnitScopeOutput, kAudioUnitElementInput, unsafe.Pointer(&capDesc), uint32(unsafe.Sizeof(capDesc))); st != 0 {
			cleanup()
			return &DeviceError{Op: "StreamFormat(input)", Message: fmt.Sprintf("OSStatus %d", st)}
		}
		b.captureRate = DefaultCaptureSampleRate
		inCB := auRenderCallbackStruct{
			inputProc:       darwinInputCB,
			inputProcRefCon: b.handle,
		}
		if st := auUnitSetProperty(unit, kAudioOutputUnitPropertySetInputCallback, kAudioUnitScopeGlobal, kAudioUnitElementInput, unsafe.Pointer(&inCB), uint32(unsafe.Sizeof(inCB))); st != 0 {
			cleanup()
			return &DeviceError{Op: "SetInputCallback", Message: fmt.Sprintf("OSStatus %d", st)}
		}
	}

	if enableOutput {
		playDesc := makePCM16ASBD(playFormat.SampleRate, playFormat.Channels)
		if st := auUnitSetProperty(unit, kAudioUnitPropertyStreamFormat, kAudioUnitScopeInput, kAudioUnitElementOutput, unsafe.Pointer(&playDesc), uint32(unsafe.Sizeof(playDesc))); st != 0 {
			cleanup()
			return &DeviceError{Op: "StreamFormat(output)", Message: fmt.Sprintf("OSStatus %d", st)}
		}
		renCB := auRenderCallbackStruct{
			inputProc:       darwinRenderCB,
			inputProcRefCon: b.handle,
		}
		if st := auUnitSetProperty(unit, kAudioUnitPropertySetRenderCallback, kAudioUnitScopeInput, kAudioUnitElementOutput, unsafe.Pointer(&renCB), uint32(unsafe.Sizeof(renCB))); st != 0 {
			cleanup()
			return &DeviceError{Op: "SetRenderCallback", Message: fmt.Sprintf("OSStatus %d", st)}
		}
	}

	if st := auUnitInitialize(unit); st != 0 {
		cleanup()
		return &DeviceError{Op: "AudioUnitInitialize", Message: fmt.Sprintf("OSStatus %d", st)}
	}
	b.unit = unit
	b.activeUnit.Store(unit)
	if st := auOutputUnitStart(unit); st != 0 {
		b.activeUnit.Store(0)
		b.unit = 0
		cleanup()
		return &DeviceError{Op: "AudioOutputUnitStart", Message: fmt.Sprintf("OSStatus %d", st)}
	}
	return nil
}

func (b *darwinVPIOBackend) teardownUnitLocked() {
	if b.unit != 0 {
		u := b.unit
		b.activeUnit.Store(0)
		b.unit = 0
		auOutputUnitStop(u)
		auUnitUninitialize(u)
		auComponentInstanceDispose(u)
	}
}

func makePCM16ASBD(sampleRate, channels uint32) audioStreamBasicDescription {
	bpf := channels * 2
	return audioStreamBasicDescription{
		sampleRate:       float64(sampleRate),
		formatID:         kAudioFormatLinearPCM,
		formatFlags:      kAudioFormatFlagsLinearPCMInt,
		bytesPerPacket:   bpf,
		framesPerPacket:  1,
		bytesPerFrame:    bpf,
		channelsPerFrame: channels,
		bitsPerChannel:   16,
	}
}

func (b *darwinVPIOBackend) StartPCM(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Fast barge-in reuse when VPIO full-duplex is already running with matching format.
	if b.captureActive && b.duplexActive && b.unit != 0 && b.playbackFormat == format {
		b.playback.start(format)
		return nil
	}
	b.playback.start(format)
	b.playbackFormat = format
	if b.captureActive {
		b.teardownUnitLocked()
		b.duplexActive = true
		return b.startUnitLocked(true, true, format)
	}
	b.teardownUnitLocked()
	return b.startUnitLocked(false, true, format)
}

func (b *darwinVPIOBackend) StartCallDuplex(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.captureActive {
		return ErrCaptureAlreadyActive
	}
	b.teardownUnitLocked()
	b.captureRing.Reset()
	b.playback.start(format)
	b.playbackFormat = format
	if err := b.startUnitLocked(true, true, format); err != nil {
		b.playback.stop()
		return err
	}
	b.captureActive = true
	b.duplexActive = true
	return nil
}

func (b *darwinVPIOBackend) AppendBytes(pcm []byte) error {
	return b.playback.appendPCM(pcm)
}

func (b *darwinVPIOBackend) PlaybackState() PlaybackState {
	return b.playback.state()
}

func (b *darwinVPIOBackend) CompletedFrames() uint64 {
	return b.playback.completed()
}

func (b *darwinVPIOBackend) StopOutput() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.playback.stop()
	if !b.captureActive {
		b.teardownUnitLocked()
	}
}

func (b *darwinVPIOBackend) CaptureStart() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.captureActive {
		return ErrCaptureAlreadyActive
	}
	b.captureRing.Reset()
	if err := b.startUnitLocked(true, false, PcmFormat{}); err != nil {
		return err
	}
	b.captureActive = true
	b.duplexActive = false
	return nil
}

func (b *darwinVPIOBackend) CaptureRead(dst []byte) (int, error) {
	return b.captureRing.ReadAligned(dst), nil
}

func (b *darwinVPIOBackend) CaptureStop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.captureActive = false
	b.duplexActive = false
	b.teardownUnitLocked()
	b.playback.stop()
	b.captureRing.Reset()
}

func (b *darwinVPIOBackend) Close() error {
	b.CaptureStop()
	darwinInstancesMu.Lock()
	delete(darwinInstances, b.handle)
	darwinInstancesMu.Unlock()
	return nil
}
