// Package featureflags provides explicit, typed feature switches backed by
// in-memory or local JSON file storage. It uses only the Go standard library
// and holds zero package-level mutable state.
package featureflags

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"reflect"
	"strings"
)

// GlobalScopeKey is the canonical storage scope key for application-wide flags.
const GlobalScopeKey = "__global__"

// Scope identifies an entity (user, team, workspace, machine, or global)
// that a feature flag evaluates and persists against.
type Scope interface {
	FeatureScope() string
}

// KeyOf formats a canonical scope key such as "user:usr_123".
func KeyOf(kind, id string) string {
	k := strings.TrimSpace(kind)
	v := strings.TrimSpace(id)
	if k == "" {
		return v
	}
	return k + ":" + v
}

// GlobalScope is the Scope used for application-wide flags.
type GlobalScope struct{}

// FeatureScope returns GlobalScopeKey.
func (GlobalScope) FeatureScope() string { return GlobalScopeKey }

// Definition is the non-generic metadata interface implemented by every Flag[S, V],
// used to register flags into a Registry and inspect or set them by name.
type Definition interface {
	Name() string
	resolveRaw(ctx context.Context, scope Scope) (json.RawMessage, error)
	beforeRaw(ctx context.Context, scope Scope) (json.RawMessage, bool)
	validateRaw(raw json.RawMessage) (json.RawMessage, error)
}

// Flag is a strongly-typed feature switch definition for scope S returning value V.
// V may be bool or any JSON-serializable type (a zero value represents inactive).
type Flag[S Scope, V any] struct {
	name    string
	resolve func(ctx context.Context, scope S) (V, error)
	before  func(ctx context.Context, scope S) (V, bool)
}

// Define declares a scoped feature flag. The resolve function runs once per scope
// on first evaluation and its result is persisted until changed or forgotten.
func Define[S Scope, V any](name string, resolve func(ctx context.Context, scope S) (V, error)) *Flag[S, V] {
	return &Flag[S, V]{
		name:    strings.TrimSpace(name),
		resolve: resolve,
	}
}

// DefineGlobal declares an application-wide feature flag scoped to GlobalScope.
func DefineGlobal[V any](name string, resolve func(ctx context.Context) (V, error)) *Flag[GlobalScope, V] {
	return Define(name, func(ctx context.Context, _ GlobalScope) (V, error) {
		if resolve == nil {
			var zero V
			return zero, nil
		}
		return resolve(ctx)
	})
}

// Before attaches a temporary override hook that runs before reading stored values.
// Returning (val, true) immediately decides the check without mutating stored state;
// returning (_, false) falls through to the persisted value / resolver.
func (f *Flag[S, V]) Before(hook func(ctx context.Context, scope S) (val V, override bool)) *Flag[S, V] {
	if f == nil {
		return nil
	}
	cp := *f
	cp.before = hook
	return &cp
}

// Name returns the stable stored name of the flag.
func (f *Flag[S, V]) Name() string {
	if f == nil {
		return ""
	}
	return f.name
}

func (f *Flag[S, V]) castScope(scope Scope) (S, bool) {
	var zero S
	if scope == nil {
		return zero, false
	}
	typed, ok := scope.(S)
	return typed, ok
}

func (f *Flag[S, V]) resolveRaw(ctx context.Context, scope Scope) (json.RawMessage, error) {
	typed, ok := f.castScope(scope)
	if !ok {
		return nil, fmt.Errorf("featureflags: scope %T does not match flag %q", scope, f.name)
	}
	var val V
	if f.resolve != nil {
		var err error
		val, err = f.resolve(ctx, typed)
		if err != nil {
			return nil, err
		}
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, fmt.Errorf("featureflags: marshal %q: %w", f.name, err)
	}
	return raw, nil
}

func (f *Flag[S, V]) beforeRaw(ctx context.Context, scope Scope) (json.RawMessage, bool) {
	if f.before == nil {
		return nil, false
	}
	typed, ok := f.castScope(scope)
	if !ok {
		return nil, false
	}
	val, override := f.before(ctx, typed)
	if !override {
		return nil, false
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, false
	}
	return raw, true
}

func (f *Flag[S, V]) validateRaw(raw json.RawMessage) (json.RawMessage, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, errors.New("featureflags: empty JSON value")
	}
	var val V
	if err := json.Unmarshal(raw, &val); err != nil {
		return nil, fmt.Errorf("featureflags: invalid value for %q: %w", f.name, err)
	}
	canonical, err := json.Marshal(val)
	if err != nil {
		return nil, fmt.Errorf("featureflags: marshal %q: %w", f.name, err)
	}
	return canonical, nil
}

func isZeroValue[V any](v V) bool {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return true
	}
	return rv.IsZero()
}

// RolloutPercent returns true deterministically for pct% (0..100) of scopeKeys.
// Bucketing is monotonic: increasing pct from 10 to 30 keeps all prior 10% scopes enabled.
func RolloutPercent(scopeKey, salt string, pct int) bool {
	if pct <= 0 {
		return false
	}
	if pct >= 100 {
		return true
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(salt))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(scopeKey))
	return int(h.Sum64()%100) < pct
}
