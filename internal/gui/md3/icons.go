package md3

import "github.com/egoist/mygo/ui"

func svgIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">` +
			body + `</svg>`,
	))
}

func svgFilled(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="currentColor">` +
			body + `</svg>`,
	))
}

// Clean vector icons used throughout the MD3 interface.
var (
	IconMenu     = svgIcon(`<path d="M4 7h16M4 12h16M4 17h16"/>`)
	IconStudio   = svgIcon(`<rect x="9" y="3" width="6" height="11" rx="3"/><path d="M5 11a7 7 0 0 0 14 0"/><path d="M12 18v3M8 21h8"/>`)
	IconVoices   = svgIcon(`<circle cx="9" cy="8" r="3.5"/><path d="M3 19c0-3 2.7-5 6-5s6 2 6 5"/><circle cx="17.5" cy="9" r="2.5"/><path d="M17.5 14c2 0 3.5 1.3 3.5 3.5"/>`)
	IconDict     = svgIcon(`<path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H20v17H6.5A2.5 2.5 0 0 0 4 22z"/><path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20"/><path d="M9 8h7M9 12h5"/>`)
	IconAPI      = svgIcon(`<rect x="3" y="4" width="18" height="14" rx="3"/><path d="M7 10l3 2.5L7 15M12.5 15H17"/><path d="M8 21h8"/>`)
	IconSettings = svgIcon(`<circle cx="12" cy="12" r="3.2"/><path d="M12 2.8v2.1M12 19.1v2.1M4.8 4.8l1.5 1.5M17.7 17.7l1.5 1.5M2.8 12h2.1M19.1 12h2.1M4.8 19.2l1.5-1.5M17.7 6.3l1.5-1.5"/>`)

	IconPlay       = svgFilled(`<path d="M8 5.6v12.8c0 .8.9 1.3 1.6.9l10-6.4c.6-.4.6-1.4 0-1.8l-10-6.4C8.9 4.3 8 4.8 8 5.6z"/>`)
	IconPause      = svgFilled(`<rect x="6.5" y="5" width="4" height="14" rx="1.3"/><rect x="13.5" y="5" width="4" height="14" rx="1.3"/>`)
	IconStop       = svgFilled(`<rect x="6" y="6" width="12" height="12" rx="2.5"/>`)
	IconReplay     = svgIcon(`<path d="M4 12a8 8 0 1 0 2.3-5.6L4 8.7"/><path d="M4 4v4.7h4.7"/>`)
	IconSave       = svgIcon(`<path d="M12 4v11"/><path d="M7.5 11.5 12 16l4.5-4.5"/><path d="M4 19.5h16"/>`)
	IconShare      = svgIcon(`<circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><path d="M8.6 13.5 15.4 17.5M15.4 6.5 8.6 10.5"/>`)
	IconPlus       = svgIcon(`<path d="M12 5v14M5 12h14"/>`)
	IconFolder     = svgIcon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	IconTrash      = svgIcon(`<path d="M4 7h16"/><path d="M9 4h6"/><path d="M7 7l1 13h8l1-13"/>`)
	IconCopy       = svgIcon(`<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1"/>`)
	IconCheck      = svgIcon(`<path d="M5 12.5 9.5 17 19 7"/>`)
	IconClose      = svgIcon(`<path d="M6 6l12 12M18 6 6 18"/>`)
	IconVolume     = svgIcon(`<path d="M4 10h3.5L12 6v12l-4.5-4H4z"/><path d="M16 9a4.5 4.5 0 0 1 0 6"/><path d="M18.8 6.5a8 8 0 0 1 0 11"/>`)
	IconVolumeMute = svgIcon(`<path d="M4 10h3.5L12 6v12l-4.5-4H4z"/><path d="M16 9.5l5 5M21 9.5l-5 5"/>`)
	IconPalette    = svgIcon(`<path d="M12 3a9 9 0 1 0 0 18h1.2a2.3 2.3 0 0 0 1.6-3.9 2 2 0 0 1 1.4-3.4H18a3 3 0 0 0 3-3A7.7 7.7 0 0 0 12 3z"/><circle cx="7.8" cy="10.5" r="1"/><circle cx="11.5" cy="7.5" r="1"/><circle cx="15.5" cy="9.5" r="1"/>`)
	IconTune       = svgIcon(`<path d="M4 7h10M18 7h2"/><circle cx="16" cy="7" r="2"/><path d="M4 17h4M12 17h8"/><circle cx="10" cy="17" r="2"/>`)
	IconSpark      = svgFilled(`<path d="M12 2.5l2.2 6.3L20.5 11l-6.3 2.2L12 19.5l-2.2-6.3L3.5 11l6.3-2.2z"/>`)
	IconSun        = svgIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 3v2M12 19v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M3 12h2M19 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>`)
	IconMoon       = svgIcon(`<path d="M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5z"/>`)
	IconRefresh    = svgIcon(`<path d="M20 12a8 8 0 1 1-2.3-5.6L20 8.7"/><path d="M20 4v4.7h-4.7"/>`)
	IconWave       = svgIcon(`<path d="M3 12h2l2-5 3 10 3-13 3 11 2-3h3"/>`)
)
