package core

import "vibevalley.dev/vibevalley/pkg/sessionmodel"

type (
	FailureDetail = sessionmodel.FailureDetail
	FailureAdvice = sessionmodel.FailureAdvice
)

const (
	FailureAuth          = sessionmodel.FailureAuth
	FailureRateLimit     = sessionmodel.FailureRateLimit
	FailureContextLength = sessionmodel.FailureContextLength

	AdviceWaitUntilReset   = sessionmodel.AdviceWaitUntilReset
	AdviceCompactOrRecycle = sessionmodel.AdviceCompactOrRecycle
)

// ParseFailure extracts a structured FailureDetail from raw error prose or JSON text.
func ParseFailure(reason string) FailureDetail {
	return sessionmodel.ParseFailure(reason)
}

// AdviceForFailure maps a structured FailureDetail to an orchestrator recovery policy.
func AdviceForFailure(detail FailureDetail) FailureAdvice {
	return sessionmodel.AdviceForFailure(detail)
}
