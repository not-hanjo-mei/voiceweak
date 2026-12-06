package syllafmt

// LocateEngine reports whether a usable MeCab UniDic dictionary directory is
// present for pure-Go synthesis.
func LocateEngine(storageDir string) (string, bool) {
	dicDir, _, ok := LocateDicDir(storageDir)
	if !ok {
		return "", false
	}
	if storageDir != "" {
		return storageDir, true
	}
	return dicDir, true
}

// Say synthesizes narrator's text into a 48 kHz 16-bit mono WAV at out using
// the pure-Go neural/DSP stack.
// emotion is an expression such as "", "happy", "happy=50", or "angry=40,sad=60".
func Say(storageDir, narrator, text, emotion, out string, speed, pitch int) error {
	return SayGo(storageDir, narrator, text, emotion, out, speed, pitch)
}
