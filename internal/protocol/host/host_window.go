package host

import (
	"encoding/json"
	"errors"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type UpdateManual string

const (
	UpdateManualDiskImage    UpdateManual = "diskImage"
	UpdateManualTranslocated UpdateManual = "translocated"
	UpdateManualReadOnly     UpdateManual = "readOnly"
	UpdateManualNoBuild      UpdateManual = "noBuild"
)

var AllUpdateManuals = []UpdateManual{
	UpdateManualDiskImage,
	UpdateManualTranslocated,
	UpdateManualReadOnly,
	UpdateManualNoBuild,
}

func ParseUpdateManual(s string) (UpdateManual, bool) {
	return protocol.ParseWireEnum(s, AllUpdateManuals)
}

func (m *UpdateManual) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "UpdateManual", ParseUpdateManual, m)
}

type UpdateFailureKind string

const (
	UpdateFailureKindNetwork    UpdateFailureKind = "network"
	UpdateFailureKindRateLimit  UpdateFailureKind = "rateLimit"
	UpdateFailureKindIntegrity  UpdateFailureKind = "integrity"
	UpdateFailureKindSignature  UpdateFailureKind = "signature"
	UpdateFailureKindPermission UpdateFailureKind = "permission"
	UpdateFailureKindInstall    UpdateFailureKind = "install"
	UpdateFailureKindUnknown    UpdateFailureKind = "unknown"
)

var AllUpdateFailureKinds = []UpdateFailureKind{
	UpdateFailureKindNetwork,
	UpdateFailureKindRateLimit,
	UpdateFailureKindIntegrity,
	UpdateFailureKindSignature,
	UpdateFailureKindPermission,
	UpdateFailureKindInstall,
	UpdateFailureKindUnknown,
}

func ParseUpdateFailureKind(s string) (UpdateFailureKind, bool) {
	return protocol.ParseWireEnum(s, AllUpdateFailureKinds)
}

func (k *UpdateFailureKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "UpdateFailureKind", ParseUpdateFailureKind, k)
}

type UpdateStateTag string

const (
	UpdateStateTagDisabled    UpdateStateTag = "disabled"
	UpdateStateTagIdle        UpdateStateTag = "idle"
	UpdateStateTagChecking    UpdateStateTag = "checking"
	UpdateStateTagDownloading UpdateStateTag = "downloading"
	UpdateStateTagVerifying   UpdateStateTag = "verifying"
	UpdateStateTagReady       UpdateStateTag = "ready"
	UpdateStateTagInstalling  UpdateStateTag = "installing"
	UpdateStateTagManual      UpdateStateTag = "manual"
	UpdateStateTagFailed      UpdateStateTag = "failed"
)

type UpdateStateDisabled struct {
	Version string `json:"version"`
}

type UpdateStateIdle struct {
	Version   string `json:"version"`
	CheckedAt *int64 `json:"checkedAt,omitempty"`
}

type UpdateStateChecking struct {
	Version string `json:"version"`
}

type UpdateStateDownloading struct {
	Version         string  `json:"version"`
	Next            string  `json:"next"`
	Percent         uint8   `json:"percent"`
	DownloadedBytes uint64  `json:"downloadedBytes"`
	TotalBytes      uint64  `json:"totalBytes"`
	SpeedBps        *uint64 `json:"speedBps,omitempty"`
}

type UpdateStateVerifying struct {
	Version string `json:"version"`
	Next    string `json:"next"`
}

type UpdateStateReady struct {
	Version string   `json:"version"`
	Next    string   `json:"next"`
	Notes   []string `json:"notes"`
	NewFarm bool     `json:"newFarm"`
	Page    string   `json:"page"`
}

type UpdateStateInstalling struct {
	Version string `json:"version"`
	Next    string `json:"next"`
}

type UpdateStateManual struct {
	Version string       `json:"version"`
	Next    string       `json:"next"`
	Why     UpdateManual `json:"why"`
	Page    string       `json:"page"`
}

type UpdateStateFailed struct {
	Version string             `json:"version"`
	Why     string             `json:"why"`
	Kind    *UpdateFailureKind `json:"kind,omitempty"`
	Page    *string            `json:"page,omitempty"`
}

// UpdateState is internally tagged by "_tag" (camelCase).
type UpdateState struct {
	Tag         UpdateStateTag
	Disabled    *UpdateStateDisabled
	Idle        *UpdateStateIdle
	Checking    *UpdateStateChecking
	Downloading *UpdateStateDownloading
	Verifying   *UpdateStateVerifying
	Ready       *UpdateStateReady
	Installing  *UpdateStateInstalling
	Manual      *UpdateStateManual
	Failed      *UpdateStateFailed
}

func (u UpdateState) MarshalJSON() ([]byte, error) {
	switch u.Tag {
	case UpdateStateTagDisabled:
		if u.Disabled == nil {
			return nil, errors.New("UpdateState(disabled): nil payload")
		}
		return json.Marshal(struct {
			Tag UpdateStateTag `json:"_tag"`
			UpdateStateDisabled
		}{Tag: u.Tag, UpdateStateDisabled: *u.Disabled})
	case UpdateStateTagIdle:
		if u.Idle == nil {
			return nil, errors.New("UpdateState(idle): nil payload")
		}
		return json.Marshal(struct {
			Tag UpdateStateTag `json:"_tag"`
			UpdateStateIdle
		}{Tag: u.Tag, UpdateStateIdle: *u.Idle})
	case UpdateStateTagChecking:
		if u.Checking == nil {
			return nil, errors.New("UpdateState(checking): nil payload")
		}
		return json.Marshal(struct {
			Tag UpdateStateTag `json:"_tag"`
			UpdateStateChecking
		}{Tag: u.Tag, UpdateStateChecking: *u.Checking})
	case UpdateStateTagDownloading:
		if u.Downloading == nil {
			return nil, errors.New("UpdateState(downloading): nil payload")
		}
		return json.Marshal(struct {
			Tag UpdateStateTag `json:"_tag"`
			UpdateStateDownloading
		}{Tag: u.Tag, UpdateStateDownloading: *u.Downloading})
	case UpdateStateTagVerifying:
		if u.Verifying == nil {
			return nil, errors.New("UpdateState(verifying): nil payload")
		}
		return json.Marshal(struct {
			Tag UpdateStateTag `json:"_tag"`
			UpdateStateVerifying
		}{Tag: u.Tag, UpdateStateVerifying: *u.Verifying})
	case UpdateStateTagReady:
		if u.Ready == nil {
			return nil, errors.New("UpdateState(ready): nil payload")
		}
		r := *u.Ready
		r.Notes = protocol.NonNilSlice(r.Notes)
		return json.Marshal(struct {
			Tag UpdateStateTag `json:"_tag"`
			UpdateStateReady
		}{Tag: u.Tag, UpdateStateReady: r})
	case UpdateStateTagInstalling:
		if u.Installing == nil {
			return nil, errors.New("UpdateState(installing): nil payload")
		}
		return json.Marshal(struct {
			Tag UpdateStateTag `json:"_tag"`
			UpdateStateInstalling
		}{Tag: u.Tag, UpdateStateInstalling: *u.Installing})
	case UpdateStateTagManual:
		if u.Manual == nil {
			return nil, errors.New("UpdateState(manual): nil payload")
		}
		return json.Marshal(struct {
			Tag UpdateStateTag `json:"_tag"`
			UpdateStateManual
		}{Tag: u.Tag, UpdateStateManual: *u.Manual})
	case UpdateStateTagFailed:
		if u.Failed == nil {
			return nil, errors.New("UpdateState(failed): nil payload")
		}
		return json.Marshal(struct {
			Tag UpdateStateTag `json:"_tag"`
			UpdateStateFailed
		}{Tag: u.Tag, UpdateStateFailed: *u.Failed})
	default:
		return nil, fmt.Errorf("UpdateState: invalid _tag %q", u.Tag)
	}
}

func (u *UpdateState) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag UpdateStateTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Tag {
	case UpdateStateTagDisabled:
		var v UpdateStateDisabled
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Disabled: &v}
		return nil
	case UpdateStateTagIdle:
		var v UpdateStateIdle
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Idle: &v}
		return nil
	case UpdateStateTagChecking:
		var v UpdateStateChecking
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Checking: &v}
		return nil
	case UpdateStateTagDownloading:
		var v UpdateStateDownloading
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Downloading: &v}
		return nil
	case UpdateStateTagVerifying:
		var v UpdateStateVerifying
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Verifying: &v}
		return nil
	case UpdateStateTagReady:
		var v UpdateStateReady
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Ready: &v}
		return nil
	case UpdateStateTagInstalling:
		var v UpdateStateInstalling
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Installing: &v}
		return nil
	case UpdateStateTagManual:
		var v UpdateStateManual
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Manual: &v}
		return nil
	case UpdateStateTagFailed:
		var v UpdateStateFailed
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Failed: &v}
		return nil
	default:
		return fmt.Errorf("UpdateState: invalid _tag %q", tag.Tag)
	}
}
