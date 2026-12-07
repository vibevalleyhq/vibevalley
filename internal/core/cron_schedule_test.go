package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const testSH = "Asia/Shanghai"

func testParseAtSH(t *testing.T, iso string) int64 {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, iso+"+08:00")
	if err != nil {
		t.Fatalf("parse %q: %v", iso, err)
	}
	return parsed.UnixMilli()
}

func testParseMS(t *testing.T, iso string) int64 {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		t.Fatalf("parse %q: %v", iso, err)
	}
	return parsed.UnixMilli()
}

func testMakeCron(t *testing.T) protocol.Cron {
	t.Helper()
	return protocol.Cron{
		Id:      "c1",
		Name:    "测试",
		Text:    "跑一遍测试",
		Channel: "c1",
		When: protocol.CronWhen{
			Kind:  protocol.CronWhenKindDaily,
			Daily: &protocol.CronWhenDaily{Time: "09:00"},
		},
		Tz:      testSH,
		Enabled: true,
		Created: testParseAtSH(t, "2026-10-12T08:00:00"),
		By:      protocol.ActorKindUser,
		Pending: false,
	}
}

func testCronWith(t *testing.T, when protocol.CronWhen) protocol.Cron {
	t.Helper()
	c := testMakeCron(t)
	c.When = when
	return c
}

func testCronExpr(t *testing.T, expr string) protocol.Cron {
	t.Helper()
	return testCronWith(t, protocol.CronWhen{
		Kind: protocol.CronWhenKindCron,
		Cron: &protocol.CronWhenExpr{Expr: expr},
	})
}

func testCronReq(when protocol.CronWhen) protocol.CronRequest {
	return protocol.CronRequest{
		Name: "测试",
		Text: "跑测试",
		When: when,
	}
}

func TestCronDailyAndWeekly(t *testing.T) {
	SetLocale("zh")
	got, ok := NextRun(testMakeCron(t))
	if !ok || got != testParseAtSH(t, "2026-10-12T09:00:00") {
		t.Fatalf("daily first: got (%d, %v)", got, ok)
	}
	c := testMakeCron(t)
	lr := testParseAtSH(t, "2026-10-12T09:00:00")
	c.LastRun = &lr
	got, ok = NextRun(c)
	if !ok || got != testParseAtSH(t, "2026-10-13T09:00:00") {
		t.Fatalf("daily next: got (%d, %v)", got, ok)
	}
	cUTC := testMakeCron(t)
	cUTC.Tz = "UTC"
	got, ok = NextRun(cUTC)
	if !ok || got != testParseMS(t, "2026-10-12T09:00:00Z") {
		t.Fatalf("daily utc: got (%d, %v)", got, ok)
	}
	w1 := testCronWith(t, protocol.CronWhen{
		Kind:   protocol.CronWhenKindWeekly,
		Weekly: &protocol.CronWhenWeekly{Days: []int64{5, 3}, Time: "18:30"},
	})
	got, ok = NextRun(w1)
	if !ok || got != testParseAtSH(t, "2026-10-14T18:30:00") {
		t.Fatalf("weekly wed/fri: got (%d, %v)", got, ok)
	}
	w2 := testCronWith(t, protocol.CronWhen{
		Kind:   protocol.CronWhenKindWeekly,
		Weekly: &protocol.CronWhenWeekly{Days: []int64{0}, Time: "07:00"},
	})
	got, ok = NextRun(w2)
	if !ok || got != testParseAtSH(t, "2026-10-18T07:00:00") {
		t.Fatalf("weekly sun: got (%d, %v)", got, ok)
	}
}

func TestCronEveryAndOnce(t *testing.T) {
	SetLocale("zh")
	every := protocol.CronWhen{
		Kind:  protocol.CronWhenKindEvery,
		Every: &protocol.CronWhenEvery{Minutes: 30},
	}
	got, ok := NextRun(testCronWith(t, every))
	if !ok || got != testParseAtSH(t, "2026-10-12T08:30:00") {
		t.Fatalf("every first: got (%d, %v)", got, ok)
	}
	c := testCronWith(t, every)
	lr := testParseAtSH(t, "2026-10-12T10:00:00")
	c.LastRun = &lr
	got, ok = NextRun(c)
	if !ok || got != testParseAtSH(t, "2026-10-12T10:30:00") {
		t.Fatalf("every next: got (%d, %v)", got, ok)
	}

	onceAt := testParseAtSH(t, "2026-10-12T12:00:00")
	once := testCronWith(t, protocol.CronWhen{
		Kind: protocol.CronWhenKindOnce,
		Once: &protocol.CronWhenOnce{At: onceAt},
	})
	got, ok = NextRun(once)
	if !ok || got != onceAt {
		t.Fatalf("once: got (%d, %v)", got, ok)
	}
	done := once
	doneAt := testParseAtSH(t, "2026-10-12T12:00:05")
	done.LastRun = &doneAt
	done.Enabled = false
	if _, ok := NextRun(done); ok {
		t.Fatalf("done once should have no next run")
	}
	if gotText := NextText(done); gotText != "做过了" {
		t.Fatalf("done text = %q, want 做过了", gotText)
	}
	off := testMakeCron(t)
	off.Enabled = false
	if _, ok := NextRun(off); ok {
		t.Fatalf("disabled cron should have no next run")
	}
}

func TestCronFixedZoneSpellings(t *testing.T) {
	SetLocale("zh")
	whens := []protocol.CronWhen{
		{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "09:00"}},
		{Kind: protocol.CronWhenKindWeekly, Weekly: &protocol.CronWhenWeekly{Days: []int64{1}, Time: "09:00"}},
		{Kind: protocol.CronWhenKindCron, Cron: &protocol.CronWhenExpr{Expr: "0 9 * * 1"}},
	}
	for _, when := range whens {
		for _, tz := range []string{"+08:00", "+0800", "+08", "GMT+08:00"} {
			s := testCronWith(t, when)
			s.Tz = tz
			r := testCronReq(when)
			tzCopy := tz
			r.Tz = &tzCopy
			if prob := CronProblem(r, s.Created); prob != "" {
				t.Fatalf("tz=%q problem=%q", tz, prob)
			}
			got, ok := NextRun(s)
			if !ok || got != testParseAtSH(t, "2026-10-12T09:00:00") {
				t.Fatalf("when=%v tz=%q got (%d, %v)", when.Kind, tz, got, ok)
			}
			if gotText := NextText(s); gotText != "10/12 09:00" {
				t.Fatalf("tz=%q nextText=%q", tz, gotText)
			}
		}
	}
}

func TestCronRequestValidation(t *testing.T) {
	SetLocale("zh")
	now := testParseAtSH(t, "2026-10-12T08:00:00")
	dailyWhen := protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "09:00"}}

	if p := CronProblem(testCronReq(dailyWhen), now); p != "" {
		t.Fatalf("valid daily got %q", p)
	}
	if p := CronProblem(testCronReq(protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "9点"}}), now); !strings.Contains(p, "HH:MM") {
		t.Fatalf("bad time got %q", p)
	}
	if p := CronProblem(testCronReq(protocol.CronWhen{Kind: protocol.CronWhenKindOnce, Once: &protocol.CronWhenOnce{At: now - 1}}), now); !strings.Contains(p, "以后") {
		t.Fatalf("past once got %q", p)
	}
	if p := CronProblem(testCronReq(protocol.CronWhen{Kind: protocol.CronWhenKindEvery, Every: &protocol.CronWhenEvery{Minutes: 0}}), now); !strings.Contains(p, "至少") {
		t.Fatalf("short every got %q", p)
	}
	if p := CronProblem(testCronReq(protocol.CronWhen{Kind: protocol.CronWhenKindWeekly, Weekly: &protocol.CronWhenWeekly{Days: []int64{7}, Time: "09:00"}}), now); !strings.Contains(p, "0 到 6") {
		t.Fatalf("bad weekday got %q", p)
	}
	badTZ := "Mars/Base"
	rBadTZ := testCronReq(dailyWhen)
	rBadTZ.Tz = &badTZ
	if p := CronProblem(rBadTZ, now); !strings.Contains(p, "时区") {
		t.Fatalf("bad tz got %q", p)
	}
	rBlank := testCronReq(dailyWhen)
	rBlank.Text = " "
	if p := CronProblem(rBlank, now); !strings.Contains(p, "做什么") {
		t.Fatalf("blank text got %q", p)
	}
	goodTZ := "+08:00"
	rGoodTZ := testCronReq(dailyWhen)
	rGoodTZ.Tz = &goodTZ
	if p := CronProblem(rGoodTZ, now); p != "" {
		t.Fatalf("+08:00 got %q", p)
	}
	localTZ := "Local"
	rLocal := testCronReq(dailyWhen)
	rLocal.Tz = &localTZ
	if p := CronProblem(rLocal, now); !strings.Contains(p, "时区") {
		t.Fatalf("Local tz got %q", p)
	}
}

func TestCronWhenTextAndNextText(t *testing.T) {
	SetLocale("zh")
	if got := WhenText(protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "09:00"}}, testSH); got != "每天 09:00" {
		t.Fatalf("daily text = %q", got)
	}
	if got := CronWhenText(protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "09:00"}}); got != "每天 09:00" {
		t.Fatalf("CronWhenText daily = %q", got)
	}
	if got := WhenText(protocol.CronWhen{Kind: protocol.CronWhenKindWeekly, Weekly: &protocol.CronWhenWeekly{Days: []int64{3, 1}, Time: "09:00"}}, testSH); got != "每周一、三 09:00" {
		t.Fatalf("weekly text = %q", got)
	}
	if got := WhenText(protocol.CronWhen{Kind: protocol.CronWhenKindEvery, Every: &protocol.CronWhenEvery{Minutes: 120}}, testSH); got != "每 2 小时" {
		t.Fatalf("every 120m = %q", got)
	}
	if got := WhenText(protocol.CronWhen{Kind: protocol.CronWhenKindEvery, Every: &protocol.CronWhenEvery{Minutes: 45}}, testSH); got != "每 45 分钟" {
		t.Fatalf("every 45m = %q", got)
	}
	if got := WhenText(protocol.CronWhen{Kind: protocol.CronWhenKindOnce, Once: &protocol.CronWhenOnce{At: testParseAtSH(t, "2026-01-06T00:03:00")}}, testSH); got != "1/6 00:03 一次" {
		t.Fatalf("once text = %q", got)
	}
	if got := CronNextText(testMakeCron(t), 0); got != "10/12 09:00" {
		t.Fatalf("next text = %q", got)
	}
	off := testMakeCron(t)
	off.Enabled = false
	if got := NextText(off); got != "关着" {
		t.Fatalf("off text = %q", got)
	}
	pending := off
	pending.Pending = true
	if got := NextText(pending); got != "等你同意" {
		t.Fatalf("pending text = %q", got)
	}
}

func TestCronNextRunExpressions(t *testing.T) {
	cases := []struct {
		expr string
		last string
		want string
	}{
		{"0 9 * * 1-5", "", "2026-10-12T09:00:00"},
		{"0 9 * * 1-5", "2026-10-16T09:00:00", "2026-10-19T09:00:00"},
		{"15 * * * *", "", "2026-10-12T08:15:00"},
		{"*/20 8 * * *", "", "2026-10-12T08:20:00"},
		{"0 10 1 * *", "", "2026-11-01T10:00:00"},
		{"0 9 * * 7", "", "2026-10-18T09:00:00"},
		{"0 9 13 * 5", "", "2026-10-13T09:00:00"},
		{"0 9 13 * 5", "2026-10-13T09:00:00", "2026-10-16T09:00:00"},
		{"0 0 29 2 *", "", "2028-02-29T00:00:00"},
		{"0,30 9-10 * * *", "2026-10-12T09:30:00", "2026-10-12T10:00:00"},
	}
	for _, tc := range cases {
		s := testCronExpr(t, tc.expr)
		if tc.last != "" {
			lr := testParseAtSH(t, tc.last)
			s.LastRun = &lr
		}
		got, ok := CronNextAt(s, 0)
		want := testParseAtSH(t, tc.want)
		if !ok || got != want {
			t.Fatalf("%q after %q: got (%d, %v), want %d", tc.expr, tc.last, got, ok, want)
		}
	}
}

func TestCronCalendarKindsAcrossDST(t *testing.T) {
	froms := []int64{
		testParseMS(t, "2026-03-07T12:00:00-05:00"),
		testParseMS(t, "2026-03-08T01:59:00-05:00"),
		testParseMS(t, "2026-10-31T23:00:00-04:00"),
		testParseMS(t, "2026-11-01T01:30:00-04:00"),
	}
	for _, tz := range []string{"America/New_York", testSH} {
		for _, tm := range []string{"02:30", "01:30", "00:00", "23:59"} {
			for _, created := range froms {
				base := testMakeCron(t)
				base.Tz = tz
				base.Created = created

				dailyC := base
				dailyC.When = protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: tm}}
				daily, ok := NextRun(dailyC)
				if !ok {
					t.Fatalf("daily nil for %s %s %d", tz, tm, created)
				}

				weeklyC := base
				weeklyC.When = protocol.CronWhen{Kind: protocol.CronWhenKindWeekly, Weekly: &protocol.CronWhenWeekly{Days: []int64{0, 3}, Time: tm}}
				weekly, okW := NextRun(weeklyC)

				exprPrefix := tm[3:] + " " + tm[:2]
				asCron := func(e string) (int64, bool) {
					cc := base
					cc.When = protocol.CronWhen{Kind: protocol.CronWhenKindCron, Cron: &protocol.CronWhenExpr{Expr: e}}
					return NextRun(cc)
				}
				if got, okC := asCron(exprPrefix + " * * *"); !okC || got != daily {
					t.Fatalf("daily mismatch %s %s %d: %d vs %d", tz, tm, created, got, daily)
				}
				if got, okC := asCron(exprPrefix + " * * 0,3"); okC != okW || got != weekly {
					t.Fatalf("weekly mismatch %s %s %d: (%d,%v) vs (%d,%v)", tz, tm, created, got, okC, weekly, okW)
				}
			}
		}
	}

	// Gap: 02:30 on 2026-03-08 in New York runs at 03:30 EDT.
	gap := testMakeCron(t)
	gap.Tz = "America/New_York"
	gap.Created = testParseMS(t, "2026-03-08T01:59:00-05:00")
	gap.When = protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "02:30"}}
	if got, ok := NextRun(gap); !ok || got != testParseMS(t, "2026-03-08T03:30:00-04:00") {
		t.Fatalf("DST gap got (%d, %v), want %d", got, ok, testParseMS(t, "2026-03-08T03:30:00-04:00"))
	}

	// Fold: 01:30 on 2026-11-01 happens twice; earlier one runs.
	fold := gap
	fold.Created = testParseMS(t, "2026-11-01T00:00:00-04:00")
	fold.When = protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "01:30"}}
	if got, ok := NextRun(fold); !ok || got != testParseMS(t, "2026-11-01T01:30:00-04:00") {
		t.Fatalf("DST fold got (%d, %v), want %d", got, ok, testParseMS(t, "2026-11-01T01:30:00-04:00"))
	}
}

func TestCronExprValidationAndWords(t *testing.T) {
	SetLocale("zh")
	now := testParseAtSH(t, "2026-10-12T08:00:00")
	sh := testSH
	for _, tc := range []struct {
		expr string
		want string
	}{
		{"0 9 * * 1-5", ""},
		{"*/5 * * * *", ""},
		{"0 9 * *", "五段"},
		{"60 * * * *", "分钟"},
		{"0 24 * * *", "小时"},
		{"0 9 0 * *", "日"},
		{"0 9 * 13 *", "月"},
		{"0 9 * * 8", "周几"},
		{"0 9 5-1 * *", "日"},
		{"*/0 * * * *", "分钟"},
		{"a b c d e", "分钟"},
		{"0 0 30 2 *", "永远"},
	} {
		r := testCronReq(protocol.CronWhen{Kind: protocol.CronWhenKindCron, Cron: &protocol.CronWhenExpr{Expr: tc.expr}})
		r.Tz = &sh
		p := CronProblem(r, now)
		if tc.want == "" && p != "" {
			t.Fatalf("%q: unexpected problem %q", tc.expr, p)
		}
		if tc.want != "" && !strings.Contains(p, tc.want) {
			t.Fatalf("%q: problem %q does not contain %q", tc.expr, p, tc.want)
		}
	}

	for _, tc := range []struct {
		expr string
		want string
	}{
		{"0 9 * * *", "每天 09:00"},
		{"0 9 * * 1-5", "工作日 09:00"},
		{"0 10 * * 6,0", "周末 10:00"},
		{"30 18 * * 3,1", "每周一、三 18:30"},
		{"0 7 * * 7", "每周日 07:00"},
		{"0 10 1 * *", "每月 1 号 10:00"},
		{"15 * * * *", "每小时第 15 分"},
		{"*/5 * * * *", "cron */5 * * * *"},
		{"0 9 1 1 *", "cron 0 9 1 1 *"},
		{"bad", "cron bad"},
	} {
		got := WhenText(protocol.CronWhen{Kind: protocol.CronWhenKindCron, Cron: &protocol.CronWhenExpr{Expr: tc.expr}}, testSH)
		if got != tc.want {
			t.Fatalf("%q: got %q, want %q", tc.expr, got, tc.want)
		}
	}
}

func TestCronDueMissedAfterRunNeedsOk(t *testing.T) {
	SetLocale("zh")
	s := testMakeCron(t)
	nine := testParseAtSH(t, "2026-10-12T09:00:00")
	if len(DueCrons([]protocol.Cron{s}, nine-1)) != 0 {
		t.Fatalf("should not be due before nine")
	}
	if len(DueCrons([]protocol.Cron{s}, nine)) != 1 {
		t.Fatalf("should be due at nine")
	}
	if IsCronMissed(s, nine+60_000) {
		t.Fatalf("1m late should not be missed")
	}
	if !IsCronMissed(s, nine+6*60_000) {
		t.Fatalf("6m late should be missed")
	}
	once := testCronWith(t, protocol.CronWhen{Kind: protocol.CronWhenKindOnce, Once: &protocol.CronWhenOnce{At: nine}})
	if AfterCronRun(once, nine).Enabled {
		t.Fatalf("once should be disabled after run")
	}
	if !AfterCronRun(s, nine).Enabled {
		t.Fatalf("daily should stay enabled after run")
	}
	if !strings.Contains(CronDueText(s, true), "补一次") {
		t.Fatalf("missed due text missing 补一次")
	}
	dailyReq := testCronReq(protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "09:00"}})
	if NeedsCronOk(dailyReq, true) {
		t.Fatalf("forUser=true should not need ok")
	}
	if !NeedsCronOk(dailyReq, false) {
		t.Fatalf("recurring cron should need ok")
	}
	onceReq := testCronReq(protocol.CronWhen{Kind: protocol.CronWhenKindOnce, Once: &protocol.CronWhenOnce{At: nine}})
	if NeedsCronOk(onceReq, false) {
		t.Fatalf("plain once should not need ok")
	}
	ag := "lab"
	onceReq.Agent = &ag
	if !NeedsCronOk(onceReq, false) {
		t.Fatalf("once with agent should need ok")
	}
}

func TestScheduleSpansAndRollup(t *testing.T) {
	utc := func(y int, m time.Month, d, h int) int64 {
		return time.Date(y, m, d, h, 0, 0, 0, time.UTC).UnixMilli()
	}
	jsPtr := func(ms int64) *protocol.JsNumber {
		v := protocol.JsNumber(float64(ms))
		return &v
	}

	now := utc(2026, 11, 20, 12)
	explicitSpan := protocol.NewIssue("i-span", 1, "Issue 1", utc(2026, 11, 1, 0))
	explicitSpan.StartAt = jsPtr(utc(2026, 11, 18, 0))
	explicitSpan.DueAt = jsPtr(utc(2026, 11, 22, 0))

	overdueOpen := protocol.NewIssue("i-overdue", 2, "Issue 2", utc(2026, 11, 1, 0))
	overdueOpen.Status = protocol.IssueStatusInProgress
	overdueOpen.DueAt = jsPtr(utc(2026, 11, 19, 0))

	closedPastDue := protocol.NewIssue("i-closed", 3, "Issue 3", utc(2026, 11, 1, 0))
	closedPastDue.Status = protocol.IssueStatusDone
	closedPastDue.StartAt = jsPtr(utc(2026, 11, 10, 0))
	closedPastDue.DueAt = jsPtr(utc(2026, 11, 15, 0))
	closedAt := utc(2026, 11, 14, 0)
	closedPastDue.ClosedAt = &closedAt

	startAndClosed := protocol.NewIssue("i-start-closed", 4, "Issue 4", utc(2026, 11, 1, 0))
	startAndClosed.Status = protocol.IssueStatusDone
	startAndClosed.StartAt = jsPtr(utc(2026, 11, 12, 0))
	scClosed := utc(2026, 11, 16, 0)
	startAndClosed.ClosedAt = &scClosed

	unscheduled := protocol.NewIssue("i-none", 5, "Issue 5", utc(2026, 11, 1, 0))
	unscheduled.Priority = protocol.PriorityUrgent

	sched := ComputeBoardSchedule([]protocol.Issue{explicitSpan, overdueOpen, closedPastDue, startAndClosed, unscheduled}, now)
	if sched.TodayDayMs != utc(2026, 11, 20, 0) {
		t.Fatalf("todayDayMs mismatch: %d", sched.TodayDayMs)
	}
	if !reflect.DeepEqual(sched.UnscheduledIds, []string{"i-none"}) {
		t.Fatalf("unscheduled mismatch: %v", sched.UnscheduledIds)
	}
	var gotIDs []string
	byID := make(map[string]protocol.IssueScheduleSpan)
	for _, s := range sched.Scheduled {
		gotIDs = append(gotIDs, s.IssueId)
		byID[s.IssueId] = s.Span
	}
	if !reflect.DeepEqual(gotIDs, []string{"i-closed", "i-start-closed", "i-span", "i-overdue"}) {
		t.Fatalf("order mismatch: %v", gotIDs)
	}
	if byID["i-span"].DurationDays != 5 || byID["i-span"].Overdue {
		t.Fatalf("i-span mismatch: %+v", byID["i-span"])
	}
	if !byID["i-overdue"].Overdue || byID["i-overdue"].DurationDays != 1 {
		t.Fatalf("i-overdue mismatch: %+v", byID["i-overdue"])
	}
	if byID["i-closed"].Overdue {
		t.Fatalf("closed issue must not be overdue")
	}
	if byID["i-start-closed"].DurationDays != 5 || byID["i-start-closed"].EndMs != utc(2026, 11, 16, 0) {
		t.Fatalf("i-start-closed mismatch: %+v", byID["i-start-closed"])
	}

	// Parent rollup test.
	parent := protocol.NewIssue("p-1", 10, "Epic", utc(2026, 11, 1, 0))
	pID := "p-1"
	childA := protocol.NewIssue("c-1", 11, "Child A", utc(2026, 11, 1, 0))
	childA.Parent = &pID
	childA.StartAt = jsPtr(utc(2026, 11, 25, 0))
	childA.DueAt = jsPtr(utc(2026, 11, 28, 0))

	childB := protocol.NewIssue("c-2", 12, "Child B", utc(2026, 11, 1, 0))
	childB.Parent = &pID
	childB.StartAt = jsPtr(utc(2026, 11, 21, 0))
	childB.DueAt = jsPtr(utc(2026, 12, 2, 0))

	sibling := protocol.NewIssue("s-1", 13, "Sibling", utc(2026, 11, 1, 0))
	sibling.StartAt = jsPtr(utc(2026, 11, 22, 0))
	sibling.DueAt = jsPtr(utc(2026, 11, 24, 0))

	rollup := ComputeBoardSchedule([]protocol.Issue{childA, parent, sibling, childB}, utc(2026, 11, 20, 0))
	if len(rollup.UnscheduledIds) != 0 || len(rollup.Scheduled) != 4 {
		t.Fatalf("rollup counts mismatch: %+v", rollup)
	}
	if rollup.Scheduled[0].IssueId != "p-1" || !rollup.Scheduled[0].Span.RolledUp || rollup.Scheduled[0].Span.DurationDays != 12 {
		t.Fatalf("parent rollup mismatch: %+v", rollup.Scheduled[0])
	}
	if rollup.Scheduled[1].IssueId != "c-2" || rollup.Scheduled[2].IssueId != "c-1" || rollup.Scheduled[3].IssueId != "s-1" {
		t.Fatalf("hierarchy order mismatch: %+v", rollup.Scheduled)
	}
}

func TestCompareParseFormatAndPreview(t *testing.T) {
	if len(ParseCompareMarkdown("")) != 0 {
		t.Fatalf("empty should yield 0 segments")
	}
	plain := ParseCompareMarkdown("Plain **markdown** only.")
	if len(plain) != 1 || plain[0].Kind != protocol.CompareMarkdownSegmentKindMarkdown || plain[0].Text != "Plain **markdown** only." {
		t.Fatalf("plain mismatch: %+v", plain)
	}
	title := "Header polish"
	bAtt := "a-before"
	aAtt := "a-after"
	side := protocol.CompareAnnotationSideBoth
	tone := protocol.CompareAnnotationToneFixed
	anns := []protocol.CompareAnnotation{{
		N: 1, Side: &side, Rect: [4]float64{0.1, 0.1, 0.4, 0.2}, Tone: &tone, Note: "Unified height",
	}}
	spec := protocol.CompareSpec{
		Title:       &title,
		Before:      &protocol.CompareImage{Attachment: &bAtt},
		After:       &protocol.CompareImage{Attachment: &aAtt},
		Annotations: &anns,
	}
	if !IsDualCompare(spec) {
		t.Fatalf("expected dual compare")
	}
	block := FormatCompareBlock(spec)
	mixed := strings.Join([]string{
		"Intro paragraph.",
		"",
		block,
		"",
		"Middle notes.",
		"",
		"```compare",
		"{ not valid json",
		"```",
		"",
		"````markdown",
		"```compare",
		`{"image":{"url":"file:///nested.png"}}`,
		"```",
		"````",
		"",
		"```compare",
		`{"title":"Streaming unclosed"`,
	}, "\n")
	segs := ParseCompareMarkdown(mixed)
	if len(segs) != 3 {
		t.Fatalf("expected 3 segments, got %d: %+v", len(segs), segs)
	}
	if segs[0].Text != "Intro paragraph." || segs[1].Kind != protocol.CompareMarkdownSegmentKindCompare {
		t.Fatalf("unexpected segs[0..1]: %+v", segs[:2])
	}
	if !strings.Contains(segs[2].Text, "Middle notes.") || !strings.Contains(segs[2].Text, "Streaming unclosed") {
		t.Fatalf("unexpected segs[2]: %q", segs[2].Text)
	}

	atts := []protocol.Attachment{{Id: "att-fallback", Name: "shot.png", Type: "image/png", Size: 12}}
	p1 := CardPreview("Look:\n\n"+block, atts)
	if p1 == nil || !p1.IsCompare || p1.AttachmentId == nil || *p1.AttachmentId != "a-after" {
		t.Fatalf("compare preview mismatch: %+v", p1)
	}
	p2 := CardPreview("Plain text", atts)
	if p2 == nil || p2.IsCompare || p2.AttachmentId == nil || *p2.AttachmentId != "att-fallback" {
		t.Fatalf("fallback preview mismatch: %+v", p2)
	}
}

func TestLinksAndWikilinkSegments(t *testing.T) {
	text := "\nSee [[note:note-42|Architecture]] and ![[issue:i9|Ship Base]].\n" +
		"Also tracks #128, (#42), and ignores `#999` plus https://example.com/#777.\n" +
		"```markdown\n[[note:ignored-in-fence]] #555\n```\nFinal ref: [[issue:#10]].\n"
	links := ExtractMarkdownLinks(text)
	if len(links) != 5 || links[0].ID != "note-42" || links[1].Relation != protocol.RelationKindEmbed || links[2].ID != "128" || links[3].ID != "42" || links[4].ID != "10" {
		t.Fatalf("extracted links mismatch: %+v", links)
	}

	goldenPath := filepath.Join("..", "..", "apps", "mac", "ui", "fixtures", "wikilinks.golden.json")
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		raw, err = os.ReadFile(filepath.Join("apps", "mac", "ui", "fixtures", "wikilinks.golden.json"))
	}
	if err != nil {
		t.Fatalf("read wikilinks golden: %v", err)
	}
	{
		var golden map[string]json.RawMessage
		if err := json.Unmarshal(raw, &golden); err != nil {
			t.Fatalf("unmarshal golden: %v", err)
		}
		for input, wantRaw := range golden {
			segs := WikilinkSegments(input)
			gotBytes, err := json.Marshal(segs)
			if err != nil {
				t.Fatalf("marshal segs: %v", err)
			}
			var gotVal, wantVal []protocol.WikiSegment
			if err := json.Unmarshal(gotBytes, &gotVal); err != nil {
				t.Fatalf("unmarshal got: %v", err)
			}
			if err := json.Unmarshal(wantRaw, &wantVal); err != nil {
				t.Fatalf("unmarshal want: %v", err)
			}
			if !reflect.DeepEqual(gotVal, wantVal) {
				t.Fatalf("wikilink golden mismatch for %q:\ngot:  %s\nwant: %s", input, gotBytes, wantRaw)
			}
		}
	}
}

func TestChannelSidebarMergeFoldRankAndSummary(t *testing.T) {
	mkCh := func(id string, at int64) protocol.Channel {
		n := id
		return protocol.Channel{
			Id:     id,
			Type:   protocol.ChannelTypeChannel,
			Notify: protocol.NotifyAll,
			Name:   &n,
			Title:  id,
			At:     at,
		}
	}
	a5, a9, p0, p1 := int64(5), int64(9), int64(0), int64(1)
	chArchFirst := mkCh("archived-first", 1)
	chArchFirst.Archived = &a5
	chArchLast := mkCh("archived-last", 1)
	chArchLast.Archived = &a9
	chQuiet := mkCh("quiet", 1)
	chBusy := mkCh("busy", 2)
	chBusy.Last = &protocol.ChannelLast{At: 50}
	chPos2 := mkCh("placed-second", 0)
	chPos2.Position = &p1
	chPos1 := mkCh("placed-first", 0)
	chPos1.Position = &p0
	chGen := mkCh("general", 0)
	chGen.Default = true

	channels := []protocol.Channel{chArchFirst, chArchLast, chQuiet, chBusy, chPos2, chPos1, chGen}
	SortChannelsForSidebar(channels)
	gotIDs := make([]string, len(channels))
	for i, c := range channels {
		gotIDs[i] = c.Id
	}
	wantIDs := []string{"general", "placed-first", "placed-second", "busy", "quiet", "archived-last", "archived-first"}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("sidebar sort = %v, want %v", gotIDs, wantIDs)
	}

	// Golden channel_messages.json parity.
	goldenPath := filepath.Join("..", "..", "crates", "protocol", "golden", "channel_messages.json")
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		raw, err = os.ReadFile(filepath.Join("crates", "protocol", "golden", "channel_messages.json"))
	}
	if err != nil {
		t.Fatalf("read channel_messages golden: %v", err)
	}
	{
		var golden struct {
			Batches [][]protocol.ChatMessage `json:"batches"`
			Final   []protocol.ChatMessage   `json:"final"`
		}
		if err := json.Unmarshal(raw, &golden); err != nil {
			t.Fatalf("unmarshal channel_messages golden: %v", err)
		}
		var held []protocol.ChatMessage
		for _, batch := range golden.Batches {
			MergeChannelMessages(&held, batch)
		}
		if !reflect.DeepEqual(held, golden.Final) {
			t.Fatalf("MergeChannelMessages diverged from golden")
		}
	}

	// State mutations + summary.
	var st protocol.SpaceState
	u2, u3 := int64(2), int64(3)
	parentCh := mkCh("general", 10)
	parentCh.Unread = &u2
	threadCh := mkCh("thread-1", 11)
	threadCh.Type = protocol.ChannelTypeThread
	parentID := "general"
	threadCh.Parent = &parentID
	threadCh.Unread = &u3

	if !WithChannel(&st, parentCh) || WithChannel(&st, parentCh) {
		t.Fatalf("WithChannel idempotency failed")
	}
	WithChannel(&st, threadCh)
	sum := ChannelSummaryOf(st.Chat)
	if sum.UnreadTotal != 5 || sum.UnreadUnder["general"] != 5 || sum.UnreadUnder["thread-1"] != 3 {
		t.Fatalf("ChannelSummaryOf mismatch: %+v", sum)
	}
	if !WithMessage(&st, protocol.ChatMessage{Channel: "general", Number: 5}, 100) {
		t.Fatalf("WithMessage new number should return true")
	}
	if WithMessage(&st, protocol.ChatMessage{Channel: "general", Number: 5}, 101) {
		t.Fatalf("WithMessage duplicate number should return false")
	}
	if !WithUserMentions(&st, []protocol.UserMention{{Channel: "general", Address: "@me"}}) {
		t.Fatalf("WithUserMentions change should return true")
	}
	if WithUserMentions(&st, []protocol.UserMention{{Channel: "general", Address: "@me"}}) {
		t.Fatalf("WithUserMentions repeat should return false")
	}

	// Feed folding + switcher ranking.
	minMs := int64(60_000)
	rows := FoldFeed([]protocol.FeedFoldEntry{
		{Sender: "a", At: 0, DayKey: "d1"},
		{Sender: "a", At: minMs, DayKey: "d1"},
		{Sender: "a", At: 2 * minMs, DayKey: "d1", IsReply: true},
		{Sender: "a", At: 3 * minMs, DayKey: "d2"},
	})
	if rows[0].Continues || !rows[0].NewDay || !rows[1].Continues || rows[2].Continues || !rows[3].NewDay {
		t.Fatalf("FoldFeed mismatch: %+v", rows)
	}

	targets := []protocol.SwitchTarget{
		{Kind: protocol.SwitchTargetKindChannel, Id: "c1", Label: "#design", Unread: 0, At: 10},
		{Kind: protocol.SwitchTargetKindChannel, Id: "c2", Label: "#redesign", Unread: 3, At: 20},
		{Kind: protocol.SwitchTargetKindDirect, Id: "d1", Label: "@Dana", Unread: 1, At: 5},
		{Kind: protocol.SwitchTargetKindProfile, Id: "p1", Label: "@Desi", Unread: 0, At: 0},
		{Kind: protocol.SwitchTargetKindThread, Id: "t1", Label: "Design review", Unread: 0, At: 30},
	}
	contains := func(text, q string) bool { return strings.Contains(strings.ToLower(text), q) }
	ranked := func(q string) []string {
		idxs := RankSwitchTargets(targets, q, 12, contains)
		out := make([]string, len(idxs))
		for i, idx := range idxs {
			out[i] = targets[idx].Id
		}
		return out
	}
	if !reflect.DeepEqual(ranked("des"), []string{"t1", "c1", "p1", "c2"}) {
		t.Fatalf("rank des = %v", ranked("des"))
	}
	if !reflect.DeepEqual(ranked("＠d"), []string{"d1", "p1"}) {
		t.Fatalf("rank ＠d = %v", ranked("＠d"))
	}
}

func TestChannelModelIssueModelGitHubPRRepoAndQR(t *testing.T) {
	// Channel model.
	picked := []PickedMention{{Shown: "@沈括", Token: "@agent:arch"}}
	if got := SpelledOut("请 @沈括 评审一下", picked); got != "请 @agent:arch 评审一下" {
		t.Fatalf("SpelledOut = %q", got)
	}
	if got := SpelledOut("不要替换 @沈括君", picked); got != "不要替换 @沈括君" {
		t.Fatalf("SpelledOut boundary = %q", got)
	}
	if TypedMentionTrigger("a@b.com", 3) != nil {
		t.Fatalf("email should not trigger mention")
	}
	if m := TypedMentionTrigger("你好@周", 4); m == nil || m.Start != 2 || m.Query != "周" {
		t.Fatalf("mention trigger = %+v", m)
	}
	if h := TypedHashRefTrigger("看 #123", 6); h == nil || h.Start != 2 || h.Query != "123" {
		t.Fatalf("hash trigger = %+v", h)
	}
	def := "general"
	links := ExtractLinkedMessages(
		"see /chat?m=5 and https://local.vv/chat/11111111-1111-1111-1111-111111111111?m=9 and /chat?m=5",
		[]string{"11111111-1111-1111-1111-111111111111"},
		&def,
		"local.vv",
	)
	if len(links) != 2 || links[0].Channel != "general" || links[0].Number != 5 || links[1].Number != 9 {
		t.Fatalf("ExtractLinkedMessages = %+v", links)
	}

	// Issue model.
	a := protocol.NewIssue("a", 1, "Parent", 1)
	b := protocol.NewIssue("b", 2, "Child", 2)
	pa := "a"
	b.Parent = &pa
	c := protocol.NewIssue("c", 3, "Other", 3)
	c.BlockedBy = []string{"b"}
	all := []protocol.Issue{a, b, c}
	if !reflect.DeepEqual(EligibleParentIDs("a", all), []string{"c"}) {
		t.Fatalf("EligibleParentIDs mismatch")
	}
	if len(EligibleBlockerIDs("b", all)) != 0 {
		t.Fatalf("EligibleBlockerIDs should reject cycle")
	}
	grid := BuildMonthGrid(2026, 2, 0)
	if grid.Year != 2026 || grid.Month != 2 || len(grid.Cells)%7 != 0 {
		t.Fatalf("BuildMonthGrid mismatch: %+v", grid)
	}
	dragged := ComputeTimelineDrag(protocol.IssueScheduleSpan{
		StartMs: 10 * int64(protocol.DayMs), EndMs: 12 * int64(protocol.DayMs), DurationDays: 3,
		HasExplicitStart: true, HasExplicitDue: true,
	}, "resize-start", 10)
	if dragged.StartMs != 12*int64(protocol.DayMs) || dragged.DurationDays != 1 {
		t.Fatalf("ComputeTimelineDrag mismatch: %+v", dragged)
	}

	// GitHub / PR / Repo.
	prRef := GitHubRefOf("https://github.com/acme/demo/pull/12/files?x=1", protocol.GitHubRefOriginDelivery)
	if prRef == nil || prRef.Repo != "acme/demo" || prRef.Number != 12 || prRef.Url != "https://github.com/acme/demo/pull/12" {
		t.Fatalf("GitHubRefOf mismatch: %+v", prRef)
	}
	ghRefs := GitHubRefsIn("见 [PR](https://github.com/acme/demo/pull/3)，以及 https://github.com/acme/demo/issues/9。")
	if len(ghRefs) != 2 || ghRefs[0].Number != 3 || ghRefs[1].Number != 9 {
		t.Fatalf("GitHubRefsIn mismatch: %+v", ghRefs)
	}
	comp := "COMPLETED"
	if st := GitHubStateOf(protocol.GitHubRefKindIssue, "CLOSED", false, &comp); st == nil || *st != protocol.GitHubRefStateCompleted {
		t.Fatalf("GitHubStateOf mismatch: %v", st)
	}
	if name, clone, ok := GitHubRepository("https://github.com/botiverse/oar/"); !ok || name != "oar" || clone != "https://github.com/botiverse/oar.git" {
		t.Fatalf("GitHubRepository mismatch: %q %q %v", name, clone, ok)
	}
	if _, _, ok := GitHubRepository("https://u:secret@github.com/x/y"); ok {
		t.Fatalf("GitHubRepository should reject credentials")
	}
	iss := protocol.NewIssue("i1", 1, "t", 0)
	if GoesByPullRequest(iss, false) || !GoesByPullRequest(iss, true) || !FinishesWithPullRequest(iss) {
		t.Fatalf("PR rule mismatch")
	}

	// QR bit-for-bit parity against ISO/IEC 18004 FNV64 hashes from crates/core/src/qr.rs.
	fnv64 := func(rows []string) uint64 {
		h := uint64(14_695_981_039_346_656_037)
		for i, row := range rows {
			if i > 0 {
				h ^= '\n'
				h *= 1_099_511_628_211
			}
			for j := 0; j < len(row); j++ {
				h ^= uint64(row[j])
				h *= 1_099_511_628_211
			}
		}
		return h
	}
	qrCases := []struct {
		input string
		want  uint64
	}{
		{"hello", 0xd20b_7f0e_5cd5_2a3d},
		{"https://vibevalley.dev/login?token=1234567890abcdef", 0x5d3c_c304_bc4f_20ce},
		{strings.Repeat("a", 150), 0x2936_940d_b962_779a},
		{"你好VibeValley二维码测试", 0xf5c0_a263_5bdd_ae13},
	}
	for _, tc := range qrCases {
		mat, err := EncodeQR(tc.input, 2)
		if err != nil {
			t.Fatalf("EncodeQR(%q): %v", tc.input, err)
		}
		if got := fnv64(mat.Rows); got != tc.want {
			t.Fatalf("EncodeQR(%q) hash = %#x, want %#x", tc.input, got, tc.want)
		}
	}
	if maxMat, err := EncodeQR(strings.Repeat("x", 2953), 0); err != nil || maxMat.Size != 177 {
		t.Fatalf("max QR v40 failed: size=%d err=%v", maxMat.Size, err)
	}
	if _, err := EncodeQR(strings.Repeat("x", 2954), 0); err == nil {
		t.Fatalf("oversized QR should fail")
	}
}
