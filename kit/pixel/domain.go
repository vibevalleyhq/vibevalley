package pixel

// PlotTicketSync is an incremental state snapshot of one farm plot synced from the host.
type PlotTicketSync struct {
	Index  int         `json:"index"`
	Stage  PlotStage   `json:"stage"`
	Title  string      `json:"title"`
	Locked *bool       `json:"locked,omitempty"`
	Pos    *[3]float32 `json:"pos,omitempty"`
	Size   *[2]float32 `json:"size,omitempty"`
}

// HelperTaskSync is an incremental assignment update of one helper actor synced from the host.
type HelperTaskSync struct {
	ID          string  `json:"id"`
	HomePlot    *int    `json:"homePlot,omitempty"`
	DefaultSpot *string `json:"defaultSpot,omitempty"`
	Name        *string `json:"name,omitempty"`
	Role        *string `json:"role,omitempty"`
}

// DecorationSync is an unlocked yard decoration synced from the farm shop ledger.
type DecorationSync struct {
	ID     string  `json:"id"`
	Asset  string  `json:"asset"`
	X      float32 `json:"x"`
	Z      float32 `json:"z"`
	YawDeg float32 `json:"yawDeg"`
	Scale  float32 `json:"scale"`
}

// YardSnapshotSync is an idempotent host-to-diorama snapshot applied via DioramaWorld.ApplyDomainSync.
type YardSnapshotSync struct {
	Plots       []PlotTicketSync `json:"plots,omitempty"`
	Helpers     []HelperTaskSync `json:"helpers,omitempty"`
	Decorations []DecorationSync `json:"decorations,omitempty"`
	TimeOfDay   *TimeOfDay       `json:"timeOfDay,omitempty"`
}

// IntentKind discriminates structured PlayerIntent actions.
type IntentKind string

const (
	IntentHarvestPlot       IntentKind = "harvestPlot"
	IntentResolveAskingPlot IntentKind = "resolveAskingPlot"
	IntentRepairPlot        IntentKind = "repairPlot"
	IntentCleanWeedsPlot    IntentKind = "cleanWeedsPlot"
	IntentSeedPlot          IntentKind = "seedPlot"
	IntentInspectBuilding   IntentKind = "inspectBuilding"
	IntentGreetHelper       IntentKind = "greetHelper"
)

// PlayerIntent is a structured gameplay intent emitted back to the VibeValley host.
type PlayerIntent struct {
	Intent       IntentKind `json:"intent"`
	Index        int        `json:"index,omitempty"`
	Title        string     `json:"title,omitempty"`
	HarvestCount uint32     `json:"harvestCount,omitempty"`
	ID           string     `json:"id,omitempty"`
	Label        string     `json:"label,omitempty"`
	Cutaway      bool       `json:"cutaway,omitempty"`
	Name         string     `json:"name,omitempty"`
}

// PlotActionOutcome is the result of DioramaWorld.InteractPlot.
type PlotActionOutcome struct {
	Index        int          `json:"index"`
	PrevStage    PlotStage    `json:"prevStage"`
	NextStage    PlotStage    `json:"nextStage"`
	HarvestDelta uint32       `json:"harvestDelta"`
	HarvestCount uint32       `json:"harvestCount"`
	Summary      string       `json:"summary"`
	Sound        SoundKind    `json:"sound"`
	Intent       PlayerIntent `json:"intent"`
}

// ScreenAnchor is a normalized viewport anchor for status bubbles and hover plaques.
type ScreenAnchor struct {
	Kind      string  `json:"kind"`
	ID        string  `json:"id"`
	Label     string  `json:"label"`
	Badge     string  `json:"badge"`
	Tone      string  `json:"tone"`
	X         float32 `json:"x"`
	Y         float32 `json:"y"`
	PlotIndex *int    `json:"plotIndex,omitempty"`
	Urgent    bool    `json:"urgent"`
}
