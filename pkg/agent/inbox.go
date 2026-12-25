package agent

import (
	"encoding/json"

	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

const (
	kindPrompt   = "prompt"
	kindSteer    = "steer"
	kindFollowUp = "follow_up"
)

type steerPayload struct {
	Text    string `json:"text"`
	Source  string `json:"source"`
	Steered bool   `json:"steered"`
}

type followUpPayload struct {
	Text   string `json:"text"`
	Source string `json:"source"`
}

// SubmitPrompt enqueues a prompt submission in tx.
func submitPrompt(tx *durable.Tx, conv, requestID string, payload json.RawMessage, notifyTask string) (durable.Submission, bool, error) {
	return tx.Submit(conv, requestID, kindPrompt, payload, notifyTask)
}

// SubmitSteer enqueues a user steering submission in tx.
func submitSteer(tx *durable.Tx, conv, requestID, text string) (durable.Submission, bool, error) {
	raw, err := json.Marshal(steerPayload{
		Text:    text,
		Source:  "user",
		Steered: true,
	})
	if err != nil {
		return durable.Submission{}, false, durable.WrapError(durable.ErrJSON, "marshal steer payload", err)
	}
	return tx.Submit(conv, requestID, kindSteer, raw, "")
}

// SubmitFollowUp enqueues a follow-up submission in tx.
func submitFollowUp(tx *durable.Tx, conv, requestID, text, notifyTask string) (durable.Submission, bool, error) {
	raw, err := json.Marshal(followUpPayload{
		Text:   text,
		Source: "user",
	})
	if err != nil {
		return durable.Submission{}, false, durable.WrapError(durable.ErrJSON, "marshal follow_up payload", err)
	}
	return tx.Submit(conv, requestID, kindFollowUp, raw, notifyTask)
}

// TakePendingSteers atomically transitions queued steer submissions to placed and returns them.
func takePendingSteers(tx *durable.Tx, conv string) ([]durable.Submission, error) {
	return takeQueuedKind(tx, conv, kindSteer)
}

// TakePendingFollowUps atomically transitions queued follow-up submissions to placed and returns them.
func takePendingFollowUps(tx *durable.Tx, conv string) ([]durable.Submission, error) {
	return takeQueuedKind(tx, conv, kindFollowUp)
}

func takeQueuedKind(tx *durable.Tx, conv, kind string) ([]durable.Submission, error) {
	all, err := tx.Submissions(conv)
	if err != nil {
		return nil, err
	}
	var placed []durable.Submission
	for _, sub := range all {
		if sub.Kind == kind && sub.Status == durable.SubmissionQueued {
			updated, err := tx.SetSubmissionStatus(sub.ID, durable.SubmissionPlaced)
			if err != nil {
				return nil, err
			}
			placed = append(placed, updated)
		}
	}
	return placed, nil
}
