package core

import (
	"encoding/json"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	OutboxTopicSessionReported = "work.session.reported"
	OutboxTopicSessionRemember = "memory.session_remember"
	OutboxTopicIssueEpisode    = "memory.issue_episode"
	OutboxTopicIssueSettled    = "issue.settled"
	OutboxTopicIssueAssigned   = "work.issue.assigned"
	OutboxTopicIssueCommented  = "work.issue.commented"
	OutboxTopicCronDue         = "cron.due"
)

// LiveSessionSnapshot is the ephemeral telemetry snapshot for an active session in memory.
type LiveSessionSnapshot struct {
	RunId           *string
	Phase           *protocol.Phase
	ChannelSet      bool
	Channel         *string
	Brief           *string
	Spent           *protocol.Spent
	ToolConnections *[]protocol.ToolConnection
	Subagents       *protocol.SessionSubagents
	Telemetry       *protocol.SessionTelemetry
	LastEventAt     *protocol.Millis
}

type OutboxSessionReported struct {
	Id      string           `json:"id"`
	At      protocol.Millis  `json:"at"`
	Outcome protocol.Outcome `json:"outcome"`
	Summary string           `json:"summary"`
	Spent   *protocol.Spent  `json:"spent"`
	Run     *string          `json:"run"`
}

type OutboxIssueSettled struct {
	IssueId string               `json:"issue_id"`
	Status  protocol.IssueStatus `json:"status"`
	At      protocol.Millis      `json:"at"`
}

type OutboxCronDue struct {
	Cron        protocol.Cron    `json:"cron"`
	Words       string           `json:"words"`
	PrevLastRun *protocol.Millis `json:"prev_last_run"`
	At          protocol.Millis  `json:"at"`
}

type OutboxIssueAssigned struct {
	IssueId     string            `json:"issue_id"`
	IssueNumber int64             `json:"issue_number"`
	Assignee    protocol.ActorRef `json:"assignee"`
	At          protocol.Millis   `json:"at"`
}

type OutboxIssueCommented struct {
	IssueId   string              `json:"issue_id"`
	CommentId string              `json:"comment_id"`
	Author    protocol.ActorRef   `json:"author"`
	Body      string              `json:"body"`
	Mentions  []protocol.ActorRef `json:"mentions"`
	FromUser  bool                `json:"from_user"`
	CreatedAt protocol.Millis     `json:"created_at"`
}

type OutboxSessionRemember struct {
	Agent string  `json:"agent"`
	Text  string  `json:"text"`
	Repo  *string `json:"repo"`
}

type OutboxIssueEpisode struct {
	Agent   string  `json:"agent"`
	Title   *string `json:"title"`
	Text    string  `json:"text"`
	Repo    *string `json:"repo"`
	Session *string `json:"session"`
}

type OutboxEvent struct {
	Topic           string                 `json:"topic"`
	SessionReported *OutboxSessionReported `json:"-"`
	SessionRemember *OutboxSessionRemember `json:"-"`
	IssueEpisode    *OutboxIssueEpisode    `json:"-"`
	IssueSettled    *OutboxIssueSettled    `json:"-"`
	IssueAssigned   *OutboxIssueAssigned   `json:"-"`
	IssueCommented  *OutboxIssueCommented  `json:"-"`
	CronDue         *OutboxCronDue         `json:"-"`
}

func (e OutboxEvent) SerializePayloadJSON() (string, *protocol.ApiError) {
	var raw []byte
	var err error
	switch e.Topic {
	case OutboxTopicSessionReported:
		raw, err = json.Marshal(e.SessionReported)
	case OutboxTopicSessionRemember:
		raw, err = json.Marshal(e.SessionRemember)
	case OutboxTopicIssueEpisode:
		raw, err = json.Marshal(e.IssueEpisode)
	case OutboxTopicIssueSettled:
		raw, err = json.Marshal(e.IssueSettled)
	case OutboxTopicIssueAssigned:
		raw, err = json.Marshal(e.IssueAssigned)
	case OutboxTopicIssueCommented:
		if e.IssueCommented != nil {
			cp := *e.IssueCommented
			cp.Mentions = protocol.NonNilSlice(cp.Mentions)
			raw, err = json.Marshal(cp)
		} else {
			err = fmt.Errorf("nil OutboxIssueCommented")
		}
	case OutboxTopicCronDue:
		raw, err = json.Marshal(e.CronDue)
	default:
		err = fmt.Errorf("unknown outbox topic %q", e.Topic)
	}
	if err != nil {
		return "", InternalCtx("outbox payload serialize failed", err)
	}
	return string(raw), nil
}

func (e OutboxEvent) MarshalJSON() ([]byte, error) {
	payload, apiErr := e.SerializePayloadJSON()
	if apiErr != nil {
		return nil, apiErr
	}
	return json.Marshal(struct {
		Topic   string          `json:"topic"`
		Payload json.RawMessage `json:"payload"`
	}{Topic: e.Topic, Payload: json.RawMessage(payload)})
}

func (e *OutboxEvent) UnmarshalJSON(data []byte) error {
	var env struct {
		Topic   string          `json:"topic"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return err
	}
	*e = OutboxEvent{Topic: env.Topic}
	switch env.Topic {
	case OutboxTopicSessionReported:
		var v OutboxSessionReported
		if err := json.Unmarshal(env.Payload, &v); err != nil {
			return err
		}
		e.SessionReported = &v
	case OutboxTopicSessionRemember:
		var v OutboxSessionRemember
		if err := json.Unmarshal(env.Payload, &v); err != nil {
			return err
		}
		e.SessionRemember = &v
	case OutboxTopicIssueEpisode:
		var v OutboxIssueEpisode
		if err := json.Unmarshal(env.Payload, &v); err != nil {
			return err
		}
		e.IssueEpisode = &v
	case OutboxTopicIssueSettled:
		var v OutboxIssueSettled
		if err := json.Unmarshal(env.Payload, &v); err != nil {
			return err
		}
		e.IssueSettled = &v
	case OutboxTopicIssueAssigned:
		var v OutboxIssueAssigned
		if err := json.Unmarshal(env.Payload, &v); err != nil {
			return err
		}
		e.IssueAssigned = &v
	case OutboxTopicIssueCommented:
		var v OutboxIssueCommented
		if err := json.Unmarshal(env.Payload, &v); err != nil {
			return err
		}
		e.IssueCommented = &v
	case OutboxTopicCronDue:
		var v OutboxCronDue
		if err := json.Unmarshal(env.Payload, &v); err != nil {
			return err
		}
		e.CronDue = &v
	default:
		return fmt.Errorf("OutboxEvent: unknown topic %q", env.Topic)
	}
	return nil
}
