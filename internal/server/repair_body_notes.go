package server

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	noteengine "vibevalley.dev/vibevalley/internal/note/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

// BodyNoteRepairReport summarizes legacy synthetic issue-* zombie note repairs.
type BodyNoteRepairReport struct {
	UpgradedIssues int
	DeletedOrphans int
}

func isSyntheticNoteID(id string) bool {
	return strings.HasPrefix(id, "issue-") || strings.HasPrefix(id, "note_iss_")
}

func starterMarkdownFromPreview(p *protocol.NotePreview) string {
	if p == nil || p.Doc == nil {
		return ""
	}
	var parts []string
	if p.Doc.Heading != nil {
		if h := strings.TrimSpace(*p.Doc.Heading); h != "" {
			parts = append(parts, "## "+h)
		}
	}
	if ex := strings.TrimSpace(p.Doc.Excerpt); ex != "" {
		parts = append(parts, ex)
	}
	return strings.Join(parts, "\n\n")
}

// repairSyntheticBodyNotes upgrades legacy version=0/seq=0 fake `issue-*` / `note_iss_*`
// stub rows (with no disk directory and no CRDT snapshot) into real hidden Doc notes and
// deletes all unreferenced synthetic orphan rows. Safe and idempotent on every server boot.
func repairSyntheticBodyNotes(
	ctx context.Context,
	sqlSvc *store.Store,
	noteSvc *noteengine.Service,
	issueSvc *issueService,
) (BodyNoteRepairReport, error) {
	var rep BodyNoteRepairReport
	rows, err := sqlSvc.Note.ListSyntheticStubs(ctx)
	if err != nil {
		return rep, fmt.Errorf("list synthetic note stubs: %w", err)
	}
	var zombies []store.NoteRow
	for _, row := range rows {
		exists, err := noteSvc.Manager().Storage.HasDirectory(row.ID)
		if err != nil {
			return rep, fmt.Errorf("check directory %s: %w", row.ID, err)
		}
		if exists {
			continue
		}
		snap, err := sqlSvc.Note.CollabSnapshot(ctx, row.ID)
		if err != nil {
			return rep, fmt.Errorf("check collab snapshot %s: %w", row.ID, err)
		}
		if len(snap) > 0 {
			continue
		}
		zombies = append(zombies, row)
	}
	if len(zombies) == 0 {
		return rep, nil
	}

	allIssues, err := sqlSvc.Issue.All(ctx)
	if err != nil {
		return rep, fmt.Errorf("list issues: %w", err)
	}
	refsByNoteID := make(map[string][]protocol.Issue, len(zombies))
	for _, iss := range allIssues {
		if isSyntheticNoteID(iss.BodyNoteId) {
			refsByNoteID[iss.BodyNoteId] = append(refsByNoteID[iss.BodyNoteId], iss)
		}
	}

	for _, row := range zombies {
		refs := refsByNoteID[row.ID]
		if len(refs) == 0 {
			if err := sqlSvc.Note.Delete(ctx, row.ID); err != nil {
				return rep, fmt.Errorf("delete orphan zombie note %s: %w", row.ID, err)
			}
			rep.DeletedOrphans++
			continue
		}
		starterMD := starterMarkdownFromPreview(row.Preview)
		for _, iss := range refs {
			newNoteID, err := noteSvc.CreateIssueBodyNote(ctx, iss.Title, starterMD)
			if err != nil {
				return rep, fmt.Errorf("create replacement body note for issue %s: %w", iss.Id, err)
			}
			if _, apiErr := issueSvc.SetBodyNote(ctx, iss.Id, newNoteID); apiErr != nil {
				return rep, fmt.Errorf("rebind issue %s to %s: %s", iss.Id, newNoteID, apiErr.Message)
			}
			if err := noteSvc.AttachNoteToIssue(ctx, newNoteID, iss.Id); err != nil {
				return rep, fmt.Errorf("attach body note %s to issue %s: %w", newNoteID, iss.Id, err)
			}
			rep.UpgradedIssues++
		}
		if err := sqlSvc.Note.Delete(ctx, row.ID); err != nil {
			return rep, fmt.Errorf("delete upgraded zombie note %s: %w", row.ID, err)
		}
	}

	slog.Info("repaired legacy synthetic issue body notes",
		"upgradedIssues", rep.UpgradedIssues,
		"deletedOrphans", rep.DeletedOrphans,
	)
	return rep, nil
}
