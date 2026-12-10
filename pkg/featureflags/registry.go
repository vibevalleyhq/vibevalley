package featureflags

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

var (
	// ErrUnknownFlag is returned when evaluating or mutating a flag not registered in the Registry.
	ErrUnknownFlag = errors.New("featureflags: flag is not registered")
	// ErrDuplicateFlag is returned by New when two Definitions share the same stored name.
	ErrDuplicateFlag = errors.New("featureflags: duplicate flag name")
)

// Registry is an explicit, immutable-schema feature flag evaluator backed by a Store.
// Construct one at startup (or per test) and inject it via explicit Deps structs.
type Registry struct {
	store Store
	defs  map[string]Definition
	order []string
}

// New constructs a Registry from store and defs, rejecting empty or duplicate flag names.
func New(store Store, defs ...Definition) (*Registry, error) {
	if store == nil {
		store = NewMemoryStore()
	}
	reg := &Registry{
		store: store,
		defs:  make(map[string]Definition, len(defs)),
		order: make([]string, 0, len(defs)),
	}
	for _, d := range defs {
		if d == nil {
			continue
		}
		name := d.Name()
		if name == "" {
			return nil, errors.New("featureflags: flag name cannot be empty")
		}
		if _, exists := reg.defs[name]; exists {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateFlag, name)
		}
		reg.defs[name] = d
		reg.order = append(reg.order, name)
	}
	return reg, nil
}

// NewMemory creates a Registry backed by an isolated in-memory Store.
func NewMemory(defs ...Definition) (*Registry, error) {
	return New(NewMemoryStore(), defs...)
}

// NewJSONFile creates a Registry backed by an atomic local JSON file at path.
func NewJSONFile(path string, defs ...Definition) (*Registry, error) {
	st, err := OpenJSONFileStore(path)
	if err != nil {
		return nil, err
	}
	return New(st, defs...)
}

// Find looks up a registered flag Definition by its stored name.
func (r *Registry) Find(name string) (Definition, bool) {
	if r == nil {
		return nil, false
	}
	d, ok := r.defs[name]
	return d, ok
}

// Names returns all registered flag names in registration order.
func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	return slices.Clone(r.order)
}

func (r *Registry) requireRegistered(name string) (Definition, error) {
	if r == nil {
		return nil, errors.New("featureflags: nil registry")
	}
	d, ok := r.defs[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownFlag, name)
	}
	return d, nil
}

func scopeKeyOf(scope Scope) (string, error) {
	if scope == nil {
		return "", errors.New("featureflags: nil scope")
	}
	key := scope.FeatureScope()
	if key == "" {
		return "", errors.New("featureflags: empty scope key")
	}
	return key, nil
}

// Value evaluates flag for scope, honoring Before hooks first and sticking first-time
// resolved values into r's Store.
func Value[S Scope, V any](ctx context.Context, r *Registry, scope S, flag *Flag[S, V]) (V, error) {
	var zero V
	if flag == nil {
		return zero, errors.New("featureflags: nil flag")
	}
	if _, err := r.requireRegistered(flag.Name()); err != nil {
		return zero, err
	}
	scopeKey, err := scopeKeyOf(scope)
	if err != nil {
		return zero, err
	}

	if flag.before != nil {
		if val, override := flag.before(ctx, scope); override {
			return val, nil
		}
	}

	raw, ok, err := r.store.Get(ctx, flag.Name(), scopeKey)
	if err != nil {
		return zero, err
	}
	if !ok {
		var resolved V
		if flag.resolve != nil {
			resolved, err = flag.resolve(ctx, scope)
			if err != nil {
				return zero, err
			}
		}
		encoded, err := json.Marshal(resolved)
		if err != nil {
			return zero, fmt.Errorf("featureflags: marshal %q: %w", flag.Name(), err)
		}
		raw, err = r.store.SetIfAbsent(ctx, flag.Name(), scopeKey, encoded)
		if err != nil {
			return zero, err
		}
	}

	var out V
	if err := json.Unmarshal(raw, &out); err != nil {
		return zero, fmt.Errorf("featureflags: unmarshal %q: %w", flag.Name(), err)
	}
	return out, nil
}

// Active reports whether flag resolves to a non-zero value for scope.
func Active[S Scope, V any](ctx context.Context, r *Registry, scope S, flag *Flag[S, V]) (bool, error) {
	val, err := Value(ctx, r, scope, flag)
	if err != nil {
		return false, err
	}
	return !isZeroValue(val), nil
}

// GlobalValue evaluates an application-wide flag.
func GlobalValue[V any](ctx context.Context, r *Registry, flag *Flag[GlobalScope, V]) (V, error) {
	return Value(ctx, r, GlobalScope{}, flag)
}

// GlobalActive reports whether an application-wide flag is active (non-zero).
func GlobalActive[V any](ctx context.Context, r *Registry, flag *Flag[GlobalScope, V]) (bool, error) {
	return Active(ctx, r, GlobalScope{}, flag)
}

// Activate stores true for a boolean flag under scope.
func Activate[S Scope](ctx context.Context, r *Registry, scope S, flag *Flag[S, bool]) error {
	return ActivateWith(ctx, r, scope, flag, true)
}

// ActivateWith stores an explicit typed value for flag under scope.
func ActivateWith[S Scope, V any](ctx context.Context, r *Registry, scope S, flag *Flag[S, V], val V) error {
	if flag == nil {
		return errors.New("featureflags: nil flag")
	}
	if _, err := r.requireRegistered(flag.Name()); err != nil {
		return err
	}
	scopeKey, err := scopeKeyOf(scope)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return fmt.Errorf("featureflags: marshal %q: %w", flag.Name(), err)
	}
	return r.store.Set(ctx, flag.Name(), scopeKey, raw)
}

// Deactivate stores the zero value of V (false for bool, "" for string) for flag under scope.
func Deactivate[S Scope, V any](ctx context.Context, r *Registry, scope S, flag *Flag[S, V]) error {
	var zero V
	return ActivateWith(ctx, r, scope, flag, zero)
}

// Forget removes the stored value for (flag, scope) so the next check re-runs its resolver.
func Forget[S Scope, V any](ctx context.Context, r *Registry, scope S, flag *Flag[S, V]) error {
	if flag == nil {
		return errors.New("featureflags: nil flag")
	}
	if _, err := r.requireRegistered(flag.Name()); err != nil {
		return err
	}
	scopeKey, err := scopeKeyOf(scope)
	if err != nil {
		return err
	}
	return r.store.Delete(ctx, flag.Name(), scopeKey)
}

// SetRaw validates and stores an untyped JSON value by flag name and scope key (e.g. from DevTools/CLI).
func (r *Registry) SetRaw(ctx context.Context, name, scopeKey string, raw json.RawMessage) error {
	def, err := r.requireRegistered(name)
	if err != nil {
		return err
	}
	if scopeKey == "" {
		return errors.New("featureflags: empty scope key")
	}
	canonical, err := def.validateRaw(raw)
	if err != nil {
		return err
	}
	return r.store.Set(ctx, name, scopeKey, canonical)
}

// ForgetRaw deletes a stored value by flag name and scope key.
func (r *Registry) ForgetRaw(ctx context.Context, name, scopeKey string) error {
	if _, err := r.requireRegistered(name); err != nil {
		return err
	}
	if scopeKey == "" {
		return errors.New("featureflags: empty scope key")
	}
	return r.store.Delete(ctx, name, scopeKey)
}

// Snapshot evaluates every registered flag compatible with scope and returns their JSON values.
// Flags defined for a different Scope type are skipped cleanly.
func (r *Registry) Snapshot(ctx context.Context, scope Scope) (map[string]json.RawMessage, error) {
	if r == nil {
		return nil, errors.New("featureflags: nil registry")
	}
	scopeKey, err := scopeKeyOf(scope)
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(r.order))
	for _, name := range r.order {
		def := r.defs[name]
		if raw, override := def.beforeRaw(ctx, scope); override {
			out[name] = raw
			continue
		}
		raw, ok, err := r.store.Get(ctx, name, scopeKey)
		if err != nil {
			return nil, err
		}
		if !ok {
			resolved, err := def.resolveRaw(ctx, scope)
			if err != nil {
				continue
			}
			raw, err = r.store.SetIfAbsent(ctx, name, scopeKey, resolved)
			if err != nil {
				return nil, err
			}
		}
		out[name] = raw
	}
	return out, nil
}

// Purge clears stored values for the named flags (or all stored flags when names is empty).
func (r *Registry) Purge(ctx context.Context, names ...string) error {
	if r == nil {
		return errors.New("featureflags: nil registry")
	}
	return r.store.Purge(ctx, names)
}

// PurgeUndefined removes stored entries for flags that are no longer registered in r.
func (r *Registry) PurgeUndefined(ctx context.Context) error {
	if r == nil {
		return errors.New("featureflags: nil registry")
	}
	return r.store.PurgeExcept(ctx, r.order)
}
