package protocol

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportSchemaJSONAllFormats(t *testing.T) {
	// 1. OpenAPI 3.1
	openRaw, err := ExportSchemaJSON("openapi")
	if err != nil {
		t.Fatalf("ExportSchemaJSON(openapi): %v", err)
	}
	var doc OpenAPIDocument
	if err := json.Unmarshal(openRaw, &doc); err != nil {
		t.Fatalf("unmarshal OpenAPI JSON: %v", err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %q", doc.OpenAPI)
	}
	httpEndpointCount := 0
	for _, ep := range Endpoints {
		p := endpointHTTPPath(ep.Op)
		item, ok := doc.Paths[p]
		if ep.LocalOnly {
			if ok {
				t.Fatalf("OpenAPI must exclude LocalOnly endpoint %s at path %s", ep.Op, p)
			}
			continue
		}
		httpEndpointCount++
		if !ok || item.Post == nil || item.Post.OperationID != ep.Op {
			t.Fatalf("OpenAPI missing endpoint %s at path %s", ep.Op, p)
		}
	}
	for _, sub := range Subscriptions {
		p := "/api/v1/subscribe/" + sub.Name
		item, ok := doc.Paths[p]
		if !ok || item.Get == nil {
			t.Fatalf("OpenAPI missing subscription %s at path %s", sub.Name, p)
		}
	}

	// 2. JSON Schema 2020-12
	jsRaw, err := ExportSchemaJSON("jsonschema")
	if err != nil {
		t.Fatalf("ExportSchemaJSON(jsonschema): %v", err)
	}
	var cat JSONSchemaCatalog
	if err := json.Unmarshal(jsRaw, &cat); err != nil {
		t.Fatalf("unmarshal JSONSchema catalog: %v", err)
	}
	if cat.EndpointCount != httpEndpointCount || len(cat.Endpoints) != httpEndpointCount {
		t.Fatalf("expected %d HTTP endpoints, got count=%d len=%d", httpEndpointCount, cat.EndpointCount, len(cat.Endpoints))
	}
	if len(cat.Subscriptions) != len(Subscriptions) {
		t.Fatalf("expected %d subscriptions, got %d", len(Subscriptions), len(cat.Subscriptions))
	}

	// 3. MCP Tool Catalog
	mcpRaw, err := ExportSchemaJSON("mcp")
	if err != nil {
		t.Fatalf("ExportSchemaJSON(mcp): %v", err)
	}
	var mcpCat MCPToolCatalog
	if err := json.Unmarshal(mcpRaw, &mcpCat); err != nil {
		t.Fatalf("unmarshal MCP tool catalog: %v", err)
	}
	if mcpCat.Count != httpEndpointCount || len(mcpCat.Tools) != httpEndpointCount {
		t.Fatalf("expected %d MCP tools, got %d", httpEndpointCount, mcpCat.Count)
	}

	// 4. Invalid format rejected
	if _, err := ExportSchemaJSON("invalid-fmt"); err == nil {
		t.Fatal("expected error for unsupported schema format")
	}
}

func TestCapabilitiesMarkdownSyncedAndNoRawKeys(t *testing.T) {
	zhPath := filepath.Join("..", "..", "locales", "zh-Hans.json")
	zhBytes, err := os.ReadFile(zhPath)
	if err != nil {
		t.Fatalf("read %s: %v", zhPath, err)
	}
	var zhLocale map[string]string
	if err := json.Unmarshal(zhBytes, &zhLocale); err != nil {
		t.Fatalf("parse %s: %v", zhPath, err)
	}

	want := RenderCapabilitiesMarkdown(zhLocale)
	if strings.Contains(want, "cap.op.") {
		t.Fatalf("generated capabilities.md still contains raw cap.op.* key")
	}
	for _, ep := range Endpoints {
		if ep.LocalOnly {
			continue
		}
		if !strings.Contains(want, "`"+ep.Op+"`") {
			t.Fatalf("generated capabilities.md missing endpoint %q", ep.Op)
		}
	}
	for _, sub := range Subscriptions {
		if !strings.Contains(want, "`"+sub.Name+"`") {
			t.Fatalf("generated capabilities.md missing subscription %q", sub.Name)
		}
	}

	capPath := filepath.Join("..", "..", "docs", "reference", "capabilities.md")
	if os.Getenv("UPDATE_CAPABILITIES_MD") == "1" {
		if err := os.WriteFile(capPath, []byte(want), 0o644); err != nil {
			t.Fatalf("write %s: %v", capPath, err)
		}
	}
	gotBytes, err := os.ReadFile(capPath)
	if err != nil {
		t.Fatalf("read %s: %v", capPath, err)
	}
	got := string(gotBytes)
	if strings.Contains(got, "cap.op.") {
		t.Fatalf("docs/reference/capabilities.md contains raw cap.op.* key")
	}
	for _, ep := range Endpoints {
		if ep.LocalOnly {
			continue
		}
		if !strings.Contains(got, "`"+ep.Op+"`") {
			t.Fatalf("docs/reference/capabilities.md missing endpoint %q (run UPDATE_CAPABILITIES_MD=1 go test ./internal/protocol -run TestCapabilitiesMarkdownSyncedAndNoRawKeys)", ep.Op)
		}
	}
	for _, sub := range Subscriptions {
		if !strings.Contains(got, "`"+sub.Name+"`") {
			t.Fatalf("docs/reference/capabilities.md missing subscription %q", sub.Name)
		}
	}
}
