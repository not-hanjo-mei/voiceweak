//go:build !android && !ios

// Package assets exposes shared app icon bytes for desktop window chrome
// without duplicating assets or embedding them into mobile binaries.
package assets

import _ "embed"

// AppIconPNG holds the 512x512 RGBA application icon PNG.
//
//go:embed icon.png
var AppIconPNG []byte
