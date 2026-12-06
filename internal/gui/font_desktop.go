//go:build !android

package gui

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/GoogleSans.ttf
var googleSansTTF []byte

const uiFontFamily = "Google Sans"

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
