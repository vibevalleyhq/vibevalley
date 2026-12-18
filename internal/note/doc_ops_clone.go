package note

import (
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func cloneValPtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneSlicePtr[T any](p *[]T) *[]T {
	if p == nil {
		return nil
	}
	cp := append([]T(nil), (*p)...)
	return &cp
}

type blockKindCloner func(k protocol.BlockKind, out *protocol.BlockKind)

func deepCloneBlockKind(k protocol.BlockKind) protocol.BlockKind {
	out := protocol.BlockKind{Type: k.Type}
	if fn, ok := blockKindCloners[k.Type]; ok {
		fn(k, &out)
	}
	return out
}

var blockKindCloners = map[protocol.BlockKindType]blockKindCloner{
	protocol.BlockKindTypeProse:       func(k protocol.BlockKind, out *protocol.BlockKind) { out.Prose = cloneValPtr(k.Prose) },
	protocol.BlockKindTypeHeading:     func(k protocol.BlockKind, out *protocol.BlockKind) { out.Heading = cloneValPtr(k.Heading) },
	protocol.BlockKindTypeBulleted:    func(k protocol.BlockKind, out *protocol.BlockKind) { out.Bulleted = cloneValPtr(k.Bulleted) },
	protocol.BlockKindTypeNumbered:    func(k protocol.BlockKind, out *protocol.BlockKind) { out.Numbered = cloneValPtr(k.Numbered) },
	protocol.BlockKindTypeTodo:        func(k protocol.BlockKind, out *protocol.BlockKind) { out.Todo = cloneValPtr(k.Todo) },
	protocol.BlockKindTypeCallout:     cloneBlockCallout,
	protocol.BlockKindTypeCode:        cloneBlockCode,
	protocol.BlockKindTypeKpi:         cloneBlockKpi,
	protocol.BlockKindTypeChart:       cloneBlockChart,
	protocol.BlockKindTypeDiagram:     cloneBlockDiagram,
	protocol.BlockKindTypeCompare:     cloneBlockCompare,
	protocol.BlockKindTypeMedia:       cloneBlockMedia,
	protocol.BlockKindTypePreview:     cloneBlockPreview,
	protocol.BlockKindTypeBaseEmbed:   cloneBlockBaseEmbed,
	protocol.BlockKindTypeIssueCard:   func(k protocol.BlockKind, out *protocol.BlockKind) { out.IssueCard = cloneValPtr(k.IssueCard) },
	protocol.BlockKindTypeIssueList:   cloneBlockIssueList,
	protocol.BlockKindTypeColumn:      cloneBlockColumn,
	protocol.BlockKindTypePageBreak:   cloneBlockPageBreak,
	protocol.BlockKindTypeQuote:       cloneBlockQuote,
	protocol.BlockKindTypeToggle:      func(k protocol.BlockKind, out *protocol.BlockKind) { out.Toggle = cloneValPtr(k.Toggle) },
	protocol.BlockKindTypeTable:       cloneBlockTable,
	protocol.BlockKindTypeBookmark:    cloneBlockBookmark,
	protocol.BlockKindTypeToc:         cloneBlockToc,
	protocol.BlockKindTypeMath:        cloneBlockMath,
	protocol.BlockKindTypeSvgArtifact: cloneBlockSvgArtifact,
	protocol.BlockKindTypeEmbed:       cloneBlockEmbed,
	protocol.BlockKindTypeMotionScene: cloneBlockMotionScene,
	protocol.BlockKindTypeWidget:      cloneBlockWidget,
}

func cloneBlockCallout(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Callout == nil {
		return
	}
	cp := *k.Callout
	cp.Title = cloneStringPtr(k.Callout.Title)
	out.Callout = &cp
}

func cloneBlockCode(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Code == nil {
		return
	}
	cp := *k.Code
	cp.Language = cloneStringPtr(k.Code.Language)
	out.Code = &cp
}

func cloneBlockKpi(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Kpi == nil {
		return
	}
	items := make([]protocol.DocKpiItem, len(k.Kpi.Items))
	for i, it := range k.Kpi.Items {
		cp := it
		cp.Delta = cloneStringPtr(it.Delta)
		cp.Tone = cloneValPtr(it.Tone)
		items[i] = cp
	}
	out.Kpi = &protocol.BlockKpi{Items: items}
}

func cloneBlockChart(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Chart == nil {
		return
	}
	labels := append([]string(nil), k.Chart.Labels...)
	series := make([]protocol.DocChartSeries, len(k.Chart.Series))
	for i, s := range k.Chart.Series {
		series[i] = protocol.DocChartSeries{
			Name: s.Name,
			Data: append([]protocol.JsNumber(nil), s.Data...),
		}
	}
	out.Chart = &protocol.BlockChart{
		Title:  cloneStringPtr(k.Chart.Title),
		Kind:   k.Chart.Kind,
		Labels: labels,
		Series: series,
	}
}

func cloneBlockDiagram(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Diagram == nil {
		return
	}
	out.Diagram = &protocol.BlockDiagram{
		Title:  cloneStringPtr(k.Diagram.Title),
		Source: k.Diagram.Source,
	}
}

func cloneBlockCompare(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Compare == nil {
		return
	}
	out.Compare = &protocol.BlockCompare{
		Title:       cloneStringPtr(k.Compare.Title),
		BeforeLabel: k.Compare.BeforeLabel,
		AfterLabel:  k.Compare.AfterLabel,
		BeforeAsset: k.Compare.BeforeAsset,
		AfterAsset:  k.Compare.AfterAsset,
		Annotations: cloneMediaAnnotationsPtr(k.Compare.Annotations),
	}
}

func cloneBlockMedia(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Media == nil {
		return
	}
	out.Media = &protocol.BlockMedia{
		MediaKind:   k.Media.MediaKind,
		Src:         k.Media.Src,
		Caption:     cloneStringPtr(k.Media.Caption),
		Annotations: cloneMediaAnnotationsPtr(k.Media.Annotations),
	}
}

func cloneBlockPreview(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Preview == nil {
		return
	}
	out.Preview = &protocol.BlockPreview{
		Entry:  k.Preview.Entry,
		Height: cloneUint32Ptr(k.Preview.Height),
		Title:  cloneStringPtr(k.Preview.Title),
	}
}

func cloneBlockBaseEmbed(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.BaseEmbed == nil {
		return
	}
	out.BaseEmbed = &protocol.BlockBaseEmbed{
		NoteId:  k.BaseEmbed.NoteId,
		SheetId: cloneStringPtr(k.BaseEmbed.SheetId),
		ViewId:  cloneStringPtr(k.BaseEmbed.ViewId),
	}
}

func cloneBlockIssueList(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.IssueList == nil {
		return
	}
	out.IssueList = &protocol.BlockIssueList{
		Repo:   cloneStringPtr(k.IssueList.Repo),
		Status: cloneValPtr(k.IssueList.Status),
		Tag:    cloneStringPtr(k.IssueList.Tag),
		Limit:  cloneUint32Ptr(k.IssueList.Limit),
	}
}

func cloneBlockColumn(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Column == nil {
		return
	}
	out.Column = &protocol.BlockColumn{
		WidthRatio: cloneJsNumberPtr(k.Column.WidthRatio),
	}
}

func cloneBlockPageBreak(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.PageBreak == nil {
		return
	}
	out.PageBreak = &protocol.BlockPageBreak{
		Title:        cloneStringPtr(k.PageBreak.Title),
		SpeakerNotes: cloneStringPtr(k.PageBreak.SpeakerNotes),
	}
}

func cloneBlockQuote(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Quote == nil {
		return
	}
	out.Quote = &protocol.BlockQuote{
		Text:        k.Quote.Text,
		Attribution: cloneStringPtr(k.Quote.Attribution),
	}
}

func cloneBlockTable(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Table == nil {
		return
	}
	rows := make([][]string, len(k.Table.Rows))
	for i, r := range k.Table.Rows {
		rows[i] = append([]string(nil), r...)
	}
	out.Table = &protocol.BlockTable{
		Headers:      append([]string(nil), k.Table.Headers...),
		Rows:         rows,
		Alignments:   cloneSlicePtr(k.Table.Alignments),
		ColumnWidths: cloneSlicePtr(k.Table.ColumnWidths),
		RowHeights:   cloneSlicePtr(k.Table.RowHeights),
	}
}

func cloneBlockBookmark(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Bookmark == nil {
		return
	}
	out.Bookmark = &protocol.BlockBookmark{
		Url:         k.Bookmark.Url,
		Title:       cloneStringPtr(k.Bookmark.Title),
		Description: cloneStringPtr(k.Bookmark.Description),
	}
}

func cloneBlockToc(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Toc == nil {
		return
	}
	out.Toc = &protocol.BlockToc{
		MaxLevel: cloneUint8Ptr(k.Toc.MaxLevel),
	}
}

func cloneBlockMath(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Math == nil {
		return
	}
	out.Math = &protocol.BlockMath{
		Expression: k.Math.Expression,
		Display:    cloneBoolPtr(k.Math.Display),
	}
}

func cloneBlockSvgArtifact(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.SvgArtifact == nil {
		return
	}
	out.SvgArtifact = &protocol.BlockSvgArtifact{
		Title:       cloneStringPtr(k.SvgArtifact.Title),
		SvgMarkup:   k.SvgArtifact.SvgMarkup,
		Steps:       cloneSvgArtifactSteps(k.SvgArtifact.Steps),
		Annotations: cloneSvgNodeAnnotations(k.SvgArtifact.Annotations),
		WidgetSpec:  cloneStringPtr(k.SvgArtifact.WidgetSpec),
	}
}

func cloneSvgArtifactSteps(steps *[]protocol.SvgArtifactStep) *[]protocol.SvgArtifactStep {
	if steps == nil {
		return nil
	}
	cp := make([]protocol.SvgArtifactStep, len(*steps))
	for i, st := range *steps {
		cp[i] = protocol.SvgArtifactStep{
			Step:       st.Step,
			Title:      st.Title,
			Summary:    cloneStringPtr(st.Summary),
			FocusNodes: cloneSlicePtr(st.FocusNodes),
		}
	}
	return &cp
}

func cloneSvgNodeAnnotations(anns *[]protocol.SvgNodeAnnotation) *[]protocol.SvgNodeAnnotation {
	if anns == nil {
		return nil
	}
	cp := make([]protocol.SvgNodeAnnotation, len(*anns))
	for i, a := range *anns {
		cp[i] = protocol.SvgNodeAnnotation{
			NodeId:         a.NodeId,
			Title:          a.Title,
			Detail:         a.Detail,
			Badge:          cloneStringPtr(a.Badge),
			Link:           cloneStringPtr(a.Link),
			StatePatchJson: cloneStringPtr(a.StatePatchJson),
		}
	}
	return &cp
}

func cloneBlockEmbed(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Embed == nil {
		return
	}
	out.Embed = &protocol.BlockEmbed{
		Url:     k.Embed.Url,
		Mode:    cloneValPtr(k.Embed.Mode),
		Meta:    cloneEmbedMeta(k.Embed.Meta),
		Caption: cloneStringPtr(k.Embed.Caption),
	}
}

func cloneEmbedMeta(m *protocol.EmbedMeta) *protocol.EmbedMeta {
	if m == nil {
		return nil
	}
	return &protocol.EmbedMeta{
		Provider:     m.Provider,
		CanonicalUrl: m.CanonicalUrl,
		EmbedUrl:     cloneStringPtr(m.EmbedUrl),
		Title:        cloneStringPtr(m.Title),
		Description:  cloneStringPtr(m.Description),
		AuthorName:   cloneStringPtr(m.AuthorName),
		AuthorHandle: cloneStringPtr(m.AuthorHandle),
		AvatarUrl:    cloneStringPtr(m.AvatarUrl),
		SiteName:     cloneStringPtr(m.SiteName),
		ThumbnailUrl: cloneStringPtr(m.ThumbnailUrl),
		FaviconUrl:   cloneStringPtr(m.FaviconUrl),
		PublishedAt:  cloneStringPtr(m.PublishedAt),
		DurationSecs: cloneUint32Ptr(m.DurationSecs),
		StartSecs:    cloneUint32Ptr(m.StartSecs),
		PageNum:      cloneUint32Ptr(m.PageNum),
		Bvid:         cloneStringPtr(m.Bvid),
		StatsLabel:   cloneStringPtr(m.StatsLabel),
	}
}

func cloneBlockMotionScene(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.MotionScene == nil {
		return
	}
	out.MotionScene = &protocol.BlockMotionScene{
		Title:          cloneStringPtr(k.MotionScene.Title),
		Source:         k.MotionScene.Source,
		DurationSecs:   cloneJsNumberPtr(k.MotionScene.DurationSecs),
		PosterTimeSecs: cloneJsNumberPtr(k.MotionScene.PosterTimeSecs),
		Height:         cloneUint32Ptr(k.MotionScene.Height),
		Autoplay:       cloneBoolPtr(k.MotionScene.Autoplay),
		LoopPlayback:   cloneBoolPtr(k.MotionScene.LoopPlayback),
	}
}

func cloneBlockWidget(k protocol.BlockKind, out *protocol.BlockKind) {
	if k.Widget == nil {
		return
	}
	var props *map[string]json.RawMessage
	if k.Widget.Props != nil {
		m := make(map[string]json.RawMessage, len(*k.Widget.Props))
		for pk, pv := range *k.Widget.Props {
			m[pk] = append(json.RawMessage(nil), pv...)
		}
		props = &m
	}
	out.Widget = &protocol.BlockWidget{
		WidgetId: k.Widget.WidgetId,
		Title:    cloneStringPtr(k.Widget.Title),
		Source:   cloneStringPtr(k.Widget.Source),
		Props:    props,
		StateKey: cloneStringPtr(k.Widget.StateKey),
		Height:   cloneUint32Ptr(k.Widget.Height),
	}
}
