package notes

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

type meetingRecording struct {
	noteID, name string
	player       *myui.VideoPlayer
	failed       bool
}

// The sample transcript has no bundled recording. Only open a file explicitly
// chosen on this device, never a path taken from shared document text.
func (st *Page) openMeetingVideo(s *shell.Shell, noteID, path string) {
	player, err := video.Open(path)
	if player != nil {
		player.Pause()
	}
	st.mu.Lock()
	old := st.recording.player
	st.recording = meetingRecording{noteID: noteID, name: filepath.Base(path), player: player, failed: err != nil}
	st.mu.Unlock()
	if old != nil {
		old.Close()
	}
	st.bump(s)
}

func meetingTime(d time.Duration) string {
	return fmt.Sprintf("%02d:%02d", int(d/time.Minute), int(d/time.Second)%60)
}

func renderMeetingControls(p design.Palette, player *myui.VideoPlayer) {
	if player != nil {
		myui.OnCleanup(player.Pause)
	}
	myui.Dynamic(func() {
		ready := player != nil && player.Ready() && player.Err() == nil
		icon, label := "play", locales.CommonPlay()
		if ready && player.IsPlaying() {
			icon, label = "pause", locales.CommonPause()
		}
		btn := design.ActionButtonWithIcon(icon, label, design.ButtonSecondary, p).Label("media-video-play").Disabled(!ready)
		if ready {
			btn.OnClick(func() {
				if player.Playing() {
					player.Pause()
				} else {
					player.Play()
				}
			})
		}
	})
}

func renderMeetingTranscript(p design.Palette, player *myui.VideoPlayer) {
	lines := []struct {
		at            time.Duration
		speaker, text string
	}{
		{0, "沈括 · 后端架构", "网关在 1,500 QPS 压测下 P99 稳定到 6.4ms，Refresh Token 并发防重放锁已进入评审。"},
		{24 * time.Second, "苏晴 · 招聘与入职", "秋招 9 份正式 Offer 已全部签发，下周一报到的 6 位同学将统一安排研发 Buddy 带教。"},
		{58 * time.Second, "顾言 · 行政与薪酬", "6 台 MacBook Pro 已贴码入库，11 月差旅报销单据请提醒部门同事在 25 日 18:00 前提交。"},
	}
	if player != nil {
		myui.Show(func() bool { return player.Err() == nil }, func() {
			myui.Video(player).Fit(myui.Contain).Label("media-video-frame").Style(style.Width(style.Percent(100)), style.Height(208), style.Background(p.Page))
			myui.Dynamic(func() {
				design.Text(meetingTime(player.Position())+" / "+meetingTime(player.Duration()), design.RoleCode, p, style.TextColor(p.Muted), style.PaddingX(14))
			})
		})
	}
	myui.Column().Style(style.Padding(12, 14), style.Gap(6), style.Background(p.Page)).Children(func() {
		active := myui.NewMemo(func() int {
			if player == nil || !player.Ready() || player.Err() != nil {
				return -1
			}
			pos := player.Position()
			for i, line := range slices.Backward(lines) {
				if pos >= line.at {
					return i
				}
			}
			return -1
		})
		for i, ln := range lines {
			row := myui.Row().Label("media-video-line-"+meetingTime(ln.at)).Style(style.Gap(12), style.Align(style.Start), style.PaddingY(3))
			if player != nil {
				row.Style(style.Background(func() style.Color {
					if active.Get() == i {
						return p.Selected
					}
					return style.Transparent
				}))
			}
			row.Children(func() {
				design.Text(meetingTime(ln.at), design.RoleCode, p, style.TextColor(p.Faint), style.Width(42), style.NoShrink(true))
				design.Text(ln.speaker, design.RoleMuted, p, style.TextColor(p.Accent), style.NoShrink(true))
				design.Text(ln.text, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.LineHeight(1.45))
			})
		}
	})
}
