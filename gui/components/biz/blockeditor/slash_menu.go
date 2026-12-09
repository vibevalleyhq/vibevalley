package blockeditor

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// DefaultSlashCommands returns the standard localized block-editor slash menu items.
func DefaultSlashCommands() []SlashCommand {
	return []SlashCommand{
		{ID: "h2", Label: "H2 " + locales.NotesHeading(), Kind: protocol.BlockKindTypeHeading},
		{ID: "bulleted", Label: "• " + locales.NotesBulletedItemPlaceholder(), Kind: protocol.BlockKindTypeBulleted},
		{ID: "numbered", Label: "1. " + locales.NotesNumberedItemPlaceholder(), Kind: protocol.BlockKindTypeNumbered},
		{ID: "todo", Label: locales.NotesTodo(), Kind: protocol.BlockKindTypeTodo},
		{ID: "callout", Label: locales.NotesCallout2(), Kind: protocol.BlockKindTypeCallout},
		{ID: "quote", Label: locales.NotesQuote(), Kind: protocol.BlockKindTypeQuote},
		{ID: "code", Label: locales.NotesCode(), Kind: protocol.BlockKindTypeCode},
		{ID: "table", Label: locales.NotesTable(), Kind: protocol.BlockKindTypeTable},
		{ID: "toggle", Label: locales.NotesToggle(), Kind: protocol.BlockKindTypeToggle},
		{ID: "divider", Label: "---", Kind: protocol.BlockKindTypeDivider},
		{ID: "base", Label: locales.NotesBaseembed(), Kind: protocol.BlockKindTypeBaseEmbed},
		{ID: "dolly", Label: locales.NotesDollymotion(), Kind: protocol.BlockKindTypeMotionScene},
		{ID: "prose", Label: locales.NotesParagraph(), Kind: protocol.BlockKindTypeProse},
	}
}

// SlashMenuProps configures the pure block-editor slash command toolbar.
type SlashMenuProps struct {
	Items    []SlashCommand
	OnInsert func(kind protocol.BlockKindType)
	OnClose  func()
}

// SlashMenu renders the block-editor insert-block slash bar with zero page/RPC coupling.
func SlashMenu(p design.Palette, props SlashMenuProps) {
	items := props.Items
	if len(items) == 0 {
		items = DefaultSlashCommands()
	}
	myui.Row().
		Label("notes-slash-menu").
		KeepFocus().
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(6),
			style.Wrap(true),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(locales.NotesInsertBlock()).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Ink),
			)
			for _, it := range items {
				cur := it
				components.ActionButton(cur.Label, components.ButtonSecondary, p).
					Label("notes-slash-" + cur.ID).
					OnClick(func() {
						if props.OnInsert != nil {
							props.OnInsert(cur.Kind)
						}
					})
			}
			components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
				Label("notes-slash-close").
				OnClick(func() {
					if props.OnClose != nil {
						props.OnClose()
					}
				})
		})
}
