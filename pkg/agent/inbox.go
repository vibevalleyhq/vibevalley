package agent

import (
	"encoding/json"

	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

const (
	KindPrompt   = "prompt"
	KindSteer    = "steer"
	KindFollowUp = "follow_up"
)

// WhenBusy controls how a submission behaves when a conversation already has an active generation task.
type WhenBusy string

const (
	WhenBusySteer  WhenBusy = "steer"
	WhenBusyQueue  WhenBusy = "queue"
	WhenBusyReject WhenBusy = "reject"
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
func SubmitPrompt(tx *durable.Tx, conv, requestID string, payload json.RawMessage, notifyTask string) (durable.Submission, bool, error) {
	return tx.Submit(conv, requestID, KindPrompt, payload, notifyTask)
}

// SubmitSteer enqueues a user steering submission in tx.
func SubmitSteer(tx *durable.Tx, conv, requestID, text string) (durable.Submission, bool, error) {
	raw, err := json.Marshal(steerPayload{
		Text:    text,
		Source:  "user",
		Steered: true,
	})
	if err != nil {
		return durable.Submission{}, false, durable.WrapError(durable.ErrJSON, "marshal steer payload", err)
	}
	return tx.Submit(conv, requestID, KindSteer, raw, "")
}

// SubmitFollowUp enqueues a follow-up submission in tx.
func SubmitFollowUp(tx *durable.Tx, conv, requestID, text, notifyTask string) (durable.Submission, bool, error) {
	raw, err := json.Marshal(followUpPayload{
		Text:   text,
		Source: "user",
	})
	if err != nil {
		return durable.Submission{}, false, durable.WrapError(durable.ErrJSON, "marshal follow_up payload", err)
	}
	return tx.Submit(conv, requestID, KindFollowUp, raw, notifyTask)
}

// TakePendingSteers atomically transitions queued steer submissions to placed and returns them.
func TakePendingSteers(tx *durable.Tx, conv string) ([]durable.Submission, error) {
	return takeQueuedKind(tx, conv, KindSteer)
}

// TakePendingFollowUps atomically transitions queued follow-up submissions to placed and returns them.
func TakePendingFollowUps(tx *durable.Tx, conv string) ([]durable.Submission, error) {
	return takeQueuedKind(tx, conv, KindFollowUp)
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
