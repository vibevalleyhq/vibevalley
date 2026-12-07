package mcp

import (
	"slices"
	"testing"
)

func TestParseFrontmatterHandlesMultilineListsQuotedColonsAndEdgeCases(t *testing.T) {
	md := `---
name: "ns:my-skill"
description: "Step 1: check 'items' & \"escape\": ok" # trailing comment
tags:
  - alpha
  - "beta: two" # comment on item
  - 'it''s: fine'
---

# Ignored heading
`
	parsed := parseSkillMarkdown(md)
	if parsed.name != "ns:my-skill" {
		t.Fatalf("expected name %q, got %q", "ns:my-skill", parsed.name)
	}
	wantDesc := `Step 1: check 'items' & "escape": ok`
	if parsed.description != wantDesc {
		t.Fatalf("expected description %q, got %q", wantDesc, parsed.description)
	}
	wantTags := []string{"alpha", "beta: two", "it's: fine"}
	if !slices.Equal(parsed.tags, wantTags) {
		t.Fatalf("expected tags %v, got %v", wantTags, parsed.tags)
	}
}

func TestParseFrontmatterHandlesFlowListsUnindentedListsAndEOFClosing(t *testing.T) {
	flow := "---\nname: 'a:b'\ndescription: 'colon: ''quoted'''\ntags: [one, \"two: 2\", 'three, 3']\n---"
	parsedFlow := parseSkillMarkdown(flow)
	if parsedFlow.name != "a:b" {
		t.Fatalf("expected name %q, got %q", "a:b", parsedFlow.name)
	}
	if parsedFlow.description != "colon: 'quoted'" {
		t.Fatalf("expected description %q, got %q", "colon: 'quoted'", parsedFlow.description)
	}
	wantFlowTags := []string{"one", "two: 2", "three, 3"}
	if !slices.Equal(parsedFlow.tags, wantFlowTags) {
		t.Fatalf("expected tags %v, got %v", wantFlowTags, parsedFlow.tags)
	}

	unindented := "---\nname: doc\ntags:\n- first\n- second\nother: value\n- ignored\n---\nBody line\n"
	parsedUnindented := parseSkillMarkdown(unindented)
	if parsedUnindented.name != "doc" {
		t.Fatalf("expected name %q, got %q", "doc", parsedUnindented.name)
	}
	if parsedUnindented.description != "Body line" {
		t.Fatalf("expected description %q, got %q", "Body line", parsedUnindented.description)
	}
	wantUnindentedTags := []string{"first", "second"}
	if !slices.Equal(parsedUnindented.tags, wantUnindentedTags) {
		t.Fatalf("expected tags %v, got %v", wantUnindentedTags, parsedUnindented.tags)
	}
}

func TestSkillCatalogNoNamespaceAndSubfileLookup(t *testing.T) {
	cat := FromEmbeddedEntries("", []EmbeddedSkillEntry{
		{Path: "guide/SKILL.md", Content: "# Guide\nMain content.\n"},
		{Path: "guide/data/schema.json", Content: `{"type":"object"}`},
		{Path: "guide/config.yaml", Content: "key: value\n"},
		{Path: "guide/notes.txt", Content: "plain text"},
		{Path: "../evil/SKILL.md", Content: "ignored"},
		{Path: "orphan.md", Content: "ignored"},
	})
	if cat.Len() != 1 {
		t.Fatalf("expected 1 skill, got %d", cat.Len())
	}
	templates := cat.AsResourceTemplates()
	if len(templates) != 1 || templates[0].URITemplate != "skill://{name}" {
		t.Fatalf("unexpected templates without namespace: %+v", templates)
	}

	jsonRes, ok := cat.ReadResource("skill://guide/data/schema.json")
	if !ok || jsonRes.MimeType != "application/json" || jsonRes.Text == nil || *jsonRes.Text != `{"type":"object"}` {
		t.Fatalf("unexpected json resource: %+v ok=%v", jsonRes, ok)
	}
	yamlRes, ok := cat.ReadResource("skill://guide/config.yaml")
	if !ok || yamlRes.MimeType != "text/yaml" {
		t.Fatalf("unexpected yaml resource: %+v ok=%v", yamlRes, ok)
	}
	txtRes, ok := cat.ReadResource("skill://guide/notes.txt")
	if !ok || txtRes.MimeType != "text/plain" {
		t.Fatalf("unexpected txt resource: %+v ok=%v", txtRes, ok)
	}
	if _, ok := cat.Get("skill://guide/data/schema.json", ""); !ok {
		t.Fatalf("expected Get with sub-file URI to succeed")
	}
	if _, ok := cat.Get("guide", "../secret"); ok {
		t.Fatalf("expected traversal in explicit file selector to fail")
	}
}
