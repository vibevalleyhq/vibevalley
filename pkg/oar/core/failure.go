package core

import "vibevalley.dev/vibevalley/pkg/sessionmodel"

type (
	FailureClass  = sessionmodel.FailureClass
	FailureDetail = sessionmodel.FailureDetail
	FailureAction = sessionmodel.FailureAction
	FailureAdvice = sessionmodel.FailureAdvice
)

const (
	FailureAuth             = sessionmodel.FailureAuth
	FailureBilling          = sessionmodel.FailureBilling
	FailureQuota            = sessionmodel.FailureQuota
	FailureRateLimit        = sessionmodel.FailureRateLimit
	FailureOverloaded       = sessionmodel.FailureOverloaded
	FailureContextLength    = sessionmodel.FailureContextLength
	FailureModelUnavailable = sessionmodel.FailureModelUnavailable
	FailureTimeout          = sessionmodel.FailureTimeout
	FailureCancelled        = sessionmodel.FailureCancelled
	FailureNetwork          = sessionmodel.FailureNetwork
	FailureRuntimeExited    = sessionmodel.FailureRuntimeExited
	FailureUnknown          = sessionmodel.FailureUnknown

	AdviceRetryBackoff     = sessionmodel.AdviceRetryBackoff
	AdviceWaitUntilReset   = sessionmodel.AdviceWaitUntilReset
	AdviceReauthenticate   = sessionmodel.AdviceReauthenticate
	AdviceTopUpBilling     = sessionmodel.AdviceTopUpBilling
	AdviceCompactOrRecycle = sessionmodel.AdviceCompactOrRecycle
	AdviceSwitchModel      = sessionmodel.AdviceSwitchModel
	AdviceSwitchRuntime    = sessionmodel.AdviceSwitchRuntime
	AdviceAbort            = sessionmodel.AdviceAbort
)

// ParseFailure extracts a structured FailureDetail from raw error prose or JSON text.
func ParseFailure(reason string) FailureDetail {
	return sessionmodel.ParseFailure(reason)
}

// AdviceForFailure maps a structured FailureDetail to an orchestrator recovery policy.
func AdviceForFailure(detail FailureDetail) FailureAdvice {
	return sessionmodel.AdviceForFailure(detail)
}
