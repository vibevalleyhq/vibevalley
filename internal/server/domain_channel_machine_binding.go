package server

import (
	"context"
	"encoding/json"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	kvChannelNamespace  = "channel"
	kvChannelMachineKey = "machines"
)

func (c *channelService) loadMachineBindingsLocked(ctx context.Context) map[string]string {
	if c.machineBindings != nil {
		return c.machineBindings
	}
	c.machineBindings = make(map[string]string)
	if c.kv != nil {
		if raw, ok, err := c.kv.Get(ctx, kvChannelNamespace, kvChannelMachineKey); err == nil && ok && raw != "" {
			var parsed map[string]string
			if uErr := json.Unmarshal([]byte(raw), &parsed); uErr == nil && parsed != nil {
				c.machineBindings = parsed
			}
		}
	}
	return c.machineBindings
}

// ChannelMachine returns the explicit machine ID bound to channelID, or "" if unbound.
func (c *channelService) ChannelMachine(ctx context.Context, channelID string) string {
	if c == nil || strings.TrimSpace(channelID) == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.loadMachineBindingsLocked(ctx)
	return strings.TrimSpace(m[channelID])
}

// SetChannelMachine persists or clears (when empty or "local") the machine binding for channelID.
func (c *channelService) SetChannelMachine(ctx context.Context, channelID, machineID string) error {
	return c.setChannelMachine(ctx, channelID, machineID, true)
}

func (c *channelService) setChannelMachine(ctx context.Context, channelID, machineID string, bumpStamp bool) error {
	if c == nil || strings.TrimSpace(channelID) == "" {
		return nil
	}
	clean := strings.TrimSpace(machineID)
	c.mu.Lock()
	m := c.loadMachineBindingsLocked(ctx)
	if clean == "" || clean == protocol.LocalMachineId {
		delete(m, channelID)
	} else {
		m[channelID] = clean
	}
	snapshot := make(map[string]string, len(m))
	maps.Copy(snapshot, m)
	c.mu.Unlock()

	if c.kv != nil {
		raw, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		var stamps []protocol.DomainStampKind
		if bumpStamp {
			stamps = []protocol.DomainStampKind{protocol.StampChannels}
		}
		if err := c.kv.PutDirty(ctx, kvChannelNamespace, kvChannelMachineKey, string(raw), c.nowMS(), protocol.SliceMaskCollab, stamps...); err != nil {
			return err
		}
	}
	return nil
}

func (c *channelService) applyChannelMachine(ctx context.Context, ch *protocol.Channel) {
	if c == nil || ch == nil {
		return
	}
	if mid := c.ChannelMachine(ctx, ch.Id); mid != "" {
		ch.MachineId = &mid
	}
}
