package whiteboard

import "fmt"

func buildWorkshopDoc(copy *TemplateCopy) BoardDoc {
	isEn := copy.UserLabel == "Dev"
	var boardTitle, boardSub, c1T, c2T, c3T, c4T, c5T string
	var whoTexts, promiseTexts, channelTexts [4]string
	var riskTexts [6]string
	var dates, milestones, leads [3]string
	var proposalNote, kenjiName, rosaName string

	if isEn {
		boardTitle, boardSub = "Client Portal launch workshop", "Fernbrook"
		c1T, c2T, c3T, c4T, c5T = "Who it's for", "What we promise", "Where it shows up", "Open risks", "Launch plan"
		whoTexts = [4]string{
			"Ops leads at 50-500 person shops",
			"Teams texting job photos to clients",
			"Fernbrook Pro accounts",
			"Office managers who send quotes",
		}
		promiseTexts = [4]string{
			"Clients see the tech on the way",
			"Approve and pay from one link",
			"No app to download",
			"Every job photo in one place",
		}
		channelTexts = [4]string{
			"Launch webinar, Nov 18",
			"In-app banner for Pro admins",
			"Email to 4,200 admins",
			"Founder post on LinkedIn",
		}
		riskTexts = [6]string{
			"Payments not live in Canada",
			"Support load in week one",
			"Help articles not translated",
			"No lead for the status page",
			"Decide Canada go-live by Nov 4",
			"Canned replies ready by Nov 11",
		}
		dates = [3]string{"Nov 4", "Nov 11", "Nov 18"}
		milestones = [3]string{
			"Beta opens to 20 Pro customers",
			"Help center live, support trained",
			"Webinar, email and in-app banner",
		}
		leads = [3]string{"Theo", "Nadia", "Rosa"}
		proposalNote = "First moves and dates are my proposals, not agreed. Tell me which to change."
		kenjiName, rosaName = "Kenji", "Rosa"
	} else {
		boardTitle, boardSub = "客户门户启动工作坊", "VibeValley Studio"
		c1T, c2T, c3T, c4T, c5T = "面向人群", "核心承诺", "触达渠道", "待解风险", "上线计划"
		whoTexts = [4]string{
			"50–500 人规模服务机构负责人",
			"习惯发现场照片给客户的团队",
			"Fernbrook 专业版账号",
			"负责报价跟进的运营主管",
		}
		promiseTexts = [4]string{
			"客户实时查看技师在途进度",
			"单条链接完成确认与支付",
			"无需下载额外客户端",
			"现场交付照片集中归档",
		}
		channelTexts = [4]string{
			"11 月 18 日上线发布会",
			"专业版管理员应用内横幅",
			"向 4,200 位管理员发邮件",
			"创始人动态专栏宣发",
		}
		riskTexts = [6]string{
			"加拿大地区支付尚未开通",
			"首周客服咨询压力",
			"帮助中心暂未翻译",
			"状态页尚未定负责人",
			"11 月 4 日前拍板加拿大上线",
			"11 月 11 日前备好标准话术",
		}
		dates = [3]string{"11月4日", "11月11日", "11月18日"}
		milestones = [3]string{
			"向 20 位专业版客户开启内测",
			"帮助中心上线，客服培训完成",
			"发布会、邮件及应用内横幅上线",
		}
		leads = [3]string{"林舟", "苏晴", "陈默"}
		proposalNote = "初版排期与方案是我先拟的建议，还没定稿，告诉我需要改哪几项。"
		kenjiName, rosaName = "林舟", "陈默"
	}

	elements := []ElementRecord{
		NewElementRecord("ws-title", &TextElement{
			X: 56.0, Y: 26.0, W: 720.0, H: 44.0,
			Variant: TextTitle, Label: boardTitle, Align: TextAlignLeft, FontSize: new(float32(26.0)),
		}),
		NewElementRecord("ws-sub", &TextElement{
			X: 56.0, Y: 68.0, W: 360.0, H: 24.0,
			Variant: TextSubtitle, Label: boardSub, Align: TextAlignLeft, FontSize: new(float32(14.0)),
		}),
		NewElementRecord("ws-c-who", &ContainerElement{X: 56.0, Y: 136.0, W: 300.0, H: 244.0, Title: c1T, Fill: FillSide}),
		NewElementRecord("ws-c-promise", &ContainerElement{X: 386.0, Y: 136.0, W: 300.0, H: 244.0, Title: c2T, Fill: FillSide}),
		NewElementRecord("ws-c-channel", &ContainerElement{X: 716.0, Y: 136.0, W: 300.0, H: 244.0, Title: c3T, Fill: FillSide}),
		NewElementRecord("ws-c-risks", &ContainerElement{X: 56.0, Y: 428.0, W: 436.0, H: 224.0, Title: c4T, Fill: FillSide}),
		NewElementRecord("ws-c-plan", &ContainerElement{X: 522.0, Y: 428.0, W: 494.0, H: 224.0, Title: c5T, Fill: FillSide}),
	}

	for i, label := range whoTexts {
		col := float64(i % 2)
		row := float64(i / 2)
		elements = append(elements, tplStickyEl(fmt.Sprintf("ws-who-%d", i+1), Rect2{X: 70.0 + col*142.0, Y: 150.0 + row*112.0, W: 130.0, H: 100.0}, label, FillSun))
	}
	for i, label := range promiseTexts {
		col := float64(i % 2)
		row := float64(i / 2)
		elements = append(elements, tplStickyEl(fmt.Sprintf("ws-promise-%d", i+1), Rect2{X: 400.0 + col*142.0, Y: 150.0 + row*112.0, W: 130.0, H: 100.0}, label, FillLeaf))
	}
	for i, label := range channelTexts {
		col := float64(i % 2)
		row := float64(i / 2)
		elements = append(elements, tplStickyEl(fmt.Sprintf("ws-chan-%d", i+1), Rect2{X: 730.0 + col*142.0, Y: 150.0 + row*112.0, W: 130.0, H: 100.0}, label, FillWater))
	}
	for i, label := range riskTexts {
		col := float64(i % 3)
		row := float64(i / 3)
		elements = append(elements, tplStickyEl(fmt.Sprintf("ws-risk-%d", i+1), Rect2{X: 70.0 + col*140.0, Y: 442.0 + row*102.0, W: 128.0, H: 90.0}, label, FillBerry))
	}

	for i := range 3 {
		rowY := 450.0 + float64(i)*70.0
		tone := FillSide
		if i == 2 {
			tone = FillLavender
		}
		dID := fmt.Sprintf("ws-d-%d", i+1)
		mID := fmt.Sprintf("ws-m-%d", i+1)
		lID := fmt.Sprintf("ws-l-%d", i+1)
		elements = append(elements,
			tplPillEl(dID, Rect2{X: 540.0, Y: rowY, W: 78.0, H: 36.0}, dates[i], tone, false),
			tplPillEl(mID, Rect2{X: 642.0, Y: rowY, W: 266.0, H: 36.0}, milestones[i], tone, true),
			tplPillEl(lID, Rect2{X: 924.0, Y: rowY, W: 74.0, H: 36.0}, leads[i], tone, false),
			tplConnectorArrow(fmt.Sprintf("ws-hd-%d", i+1), dID, AnchorE, mID, AnchorW, ArrowHeadNone),
			tplConnectorArrow(fmt.Sprintf("ws-hl-%d", i+1), mID, AnchorE, lID, AnchorW, ArrowHeadNone),
		)
	}
	elements = append(elements,
		tplConnectorArrow("ws-vd-1", "ws-d-1", AnchorS, "ws-d-2", AnchorN, ArrowHeadArrow),
		tplConnectorArrow("ws-vd-2", "ws-d-2", AnchorS, "ws-d-3", AnchorN, ArrowHeadArrow),
	)

	p1 := DefaultPresence()
	p1.ID, p1.Name, p1.Color, p1.X, p1.Y, p1.Rev = "kenji", kenjiName, PresenceLeaf, 344.0, 388.0, 1
	p2 := DefaultPresence()
	p2.ID, p2.Name, p2.Color, p2.X, p2.Y, p2.Rev = "rosa", rosaName, PresenceBlue, 906.0, 388.0, 1
	p3 := DefaultPresence()
	p3.ID, p3.Name, p3.Color, p3.X, p3.Y, p3.Status, p3.Rev = "orchestrator", copy.OrchestratorLabel, PresenceCoral, 212.0, 658.0, new(proposalNote), 1

	doc := DefaultBoardDoc()
	doc.Meta = BoardMeta{Title: boardTitle, Grid: GridArchitectural}
	doc.Elements = elements
	doc.Presences = []Presence{p1, p2, p3}
	return doc
}
