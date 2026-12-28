package store

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

func newBotRepo(d *Database) *BotRepo {
	return &BotRepo{db: d}
}

func decodeBotRow(r sqlitegen.Bot) BotRow {
	var skills []string
	if r.SkillsJson != "" && r.SkillsJson != "[]" {
		_ = json.Unmarshal([]byte(r.SkillsJson), &skills)
	}
	if skills == nil {
		skills = []string{}
	}
	return BotRow{
		ID:        r.ID,
		Name:      r.Name,
		Avatar:    r.Avatar,
		Runtime:   r.Runtime,
		Model:     r.Model,
		Effort:    r.Effort,
		Prompt:    r.Prompt,
		Skills:    skills,
		Enabled:   r.Enabled,
		UpdatedAt: r.UpdatedAt,
	}
}

var botDirtyStamps = []protocol.DomainStampKind{protocol.StampAgents}

const botDirtyMask = protocol.SliceMaskOps | protocol.SliceMaskCollab

// List returns all bot rows sorted by id.
func (s *BotRepo) List(ctx context.Context) ([]BotRow, error) {
	rows, err := sqliteQ(s.db.reader()).BotList(ctx)
	if err != nil {
		return nil, wrapErr("bot.list", err)
	}
	out := make([]BotRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, decodeBotRow(r))
	}
	return out, nil
}

// Get fetches a single bot by id, returning (nil, nil) when missing.
func (s *BotRepo) Get(ctx context.Context, id string) (*BotRow, error) {
	row, err := sqliteQ(s.db.reader()).BotGet(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("bot.get", err)
	}
	out := decodeBotRow(row)
	return &out, nil
}

// Upsert inserts or replaces a bot row and dirties Ops+Collab slices with StampAgents.
func (s *BotRepo) Upsert(ctx context.Context, row BotRow) error {
	skillsJSON := mustJSONStringSlice(row.Skills)
	return s.db.WriteTx(ctx, botDirtyMask, botDirtyStamps, func(tx *Tx) error {
		return wrapErr("bot.upsert", sqliteQ(tx.raw).BotUpsert(ctx, sqlitegen.BotUpsertParams{
			ID:         row.ID,
			Name:       row.Name,
			Avatar:     row.Avatar,
			Runtime:    row.Runtime,
			Model:      row.Model,
			Effort:     row.Effort,
			Prompt:     row.Prompt,
			SkillsJson: skillsJSON,
			Enabled:    row.Enabled,
			UpdatedAt:  row.UpdatedAt,
		}))
	})
}

// Delete removes a bot row by id and returns whether a row was deleted.
func (s *BotRepo) Delete(ctx context.Context, id string) (bool, error) {
	var deleted bool
	err := s.db.WriteTx(ctx, botDirtyMask, botDirtyStamps, func(tx *Tx) error {
		n, err := sqliteQ(tx.raw).BotDelete(ctx, id)
		if err != nil {
			return wrapErr("bot.delete", err)
		}
		deleted = n > 0
		return nil
	})
	return deleted, err
}
