package platform

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/pkg/audio"
)

func TestExternalEditorDetectionAndCommandBuilding(t *testing.T) {
	editors := DetectEditors()
	if len(editors) == 0 {
		t.Fatalf("expected at least 1 detected editor/file-manager")
	}
	hasFinder := false
	for _, ed := range editors {
		if ed.ID == "finder" {
			hasFinder = true
		}
	}
	if !hasFinder {
		t.Fatalf("expected finder/file-manager entry in %+v", editors)
	}

	args := buildCLIOpenArgs("vscode", "/tmp/a.go", 42)
	if len(args) != 2 || args[0] != "-g" || args[1] != "/tmp/a.go:42" {
		t.Fatalf("unexpected vscode args: %+v", args)
	}
	if zedArgs := buildCLIOpenArgs("zed", "/tmp/a.go", 10); len(zedArgs) != 1 || zedArgs[0] != "/tmp/a.go:10" {
		t.Fatalf("unexpected zed args: %+v", zedArgs)
	}
	if goArgs := buildCLIOpenArgs("goland", "/tmp/a.go", 7); len(goArgs) != 3 || goArgs[0] != "--line" || goArgs[1] != "7" {
		t.Fatalf("unexpected goland args: %+v", goArgs)
	}
	if _, _, err := BuildEditorCommand("vscode", "", 0); err == nil {
		t.Fatalf("expected error on empty target path")
	}
	if err := OpenExternalURL("javascript:alert(1)"); err == nil {
		t.Fatalf("expected unsupported URL scheme error")
	}
}

func TestDesktopLoggerAndOSLog(t *testing.T) {
	logDir := t.TempDir()
	var console bytes.Buffer
	dl, err := NewDesktopLogger(DesktopLogConfig{
		LogDir:      logDir,
		FileName:    "desktop.log",
		Subsystem:   "dev.vibevalley.test",
		Category:    "platform",
		Level:       slog.LevelDebug,
		ConsoleSink: &console,
	})
	if err != nil {
		t.Fatalf("NewDesktopLogger failed: %v", err)
	}
	defer func() { _ = dl.Close() }()

	dl.Log(context.Background(), slog.LevelInfo, "desktop.boot",
		slog.String("channel", "dev"),
		slog.String("api_key", "sk-secret-value-1234"),
	)
	if err := dl.Close(); err != nil {
		t.Fatalf("Close desktop logger: %v", err)
	}

	raw, err := os.ReadFile(dl.LogPath)
	if err != nil {
		t.Fatalf("read desktop.log: %v", err)
	}
	if !strings.Contains(string(raw), "desktop.boot") {
		t.Fatalf("expected log line in file, got %q", string(raw))
	}
	if strings.Contains(string(raw), "sk-secret-value-1234") {
		t.Fatalf("expected secret redaction in desktop.log, got %q", string(raw))
	}
	if runtime.GOOS == "darwin" {
		if !dl.OSLog.Valid() {
			t.Fatalf("expected valid macOS os_log_t handle")
		}
		_ = dl.OSLog.Enabled(OsLogTypeInfo)
	}
}

func TestCurrentProcessMemoryAndPerfTrace(t *testing.T) {
	mem := CurrentProcessMemory()
	if mem.RSSBytes == 0 || mem.PhysFootprintBytes == 0 {
		t.Fatalf("expected non-zero RSS and phys_footprint: %+v", mem)
	}
	if mem.PeakPhysFootprintBytes < mem.PhysFootprintBytes {
		t.Fatalf("expected peak footprint >= current footprint: %+v", mem)
	}

	pt := NewPerfTrace(16, 40*time.Millisecond)
	pt.RecordFrame(8*time.Millisecond, "/board", "")
	pt.RecordFrame(12*time.Millisecond, "/board", "")
	pt.RecordFrame(65*time.Millisecond, "/notes", "note.doc.applyOps")

	snap := pt.Snapshot()
	if snap.TotalFrames != 3 || snap.SampleCount != 3 {
		t.Fatalf("expected 3 frames, got %+v", snap)
	}
	if snap.HitchCount != 1 || len(snap.RecentHitch) != 1 || snap.RecentHitch[0].Route != "/notes" {
		t.Fatalf("expected 1 hitch on /notes, got %+v", snap)
	}
	if snap.MaxFrameMS < 64.0 || snap.P50FrameMS < 11.0 {
		t.Fatalf("unexpected frame percentiles: %+v", snap)
	}
}

func TestUpdaterFSMAndAtomicBundleReplace(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "VibeValley-0.2.0.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("VibeValley.app/Contents/Info.plist")
	_, _ = w.Write([]byte(`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app</string><key>VibeValleyVersion</key><string>0.2.0</string></dict></plist>`))
	_ = zw.Close()
	_ = zf.Close()

	payload, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha512.Sum512(payload)
	sumHex := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release.json":
			_ = json.NewEncoder(w).Encode(updater.ReleaseManifest{
				Version: "0.2.0",
				Notes:   []string{"new release"},
				Builds: []updater.ReleaseBuild{{
					Arch:   updater.CurrentUpdateArch(),
					File:   "VibeValley-0.2.0.zip",
					Size:   int64(len(payload)),
					SHA512: sumHex,
				}},
			})
		case "/VibeValley-0.2.0.zip":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	bundleDir := filepath.Join(dir, "apps", "VibeValley.app")
	_ = os.MkdirAll(filepath.Join(bundleDir, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(bundleDir, "Contents", "Info.plist"), []byte(
		`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app</string><key>VibeValleyVersion</key><string>0.1.0</string></dict></plist>`,
	), 0o644)

	u := updater.NewUpdater(updater.UpdaterConfig{
		Client:         srv.Client(),
		CurrentVersion: "0.1.0",
		BundlePath:     bundleDir,
		FeedURL:        srv.URL + "/release.json",
		StageDir:       filepath.Join(dir, "stage"),
		SkipCodesign:   true,
	})
	var phases []updater.UpdatePhase
	u.OnChange(func(s updater.UpdateSnapshot) { phases = append(phases, s.Phase) })

	snap, err := u.CheckAndStage(context.Background())
	if err != nil || snap.Phase != updater.UpdateReady || snap.StagedPath == "" {
		t.Fatalf("CheckAndStage failed: snap=%+v err=%v", snap, err)
	}
	if len(phases) < 4 {
		t.Fatalf("expected >=4 FSM phase transitions, got %+v", phases)
	}

	// Bundle directory atomic replace + PATH merge helpers.
	oldBundle := filepath.Join(dir, "VibeValley.app")
	newBundle := filepath.Join(dir, "VibeValley-new.app")
	_ = os.MkdirAll(filepath.Join(oldBundle, "Contents"), 0o755)
	_ = os.MkdirAll(filepath.Join(newBundle, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(oldBundle, "Contents", "ver"), []byte("1"), 0o644)
	_ = os.WriteFile(filepath.Join(newBundle, "Contents", "ver"), []byte("2"), 0o644)
	if _, err := updater.AtomicReplace(oldBundle, newBundle); err != nil {
		t.Fatalf("updater.AtomicReplace bundle failed: %v", err)
	}
	v, _ := os.ReadFile(filepath.Join(oldBundle, "Contents", "ver"))
	if string(v) != "2" {
		t.Fatalf("expected new bundle contents '2', got %q", string(v))
	}

	extracted, ok := updater.ExtractLoginPath("noise __VV_PATH__/opt/homebrew/bin:/usr/bin__VV_END__ tail")
	if !ok || extracted != "/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("updater.ExtractLoginPath failed: %q ok=%v", extracted, ok)
	}
	merged := updater.MergePathEntries("/custom/bin:/usr/bin", "/opt/homebrew/bin:/usr/bin")
	if merged != "/custom/bin:/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("updater.MergePathEntries unexpected: %q", merged)
	}
}

func TestAppletInstallerICNSAndBridgeProtocol(t *testing.T) {
	pngBytes := assets.BrandAppIconPNG("dev")
	icns, err := EncodeICNS(pngBytes)
	if err != nil {
		t.Fatalf("EncodeICNS failed: %v", err)
	}
	if string(icns[0:4]) != "icns" || string(icns[8:12]) != "ic08" {
		t.Fatalf("invalid ICNS header: %q / %q", string(icns[0:4]), string(icns[8:12]))
	}
	if gotLen := binary.BigEndian.Uint32(icns[4:8]); int(gotLen) != len(icns) {
		t.Fatalf("ICNS length mismatch: header=%d actual=%d", gotLen, len(icns))
	}

	appsDir := t.TempDir()
	installed, err := InstallApplet(AppletInstallSpec{
		NoteID:   "note_architecture_01",
		AppName:  "Architecture Doc",
		AppsDir:  appsDir,
		IconPNG:  pngBytes,
		ExecPath: "/usr/local/bin/vibevalley",
	})
	if err != nil {
		t.Fatalf("InstallApplet failed: %v", err)
	}
	if err := VerifyAppletBundle(installed.BundlePath); err != nil {
		t.Fatalf("VerifyAppletBundle failed: %v", err)
	}
	if err := UninstallApplet(installed.BundlePath); err != nil {
		t.Fatalf("UninstallApplet failed: %v", err)
	}
	if _, err := os.Stat(installed.BundlePath); !os.IsNotExist(err) {
		t.Fatalf("expected bundle removed after UninstallApplet")
	}

	// Unix socket AppletBridge attach -> resize -> detach roundtrip.
	sockDir, err := os.MkdirTemp("/tmp", "vv-apb-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })

	bridge := NewAppletBridge(sockDir, nil)
	if err := bridge.Start(context.Background()); err != nil {
		t.Fatalf("AppletBridge.Start failed: %v", err)
	}
	defer func() { _ = bridge.Close() }()

	conn, err := net.Dial("unix", bridge.SocketPath())
	if err != nil {
		t.Fatalf("dial applet.sock: %v", err)
	}
	defer func() { _ = conn.Close() }()

	enc := json.NewEncoder(conn)
	rd := bufio.NewReader(conn)
	if err := enc.Encode(AppletMessage{Type: "attach", NoteID: "n1", Width: 800, Height: 600, Scale: 2}); err != nil {
		t.Fatal(err)
	}
	line, err := rd.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var reply AppletMessage
	if err := json.Unmarshal(line, &reply); err != nil || reply.Type != "attached" || reply.ContextID == 0 {
		t.Fatalf("unexpected attach reply: %+v err=%v", reply, err)
	}
	if layers := bridge.RemoteLayers(); len(layers) != 1 || layers[0].Kind != "CALayerHost" {
		t.Fatalf("expected 1 CALayerHost remote layer, got %+v", layers)
	}
	_ = enc.Encode(AppletMessage{Type: "detach", NoteID: "n1"})
	_, _ = rd.ReadBytes('\n')
	if layers := bridge.RemoteLayers(); len(layers) != 0 {
		t.Fatalf("expected 0 remote layers after detach, got %+v", layers)
	}
}

func TestAudioDevicesPreviewAndSystemObserver(t *testing.T) {
	devs := EnumerateAudioDevices(context.Background())
	if len(devs) == 0 {
		t.Fatalf("expected at least 1 audio device")
	}

	wav, err := audio.EncodeWavF32([]float32{0, 0.25, -0.25, 0.5, -0.5, 0}, []float32{0, 0.25, -0.25, 0.5, -0.5, 0}, 16000)
	if err != nil {
		t.Fatalf("EncodeWavF32 failed: %v", err)
	}
	player := NewAudioPreviewPlayer()
	samples, rate, err := player.PlayBytes("clip-1", wav)
	if err != nil || samples != 6 || rate != 16000 {
		t.Fatalf("PlayBytes failed: samples=%d rate=%d err=%v", samples, rate, err)
	}
	if playing, id := player.Playing(); !playing || id != "clip-1" {
		t.Fatalf("expected clip-1 playing, got playing=%v id=%q", playing, id)
	}
	player.Stop()
	if playing, _ := player.Playing(); playing {
		t.Fatalf("expected stopped player")
	}

	// AudioCaptureSession: ring ingestion, live RMS metering, and WAV export.
	capSess := NewAudioCaptureSession("default-input")
	if err := capSess.StartCapture(); err != nil {
		t.Fatalf("StartCapture failed: %v", err)
	}
	pcm := make([]byte, 640)
	for i := range 320 {
		binary.LittleEndian.PutUint16(pcm[i*2:i*2+2], uint16(8000))
	}
	if err := capSess.CapturePCM16(pcm); err != nil {
		t.Fatalf("CapturePCM16 failed: %v", err)
	}
	if active, rms := capSess.Active(); !active || rms <= 0 {
		t.Fatalf("expected active capture with rms > 0, got active=%v rms=%f", active, rms)
	}
	recordedWAV := capSess.StopCapture()
	if len(recordedWAV) < 44+640 || string(recordedWAV[0:4]) != "RIFF" {
		t.Fatalf("expected valid WAV output from StopCapture, got %d bytes", len(recordedWAV))
	}

	// AppletRegistry RemoteLayer tracking.
	reg := NewAppletRegistry()
	reg.AttachRemoteLayer(RemoteLayer{ContextID: 7, NoteID: "n-1", Width: 640, Height: 480, Scale: 2, Kind: "CALayerHost", Attached: true})
	if ls := reg.RemoteLayers(); len(ls) != 1 || ls[0].ContextID != 7 {
		t.Fatalf("expected attached remote layer 7, got %+v", ls)
	}

	obs := NewSystemObserver()
	obs.Start()
	var gotDark bool
	var slept, woke bool
	obs.OnThemeChange(func(d bool) { gotDark = d })
	obs.OnSleep(func() { slept = true })
	obs.OnWake(func() { woke = true })
	obs.EmitThemeChange(true)
	obs.EmitSleep()
	obs.EmitWake()
	if !gotDark || !slept || !woke {
		t.Fatalf("observer callbacks missed: dark=%v slept=%v woke=%v", gotDark, slept, woke)
	}
}

func TestClipboardImageCopyAndPasteResolution(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	pngBytes := pngBuf.Bytes()

	// 1. Write image -> read image -> ClipboardReadPastedImages resolves raw PNG when text is empty.
	if err := ClipboardWriteImage(pngBytes); err != nil {
		t.Fatalf("ClipboardWriteImage: %v", err)
	}
	if got := ClipboardReadImage(); !bytes.Equal(got, pngBytes) {
		t.Fatalf("ClipboardReadImage mismatch: got %d bytes, want %d", len(got), len(pngBytes))
	}
	pasted := ClipboardReadPastedImages("")
	if len(pasted) != 1 || pasted[0].Mime != "image/png" || !bytes.Equal(pasted[0].Data, pngBytes) {
		t.Fatalf("expected 1 pasted PNG image, got %+v", pasted)
	}
	// Normal text paste must not be intercepted by raw clipboard image.
	if imgs := ClipboardReadPastedImages("hello world"); len(imgs) != 0 {
		t.Fatalf("expected plain text paste not to be intercepted, got %+v", imgs)
	}
	// Browser / IM "Copy Image" with companion URL or filename still resolves the raw clipboard image.
	if imgs := ClipboardReadPastedImages("https://cdn.example.com/shot.png"); len(imgs) != 1 || !bytes.Equal(imgs[0].Data, pngBytes) {
		t.Fatalf("expected companion image URL to resolve raw clipboard image, got %+v", imgs)
	}
	if imgs := ClipboardReadPastedImages("screenshot.png"); len(imgs) != 1 || !bytes.Equal(imgs[0].Data, pngBytes) {
		t.Fatalf("expected companion image filename to resolve raw clipboard image, got %+v", imgs)
	}
	// SaveClipboardTempImage writes pure-clipboard bytes to a local staging file.
	savedPath, err := SaveClipboardTempImage("shot.png", pngBytes)
	if err != nil {
		t.Fatalf("SaveClipboardTempImage: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(savedPath) })
	if got, err := os.ReadFile(savedPath); err != nil || !bytes.Equal(got, pngBytes) {
		t.Fatalf("expected saved temp clipboard image to match bytes, err=%v len=%d", err, len(got))
	}

	// 2. Finder-copied image & video file paths resolve via ClipboardReadPastedFiles without reading video bytes.
	tmpImg := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(tmpImg, pngBytes, 0o600); err != nil {
		t.Fatalf("write temp image: %v", err)
	}
	tmpVid := filepath.Join(t.TempDir(), "demo.mp4")
	if err := os.WriteFile(tmpVid, []byte("fake-mp4"), 0o600); err != nil {
		t.Fatalf("write temp video: %v", err)
	}
	SetHeadlessClipboardFiles([]string{tmpVid})
	if files := ClipboardReadPastedFiles("demo.mp4"); len(files) != 1 || files[0] != tmpVid {
		t.Fatalf("expected Finder-copied video path, got %+v", files)
	}
	SetHeadlessClipboardFiles([]string{tmpImg})
	filePasted := ClipboardReadPastedImages("shot.png")
	if len(filePasted) != 1 || filePasted[0].Name != "shot.png" || !bytes.Equal(filePasted[0].Data, pngBytes) {
		t.Fatalf("expected Finder-copied image to resolve, got %+v", filePasted)
	}

	// Clean up headless clipboard state.
	ClipboardWrite("")
}
