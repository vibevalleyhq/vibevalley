package platform

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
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
	"vibevalley.dev/vibevalley/kit/audio"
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
	payload := []byte("vibevalley-v0.2.0-signed-artifact-bytes")
	sum := sha512.Sum512(payload)
	sumHex := hex.EncodeToString(sum[:])

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(sumHex)))

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release.json":
			_ = json.NewEncoder(w).Encode(ReleaseManifest{
				Version:   "0.2.0",
				Channel:   "dev",
				URL:       srv.URL + "/pkg.bin",
				SHA512:    sumHex,
				Signature: sig,
				SizeBytes: int64(len(payload)),
			})
		case "/pkg.bin":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	u := &Updater{
		Client:         srv.Client(),
		PublicKey:      pub,
		CurrentVersion: "0.1.0",
		StageDir:       filepath.Join(dir, "stage"),
	}
	var phases []UpdatePhase
	u.OnChange(func(s UpdateSnapshot) { phases = append(phases, s.Phase) })

	snap, err := u.CheckForUpdate(context.Background(), srv.URL+"/release.json")
	if err != nil || snap.Phase != UpdateAvailable {
		t.Fatalf("CheckForUpdate failed: snap=%+v err=%v", snap, err)
	}
	snap, err = u.DownloadUpdate(context.Background(), nil)
	if err != nil || snap.Phase != UpdateReady || snap.StagedPath == "" {
		t.Fatalf("DownloadUpdate failed: snap=%+v err=%v", snap, err)
	}

	target := filepath.Join(dir, "vibevalley")
	if err := os.WriteFile(target, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	backup, err := u.ApplyUpdate(target)
	if err != nil {
		t.Fatalf("ApplyUpdate failed: %v", err)
	}
	gotNew, _ := os.ReadFile(target)
	gotOld, _ := os.ReadFile(backup)
	if !bytes.Equal(gotNew, payload) || string(gotOld) != "old-binary" {
		t.Fatalf("atomic replace mismatch: new=%q old=%q", string(gotNew), string(gotOld))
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
	if _, err := AtomicReplace(oldBundle, newBundle); err != nil {
		t.Fatalf("AtomicReplace bundle failed: %v", err)
	}
	v, _ := os.ReadFile(filepath.Join(oldBundle, "Contents", "ver"))
	if string(v) != "2" {
		t.Fatalf("expected new bundle contents '2', got %q", string(v))
	}

	extracted, ok := ExtractLoginPath("noise __VV_PATH__/opt/homebrew/bin:/usr/bin__VV_END__ tail")
	if !ok || extracted != "/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("ExtractLoginPath failed: %q ok=%v", extracted, ok)
	}
	merged := MergePathEntries("/custom/bin:/usr/bin", "/opt/homebrew/bin:/usr/bin")
	if merged != "/custom/bin:/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("MergePathEntries unexpected: %q", merged)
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
