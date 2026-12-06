// Package gui implements voiceweak's pure-Go, zero-CGO GPU-rendered native
// desktop GUI using github.com/egoist/mygo/ui and github.com/egoist/mygo/audio,
// styled with Material Design 3 Expressive dynamic theming.
package gui

import (
	_ "embed"
	"log"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	syllafmt "voiceweak/core"
)

//go:embed fonts/GoogleSans.ttf
var googleSansTTF []byte

const uiFontFamily = "Google Sans"

var (
	fontOnce   sync.Once
	uiFontName string
)

// detectAndRegisterFont registers the embedded OFL Google Sans variable font;
// Japanese and Chinese glyphs fall back seamlessly through system fonts.
func detectAndRegisterFont() string {
	fontOnce.Do(func() {
		if err := ui.RegisterFont(googleSansTTF, uiFontFamily); err != nil {
			log.Printf("gui: register %s font: %v", uiFontFamily, err)
			return
		}
		uiFontName = uiFontFamily
	})
	return uiFontName
}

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
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "voiceweak",
			Width:     1180,
			Height:    760,
			MinWidth:  880,
			MinHeight: 580,
			Content:   ui.View(app.view),
		})
	})
	defer app.shutdown()
	return mygo.App.Run()
}
