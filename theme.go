package main

import (
	"sync"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/config"
)

const panelCornerRadius = 26

var springSnappy = tahoe.SpringSnappy()
var accentOptions = tahoe.AccentOptions()

type appThemeState struct {
	Appearance string // "system", "light", "dark"
	GlassLevel string // "clear", "regular", "frosted"
	Accent     string // "system" 或 accentOptions 中的 ID
}

var (
	themeMu     sync.RWMutex
	activeTheme = appThemeState{
		Appearance: "system",
		GlassLevel: "regular",
		Accent:     "system",
	}
)

func getActiveTheme() appThemeState {
	themeMu.RLock()
	st := activeTheme
	themeMu.RUnlock()
	return st
}

func setActiveTheme(st appThemeState) {
	if st.Appearance == "" {
		st.Appearance = "system"
	}
	if st.GlassLevel == "" {
		st.GlassLevel = "regular"
	}
	if st.Accent == "" {
		st.Accent = "system"
	}
	themeMu.Lock()
	activeTheme = st
	themeMu.Unlock()
}

func themeStateFromConfig(cfg config.Settings) appThemeState {
	return appThemeState{Appearance: cfg.ThemeAppearance, GlassLevel: cfg.GlassLevel, Accent: cfg.AccentColor}
}

func (st appThemeState) config(dark bool) tahoe.Config {
	switch st.Appearance {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	accent := accentColorFor(st.Accent, dark)
	return tahoe.Config{SVGOnly: true, Appearance: tahoe.Appearance(st.Appearance), GlassLevel: tahoe.GlassLevel(st.GlassLevel), Accent: accent}
}

func withAppTheme(c *ui.Context, fn func()) {
	st := getActiveTheme()
	cfg := st.config(c.Theme().Dark)
	custom := cfg.Accent.A != 0
	base := c.Theme()
	switch cfg.Appearance {
	case tahoe.Light:
		base = ui.LightTheme()
	case tahoe.Dark:
		base = ui.DarkTheme()
	}
	if cfg.Accent.A == 0 {
		cfg.Accent = base.Accent
	}
	tahoe.WithTheme(c, cfg, func() {
		theme := *c.Theme()
		// The SDK chooses a solid accent for focus; retain SnipGo’s selection and focus colors.
		theme.Focus = base.Focus
		if custom {
			black := ui.RGB(0, 0, 0)
			theme.AccentHover = cfg.Accent.Mix(black, .08)
			theme.AccentPressed = cfg.Accent.Mix(black, .16)
			theme.Selection = cfg.Accent.Alpha(.24)
			theme.Focus = cfg.Accent.Alpha(.55)
		}
		if c.Preferences().HighContrast {
			theme.Focus = theme.Accent
		}
		ui.Themed(c, &theme).Fill().Background(ui.Transparent).Children(fn)
	})
}

func applyWindowTheme(w *mygo.Window, st appThemeState) {
	applyWindowAppearance(w, st.Appearance)
	tahoe.ApplyWindow(w, st.config(false))
}

func applyContentTheme(w *mygo.Window, st appThemeState) {
	applyWindowAppearance(w, st.Appearance)
	tahoe.ApplyContentWindow(w, st.config(false))
}

func stageBackground(c *ui.Context, dark bool) ui.Color {
	col := ui.RGBA(236, 240, 247, .62)
	if dark {
		col = ui.RGBA(12, 14, 20, .48)
	}
	if c.Preferences().ReduceTransparency {
		return tahoe.ContentColor(dark).Mix(ui.RGB(col.R, col.G, col.B), float32(col.A)/255)
	}
	return col
}

func accentColorFor(id string, dark bool) ui.Color {
	if id == "" || id == "system" {
		return ui.Color{}
	}
	for _, opt := range accentOptions {
		if opt.ID == id {
			if dark {
				return opt.Dark
			}
			return opt.Light
		}
	}
	return ui.Color{}
}

func vibrancyForGlassLevel(level string) mygo.Vibrancy {
	if level == "clear" {
		return mygo.VibrancyGlassClear
	}
	return mygo.VibrancyGlass
}

func glassTintColor(level tahoe.GlassLevel, dark bool) ui.Color {
	switch level {
	case "clear":
		if dark {
			return ui.Color{}
		}
		return ui.RGBA(248, 250, 255, 0.28)
	case "frosted":
		if dark {
			return ui.RGBA(18, 20, 28, 0.48)
		}
		return ui.RGBA(250, 252, 255, 0.68)
	default:
		if dark {
			return ui.RGBA(18, 20, 28, 0.18)
		}
		return ui.RGBA(248, 250, 255, 0.48)
	}
}

func liquidGlassCapsule(c *ui.Context, el ui.Element, radius float32, native bool) ui.Element {
	p := tahoe.CurrentPalette(c)
	level := tahoe.CurrentConfig(c).GlassLevel
	style := glass.Regular
	if level == tahoe.Clear {
		style = glass.Clear
	}
	if c.Preferences().ReduceTransparency {
		return el.Radius(radius).Background(tahoe.ContentColor(p.Dark)).Border(1, p.PanelRim)
	}
	el.Radius(radius).Material(glass.Glass{
		Style:  style,
		Tint:   glassTintColor(level, p.Dark),
		Native: native,
	})
	if !native {
		shadowCol := ui.RGBA(0, 0, 0, 0.14)
		if p.Dark {
			shadowCol = ui.RGBA(0, 0, 0, 0.34)
		}
		el.Border(1, p.PanelRim).Shadow(0, 4, 14, 0, shadowCol)
	}
	return el
}

func glassGroupBtn(c *ui.Context, add func(ui.Element) ui.Element, ic *ui.SVG, label, tip string) bool {
	if c.Vibrancy() {
		return actionPillBtn(c, ic, label, tip, false, true)
	}
	p := tahoe.CurrentPalette(c)
	btn := add(ui.ButtonBase(c).
		Label(label).
		Tooltip(tip).
		Height(26).
		Padding(0, 9).
		Gap(4).
		AlignItems(ui.Center).
		Radius(13).
		Shrink(0).
		Cursor(ui.CursorPointer))
	targetScale := float32(1.0)
	if btn.Pressed() {
		targetScale = 0.94
	}
	if sc := btn.AnimateTo("gb-sc", targetScale, tahoe.SpringPop()); sc != 1.0 && !c.Preferences().ReduceMotion {
		btn.Scale(sc, sc)
	}
	bgTarget := ui.Transparent
	if btn.Hovered() {
		bgTarget = p.SubtleBtnHover
	}
	btn.Background(btn.AnimateColor("gb-bg", bgTarget, tahoe.ColorMorph())).
		Border(1, p.SubtleBorder).
		InsetShadow(0, 1, 0, 0, p.CardTopRim).
		Children(func() {
			if ic != nil {
				ui.Icon(c, ic).FontSize(14).TextColor(p.Text)
			}
			ui.Text(c, label).FontSize(tahoe.TextSize(c, 12)).FontWeight(500).NoWrap().TextColor(p.Text)
		})
	return btn.Clicked()
}

func macTrafficCloseBtn(c *ui.Context, label, tip string) bool {
	btn := ui.ButtonBase(c.Key("traffic-close-"+label)).
		Label(label).
		Tooltip(tip).
		Size(20, 20).
		Shrink(0).
		Cursor(ui.CursorPointer)
	hovered := btn.Hovered()
	pressed := btn.Pressed()
	targetScale := float32(1.0)
	if pressed {
		targetScale = 0.93
	} else if hovered {
		targetScale = 1.06
	}
	sc := btn.AnimateTo("traffic-scale", targetScale, tahoe.SpringPop())
	if sc != 1.0 && !c.Preferences().ReduceMotion {
		btn.Scale(sc, sc)
	}
	fillTarget := ui.RGB(255, 95, 87)
	glyphTarget := ui.RGB(128, 22, 18)
	if pressed {
		fillTarget = ui.RGB(224, 68, 62)
		glyphTarget = ui.RGB(66, 6, 4)
	} else if hovered {
		fillTarget = ui.RGB(255, 82, 74)
		glyphTarget = ui.RGB(66, 6, 4)
	}
	fill := btn.AnimateColor("traffic-fill", fillTarget, tahoe.ColorMorph())
	glyph := btn.AnimateColor("traffic-glyph", glyphTarget, tahoe.ColorMorph())
	btn.Draw(func(painter *ui.Painter, r ui.Rect) {
		const d = float32(14)
		rad := d * 0.5
		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		circle := ui.Rect{X: cx - rad, Y: cy - rad, W: d, H: d}

		painter.Fill(circle, fill, rad)
		painter.Stroke(circle, ui.RGBA(0, 0, 0, 0.22), rad, 0.75)

		const off = float32(2.8)
		painter.StrokePolyline([][2]float32{
			{cx - off, cy - off},
			{cx + off, cy + off},
		}, 1.5, glyph)
		painter.StrokePolyline([][2]float32{
			{cx + off, cy - off},
			{cx - off, cy + off},
		}, 1.5, glyph)
	})
	return btn.Clicked()
}

func handlePanelWindowShortcuts(c *ui.Context, closeWindow func()) bool {
	if c.Shortcut(ui.Cmd, ui.KeyQ) {
		go mygo.RunOnMain(func() { mygo.App.Quit() })
		return true
	}
	return tahoe.HandleWindowShortcuts(c, func() {
		if closeWindow != nil {
			go mygo.RunOnMain(closeWindow)
		}
	})
}

func paintStudioDotBackdrop(p *ui.Painter, r ui.Rect) {
	const step = float32(16)
	dotCol := ui.RGBA(0, 0, 0, 0.095)
	if p.Theme().Dark {
		dotCol = ui.RGBA(255, 255, 255, 0.085)
	}
	for y := r.Y + 12; y < r.Y+r.H-8; y += step {
		for x := r.X + 12; x < r.X+r.W-8; x += step {
			p.Fill(ui.Rect{X: x, Y: y, W: 1.5, H: 1.5}, dotCol, 0.75)
		}
	}
}
