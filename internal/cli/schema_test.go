package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestSchemaCommandAllFormats(t *testing.T) {
	for _, format := range []string{"openapi", "jsonschema", "mcp"} {
		var stdout, stderr bytes.Buffer
		code := Run(context.Background(), []string{"schema", "--format", format}, RunOptions{Out: &stdout, Err: &stderr})
		if code != ExitOK {
			t.Fatalf("schema --format %s exited %d (stderr=%s)", format, code, stderr.String())
		}
		if !json.Valid(stdout.Bytes()) {
			t.Fatalf("schema --format %s produced invalid JSON", format)
		}
		if format == "openapi" {
			var doc protocol.OpenAPIDocument
			if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
				t.Fatalf("unmarshal openapi: %v", err)
			}
			if doc.OpenAPI != "3.1.0" || len(doc.Paths) < len(protocol.Endpoints) {
				t.Fatalf("unexpected OpenAPI doc: version=%q paths=%d", doc.OpenAPI, len(doc.Paths))
			}
		}
	}

	// Invalid format returns ExitUsage.
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"schema", "--format", "bogus"}, RunOptions{Out: &stdout, Err: &stderr})
	if code != ExitUsage {
		t.Fatalf("expected ExitUsage (%d) for bogus format, got %d", ExitUsage, code)
	}
}
