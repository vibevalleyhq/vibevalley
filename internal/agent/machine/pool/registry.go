package pool

import (
	"sort"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

const defaultRegistryEventCapacity = 128

type machineTable struct {
	machines map[string]Machine
}

// MachineRuntimePair pairs a MachineDescriptor with one of its OAR runtimes.
type MachineRuntimePair struct {
	Descriptor MachineDescriptor
	Runtime    oarcore.Runtime
}

// MachineRegistry is a dynamic routing table of active Machines with lock-free
// snapshot reads and serialized copy-on-write mutations.
type MachineRegistry struct {
	table    atomic.Pointer[machineTable]
	writeMu  sync.Mutex
	subMu    sync.Mutex
	subs     map[chan MachineRegistryEvent]struct{}
	eventCap int
}

// NewMachineRegistry creates an empty MachineRegistry.
func NewMachineRegistry() *MachineRegistry {
	return NewMachineRegistryWithCapacity(defaultRegistryEventCapacity)
}

// NewMachineRegistryWithCapacity creates a MachineRegistry with custom subscriber buffer capacity.
func NewMachineRegistryWithCapacity(capacity int) *MachineRegistry {
	if capacity < 1 {
		capacity = 1
	}
	r := &MachineRegistry{
		subs:     make(map[chan MachineRegistryEvent]struct{}),
		eventCap: capacity,
	}
	r.table.Store(&machineTable{machines: make(map[string]Machine)})
	return r
}

// NewMachineRegistryWithLocal creates a MachineRegistry pre-populated with a LocalMachine.
func NewMachineRegistryWithLocal(provider LocalRuntimeProvider) *MachineRegistry {
	r := NewMachineRegistry()
	r.Register(NewLocalMachine(provider))
	return r
}

func (r *MachineRegistry) broadcast(ev MachineRegistryEvent) {
	r.subMu.Lock()
	for ch := range r.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	r.subMu.Unlock()
}

// Subscribe returns a buffered channel receiving registry lifecycle events and an unsubscribe func.
func (r *MachineRegistry) Subscribe() (<-chan MachineRegistryEvent, func()) {
	ch := make(chan MachineRegistryEvent, r.eventCap)
	r.subMu.Lock()
	r.subs[ch] = struct{}{}
	r.subMu.Unlock()
	unsub := func() {
		r.subMu.Lock()
		if _, ok := r.subs[ch]; ok {
			delete(r.subs, ch)
			close(ch)
		}
		r.subMu.Unlock()
	}
	return ch, unsub
}

// Register installs or replaces machine by machine.MachineID(), emitting Registered or Updated.
func (r *MachineRegistry) Register(machine Machine) {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()

	id := machine.MachineID()
	desc := machine.Descriptor()

	cur := r.table.Load()
	next := make(map[string]Machine, len(cur.machines)+1)
	for k, v := range cur.machines {
		next[k] = v
	}
	_, replaced := next[id]
	next[id] = machine
	r.table.Store(&machineTable{machines: next})

	kind := EventRegistered
	if replaced {
		kind = EventUpdated
	}
	r.broadcast(MachineRegistryEvent{Kind: kind, Descriptor: desc})
}

// NotifyUpdated emits an Updated event for an already-registered machine whose live descriptor changed.
func (r *MachineRegistry) NotifyUpdated(machineID string) bool {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()

	cur := r.table.Load()
	m, ok := cur.machines[machineID]
	if !ok {
		return false
	}
	r.broadcast(MachineRegistryEvent{Kind: EventUpdated, Descriptor: m.Descriptor()})
	return true
}

// Unregister removes machineID if present and emits Unregistered.
func (r *MachineRegistry) Unregister(machineID string) (Machine, bool) {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()

	cur := r.table.Load()
	removed, ok := cur.machines[machineID]
	if !ok {
		return nil, false
	}
	next := make(map[string]Machine, len(cur.machines)-1)
	for k, v := range cur.machines {
		if k != machineID {
			next[k] = v
		}
	}
	r.table.Store(&machineTable{machines: next})
	r.broadcast(MachineRegistryEvent{Kind: EventUnregistered, Descriptor: removed.Descriptor()})
	return removed, true
}

// Get returns the Machine registered under machineID, or nil.
func (r *MachineRegistry) Get(machineID string) Machine {
	return r.table.Load().machines[machineID]
}

// Len returns the number of registered machines.
func (r *MachineRegistry) Len() int {
	return len(r.table.Load().machines)
}

// IsEmpty reports whether no machines are registered.
func (r *MachineRegistry) IsEmpty() bool {
	return r.Len() == 0
}

// List returns descriptors for all registered machines, local machines first then sorted by machineId.
func (r *MachineRegistry) List() []MachineDescriptor {
	tbl := r.table.Load()
	out := make([]MachineDescriptor, 0, len(tbl.machines))
	for _, m := range tbl.machines {
		out = append(out, m.Descriptor())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Local != out[j].Local {
			return out[i].Local
		}
		return out[i].MachineID < out[j].MachineID
	})
	return out
}

// Resolve resolves an explicit `<machineId>/<runtimeId>` target regardless of status.
func (r *MachineRegistry) Resolve(target RuntimeRef) (Machine, oarcore.Runtime) {
	tbl := r.table.Load()
	m, ok := tbl.machines[target.MachineId]
	if !ok {
		return nil, nil
	}
	rt := m.Runtime(target.RuntimeId)
	if rt == nil {
		return nil, nil
	}
	return m, rt
}

// ResolveLocalOrAny checks online "local" first, then falls back to the first
// Online remote machine in deterministic machineId order.
func (r *MachineRegistry) ResolveLocalOrAny(runtimeID string) (Machine, oarcore.Runtime) {
	tbl := r.table.Load()
	if local, ok := tbl.machines[LocalMachineID]; ok && local.Descriptor().Status == protocol.MachineStatusOnline {
		if rt := local.Runtime(runtimeID); rt != nil {
			return local, rt
		}
	}
	ids := make([]string, 0, len(tbl.machines))
	for id := range tbl.machines {
		if id != LocalMachineID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		m := tbl.machines[id]
		if m.Descriptor().Status != protocol.MachineStatusOnline {
			continue
		}
		if rt := m.Runtime(runtimeID); rt != nil {
			return m, rt
		}
	}
	return nil, nil
}

// AllRuntimes flattens every (MachineDescriptor, Runtime) pair across all machines,
// local machines first then sorted by machineId.
func (r *MachineRegistry) AllRuntimes() []MachineRuntimePair {
	tbl := r.table.Load()
	type entry struct {
		desc     MachineDescriptor
		runtimes []oarcore.Runtime
	}
	entries := make([]entry, 0, len(tbl.machines))
	for _, m := range tbl.machines {
		entries = append(entries, entry{desc: m.Descriptor(), runtimes: m.Runtimes()})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].desc.Local != entries[j].desc.Local {
			return entries[i].desc.Local
		}
		return entries[i].desc.MachineID < entries[j].desc.MachineID
	})
	var out []MachineRuntimePair
	for _, e := range entries {
		for _, rt := range e.runtimes {
			out = append(out, MachineRuntimePair{Descriptor: e.desc, Runtime: rt})
		}
	}
	return out
}
