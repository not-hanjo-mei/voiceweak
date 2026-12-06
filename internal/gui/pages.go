package gui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	syllafmt "voiceweak/core"
	"voiceweak/internal/gui/md3"
	"voiceweak/internal/i18n"
)

func (a *App) view(c *ui.Context) {
	a.syncPlaybackState()
	// Drive full view rebuilds (~40 Hz) during playback so seekFrac and the
	// elapsed timestamp text keep advancing even when the pointer is idle.
	// (Painter.AnimationFrameRate only repaints Draw closures with stale state.)
	if a.playing || !a.drainingUntil.IsZero() {
		c.After(25 * time.Millisecond)
	}
	tr := a.tr()
	sc := a.activeScheme(c.Theme().Dark)
	md3.ApplyTheme(c, sc, a.font)
	if a.zoom >= 0.8 && a.zoom <= 1.5 && math.Abs(float64(c.Zoom())-a.zoom) > 0.005 {
		c.SetZoom(float32(a.zoom))
	}

	winW, winH := c.Size()
	compact := winW > 0 && winW < 720
	a.syncWindowChrome(sc, compact)

	// Global keyboard shortcuts: Ctrl/Cmd+Enter synthesizes in Studio; Space toggles play when not typing.
	if c.Shortcut(ui.Cmd, ui.KeyEnter) || c.Shortcut(ui.Ctrl, ui.KeyEnter) {
		a.synthesizeAsync(true)
	}
	if !c.FocusTakesText() && c.Shortcut(0, ui.KeySpace) {
		a.togglePlay()
	}

	renderPage := func() {
		switch a.page {
		case pageStudio:
			a.viewStudio(c, sc, tr, compact, winW)
		case pageVoices:
			a.viewVoices(c, sc, tr, compact, winW)
		case pageDict:
			a.viewDict(c, sc, tr, compact)
		case pageAPI:
			a.viewAPI(c, sc, tr, compact)
		case pageSettings:
			a.viewSettings(c, sc, tr, compact, winW)
		}
	}

	if compact {
		hideChromeForIME := isMobileOS() && winH > 0 && winH < 560 && c.FocusTakesText()
		rootCol := ui.Column(c.Key("mobile-root")).Fill()
		rootCol.Background(rootCol.AnimateColor("bg", sc.Surface, ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut})).Children(func() {
			a.viewTopBar(c, sc, tr, true)

			ui.Box(c).Grow(1).FillWidth().Clip().Children(func() {
				ui.Scroll(c.Key(a.page)).Fill().Padding(4, 14, 18, 14).
					Transition(ui.ElementTransition{
						Duration: 190 * time.Millisecond,
						Ease:     ui.EaseOut,
						Enter:    &ui.Motion{Y: 12, Opacity: 0},
					}).Children(renderPage)

				if a.toastMsg != "" && time.Now().Before(a.toastUntil) {
					ui.Box(c.Key("toast")).Absolute().Left(14).Right(14).Bottom(8).ZIndex(30).
						Padding(10, 14).Radius(14).Background(sc.InverseSurface).
						Shadow(0, 4, 14, 0, sc.Shadow).
						Transition(ui.ElementTransition{
							Duration:     200 * time.Millisecond,
							ExitDuration: 140 * time.Millisecond,
							Enter:        &ui.Motion{Y: 14, Scale: 0.94, Opacity: 0},
							Exit:         &ui.Motion{Y: 10, Scale: 0.96, Opacity: 0},
						}).Children(func() {
						ui.Text(c, a.toastMsg).FontSize(12).FontWeight(500).
							TextColor(sc.InverseOnSurface).MaxLines(3).Ellipsis("…")
					})
					c.After(time.Until(a.toastUntil) + 20*time.Millisecond)
				}
			})

			if !hideChromeForIME {
				a.viewMobilePlayerBar(c, sc, tr)
				a.viewBottomNav(c, sc, tr)
			}
		})
		return
	}

	// Tinted outer shell (MD3 Expressive desktop frame).
	shellRow := ui.Row(c.Key("desktop-shell")).Fill().Padding(10, 10, 10, 0)
	shellRow.Background(shellRow.AnimateColor("bg", sc.SurfaceContainerLow, ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut})).Children(func() {
		a.viewNavRail(c, sc, tr)

		// Large elevated rounded content sheet floating inside the tinted shell.
		sheet := ui.Box(c.Key("desktop-sheet")).Grow(1).FillHeight().Radius(24).Clip().
			Border(1, sc.OutlineVariant.Alpha(0.35))
		sheet.Background(sheet.AnimateColor("bg", sc.Surface, ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut})).Children(func() {
			ui.Column(c).Fill().Children(func() {
				a.viewTopBar(c, sc, tr, false)

				// Scrollable page body reserving space for the floating player bar.
				ui.Scroll(c.Key(a.page)).Grow(1).FillWidth().Padding(4, 28, 114, 28).
					Transition(ui.ElementTransition{
						Duration: 190 * time.Millisecond,
						Ease:     ui.EaseOut,
						Enter:    &ui.Motion{Y: 12, Opacity: 0},
					}).Children(renderPage)
			})

			// Floating toast notification above the player bar.
			if a.toastMsg != "" && time.Now().Before(a.toastUntil) {
				ui.Box(c.Key("toast")).Absolute().Right(22).Bottom(102).ZIndex(30).
					Padding(10, 16).Radius(14).Background(sc.InverseSurface).
					Shadow(0, 4, 14, 0, sc.Shadow).
					Transition(ui.ElementTransition{
						Duration:     200 * time.Millisecond,
						ExitDuration: 140 * time.Millisecond,
						Enter:        &ui.Motion{Y: 14, Scale: 0.94, Opacity: 0},
						Exit:         &ui.Motion{Y: 10, Scale: 0.96, Opacity: 0},
					}).Children(func() {
					ui.Text(c, a.toastMsg).FontSize(12.5).FontWeight(500).TextColor(sc.InverseOnSurface)
				})
				c.After(time.Until(a.toastUntil) + 20*time.Millisecond)
			}

			// Detached floating bottom player bar.
			a.viewPlayerBar(c, sc, tr)
		})
	})
}

func (a *App) viewBottomNav(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog) {
	ui.Column(c.Key("bottom-nav")).FillWidth().Shrink(0).Background(sc.SurfaceContainer).Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(sc.OutlineVariant.Alpha(0.35))
		ui.Row(c).FillWidth().Height(62).Padding(2, 4, 4, 4).AlignItems(ui.Center).Children(func() {
			navItems := []struct {
				id    pageID
				icon  *ui.SVG
				label string
				badge bool
			}{
				{pageStudio, md3.IconStudio, tr.NavStudio, false},
				{pageVoices, md3.IconVoices, tr.NavVoices, false},
				{pageDict, md3.IconDict, tr.NavDict, false},
				{pageAPI, md3.IconAPI, tr.NavAPI, a.apiRunning},
				{pageSettings, md3.IconSettings, tr.NavSettings, false},
			}
			for _, it := range navItems {
				if md3.NavBarItem(c, sc, it.id, it.icon, it.label, a.page == it.id, it.badge) {
					a.page = it.id
				}
			}
		})
	})
}

func (a *App) viewNavRail(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog) {
	railW := float32(84)
	if a.railExpand {
		railW = 204
	}
	rail := ui.Column(c.Key("rail")).FillHeight().Padding(10, 10, 14, 10).Gap(6)
	animW := rail.Animate("w", railW, 180*time.Millisecond)
	rail.Width(animW).Shrink(0).AlignItems(ui.Center).Children(func() {
		if a.railExpand {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Padding(2, 4, 12, 4).Children(func() {
				if md3.IconButton(c, sc, "rail-toggle", md3.IconMenu, tr.CollapseNav, 38, md3.BtnText, false, false) {
					a.railExpand = !a.railExpand
				}
				ui.Text(c, "voiceweak").FontSize(16).FontWeight(700).TextColor(sc.OnSurface)
			})
		} else {
			ui.Box(c).Padding(2, 0, 12, 0).Center().Children(func() {
				if md3.IconButton(c, sc, "rail-toggle", md3.IconMenu, tr.ExpandNav, 40, md3.BtnText, false, false) {
					a.railExpand = !a.railExpand
				}
			})
		}

		navItems := []struct {
			id    pageID
			icon  *ui.SVG
			label string
		}{
			{pageStudio, md3.IconStudio, tr.NavStudio},
			{pageVoices, md3.IconVoices, tr.NavVoices},
			{pageDict, md3.IconDict, tr.NavDict},
			{pageAPI, md3.IconAPI, tr.NavAPI},
		}
		for _, it := range navItems {
			if md3.NavRailItem(c, sc, it.id, it.icon, it.label, a.page == it.id, a.railExpand) {
				a.page = it.id
			}
		}

		ui.Spacer(c)

		if a.apiRunning {
			if a.railExpand {
				btn := ui.ButtonBase(c.Key("api-badge-exp")).FillWidth().Height(32).PaddingX(12).Radius(16).
					Background(sc.TertiaryContainer).Cursor(ui.CursorPointer).Label(tr.APILive).FocusRing(false)
				btn.Children(func() {
					ui.Row(c).Fill().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Box(c).Size(8, 8).Radius(4).Background(sc.Tertiary)
						ui.Text(c, tr.APILive).FontSize(12).FontWeight(600).TextColor(sc.OnTertiaryContainer)
					})
				})
				if btn.Clicked() {
					a.page = pageAPI
				}
			} else {
				ui.Box(c).Size(10, 10).Radius(5).Background(sc.Tertiary).Margin(0, 0, 8, 0)
			}
		}

		if md3.NavRailItem(c, sc, pageSettings, md3.IconSettings, tr.NavSettings, a.page == pageSettings, a.railExpand) {
			a.page = pageSettings
		}
	})
}

func (a *App) viewTopBar(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog, compact bool) {
	title := greetingTitle(tr)
	switch a.page {
	case pageVoices:
		title = tr.TitleVoices
	case pageDict:
		title = tr.TitleDict
	case pageAPI:
		title = tr.TitleAPI
	case pageSettings:
		title = tr.TitleSettings
	}

	row := ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12)
	titleSz := float32(26)
	if compact {
		row.Padding(10, 16, 6, 16)
		titleSz = 21
	} else {
		row.Padding(16, 28, 10, 28)
	}
	row.Children(func() {
		ui.Text(c, title).FontSize(titleSz).FontWeight(700).TextColor(sc.OnSurface).
			MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)

		// Quick Light / Dark theme toggle icon button.
		icon := md3.IconMoon
		lbl := tr.SwitchToDark
		if sc.Dark {
			icon = md3.IconSun
			lbl = tr.SwitchToLite
		}
		if md3.IconButton(c, sc, "theme-quick", icon, lbl, 38, md3.BtnTonal, false, false) {
			if sc.Dark {
				a.themeMode = md3.ModeLight
			} else {
				a.themeMode = md3.ModeDark
			}
		}
	})
}

func (a *App) drawAvatar(c *ui.Context, sc md3.Scheme, bmp *ui.Bitmap, name string, size, radius float32) {
	if bmp != nil {
		ui.Box(c).Size(size, size).Radius(radius).Clip().Background(sc.PrimaryContainer).Shrink(0).Children(func() {
			ui.Image(c, bmp).Fill().Fit(ui.Cover)
		})
		return
	}
	initials := "?"
	for _, r := range name {
		initials = string(r)
		break
	}
	ui.Box(c).Size(size, size).Radius(radius).Background(sc.PrimaryContainer).Center().Shrink(0).Children(func() {
		ui.Text(c, initials).FontSize(size * 0.44).FontWeight(700).TextColor(sc.OnPrimaryContainer)
	})
}

// --- Page 1: Studio ---

func (a *App) viewStudio(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog, compact bool, winW float32) {
	gap := float32(14)
	if compact {
		gap = 12
	}
	ui.Column(c).FillWidth().Gap(gap).Children(func() {
		// Section 1: Voicebank selector strip.
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Wrap().Children(func() {
				ui.Text(c, tr.Voicebanks).FontSize(15).FontWeight(600).TextColor(sc.OnSurface)
				if !a.dicOK {
					ui.Text(c, tr.DicMissingShort).FontSize(12).FontWeight(500).TextColor(sc.Error)
				}
			})

			if len(a.voices) == 0 {
				ui.Row(c).FillWidth().Padding(16).Radius(20).Background(sc.SurfaceContainerLow).
					AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Wrap().Children(func() {
					ui.Column(c).Gap(3).Grow(1).MinWidth(180).Children(func() {
						ui.Text(c, tr.NoVBTitle).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
						ui.Text(c, tr.NoVBDesc).FontSize(12.5).TextColor(sc.OnSurfaceVariant)
					})
					if md3.Button(c, sc, "empty-install", tr.InstallOVPK, md3.IconPlus, md3.BtnFilled, false) {
						a.installOVPKDialog()
					}
				})
			} else {
				stripGap := float32(12)
				var compactCardW float32
				if compact {
					stripGap = 8
					avail := winW - 28
					if avail >= 328 {
						compactCardW = float32(math.Floor(float64((avail - stripGap) / 2)))
					}
				}
				ui.Row(c).FillWidth().Gap(stripGap).Wrap().Children(func() {
					for i := range a.voices {
						it := &a.voices[i]
						active := i == a.selectedVB
						card := ui.ButtonBase(c.Key(it.Info.Name)).
							Radius(16).Cursor(ui.CursorPointer).Label(it.Info.Name).FocusRing(false)
						if compact {
							card.Padding(8, 10, 8, 8)
							if compactCardW > 0 {
								card.Width(compactCardW)
							} else {
								card.FillWidth()
							}
						} else {
							card.MinWidth(228).Padding(8, 14, 8, 8)
						}
						if active {
							wash := sc.PrimaryContainer.Mix(sc.SurfaceContainerLow, 0.30)
							card.Gradient(wash, sc.SecondaryContainer.Mix(sc.SurfaceContainerLow, 0.45), 135).
								Border(1.75, sc.Primary)
						} else {
							bg := sc.SurfaceContainerLow
							if card.Hovered() {
								bg = sc.SurfaceContainer
							}
							card.Background(bg).Border(1, sc.OutlineVariant.Alpha(0.45))
						}
						avSz := float32(44)
						avRad := float32(12)
						if compact {
							avSz = 36
							avRad = 10
						}
						card.Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(pickFloat(compact, 8, 11)).Children(func() {
								a.drawAvatar(c, sc, it.Avatar, it.Info.Name, avSz, avRad)
								ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
									ui.Text(c, it.Info.Name).FontSize(pickFloat(compact, 13, 14)).FontWeight(700).
										TextColor(sc.OnSurface).MaxLines(1).Ellipsis("…")
									sub := strings.TrimPrefix(fmt.Sprintf(tr.MoodsFmt, displayAlias(it.Info), max(len(it.Info.Emotions)-1, 0)), " · ")
									ui.Text(c, sub).
										FontSize(pickFloat(compact, 10.5, 11.5)).TextColor(sc.OnSurfaceVariant).
										MaxLines(1).Ellipsis("…")
								})
								if active {
									ui.Box(c).Size(pickFloat(compact, 18, 22), pickFloat(compact, 18, 22)).
										Radius(pickFloat(compact, 9, 11)).Background(sc.Primary).Center().Shrink(0).Children(func() {
										ui.Icon(c, md3.IconCheck).Size(pickFloat(compact, 11, 13), pickFloat(compact, 11, 13)).TextColor(sc.OnPrimary)
									})
								}
							})
						})
						if card.Clicked() {
							a.selectVoice(i)
						}
					}
				})
			}
		})

		renderComposer := func() {
			card := ui.Column(c).Radius(22).Background(sc.SurfaceContainerLow).Gap(11)
			if compact {
				card.FillWidth().Padding(14, 14)
			} else {
				card.Grow(1.55).MinWidth(380).Padding(16, 18)
			}
			card.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, tr.Script).FontSize(15).FontWeight(600).TextColor(sc.OnSurface)
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Textf(c, tr.CharsFmt, len([]rune(a.script))).FontSize(12).TextColor(sc.OnSurfaceVariant)
						if a.script != "" {
							if md3.IconButton(c, sc, "clear-script", md3.IconClose, tr.ClearText, pickFloat(compact, 30, 26), md3.BtnText, false, false) {
								a.script = ""
							}
						}
					})
				})

				ui.Box(c).FillWidth().Radius(16).Background(sc.SurfaceContainerLowest).
					Border(1, sc.OutlineVariant.Alpha(0.75)).Padding(12, 14).Children(func() {
					ui.TextAreaBase(c.Key("script-input"), &a.script).
						FillWidth().Height(pickFloat(compact, 132, 170)).
						FontSize(15).LineHeight(1.55).
						TextColor(sc.OnSurface).
						Placeholder(tr.ScriptPlace).
						PlaceholderColor(sc.OnSurfaceVariant.Alpha(0.65)).
						CaretColor(sc.Primary).
						SelectionColor(sc.Primary.Alpha(0.28)).
						FocusRing(false)
				})

				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Wrap().Children(func() {
					ui.Text(c, tr.BuiltinDict).FontSize(11.5).FontWeight(600).TextColor(sc.OnSurfaceVariant).Margin(0, 2, 0, 0)
					if md3.Chip(c, sc, "opt-en", tr.OptEnDict, a.enKatakana, true, false) {
						a.enKatakana = !a.enKatakana
					}
					if md3.Chip(c, sc, "opt-ru", tr.OptRuDict, a.ruKatakana, true, false) {
						a.ruKatakana = !a.ruKatakana
					}
					if md3.Chip(c, sc, "opt-zha", tr.OptZhDict, a.zhApprox, true, false) {
						a.zhApprox = !a.zhApprox
					}
				})

				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Wrap().Children(func() {
					ui.Text(c, tr.Format).FontSize(11.5).FontWeight(600).TextColor(sc.OnSurfaceVariant).Margin(0, 4, 0, 0)
					for _, f := range []string{"wav", "flac", "mp3", "opus", "aac"} {
						if md3.Chip(c, sc, "fmt-"+f, strings.ToUpper(f), a.format == f, false, !a.canEncodeFormat(f)) {
							a.format = f
						}
					}
				})

				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Padding(4, 0, 0, 0).Children(func() {
					st := a.statusText
					stCol := sc.OnSurfaceVariant
					if st == "" {
						st = tr.DefaultHint
					}
					if a.statusIsError {
						stCol = sc.Error
					}
					ui.Text(c, st).FontSize(12).TextColor(stCol).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)

					lbl := tr.Synthesize
					if a.synthesizing {
						lbl = tr.Synthesizing
					}
					if md3.Button(c, sc, "btn-synth", lbl, md3.IconSpark, md3.BtnFilled, a.synthesizing || len(a.voices) == 0) {
						a.synthesizeAsync(true)
					}
				})
				if a.synthesizing {
					md3.IndeterminateBar(c, sc, "synth-progress")
				}
			})
		}

		renderExpression := func() {
			card := ui.Column(c).Radius(22).Background(sc.SurfaceContainerLow).Gap(pickFloat(compact, 4, 8))
			if compact {
				card.FillWidth().Padding(14, 14)
			} else {
				card.Grow(1.0).MinWidth(270).MaxWidth(380).Padding(16, 18)
			}
			card.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Icon(c, md3.IconTune).Size(17, 17).TextColor(sc.Primary)
						ui.Text(c, tr.Expression).FontSize(15).FontWeight(600).TextColor(sc.OnSurface)
					})
					resetBtn := ui.ButtonBase(c.Key("reset-expr")).Padding(6, 10).Radius(12).
						Cursor(ui.CursorPointer).Label(tr.Reset).FocusRing(false)
					if resetBtn.Hovered() {
						resetBtn.Background(sc.Primary.Alpha(0.08))
					}
					resetBtn.Children(func() {
						ui.Text(c, tr.Reset).FontSize(12).FontWeight(600).TextColor(sc.Primary)
					})
					if resetBtn.Clicked() {
						a.speed = 100
						a.pitch = 0
						a.resetEmotionsForCurrent()
					}
				})

				a.viewLabeledSlider(c, sc, "sl-speed", tr.Speed, fmt.Sprintf("%d%%", int(math.Round(a.speed))), &a.speed, 50, 200, false, compact)
				pv := int(math.Round(a.pitch))
				pStr := fmt.Sprintf("%d ct", pv)
				if pv > 0 {
					pStr = fmt.Sprintf("+%d ct", pv)
				}
				a.viewLabeledSlider(c, sc, "sl-pitch", tr.Pitch, pStr, &a.pitch, -300, 300, true, compact)

				if v := a.currentVoice(); v != nil {
					emos := sortedEmotionKeys(v.Info.Emotions)
					if len(emos) > 0 {
						ui.Box(c).FillWidth().Height(1).Background(sc.OutlineVariant.Alpha(0.45)).Margin(2, 0)
						ui.Text(c, tr.Emotions).FontSize(12.5).FontWeight(600).TextColor(sc.OnSurfaceVariant)
						for _, ek := range emos {
							val := a.emotionVals[ek]
							if a.viewLabeledSlider(c, sc, "emo-"+ek, tr.EmotionName(ek), fmt.Sprintf("%d", int(math.Round(val))), &val, 0, 100, false, compact) {
								a.emotionVals[ek] = val
							}
						}
					}
				}
			})
		}

		// Section 2: Main workspace (2-column on desktop, stacked on mobile).
		if compact {
			ui.Column(c).FillWidth().Gap(12).Children(func() {
				renderComposer()
				renderExpression()
			})
		} else {
			ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Start).Children(func() {
				renderComposer()
				renderExpression()
			})
		}

		// Section 3: Recent synthesized takes.
		if len(a.takes) > 0 {
			ui.Column(c).FillWidth().Gap(10).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, tr.RecentTakes).FontSize(15).FontWeight(600).TextColor(sc.OnSurface)
					clr := ui.ButtonBase(c.Key("clear-takes")).Padding(4, 10).Radius(12).
						Cursor(ui.CursorPointer).Label(tr.ClearAll).FocusRing(false)
					if clr.Hovered() {
						clr.Background(sc.Primary.Alpha(0.08))
					}
					clr.Children(func() {
						ui.Text(c, tr.ClearAll).FontSize(12).FontWeight(600).TextColor(sc.Primary)
					})
					if clr.Clicked() {
						a.stopTake()
						a.activeTake = nil
						a.takes = nil
					}
				})

				ui.Column(c).FillWidth().Radius(20).Background(sc.SurfaceContainerLow).Padding(pickFloat(compact, 6, 8)).Gap(4).Children(func() {
					for i, tk := range a.takes {
						isActive := a.activeTake != nil && a.activeTake.ID == tk.ID
						row := ui.ButtonBase(c.Key(tk.ID)).FillWidth().Padding(8, pickFloat(compact, 8, 12)).Radius(14).
							Cursor(ui.CursorPointer).Label(truncateRunes(tk.Text, 36)).FocusRing(false).
							Transition(ui.ElementTransition{
								Duration:     210 * time.Millisecond,
								ExitDuration: 150 * time.Millisecond,
								Enter:        &ui.Motion{Y: -8, Opacity: 0, Collapse: true},
								Exit:         &ui.Motion{Opacity: 0, Collapse: true},
							})
						rowBG := ui.Transparent
						if isActive {
							rowBG = sc.SecondaryContainer
						} else if row.Hovered() {
							rowBG = sc.SurfaceContainer
						}
						row.Background(row.AnimateColor("bg", rowBG, ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}))
						var exportClicked, shareClicked, deleteClicked bool
						row.Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(pickFloat(compact, 8, 12)).Children(func() {
								a.drawAvatar(c, sc, a.avatarForVoice(tk.VoiceName), tk.VoiceName, pickFloat(compact, 32, 36), pickFloat(compact, 8, 10))
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(c, truncateRunes(tk.Text, 56)).FontSize(pickFloat(compact, 13, 13.5)).FontWeight(600).
										TextColor(sc.OnSurface).MaxLines(1).Ellipsis("…")
									sub := tk.VoiceName
									if tk.Emotion != "" {
										sub += " · " + tk.Emotion
									}
									if tk.Speed != 100 {
										sub += fmt.Sprintf(" · %d%%", tk.Speed)
									}
									if tk.Pitch != 0 {
										sub += fmt.Sprintf(" · %+d ct", tk.Pitch)
									}
									if compact {
										sub += " · " + formatDur(tk.Duration)
									}
									ui.Text(c, sub).FontSize(11).TextColor(sc.OnSurfaceVariant).MaxLines(1).Ellipsis("…")
								})
								if !compact {
									ui.Text(c, formatDur(tk.Duration)).FontSize(12).FontWeight(500).TextColor(sc.OnSurfaceVariant)
								}
								btnSz := pickFloat(compact, 32, 30)
								if isMobileOS() {
									shareClicked = md3.IconButton(c, sc, "shr", md3.IconShare, tr.ShareAudio, btnSz, md3.BtnText, false, false)
								}
								exportClicked = md3.IconButton(c, sc, "exp", md3.IconSave, tr.ExportAudio, btnSz, md3.BtnText, false, false)
								deleteClicked = md3.IconButton(c, sc, "del", md3.IconClose, tr.RemoveTake, btnSz, md3.BtnText, false, false)
							})
						})
						if shareClicked {
							a.shareTake(tk)
						} else if exportClicked {
							a.exportTake(tk)
						} else if deleteClicked {
							if isActive {
								a.stopTake()
								a.activeTake = nil
							}
							copy(a.takes[i:], a.takes[i+1:])
							a.takes[len(a.takes)-1] = nil
							a.takes = a.takes[:len(a.takes)-1]
							break
						} else if row.Clicked() {
							a.loadTake(tk, true)
						}
					}
				})
			})
		}
	})
}

func (a *App) viewLabeledSlider(c *ui.Context, sc md3.Scheme, key, label, valueText string, val *float64, lo, hi float64, centerZero, compact bool) bool {
	changed := false
	ui.Column(c.Key(key)).FillWidth().Gap(0).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, label).FontSize(pickFloat(compact, 12.5, 12)).FontWeight(500).TextColor(sc.OnSurface)
			ui.Text(c, valueText).FontSize(pickFloat(compact, 12, 11.5)).FontWeight(600).TextColor(sc.OnSurfaceVariant)
		})
		changed = md3.Slider(c, sc, "s", val, lo, hi, md3.SliderOpts{
			Label:      label,
			TrackH:     pickFloat(compact, 5, 4),
			HitH:       pickFloat(compact, 34, 0),
			CenterZero: centerZero,
		})
	})
	return changed
}

// --- Page 2: Voices ---

func (a *App) viewVoices(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog, compact bool, winW float32) {
	ui.Column(c).FillWidth().Gap(pickFloat(compact, 14, 20)).Children(func() {
		ui.Row(c).FillWidth().Padding(pickFloat(compact, 14, 18), pickFloat(compact, 16, 20)).Radius(22).Background(sc.SurfaceContainerLow).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Wrap().Children(func() {
			ui.Column(c).Gap(3).Grow(1).MinWidth(pickFloat(compact, 220, 0)).Children(func() {
				ui.Text(c, tr.LibraryTitle).FontSize(15).FontWeight(600).TextColor(sc.OnSurface)
				dicState := tr.DicMissingLong
				if isMobileOS() {
					dicState = tr.DicMissingMobile
				}
				if a.dicOK {
					dicState = fmt.Sprintf(tr.DicOKFmt, a.dicResolved)
				}
				t := ui.Text(c, dicState).FontSize(12).TextColor(sc.OnSurfaceVariant).Ellipsis("…")
				if compact {
					t.MaxLines(2)
				} else {
					t.MaxLines(1)
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				if md3.Button(c, sc, "v-install", tr.InstallOVPK, md3.IconPlus, md3.BtnFilled, false) {
					a.installOVPKDialog()
				}
				dicBtnLbl := tr.ImportDic
				if isMobileOS() {
					dicBtnLbl = tr.ImportDicMobile
				}
				if md3.Button(c, sc, "v-dic", dicBtnLbl, md3.IconFolder, md3.BtnTonal, false) {
					a.installDicDialog()
				}
				if a.dicFileCount > 0 {
					if md3.IconButton(c, sc, "v-dic-del", md3.IconTrash, tr.DeleteDic, 40, md3.BtnDangerTonal, false, a.synthesizing) {
						a.deleteDicDialog()
					}
				}
				if md3.IconButton(c, sc, "v-refresh", md3.IconRefresh, tr.Refresh, 40, md3.BtnOutlined, false, false) {
					a.refreshVoices()
					a.showToast(fmt.Sprintf(tr.DiscoveredFmt, len(a.voices)))
				}
			})
		})

		gridGap := float32(18)
		cardW := float32(220)
		imgH := float32(196)
		if compact {
			gridGap = 10
			avail := winW - 28
			if avail >= 310 {
				cardW = float32(math.Floor(float64((avail - gridGap) / 2)))
				imgH = max(cardW-24, 118)
			} else {
				cardW = 0
				imgH = 160
			}
		}

		ui.Row(c).FillWidth().Gap(gridGap).Wrap().Children(func() {
			for i := range a.voices {
				it := &a.voices[i]
				active := i == a.selectedVB
				card := ui.ButtonBase(c.Key(it.Info.Name)).
					Padding(pickFloat(compact, 10, 12)).Radius(pickFloat(compact, 18, 22)).
					Cursor(ui.CursorPointer).Label(it.Info.Name).FocusRing(false)
				if cardW > 0 {
					card.Width(cardW)
				} else {
					card.FillWidth()
				}
				if active {
					card.Background(sc.PrimaryContainer.Mix(sc.SurfaceContainerLow, 0.35)).Border(2, sc.Primary)
				} else {
					bg := sc.SurfaceContainerLow
					if card.Hovered() {
						bg = sc.SurfaceContainer
					}
					card.Background(bg)
				}
				var removeClicked bool
				card.Children(func() {
					ui.Column(c).FillWidth().Gap(pickFloat(compact, 8, 10)).Children(func() {
						ui.Box(c).FillWidth().Height(imgH).Radius(pickFloat(compact, 13, 16)).Clip().Background(sc.SurfaceContainerHigh).Children(func() {
							if it.Avatar != nil {
								ui.Image(c, it.Avatar).Fill().Fit(ui.Cover)
							} else {
								ui.Box(c).Fill().Center().Children(func() {
									ui.Icon(c, md3.IconVoices).Size(52, 52).TextColor(sc.OnSurfaceVariant)
								})
							}
						})
						ui.Column(c).FillWidth().Gap(3).PaddingX(2).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(4).Children(func() {
								ui.Text(c, it.Info.Name).FontSize(pickFloat(compact, 14, 15)).FontWeight(700).
									TextColor(sc.OnSurface).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
								if active {
									ui.Box(c).Padding(2, 6).Radius(8).Background(sc.Primary).Shrink(0).Children(func() {
										ui.Text(c, tr.Active).FontSize(9.5).FontWeight(700).TextColor(sc.OnPrimary)
									})
								}
							})
							ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(4).Children(func() {
								ui.Text(c, displayAlias(it.Info)).FontSize(12).TextColor(sc.OnSurfaceVariant).
									MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
								if it.Removable {
									removeClicked = md3.IconButton(c, sc, "del-vb", md3.IconTrash, tr.DeleteVoice, pickFloat(compact, 28, 26), md3.BtnText, false, a.synthesizing)
								}
							})
							if len(it.Info.Emotions) > 0 {
								ui.Row(c).FillWidth().Gap(4).Wrap().Padding(4, 0, 0, 0).Children(func() {
									for _, ek := range sortedEmotionKeys(it.Info.Emotions) {
										ui.Box(c.Key(ek)).Padding(2, 6).Radius(6).Background(sc.SecondaryContainer.Alpha(0.85)).Children(func() {
											ui.Text(c, tr.EmotionName(ek)).FontSize(10).FontWeight(500).TextColor(sc.OnSecondaryContainer)
										})
									}
								})
							}
						})
					})
				})
				if removeClicked {
					a.deleteVoiceDialog(*it)
				} else if card.Clicked() {
					a.selectVoice(i)
					a.page = pageStudio
				}
			}
		})
	})
}

// --- Page 3: Custom User Dictionary ---

func (a *App) viewDict(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog, compact bool) {
	ui.Column(c).FillWidth().Gap(pickFloat(compact, 14, 18)).Children(func() {
		ui.Row(c).FillWidth().Padding(pickFloat(compact, 14, 18), pickFloat(compact, 16, 20)).Radius(22).Background(sc.SurfaceContainerLow).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Wrap().Children(func() {
			ui.Column(c).Gap(3).Grow(1).MinWidth(pickFloat(compact, 200, 0)).Children(func() {
				ui.Text(c, tr.DictTitle).FontSize(15).FontWeight(600).TextColor(sc.OnSurface)
				msg := a.dictMsg
				if msg == "" {
					msg = tr.DictNotSaved
				}
				ui.Text(c, msg).FontSize(12).TextColor(sc.OnSurfaceVariant).MaxLines(1).Ellipsis("…")
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				if md3.Button(c, sc, "d-reload", tr.Reload, md3.IconRefresh, md3.BtnOutlined, false) {
					a.loadUserDictRows()
					a.showToast(tr.DictReloadToast)
				}
				saveVar := md3.BtnTonal
				if a.dictDirty {
					saveVar = md3.BtnFilled
				}
				if md3.Button(c, sc, "d-save", tr.SaveCSV, md3.IconSave, saveVar, false) {
					a.saveUserDictRows()
				}
				if len(a.dictRows) > 0 {
					if md3.IconButton(c, sc, "d-clear", md3.IconTrash, tr.ClearAll, 40, md3.BtnDangerTonal, false, false) {
						a.dictRows = nil
						a.dictDirty = true
					}
				}
			})
		})

		addEntry := func() {
			pos := strings.TrimSpace(a.newPOS)
			if pos == "" {
				pos = "名詞"
			}
			a.dictRows = append(a.dictRows, dictRow{
				Surface: strings.TrimSpace(a.newSurface),
				Reading: strings.TrimSpace(a.newReading),
				Accent:  strings.TrimSpace(a.newAccent),
				POS:     pos,
			})
			a.newSurface, a.newReading, a.newAccent = "", "", ""
			a.dictDirty = true
		}

		ui.Column(c).FillWidth().Padding(pickFloat(compact, 14, 18), pickFloat(compact, 16, 20)).Radius(22).Background(sc.SurfaceContainerLow).Gap(10).Children(func() {
			ui.Text(c, tr.AddEntry).FontSize(13.5).FontWeight(600).TextColor(sc.OnSurface)
			canAdd := strings.TrimSpace(a.newSurface) != "" && strings.TrimSpace(a.newReading) != ""
			if compact {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						a.styledInput(c, sc, "d-surf", &a.newSurface, tr.PlaceSurface, 1)
						a.styledInput(c, sc, "d-read", &a.newReading, tr.PlaceReading, 1.1)
					})
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						a.styledInput(c, sc, "d-acc", &a.newAccent, tr.PlaceAccent, 1)
						a.styledInput(c, sc, "d-pos", &a.newPOS, tr.PlacePOS, 0.8)
						if md3.Button(c, sc, "d-add", tr.Add, md3.IconPlus, md3.BtnFilled, !canAdd) {
							addEntry()
						}
					})
				})
			} else {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					a.styledInput(c, sc, "d-surf", &a.newSurface, tr.PlaceSurface, 1.3)
					a.styledInput(c, sc, "d-read", &a.newReading, tr.PlaceReading, 1.4)
					a.styledInput(c, sc, "d-acc", &a.newAccent, tr.PlaceAccent, 0.9)
					a.styledInput(c, sc, "d-pos", &a.newPOS, tr.PlacePOS, 0.65)
					if md3.Button(c, sc, "d-add", tr.Add, md3.IconPlus, md3.BtnFilled, !canAdd) {
						addEntry()
					}
				})
			}
			ui.Text(c, tr.DictHelp).FontSize(11.5).TextColor(sc.OnSurfaceVariant).LineHeight(1.35)
		})

		ui.Column(c).FillWidth().Padding(14, pickFloat(compact, 12, 18)).Radius(22).Background(sc.SurfaceContainerLow).Gap(6).Children(func() {
			if !compact {
				ui.Row(c).FillWidth().Padding(4, 8, 8, 8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tr.ColSurface).FontSize(11).FontWeight(700).TextColor(sc.OnSurfaceVariant).Grow(1.3)
					ui.Text(c, tr.ColReading).FontSize(11).FontWeight(700).TextColor(sc.OnSurfaceVariant).Grow(1.4)
					ui.Text(c, tr.ColAccent).FontSize(11).FontWeight(700).TextColor(sc.OnSurfaceVariant).Grow(0.8)
					ui.Text(c, tr.ColPOS).FontSize(11).FontWeight(700).TextColor(sc.OnSurfaceVariant).Grow(0.6)
					ui.Box(c).Width(34)
				})
				ui.Box(c).FillWidth().Height(1).Background(sc.OutlineVariant.Alpha(0.45))
			}

			if len(a.dictRows) == 0 {
				ui.Box(c).FillWidth().Padding(24).Center().Children(func() {
					ui.Text(c, tr.DictEmpty).FontSize(13).TextColor(sc.OnSurfaceVariant)
				})
			} else if compact {
				for i, r := range a.dictRows {
					acc := r.Accent
					if acc == "" {
						acc = tr.AutoAccent
					}
					ui.Row(c.Key(i)).FillWidth().Padding(10, 12).Radius(14).
						Background(sc.SurfaceContainerLowest.Alpha(0.75)).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Text(c, r.Surface).FontSize(13.5).FontWeight(700).TextColor(sc.OnSurface).MaxLines(1).Ellipsis("…")
								ui.Text(c, r.Reading).FontSize(13).TextColor(sc.OnSurfaceVariant).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
							})
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Text(c, tr.ColAccent+": "+acc).FontSize(11.5).FontWeight(600).TextColor(sc.Primary)
								ui.Text(c, "·  "+r.POS).FontSize(11.5).TextColor(sc.OnSurfaceVariant)
							})
						})
						if md3.IconButton(c, sc, "rm", md3.IconTrash, tr.DeleteEntry, 36, md3.BtnText, false, false) {
							a.dictRows = append(a.dictRows[:i], a.dictRows[i+1:]...)
							a.dictDirty = true
						}
					})
				}
			} else {
				for i, r := range a.dictRows {
					ui.Row(c.Key(i)).FillWidth().Padding(8, 8).Radius(12).
						Background(sc.SurfaceContainerLowest.Alpha(0.7)).AlignItems(ui.Center).Children(func() {
						ui.Text(c, r.Surface).FontSize(13.5).FontWeight(600).TextColor(sc.OnSurface).Grow(1.3)
						ui.Text(c, r.Reading).FontSize(13.5).TextColor(sc.OnSurface).Grow(1.4)
						acc := r.Accent
						if acc == "" {
							acc = tr.AutoAccent
						}
						ui.Text(c, acc).FontSize(12.5).TextColor(sc.Primary).Grow(0.8)
						ui.Text(c, r.POS).FontSize(12.5).TextColor(sc.OnSurfaceVariant).Grow(0.6)
						if md3.IconButton(c, sc, "rm", md3.IconTrash, tr.DeleteEntry, 32, md3.BtnText, false, false) {
							a.dictRows = append(a.dictRows[:i], a.dictRows[i+1:]...)
							a.dictDirty = true
						}
					})
				}
			}
		})
	})
}

// --- Page 4: OpenAI-Compatible TTS API Server ---

func (a *App) viewAPI(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog, compact bool) {
	ui.Column(c).FillWidth().Gap(pickFloat(compact, 14, 18)).Children(func() {
		cardBg := sc.SurfaceContainerLow
		if a.apiRunning {
			cardBg = sc.TertiaryContainer.Mix(sc.SurfaceContainerLow, 0.55)
		}
		ui.Row(c).FillWidth().Padding(pickFloat(compact, 16, 20), pickFloat(compact, 16, 22)).Radius(22).Background(cardBg).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Wrap().Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Grow(1).MinWidth(pickFloat(compact, 200, 0)).Children(func() {
				dotCol := sc.Outline
				if a.apiRunning {
					dotCol = sc.Tertiary
				}
				ui.Box(c).Size(42, 42).Radius(21).Background(dotCol.Alpha(0.18)).Center().Shrink(0).Children(func() {
					ui.Icon(c, md3.IconAPI).Size(21, 21).TextColor(dotCol)
				})
				ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
					st := tr.ServerStopped
					sub := tr.ServerStoppedSub
					if a.apiRunning {
						st = fmt.Sprintf(tr.ServerRunningFmt, a.apiAddr)
						sub = tr.ServerRunningSub
					}
					ui.Text(c, st).FontSize(pickFloat(compact, 15, 16)).FontWeight(700).TextColor(sc.OnSurface).MaxLines(1).Ellipsis("…")
					ui.Text(c, sub).FontSize(12).TextColor(sc.OnSurfaceVariant)
				})
			})
			if a.apiRunning {
				if md3.Button(c, sc, "api-stop", tr.StopServer, md3.IconStop, md3.BtnDangerTonal, false) {
					a.stopAPIServer()
				}
			} else {
				if md3.Button(c, sc, "api-start", tr.StartServer, md3.IconPlay, md3.BtnFilled, false) {
					a.startAPIServer()
				}
			}
		})

		ui.Column(c).FillWidth().Padding(pickFloat(compact, 16, 20)).Radius(22).Background(sc.SurfaceContainerLow).Gap(14).Children(func() {
			ui.Text(c, tr.ServerSettings).FontSize(14.5).FontWeight(600).TextColor(sc.OnSurface)
			renderFields := func() {
				addrCol := ui.Column(c).Gap(5)
				keyCol := ui.Column(c).Gap(5)
				if compact {
					addrCol.FillWidth()
					keyCol.FillWidth()
				} else {
					addrCol.Grow(1)
					keyCol.Grow(1)
				}
				addrCol.Children(func() {
					ui.Text(c, tr.ListenAddr).FontSize(12).FontWeight(500).TextColor(sc.OnSurfaceVariant)
					a.styledInput(c, sc, "api-addr", &a.apiAddr, "127.0.0.1:8080", 1)
				})
				keyCol.Children(func() {
					ui.Text(c, tr.BearerKey).FontSize(12).FontWeight(500).TextColor(sc.OnSurfaceVariant)
					a.styledInput(c, sc, "api-key", &a.apiKey, tr.BearerPlace, 1)
				})
			}
			if compact {
				ui.Column(c).FillWidth().Gap(10).Children(renderFields)
			} else {
				ui.Row(c).FillWidth().Gap(12).Children(renderFields)
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Wrap().Children(func() {
				ui.Text(c, tr.DefaultRespFmt).FontSize(12).FontWeight(500).TextColor(sc.OnSurfaceVariant).Margin(0, 4, 0, 0)
				for _, f := range []string{"mp3", "wav", "flac", "opus", "aac", "pcm"} {
					if md3.Chip(c, sc, "afmt-"+f, strings.ToUpper(f), a.apiDefFmt == f, false, !a.canEncodeFormat(f)) {
						a.apiDefFmt = f
					}
				}
			})
		})

		sampleVoice := "alloy"
		if v := a.currentVoice(); v != nil {
			if len(v.Info.Aliases) > 0 {
				sampleVoice = v.Info.Aliases[0]
			} else if v.Info.Name != "" {
				sampleVoice = v.Info.Name
			}
		}
		sampleVoiceJSON := strings.ReplaceAll(fmt.Sprintf("%q", sampleVoice), "'", `'\''`)
		curlCmd := fmt.Sprintf(
			`curl -s http://%s/v1/audio/speech -H "Content-Type: application/json" -d '{"model":"tts-1","voice":%s,"input":"こんにちは、voiceweak！","response_format":"%s"}' -o speech.%s`,
			a.apiAddr, sampleVoiceJSON, a.apiDefFmt, a.apiDefFmt,
		)
		ui.Column(c).FillWidth().Padding(pickFloat(compact, 14, 18), pickFloat(compact, 16, 20)).Radius(22).Background(sc.SurfaceContainerLow).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Text(c, tr.QuickExample).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
				if md3.Button(c, sc, "copy-curl", tr.CopyCurl, md3.IconCopy, md3.BtnTonal, false) {
					c.WriteClipboard(curlCmd)
					a.showToast(tr.CopiedCurl)
				}
			})
			ui.Box(c).FillWidth().Padding(12, 14).Radius(14).Background(sc.SurfaceContainerLowest).
				Border(1, sc.OutlineVariant.Alpha(0.55)).Children(func() {
				ui.Text(c, curlCmd).FontSize(pickFloat(compact, 11, 12)).TextColor(sc.OnSurfaceVariant).LineHeight(1.45)
			})
		})

		a.apiMu.Lock()
		logs := append([]string(nil), a.apiLogs...)
		a.apiMu.Unlock()
		ui.Column(c).FillWidth().Padding(18, 20).Radius(22).Background(sc.SurfaceContainerLow).Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, tr.RequestLog).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
				if len(logs) > 0 {
					clr := ui.ButtonBase(c.Key("api-clr")).Padding(3, 8).Radius(10).Cursor(ui.CursorPointer).Label(tr.Clear).FocusRing(false)
					clr.Children(func() { ui.Text(c, tr.Clear).FontSize(12).FontWeight(600).TextColor(sc.Primary) })
					if clr.Clicked() {
						a.apiMu.Lock()
						a.apiLogs = nil
						a.apiMu.Unlock()
					}
				}
			})
			if len(logs) == 0 {
				ui.Text(c, tr.NoRequests).FontSize(12.5).TextColor(sc.OnSurfaceVariant)
			} else {
				for i, line := range logs {
					if i >= 12 {
						break
					}
					ui.Text(c.Key(i), line).FontSize(11.5).TextColor(sc.OnSurfaceVariant).LineHeight(1.4)
				}
			}
		})
	})
}

// --- Page 5: Settings ---

func (a *App) viewSettings(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog, compact bool, winW float32) {
	padV := pickFloat(compact, 16, 22)
	padH := pickFloat(compact, 16, 24)
	ui.Column(c).FillWidth().Gap(pickFloat(compact, 14, 18)).Children(func() {
		ui.Column(c).FillWidth().Padding(padV, padH).Radius(24).Background(sc.SurfaceContainerLow).Gap(pickFloat(compact, 16, 18)).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Icon(c, md3.IconPalette).Size(22, 22).TextColor(sc.Primary)
				ui.Text(c, tr.Appearance).FontSize(18).FontWeight(700).TextColor(sc.OnSurface)
			})

			// Language selector: Auto | 简体中文 | 繁體中文 | 日本語 | English
			langIdx := 0
			for i, opt := range i18n.AllOptions {
				if a.langPref == opt {
					langIdx = i
					break
				}
			}
			if compact {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						ui.Text(c, tr.Language).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
						ui.Text(c, tr.LanguageDesc).FontSize(12).TextColor(sc.OnSurfaceVariant)
					})
					ui.Row(c.Key("lang-seg")).FillWidth().Gap(6).Wrap().Children(func() {
						for i, lbl := range tr.LangButtonLabels() {
							if md3.Chip(c, sc, i, lbl, langIdx == i, false, false) {
								a.langPref = i18n.AllOptions[i]
								a.dictMsg = ""
							}
						}
					})
				})
			} else {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(16).Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						ui.Text(c, tr.Language).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
						ui.Text(c, tr.LanguageDesc).FontSize(12.5).TextColor(sc.OnSurfaceVariant)
					})
					if md3.SegmentedPills(c, sc, "lang-seg", tr.LangButtonLabels(), &langIdx) {
						a.langPref = i18n.AllOptions[langIdx]
						a.dictMsg = ""
					}
				})
			}

			// Theme segmented pill bar: System | Light | Dark
			modeIdx := 0
			switch a.themeMode {
			case md3.ModeLight:
				modeIdx = 1
			case md3.ModeDark:
				modeIdx = 2
			}
			themeLabels := []string{tr.ThemeSystem, tr.ThemeLight, tr.ThemeDark}
			if compact {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						ui.Text(c, tr.Theme).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
						ui.Text(c, tr.ThemeDesc).FontSize(12).TextColor(sc.OnSurfaceVariant)
					})
					if md3.SegmentedPillsCompact(c, sc, "theme-seg", themeLabels, &modeIdx) {
						a.themeMode = []md3.ThemeMode{md3.ModeSystem, md3.ModeLight, md3.ModeDark}[modeIdx]
					}
				})
			} else {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(16).Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						ui.Text(c, tr.Theme).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
						ui.Text(c, tr.ThemeDesc).FontSize(12.5).TextColor(sc.OnSurfaceVariant)
					})
					if md3.SegmentedPills(c, sc, "theme-seg", themeLabels, &modeIdx) {
						a.themeMode = []md3.ThemeMode{md3.ModeSystem, md3.ModeLight, md3.ModeDark}[modeIdx]
					}
				})
			}

			// Colour swatches + OKLCH hue bar.
			ui.Column(c).FillWidth().Gap(12).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Wrap().Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						ui.Text(c, tr.Colour).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
						ui.Text(c, tr.ColourDesc).FontSize(pickFloat(compact, 12, 12.5)).TextColor(sc.OnSurfaceVariant)
					})
					if a.colorFromAvatar {
						ui.Box(c).Padding(4, 10).Radius(10).Background(sc.PrimaryContainer).Children(func() {
							ui.Text(c, tr.AutoFromAvatar).FontSize(11).FontWeight(600).TextColor(sc.OnPrimaryContainer)
						})
					}
				})
				curHex := md3.ToHex(a.activeSeed())
				ui.Row(c).FillWidth().Gap(10).Wrap().AlignItems(ui.Center).Children(func() {
					for i, hx := range md3.PresetSwatches {
						sel := !a.colorFromAvatar && strings.EqualFold(curHex, hx)
						if md3.SwatchButton(c, sc, i, hx, sel) {
							a.colorFromAvatar = false
							a.manualSeed = ui.Hex(hx)
							a.hueDeg = md3.HueOf(a.manualSeed)
						}
					}
				})
				dispHue := a.hueDeg
				if a.colorFromAvatar {
					dispHue = md3.HueOf(a.activeSeed())
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(14).Children(func() {
					ui.Text(c, tr.Hue).FontSize(13).FontWeight(500).TextColor(sc.OnSurfaceVariant).Width(38)
					if md3.Slider(c, sc, "hue-bar", &dispHue, 0, 360, md3.SliderOpts{
						Label:  tr.Hue,
						TrackH: 14,
						HitH:   pickFloat(compact, 36, 0),
						Hue:    true,
					}) {
						a.colorFromAvatar = false
						a.hueDeg = dispHue
						a.manualSeed = md3.ColorFromHue(a.hueDeg)
					}
				})
			})

			// 5 Palette style cards (localized title & subtitle).
			ui.Column(c).FillWidth().Gap(10).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, tr.Palette).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
					ui.Text(c, tr.PaletteDesc).FontSize(pickFloat(compact, 12, 12.5)).TextColor(sc.OnSurfaceVariant)
				})
				seed := a.activeSeed()
				pGap := pickFloat(compact, 8, 10)
				pCardW := float32(148)
				if compact {
					inner := winW - 28 - padH*2
					if inner >= 260 {
						pCardW = float32(math.Floor(float64((inner - pGap) / 2)))
					}
				}
				ui.Row(c).FillWidth().Gap(pGap).Wrap().Children(func() {
					for _, meta := range md3.AllPaletteStyles {
						t, sub := tr.PaletteText(string(meta.Style))
						lm := md3.PaletteMeta{Style: meta.Style, Title: t, Subtitle: sub}
						if md3.PaletteCardWidth(c, sc, seed, lm, a.paletteStyle == meta.Style, pCardW) {
							a.paletteStyle = meta.Style
						}
					}
				})
			})

			ui.Box(c).FillWidth().Height(1).Background(sc.OutlineVariant.Alpha(0.45))

			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(16).Children(func() {
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, tr.AvatarColorTitle).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
					ui.Text(c, tr.AvatarColorDesc).FontSize(pickFloat(compact, 12, 12.5)).TextColor(sc.OnSurfaceVariant)
				})
				md3.Switch(c, sc, "sw-avatar-col", &a.colorFromAvatar, tr.AvatarColorTitle)
			})

			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(16).Children(func() {
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, tr.WavyTitle).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
					ui.Text(c, tr.WavyDesc).FontSize(pickFloat(compact, 12, 12.5)).TextColor(sc.OnSurfaceVariant)
				})
				md3.Switch(c, sc, "sw-wavy", &a.wavyBar, tr.WavyTitle)
			})

			zPct := a.zoom * 100
			if compact {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
						ui.Text(c, tr.ScaleTitle).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
						ui.Textf(c, "%d%%", int(math.Round(a.zoom*100))).FontSize(12.5).FontWeight(600).TextColor(sc.OnSurfaceVariant)
					})
					if md3.Slider(c, sc, "sl-zoom", &zPct, 80, 140, md3.SliderOpts{Label: tr.ScaleTitle, TrackH: 5, HitH: 34}) {
						a.zoom = math.Round(zPct/5) * 5 / 100.0
					}
				})
			} else {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(16).Children(func() {
					ui.Column(c).Gap(2).Width(210).Children(func() {
						ui.Text(c, tr.ScaleTitle).FontSize(14).FontWeight(600).TextColor(sc.OnSurface)
						ui.Textf(c, "%d%%", int(math.Round(a.zoom*100))).FontSize(12.5).TextColor(sc.OnSurfaceVariant)
					})
					if md3.Slider(c, sc, "sl-zoom", &zPct, 80, 140, md3.SliderOpts{Label: tr.ScaleTitle, TrackH: 5}) {
						a.zoom = math.Round(zPct/5) * 5 / 100.0
					}
				})
			}
		})

		ui.Column(c).FillWidth().Padding(padV, padH).Radius(24).Background(sc.SurfaceContainerLow).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Wrap().Children(func() {
				ui.Text(c, tr.PathsTitle).FontSize(16).FontWeight(700).TextColor(sc.OnSurface)
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					if a.configExists {
						if md3.IconButton(c, sc, "cfg-del", md3.IconTrash, tr.DeleteConfig, 40, md3.BtnDangerTonal, false, false) {
							a.deleteConfigDialog()
						}
					}
					if md3.Button(c, sc, "cfg-save", tr.SaveConfig, md3.IconSave, md3.BtnFilled, false) {
						a.saveConfigPrefs()
					}
				})
			})
			cfgPath := a.cfg.LoadedFrom
			if cfgPath == "" {
				cfgPath = syllafmt.DefaultConfigPath() + " " + tr.NotSavedYet
			}
			a.infoRow(c, sc, tr.ConfigFile, cfgPath, compact)
			a.infoRow(c, sc, tr.VoicesDir, a.cfg.VoicesDir, compact)
			a.infoRow(c, sc, tr.Dictionary, pickStr(a.dicOK, a.dicResolved, a.cfg.DicDir+" "+tr.MissingTag), compact)
			a.infoRow(c, sc, tr.UserDict, a.cfg.UserDic, compact)
			if isMobileOS() {
				a.infoRow(c, sc, tr.Export, "Download/voiceweak/", compact)
			}
			encInfo := pickStr(a.hasFFmpeg, tr.FFmpegOK, tr.FFmpegMissing)
			if !a.hasFFmpeg && isMobileOS() {
				var nativeFmts []string
				for _, f := range []string{"aac", "opus"} {
					if syllafmt.HasCustomAudioEncoder(f) {
						nativeFmts = append(nativeFmts, strings.ToUpper(f))
					}
				}
				if len(nativeFmts) > 0 {
					encInfo = "MP3 (built-in) · MediaCodec (" + strings.Join(nativeFmts, ", ") + ")"
				} else {
					encInfo = "MP3 (built-in)"
				}
			}
			a.infoRow(c, sc, tr.FFmpeg, encInfo, compact)
		})
	})
}

func (a *App) infoRow(c *ui.Context, sc md3.Scheme, k, v string, compact bool) {
	if compact {
		ui.Column(c.Key(k)).FillWidth().Padding(8, 12).Radius(12).Background(sc.SurfaceContainerLowest.Alpha(0.65)).
			Gap(2).Children(func() {
			ui.Text(c, k).FontSize(11).FontWeight(600).TextColor(sc.OnSurfaceVariant)
			ui.Text(c, v).FontSize(12).TextColor(sc.OnSurface).MaxLines(2).Ellipsis("…")
		})
		return
	}
	ui.Row(c.Key(k)).FillWidth().Padding(7, 12).Radius(11).Background(sc.SurfaceContainerLowest.Alpha(0.65)).
		AlignItems(ui.Center).Gap(14).Children(func() {
		ui.Text(c, k).FontSize(12.5).FontWeight(600).TextColor(sc.OnSurfaceVariant).Width(108).Shrink(0)
		ui.Text(c, v).FontSize(12.5).TextColor(sc.OnSurface).MaxLines(1).Ellipsis("…").Grow(1)
	})
}

func (a *App) styledInput(c *ui.Context, sc md3.Scheme, key string, val *string, placeholder string, grow float32) {
	ui.Box(c.Key(key)).Grow(grow).MinWidth(0).Height(38).Radius(12).
		Background(sc.SurfaceContainerLowest).Border(1, sc.OutlineVariant.Alpha(0.75)).
		PaddingX(12).Center().Children(func() {
		ui.TextInputBase(c.Key("in"), val).FillWidth().
			FontSize(13).TextColor(sc.OnSurface).
			Placeholder(placeholder).PlaceholderColor(sc.OnSurfaceVariant.Alpha(0.65)).
			CaretColor(sc.Primary).FocusRing(false)
	})
}

// --- Docked Compact Player Bar (Mobile / Narrow Widths) ---

func (a *App) viewMobilePlayerBar(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog) {
	hasTake := a.activeTake != nil
	barBg := sc.SurfaceContainerHigh.Mix(sc.Surface, 0.14)

	ui.Box(c.Key("playerbar-mobile-wrap")).FillWidth().Shrink(0).Padding(4, 10, 6, 10).Children(func() {
		ui.Box(c.Key("playerbar-mobile")).FillWidth().
			Radius(20).Background(barBg).
			Border(1, sc.OutlineVariant.Alpha(0.45)).
			Shadow(0, 4, 14, -2, sc.Shadow).
			Padding(8, 10, 6, 10).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					if hasTake {
						a.drawAvatar(c, sc, a.avatarForVoice(a.activeTake.VoiceName), a.activeTake.VoiceName, 36, 10)
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, truncateRunes(a.activeTake.Text, 24)).FontSize(12.5).FontWeight(600).
								TextColor(sc.OnSurface).MaxLines(1).Ellipsis("…")
							sub := a.activeTake.VoiceName
							if a.activeTake.Emotion != "" {
								sub += " · " + a.activeTake.Emotion
							}
							ui.Text(c, sub).FontSize(10.5).TextColor(sc.OnSurfaceVariant).MaxLines(1).Ellipsis("…")
						})
					} else if v := a.currentVoice(); v != nil {
						a.drawAvatar(c, sc, v.Avatar, v.Info.Name, 36, 10)
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, tr.ReadyToSynth).FontSize(12.5).FontWeight(600).TextColor(sc.OnSurface).MaxLines(1).Ellipsis("…")
							ui.Text(c, v.Info.Name).FontSize(10.5).TextColor(sc.OnSurfaceVariant).MaxLines(1).Ellipsis("…")
						})
					} else {
						ui.Box(c).Size(36, 36).Radius(10).Background(sc.SurfaceContainerHighest).Center().Shrink(0).Children(func() {
							ui.Icon(c, md3.IconWave).Size(18, 18).TextColor(sc.OnSurfaceVariant)
						})
						ui.Text(c, tr.NoVoicebank).FontSize(12).TextColor(sc.OnSurfaceVariant).Grow(1).MinWidth(0).MaxLines(1).Ellipsis("…")
					}

					if md3.IconButton(c, sc, "pb-replay", md3.IconReplay, tr.Replay, 30, md3.BtnText, false, !hasTake) {
						a.replayTake()
					}
					playIcon := md3.IconPlay
					playLbl := tr.Play
					if a.playing {
						playIcon = md3.IconPause
						playLbl = tr.Pause
					}
					if md3.IconButton(c, sc, "pb-play", playIcon, playLbl, 36, md3.BtnFilled, a.playing, a.synthesizing) {
						a.togglePlay()
					}
					if isMobileOS() {
						if md3.IconButton(c, sc, "pb-share", md3.IconShare, tr.ShareAudio, 30, md3.BtnText, false, !hasTake) {
							a.shareTake(a.activeTake)
						}
					}
					if md3.IconButton(c, sc, "pb-save", md3.IconSave, tr.ExportAudio, 30, md3.BtnTonal, false, !hasTake) {
						a.exportTake(a.activeTake)
					}
				})

				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					var posDur, totDur time.Duration
					if hasTake {
						totDur = a.activeTake.Duration
						posDur = time.Duration(a.seekFrac * float64(totDur))
					}
					ui.Text(c, formatDur(posDur)).FontSize(10).FontWeight(500).TextColor(sc.OnSurfaceVariant).Width(28).TextAlign(ui.End)

					var sought bool
					if hasTake && !a.wavyBar && len(a.activeTake.Peaks) > 0 {
						sought = md3.WaveformScrubber(c, sc, "pb-wave", &a.seekFrac, a.activeTake.Peaks, a.playing, false, &a.seeking)
					} else {
						sought = md3.Slider(c, sc, "pb-seek", &a.seekFrac, 0, 1, md3.SliderOpts{
							Label:    tr.Seek,
							TrackH:   4,
							HitH:     26,
							Wavy:     a.wavyBar,
							Waving:   a.playing,
							Disabled: !hasTake,
							Pressed:  &a.seeking,
						})
					}
					if sought && hasTake {
						a.seekToFrac(a.seekFrac)
					}
					ui.Text(c, formatDur(totDur)).FontSize(10).FontWeight(500).TextColor(sc.OnSurfaceVariant).Width(28)
				})
			})
		})
	})
}

// --- Floating Bottom Player Bar ---

func (a *App) viewPlayerBar(c *ui.Context, sc md3.Scheme, tr *i18n.Catalog) {
	hasTake := a.activeTake != nil
	barBg := sc.SurfaceContainerHigh.Mix(sc.Surface, 0.14)

	ui.Box(c.Key("playerbar")).Absolute().Left(16).Right(16).Bottom(12).Height(82).ZIndex(20).
		Radius(24).Background(barBg).
		Border(1, sc.OutlineVariant.Alpha(0.45)).
		Shadow(0, 8, 24, -2, sc.Shadow).
		Padding(8, 18).Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).Gap(16).Children(func() {
			ui.Row(c).Width(220).Shrink(0).AlignItems(ui.Center).Gap(11).Children(func() {
				if hasTake {
					a.drawAvatar(c, sc, a.avatarForVoice(a.activeTake.VoiceName), a.activeTake.VoiceName, 48, 12)
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, truncateRunes(a.activeTake.Text, 20)).FontSize(13).FontWeight(600).
							TextColor(sc.OnSurface).MaxLines(1).Ellipsis("…")
						sub := a.activeTake.VoiceName
						if a.activeTake.Emotion != "" {
							sub += " · " + a.activeTake.Emotion
						}
						ui.Text(c, sub).FontSize(11).TextColor(sc.OnSurfaceVariant).MaxLines(1).Ellipsis("…")
					})
				} else if v := a.currentVoice(); v != nil {
					a.drawAvatar(c, sc, v.Avatar, v.Info.Name, 48, 12)
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, tr.ReadyToSynth).FontSize(13).FontWeight(600).TextColor(sc.OnSurface)
						ui.Text(c, v.Info.Name).FontSize(11).TextColor(sc.OnSurfaceVariant)
					})
				} else {
					ui.Box(c).Size(48, 48).Radius(12).Background(sc.SurfaceContainerHighest).Center().Children(func() {
						ui.Icon(c, md3.IconWave).Size(22, 22).TextColor(sc.OnSurfaceVariant)
					})
					ui.Text(c, tr.NoVoicebank).FontSize(12.5).TextColor(sc.OnSurfaceVariant)
				}
			})

			ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(2).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					if md3.IconButton(c, sc, "pb-replay", md3.IconReplay, tr.Replay, 32, md3.BtnText, false, !hasTake) {
						a.replayTake()
					}
					playIcon := md3.IconPlay
					playLbl := tr.Play
					if a.playing {
						playIcon = md3.IconPause
						playLbl = tr.Pause
					}
					if md3.IconButton(c, sc, "pb-play", playIcon, playLbl, 38, md3.BtnFilled, a.playing, a.synthesizing) {
						a.togglePlay()
					}
				})

				ui.Row(c).FillWidth().MaxWidth(520).AlignItems(ui.Center).Gap(8).Children(func() {
					var posDur, totDur time.Duration
					if hasTake {
						totDur = a.activeTake.Duration
						posDur = time.Duration(a.seekFrac * float64(totDur))
					}
					ui.Text(c, formatDur(posDur)).FontSize(10.5).FontWeight(500).TextColor(sc.OnSurfaceVariant).Width(30).TextAlign(ui.End)

					var sought bool
					if hasTake && !a.wavyBar && len(a.activeTake.Peaks) > 0 {
						sought = md3.WaveformScrubber(c, sc, "pb-wave", &a.seekFrac, a.activeTake.Peaks, a.playing, false, &a.seeking)
					} else {
						sought = md3.Slider(c, sc, "pb-seek", &a.seekFrac, 0, 1, md3.SliderOpts{
							Label:    tr.Seek,
							TrackH:   4,
							Wavy:     a.wavyBar,
							Waving:   a.playing,
							Disabled: !hasTake,
							Pressed:  &a.seeking,
						})
					}
					if sought && hasTake {
						a.seekToFrac(a.seekFrac)
					}
					ui.Text(c, formatDur(totDur)).FontSize(10.5).FontWeight(500).TextColor(sc.OnSurfaceVariant).Width(30)
				})
			})

			ui.Row(c).Width(206).Shrink(0).AlignItems(ui.Center).Justify(ui.End).Gap(6).Children(func() {
				volIcon := md3.IconVolume
				if a.muted || a.volume <= 0.01 {
					volIcon = md3.IconVolumeMute
				}
				if md3.IconButton(c, sc, "pb-mute", volIcon, tr.MuteUnmute, 32, md3.BtnText, false, false) {
					if a.muted {
						a.muted = false
						if a.volume <= 0.01 {
							a.volume = max(a.prevVol, 0.5)
						}
					} else {
						a.prevVol = a.volume
						a.muted = true
					}
					a.applyVolume()
				}
				dispVol := a.volume
				if a.muted {
					dispVol = 0
				}
				ui.Box(c).Width(92).Children(func() {
					if md3.Slider(c, sc, "pb-vol", &dispVol, 0, 1, md3.SliderOpts{Label: tr.Volume, TrackH: 4}) {
						a.volume = dispVol
						a.muted = dispVol <= 0.005
						a.applyVolume()
					}
				})
				if md3.IconButton(c, sc, "pb-save", md3.IconSave, tr.ExportAudio, 34, md3.BtnTonal, false, !hasTake) {
					a.exportTake(a.activeTake)
				}
			})
		})
	})
}

func pickStr(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func pickFloat(cond bool, a, b float32) float32 {
	if cond {
		return a
	}
	return b
}
