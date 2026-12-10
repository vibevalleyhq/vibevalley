//go:build darwin

package vfs

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	cfStringEncodingUTF8 = 0x08000100

	fsEventStreamEventIDSinceNow = uint64(0xFFFFFFFFFFFFFFFF)

	fsEventStreamCreateFlagNoDefer    = uint32(0x00000002)
	fsEventStreamCreateFlagFileEvents = uint32(0x00000010)

	fsEventFlagMustScanSubDirs = uint32(0x00000001)
	fsEventFlagUserDropped     = uint32(0x00000002)
	fsEventFlagKernelDropped   = uint32(0x00000004)
	fsEventFlagRootChanged     = uint32(0x00000020)
	fsEventFlagItemCreated     = uint32(0x00000100)
	fsEventFlagItemRenamed     = uint32(0x00000800)
)

type fsEventStreamContext struct {
	version         uintptr
	info            uintptr
	retain          uintptr
	release         uintptr
	copyDescription uintptr
}

var (
	darwinFSOnce sync.Once
	darwinFSErr  error

	fnCFStringCreateWithCString func(alloc uintptr, cStr string, encoding uint32) uintptr
	fnCFArrayCreate             func(alloc uintptr, values unsafe.Pointer, numValues int, callbacks uintptr) uintptr
	fnCFRelease                 func(ref uintptr)
	symCFTypeArrayCallBacks     uintptr

	fnDispatchQueueCreate func(label string, attr uintptr) uintptr
	fnDispatchRelease     func(obj uintptr)

	fnFSEventStreamCreate           func(allocator uintptr, callback uintptr, context unsafe.Pointer, pathsToWatch uintptr, sinceWhen uint64, latency float64, flags uint32) uintptr
	fnFSEventStreamSetDispatchQueue func(stream uintptr, queue uintptr)
	fnFSEventStreamStart            func(stream uintptr) bool
	fnFSEventStreamStop             func(stream uintptr)
	fnFSEventStreamInvalidate       func(stream uintptr)
	fnFSEventStreamRelease          func(stream uintptr)

	// Single purego callback registered ONCE per process to prevent callback slot exhaustion.
	fsEventsCallbackPtr uintptr

	darwinStreamsMu sync.RWMutex
	darwinNextID    atomic.Uintptr
	darwinStreams   = make(map[uintptr]*darwinWatchBackend)
)

func initDarwinFSEvents() error {
	darwinFSOnce.Do(func() {
		cfLib, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			darwinFSErr = err
			return
		}
		csLib, err := purego.Dlopen("/System/Library/Frameworks/CoreServices.framework/CoreServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			darwinFSErr = err
			return
		}
		sysLib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			darwinFSErr = err
			return
		}

		sym, err := purego.Dlsym(cfLib, "kCFTypeArrayCallBacks")
		if err != nil {
			darwinFSErr = err
			return
		}
		symCFTypeArrayCallBacks = sym

		purego.RegisterLibFunc(&fnCFStringCreateWithCString, cfLib, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&fnCFArrayCreate, cfLib, "CFArrayCreate")
		purego.RegisterLibFunc(&fnCFRelease, cfLib, "CFRelease")

		purego.RegisterLibFunc(&fnDispatchQueueCreate, sysLib, "dispatch_queue_create")
		purego.RegisterLibFunc(&fnDispatchRelease, sysLib, "dispatch_release")

		purego.RegisterLibFunc(&fnFSEventStreamCreate, csLib, "FSEventStreamCreate")
		purego.RegisterLibFunc(&fnFSEventStreamSetDispatchQueue, csLib, "FSEventStreamSetDispatchQueue")
		purego.RegisterLibFunc(&fnFSEventStreamStart, csLib, "FSEventStreamStart")
		purego.RegisterLibFunc(&fnFSEventStreamStop, csLib, "FSEventStreamStop")
		purego.RegisterLibFunc(&fnFSEventStreamInvalidate, csLib, "FSEventStreamInvalidate")
		purego.RegisterLibFunc(&fnFSEventStreamRelease, csLib, "FSEventStreamRelease")

		fsEventsCallbackPtr = purego.NewCallback(darwinFSEventsCallback)
	})
	return darwinFSErr
}

func darwinFSEventsCallback(_ uintptr, info uintptr, numEvents uintptr, eventPaths *unsafe.Pointer, eventFlags *uint32, _ uintptr) {
	darwinStreamsMu.RLock()
	stream := darwinStreams[info]
	darwinStreamsMu.RUnlock()
	if stream == nil || stream.stopped.Load() {
		return
	}

	n := int(numEvents)
	if n <= 0 || eventPaths == nil || eventFlags == nil {
		return
	}
	paths := unsafe.Slice(eventPaths, n)
	flags := unsafe.Slice(eventFlags, n)

	for i := range n {
		if stream.stopped.Load() {
			return
		}
		fl := flags[i]
		p := cStringFromPtr(paths[i])
		rescan := fl&(fsEventFlagMustScanSubDirs|fsEventFlagUserDropped|fsEventFlagKernelDropped|fsEventFlagRootChanged) != 0
		appeared := fl&(fsEventFlagItemCreated|fsEventFlagItemRenamed) != 0
		ev := rawWatchEvent{
			path:     p,
			appeared: appeared,
			rescan:   rescan,
		}
		select {
		case stream.rawCh <- ev:
		default:
			// Backpressure overflow: coalesce into a rescan notification.
			select {
			case stream.rawCh <- rawWatchEvent{rescan: true}:
			default:
			}
		}
	}
}

func cStringFromPtr(ptr unsafe.Pointer) string {
	if ptr == nil {
		return ""
	}
	const maxLen = 65536
	buf := unsafe.Slice((*byte)(ptr), maxLen)
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

type darwinWatchBackend struct {
	id        uintptr
	stream    uintptr
	queue     uintptr
	rawCh     chan rawWatchEvent
	stopped   atomic.Bool
	closeOnce sync.Once
}

func startPlatformWatch(canonicalRoot, linkedGit string, rawCh chan rawWatchEvent) (watchBackend, error) {
	if err := initDarwinFSEvents(); err != nil {
		return nil, watchErr(err)
	}

	paths := []string{canonicalRoot}
	if linkedGit != "" && linkedGit != canonicalRoot {
		paths = append(paths, linkedGit)
	}

	cfStrings := make([]uintptr, 0, len(paths))
	for _, p := range paths {
		s := fnCFStringCreateWithCString(0, p, cfStringEncodingUTF8)
		if s == 0 {
			for _, prev := range cfStrings {
				fnCFRelease(prev)
			}
			return nil, watchErr(errors.New("CFStringCreateWithCString returned NULL"))
		}
		cfStrings = append(cfStrings, s)
	}
	defer func() {
		for _, s := range cfStrings {
			fnCFRelease(s)
		}
	}()

	cfArray := fnCFArrayCreate(0, unsafe.Pointer(&cfStrings[0]), len(cfStrings), symCFTypeArrayCallBacks)
	runtime.KeepAlive(cfStrings)
	if cfArray == 0 {
		return nil, watchErr(errors.New("CFArrayCreate returned NULL"))
	}
	defer fnCFRelease(cfArray)

	queue := fnDispatchQueueCreate("vibevalley.vfs.fsevents", 0)
	if queue == 0 {
		return nil, watchErr(errors.New("dispatch_queue_create returned NULL"))
	}

	id := darwinNextID.Add(1)
	backend := &darwinWatchBackend{
		id:    id,
		queue: queue,
		rawCh: rawCh,
	}

	darwinStreamsMu.Lock()
	darwinStreams[id] = backend
	darwinStreamsMu.Unlock()

	ctx := fsEventStreamContext{
		version: 0,
		info:    id,
	}
	flags := fsEventStreamCreateFlagFileEvents | fsEventStreamCreateFlagNoDefer
	stream := fnFSEventStreamCreate(
		0,
		fsEventsCallbackPtr,
		unsafe.Pointer(&ctx),
		cfArray,
		fsEventStreamEventIDSinceNow,
		0.05,
		flags,
	)
	runtime.KeepAlive(&ctx)

	if stream == 0 {
		darwinStreamsMu.Lock()
		delete(darwinStreams, id)
		darwinStreamsMu.Unlock()
		fnDispatchRelease(queue)
		return nil, watchErr(errors.New("FSEventStreamCreate returned NULL"))
	}

	backend.stream = stream
	fnFSEventStreamSetDispatchQueue(stream, queue)
	if !fnFSEventStreamStart(stream) {
		fnFSEventStreamInvalidate(stream)
		fnFSEventStreamRelease(stream)
		darwinStreamsMu.Lock()
		delete(darwinStreams, id)
		darwinStreamsMu.Unlock()
		fnDispatchRelease(queue)
		return nil, watchErr(errors.New("FSEventStreamStart failed"))
	}

	return backend, nil
}

func (b *darwinWatchBackend) close() error {
	b.closeOnce.Do(func() {
		b.stopped.Store(true)
		if b.stream != 0 {
			fnFSEventStreamStop(b.stream)
			fnFSEventStreamInvalidate(b.stream)
			fnFSEventStreamRelease(b.stream)
			b.stream = 0
		}
		darwinStreamsMu.Lock()
		delete(darwinStreams, b.id)
		darwinStreamsMu.Unlock()
		if b.queue != 0 {
			fnDispatchRelease(b.queue)
			b.queue = 0
		}
		close(b.rawCh)
	})
	return nil
}
