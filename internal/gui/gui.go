// Package gui implements voiceweak's pure-Go, zero-CGO GPU-rendered native
// desktop GUI using github.com/egoist/mygo/ui and github.com/egoist/mygo/audio,
// styled with Material Design 3 Expressive dynamic theming.
package gui

import (
	"runtime"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"voiceweak/assets"
	syllafmt "voiceweak/core"
	"voiceweak/internal/i18n"
)

var (
	fontOnce   sync.Once
	uiFontName string
)

// Run launches the native MD3 GUI using optional legacy storage override.
func Run(storage string) error {
	cfg, err := syllafmt.LoadConfig("")
	if err != nil {
		return err
	}
	if storage != "" {
		cfg.StorageDir = storage
	}
	return RunWithConfig(cfg)
}

// RunWithConfig launches the pure-Go native MD3 GUI with resolved Config.
func RunWithConfig(cfg *syllafmt.Config) error {
	font := detectAndRegisterFont()
	app := newApp(cfg, font)
	mygo.App.WhenReady(func() {
		if runtime.GOOS == "android" || runtime.GOOS == "ios" {
			for _, tag := range mygo.App.PreferredLanguages() {
				if l := i18n.Normalize(tag); l != i18n.Auto {
					app.sysLang = l
					break
				}
			}
		}
		opts := mygo.WindowOptions{
			Title:   "voiceweak",
			Content: ui.View(app.view),
		}
		if runtime.GOOS != "android" && runtime.GOOS != "ios" {
			opts.Width = 1180
			opts.Height = 760
			opts.MinWidth = 880
			opts.MinHeight = 580
		}
		if runtime.GOOS == "android" {
			app.initAndroidAudioEncoders()
		}
		app.win = mygo.NewWindow(opts)
		if len(assets.AppIconPNG) > 0 {
			_ = app.win.SetIcon(assets.AppIconPNG)
		}
	})
	defer app.shutdown()
	return mygo.App.Run()
}
