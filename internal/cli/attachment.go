package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func uploadAttachment(ctx context.Context, client *Client, path, contentType string) *Failure {
	const command = "attachment upload"
	if client.DryRun {
		return NoDryRun(command)
	}
	info, err := os.Stat(path)
	if err != nil {
		return NewFailure(ExitOther, "File", err.Error())
	}
	if !info.Mode().IsRegular() {
		return UsageFailure("InvalidInput", "attachment must be a regular file")
	}

	// Neither the private path nor the file bytes may be forwarded by a 307/308.
	target := *client
	transport := *client.http
	transport.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	target.http = &transport
	name := filepath.Base(path)
	contentType = strings.TrimSpace(contentType)

	// A loopback URL alone might point to a port-forwarded remote server.
	// Only trust the local owner's URL and token from the same announcement.
	if client.ServerSource == ServerSourceServerJson && client.TokenSource == TokenSourceServerJson && IsLoopbackURL(client.Server) {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return NewFailure(ExitOther, "File", err.Error())
		}
		// Abs cleans ".." across symlinks and importPath trims whitespace.
		// If that would select another file, send the original bytes instead.
		if resolved, err := os.Stat(absolute); err == nil && os.SameFile(info, resolved) && utf8.ValidString(absolute) && absolute == strings.TrimSpace(absolute) {
			req := protocol.AttachmentImportPathInput{Path: absolute, Name: &name}
			if contentType != "" {
				req.Mime = &contentType
			}
			return mutateAndPrint(ctx, &target, command, protocol.EndpointAttachmentImportPath.Op(), "", req)
		}
	}

	// The gateway limits the entire JSON body to 16 MiB, including the
	// escaped name, MIME type and base64 padding. Bound reads even if the file grows.
	const maxJSONBodyBytes = 16 << 20
	req := protocol.AttachmentUpload{Name: name, Type: contentType}
	meta, err := json.Marshal(req)
	if err != nil {
		return NewFailure(ExitOther, "Encode", err.Error())
	}
	maxBytes := int64((maxJSONBodyBytes - len(meta)) / 4 * 3)
	tooLarge := func() *Failure {
		return UsageFailure("AttachmentTooLarge", fmt.Sprintf("attachment exceeds the %d-byte limit for this JSON upload", maxBytes))
	}
	if info.Size() > maxBytes {
		return tooLarge()
	}
	file, err := os.Open(path)
	if err != nil {
		return NewFailure(ExitOther, "File", err.Error())
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return NewFailure(ExitOther, "File", err.Error())
	}
	if int64(len(data)) > maxBytes {
		return tooLarge()
	}
	req.Data = base64.StdEncoding.EncodeToString(data)
	return mutateAndPrint(ctx, &target, command, protocol.EndpointAttachmentCreate.Op(), "", req)
}
