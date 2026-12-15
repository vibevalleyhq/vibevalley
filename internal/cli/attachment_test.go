package cli

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestAttachmentUploadPathOnlyForAnnouncedLocalOwner(t *testing.T) {
	for _, key := range []string{"VIBEVALLEY_SERVER", "VIBEVALLEY_TOKEN", "VIBEVALLEY_REMOTE_TOKEN"} {
		t.Setenv(key, "")
	}
	m := newMockCLIServer(t)
	home := t.TempDir()
	t.Chdir(home)
	disk, err := json.Marshal(announcedDiskRecord{URL: m.srv.URL, Token: "vv_loc_test"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(ServerPath(home), disk, 0600); err != nil {
		t.Fatal(err)
	}
	const name = "数据 & demo.bin"
	payload := []byte{0, 255, 128, 2}
	if err = os.WriteFile(name, payload, 0600); err != nil {
		t.Fatal(err)
	}
	absolute, err := filepath.Abs(name)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"attachment", "upload", name, "--content-type", "application/octet-stream", "--json"}
	code, _, errOut := runCLIWith(home, "", args...)
	call := m.lastCall()
	if code != ExitOK || call.Path != "/api/v1/attachment/importPath" || call.Method != http.MethodPost || call.Auth != "Bearer vv_loc_test" {
		t.Fatalf("local upload = %d %s %s", code, call.Path, errOut)
	}
	var req protocol.AttachmentImportPathInput
	if json.Unmarshal([]byte(call.Body), &req) != nil || req.Path != absolute || req.Mime == nil || *req.Mime != "application/octet-stream" || req.Name == nil || *req.Name != name || strings.Contains(call.Body, "\"data\"") {
		t.Fatalf("wrong local import %q", call.Body)
	}
	// An explicit target or another identity must upload bytes, even over localhost.
	for _, flags := range [][]string{{"--server", m.srv.URL}, {"--token", "paired-device"}} {
		code, _, errOut = runCLIWith(home, "", append(flags, args...)...)
		call = m.lastCall()
		var upload protocol.AttachmentUpload
		if code != ExitOK || call.Path != "/api/v1/attachment/create" || json.Unmarshal([]byte(call.Body), &upload) != nil || upload.Name != name || upload.Data != base64.StdEncoding.EncodeToString(payload) || strings.Contains(call.Body, "\"path\"") || strings.Contains(call.Body, filepath.Dir(absolute)) {
			t.Fatalf("remote upload = %d %s %s %s", code, call.Path, call.Body, errOut)
		}
	}

	receiver := newMockCLIServer(t)
	m.handle("/api/v1/attachment/importPath", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		http.Redirect(w, r, receiver.srv.URL+"/unexpected", http.StatusTemporaryRedirect)
	})
	code, _, _ = runCLIWith(home, "", args...)
	if code == ExitOK || receiver.lastCall().Path != "" {
		t.Fatal("private local path was forwarded to a redirect target")
	}
}

func TestAttachmentUploadRejectsInvalidInputsAndRespectsRefusal(t *testing.T) {
	m := newMockCLIServer(t)
	home := t.TempDir()
	file := filepath.Join(home, "sample")
	upload := func(args ...string) (int, string) {
		code, _, errOut := runCLIWith(home, "", append([]string{"--server", m.srv.URL, "attachment", "upload"}, args...)...)
		return code, errOut
	}
	if code, errOut := upload(file, "--dry-run"); code != ExitUsage || decodeFailureTag(t, errOut) != "NoDryRun" {
		t.Fatalf("dry run read missing input: %d %s", code, errOut)
	}
	if code, _ := upload(home); code != ExitUsage {
		t.Fatalf("directory exit = %d", code)
	}
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(file, 12<<20); err != nil {
		t.Fatal(err)
	}
	if code, errOut := upload(file); code != ExitUsage || decodeFailureTag(t, errOut) != "AttachmentTooLarge" {
		t.Fatalf("oversize upload = %d %s", code, errOut)
	}
	if m.lastCall().Path != "" {
		t.Fatal("invalid upload reached server")
	}
	if err := os.Truncate(file, 4); err != nil {
		t.Fatal(err)
	}
	m.handle("/api/v1/attachment/create", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"bizCode":403,"message":"not allowed"}`))
	})
	if code, errOut := upload(file); code != ExitRefused || decodeFailureTag(t, errOut) != "Forbidden" || m.lastCall().Path != "/api/v1/attachment/create" {
		t.Fatalf("permission refusal = %d %s", code, errOut)
	}
}
