package js

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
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

// Sandbox is an isolated, capability-based pure-Go JS VM backed by goja.
// A Sandbox is NOT safe for concurrent evaluation from multiple goroutines;
// create one Sandbox per isolated evaluation or synchronize externally.
type Sandbox struct {
	vm            *goja.Runtime
	limits        Limits
	memoryCharged atomic.Int64
	steps         atomic.Int64

	ctxMu     sync.RWMutex
	activeCtx context.Context
}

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

// New creates a fresh isolated JS sandbox with limits, zero ambient I/O, and
// optional deterministic clock/PRNG.
func New(opts Options) (*Sandbox, error) {
	lim := opts.Limits.Normalize()
	vm := goja.New()
	vm.SetMaxCallStackSize(lim.MaxCallStackSize)

	sb := &Sandbox{
		vm:     vm,
		limits: lim,
	}

	if opts.Deterministic != nil {
		cfg := opts.Deterministic
		nowFn := cfg.NowFunc
		if nowFn == nil {
			fixed := cfg.StartTimeMs
			nowFn = func() int64 { return fixed }
		}
		vm.SetTimeSource(func() time.Time {
			return time.UnixMilli(nowFn()).UTC()
		})
		randFn := cfg.RandFunc
		if randFn == nil {
			rng := NewSplitMix64(cfg.Seed)
			randFn = rng.Float64
		}
		vm.SetRandSource(randFn)
	}

	if !opts.DisableAllocationGuards {
		if err := sb.installAllocationGuards(); err != nil {
			return nil, err
		}
	}

	return sb, nil
}

func (s *Sandbox) installAllocationGuards() error {
	initVal, err := s.vm.RunString(sandboxHardeningJS)
	if err != nil {
		return classifyError(err)
	}
	initFn, ok := goja.AssertFunction(initVal)
	if !ok {
		return &Error{Kind: ErrRuntime, Message: "sandbox hardening bootstrap failed"}
	}

	chargeFn := func(n int64) {
		if n <= 0 {
			return
		}
		total := s.memoryCharged.Add(n)
		if total > int64(s.limits.MaxMemoryBytes) {
			msg := fmt.Sprintf("script quota exceeded: memory limit (%d bytes)", s.limits.MaxMemoryBytes)
			s.vm.Interrupt(interruptSignal{kind: ErrMemoryLimit, msg: msg})
			panic(s.vm.NewGoError(&Error{Kind: ErrMemoryLimit, Message: msg}))
		}
	}
	failFn := func(msg string) {
		kind := ErrQuotaExceeded
		if strings.Contains(strings.ToLower(msg), "memory") {
			kind = ErrMemoryLimit
		}
		s.vm.Interrupt(interruptSignal{kind: kind, msg: msg})
		panic(s.vm.NewGoError(&Error{Kind: kind, Message: msg}))
	}

	_, err = initFn(
		goja.Undefined(),
		s.vm.ToValue(chargeFn),
		s.vm.ToValue(failFn),
		s.vm.ToValue(s.limits.MaxStringBytes),
		s.vm.ToValue(s.limits.MaxMemoryBytes),
	)
	if err != nil {
		return classifyError(err)
	}
	return nil
}

// Limits returns the normalized resource limits configured for this Sandbox.
func (s *Sandbox) Limits() Limits { return s.limits }

// Runtime returns the underlying goja.Runtime for advanced integrations.
// Callers executing scripts directly on Runtime should execute inside Sandbox.Run.
func (s *Sandbox) Runtime() *goja.Runtime { return s.vm }

// MemoryCharged returns the cumulative allocation bytes charged by JS guards.
func (s *Sandbox) MemoryCharged() int64 { return s.memoryCharged.Load() }

// Steps returns the step counter incremented via Tick().
func (s *Sandbox) Steps() int64 { return s.steps.Load() }

// Tick increments the step counter and enforces Limits.MaxSteps if > 0.
func (s *Sandbox) Tick() error {
	n := s.steps.Add(1)
	if s.limits.MaxSteps > 0 && n > int64(s.limits.MaxSteps) {
		msg := "step quota exceeded"
		s.vm.Interrupt(interruptSignal{kind: ErrStepQuota, msg: msg})
		return &Error{Kind: ErrStepQuota, Message: msg}
	}
	return nil
}

// Interrupt preemptively halts execution of the VM with a typed error.
func (s *Sandbox) Interrupt(kind ErrorKind, msg string) {
	s.vm.Interrupt(interruptSignal{kind: kind, msg: msg})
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
	if err := s.vm.Set(name, value); err != nil {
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

// BindFunc binds a Go function to a global JS identifier.
func (s *Sandbox) BindFunc(name string, fn any) error {
	return s.SetGlobal(name, fn)
}

// BindTool binds a typed JSON ToolHandler as a global synchronous JS function.
// In JS: `const result = toolName(argsObj);`
func (s *Sandbox) BindTool(name string, handler ToolHandler) error {
	return s.SetGlobal(name, s.wrapToolHandler(name, handler))
}

func (s *Sandbox) wrapToolHandler(name string, handler ToolHandler) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		ctx := s.currentContext()
		var rawArgs json.RawMessage
		if len(call.Arguments) == 0 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
			rawArgs = json.RawMessage("null")
		} else {
			encoded, err := s.stringifyValue(call.Arguments[0], s.limits.MaxOutputBytes)
			if err != nil {
				panic(s.vm.NewGoError(err))
			}
			rawArgs = encoded
		}

		res, err := handler(ctx, rawArgs)
		if err != nil {
			panic(s.vm.NewGoError(fmt.Errorf("tool %s: %w", name, err)))
		}
		if len(res) == 0 {
			return goja.Undefined()
		}
		if len(res) > s.limits.MaxOutputBytes {
			err := &Error{
				Kind:    ErrQuotaExceeded,
				Message: fmt.Sprintf("script quota exceeded: tool %s output exceeds %d bytes", name, s.limits.MaxOutputBytes),
			}
			panic(s.vm.NewGoError(err))
		}
		val, err := s.parseJSON(res)
		if err != nil {
			panic(s.vm.NewGoError(err))
		}
		return val
	}
}

// ObjectBuilder builds a JS object with typed Go values, functions, and tools
// without exposing map[string]any.
type ObjectBuilder struct {
	sb     *Sandbox
	obj    *goja.Object
	firstE error
}

// NewObject starts building a new JS object bound to this Sandbox.
func (s *Sandbox) NewObject() *ObjectBuilder {
	return &ObjectBuilder{
		sb:  s,
		obj: s.vm.NewObject(),
	}
}

func (b *ObjectBuilder) recordErr(err error) *ObjectBuilder {
	if b.firstE == nil && err != nil {
		b.firstE = classifyError(err)
	}
	return b
}

// SetString sets a string property on the JS object.
func (b *ObjectBuilder) SetString(key, val string) *ObjectBuilder {
	return b.recordErr(b.obj.Set(key, val))
}

// SetFloat sets a float64 property on the JS object.
func (b *ObjectBuilder) SetFloat(key string, val float64) *ObjectBuilder {
	return b.recordErr(b.obj.Set(key, val))
}

// SetInt sets an int64 property on the JS object.
func (b *ObjectBuilder) SetInt(key string, val int64) *ObjectBuilder {
	return b.recordErr(b.obj.Set(key, val))
}

// SetBool sets a bool property on the JS object.
func (b *ObjectBuilder) SetBool(key string, val bool) *ObjectBuilder {
	return b.recordErr(b.obj.Set(key, val))
}

// SetFunc sets a Go function property on the JS object.
func (b *ObjectBuilder) SetFunc(key string, fn any) *ObjectBuilder {
	return b.recordErr(b.obj.Set(key, fn))
}

// SetTool binds a typed JSON ToolHandler as a method on the JS object.
func (b *ObjectBuilder) SetTool(key string, handler ToolHandler) *ObjectBuilder {
	return b.recordErr(b.obj.Set(key, b.sb.wrapToolHandler(key, handler)))
}

// SetJSON parses raw JSON into a JS value and sets it on the object.
func (b *ObjectBuilder) SetJSON(key string, raw json.RawMessage) *ObjectBuilder {
	if b.firstE != nil {
		return b
	}
	val, err := b.sb.parseJSON(raw)
	if err != nil {
		return b.recordErr(err)
	}
	return b.recordErr(b.obj.Set(key, val))
}

// SetObject attaches a child ObjectBuilder as a property.
func (b *ObjectBuilder) SetObject(key string, child *ObjectBuilder) *ObjectBuilder {
	if child == nil {
		return b.recordErr(b.obj.Set(key, goja.Null()))
	}
	if child.firstE != nil {
		return b.recordErr(child.firstE)
	}
	return b.recordErr(b.obj.Set(key, child.obj))
}

// Freeze freezes the JS object via Object.freeze so scripts cannot mutate it.
func (b *ObjectBuilder) Freeze() *ObjectBuilder {
	if b.firstE != nil {
		return b
	}
	objCtor := b.sb.vm.Get("Object")
	if objCtor == nil {
		return b
	}
	freezeVal := objCtor.ToObject(b.sb.vm).Get("freeze")
	if fn, ok := goja.AssertFunction(freezeVal); ok {
		_, err := fn(objCtor, b.obj)
		b.recordErr(err)
	}
	return b
}

// BindGlobal attaches this built object to a global name in the Sandbox.
func (b *ObjectBuilder) BindGlobal(name string) error {
	if b.firstE != nil {
		return b.firstE
	}
	return b.sb.SetGlobal(name, b.obj)
}

// Object returns the underlying *goja.Object and any build error.
func (b *ObjectBuilder) Object() (*goja.Object, error) {
	if b.firstE != nil {
		return nil, b.firstE
	}
	return b.obj, nil
}

// Run executes fn against the underlying goja.Runtime with preemptive
// wall-clock timeout and context cancellation enforcement via vm.Interrupt.
func (s *Sandbox) Run(ctx context.Context, fn func(vm *goja.Runtime) (goja.Value, error)) (goja.Value, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, &Error{Kind: ErrCancelled, Message: "execution cancelled", Cause: err}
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

	s.vm.ClearInterrupt()

	stopCancel := context.AfterFunc(ctx, func() {
		s.vm.Interrupt(interruptSignal{kind: ErrCancelled, msg: "execution cancelled"})
	})
	timer := time.AfterFunc(s.limits.Timeout, func() {
		s.vm.Interrupt(interruptSignal{kind: ErrTimeout, msg: "script timeout"})
	})
	defer func() {
		timer.Stop()
		stopCancel()
		s.vm.ClearInterrupt()
	}()

	val, err := fn(s.vm)
	if err != nil {
		return nil, classifyError(err)
	}
	return val, nil
}

// Eval compiles and runs source under filename inside the sandbox.
func (s *Sandbox) Eval(ctx context.Context, filename, source string) (goja.Value, error) {
	if len(source) > s.limits.MaxSourceBytes {
		return nil, &Error{
			Kind:    ErrQuotaExceeded,
			Message: fmt.Sprintf("script quota exceeded: source size (%d > %d)", len(source), s.limits.MaxSourceBytes),
		}
	}
	return s.Run(ctx, func(vm *goja.Runtime) (goja.Value, error) {
		return vm.RunScript(filename, source)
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
	val, err := s.Run(ctx, func(vm *goja.Runtime) (goja.Value, error) {
		target := vm.Get(fnName)
		fn, ok := goja.AssertFunction(target)
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Message: fmt.Sprintf("global %q is not a function", fnName)}
		}
		args := make([]goja.Value, len(jsonArgs))
		for i, raw := range jsonArgs {
			v, err := s.parseJSON(raw)
			if err != nil {
				return nil, err
			}
			args[i] = v
		}
		return fn(goja.Undefined(), args...)
	})
	if err != nil {
		return nil, err
	}
	return s.stringifyValue(val, s.limits.MaxOutputBytes)
}

func (s *Sandbox) parseJSON(raw json.RawMessage) (goja.Value, error) {
	if len(raw) == 0 {
		return goja.Undefined(), nil
	}
	jsonObj := s.vm.Get("JSON").ToObject(s.vm)
	parseFn, ok := goja.AssertFunction(jsonObj.Get("parse"))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Message: "JSON.parse unavailable"}
	}
	val, err := parseFn(jsonObj, s.vm.ToValue(string(raw)))
	if err != nil {
		return nil, classifyError(err)
	}
	return val, nil
}

func (s *Sandbox) stringifyValue(val goja.Value, maxBytes int) (json.RawMessage, error) {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return json.RawMessage("null"), nil
	}
	jsonObj := s.vm.Get("JSON").ToObject(s.vm)
	stringifyFn, ok := goja.AssertFunction(jsonObj.Get("stringify"))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Message: "JSON.stringify unavailable"}
	}
	out, err := stringifyFn(jsonObj, val)
	if err != nil {
		return nil, classifyError(err)
	}
	if out == nil || goja.IsUndefined(out) {
		return json.RawMessage("null"), nil
	}
	encoded := out.String()
	if maxBytes > 0 && len(encoded) > maxBytes {
		return nil, &Error{
			Kind:    ErrQuotaExceeded,
			Message: fmt.Sprintf("script quota exceeded: result size (%d > %d)", len(encoded), maxBytes),
		}
	}
	return json.RawMessage(encoded), nil
}
