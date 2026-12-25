package store

import (
	"fmt"
)

func (r ConnectorAccountRow) String() string {
	return fmt.Sprintf(
		"ConnectorAccountRow{Secrets:***, User:%q, PairCode:%q, Cursor:%q, LastInbound:%d, PausedUntil:%d, ConnectedAt:%d, Channel:%v}",
		r.User, r.PairCode, r.Cursor, r.LastInbound, r.PausedUntil, r.ConnectedAt, r.Channel,
	)
}

// MediaInputQuota aggregates total bytes and entries currently stored in `media_input`.
type mediaInputQuota struct {
	Bytes   int64
	Entries int64
}
