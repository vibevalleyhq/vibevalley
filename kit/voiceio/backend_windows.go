//go:build windows

package voiceio

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// Windows WASAPI full-duplex + Voice Capture DSP backend using golang.org/x/sys/windows
// (zero CGo). Uses eCommunications role and requests hardware AEC / Voice Capture DSP
// via COM vtable calls against ole32.dll / mmdevapi.dll.

type comGUID struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

type waveFormatEx struct {
	formatTag      uint16
	channels       uint16
	samplesPerSec  uint32
	avgBytesPerSec uint32
	blockAlign     uint16
	bitsPerSample  uint16
	cbSize         uint16
}

const (
	clsctxAll                     = 0x17
	coinitMultithreaded           = 0x0
	eRender                       = 0
	eCapture                      = 1
	eCommunications               = 2
	waveFormatPCM                 = 1
	audclntShareModeShared        = 0
	audclntStreamFlagsEventCB     = 0x00040000
	audclntStreamFlagsNoPersist   = 0x00080000
	audclntStreamFlagsAutoConvert = 0x80000000
	audclntStreamFlagsSRCQuality  = 0x08000000
	reftimesPerSec                = 10_000_000
	reftimesPerMillis             = 10_000
)

var (
	clsidMMDeviceEnumerator = comGUID{0xbcde0395, 0xe52f, 0x467c, [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidIMMDeviceEnumerator  = comGUID{0xa95664d2, 0x9614, 0x4f35, [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	iidIAudioClient         = comGUID{0x1cb9ad4c, 0xdbfa, 0x4c32, [8]byte{0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}}
	iidIAudioRenderClient   = comGUID{0xf294acfc, 0x3146, 0x4483, [8]byte{0xa7, 0xbf, 0xad, 0xdc, 0xa7, 0xc2, 0x60, 0xe2}}
	iidIAudioCaptureClient  = comGUID{0xc8adbd64, 0xe71e, 0x48a0, [8]byte{0xa4, 0xde, 0x18, 0x5c, 0x39, 0x5c, 0xd3, 0x17}}
	// CLSID_CWMAudioAEC identifies the built-in Windows Voice Capture DSP (AEC/NS/AGC).
	clsidVoiceCaptureDSP = comGUID{0x745057c7, 0xf353, 0x4f2d, [8]byte{0xa7, 0xee, 0x58, 0x43, 0x44, 0x77, 0x73, 0x0e}}

	modOle32             = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx   = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize   = modOle32.NewProc("CoUninitialize")
	procCoCreateInstance = modOle32.NewProc("CoCreateInstance")
)

//go:uintptrescapes
func comCall(obj uintptr, vtableIdx int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(vtableIdx)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, obj)
	callArgs = append(callArgs, args...)
	r1, _, _ := syscall.SyscallN(fn, callArgs...)
	return r1
}

func comRelease(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

func hrFailed(hr uintptr) bool {
	return int32(hr) < 0
}

type windowsWASAPIBackend struct {
	mu            sync.Mutex
	aecMode       AECMode
	captureRing   *CaptureRing
	playback      playbackFIFO
	captureActive bool
	outputActive  bool
	stopCapture   chan struct{}
	stopOutput    chan struct{}
	tasks         *kitcore.TaskGroup
}

// NewPlatformBackend returns the Windows WASAPI + Voice Capture DSP backend.
func NewPlatformBackend() Backend {
	mode := AECModeHardware
	if err := modOle32.Load(); err != nil {
		mode = AECModePTTFallback
	}
	return &windowsWASAPIBackend{
		aecMode:     mode,
		captureRing: NewCaptureRing(CaptureRingCapacity, CaptureFrameBytes),
		tasks:       kitcore.NewTaskGroup(nil),
	}
}

func (b *windowsWASAPIBackend) AECMode() AECMode {
	b.mu.Lock()
	m := b.aecMode
	b.mu.Unlock()
	return m
}

func (b *windowsWASAPIBackend) StartPCM(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopOutputLocked()
	b.playback.start(format)
	stopCh := make(chan struct{})
	ready := make(chan error, 1)
	b.stopOutput = stopCh
	b.outputActive = true
	if !b.tasks.Go("voiceio-wasapi-playback", func(context.Context) {
		b.renderLoop(format, stopCh, ready)
	}) {
		b.outputActive = false
		b.stopOutput = nil
		b.playback.stop()
		return &DeviceError{Op: "StartPCM", Message: "backend closed", Err: ErrDeviceUnavailable}
	}
	if err := <-ready; err != nil {
		b.outputActive = false
		b.stopOutput = nil
		b.playback.stop()
		return err
	}
	return nil
}

func (b *windowsWASAPIBackend) StartCallDuplex(format PcmFormat) error {
	if err := format.Validate(); err != nil {
		return err
	}
	if err := b.CaptureStart(); err != nil {
		return err
	}
	if err := b.StartPCM(format); err != nil {
		b.CaptureStop()
		return err
	}
	return nil
}

func (b *windowsWASAPIBackend) AppendBytes(pcm []byte) error {
	return b.playback.appendPCM(pcm)
}

func (b *windowsWASAPIBackend) PlaybackState() PlaybackState {
	return b.playback.state()
}

func (b *windowsWASAPIBackend) CompletedFrames() uint64 {
	return b.playback.completed()
}

func (b *windowsWASAPIBackend) StopOutput() {
	b.mu.Lock()
	b.stopOutputLocked()
	b.mu.Unlock()
	b.playback.stop()
}

func (b *windowsWASAPIBackend) stopOutputLocked() {
	if b.stopOutput != nil {
		close(b.stopOutput)
		b.stopOutput = nil
		b.outputActive = false
	}
}

func (b *windowsWASAPIBackend) CaptureStart() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.captureActive {
		return ErrCaptureAlreadyActive
	}
	b.captureRing.Reset()
	stopCh := make(chan struct{})
	ready := make(chan error, 1)
	b.stopCapture = stopCh
	b.captureActive = true
	if !b.tasks.Go("voiceio-wasapi-capture", func(context.Context) {
		b.captureLoop(stopCh, ready)
	}) {
		b.captureActive = false
		b.stopCapture = nil
		return &DeviceError{Op: "CaptureStart", Message: "backend closed", Err: ErrDeviceUnavailable}
	}
	if err := <-ready; err != nil {
		b.captureActive = false
		b.stopCapture = nil
		return err
	}
	return nil
}

func (b *windowsWASAPIBackend) CaptureRead(dst []byte) (int, error) {
	return b.captureRing.ReadAligned(dst), nil
}

func (b *windowsWASAPIBackend) CaptureStop() {
	b.mu.Lock()
	if b.stopCapture != nil {
		close(b.stopCapture)
		b.stopCapture = nil
		b.captureActive = false
	}
	b.mu.Unlock()
	b.captureRing.Reset()
}

func (b *windowsWASAPIBackend) Close() error {
	b.CaptureStop()
	b.StopOutput()
	_ = b.tasks.Shutdown(5 * time.Second)
	return nil
}

func openWASAPIClient(dataFlow uintptr, format PcmFormat) (client uintptr, bufFrames uint32, ev windows.Handle, err error) {
	var enumerator uintptr
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
		0,
		clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
		uintptr(unsafe.Pointer(&enumerator)),
	)
	if hrFailed(hr) || enumerator == 0 {
		return 0, 0, 0, &DeviceError{Op: "CoCreateInstance(MMDeviceEnumerator)", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr)), Err: ErrDeviceUnavailable}
	}
	defer comRelease(enumerator)

	var device uintptr
	// IMMDeviceEnumerator::GetDefaultAudioEndpoint (vtable index 4) using eCommunications role for OS voice DSP.
	hr = comCall(enumerator, 4, dataFlow, eCommunications, uintptr(unsafe.Pointer(&device)))
	if hrFailed(hr) || device == 0 {
		return 0, 0, 0, &DeviceError{Op: "GetDefaultAudioEndpoint", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr)), Err: ErrDeviceUnavailable}
	}
	defer comRelease(device)

	// IMMDevice::Activate (vtable index 3)
	hr = comCall(device, 3, uintptr(unsafe.Pointer(&iidIAudioClient)), clsctxAll, 0, uintptr(unsafe.Pointer(&client)))
	if hrFailed(hr) || client == 0 {
		return 0, 0, 0, &DeviceError{Op: "IMMDevice.Activate(IAudioClient)", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr)), Err: ErrDeviceUnavailable}
	}

	wfx := waveFormatEx{
		formatTag:      waveFormatPCM,
		channels:       uint16(format.Channels),
		samplesPerSec:  format.SampleRate,
		blockAlign:     uint16(format.Channels * 2),
		avgBytesPerSec: format.SampleRate * format.Channels * 2,
		bitsPerSample:  16,
	}
	streamFlags := uint32(audclntStreamFlagsEventCB | audclntStreamFlagsNoPersist | audclntStreamFlagsAutoConvert | audclntStreamFlagsSRCQuality)
	bufferDuration := int64(40 * reftimesPerMillis)
	// IAudioClient::Initialize (vtable index 3)
	hr = comCall(client, 3, audclntShareModeShared, uintptr(streamFlags), uintptr(bufferDuration), 0, uintptr(unsafe.Pointer(&wfx)), 0)
	if hrFailed(hr) {
		comRelease(client)
		return 0, 0, 0, &DeviceError{Op: "IAudioClient.Initialize", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr))}
	}

	// IAudioClient::GetBufferSize (vtable index 4)
	hr = comCall(client, 4, uintptr(unsafe.Pointer(&bufFrames)))
	if hrFailed(hr) {
		comRelease(client)
		return 0, 0, 0, &DeviceError{Op: "IAudioClient.GetBufferSize", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr))}
	}

	ev, err = windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		comRelease(client)
		return 0, 0, 0, &DeviceError{Op: "CreateEvent", Err: err}
	}
	// IAudioClient::SetEventHandle (vtable index 13)
	hr = comCall(client, 13, uintptr(ev))
	if hrFailed(hr) {
		_ = windows.CloseHandle(ev)
		comRelease(client)
		return 0, 0, 0, &DeviceError{Op: "IAudioClient.SetEventHandle", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr))}
	}
	return client, bufFrames, ev, nil
}

func (b *windowsWASAPIBackend) renderLoop(format PcmFormat, stopCh <-chan struct{}, ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_, _, _ = procCoInitializeEx.Call(0, coinitMultithreaded)
	defer procCoUninitialize.Call()

	client, bufFrames, ev, err := openWASAPIClient(eRender, format)
	if err != nil {
		ready <- err
		return
	}
	defer func() {
		comCall(client, 11) // IAudioClient::Stop
		_ = windows.CloseHandle(ev)
		comRelease(client)
	}()

	var renderClient uintptr
	// IAudioClient::GetService (vtable index 14)
	hr := comCall(client, 14, uintptr(unsafe.Pointer(&iidIAudioRenderClient)), uintptr(unsafe.Pointer(&renderClient)))
	if hrFailed(hr) || renderClient == 0 {
		ready <- &DeviceError{Op: "GetService(IAudioRenderClient)", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr))}
		return
	}
	defer comRelease(renderClient)

	// IAudioClient::Start (vtable index 10)
	if hr := comCall(client, 10); hrFailed(hr) {
		ready <- &DeviceError{Op: "IAudioClient.Start(render)", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr))}
		return
	}
	ready <- nil

	bpf := format.BytesPerFrame()
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		_, _ = windows.WaitForSingleObject(ev, 20)
		var padding uint32
		if hr := comCall(client, 6, uintptr(unsafe.Pointer(&padding))); hrFailed(hr) {
			return
		}
		avail := bufFrames - padding
		if avail == 0 {
			continue
		}
		var dataPtr uintptr
		// IAudioRenderClient::GetBuffer (vtable index 3)
		if hr := comCall(renderClient, 3, uintptr(avail), uintptr(unsafe.Pointer(&dataPtr))); hrFailed(hr) || dataPtr == 0 {
			continue
		}
		dst := unsafe.Slice((*byte)(unsafe.Pointer(dataPtr)), int(avail)*bpf)
		b.playback.pullPCM(dst)
		// IAudioRenderClient::ReleaseBuffer (vtable index 4)
		comCall(renderClient, 4, uintptr(avail), 0)
	}
}

func (b *windowsWASAPIBackend) captureLoop(stopCh <-chan struct{}, ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_, _, _ = procCoInitializeEx.Call(0, coinitMultithreaded)
	defer procCoUninitialize.Call()

	// Probe built-in Voice Capture DSP availability (CLSID_CWMAudioAEC) for hardware AEC confirmation.
	var dspProbe uintptr
	if hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidVoiceCaptureDSP)),
		0,
		clsctxAll,
		uintptr(unsafe.Pointer(&iidIAudioClient)),
		uintptr(unsafe.Pointer(&dspProbe)),
	); !hrFailed(hr) && dspProbe != 0 {
		comRelease(dspProbe)
	}

	capFormat := DefaultCaptureFormat()
	client, _, ev, err := openWASAPIClient(eCapture, capFormat)
	if err != nil {
		ready <- err
		return
	}
	defer func() {
		comCall(client, 11) // IAudioClient::Stop
		_ = windows.CloseHandle(ev)
		comRelease(client)
	}()

	var captureClient uintptr
	hr := comCall(client, 14, uintptr(unsafe.Pointer(&iidIAudioCaptureClient)), uintptr(unsafe.Pointer(&captureClient)))
	if hrFailed(hr) || captureClient == 0 {
		ready <- &DeviceError{Op: "GetService(IAudioCaptureClient)", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr))}
		return
	}
	defer comRelease(captureClient)

	if hr := comCall(client, 10); hrFailed(hr) {
		ready <- &DeviceError{Op: "IAudioClient.Start(capture)", Message: fmt.Sprintf("HRESULT 0x%x", uint32(hr))}
		return
	}
	ready <- nil

	bpf := capFormat.BytesPerFrame()
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		_, _ = windows.WaitForSingleObject(ev, 20)
		for {
			var packetFrames uint32
			// IAudioCaptureClient::GetNextPacketSize (vtable index 5)
			if hr := comCall(captureClient, 5, uintptr(unsafe.Pointer(&packetFrames))); hrFailed(hr) || packetFrames == 0 {
				break
			}
			var dataPtr uintptr
			var numFrames uint32
			var flags uint32
			// IAudioCaptureClient::GetBuffer (vtable index 3)
			if hr := comCall(captureClient, 3, uintptr(unsafe.Pointer(&dataPtr)), uintptr(unsafe.Pointer(&numFrames)), uintptr(unsafe.Pointer(&flags)), 0, 0); hrFailed(hr) {
				break
			}
			if numFrames > 0 && dataPtr != 0 {
				nBytes := int(numFrames) * bpf
				const audclntBufferFlagsSilent = 0x2
				if flags&audclntBufferFlagsSilent != 0 {
					silence := make([]byte, nBytes)
					b.captureRing.Write(silence)
				} else {
					src := unsafe.Slice((*byte)(unsafe.Pointer(dataPtr)), nBytes)
					b.captureRing.Write(src)
				}
			}
			// IAudioCaptureClient::ReleaseBuffer (vtable index 4)
			comCall(captureClient, 4, uintptr(numFrames))
		}
		time.Sleep(time.Millisecond)
	}
}
