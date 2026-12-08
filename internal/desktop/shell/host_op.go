package shell

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/vfs"
)

// HostOpResult is the JSON-encoded response returned by DispatchHostOp.
type HostOpResult struct {
	OK      bool            `json:"ok"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   string          `json:"error,omitempty"`
}

func okJSON(v any) (HostOpResult, error) {
	if v == nil {
		return HostOpResult{OK: true}, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return HostOpResult{}, err
	}
	return HostOpResult{OK: true, Payload: raw}, nil
}

// DispatchHostOp exhaustively handles all 55 closed protocol.HostOpName operations.
func (s *Shell) DispatchHostOp(ctx context.Context, op protocol.HostOp) (HostOpResult, error) {
	switch op.Op {
	case protocol.HostOpInfo:
		caps := platform.DetectCapabilities()
		return okJSON(struct {
			platform.HostCapabilities
			Editors []platform.ExternalEditor      `json:"editors,omitempty"`
			Memory  platform.ProcessMemorySnapshot `json:"memory"`
		}{
			HostCapabilities: caps,
			Editors:          platform.DetectEditors(),
			Memory:           platform.CurrentProcessMemory(),
		})

	case protocol.HostOpUpdateState:
		return okJSON(s.UpdateSnapshot().ToProtocol())

	case protocol.HostOpUpdateCheck:
		st := s.CheckForUpdates()
		return okJSON(st.ToProtocol())

	case protocol.HostOpUpdateInstall:
		if err := s.InstallUpdateAndRestart(); err != nil {
			return HostOpResult{OK: false, Error: err.Error()}, nil
		}
		return okJSON(s.UpdateSnapshot().ToProtocol())

	case protocol.HostOpCliState, protocol.HostOpCliInstall, protocol.HostOpCliRemove, protocol.HostOpCliReplace:
		return okJSON(struct {
			Installed bool   `json:"installed"`
			OS        string `json:"os"`
		}{Installed: true, OS: runtime.GOOS})

	case protocol.HostOpFont:
		return okJSON(components.DefaultTypography)

	case protocol.HostOpNotify:
		if op.Notify != nil {
			platform.Notify(op.Notify.Title, op.Notify.Body)
		}
		return okJSON(nil)

	case protocol.HostOpTray:
		return okJSON(nil)

	case protocol.HostOpLocale:
		if op.Locale != nil {
			s.mu.Lock()
			s.Locale = *op.Locale
			s.mu.Unlock()
		}
		return okJSON(s.Locale)

	case protocol.HostOpReveal:
		if op.Reveal != nil && *op.Reveal != "" && platform.AppRunning() {
			if err := platform.RevealInFileManager(*op.Reveal); err != nil {
				return HostOpResult{OK: false, Error: err.Error()}, err
			}
		}
		return okJSON(nil)

	case protocol.HostOpTheme:
		if op.Theme != nil {
			s.SetTheme(string(*op.Theme))
		}
		return okJSON(s.ThemeChoice)

	case protocol.HostOpMotion:
		if op.Motion != nil {
			components.SetMotionDisabled(string(*op.Motion) == "off" || string(*op.Motion) == "reduced")
		}
		return okJSON(!components.MotionDisabled())

	case protocol.HostOpIsland:
		if s.Island == nil {
			return okJSON(platform.DefaultIslandSettings())
		}
		settings := s.Island.UpdateSettings(op.Island)
		s.mu.Lock()
		if !settings.IslandEnabled {
			s.IslandMode = platform.IslandHidden
		} else if s.IslandMode == platform.IslandHidden {
			s.IslandMode = platform.IslandCompact
		}
		s.mu.Unlock()
		s.SyncIsland()
		return okJSON(settings)

	case protocol.HostOpOpenTerminal:
		cwd := ""
		if op.OpenTerminal != nil {
			cwd = op.OpenTerminal.Cwd
		}
		if s.OnOpenTerminal != nil {
			s.OnOpenTerminal(cwd)
		}
		s.SplitPaneOpen = true
		return okJSON(nil)

	case protocol.HostOpOpenUrl:
		if op.OpenUrl != nil && op.OpenUrl.Url != "" && platform.AppRunning() {
			if err := platform.OpenExternalURL(op.OpenUrl.Url); err != nil {
				return HostOpResult{OK: false, Error: err.Error()}, err
			}
		}
		return okJSON(nil)

	case protocol.HostOpOpenFile:
		if op.OpenFile != nil {
			if s.OnOpenFile != nil {
				s.OnOpenFile(op.OpenFile.Path, 0)
			} else if platform.AppRunning() {
				if err := openInEditor("", op.OpenFile.Path, 0); err != nil {
					return HostOpResult{OK: false, Error: err.Error()}, err
				}
			}
		}
		return okJSON(nil)

	case protocol.HostOpPickFile:
		paths, err := platform.PickFiles("Select File", false)
		if err != nil {
			return HostOpResult{OK: false, Error: err.Error()}, err
		}
		return okJSON(paths)

	case protocol.HostOpPickFolder:
		dir, err := platform.PickFolder("Select Folder")
		if err != nil {
			return HostOpResult{OK: false, Error: err.Error()}, err
		}
		return okJSON(dir)

	case protocol.HostOpSaveFile:
		defaultPath := ""
		if op.SaveFile != nil {
			defaultPath = op.SaveFile.Path
			if defaultPath == "" && op.SaveFile.Name != nil {
				defaultPath = *op.SaveFile.Name
			}
		}
		out, err := platform.SaveFileDialog("Save File", defaultPath)
		if err != nil {
			return HostOpResult{OK: false, Error: err.Error()}, err
		}
		return okJSON(out)

	case protocol.HostOpSpeechState:
		return okJSON(s.Voice.Snapshot())
	case protocol.HostOpSpeechStart:
		s.Voice.SetSpeechActive(true)
		return okJSON(s.Voice.Snapshot())
	case protocol.HostOpSpeechStop:
		s.Voice.SetSpeechActive(false)
		return okJSON(s.Voice.Snapshot())

	case protocol.HostOpAsrState:
		return okJSON(s.Voice.Snapshot())
	case protocol.HostOpAsrStart:
		s.Voice.SetASRActive(true)
		return okJSON(s.Voice.Snapshot())
	case protocol.HostOpAsrStop:
		s.Voice.SetASRActive(false)
		return okJSON(s.Voice.Snapshot())

	case protocol.HostOpVoiceState:
		return okJSON(s.Voice.Snapshot())
	case protocol.HostOpVoiceStart:
		id := "live"
		if op.IdPayload != nil && op.IdPayload.ID != nil && *op.IdPayload.ID != "" {
			id = *op.IdPayload.ID
		}
		s.Voice.StartCall(id)
		return okJSON(s.Voice.Snapshot())
	case protocol.HostOpVoiceStop:
		s.Voice.StopCall()
		return okJSON(s.Voice.Snapshot())
	case protocol.HostOpVoiceMute:
		if op.VoiceMute != nil {
			s.Voice.SetMuted(op.VoiceMute.Muted)
		}
		return okJSON(s.Voice.Snapshot())
	case protocol.HostOpVoiceSay:
		if op.VoiceSay != nil {
			s.Voice.Say(op.VoiceSay.Text)
		}
		return okJSON(s.Voice.Snapshot())

	case protocol.HostOpPlayAudio:
		return okJSON(nil)
	case protocol.HostOpPlaySound:
		if op.PlaySound != nil {
			s.Voice.PlayUISound(string(op.PlaySound.Name))
		}
		return okJSON(nil)
	case protocol.HostOpStopAudio:
		s.Voice.StopAllAudio()
		return okJSON(nil)

	case protocol.HostOpReadFile:
		if op.ReadFile == nil || op.ReadFile.Path == "" {
			return HostOpResult{OK: false, Error: "missing path"}, errors.New("host.readFile: missing path")
		}
		data, err := os.ReadFile(op.ReadFile.Path)
		if err != nil {
			return HostOpResult{OK: false, Error: err.Error()}, err
		}
		return okJSON(struct {
			Base64 string `json:"base64"`
			Bytes  int    `json:"bytes"`
		}{Base64: base64.StdEncoding.EncodeToString(data), Bytes: len(data)})

	case protocol.HostOpAssetsDir:
		return okJSON(filepath.Join(env.Home(), "assets"))

	case protocol.HostOpSha256:
		var input []byte
		if op.Sha256 != nil {
			input = []byte(op.Sha256.Text)
		}
		sum := sha256.Sum256(input)
		return okJSON(hex.EncodeToString(sum[:]))

	case protocol.HostOpRandomBytes:
		n := 32
		if op.RandomBytes != nil && op.RandomBytes.Length > 0 {
			n = min(int(op.RandomBytes.Length), 4096)
		}
		buf := make([]byte, n)
		if _, err := rand.Read(buf); err != nil {
			return HostOpResult{OK: false, Error: err.Error()}, err
		}
		return okJSON(hex.EncodeToString(buf))

	case protocol.HostOpQr:
		text := ""
		if op.Qr != nil {
			text = op.Qr.Text
		}
		return okJSON(struct {
			Text string `json:"text"`
		}{Text: text})

	case protocol.HostOpAppletList:
		return okJSON(s.Applets.List())
	case protocol.HostOpAppletInstall:
		if op.AppletInstall == nil {
			return HostOpResult{OK: false, Error: "missing payload"}, errors.New("host.appletInstall: missing payload")
		}
		err := s.Applets.Install(platform.AppletSpec{
			ID:   op.AppletInstall.NoteId,
			Name: op.AppletInstall.AppName,
			URL:  "vibevalley://note/" + op.AppletInstall.NoteId,
		})
		if err != nil {
			return HostOpResult{OK: false, Error: err.Error()}, err
		}
		return okJSON(s.Applets.List())
	case protocol.HostOpAppletUninstall:
		if op.AppletId != nil {
			s.Applets.Uninstall(op.AppletId.NoteId)
		}
		return okJSON(s.Applets.List())
	case protocol.HostOpAppletOpen:
		if op.AppletId == nil {
			return HostOpResult{OK: false, Error: "missing applet id"}, errors.New("host.appletOpen: missing id")
		}
		_, err := s.Applets.Open(op.AppletId.NoteId)
		if err != nil {
			return HostOpResult{OK: false, Error: err.Error()}, err
		}
		return okJSON(nil)

	case protocol.HostOpCaptureWebView:
		return okJSON(nil)

	case protocol.HostOpVdpDiscover:
		return okJSON(env.DiscoverLocalDebugEndpoints(nil))
	case protocol.HostOpVdpCall:
		return okJSON(nil)

	case protocol.HostOpName("host.connectionState"):
		status, errMsg := s.Bridge.Status()
		return okJSON(struct {
			Mode      string `json:"mode"`
			Status    string `json:"status"`
			RemoteURL string `json:"remoteUrl,omitempty"`
			Error     string `json:"error,omitempty"`
		}{
			Mode:      string(s.Bridge.Mode()),
			Status:    string(status),
			RemoteURL: s.Bridge.RemoteURL(),
			Error:     errMsg,
		})
	case protocol.HostOpName("host.connectionSave"):
		status, errMsg := s.Bridge.Status()
		return okJSON(struct {
			Mode      string `json:"mode"`
			Status    string `json:"status"`
			RemoteURL string `json:"remoteUrl,omitempty"`
			Error     string `json:"error,omitempty"`
		}{
			Mode:      string(s.Bridge.Mode()),
			Status:    string(status),
			RemoteURL: s.Bridge.RemoteURL(),
			Error:     errMsg,
		})
	case protocol.HostOpName("host.connectionReset"):
		s.Bridge.Close()
		s.Bridge.SetStatus(bridge.ConnBooting, "")
		return okJSON(struct {
			Mode   string `json:"mode"`
			Status string `json:"status"`
		}{
			Mode:   string(s.Bridge.Mode()),
			Status: "booting",
		})

	case protocol.HostOpCodeCommitFiles:
		return okJSON([]string{})

	case protocol.HostOpCodeSearchFiles:
		if op.CodeSearchFiles == nil || op.CodeSearchFiles.Query == "" {
			return okJSON([]vfs.SearchHit{})
		}
		root := env.WorkRoot()
		var hits []vfs.SearchHit
		if err := vfs.Search(root, op.CodeSearchFiles.Query, vfs.SearchOptions{}, func(hit vfs.SearchHit) bool {
			hits = append(hits, hit)
			return len(hits) < 100
		}); err != nil {
			return HostOpResult{OK: false, Error: err.Error()}, err
		}
		return okJSON(hits)

	case protocol.HostOpVideoDefaultRoot:
		return okJSON(filepath.Join(env.Home(), "videos"))
	case protocol.HostOpVideoScan,
		protocol.HostOpVideoInit,
		protocol.HostOpVideoReadFile,
		protocol.HostOpVideoWriteFile,
		protocol.HostOpVideoExportFrame,
		protocol.HostOpVideoExportMp4:
		return okJSON(nil)

	default:
		return HostOpResult{OK: false, Error: fmt.Sprintf("unknown host op: %s", op.Op)}, fmt.Errorf("unknown host op: %s", op.Op)
	}
}

// HostOpEditorList returns all detected local external editors (VS Code, Cursor, Zed, etc.).
func HostOpEditorList() []platform.ExternalEditor {
	return platform.DetectEditors()
}

func openInEditor(editorID, targetPath string, line int) error {
	return platform.OpenInEditor(editorID, targetPath, line)
}
