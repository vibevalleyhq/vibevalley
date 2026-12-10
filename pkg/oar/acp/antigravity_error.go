package acp

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func sanitizePayload(data []byte) string {
	if len(data) > payloadScanLimit {
		data = data[:payloadScanLimit]
	}
	var out strings.Builder
	out.Grow(len(data))
	lastSpace := false
	lastNewline := false
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		data = data[size:]
		if r == '\n' || r == '\r' {
			if !lastNewline {
				out.WriteByte('\n')
				lastNewline = true
			}
			lastSpace = false
		} else if r == '\t' || r == ' ' || unicode.IsControl(r) || r == utf8.RuneError {
			if !lastSpace && !lastNewline {
				out.WriteByte(' ')
				lastSpace = true
			}
		} else {
			out.WriteRune(r)
			lastSpace = false
			lastNewline = false
		}
	}
	return out.String()
}

var (
	reErrorTuple = regexp.MustCompile(`Error\s+(\d{3})\s*,\s*Message:\s*([^\n]+?)(?:,\s*Status:\s*([A-Z0-9_]+))?(?:\n|$)`)
	reStatusCode = regexp.MustCompile(`STATUS\s*\(\s*code\s+(\d{3})\s*\)\s*:\s*([^\n]+)`)
	reRetryHint  = regexp.MustCompile(`(?:quotaResetTimeStamp|quotaResetDelay|retryDelay)["':=\s]+([0-9A-Za-z:\-.+]+)`)
)

// ParseErrorPayload extracts structured HTTP status, quota exhaustion, thinking-signature,
// and retry-hint metadata from raw `step_type = 17` SQLite bytes.
func ParseErrorPayload(data []byte) SilentError {
	if len(data) > errorProtoScanLimit {
		data = data[:errorProtoScanLimit]
	}
	return parseErrorBlobs(data)
}

func parseErrorBlobs(blobs ...[]byte) SilentError {
	var scanParts []string
	var fallbackParts []string
	preferred := ""

	for _, blob := range blobs {
		if len(blob) == 0 {
			continue
		}
		if pref, protoStrings, ok := extractProtoError(blob); ok {
			if preferred == "" && pref != "" {
				preferred = pref
			}
			if len(protoStrings) > 0 {
				scanParts = append(scanParts, strings.Join(protoStrings, "\n"))
			}
			continue
		}
		sanitized := sanitizePayload(blob)
		if sanitized != "" {
			scanParts = append(scanParts, sanitized)
			fallbackParts = append(fallbackParts, sanitized)
		}
	}

	text := strings.Join(scanParts, "\n")
	var statusCode *uint16
	extractedMsg := ""
	extractedStatus := ""

	if m := reErrorTuple.FindStringSubmatch(text); m != nil {
		if code, err := strconv.ParseUint(m[1], 10, 16); err == nil {
			c := uint16(code)
			statusCode = &c
		}
		extractedMsg = strings.TrimSpace(m[2])
		if len(m) > 3 {
			extractedStatus = strings.TrimSpace(m[3])
		}
	} else if m := reStatusCode.FindStringSubmatch(text); m != nil {
		if code, err := strconv.ParseUint(m[1], 10, 16); err == nil {
			c := uint16(code)
			statusCode = &c
		}
		extractedMsg = strings.TrimSpace(m[2])
	}

	quotaExhausted := strings.Contains(text, "QUOTA_EXHAUSTED") || strings.Contains(text, "reason:QUOTA_EXHAUSTED")
	invalidThinkingSig := strings.Contains(text, "INVALID_THINKING_SIGNATURE") || strings.Contains(strings.ToLower(text), "invalid thinking signature")

	var retryHint *string
	if m := reRetryHint.FindStringSubmatch(text); m != nil {
		if h := strings.TrimSpace(m[1]); h != "" {
			retryHint = &h
		}
	}

	message := extractedMsg
	if message == "" {
		switch {
		case invalidThinkingSig:
			message = "INVALID_THINKING_SIGNATURE: upstream rejected thinking signature"
		case quotaExhausted:
			message = "QUOTA_EXHAUSTED: model quota exhausted"
		case preferred != "":
			message = truncateErrorMessage(preferred)
		default:
			fallbackText := strings.Join(fallbackParts, "\n")
			for line := range strings.SplitSeq(fallbackText, "\n") {
				trimmed := strings.TrimSpace(line)
				if len(trimmed) >= 8 && !isErrorIdentifierNoiseLine(trimmed) {
					message = truncateErrorMessage(trimmed)
					break
				}
			}
			if message == "" {
				message = "Antigravity reported an upstream error"
			}
		}
	}

	if statusCode != nil {
		codeStr := strconv.FormatUint(uint64(*statusCode), 10)
		if !strings.Contains(message, codeStr) {
			message = fmt.Sprintf("HTTP %d: %s", *statusCode, message)
		}
	}
	if extractedStatus != "" && !strings.Contains(message, extractedStatus) {
		message += fmt.Sprintf(" (%s)", extractedStatus)
	}
	if quotaExhausted && !strings.Contains(message, "QUOTA_EXHAUSTED") {
		message += " [QUOTA_EXHAUSTED]"
	}
	if invalidThinkingSig && !strings.Contains(message, "INVALID_THINKING_SIGNATURE") {
		message += " [INVALID_THINKING_SIGNATURE]"
	}
	if retryHint != nil && !strings.Contains(message, *retryHint) {
		message += fmt.Sprintf(" (retry: %s)", *retryHint)
	}

	return SilentError{
		Message:                  message,
		StatusCode:               statusCode,
		QuotaExhausted:           quotaExhausted,
		RetryHint:                retryHint,
		InvalidThinkingSignature: invalidThinkingSig,
	}
}

func truncateErrorMessage(s string) string {
	trimmed := strings.TrimSpace(s)
	runes := []rune(trimmed)
	if len(runes) > 240 {
		runes = runes[:240]
	}
	return string(runes)
}

// extractProtoError decodes protobuf `step_type = 17` (`CortexStep`) or standalone error
// messages without leaking StepMetadata UUIDs or raw protobuf length/tag bytes.
func extractProtoError(blob []byte) (preferred string, allStrings []string, ok bool) {
	if _, printable := isPrintableUTF8(blob); printable {
		return "", nil, false
	}
	fields, valid := parseWireFields(blob)
	if !valid || len(fields) == 0 {
		return "", nil, false
	}

	hasErrorStepField := false
	for _, f := range fields {
		if f.fieldNumber == 24 {
			hasErrorStepField = true
			break
		}
	}

	if hasErrorStepField {
		for _, f := range fields {
			if f.fieldNumber != 24 {
				continue
			}
			if pref := extractErrorStepMessage(f.slice); preferred == "" && pref != "" {
				preferred = pref
			}
			var collected []protoStringField
			nodes := 0
			if collectProtoStrings(f.slice, 0, &collected, &nodes) {
				for _, sf := range collected {
					allStrings = append(allStrings, sf.text)
					if preferred == "" {
						if line := firstMeaningfulErrorLine(sf.text); line != "" {
							preferred = line
						}
					}
				}
			}
		}
		return preferred, allStrings, true
	}

	if pref := extractUserErrorMessage(fields); pref != "" {
		preferred = pref
	}
	var collected []protoStringField
	nodes := 0
	if !collectProtoStrings(blob, 0, &collected, &nodes) {
		return preferred, nil, preferred != ""
	}
	for _, sf := range collected {
		allStrings = append(allStrings, sf.text)
		if preferred == "" {
			if line := firstMeaningfulErrorLine(sf.text); line != "" {
				preferred = line
			}
		}
	}
	return preferred, allStrings, len(allStrings) > 0
}

// extractErrorStepMessage parses `CortexStep.error_message` (field 24) -> `error` (field 3).
func extractErrorStepMessage(stepErr []byte) string {
	subFields, ok := parseWireFields(stepErr)
	if !ok {
		return ""
	}
	for _, sub := range subFields {
		if sub.fieldNumber != 3 {
			continue
		}
		errFields, ok := parseWireFields(sub.slice)
		if !ok {
			continue
		}
		if msg := extractUserErrorMessage(errFields); msg != "" {
			return msg
		}
	}
	return extractUserErrorMessage(subFields)
}

// extractUserErrorMessage prioritizes user-facing message (field 1), short technical
// error (field 2), raw model error (field 9), and detailed error first line (field 3).
func extractUserErrorMessage(fields []wireField) string {
	var f1, f2, f3, f9 string
	for _, f := range fields {
		text, ok := isPrintableUTF8(f.slice)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(text)
		if trimmed == "" || isErrorIdentifierNoise(trimmed) {
			continue
		}
		switch f.fieldNumber {
		case 1:
			if f1 == "" {
				f1 = firstMeaningfulErrorLine(trimmed)
			}
		case 2:
			if f2 == "" {
				f2 = firstMeaningfulErrorLine(trimmed)
			}
		case 3:
			if f3 == "" {
				f3 = firstMeaningfulErrorLine(trimmed)
			}
		case 9:
			if f9 == "" {
				f9 = firstMeaningfulErrorLine(trimmed)
			}
		}
	}
	for _, candidate := range []string{f1, f2, f9, f3} {
		if candidate != "" {
			return candidate
		}
	}
	return ""
}

func firstMeaningfulErrorLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !isErrorIdentifierNoiseLine(trimmed) {
			return trimmed
		}
	}
	return ""
}

func looksLikeUUIDWithSuffix(s string) bool {
	if len(s) <= 37 || s[36] != '-' || !looksLikeUUID(s[:36]) {
		return false
	}
	for i := 37; i < len(s); i++ {
		b := s[i]
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F') || b == '-') {
			return false
		}
	}
	return true
}

func looksLikeHexID(s string) bool {
	if len(s) < 16 || len(s) > 64 {
		return false
	}
	for i := range len(s) {
		b := s[i]
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')) {
			return false
		}
	}
	return true
}

func isErrorIdentifierNoise(s string) bool {
	trimmed := strings.TrimSpace(s)
	return trimmed == "" || looksLikeUUID(trimmed) || looksLikeUUIDWithSuffix(trimmed) || looksLikeHexID(trimmed)
}

func isErrorIdentifierNoiseLine(line string) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return true
	}
	for _, tok := range fields {
		cleaned := strings.Trim(tok, "$'\",:;()[]{}*#@!?.+-_/")
		if cleaned == "" {
			continue
		}
		allDigits := true
		for i := range len(cleaned) {
			if cleaned[i] < '0' || cleaned[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits || isErrorIdentifierNoise(cleaned) {
			continue
		}
		return false
	}
	return true
}
