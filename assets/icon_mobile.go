//go:build android || ios

// Package assets omits embedding icon.png on mobile platforms, where launcher
// icons are provided by native app bundle resources.
package assets

// AppIconPNG is nil on mobile builds.
var AppIconPNG []byte
