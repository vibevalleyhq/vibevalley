package protocol

import (
	"encoding/json"
	"fmt"
)

// Default bearer token scope for remote interactive clients (mobile, CLI, remote GUI).
const ScopeRemoteClient = "remote:default"

// Bearer token scope for remote execution machines and ephemeral sandboxes.
const ScopeRemoteMachine = "remote:runtime"

type RemotePlatform string

const (
	RemotePlatformIos     RemotePlatform = "ios"
	RemotePlatformAndroid RemotePlatform = "android"
	RemotePlatformCli     RemotePlatform = "cli"
	RemotePlatformMachine RemotePlatform = "machine"
	RemotePlatformSandbox RemotePlatform = "sandbox"
	RemotePlatformOther   RemotePlatform = "other"
)

var AllRemotePlatforms = []RemotePlatform{
	RemotePlatformIos,
	RemotePlatformAndroid,
	RemotePlatformCli,
	RemotePlatformMachine,
	RemotePlatformSandbox,
	RemotePlatformOther,
}

func ParseRemotePlatform(s string) (RemotePlatform, bool) {
	switch RemotePlatform(s) {
	case RemotePlatformIos,
		RemotePlatformAndroid,
		RemotePlatformCli,
		RemotePlatformMachine,
		RemotePlatformSandbox,
		RemotePlatformOther:
		return RemotePlatform(s), true
	default:
		return "", false
	}
}

func (p *RemotePlatform) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "RemotePlatform", ParseRemotePlatform, p)
}

// RemoteDeviceSummary holds public metadata for a paired remote device; never exposes token_hash.
type RemoteDeviceSummary struct {
	Id         string         `json:"id"`
	Name       string         `json:"name"`
	Platform   RemotePlatform `json:"platform"`
	Scope      string         `json:"scope"`
	CreatedAt  int64          `json:"createdAt"`
	LastSeenAt *int64         `json:"lastSeenAt,omitempty"`
	ExpiresAt  *int64         `json:"expiresAt,omitempty"`
	RevokedAt  *int64         `json:"revokedAt,omitempty"`
}

type RemoteStatus struct {
	Enabled         bool                  `json:"enabled"`
	Listening       bool                  `json:"listening"`
	BindAddr        *string               `json:"bindAddr,omitempty"`
	Port            uint16                `json:"port"`
	LanIp           *string               `json:"lanIp,omitempty"`
	TailscaleIp     *string               `json:"tailscaleIp,omitempty"`
	TailscaleHost   *string               `json:"tailscaleHost,omitempty"`
	TailscaleOnline bool                  `json:"tailscaleOnline"`
	Url             *string               `json:"url,omitempty"`
	Devices         []RemoteDeviceSummary `json:"devices"`
}

func (s RemoteStatus) MarshalJSON() ([]byte, error) {
	type alias RemoteStatus
	cp := alias(s)
	cp.Devices = NonNilSlice(cp.Devices)
	return json.Marshal(cp)
}

type RemoteEnableRequest struct {
	BindAddr *string `json:"bindAddr,omitempty"`
	Port     *uint16 `json:"port,omitempty"`
	AllowLan *bool   `json:"allowLan,omitempty"`
}

type RemotePairCode struct {
	Code      string  `json:"code"`
	PairUrl   string  `json:"pairUrl"`
	Url       string  `json:"url"`
	ExpiresAt int64   `json:"expiresAt"`
	Scope     *string `json:"scope,omitempty"`
}

type RemotePairExchangeRequest struct {
	Code       string         `json:"code"`
	DeviceName string         `json:"deviceName"`
	Platform   RemotePlatform `json:"platform"`
	Scope      *string        `json:"scope,omitempty"`
}

type RemotePairExchangeResult struct {
	Device     RemoteDeviceSummary `json:"device"`
	Token      string              `json:"token"`
	ServerName string              `json:"serverName"`
	Version    string              `json:"version"`
}

type RemoteDeviceRevokeRequest struct {
	Id string `json:"id"`
}

type RemoteWhoami struct {
	Device       *RemoteDeviceSummary `json:"device,omitempty"`
	User         *UserSummary         `json:"user,omitempty"`
	TeamMode     bool                 `json:"teamMode,omitempty"`
	Caller       string               `json:"caller"`
	ServerName   string               `json:"serverName"`
	Version      string               `json:"version"`
	Channel      string               `json:"channel"`
	ContractHash *string              `json:"contractHash,omitempty"`
}

// ContractFingerprintFrom computes a deterministic 64-bit FNV-1a 16-hex fingerprint of
// declared RPC endpoints and subscriptions (matching Rust contract_fingerprint()).
func ContractFingerprintFrom(endpoints []Endpoint, subscriptions []SubscriptionSpec) string {
	const fnvOffset uint64 = 0xcbf29ce484222325
	const fnvPrime uint64 = 0x100000001b3
	hash := fnvOffset
	feed := func(s string) {
		for i := 0; i < len(s); i++ {
			hash ^= uint64(s[i])
			hash *= fnvPrime
		}
		hash ^= 0xff
		hash *= fnvPrime
	}
	for _, ep := range endpoints {
		feed(ep.Op)
		feed(ep.Module)
		for _, caller := range ep.Can {
			feed(string(caller))
		}
	}
	for _, sub := range subscriptions {
		feed(sub.Name)
	}
	return fmt.Sprintf("%016x", hash)
}

type RemoteDeviceRotateResult struct {
	Device RemoteDeviceSummary `json:"device"`
	Token  string              `json:"token"`
}

type RemoteMediaSignRequest struct {
	Path string `json:"path"`
}

type RemoteMediaSignResult struct {
	Url       string `json:"url"`
	ExpiresAt int64  `json:"expiresAt"`
}
