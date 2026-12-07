package main

import (
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/config"
)

const panelCornerRadius = 26

var accentOptions = tahoe.AccentOptions()

type appThemeState struct {
	Appearance string // "system", "light", "dark"
	GlassLevel string // "clear", "regular", "frosted"
	Accent     string // "system" 或 accentOptions 中的 ID
}

var activeTheme = ui.NewSignal(appThemeState{
	Appearance: "system", GlassLevel: "regular", Accent: "system",
})

func getActiveTheme() appThemeState { return activeTheme.Peek() }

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
	activeTheme.Set(st)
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

func withAppTheme(fn func()) {
	c := ui.Current()
	c.Root().Style(s.Background(s.Transparent))
	tahoe.WithThemeFunc(func() tahoe.Config {
		return activeTheme.Get().config(c.Theme().Dark)
	}, fn)
}

func scaleText(size, scale float32) float32 {
	if scale <= 0 {
		return size
	}
	return size * scale
}

func textSize(size float32) func() float32 {
	c := ui.Current()
	return func() float32 { return textSizeFor(c, size) }
}

func textSizeFor(c *ui.Context, size float32) float32 {
	return scaleText(size, c.Preferences().TextScale)
}

func applyWindowTheme(w *mygo.Window, st appThemeState) {
	applyWindowAppearance(w, st.Appearance)
	tahoe.ApplyWindow(w, st.config(false))
}

func applyContentTheme(w *mygo.Window, st appThemeState) {
	applyWindowAppearance(w, st.Appearance)
	tahoe.ApplyContentWindow(w, st.config(false))
}

func stageBackground(dark bool) s.Color {
	c := ui.Current()
	col := s.RGBA(236, 240, 247, .62)
	if dark {
		col = s.RGBA(12, 14, 20, .48)
	}
	if c.Preferences().ReduceTransparency {
		return tahoe.ContentColor(dark).Mix(s.RGB(col.R, col.G, col.B), float32(col.A)/255)
	}
	return col
}

func accentColorFor(id string, dark bool) s.Color {
	if id == "" || id == "system" {
		return s.Color{}
	}
	for _, opt := range accentOptions {
		if opt.ID == id {
			if dark {
				return opt.Dark
			}
			return opt.Light
		}
	}
	return s.Color{}
}

func vibrancyForGlassLevel(level string) mygo.Vibrancy {
	if level == "clear" {
		return mygo.VibrancyGlassClear
	}
	return mygo.VibrancyGlass
}

func glassTintColor(level tahoe.GlassLevel, dark bool) s.Color {
	switch level {
	case "clear":
		if dark {
			return s.Color{}
		}
		return s.RGBA(248, 250, 255, 0.44)
	case "frosted":
		if dark {
			return s.RGBA(18, 20, 28, 0.48)
		}
		return s.RGBA(250, 252, 255, 0.68)
	default:
		if dark {
			return s.RGBA(18, 20, 28, 0.18)
		}
		return s.RGBA(248, 250, 255, 0.48)
	}
}

func liquidGlassCapsule(el ui.Element, radius float32, native bool) ui.Element {
	c := ui.Current()
	theme := c.Theme
	return el.Style(s.Radius(radius), s.Dynamic(func() s.Attr {
		dark := theme().Dark
		rim := s.RGBA(0, 0, 0, .14)
		shadow := s.RGBA(0, 0, 0, .14)
		if dark {
			rim, shadow = s.RGBA(255, 255, 255, .11), s.RGBA(0, 0, 0, .34)
		}
		if c.Preferences().ReduceTransparency {
			return s.Of(s.Background(tahoe.ContentColor(dark)), s.BorderWidth(1), s.BorderColor(rim))
		}
		if !native {
			return s.Of(s.BorderWidth(1), s.BorderColor(rim), s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: shadow}))
		}
		return s.Attr{}
	})).MaterialFunc(func() ui.Material {
		if c.Preferences().ReduceTransparency {
			return nil
		}
		level := tahoe.GlassLevel(activeTheme.Get().GlassLevel)
		glassStyle, clarity := glass.Regular, float32(.30)
		switch level {
		case tahoe.Clear:
			glassStyle, clarity = glass.Clear, .78
		case tahoe.Frosted:
			clarity = 0
		}
		return glass.Glass{Style: glassStyle, Clarity: clarity, Tint: glassTintColor(level, theme().Dark), Native: native}
	})
}

func handlePanelWindowShortcuts(closeWindow func()) {
	ui.Shortcut(ui.Cmd, ui.KeyQ, func() { mygo.App.Quit() })
	tahoe.HandleWindowShortcuts(closeWindow)
}

func paintStudioDotBackdrop(p *ui.Painter, r ui.Rect) {
	const step = float32(16)
	dotCol := s.RGBA(0, 0, 0, 0.095)
	if p.Theme().Dark {
		dotCol = s.RGBA(255, 255, 255, 0.085)
	}
	for y := r.Y + 12; y < r.Y+r.H-8; y += step {
		for x := r.X + 12; x < r.X+r.W-8; x += step {
			p.Fill(ui.Rect{X: x, Y: y, W: 1.5, H: 1.5}, dotCol, 0.75)
		}
	}
}
