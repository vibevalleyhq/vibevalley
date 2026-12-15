package oar

import (
	"maps"
	"net/url"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// CopyText pairs a stable translation key with its English default copy.
type CopyText struct {
	Key string `json:"key"`
	En  string `json:"en"`
}

// FieldKind identifies the control kind of a declarative runtime config field.
type FieldKind string

const (
	FieldModel   FieldKind = "model"
	FieldEffort  FieldKind = "effort"
	FieldSelect  FieldKind = "select"
	FieldSecret  FieldKind = "secret"
	FieldText    FieldKind = "text"
	FieldBoolean FieldKind = "boolean"
)

// ModelMode identifies how a model field selects a runtime model.
type ModelMode string

const (
	ModelModeInherit ModelMode = "inherit"
	ModelModePreset  ModelMode = "preset"
	ModelModeCustom  ModelMode = "custom"
)

// VisibleWhen gates a field on another controlling field's string value.
type VisibleWhen struct {
	Field string   `json:"field"`
	In    []string `json:"in"`
}

// SelectOption describes one choice in a FieldSelect ConfigField.
type SelectOption struct {
	Value string   `json:"value"`
	Label CopyText `json:"label"`
}

// ConfigField describes one typed field in a declarative RuntimeConfigForm.
type ConfigField struct {
	ID          string         `json:"id"`
	Kind        FieldKind      `json:"kind"`
	Label       CopyText       `json:"label"`
	Hint        *CopyText      `json:"hint,omitempty"`
	Required    bool           `json:"required"`
	VisibleWhen *VisibleWhen   `json:"visibleWhen,omitempty"`
	Modes       []ModelMode    `json:"modes,omitempty"`
	LaunchModes []ModelMode    `json:"launchModes,omitempty"`
	ModelField  string         `json:"modelField,omitempty"`
	Options     []SelectOption `json:"options,omitempty"`
	Format      string         `json:"format,omitempty"` // e.g. "url"
}

// RuntimeConfigForm describes the declarative configuration schema for a runtime (`protocol: 1`).
type RuntimeConfigForm struct {
	Protocol int           `json:"protocol"`
	Runtime  string        `json:"runtime"`
	Fields   []ConfigField `json:"fields"`
}

// GrokConfigForm returns the declarative config form for the Grok runtime.
func GrokConfigForm() RuntimeConfigForm {
	return RuntimeConfigForm{
		Protocol: 1,
		Runtime:  "grok",
		Fields: []ConfigField{
			{
				ID:       "model",
				Kind:     FieldModel,
				Modes:    []ModelMode{ModelModeInherit, ModelModePreset, ModelModeCustom},
				Required: false,
				Label:    CopyText{Key: "runtime_form.grok.model.label", En: "Model"},
				Hint: &CopyText{
					Key: "runtime_form.grok.model.hint",
					En:  "Models available from this computer's Grok CLI. A typed model id the CLI does not know fails when the agent starts.",
				},
			},
			{
				ID:         "reasoningEffort",
				Kind:       FieldEffort,
				ModelField: "model",
				Required:   false,
				Label:      CopyText{Key: "runtime_form.grok.reasoning_effort.label", En: "Reasoning"},
				Hint: &CopyText{
					Key: "runtime_form.grok.reasoning_effort.hint",
					En:  "Available values depend on the selected model.",
				},
			},
		},
	}
}

// DefaultRuntimeConfigForm builds a generic model + reasoningEffort form for any runtime ID.
func DefaultRuntimeConfigForm(runtimeID string) RuntimeConfigForm {
	id := strings.TrimSpace(runtimeID)
	if id == "grok" {
		return GrokConfigForm()
	}
	return RuntimeConfigForm{
		Protocol: 1,
		Runtime:  id,
		Fields: []ConfigField{
			{
				ID:       "model",
				Kind:     FieldModel,
				Modes:    []ModelMode{ModelModeInherit, ModelModePreset, ModelModeCustom},
				Required: false,
				Label:    CopyText{Key: "runtime_form." + id + ".model.label", En: "Model"},
			},
			{
				ID:         "reasoningEffort",
				Kind:       FieldEffort,
				ModelField: "model",
				Required:   false,
				Label:      CopyText{Key: "runtime_form." + id + ".reasoning_effort.label", En: "Reasoning"},
			},
		},
	}
}

// ConfigFormForRuntime looks up a migrated runtime config form (upstream `configForms`).
func ConfigFormForRuntime(runtimeID string) (RuntimeConfigForm, bool) {
	if strings.TrimSpace(runtimeID) == "grok" {
		return GrokConfigForm(), true
	}
	return RuntimeConfigForm{}, false
}

// AllConfigForms returns all migrated runtime config forms keyed by runtime ID.
func AllConfigForms() map[string]RuntimeConfigForm {
	return map[string]RuntimeConfigForm{
		"grok": GrokConfigForm(),
	}
}

// ModelValue represents a strongly typed model field submission.
type ModelValue struct {
	Kind ModelMode `json:"kind"`
	ID   string    `json:"id,omitempty"`   // for ModelModePreset
	Name string    `json:"name,omitempty"` // for ModelModeCustom
}

// SecretEditKind classifies a write-only secret edit operation.
type SecretEditKind string

const (
	SecretUnset SecretEditKind = "unset"
	SecretKeep  SecretEditKind = "keep"
	SecretClear SecretEditKind = "clear"
	SecretSet   SecretEditKind = "set"
)

// SecretEdit represents a write-only secret form submission.
type SecretEdit struct {
	Kind  SecretEditKind `json:"kind"`
	Value string         `json:"value,omitempty"`
}

// FormValue holds one strongly typed field submission in a FormValues map.
type FormValue struct {
	Model   *ModelValue
	Secret  *SecretEdit
	Text    *string
	Boolean *bool
	Invalid bool
}

func FormModelInherit() FormValue           { return FormValue{Model: &ModelValue{Kind: ModelModeInherit}} }
func FormModelPreset(id string) FormValue   { return FormValue{Model: &ModelValue{Kind: ModelModePreset, ID: id}} }
func FormModelCustom(name string) FormValue { return FormValue{Model: &ModelValue{Kind: ModelModeCustom, Name: name}} }
func FormSecretEdit(kind SecretEditKind, value string) FormValue {
	return FormValue{Secret: &SecretEdit{Kind: kind, Value: value}}
}
func FormText(s string) FormValue { return FormValue{Text: &s} }
func FormBool(b bool) FormValue   { return FormValue{Boolean: &b} }

func (v FormValue) isEmpty() bool {
	if v.Invalid {
		return false
	}
	if v.Model == nil && v.Secret == nil && v.Text == nil && v.Boolean == nil {
		return true
	}
	if v.Text != nil && *v.Text == "" {
		return true
	}
	return false
}

// FormValues maps field IDs to strongly typed FormValue entries.
type FormValues map[string]FormValue

// ResolvedSecret represents a host-resolved secret at session launch time.
type ResolvedSecret struct {
	Present bool
	Value   string
}

// LaunchValue holds one host-resolved field value at session launch time.
type LaunchValue struct {
	Model   *ModelValue
	Secret  *ResolvedSecret
	Text    *string
	Boolean *bool
	Invalid bool
}

func LaunchModelInherit() LaunchValue           { return LaunchValue{Model: &ModelValue{Kind: ModelModeInherit}} }
func LaunchModelPreset(id string) LaunchValue   { return LaunchValue{Model: &ModelValue{Kind: ModelModePreset, ID: id}} }
func LaunchModelCustom(name string) LaunchValue { return LaunchValue{Model: &ModelValue{Kind: ModelModeCustom, Name: name}} }
func LaunchSecret(present bool, value string) LaunchValue {
	return LaunchValue{Secret: &ResolvedSecret{Present: present, Value: value}}
}
func LaunchText(s string) LaunchValue { return LaunchValue{Text: &s} }
func LaunchBool(b bool) LaunchValue   { return LaunchValue{Boolean: &b} }

func (v LaunchValue) isEmpty() bool {
	if v.Invalid {
		return false
	}
	if v.Model == nil && v.Secret == nil && v.Text == nil && v.Boolean == nil {
		return true
	}
	if v.Text != nil && *v.Text == "" {
		return true
	}
	return false
}

// LaunchValues maps field IDs to host-resolved LaunchValue entries.
type LaunchValues map[string]LaunchValue

// ListingStatus classifies a model enumeration state for form validation.
type ListingStatus string

const (
	ListingLive        ListingStatus = "live"
	ListingFallback    ListingStatus = "fallback"
	ListingUnavailable ListingStatus = "unavailable"
)

// ListingReason explains why a live model listing was unavailable or fell back to bundled presets.
type ListingReason string

const (
	ListingUnauthenticated ListingReason = "unauthenticated"
	ListingTimeout         ListingReason = "timeout"
	ListingFailed          ListingReason = "failed"
	ListingEmpty           ListingReason = "empty"
	ListingMachineOffline  ListingReason = "machine_offline"
	ListingUnsupported     ListingReason = "unsupported"
)

// ModelListing wraps available ModelInfo presets and their enumeration status for config validation.
type ModelListing struct {
	Status ListingStatus    `json:"status"`
	Source string           `json:"source,omitempty"`
	Reason ListingReason    `json:"reason,omitempty"`
	Models []core.ModelInfo `json:"models,omitempty"`
}

// ToModelListing projects a listModels outcome and optional bundled fallback list into a ModelListing.
func ToModelListing(models []core.ModelInfo, nonLiveReason ListingReason, bundled []core.ModelInfo) ModelListing {
	if nonLiveReason == "" && len(models) > 0 {
		return ModelListing{Status: ListingLive, Models: slices.Clone(models)}
	}
	reason := nonLiveReason
	if reason == "" {
		reason = ListingEmpty
	}
	if len(bundled) > 0 {
		return ModelListing{
			Status: ListingFallback,
			Source: "bundled",
			Reason: reason,
			Models: slices.Clone(bundled),
		}
	}
	return ModelListing{Status: ListingUnavailable, Reason: reason}
}

func (l ModelListing) listedModels() []core.ModelInfo {
	if l.Status == ListingUnavailable {
		return nil
	}
	return l.Models
}

// ConfigIssueCode is a stable machine-readable validation failure code.
type ConfigIssueCode string

const (
	IssueRequired          ConfigIssueCode = "required"
	IssueInvalidShape      ConfigIssueCode = "invalid_shape"
	IssueConflictingFields ConfigIssueCode = "conflicting_fields"
	IssueModeNotAllowed    ConfigIssueCode = "mode_not_allowed"
	IssueModelNotListed    ConfigIssueCode = "model_not_listed"
	IssueModelDisabled     ConfigIssueCode = "model_disabled"
	IssueEffortNotOffered  ConfigIssueCode = "effort_not_offered"
	IssueOptionNotOffered  ConfigIssueCode = "option_not_offered"
	IssueSecretMissing     ConfigIssueCode = "secret_missing"
	IssueUnknownField      ConfigIssueCode = "unknown_field"
)

// ConfigIssue reports a single validation failure on a named config field.
type ConfigIssue struct {
	Field string          `json:"field"`
	Code  ConfigIssueCode `json:"code"`
}

// ValidationMode distinguishes fresh agent creation from editing stored config.
type ValidationMode string

const (
	ValidationCreate ValidationMode = "create"
	ValidationEdit   ValidationMode = "edit"
)

// ValidationContext supplies model listing and prior stored values (on edit) to ValidateConfigForm.
type ValidationContext struct {
	Mode   ValidationMode
	Stored FormValues
	Models ModelListing
}

// ValidateConfigForm validates submitted FormValues against a RuntimeConfigForm and ValidationContext,
// preserving unchanged stored model presets and efforts across transient listing changes on edit.
func ValidateConfigForm(form RuntimeConfigForm, values FormValues, ctx ValidationContext) []ConfigIssue {
	var issues []ConfigIssue
	for id := range values {
		if !slices.ContainsFunc(form.Fields, func(f ConfigField) bool { return f.ID == id }) {
			issues = append(issues, ConfigIssue{Field: id, Code: IssueUnknownField})
		}
	}
	slices.SortFunc(issues, func(a, b ConfigIssue) int { return strings.Compare(a.Field, b.Field) })

	active := activeFormFields(form, func(id string) (string, bool) {
		v, ok := values[id]
		if !ok || v.Text == nil || v.Invalid {
			return "", false
		}
		return *v.Text, true
	})

	suppliedKinds := make(map[FieldKind]bool)
	for _, f := range active {
		if (f.Kind == FieldModel || f.Kind == FieldEffort) && !values[f.ID].isEmpty() {
			if suppliedKinds[f.Kind] {
				issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueConflictingFields})
			}
			suppliedKinds[f.Kind] = true
		}
	}

	models := ctx.Models.listedModels()
	var stored FormValues
	if ctx.Mode == ValidationEdit {
		stored = maps.Clone(ctx.Stored)
	}

	for _, f := range active {
		if code := validateOneField(f, values[f.ID], values, models, stored, ctx.Mode); code != "" {
			issues = append(issues, ConfigIssue{Field: f.ID, Code: code})
		}
	}
	return issues
}

// FormValuesToSessionOptions maps host-resolved LaunchValues to core.SessionOptions,
// returning any launch-time validation issues without mutating SessionOptions on failure.
func FormValuesToSessionOptions(form RuntimeConfigForm, values LaunchValues) (core.SessionOptions, []ConfigIssue) {
	var issues []ConfigIssue
	for id := range values {
		if !slices.ContainsFunc(form.Fields, func(f ConfigField) bool { return f.ID == id }) {
			issues = append(issues, ConfigIssue{Field: id, Code: IssueUnknownField})
		}
	}
	slices.SortFunc(issues, func(a, b ConfigIssue) int { return strings.Compare(a.Field, b.Field) })

	active := activeFormFields(form, func(id string) (string, bool) {
		v, ok := values[id]
		if !ok || v.Text == nil || v.Invalid {
			return "", false
		}
		return *v.Text, true
	})

	suppliedKinds := make(map[FieldKind]bool)
	for _, f := range active {
		if (f.Kind == FieldModel || f.Kind == FieldEffort) && !values[f.ID].isEmpty() {
			if suppliedKinds[f.Kind] {
				issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueConflictingFields})
			}
			suppliedKinds[f.Kind] = true
		}
	}

	var opts core.SessionOptions
	for _, f := range active {
		v := values[f.ID]
		switch f.Kind {
		case FieldSecret:
			if v.Invalid || (v.Model != nil || v.Text != nil || v.Boolean != nil) {
				issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueInvalidShape})
				continue
			}
			if f.Required && (v.Secret == nil || !v.Secret.Present || strings.TrimSpace(v.Secret.Value) == "") {
				issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueSecretMissing})
			}
		case FieldModel:
			if v.isEmpty() {
				if f.Required {
					issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueRequired})
				}
				continue
			}
			m, ok := normalizeModelValue(v.Model, v.Invalid || v.Secret != nil || v.Text != nil || v.Boolean != nil)
			if !ok {
				issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueInvalidShape})
				continue
			}
			allowed := f.LaunchModes
			if len(allowed) == 0 {
				allowed = f.Modes
			}
			if !slices.Contains(allowed, m.Kind) {
				issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueModeNotAllowed})
				continue
			}
			switch m.Kind {
			case ModelModePreset:
				modelID := m.ID
				opts.Model = &modelID
			case ModelModeCustom:
				modelName := m.Name
				opts.Model = &modelName
			}
		case FieldEffort:
			if v.isEmpty() {
				if f.Required {
					issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueRequired})
				}
				continue
			}
			if v.Invalid || v.Text == nil || v.Model != nil || v.Secret != nil || v.Boolean != nil {
				issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueInvalidShape})
				continue
			}
			effort := *v.Text
			opts.Effort = &effort
		default:
			if v.isEmpty() {
				if f.Required {
					issues = append(issues, ConfigIssue{Field: f.ID, Code: IssueRequired})
				}
				continue
			}
			if code := checkScalarShape(f, v.Text, v.Boolean, v.Invalid || v.Model != nil || v.Secret != nil); code != "" {
				issues = append(issues, ConfigIssue{Field: f.ID, Code: code})
			}
		}
	}
	if len(issues) > 0 {
		return core.SessionOptions{}, issues
	}
	return opts, nil
}

func activeFormFields(form RuntimeConfigForm, stringValue func(id string) (string, bool)) []ConfigField {
	byID := make(map[string]ConfigField, len(form.Fields))
	for _, f := range form.Fields {
		byID[f.ID] = f
	}
	var out []ConfigField
	for _, f := range form.Fields {
		seen := make(map[string]bool)
		parent := f.VisibleWhen
		visible := true
		for parent != nil {
			ctrl, ok := byID[parent.Field]
			val, hasStr := stringValue(parent.Field)
			if !ok || seen[parent.Field] || !hasStr || !slices.Contains(parent.In, val) {
				visible = false
				break
			}
			seen[parent.Field] = true
			parent = ctrl.VisibleWhen
		}
		if visible {
			out = append(out, f)
		}
	}
	return out
}

func normalizeModelValue(m *ModelValue, badUnion bool) (ModelValue, bool) {
	if badUnion || m == nil {
		return ModelValue{}, false
	}
	switch m.Kind {
	case ModelModeInherit:
		return ModelValue{Kind: ModelModeInherit}, true
	case ModelModePreset:
		if strings.TrimSpace(m.ID) != "" {
			return ModelValue{Kind: ModelModePreset, ID: m.ID}, true
		}
	case ModelModeCustom:
		if strings.TrimSpace(m.Name) != "" {
			return ModelValue{Kind: ModelModeCustom, Name: m.Name}, true
		}
	}
	return ModelValue{}, false
}

func sameModelValue(a, b FormValue) bool {
	ma, oka := normalizeModelValue(a.Model, a.Invalid || a.Secret != nil || a.Text != nil || a.Boolean != nil)
	mb, okb := normalizeModelValue(b.Model, b.Invalid || b.Secret != nil || b.Text != nil || b.Boolean != nil)
	return oka && okb && ma == mb
}

func runningModelEntry(val FormValue, models []core.ModelInfo) *core.ModelInfo {
	if m, ok := normalizeModelValue(val.Model, val.Invalid); ok {
		switch m.Kind {
		case ModelModePreset:
			for i := range models {
				if models[i].ID == m.ID {
					return &models[i]
				}
			}
			return nil
		case ModelModeCustom:
			for i := range models {
				if models[i].ID == m.Name {
					return &models[i]
				}
			}
			return nil
		case ModelModeInherit:
			for i := range models {
				if models[i].IsDefault {
					return &models[i]
				}
			}
			return nil
		}
	}
	if val.isEmpty() {
		for i := range models {
			if models[i].IsDefault {
				return &models[i]
			}
		}
	}
	return nil
}

func validateOneField(
	field ConfigField,
	val FormValue,
	all FormValues,
	models []core.ModelInfo,
	stored FormValues,
	mode ValidationMode,
) ConfigIssueCode {
	switch field.Kind {
	case FieldModel:
		if val.isEmpty() {
			if field.Required {
				return IssueRequired
			}
			return ""
		}
		m, ok := normalizeModelValue(val.Model, val.Invalid || val.Secret != nil || val.Text != nil || val.Boolean != nil)
		if !ok {
			return IssueInvalidShape
		}
		if !slices.Contains(field.Modes, m.Kind) {
			launchModes := field.LaunchModes
			if len(launchModes) == 0 {
				launchModes = field.Modes
			}
			if slices.Contains(launchModes, m.Kind) && stored != nil && sameModelValue(stored[field.ID], val) {
				return ""
			}
			return IssueModeNotAllowed
		}
		if m.Kind != ModelModePreset {
			return ""
		}
		var found *core.ModelInfo
		for i := range models {
			if models[i].ID == m.ID {
				found = &models[i]
				break
			}
		}
		if found != nil && found.DisabledReason == nil {
			return ""
		}
		if stored != nil && sameModelValue(stored[field.ID], val) {
			return ""
		}
		if found == nil {
			return IssueModelNotListed
		}
		return IssueModelDisabled

	case FieldEffort:
		if val.isEmpty() {
			if field.Required {
				return IssueRequired
			}
			return ""
		}
		if val.Invalid || val.Text == nil || val.Model != nil || val.Secret != nil || val.Boolean != nil {
			return IssueInvalidShape
		}
		effort := *val.Text
		if entry := runningModelEntry(all[field.ModelField], models); entry != nil && slices.Contains(entry.EffortLevels, effort) {
			return ""
		}
		if stored != nil {
			storedEffort := stored[field.ID]
			storedModel := stored[field.ModelField]
			curModel := all[field.ModelField]
			modelUnchanged := sameModelValue(storedModel, curModel) || (storedModel.isEmpty() && curModel.isEmpty())
			if !storedEffort.Invalid && storedEffort.Text != nil && *storedEffort.Text == effort && modelUnchanged {
				return ""
			}
		}
		return IssueEffortNotOffered

	case FieldSecret:
		creating := mode == ValidationCreate
		if !val.Invalid && val.Model == nil && val.Secret == nil && val.Text == nil && val.Boolean == nil {
			if field.Required && creating {
				return IssueRequired
			}
			return ""
		}
		if val.Invalid || val.Secret == nil || val.Model != nil || val.Text != nil || val.Boolean != nil {
			return IssueInvalidShape
		}
		switch val.Secret.Kind {
		case SecretSet:
			if val.Secret.Value == "" {
				return IssueInvalidShape
			}
			return ""
		case SecretKeep:
			if !field.Required || !creating {
				return ""
			}
			return IssueRequired
		case SecretUnset, SecretClear:
			if !field.Required {
				return ""
			}
			return IssueRequired
		default:
			return IssueInvalidShape
		}

	default:
		if val.isEmpty() {
			if field.Required {
				return IssueRequired
			}
			return ""
		}
		return checkScalarShape(field, val.Text, val.Boolean, val.Invalid || val.Model != nil || val.Secret != nil)
	}
}

func checkScalarShape(field ConfigField, text *string, boolean *bool, hasNonScalar bool) ConfigIssueCode {
	if hasNonScalar {
		return IssueInvalidShape
	}
	if field.Kind == FieldBoolean {
		if boolean == nil || text != nil {
			return IssueInvalidShape
		}
		return ""
	}
	if text == nil || boolean != nil {
		return IssueInvalidShape
	}
	if field.Kind == FieldSelect && !slices.ContainsFunc(field.Options, func(o SelectOption) bool { return o.Value == *text }) {
		return IssueOptionNotOffered
	}
	if field.Kind == FieldText && field.Format == "url" {
		u, err := url.Parse(*text)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return IssueInvalidShape
		}
	}
	return ""
}
