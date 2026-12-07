package protocol

import (
	"encoding/json"
	"fmt"
)

type CronWhenOnce struct {
	At int64 `json:"at"`
}

type CronWhenEvery struct {
	Minutes int64 `json:"minutes"`
}

type CronWhenDaily struct {
	Time string `json:"time"`
}

type CronWhenWeekly struct {
	Days []int64 `json:"days"`
	Time string  `json:"time"`
}

func (w CronWhenWeekly) MarshalJSON() ([]byte, error) {
	type alias CronWhenWeekly
	cp := alias(w)
	cp.Days = NonNilSlice(cp.Days)
	return json.Marshal(cp)
}

type CronWhenExpr struct {
	Expr string `json:"expr"`
}

type CronWhenKind string

const (
	CronWhenKindOnce   CronWhenKind = "once"
	CronWhenKindEvery  CronWhenKind = "every"
	CronWhenKindDaily  CronWhenKind = "daily"
	CronWhenKindWeekly CronWhenKind = "weekly"
	CronWhenKindCron   CronWhenKind = "cron"
)

type CronWhen struct {
	Kind   CronWhenKind    `json:"kind"`
	Once   *CronWhenOnce   `json:"-"`
	Every  *CronWhenEvery  `json:"-"`
	Daily  *CronWhenDaily  `json:"-"`
	Weekly *CronWhenWeekly `json:"-"`
	Cron   *CronWhenExpr   `json:"-"`
}

func (w CronWhen) MarshalJSON() ([]byte, error) {
	switch w.Kind {
	case CronWhenKindOnce:
		return json.Marshal(struct {
			Kind CronWhenKind `json:"kind"`
			*CronWhenOnce
		}{w.Kind, w.Once})
	case CronWhenKindEvery:
		return json.Marshal(struct {
			Kind CronWhenKind `json:"kind"`
			*CronWhenEvery
		}{w.Kind, w.Every})
	case CronWhenKindDaily:
		return json.Marshal(struct {
			Kind CronWhenKind `json:"kind"`
			*CronWhenDaily
		}{w.Kind, w.Daily})
	case CronWhenKindWeekly:
		if w.Weekly == nil {
			return nil, fmt.Errorf("CronWhen(weekly): nil payload")
		}
		return json.Marshal(struct {
			Kind CronWhenKind `json:"kind"`
			Days []int64      `json:"days"`
			Time string       `json:"time"`
		}{w.Kind, NonNilSlice(w.Weekly.Days), w.Weekly.Time})
	case CronWhenKindCron:
		return json.Marshal(struct {
			Kind CronWhenKind `json:"kind"`
			*CronWhenExpr
		}{w.Kind, w.Cron})
	default:
		return nil, fmt.Errorf("CronWhen: unknown kind %q", w.Kind)
	}
}

func (w *CronWhen) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind CronWhenKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*w = CronWhen{Kind: tag.Kind}
	switch tag.Kind {
	case CronWhenKindOnce:
		var v CronWhenOnce
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.Once = &v
	case CronWhenKindEvery:
		var v CronWhenEvery
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.Every = &v
	case CronWhenKindDaily:
		var v CronWhenDaily
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.Daily = &v
	case CronWhenKindWeekly:
		var v CronWhenWeekly
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.Weekly = &v
	case CronWhenKindCron:
		var v CronWhenExpr
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.Cron = &v
	default:
		return fmt.Errorf("CronWhen: unknown kind %q", tag.Kind)
	}
	return nil
}

type Cron struct {
	Id      string    `json:"id"`
	Name    string    `json:"name"`
	Text    string    `json:"text"`
	Channel string    `json:"channel"`
	Agent   *string   `json:"agent,omitempty"`
	Repo    *string   `json:"repo,omitempty"`
	When    CronWhen  `json:"when"`
	Tz      string    `json:"tz"`
	Enabled bool      `json:"enabled"`
	Created int64     `json:"created"`
	LastRun *int64    `json:"lastRun,omitempty"`
	By      ActorKind `json:"by"`
	Pending bool      `json:"pending"`
}

type CronView struct {
	Id       string    `json:"id"`
	Name     string    `json:"name"`
	Text     string    `json:"text"`
	Channel  string    `json:"channel"`
	Agent    *string   `json:"agent,omitempty"`
	Repo     *string   `json:"repo,omitempty"`
	When     CronWhen  `json:"when"`
	Tz       string    `json:"tz"`
	Enabled  bool      `json:"enabled"`
	Created  int64     `json:"created"`
	LastRun  *int64    `json:"lastRun,omitempty"`
	By       ActorKind `json:"by"`
	Pending  bool      `json:"pending"`
	WhenText string    `json:"whenText"`
	NextText string    `json:"nextText"`
}

type CronRequest struct {
	Name    string   `json:"name"`
	Text    string   `json:"text"`
	Channel *string  `json:"channel,omitempty"`
	Agent   *string  `json:"agent,omitempty"`
	Repo    *string  `json:"repo,omitempty"`
	When    CronWhen `json:"when"`
	Tz      *string  `json:"tz,omitempty"`
}

type CronUpdate struct {
	Enabled *bool `json:"enabled,omitempty"`
}

type FactCronChanged struct {
	At   int64 `json:"at"`
	Cron Cron  `json:"cron"`
}

type FactCronRemoved struct {
	At int64  `json:"at"`
	Id string `json:"id"`
}

type CronUpdateInput struct {
	Id      string `json:"id"`
	Enabled *bool  `json:"enabled,omitempty"`
}

type CronDeleteInput struct {
	Id string `json:"id"`
}
