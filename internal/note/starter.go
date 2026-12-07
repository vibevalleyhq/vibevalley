package note

import (
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// StarterFile is one initial file written when creating a note directory.
type StarterFile struct {
	Path    string `json:"path"`
	MIME    string `json:"mime"`
	Content string `json:"content"`
}

// StarterDirectory is the complete starter directory layout (`manifest.json` + dirs + `structure/*`).
type StarterDirectory struct {
	Manifest NoteManifest  `json:"manifest"`
	Dirs     []string      `json:"dirs"`
	Files    []StarterFile `json:"files"`
}

func starterJSONFile(path string, v any) StarterFile {
	b, _ := json.MarshalIndent(v, "", "  ")
	return StarterFile{
		Path:    path,
		MIME:    "application/json",
		Content: string(b) + "\n",
	}
}

func cleanStarterTitle(title, fallback string) string {
	t := strings.TrimSpace(title)
	if t == "" {
		return fallback
	}
	return t
}

type starterBoardViewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

type starterBoardTitleElement struct {
	ID      string  `json:"id"`
	Type    string  `json:"type"`
	Variant string  `json:"variant"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Label   string  `json:"label"`
}

type starterBoardStickyElement struct {
	ID    string  `json:"id"`
	Type  string  `json:"type"`
	Shape string  `json:"shape"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Title string  `json:"title"`
	Body  string  `json:"body"`
}

type starterBoardDoc struct {
	Version  int                        `json:"version"`
	Grid     string                     `json:"grid"`
	Theme    string                     `json:"theme"`
	Viewport starterBoardViewport       `json:"viewport"`
	Elements map[string]json.RawMessage `json:"elements"`
}

type starterMediaDoc struct {
	Version     uint32              `json:"version"`
	Title       string              `json:"title"`
	MediaKind   string              `json:"mediaKind"`
	Caption     string              `json:"caption"`
	DurationSec *float64            `json:"durationSec"`
	PosterAsset *string             `json:"posterAsset"`
	Items       []MediaDocumentItem `json:"items"`
}

// StarterFilesForType returns the initial `structure/*` starter files for noteType.
func StarterFilesForType(noteType protocol.NoteType, title string) []StarterFile {
	switch noteType {
	case protocol.NoteTypeDoc:
		label := cleanStarterTitle(title, "Untitled Doc")
		doc := DocDocument{
			Version: DocSchemaVersion,
			Blocks: []protocol.DocBlock{
				{
					ID: "b1",
					Kind: protocol.BlockKind{
						Type:    protocol.BlockKindTypeHeading,
						Heading: &protocol.BlockHeading{Level: 1, Text: label},
					},
				},
				{
					ID: "b2",
					Kind: protocol.BlockKind{
						Type:  protocol.BlockKindTypeProse,
						Prose: &protocol.BlockText{Text: ""},
					},
				},
			},
		}
		enc, _ := SerializeDocDocument(&doc)
		return []StarterFile{{
			Path:    DocFilePath,
			MIME:    "application/json",
			Content: enc,
		}}

	case protocol.NoteTypeBase:
		doc := BaseDocumentForTemplate(protocol.BaseTemplateKindBlank, title)
		enc, _ := SerializeBaseDocument(&doc)
		return []StarterFile{{
			Path:    BaseFilePath,
			MIME:    "application/json",
			Content: enc,
		}}

	case protocol.NoteTypeCanvas:
		label := cleanStarterTitle(title, "Untitled Canvas")
		t1, _ := json.Marshal(starterBoardTitleElement{
			ID: "t1", Type: "text", Variant: "title",
			X: 80, Y: 40, W: 640, H: 54, Label: label,
		})
		return []StarterFile{starterJSONFile(BoardFilePath, starterBoardDoc{
			Version:  1,
			Grid:     "architectural",
			Theme:    "warm",
			Viewport: starterBoardViewport{X: 0, Y: 0, Zoom: 1},
			Elements: map[string]json.RawMessage{"t1": t1},
		})}

	case protocol.NoteTypeMedia:
		label := cleanStarterTitle(title, "Untitled Media")
		return []StarterFile{starterJSONFile(MediaFilePath, starterMediaDoc{
			Version:   MediaSchemaVersion,
			Title:     label,
			MediaKind: "audio",
			Caption:   "",
			Items:     []MediaDocumentItem{},
		})}

	default:
		return StarterFilesForType(protocol.NoteTypeDoc, title)
	}
}

func starterBaseCol(id, name string, kind protocol.BaseColumnKind, width uint32) protocol.BaseColumn {
	w := width
	return protocol.BaseColumn{
		ID:    id,
		Name:  name,
		Kind:  kind,
		Width: &w,
	}
}

func starterPrimaryCol(id, name string, width uint32) protocol.BaseColumn {
	c := starterBaseCol(id, name, protocol.BaseColumnKindText, width)
	c.IsPrimary = boolPtr(true)
	c.Frozen = boolPtr(true)
	c.Constraints = &protocol.BaseColumnConstraints{Required: boolPtr(true)}
	return c
}

func starterOpt(value, label, color string) protocol.BaseSelectOption {
	return protocol.BaseSelectOption{
		Value: value,
		Label: strPtr(label),
		Color: strPtr(color),
	}
}

func starterProg(cur float64, total *float64) protocol.BaseCellValue {
	var tot *protocol.JsNumber
	if total != nil {
		v := protocol.JsNumber(*total)
		tot = &v
	}
	return protocol.BaseCellValue{
		Tag: protocol.BaseCellValueTagProgress,
		Progress: &protocol.BaseCellProgress{
			Current: protocol.JsNumber(cur),
			Total:   tot,
		},
	}
}

func starterStrs(items ...string) protocol.BaseCellValue {
	return protocol.BaseCellValue{
		Tag:     protocol.BaseCellValueTagStrings,
		Strings: items,
	}
}

func starterRow(id string, ts int64, cells map[string]protocol.BaseCellValue) protocol.BaseRow {
	return protocol.BaseRow{
		ID:        id,
		Cells:     cells,
		CreatedAt: ts,
		UpdatedAt: ts,
	}
}

func starterView(id, name string, kind protocol.BaseViewKind) protocol.BaseViewConfig {
	return protocol.BaseViewConfig{
		ID:   id,
		Name: name,
		Kind: kind,
	}
}

func starterBaseDoc(
	name string,
	cols []protocol.BaseColumn,
	rows []protocol.BaseRow,
	views []protocol.BaseViewConfig,
	dec *protocol.BaseDecoration,
) BaseDocument {
	return BaseDocument{
		Version: BaseSchemaVersion,
		Sheets: []protocol.BaseSheet{{
			ID:         "sheet1",
			Name:       name,
			Columns:    cols,
			Rows:       rows,
			Views:      views,
			Decoration: dec,
		}},
	}
}

func starterDecoration(cover string, focalY float64, icon, accent, subtitle string) *protocol.BaseDecoration {
	fy := protocol.JsNumber(focalY)
	return &protocol.BaseDecoration{
		CoverAsset:  strPtr(cover),
		CoverFocalY: &fy,
		Icon:        strPtr(icon),
		Accent:      strPtr(accent),
		Subtitle:    strPtr(subtitle),
	}
}

// BaseDocumentForTemplate builds a rich starter BaseDocument for one of the BaseTemplateKind presets.
func BaseDocumentForTemplate(template protocol.BaseTemplateKind, title string) BaseDocument {
	strict := &protocol.BaseColumnConstraints{StrictOptions: boolPtr(true)}
	rating5 := uint8(5)
	min0 := protocol.JsNumber(0)
	f610 := 610.0
	f368 := 368.0
	f100 := 100.0

	var doc BaseDocument
	switch template {
	case protocol.BaseTemplateKindBookShelf:
		statusOpts := []protocol.BaseSelectOption{
			starterOpt("want", "想读", "stone"),
			starterOpt("reading", "在读", "amber"),
			starterOpt("finished", "已读", "green"),
			starterOpt("dropped", "搁置", "red"),
		}
		tagOpts := []protocol.BaseSelectOption{
			starterOpt("systems", "Systems", "blue"),
			starterOpt("design", "Design", "amber"),
			starterOpt("fiction", "Fiction", "green"),
			starterOpt("history", "History", "stone"),
		}
		statusCol := starterBaseCol("c_status", "状态", protocol.BaseColumnKindSelect, 110)
		statusCol.Options = &statusOpts
		statusCol.Constraints = strict
		ratingCol := starterBaseCol("c_rating", "评分", protocol.BaseColumnKindRating, 120)
		ratingCol.Constraints = &protocol.BaseColumnConstraints{RatingMax: &rating5}
		tagsCol := starterBaseCol("c_tags", "标签", protocol.BaseColumnKindMultiSelect, 150)
		tagsCol.Options = &tagOpts
		tagsCol.Constraints = &protocol.BaseColumnConstraints{AllowCreateOption: boolPtr(true)}

		ar := protocol.BaseGalleryAspectRatioPortrait2x3
		fit := protocol.BaseGalleryFitCover
		cs := protocol.BaseGalleryCardSizeMd
		vis := []string{"c_author", "c_rating", "c_progress", "c_status"}
		galView := starterView("v_gallery", "书架", protocol.BaseViewKindGallery)
		galView.Gallery = &protocol.BaseGalleryConfig{
			CoverColumnId:  strPtr("c_cover"),
			AspectRatio:    &ar,
			Fit:            &fit,
			CardSize:       &cs,
			VisibleColumns: &vis,
			ShowSubtitle:   boolPtr(true),
		}
		boardView := starterView("v_board", "按阅读状态", protocol.BaseViewKindBoard)
		boardView.GroupBy = strPtr("c_status")

		doc = starterBaseDoc(
			cleanStarterTitle(title, "Personal Bookshelf"),
			[]protocol.BaseColumn{
				starterPrimaryCol("c_title", "书名", 250),
				starterBaseCol("c_author", "作者", protocol.BaseColumnKindText, 150),
				starterBaseCol("c_cover", "封面", protocol.BaseColumnKindMedia, 110),
				statusCol, ratingCol,
				starterBaseCol("c_progress", "阅读进度", protocol.BaseColumnKindProgress, 150),
				tagsCol,
				starterBaseCol("c_link", "豆瓣 / 链接", protocol.BaseColumnKindUrl, 190),
				starterBaseCol("c_read_at", "日期", protocol.BaseColumnKindDate, 130),
			},
			[]protocol.BaseRow{
				starterRow("r1", 1, map[string]protocol.BaseCellValue{
					"c_title":    TextCell("Designing Data-Intensive Applications"),
					"c_author":   TextCell("Martin Kleppmann"),
					"c_status":   TextCell("reading"),
					"c_rating":   NumberCell(5),
					"c_progress": starterProg(340, &f610),
					"c_tags":     starterStrs("systems"),
					"c_link":     TextCell("https://dataintensive.net"),
					"c_read_at":  TextCell("2026-11-10"),
				}),
				starterRow("r2", 2, map[string]protocol.BaseCellValue{
					"c_title":    TextCell("The Design of Everyday Things"),
					"c_author":   TextCell("Don Norman"),
					"c_status":   TextCell("finished"),
					"c_rating":   NumberCell(5),
					"c_progress": starterProg(368, &f368),
					"c_tags":     starterStrs("design"),
					"c_link":     TextCell("https://book.douban.com/subject/26430183/"),
					"c_read_at":  TextCell("2026-10-18"),
				}),
			},
			[]protocol.BaseViewConfig{
				galView,
				starterView("v_table", "书目表", protocol.BaseViewKindTable),
				boardView,
			},
			starterDecoration("preset:morning", 0.45, "notes", "wheat", "Curated personal bookshelf — covers, reading progress, ratings & row notes"),
		)

	case protocol.BaseTemplateKindGameLibrary:
		platOpts := []protocol.BaseSelectOption{
			starterOpt("pc", "PC / Steam", "blue"),
			starterOpt("switch", "Switch", "red"),
			starterOpt("ps5", "PS5", "stone"),
			starterOpt("mac", "macOS", "green"),
		}
		statusOpts := []protocol.BaseSelectOption{
			starterOpt("backlog", "待玩", "stone"),
			starterOpt("playing", "游玩中", "amber"),
			starterOpt("completed", "已通关", "green"),
			starterOpt("plat", "全成就", "wheat"),
		}
		platCol := starterBaseCol("c_platform", "平台", protocol.BaseColumnKindSelect, 130)
		platCol.Options = &platOpts
		platCol.Constraints = strict
		statusCol := starterBaseCol("c_status", "状态", protocol.BaseColumnKindSelect, 120)
		statusCol.Options = &statusOpts
		statusCol.Constraints = strict
		ratingCol := starterBaseCol("c_rating", "评分", protocol.BaseColumnKindRating, 120)
		ratingCol.Constraints = &protocol.BaseColumnConstraints{RatingMax: &rating5}
		hoursCol := starterBaseCol("c_hours", "时长 (h)", protocol.BaseColumnKindNumber, 100)
		hoursCol.Constraints = &protocol.BaseColumnConstraints{Min: &min0}

		ar := protocol.BaseGalleryAspectRatioLandscape16x9
		fit := protocol.BaseGalleryFitCover
		cs := protocol.BaseGalleryCardSizeMd
		vis := []string{"c_platform", "c_rating", "c_progress", "c_hours"}
		galView := starterView("v_gallery", "游戏墙", protocol.BaseViewKindGallery)
		galView.Gallery = &protocol.BaseGalleryConfig{
			CoverColumnId:  strPtr("c_cover"),
			AspectRatio:    &ar,
			Fit:            &fit,
			CardSize:       &cs,
			VisibleColumns: &vis,
			ShowSubtitle:   boolPtr(true),
		}
		boardView := starterView("v_board", "按游玩进度", protocol.BaseViewKindBoard)
		boardView.GroupBy = strPtr("c_status")

		doc = starterBaseDoc(
			cleanStarterTitle(title, "Game Collection"),
			[]protocol.BaseColumn{
				starterPrimaryCol("c_title", "游戏名", 240),
				starterBaseCol("c_cover", "封面胶囊", protocol.BaseColumnKindMedia, 120),
				platCol, statusCol, ratingCol,
				starterBaseCol("c_progress", "完成度", protocol.BaseColumnKindProgress, 150),
				hoursCol,
				starterBaseCol("c_store", "Steam 商店", protocol.BaseColumnKindUrl, 200),
			},
			[]protocol.BaseRow{
				starterRow("r1", 1, map[string]protocol.BaseCellValue{
					"c_title":    TextCell("Hollow Knight"),
					"c_platform": TextCell("pc"),
					"c_status":   TextCell("completed"),
					"c_rating":   NumberCell(5),
					"c_progress": starterProg(100, &f100),
					"c_hours":    NumberCell(48),
					"c_store":    TextCell("https://store.steampowered.com/app/367520/"),
				}),
				starterRow("r2", 2, map[string]protocol.BaseCellValue{
					"c_title":    TextCell("Balatro"),
					"c_platform": TextCell("switch"),
					"c_status":   TextCell("playing"),
					"c_rating":   NumberCell(5),
					"c_progress": starterProg(65, &f100),
					"c_hours":    NumberCell(32),
					"c_store":    TextCell("https://store.steampowered.com/app/2379780/"),
				}),
			},
			[]protocol.BaseViewConfig{
				galView,
				starterView("v_table", "清单", protocol.BaseViewKindTable),
				boardView,
			},
			starterDecoration("preset:evening", 0.5, "farm", "water", "16:9 wide game capsules, platforms, playtime & Steam store links"),
		)

	case protocol.BaseTemplateKindWatchlist:
		kindOpts := []protocol.BaseSelectOption{
			starterOpt("film", "Film", "berry"),
			starterOpt("series", "Series", "blue"),
			starterOpt("talk", "Talk", "amber"),
		}
		statusOpts := []protocol.BaseSelectOption{
			starterOpt("queue", "想看", "stone"),
			starterOpt("watching", "在看", "amber"),
			starterOpt("watched", "已看", "green"),
		}
		kindCol := starterBaseCol("c_kind", "类别", protocol.BaseColumnKindSelect, 110)
		kindCol.Options = &kindOpts
		statusCol := starterBaseCol("c_status", "状态", protocol.BaseColumnKindSelect, 110)
		statusCol.Options = &statusOpts

		ar := protocol.BaseGalleryAspectRatioPortrait2x3
		fit := protocol.BaseGalleryFitCover
		cs := protocol.BaseGalleryCardSizeMd
		galView := starterView("v_gallery", "海报墙", protocol.BaseViewKindGallery)
		galView.Gallery = &protocol.BaseGalleryConfig{
			CoverColumnId: strPtr("c_poster"),
			AspectRatio:   &ar,
			Fit:           &fit,
			CardSize:      &cs,
			ShowSubtitle:  boolPtr(true),
		}
		doc = starterBaseDoc(
			cleanStarterTitle(title, "Watchlist"),
			[]protocol.BaseColumn{
				starterPrimaryCol("c_title", "片名", 240),
				starterBaseCol("c_poster", "海报", protocol.BaseColumnKindMedia, 110),
				kindCol, statusCol,
				starterBaseCol("c_rating", "评分", protocol.BaseColumnKindRating, 120),
				starterBaseCol("c_progress", "进度", protocol.BaseColumnKindProgress, 140),
				starterBaseCol("c_url", "链接", protocol.BaseColumnKindUrl, 180),
			},
			[]protocol.BaseRow{
				starterRow("r1", 1, map[string]protocol.BaseCellValue{
					"c_title":    TextCell("Spirited Away"),
					"c_kind":     TextCell("film"),
					"c_status":   TextCell("watched"),
					"c_rating":   NumberCell(5),
					"c_progress": starterProg(100, nil),
					"c_url":      TextCell("https://movie.douban.com/subject/1291561/"),
				}),
			},
			[]protocol.BaseViewConfig{
				galView,
				starterView("v_table", "片单", protocol.BaseViewKindTable),
			},
			starterDecoration("preset:night", 0.45, "video", "berry", "Curated films, series & talks watchlist"),
		)

	case protocol.BaseTemplateKindAcceptance:
		doc = AcceptanceBaseDocument(protocol.AcceptancePresetGeneral, nil, nil, 0)
	case protocol.BaseTemplateKindUiReview:
		doc = AcceptanceBaseDocument(protocol.AcceptancePresetUiReview, nil, nil, 0)
	default: // Blank
		label := cleanStarterTitle(title, "未命名多维表")
		titleCol := starterBaseCol("c_title", "标题", protocol.BaseColumnKindText, 260)
		titleCol.IsPrimary = boolPtr(true)
		statusOpts := []protocol.BaseSelectOption{
			starterOpt("todo", "待办", "stone"),
			starterOpt("doing", "进行中", "amber"),
			starterOpt("done", "已完成", "green"),
		}
		statusCol := starterBaseCol("c_status", "状态", protocol.BaseColumnKindSelect, 140)
		statusCol.Options = &statusOpts
		boardView := starterView("v_board", "Board", protocol.BaseViewKindBoard)
		boardView.GroupBy = strPtr("c_status")
		doc = starterBaseDoc(
			label,
			[]protocol.BaseColumn{
				titleCol,
				statusCol,
				starterBaseCol("c_issue", "工单", protocol.BaseColumnKindIssueRef, 140),
			},
			[]protocol.BaseRow{
				starterRow("r1", 0, map[string]protocol.BaseCellValue{
					"c_title":  TextCell(label + " - 第一条记录"),
					"c_status": TextCell("todo"),
				}),
			},
			[]protocol.BaseViewConfig{
				starterView("v_table", "表格", protocol.BaseViewKindTable),
				boardView,
			},
			nil,
		)
	}

	for i := range doc.Sheets {
		EnsurePrimaryColumn(&doc.Sheets[i])
	}
	return doc
}

// MarkdownEntryContent builds the initial entry file content for a note seeded from Markdown.
func MarkdownEntryContent(noteType protocol.NoteType, title, markdown string) string {
	label := cleanStarterTitle(title, protocol.TypeSpec(noteType).Slug)
	switch noteType {
	case protocol.NoteTypeDoc:
		doc := DocDocument{Version: DocSchemaVersion, Blocks: MarkdownToBlocks(markdown)}
		enc, _ := SerializeDocDocument(&doc)
		return enc
	case protocol.NoteTypeBase:
		doc := starterBaseDoc(
			label,
			[]protocol.BaseColumn{
				starterBaseCol("c_title", "标题", protocol.BaseColumnKindText, 240),
				starterBaseCol("c_notes", "备注", protocol.BaseColumnKindText, 360),
			},
			[]protocol.BaseRow{
				starterRow("r1", 0, map[string]protocol.BaseCellValue{
					"c_title": TextCell(label),
					"c_notes": TextCell(markdown),
				}),
			},
			[]protocol.BaseViewConfig{starterView("v_table", "表格", protocol.BaseViewKindTable)},
			nil,
		)
		EnsurePrimaryColumn(&doc.Sheets[0])
		enc, _ := SerializeBaseDocument(&doc)
		return enc
	case protocol.NoteTypeCanvas:
		t1, _ := json.Marshal(starterBoardTitleElement{
			ID: "t1", Type: "text", Variant: "title",
			X: 80, Y: 40, W: 640, H: 54, Label: label,
		})
		c1, _ := json.Marshal(starterBoardStickyElement{
			ID: "c1", Type: "shape", Shape: "sticky",
			X: 80, Y: 120, W: 420, H: 220, Title: label, Body: markdown,
		})
		return starterJSONFile(BoardFilePath, starterBoardDoc{
			Version:  1,
			Grid:     "architectural",
			Theme:    "warm",
			Viewport: starterBoardViewport{X: 0, Y: 0, Zoom: 1},
			Elements: map[string]json.RawMessage{"t1": t1, "c1": c1},
		}).Content
	case protocol.NoteTypeMedia:
		return starterJSONFile(MediaFilePath, starterMediaDoc{
			Version:   MediaSchemaVersion,
			Title:     label,
			MediaKind: "audio",
			Caption:   markdown,
			Items:     []MediaDocumentItem{},
		}).Content
	default:
		return MarkdownEntryContent(protocol.NoteTypeDoc, title, markdown)
	}
}

// StarterDirectoryFor builds the complete starter directory (`manifest.json`, dirs, `structure/*`).
func StarterDirectoryFor(id string, noteType protocol.NoteType, title string) StarterDirectory {
	spec := protocol.TypeSpec(noteType)
	label := cleanStarterTitle(title, spec.Slug)
	structureFiles := StarterFilesForType(noteType, label)
	manifest := DefaultManifest(id, noteType, label)
	manifest.Files = make([]string, len(structureFiles))
	for i, f := range structureFiles {
		manifest.Files[i] = f.Path
	}
	manifestJSON, _ := SerializeManifest(&manifest)
	files := make([]StarterFile, 0, len(structureFiles)+1)
	files = append(files, StarterFile{
		Path:    ManifestFile,
		MIME:    "application/json",
		Content: manifestJSON,
	})
	files = append(files, structureFiles...)
	return StarterDirectory{
		Manifest: manifest,
		Dirs:     append([]string(nil), spec.DefaultDirs...),
		Files:    files,
	}
}
