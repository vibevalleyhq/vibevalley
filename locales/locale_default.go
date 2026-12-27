package locales

import "github.com/egoist/mygo/i18n"

// init installs the app's default display language (Chinese) for the catalog accessors.
// MyGo reads the language from i18n.Locale(), which falls back to the source language
// (English) when nothing is installed; VibeValley ships Chinese-first, and gui/state's
// locale bridge replaces this func with the user's saved choice as soon as a Store exists.
func init() {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
}
