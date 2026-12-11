package js

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
)

// SplitMix64 implements the exact deterministic PRNG used in v/agent codemode.
type SplitMix64 struct {
	mu    sync.Mutex
	state uint64
}

// NewSplitMix64 creates a deterministic PRNG from seed (0 defaults to golden ratio constant).
func NewSplitMix64(seed uint64) *SplitMix64 {
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	return &SplitMix64{state: seed}
}

// Float64 returns a deterministic pseudo-random float64 in [0, 1).
func (r *SplitMix64) Float64() float64 {
	r.mu.Lock()
	r.state += 0x9e3779b97f4a7c15
	v := r.state
	r.mu.Unlock()
	v = (v ^ (v >> 30)) * 0xbf58476d1ce4e5b9
	v = (v ^ (v >> 27)) * 0x94d049bb133111eb
	return float64((v^(v>>31))>>11) / float64(uint64(1)<<53)
}

// DeterministicConfig makes Date and Math.random deterministic inside a Sandbox.
type DeterministicConfig struct {
	StartTimeMs int64
	Seed        uint64
	// NowFunc overrides the virtual clock in milliseconds when non-nil.
	NowFunc func() int64
	// RandFunc overrides Math.random when non-nil.
	RandFunc func() float64
}

// Options configures a new isolated Sandbox realm.
type Options struct {
	Limits        Limits
	Deterministic *DeterministicConfig
	// DisableAllocationGuards skips installing JS-level string/array/TypedArray
	// allocation guards (false by default).
	DisableAllocationGuards bool
}

// ToolHandler handles a JSON-encoded tool invocation from sandboxed JS.
type ToolHandler func(ctx context.Context, args json.RawMessage) (json.RawMessage, error)

// Sandbox is an isolated, capability-based pure-Go JS VM backed by moejs.
// A Sandbox is NOT safe for concurrent evaluation from multiple goroutines;
// create one Sandbox per isolated evaluation or synchronize externally.
type Sandbox struct {
	rt            *moejs.Runtime
	limits        Limits
	memoryCharged atomic.Int64
	steps         atomic.Int64

	ctxMu     sync.RWMutex
	activeCtx context.Context
}

const deterministicBootstrapJS = `
(function(nowFn, randFn) {
  Math.random = function() { return randFn(); };
  const OrigDate = Date;
  const DetDate = new Proxy(OrigDate, {
    construct: function(target, args, newTarget) {
      if (args.length === 0) {
        return Reflect.construct(target, [nowFn()], newTarget);
      }
      return Reflect.construct(target, args, newTarget);
    },
    apply: function(target, thisArg, args) {
      return new OrigDate(nowFn()).toString();
    }
  });
  DetDate.now = function() { return nowFn(); };
  DetDate.UTC = OrigDate.UTC;
  DetDate.parse = OrigDate.parse;
  globalThis.Date = DetDate;
})
`

const sandboxHardeningJS = `
(function(chargeFn, failFn, maxString, maxMemory) {
  const define = Object.defineProperty;
  const apply = Reflect.apply;
  const construct = Reflect.construct;

  const blocked = [
    "fs", "fetch", "XMLHttpRequest", "WebSocket", "process", "env",
    "require", "window", "document", "os", "std", "global"
  ];
  for (let i = 0; i < blocked.length; i++) {
    try { delete globalThis[blocked[i]]; } catch (_) {}
  }

  function charge(n) {
    if (n > 0) {
      chargeFn(n);
    }
  }

  function checked(val) {
    if (typeof val === "string") {
      if (val.length > maxString) {
        failFn("script quota exceeded: string length");
      }
      charge(val.length);
    }
    return val;
  }

  function guardProto(proto, name, check) {
    const orig = proto[name];
    if (typeof orig !== "function") return;
    define(proto, name, {
      value: function() {
        check(this, arguments);
        return checked(apply(orig, this, arguments));
      },
      writable: false,
      configurable: false
    });
  }

  guardProto(String.prototype, "repeat", function(s, a) {
    const count = Number(a[0]);
    if (count < 0 || !isFinite(count) || String(s).length * count > maxString) {
      failFn("script quota exceeded: repeat");
    }
  });
  guardProto(String.prototype, "padStart", function(_s, a) {
    if (Number(a[0]) > maxString) failFn("script quota exceeded: pad");
  });
  guardProto(String.prototype, "padEnd", function(_s, a) {
    if (Number(a[0]) > maxString) failFn("script quota exceeded: pad");
  });
  guardProto(String.prototype, "concat", function(s, a) {
    let total = String(s).length;
    for (let i = 0; i < a.length; i++) total += String(a[i]).length;
    if (total > maxString) failFn("script quota exceeded: concat");
  });
  guardProto(Array.prototype, "join", function(a, args) {
    const sep = args.length === 0 || args[0] === undefined ? "," : String(args[0]);
    if (a.length > 1 && (a.length - 1) * sep.length > maxString) {
      failFn("script quota exceeded: join");
    }
  });
  guardProto(Array.prototype, "fill", function(a) {
    charge(a.length * 16);
  });
  ["push", "unshift", "splice"].forEach(function(op) {
    guardProto(Array.prototype, op, function(_a, args) {
      charge(16 * (args.length + 1));
    });
  });

  function guardCtor(name, before) {
    const orig = globalThis[name];
    if (typeof orig !== "function") return;
    const proxy = new Proxy(orig, {
      construct: function(target, args, newTarget) {
        before(args);
        return construct(target, args, newTarget);
      },
      apply: function(target, receiver, args) {
        before(args);
        return apply(target, receiver, args);
      }
    });
    globalThis[name] = proxy;
    define(orig.prototype, "constructor", { value: proxy, writable: false, configurable: false });
  }

  guardCtor("Array", function(a) {
    if (a.length === 1 && typeof a[0] === "number" && a[0] > 0) {
      charge(a[0] * 16);
    } else if (a.length > 1) {
      charge(a.length * 16);
    }
  });
  guardCtor("ArrayBuffer", function(a) {
    const n = Number(a[0] || 0);
    if (n > 0) charge(n);
  });
  ["slice", "resize", "transfer", "transferToFixedLength"].forEach(function(name) {
    if (typeof ArrayBuffer !== "undefined" && typeof ArrayBuffer.prototype[name] === "function") {
      guardProto(ArrayBuffer.prototype, name, function(buf, args) {
        let req = buf.byteLength;
        if (name === "slice") {
          const start = Number(args[0] || 0);
          const end = args[1] === undefined ? buf.byteLength : Number(args[1]);
          req = Math.max(0, end - start);
        } else if (args[0] !== undefined) {
          req = Number(args[0]);
        }
        if (req > 0) charge(req);
      });
    }
  });

  const typedArrays = [
    "Int8Array", "Uint8Array", "Uint8ClampedArray",
    "Int16Array", "Uint16Array", "Int32Array", "Uint32Array",
    "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array"
  ];
  for (let i = 0; i < typedArrays.length; i++) {
    const name = typedArrays[i];
    const ctor = globalThis[name];
    if (ctor && ctor.BYTES_PER_ELEMENT) {
      const elemSize = ctor.BYTES_PER_ELEMENT;
      guardCtor(name, function(a) {
        const data = a[0];
        if (typeof data === "number") {
          charge(elemSize * data);
        } else if (data != null && !(data instanceof ArrayBuffer)) {
          charge(elemSize * Number(data.length || 0));
        }
      });
    }
  }
})
`

var (
	detBootstrapOnce    sync.Once
	detBootstrapScript  *moejs.Script
	detBootstrapErr     error
	hardeningOnce       sync.Once
	hardeningScript     *moejs.Script
	hardeningErr        error
)

func getDetBootstrapScript() (*moejs.Script, error) {
	detBootstrapOnce.Do(func() {
		detBootstrapScript, detBootstrapErr = moejs.CompileScript("deterministic.js", deterministicBootstrapJS)
	})
	return detBootstrapScript, detBootstrapErr
}

func getHardeningScript() (*moejs.Script, error) {
	hardeningOnce.Do(func() {
		hardeningScript, hardeningErr = moejs.CompileScript("hardening.js", sandboxHardeningJS)
	})
	return hardeningScript, hardeningErr
}

// New creates a fresh isolated JS sandbox with limits, zero ambient I/O, and
// optional deterministic clock/PRNG.
func New(opts Options) (*Sandbox, error) {
	lim := opts.Limits.Normalize()
	// Give bootstrap + engine baseline a small headroom above MaxMemoryBytes so
	// small test quotas (e.g. 64 KiB) still boot while enforcing real limits.
	engineMemLimit := int64(lim.MaxMemoryBytes)
	if engineMemLimit > 0 && engineMemLimit < 8<<20 {
		engineMemLimit = 8 << 20
	}
	rt := moejs.NewRuntime(moejs.Options{
		MutableIntrinsics: true,
		TimeZone:          time.UTC,
		MaxDynamicSource:  lim.MaxSourceBytes,
		MemoryLimit:       engineMemLimit,
	})

	sb := &Sandbox{
		rt:     rt,
		limits: lim,
	}

	if opts.Deterministic != nil {
		if err := sb.installDeterministic(opts.Deterministic); err != nil {
			return nil, err
		}
	}
	if !opts.DisableAllocationGuards {
		if err := sb.installAllocationGuards(); err != nil {
			return nil, err
		}
	}
	rt.ResetAllocation()
	return sb, nil
}

func (s *Sandbox) installDeterministic(cfg *DeterministicConfig) error {
	nowFn := cfg.NowFunc
	if nowFn == nil {
		fixed := cfg.StartTimeMs
		nowFn = func() int64 { return fixed }
	}
	randFn := cfg.RandFunc
	if randFn == nil {
		rng := NewSplitMix64(cfg.Seed)
		randFn = rng.Float64
	}
	sc, err := getDetBootstrapScript()
	if err != nil {
		return classifyError(err)
	}
	fnVal, err := s.rt.RunScript(sc)
	if err != nil {
		return classifyError(err)
	}
	nowJS := s.rt.Function("now", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
		return moejs.Number(float64(nowFn())), nil
	})
	randJS := s.rt.Function("random", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
		return moejs.Number(randFn()), nil
	})
	if _, err := s.rt.CallFunction(fnVal, moejs.Undefined(), nowJS, randJS); err != nil {
		return classifyError(err)
	}
	return nil
}

func (s *Sandbox) installAllocationGuards() error {
	sc, err := getHardeningScript()
	if err != nil {
		return classifyError(err)
	}
	initVal, err := s.rt.RunScript(sc)
	if err != nil {
		return classifyError(err)
	}
	chargeJS := s.rt.Function("charge", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		n := int64(moejs.Arg(args, 0).AsNumber())
		if n <= 0 {
			return moejs.Undefined(), nil
		}
		total := s.memoryCharged.Add(n)
		if total > int64(s.limits.MaxMemoryBytes) {
			msg := fmt.Sprintf("script quota exceeded: memory limit (%d bytes)", s.limits.MaxMemoryBytes)
			s.rt.Interrupt(interruptSignal{kind: ErrMemoryLimit, msg: msg})
			return moejs.Undefined(), &Error{Kind: ErrMemoryLimit, Message: msg}
		}
		return moejs.Undefined(), nil
	})
	failJS := s.rt.Function("fail", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		msg := moejs.Arg(args, 0).String()
		kind := ErrQuotaExceeded
		if strings.Contains(strings.ToLower(msg), "memory") {
			kind = ErrMemoryLimit
		}
		s.rt.Interrupt(interruptSignal{kind: kind, msg: msg})
		return moejs.Undefined(), &Error{Kind: kind, Message: msg}
	})
	_, err = s.rt.CallFunction(
		initVal,
		moejs.Undefined(),
		chargeJS,
		failJS,
		moejs.Int(int64(s.limits.MaxStringBytes)),
		moejs.Int(int64(s.limits.MaxMemoryBytes)),
	)
	if err != nil {
		return classifyError(err)
	}
	return nil
}

// Limits returns the normalized resource limits configured for this Sandbox.
func (s *Sandbox) Limits() Limits { return s.limits }

// Runtime returns the underlying moejs.Runtime for advanced integrations.
// Callers executing scripts directly on Runtime should execute inside Sandbox.Run.
func (s *Sandbox) Runtime() *moejs.Runtime { return s.rt }

// MemoryCharged returns the cumulative allocation bytes charged by JS guards.
func (s *Sandbox) MemoryCharged() int64 { return s.memoryCharged.Load() }

// Steps returns the step counter incremented via Tick().
func (s *Sandbox) Steps() int64 { return s.steps.Load() }

// Tick increments the step counter and enforces Limits.MaxSteps if > 0.
func (s *Sandbox) Tick() error {
	n := s.steps.Add(1)
	if s.limits.MaxSteps > 0 && n > int64(s.limits.MaxSteps) {
		msg := "step quota exceeded"
		s.rt.Interrupt(interruptSignal{kind: ErrStepQuota, msg: msg})
		return &Error{Kind: ErrStepQuota, Message: msg}
	}
	return nil
}

// Interrupt preemptively halts execution of the VM with a typed error.
func (s *Sandbox) Interrupt(kind ErrorKind, msg string) {
	s.rt.Interrupt(interruptSignal{kind: kind, msg: msg})
}

func (s *Sandbox) currentContext() context.Context {
	s.ctxMu.RLock()
	ctx := s.activeCtx
	s.ctxMu.RUnlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// SetGlobal binds a Go value or function as a global identifier in the realm.
func (s *Sandbox) SetGlobal(name string, value any) error {
	v, err := s.toValue(name, value)
	if err != nil {
		return err
	}
	if err := s.rt.SetGlobal(name, v); err != nil {
		return classifyError(err)
	}
	return nil
}

// SetGlobalJSON parses raw JSON inside the JS realm and binds it to global name.
func (s *Sandbox) SetGlobalJSON(name string, raw json.RawMessage) error {
	val, err := s.parseJSON(raw)
	if err != nil {
		return err
	}
	return s.SetGlobal(name, val)
}

// BindFunc binds a Go function (moejs.NativeFunc or standard Go func) to a global JS identifier.
func (s *Sandbox) BindFunc(name string, fn any) error {
	return s.SetGlobal(name, fn)
}

// BindTool binds a typed JSON ToolHandler as a global synchronous JS function.
func (s *Sandbox) BindTool(name string, handler ToolHandler) error {
	return s.SetGlobal(name, s.wrapToolHandler(name, handler))
}

func (s *Sandbox) wrapToolHandler(name string, handler ToolHandler) moejs.Value {
	return s.rt.Function(name, 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		ctx := s.currentContext()
		var rawArgs json.RawMessage
		if len(args) == 0 || args[0].IsUndefined() || args[0].IsNull() {
			rawArgs = json.RawMessage("null")
		} else {
			encoded, err := s.stringifyValue(args[0], s.limits.MaxOutputBytes)
			if err != nil {
				return moejs.Undefined(), err
			}
			rawArgs = encoded
		}
		res, err := handler(ctx, rawArgs)
		if err != nil {
			return moejs.Undefined(), fmt.Errorf("tool %s: %w", name, err)
		}
		if len(res) == 0 {
			return moejs.Undefined(), nil
		}
		if len(res) > s.limits.MaxOutputBytes {
			return moejs.Undefined(), &Error{
				Kind:    ErrQuotaExceeded,
				Message: fmt.Sprintf("script quota exceeded: tool %s output exceeds %d bytes", name, s.limits.MaxOutputBytes),
			}
		}
		return s.parseJSON(res)
	})
}

func (s *Sandbox) toValue(name string, value any) (moejs.Value, error) {
	switch v := value.(type) {
	case nil:
		return moejs.Null(), nil
	case moejs.Value:
		return v, nil
	case moejs.NativeFunc:
		return s.rt.Function(name, 0, v), nil
	case func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error):
		return s.rt.Function(name, 0, v), nil
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Func {
		return s.wrapReflectFunc(name, rv), nil
	}
	v, err := s.rt.FromGo(value)
	if err != nil {
		return moejs.Undefined(), classifyError(err)
	}
	return v, nil
}

func (s *Sandbox) wrapReflectFunc(name string, fn reflect.Value) moejs.Value {
	ft := fn.Type()
	numIn := ft.NumIn()
	errType := reflect.TypeFor[error]()
	return s.rt.Function(name, numIn, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		in := make([]reflect.Value, numIn)
		for i := range numIn {
			pt := ft.In(i)
			arg := moejs.Arg(args, i)
			switch pt.Kind() {
			case reflect.String:
				if arg.IsUndefined() || arg.IsNull() {
					in[i] = reflect.ValueOf("").Convert(pt)
				} else {
					in[i] = reflect.ValueOf(arg.String()).Convert(pt)
				}
			case reflect.Float64, reflect.Float32:
				in[i] = reflect.ValueOf(arg.AsNumber()).Convert(pt)
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				in[i] = reflect.ValueOf(int64(arg.AsNumber())).Convert(pt)
			case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
				in[i] = reflect.ValueOf(uint64(arg.AsNumber())).Convert(pt)
			case reflect.Bool:
				in[i] = reflect.ValueOf(arg.AsBool()).Convert(pt)
			case reflect.Interface:
				goVal, err := s.rt.ToGo(arg)
				if err != nil {
					return moejs.Undefined(), err
				}
				if goVal == nil {
					in[i] = reflect.Zero(pt)
				} else {
					in[i] = reflect.ValueOf(goVal)
				}
			default:
				dst := reflect.New(pt)
				if !arg.IsUndefined() && !arg.IsNull() {
					if err := s.rt.Unmarshal(arg, dst.Interface()); err != nil {
						return moejs.Undefined(), err
					}
				}
				in[i] = dst.Elem()
			}
		}
		out := fn.Call(in)
		if len(out) == 0 {
			return moejs.Undefined(), nil
		}
		if ft.Out(len(out)-1).Implements(errType) {
			if !out[len(out)-1].IsNil() {
				return moejs.Undefined(), out[len(out)-1].Interface().(error)
			}
			out = out[:len(out)-1]
		}
		if len(out) == 0 {
			return moejs.Undefined(), nil
		}
		return s.toValue(name, out[0].Interface())
	})
}

type propEntry struct {
	key string
	val moejs.Value
}

// ObjectBuilder builds a JS object with typed Go values, functions, and tools.
type ObjectBuilder struct {
	sb     *Sandbox
	props  []propEntry
	frozen bool
	firstE error
}

// NewObject starts building a new JS object bound to this Sandbox.
func (s *Sandbox) NewObject() *ObjectBuilder {
	return &ObjectBuilder{sb: s}
}

func (b *ObjectBuilder) recordErr(err error) *ObjectBuilder {
	if b.firstE == nil && err != nil {
		b.firstE = classifyError(err)
	}
	return b
}

func (b *ObjectBuilder) SetString(key, val string) *ObjectBuilder {
	b.props = append(b.props, propEntry{key: key, val: moejs.String(val)})
	return b
}
func (b *ObjectBuilder) SetFloat(key string, val float64) *ObjectBuilder {
	b.props = append(b.props, propEntry{key: key, val: moejs.Number(val)})
	return b
}
func (b *ObjectBuilder) SetInt(key string, val int64) *ObjectBuilder {
	b.props = append(b.props, propEntry{key: key, val: moejs.Int(val)})
	return b
}
func (b *ObjectBuilder) SetBool(key string, val bool) *ObjectBuilder {
	b.props = append(b.props, propEntry{key: key, val: moejs.Bool(val)})
	return b
}
func (b *ObjectBuilder) SetFunc(key string, fn any) *ObjectBuilder {
	v, err := b.sb.toValue(key, fn)
	if err != nil {
		return b.recordErr(err)
	}
	b.props = append(b.props, propEntry{key: key, val: v})
	return b
}
func (b *ObjectBuilder) SetTool(key string, handler ToolHandler) *ObjectBuilder {
	b.props = append(b.props, propEntry{key: key, val: b.sb.wrapToolHandler(key, handler)})
	return b
}
func (b *ObjectBuilder) SetJSON(key string, raw json.RawMessage) *ObjectBuilder {
	if b.firstE != nil {
		return b
	}
	val, err := b.sb.parseJSON(raw)
	if err != nil {
		return b.recordErr(err)
	}
	b.props = append(b.props, propEntry{key: key, val: val})
	return b
}
func (b *ObjectBuilder) SetObject(key string, child *ObjectBuilder) *ObjectBuilder {
	if child == nil {
		b.props = append(b.props, propEntry{key: key, val: moejs.Null()})
		return b
	}
	val, err := child.Value()
	if err != nil {
		return b.recordErr(err)
	}
	b.props = append(b.props, propEntry{key: key, val: val})
	return b
}
func (b *ObjectBuilder) Freeze() *ObjectBuilder { b.frozen = true; return b }

// Value materializes this ObjectBuilder as a moejs.Value.
func (b *ObjectBuilder) Value() (moejs.Value, error) {
	if b.firstE != nil {
		return moejs.Undefined(), b.firstE
	}
	val, err := b.sb.rt.ParseJSON([]byte("{}"))
	if err != nil {
		return moejs.Undefined(), classifyError(err)
	}
	obj := val.AsObject()
	realm := b.sb.rt.Realm()
	for _, pe := range b.props {
		if _, err := obj.CreateDataProperty(realm, engine.InternKey(pe.key), pe.val); err != nil {
			return moejs.Undefined(), classifyError(err)
		}
	}
	if b.frozen {
		obj.Freeze(realm)
	}
	return val, nil
}

// BindGlobal attaches this built object to a global name in the Sandbox.
func (b *ObjectBuilder) BindGlobal(name string) error {
	val, err := b.Value()
	if err != nil {
		return err
	}
	return b.sb.SetGlobal(name, val)
}

// Run executes fn against the underlying moejs.Runtime with preemptive
// wall-clock timeout and context cancellation enforcement via RunContext.
func (s *Sandbox) Run(ctx context.Context, fn func(rt *moejs.Runtime) (moejs.Value, error)) (moejs.Value, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return moejs.Undefined(), &Error{Kind: ErrCancelled, Message: "execution cancelled", Cause: err}
	}

	s.ctxMu.Lock()
	prevCtx := s.activeCtx
	s.activeCtx = ctx
	s.ctxMu.Unlock()
	defer func() {
		s.ctxMu.Lock()
		s.activeCtx = prevCtx
		s.ctxMu.Unlock()
	}()

	runCtx, cancel := context.WithTimeout(ctx, s.limits.Timeout)
	defer cancel()

	var result moejs.Value = moejs.Undefined()
	err := s.rt.RunContext(runCtx, func(rt *moejs.Runtime) error {
		v, runErr := fn(rt)
		if runErr != nil {
			return runErr
		}
		result = v
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return moejs.Undefined(), &Error{Kind: ErrCancelled, Message: "execution cancelled", Cause: err}
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			if je := classifyError(err); je.Kind == ErrStepQuota || je.Kind == ErrMemoryLimit || je.Kind == ErrQuotaExceeded {
				return moejs.Undefined(), je
			}
			return moejs.Undefined(), &Error{Kind: ErrTimeout, Message: "script timeout", Cause: err}
		}
		return moejs.Undefined(), classifyError(err)
	}
	return result, nil
}

// Eval compiles and runs source under filename inside the sandbox.
func (s *Sandbox) Eval(ctx context.Context, filename, source string) (moejs.Value, error) {
	if len(source) > s.limits.MaxSourceBytes {
		return moejs.Undefined(), &Error{
			Kind:    ErrQuotaExceeded,
			Message: fmt.Sprintf("script quota exceeded: source size (%d > %d)", len(source), s.limits.MaxSourceBytes),
		}
	}
	sc, err := moejs.CompileScript(filename, source)
	if err != nil {
		return moejs.Undefined(), classifyError(err)
	}
	return s.Run(ctx, func(rt *moejs.Runtime) (moejs.Value, error) {
		return rt.RunScript(sc)
	})
}

// EvalJSON runs source and encodes the result as JSON, enforcing MaxOutputBytes.
func (s *Sandbox) EvalJSON(ctx context.Context, filename, source string) (json.RawMessage, error) {
	val, err := s.Eval(ctx, filename, source)
	if err != nil {
		return nil, err
	}
	return s.stringifyValue(val, s.limits.MaxOutputBytes)
}

// CallJSON invokes a global JS function by name with JSON-encoded arguments and
// returns its JSON-encoded return value.
func (s *Sandbox) CallJSON(ctx context.Context, fnName string, jsonArgs ...json.RawMessage) (json.RawMessage, error) {
	val, err := s.Run(ctx, func(rt *moejs.Runtime) (moejs.Value, error) {
		target, err := rt.Get(engine.ObjectValue(rt.Realm().Global), fnName)
		if err != nil {
			return moejs.Undefined(), err
		}
		args := make([]moejs.Value, len(jsonArgs))
		for i, raw := range jsonArgs {
			v, err := s.parseJSON(raw)
			if err != nil {
				return moejs.Undefined(), err
			}
			args[i] = v
		}
		res, err := rt.CallFunction(target, moejs.Undefined(), args...)
		if errors.Is(err, moejs.ErrNotCallable) {
			return moejs.Undefined(), &Error{Kind: ErrRuntime, Message: fmt.Sprintf("global %q is not a function", fnName)}
		}
		return res, err
	})
	if err != nil {
		return nil, err
	}
	return s.stringifyValue(val, s.limits.MaxOutputBytes)
}

func (s *Sandbox) parseJSON(raw json.RawMessage) (moejs.Value, error) {
	if len(raw) == 0 {
		return moejs.Undefined(), nil
	}
	val, err := s.rt.ParseJSON(raw)
	if err != nil {
		return moejs.Undefined(), classifyError(err)
	}
	return val, nil
}

func (s *Sandbox) stringifyValue(val moejs.Value, maxBytes int) (json.RawMessage, error) {
	if val.IsUndefined() || val.IsNull() {
		return json.RawMessage("null"), nil
	}
	out, err := s.rt.AppendJSON(nil, val)
	if err != nil {
		return nil, classifyError(err)
	}
	if len(out) == 0 {
		return json.RawMessage("null"), nil
	}
	if maxBytes > 0 && len(out) > maxBytes {
		return nil, &Error{
			Kind:    ErrQuotaExceeded,
			Message: fmt.Sprintf("script quota exceeded: result size (%d > %d)", len(out), maxBytes),
		}
	}
	return json.RawMessage(out), nil
}
