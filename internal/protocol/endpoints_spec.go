package protocol

import "strings"

func isReadOp(op string) bool {
	tail := op
	if _, after, ok := strings.CutLast(op, "."); ok {
		tail = after
	}
	switch tail {
	case "list", "get", "view", "search", "history", "preview", "previewDelete", "check", "status",
		"health", "state", "slice", "read", "diff", "files", "tree", "outline", "summary", "stats",
		"doctor", "verify", "capabilities", "childTranscript", "conversation", "events", "export",
		"snapshot", "templates", "models", "quota", "available", "probe":
		return true
	}
	return strings.HasSuffix(op, ".list") || strings.HasSuffix(op, ".get") || strings.HasSuffix(op, ".view") ||
		strings.HasSuffix(op, ".search") || strings.HasSuffix(op, ".read") || strings.HasSuffix(op, ".previewDelete")
}

func resourcePatternsFor(module, op string) []string {
	if strings.HasPrefix(op, "entity.link.") || strings.HasPrefix(op, "note.link.") {
		return []string{"vv://note/**", "vv://issue/**"}
	}
	if strings.HasPrefix(op, "note.doc.") || strings.HasPrefix(op, "note.patch") || strings.HasPrefix(op, "note.file.") {
		return []string{"vv://note/**"}
	}
	if strings.HasPrefix(op, "repo.pr.") {
		return []string{"vv://repo/**", "vv://github/**", "vv://issue/**"}
	}
	switch module {
	case "agent":
		return []string{"vv://agent/**"}
	case "runtime":
		return []string{"vv://runtime/**", "vv://machine/**"}
	case "memory":
		return []string{"vv://user/memories/*", "vv://agent/*/memories/*", "vv://repo/*/memories/*"}
	case "repo":
		return []string{"vv://repo/**"}
	case "session":
		return []string{"vv://session/**", "vv://issue/**"}
	case "issue":
		return []string{"vv://issues", "vv://issue/**"}
	case "cron":
		return []string{"vv://cron/*"}
	case "channel":
		return []string{"vv://channel/**"}
	case "connector":
		return []string{"vv://connector/*"}
	case "media":
		return []string{"vv://attachment/*", "vv://note/**"}
	case "voice":
		return []string{"vv://setting/*"}
	case "note":
		return []string{"vv://note/**"}
	case "provider":
		return []string{"vv://provider/*"}
	case "setting":
		return []string{"vv://setting/*"}
	case "machine":
		return []string{"vv://machine/**"}
	case "attachment":
		return []string{"vv://attachment/*"}
	case "mcp":
		return []string{"vv://mcp/*"}
	default:
		return nil
	}
}
