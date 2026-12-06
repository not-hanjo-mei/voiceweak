//go:build android

package gui

// detectAndRegisterFont skips embedding/registering the 5 MB desktop font on
// Android because the Android host uses system fonts and rejects RegisterFont.
func detectAndRegisterFont() string { return "" }
