package trajectory

import (
	"time"

	myui "github.com/egoist/mygo/ui"
)

const copiedFlash = 1500 * time.Millisecond

// copier writes to the clipboard (or hands the text to a caller callback) and flashes a "copied"
// state keyed by which button was used. Build it in the view body, never in a handler.
type copier struct {
	ctx      *myui.Context
	onCopy   func(text string)
	flashed  *myui.Signal[string]
	cancelFn func()
}

func newCopier(onCopy func(text string)) *copier {
	return &copier{ctx: myui.Current(), onCopy: onCopy, flashed: myui.NewSignal("")}
}

func (c *copier) copy(key, text string) {
	if c.onCopy != nil {
		c.onCopy(text)
	} else {
		c.ctx.WriteClipboard(text)
	}
	if c.cancelFn != nil {
		c.cancelFn()
	}
	c.flashed.Set(key)
	c.cancelFn = c.ctx.After(copiedFlash, func() { c.flashed.Set("") })
}

// is reports reactively whether key is the button currently flashing "copied".
func (c *copier) is(key string) func() bool {
	return func() bool { return c.flashed.Get() == key }
}
