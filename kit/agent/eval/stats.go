package eval

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// ProfileStats aggregates pass rates, unbiased pass@k / pass^k, turns, tools, and costs for one profile.
type ProfileStats struct {
	Profile       string  `json:"profile"`
	Trials        int     `json:"trials"`
	Passed        int     `json:"passed"`
	PassRate      float64 `json:"passRate"`
	PassAtK       float64 `json:"passAtK"`
	PassPowK      float64 `json:"passPowK"`
	AvgTurns      float64 `json:"avgTurns"`
	AvgToolCalls  float64 `json:"avgToolCalls"`
	AvgToolErrors float64 `json:"avgToolErrors"`
	TotalCostUSD  float64 `json:"totalCostUsd"`
	AvgCostUSD    float64 `json:"avgCostUsd"`
	AvgDurationMS float64 `json:"avgDurationMs"`
}

// TaskPairDelta compares profile B against profile A on a single task.
type TaskPairDelta struct {
	TaskID          string  `json:"taskId"`
	PassRateA       float64 `json:"passRateA"`
	PassRateB       float64 `json:"passRateB"`
	PassRateDelta   float64 `json:"passRateDelta"`
	AvgTurnsDelta   float64 `json:"avgTurnsDelta"`
	AvgCostDeltaUSD float64 `json:"avgCostDeltaUsd"`
}

// PairwiseComparison aggregates paired A/B comparisons across all shared tasks.
type PairwiseComparison struct {
	ProfileA          string          `json:"profileA"`
	ProfileB          string          `json:"profileB"`
	TasksCompared     int             `json:"tasksCompared"`
	WinsA             int             `json:"winsA"`
	WinsB             int             `json:"winsB"`
	Ties              int             `json:"ties"`
	MeanPassRateDelta float64         `json:"meanPassRateDelta"`
	MeanTurnsDelta    float64         `json:"meanTurnsDelta"`
	MeanCostDeltaUSD  float64         `json:"meanCostDeltaUsd"`
	ByTask            []TaskPairDelta `json:"byTask"`
}

// EvalReport is the complete benchmark output for a suite run.
type EvalReport struct {
	SuiteName     string               `json:"suiteName"`
	TrialsPerTask int                  `json:"trialsPerTask"`
	Profiles      []ProfileStats       `json:"profiles"`
	Pairwise      []PairwiseComparison `json:"pairwise"`
	Trials        []TrialRecord        `json:"trials"`
}

// PassAtK computes the unbiased estimator 1 - C(n - c, k) / C(n, k) (Chen et al., Codex).
func PassAtK(n, c, k int) float64 {
	if n <= 0 || k <= 0 || c <= 0 {
		return 0.0
	}
	if k > n {
		k = n
	}
	if n-c < k {
		return 1.0
	}
	failProb := 1.0
	for i := range k {
		failProb *= float64(n-c-i) / float64(n-i)
	}
	return clamp01(1.0 - failProb)
}

// PassPowK computes the reliability estimator (c / n)^k: probability that all k trials succeed.
func PassPowK(n, c, k int) float64 {
	if n <= 0 || k <= 0 || c <= 0 {
		return 0.0
	}
	if k > n {
		k = n
	}
	return clamp01(math.Pow(float64(c)/float64(n), float64(k)))
}

func clamp01(v float64) float64 {
	if v < 0.0 {
		return 0.0
	}
	if v > 1.0 {
		return 1.0
	}
	return v
}

// ComputeReport aggregates per-profile statistics and pairwise comparisons over trials.
func ComputeReport(suiteName string, trialsPerTask int, profileOrder []string, trials []TrialRecord) EvalReport {
	byProfile := make(map[string][]*TrialRecord, len(profileOrder))
	for i := range trials {
		tr := &trials[i]
		byProfile[tr.Profile] = append(byProfile[tr.Profile], tr)
	}

	profiles := make([]ProfileStats, 0, len(profileOrder))
	for _, name := range profileOrder {
		rows := byProfile[name]
		nTotal := len(rows)
		var passedTotal int
		for _, r := range rows {
			if r.Passed {
				passedTotal++
			}
		}
		var passRate float64
		if nTotal > 0 {
			passRate = float64(passedTotal) / float64(nTotal)
		}

		type taskCounts struct {
			total  int
			passed int
		}
		byTask := make(map[string]taskCounts)
		var sumTurns, sumTools, sumToolErrs, totalCost, sumDur float64
		for _, r := range rows {
			tc := byTask[r.TaskID]
			tc.total++
			if r.Passed {
				tc.passed++
			}
			byTask[r.TaskID] = tc
			sumTurns += float64(r.Metrics.Turns)
			sumTools += float64(r.Metrics.ToolCallsTotal)
			sumToolErrs += float64(r.Metrics.ToolErrorsTotal)
			totalCost += r.Metrics.CostUSD
			sumDur += float64(r.Metrics.DurationMS)
		}

		var meanPassAtK, meanPassPowK float64
		if len(byTask) > 0 {
			for _, tc := range byTask {
				meanPassAtK += PassAtK(tc.total, tc.passed, trialsPerTask)
				meanPassPowK += PassPowK(tc.total, tc.passed, trialsPerTask)
			}
			meanPassAtK /= float64(len(byTask))
			meanPassPowK /= float64(len(byTask))
		}

		denom := float64(max(nTotal, 1))
		profiles = append(profiles, ProfileStats{
			Profile:       name,
			Trials:        nTotal,
			Passed:        passedTotal,
			PassRate:      passRate,
			PassAtK:       meanPassAtK,
			PassPowK:      meanPassPowK,
			AvgTurns:      sumTurns / denom,
			AvgToolCalls:  sumTools / denom,
			AvgToolErrors: sumToolErrs / denom,
			TotalCostUSD:  totalCost,
			AvgCostUSD:    totalCost / denom,
			AvgDurationMS: sumDur / denom,
		})
	}

	taskSet := make(map[string]struct{})
	for _, tr := range trials {
		taskSet[tr.TaskID] = struct{}{}
	}
	taskIDs := make([]string, 0, len(taskSet))
	for id := range taskSet {
		taskIDs = append(taskIDs, id)
	}
	sort.Strings(taskIDs)

	var pairwise []PairwiseComparison
	for i := range len(profileOrder) {
		for j := i + 1; j < len(profileOrder); j++ {
			a := profileOrder[i]
			b := profileOrder[j]
			var byTask []TaskPairDelta
			var winsA, winsB, ties int
			for _, taskID := range taskIDs {
				var rowsA, rowsB []*TrialRecord
				for idx := range trials {
					tr := &trials[idx]
					if tr.TaskID != taskID {
						continue
					}
					if tr.Profile == a {
						rowsA = append(rowsA, tr)
					} else if tr.Profile == b {
						rowsB = append(rowsB, tr)
					}
				}
				if len(rowsA) == 0 || len(rowsB) == 0 {
					continue
				}
				pa, ta, ca := aggregateTaskSlice(rowsA)
				pb, tb, cb := aggregateTaskSlice(rowsB)
				if math.Abs(pa-pb) <= 1e-9 {
					ties++
				} else if pa > pb {
					winsA++
				} else {
					winsB++
				}
				byTask = append(byTask, TaskPairDelta{
					TaskID:          taskID,
					PassRateA:       pa,
					PassRateB:       pb,
					PassRateDelta:   pb - pa,
					AvgTurnsDelta:   tb - ta,
					AvgCostDeltaUSD: cb - ca,
				})
			}
			count := float64(max(len(byTask), 1))
			var meanPassDelta, meanTurnsDelta, meanCostDelta float64
			for _, d := range byTask {
				meanPassDelta += d.PassRateDelta
				meanTurnsDelta += d.AvgTurnsDelta
				meanCostDelta += d.AvgCostDeltaUSD
			}
			pairwise = append(pairwise, PairwiseComparison{
				ProfileA:          a,
				ProfileB:          b,
				TasksCompared:     len(byTask),
				WinsA:             winsA,
				WinsB:             winsB,
				Ties:              ties,
				MeanPassRateDelta: meanPassDelta / count,
				MeanTurnsDelta:    meanTurnsDelta / count,
				MeanCostDeltaUSD:  meanCostDelta / count,
				ByTask:            byTask,
			})
		}
	}

	return EvalReport{
		SuiteName:     suiteName,
		TrialsPerTask: trialsPerTask,
		Profiles:      profiles,
		Pairwise:      pairwise,
		Trials:        trials,
	}
}

func aggregateTaskSlice(rows []*TrialRecord) (float64, float64, float64) {
	n := float64(max(len(rows), 1))
	var passed int
	var turns, cost float64
	for _, r := range rows {
		if r.Passed {
			passed++
		}
		turns += float64(r.Metrics.Turns)
		cost += r.Metrics.CostUSD
	}
	return float64(passed) / n, turns / n, cost / n
}

// RenderMarkdown formats the report as a Markdown summary table with optional pairwise comparisons.
func (r *EvalReport) RenderMarkdown() string {
	var md strings.Builder
	fmt.Fprintf(&md, "# Eval Report: %s (`k = %d`)\n\n", r.SuiteName, r.TrialsPerTask)
	md.WriteString("## Profile Summary\n\n")
	md.WriteString("| Profile | Passed | Pass Rate | pass@k | pass^k | Avg Turns | Avg Tools | Tool Errors | Total Cost |\n")
	md.WriteString("|---|---|---|---|---|---|---|---|---|\n")
	for _, p := range r.Profiles {
		fmt.Fprintf(&md, "| %s | %d/%d | %.1f%% | %.1f%% | %.1f%% | %.2f | %.2f | %.2f | $%.6f |\n",
			p.Profile,
			p.Passed,
			p.Trials,
			p.PassRate*100.0,
			p.PassAtK*100.0,
			p.PassPowK*100.0,
			p.AvgTurns,
			p.AvgToolCalls,
			p.AvgToolErrors,
			p.TotalCostUSD,
		)
	}
	if len(r.Pairwise) > 0 {
		md.WriteString("\n## Pairwise Comparison\n\n")
		md.WriteString("| A vs B | Tasks | Wins (A / B / Tie) | Pass Delta (B-A) | Turns Delta | Cost Delta |\n")
		md.WriteString("|---|---|---|---|---|---|\n")
		for _, cmp := range r.Pairwise {
			fmt.Fprintf(&md, "| %s vs %s | %d | %d / %d / %d | %+.1f%% | %+.2f | $%+.6f |\n",
				cmp.ProfileA,
				cmp.ProfileB,
				cmp.TasksCompared,
				cmp.WinsA,
				cmp.WinsB,
				cmp.Ties,
				cmp.MeanPassRateDelta*100.0,
				cmp.MeanTurnsDelta,
				cmp.MeanCostDeltaUSD,
			)
		}
	}
	return md.String()
}
