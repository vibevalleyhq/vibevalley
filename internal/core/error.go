package core

import (
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type LookIn string

const (
	LookInIssue    LookIn = "issue"
	LookInSession  LookIn = "session"
	LookInRepo     LookIn = "repo"
	LookInRuntime  LookIn = "runtime"
	LookInAgent    LookIn = "agent"
	LookInSkill    LookIn = "skill"
	LookInTemplate LookIn = "template"
	LookInCron     LookIn = "cron"
	LookInChannel  LookIn = "channel"
	LookInNote     LookIn = "note"
	LookInLibrary  LookIn = "library"
)

func (l LookIn) parts() (key string, code protocol.BizCode, run []string) {
	switch l {
	case LookInIssue:
		return "issue", protocol.BizCodeIssueNotFound, []string{"issue", "list"}
	case LookInSession:
		return "session", protocol.BizCodeSessionNotFound, []string{"session", "list"}
	case LookInRepo:
		return "repo", protocol.BizCodeRepoNotFound, []string{"repo", "list"}
	case LookInRuntime:
		return "runtime", protocol.BizCodeRuntimeNotFound, []string{"runtime", "list"}
	case LookInAgent:
		return "agent", protocol.BizCodeAgentNotFound, []string{"agent", "list"}
	case LookInSkill:
		return "skill", protocol.BizCodeAgentNotFound, nil
	case LookInTemplate:
		return "template", protocol.BizCodeAgentNotFound, nil
	case LookInCron:
		return "cron", protocol.BizCodeCronNotFound, []string{"cron", "list"}
	case LookInChannel:
		return "channel", protocol.BizCodeChannelNotFound, []string{"channel", "list"}
	case LookInNote:
		return "note", protocol.BizCodeNoteNotFound, []string{"note", "list"}
	case LookInLibrary:
		return "library", protocol.BizCodeLibraryNotFound, []string{"library", "item", "list"}
	default:
		return "issue", protocol.BizCodeNotFound, nil
	}
}

func (l LookIn) Next() protocol.Next {
	key, _, run := l.parts()
	var runPtr *[]string
	if len(run) > 0 {
		cp := append([]string(nil), run...)
		runPtr = &cp
	}
	return protocol.Next{
		Say: T("server.lookIn." + key),
		Run: runPtr,
	}
}

func MissingErr(what string, look LookIn) *protocol.ApiError {
	_, code, _ := look.parts()
	return protocol.NewApiError(code, what).WithNext([]protocol.Next{look.Next()})
}

func Refused(code protocol.BizCode, text string) *protocol.ApiError {
	return protocol.NewApiError(code, text)
}

func RefusedT(code protocol.BizCode, key string, params ...I18nParam) *protocol.ApiError {
	return protocol.NewApiError(code, T(key, params...))
}

func InternalErr(err error) *protocol.ApiError {
	return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
}

func InternalCtx(ctx string, err error) *protocol.ApiError {
	return protocol.NewApiError(protocol.BizCodeInternalError, fmt.Sprintf("%s: %v", ctx, err))
}
