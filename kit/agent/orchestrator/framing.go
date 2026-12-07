package orchestrator

import (
	"strings"
)

type situationLine struct {
	head string
	line string
}

func situationLines(text string) []situationLine {
	parts := strings.Split(text, "\n")
	out := make([]situationLine, 0, len(parts))
	at := ""
	for _, l := range parts {
		if strings.HasPrefix(l, "- ") || strings.HasPrefix(l, " ") {
			out = append(out, situationLine{head: at, line: l})
			continue
		}
		at = l
		out = append(out, situationLine{head: "", line: l})
	}
	return out
}

func hasSituationLine(all []situationLine, target situationLine) bool {
	for _, x := range all {
		if x.head == target.head && x.line == target.line {
			return true
		}
	}
	return false
}

// SituationDelta computes a line-by-line delta between two situation snapshots.
//
// - Returns an empty string when nothing changed.
// - Falls back to the full now snapshot when more than half of the lines changed.
// - Otherwise prefixes the delta with deltaHead and groups "+ " / "− " lines under their section headers.
func SituationDelta(before, now, deltaHead string) string {
	was := situationLines(before)
	is := situationLines(now)

	type marked struct {
		line situationLine
		mark string
	}
	var changes []marked
	for _, l := range is {
		if !hasSituationLine(was, l) {
			changes = append(changes, marked{line: l, mark: "+ "})
		}
	}
	for _, l := range was {
		if !hasSituationLine(is, l) {
			changes = append(changes, marked{line: l, mark: "− "})
		}
	}
	if len(changes) == 0 {
		return ""
	}
	if len(changes)*2 > len(is) {
		return now
	}
	out := []string{deltaHead}
	at := ""
	for _, c := range changes {
		if c.line.head == "" {
			at = c.line.line
		} else if c.line.head != at {
			out = append(out, c.line.head)
			at = c.line.head
		}
		out = append(out, c.mark+c.line.line)
	}
	return strings.Join(out, "\n")
}

// ComposeTurnInput assembles the full turn prompt from non-empty sections:
// timestamp, situation (or delta), passive news, and batched inputs.
func ComposeTurnInput(nowLine, shownSituation, news string, asked []string) string {
	askedJoined := strings.Join(asked, "\n\n")
	candidates := []string{nowLine, shownSituation, news, askedJoined}
	var nonEmpty []string
	for _, p := range candidates {
		if p != "" {
			nonEmpty = append(nonEmpty, p)
		}
	}
	return strings.Join(nonEmpty, "\n\n")
}
