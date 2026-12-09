package protocol

type ConnectorID string

const (
	ConnectorIDWeixin ConnectorID = "weixin"
	ConnectorIDFeishu ConnectorID = "feishu"
	ConnectorIDQq     ConnectorID = "qq"
)

var AllConnectorIDs = []ConnectorID{
	ConnectorIDWeixin,
	ConnectorIDFeishu,
	ConnectorIDQq,
}

func ParseConnectorID(s string) (ConnectorID, bool) {
	switch ConnectorID(s) {
	case ConnectorIDWeixin, ConnectorIDFeishu, ConnectorIDQq:
		return ConnectorID(s), true
	default:
		return "", false
	}
}

func (c *ConnectorID) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ConnectorID", ParseConnectorID, c)
}

type ConnectorState string

const (
	ConnectorStateOff       ConnectorState = "off"
	ConnectorStateWaiting   ConnectorState = "waiting"
	ConnectorStateScanned   ConnectorState = "scanned"
	ConnectorStateVerify    ConnectorState = "verify"
	ConnectorStatePairing   ConnectorState = "pairing"
	ConnectorStateConnected ConnectorState = "connected"
	ConnectorStatePaused    ConnectorState = "paused"
)

var AllConnectorStates = []ConnectorState{
	ConnectorStateOff,
	ConnectorStateWaiting,
	ConnectorStateScanned,
	ConnectorStateVerify,
	ConnectorStatePairing,
	ConnectorStateConnected,
	ConnectorStatePaused,
}

func ParseConnectorState(s string) (ConnectorState, bool) {
	switch ConnectorState(s) {
	case ConnectorStateOff,
		ConnectorStateWaiting,
		ConnectorStateScanned,
		ConnectorStateVerify,
		ConnectorStatePairing,
		ConnectorStateConnected,
		ConnectorStatePaused:
		return ConnectorState(s), true
	default:
		return "", false
	}
}

func (s *ConnectorState) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ConnectorState", ParseConnectorState, s)
}

type ConnectorStatus struct {
	Id          ConnectorID    `json:"id"`
	State       ConnectorState `json:"state"`
	Qr          string         `json:"qr"`
	PairCode    string         `json:"pairCode"`
	Channel     *string        `json:"channel,omitempty"`
	User        *string        `json:"user,omitempty"`
	Since       *int64         `json:"since,omitempty"`
	LastInbound *int64         `json:"lastInbound,omitempty"`
	PausedUntil *int64         `json:"pausedUntil,omitempty"`
	Pending     int64          `json:"pending"`
	Error       string         `json:"error"`
}

type ConnectorLogin struct {
	Force  *bool   `json:"force,omitempty"`
	AppId  *string `json:"appId,omitempty"`
	Secret *string `json:"secret,omitempty"`
}

type VerifyRequest struct {
	Code string `json:"code"`
}

type ConnectorsChannelRequest struct {
	Channel string `json:"channel"`
}

type FactConnectorChanged struct {
	At     int64           `json:"at"`
	Status ConnectorStatus `json:"status"`
}

type ConnectorLoginInput struct {
	Id     string  `json:"id"`
	Force  *bool   `json:"force,omitempty"`
	AppId  *string `json:"appId,omitempty"`
	Secret *string `json:"secret,omitempty"`
}

type ConnectorVerifyInput struct {
	Id   string `json:"id"`
	Code string `json:"code"`
}

type ConnectorLogoutInput struct {
	Id string `json:"id"`
}

type ConnectorChannelSetInput struct {
	Id      string `json:"id"`
	Channel string `json:"channel"`
}

type ConnectorOutboxSettings struct {
	AutoDropExcess bool  `json:"autoDropExcess"`
	MaxPending     int64 `json:"maxPending"`
	MaxAgeHours    int64 `json:"maxAgeHours"`
}

type ConnectorOutboxClearInput struct {
	Id         string `json:"id"`
	KeepLatest *int64 `json:"keepLatest,omitempty"`
}

type ConnectorOutboxClearResult struct {
	Id      string `json:"id"`
	Dropped int64  `json:"dropped"`
	Pending int64  `json:"pending"`
}
