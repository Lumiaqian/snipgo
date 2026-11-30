package beautify

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"snipgo/internal/textrender"
)

func textWidth(width []int) int {
	if len(width) > 0 {
		return max(1, width[0])
	}
	return 0
}
func height(img *image.NRGBA) int {
	if img == nil {
		return 0
	}
	return img.Bounds().Dy()
}
func width(img *image.NRGBA) int {
	if img == nil {
		return 0
	}
	return img.Bounds().Dx()
}

func renderTextBold(text string, size float64, col color.NRGBA, mono bool, width ...int) *image.NRGBA {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return textrender.Render(text, textrender.Options{
		MaxWidth:  textWidth(width),
		FontSize:  size,
		Color:     col,
		Weight:    0.35,
		Monospace: mono,
	})
}

func renderTextReg(text string, size float64, col color.NRGBA, mono bool, width ...int) *image.NRGBA {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return textrender.Render(text, textrender.Options{
		MaxWidth:  textWidth(width),
		FontSize:  size,
		Color:     col,
		Weight:    0.0,
		Monospace: mono,
	})
}

func blit(dst, src *image.NRGBA, x, y int) {
	if src == nil {
		return
	}
	draw.Draw(dst, src.Bounds().Sub(src.Bounds().Min).Add(image.Pt(x, y)), src, src.Bounds().Min, draw.Over)
}

func drawHLine(dst *image.NRGBA, x0, x1, y int, thick int, col color.NRGBA) {
	b := dst.Bounds()
	a := float64(col.A) / 255.0
	for r := y; r < y+thick && r < b.Max.Y; r++ {
		if r < b.Min.Y {
			continue
		}
		for x := max(b.Min.X, x0); x < min(b.Max.X, x1); x++ {
			blendPixel(dst, x, r, col, a)
		}
	}
}

func nonempty(values ...string) []string {
	var result []string
	for _, v := range values {
		if v != "" {
			result = append(result, v)
		}
	}
	return result
}

// tone maps a prototype color to the selected theme, retaining alpha and
// luminance detail. Shadows and the captured screenshot keep their own colors.
func themePaint(kind TemplateKind, theme int) func(color.NRGBA) color.NRGBA {
	themes := TemplateThemes(kind)
	base, target := themes[0].Preview, themes[theme].Preview
	luma := func(c color.NRGBA) float64 { return .299*float64(c.R) + .587*float64(c.G) + .114*float64(c.B) }
	reversed := (luma(base) < 128) != (luma(target) < 128)
	return func(c color.NRGBA) color.NRGBA {
		if theme == 0 {
			return c
		}
		v := luma(c)
		var offset float64
		if reversed {
			v = 255 - v
			offset = luma(target) - (255 - luma(base))
		} else {
			offset = luma(target) - luma(base)
		}
		tint := func(channel uint8) uint8 { return clampByte(v + offset*.45 + (float64(channel)-luma(target))*.9) }
		return color.NRGBA{tint(target.R), tint(target.G), tint(target.B), c.A}
	}
}

// 1. 光影画布 (Backdrop) — CleanShot X / Xnapper signature hero template
func renderBackdrop(src *image.NRGBA, s, padding float64, title, caption, date string, theme int) *image.NRGBA {
	paint := themePaint(TemplateBackdrop, theme)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	padX := int(math.Round(76 * s * padding))
	padTop := int(math.Round(68 * s * padding))
	bezel := 9.0 * s
	innerRad := 12.0 * s
	stamp := renderTextReg(date, 12.5*s, paint(color.NRGBA{226, 235, 255, 165}), true)
	note := renderTextReg(strings.Join(nonempty(title, caption), "  ·  "), 13.5*s, paint(color.NRGBA{240, 245, 255, 215}), false, sw-width(stamp)-int(10*s))
	footerH := 0
	if note != nil || stamp != nil {
		footerH = max(int(56*s), max(height(note), height(stamp))+int(36*s))
	}
	padBot := int(math.Round(68*s*padding)) + footerH
	cw, ch := sw+padX*2, sh+padTop+padBot
	dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))

	// Tahoe Aurora mesh gradient (deep indigo / cobalt / soft violet-rose glow)
	fillMeshGradient(dst, paint(color.NRGBA{R: 17, G: 24, B: 46, A: 255}), []meshStop{
		{0.14, 0.16, 0.78, paint(color.NRGBA{R: 56, G: 112, B: 230, A: 210})},
		{0.84, 0.18, 0.72, paint(color.NRGBA{R: 148, G: 84, B: 235, A: 185})},
		{0.78, 0.88, 0.75, paint(color.NRGBA{R: 236, G: 118, B: 148, A: 135})},
		{0.18, 0.85, 0.68, paint(color.NRGBA{R: 34, G: 176, B: 204, A: 145})},
	}, 2.4)

	stampGlassFramedShot(
		dst, src, padX, padTop, s, innerRad, bezel,
		paint(color.NRGBA{R: 255, G: 255, B: 255, A: 36}),
		paint(color.NRGBA{R: 255, G: 255, B: 255, A: 96}),
		paint(color.NRGBA{R: 255, G: 255, B: 255, A: 48}),
		paint(color.NRGBA{R: 6, G: 10, B: 24, A: 255}),
		true,
	)

	fy := padTop + sh + int(math.Round(bezel+34*s))
	blit(dst, note, padX-int(math.Round(bezel)), fy)
	blit(dst, stamp, cw-padX+int(math.Round(bezel))-width(stamp), fy+int(s))
	return dst
}

// 1b. 光影画布 (晨曦暖杏亮色版，验证浅色质感)
func renderBackdropWarm(src *image.NRGBA, s, padding float64, title, caption, date string, theme int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	padX := int(math.Round(76 * s * padding))
	padTop := int(math.Round(68 * s * padding))
	bezel := 9.0 * s
	innerRad := 12.0 * s
	stamp := renderTextReg(date, 12.5*s, color.NRGBA{92, 74, 70, 175}, true)
	note := renderTextReg(strings.Join(nonempty(title, caption), "  ·  "), 13.5*s, color.NRGBA{58, 44, 42, 215}, false, sw-width(stamp)-int(10*s))
	footerH := 0
	if note != nil || stamp != nil {
		footerH = max(int(54*s), max(height(note), height(stamp))+int(36*s))
	}
	padBot := int(math.Round(64*s*padding)) + footerH
	cw, ch := sw+padX*2, sh+padTop+padBot
	dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))

	fillMeshGradient(dst, color.NRGBA{R: 246, G: 234, B: 224, A: 255}, []meshStop{
		{0.15, 0.15, 0.80, color.NRGBA{R: 253, G: 204, B: 168, A: 210}},
		{0.85, 0.22, 0.78, color.NRGBA{R: 245, G: 174, B: 186, A: 185}},
		{0.75, 0.88, 0.78, color.NRGBA{R: 204, G: 196, B: 242, A: 160}},
		{0.20, 0.85, 0.70, color.NRGBA{R: 255, G: 236, B: 214, A: 185}},
	}, 2.0)

	stampGlassFramedShot(
		dst, src, padX, padTop, s, innerRad, bezel,
		color.NRGBA{R: 255, G: 255, B: 255, A: 115},
		color.NRGBA{R: 255, G: 255, B: 255, A: 205},
		color.NRGBA{R: 0, G: 0, B: 0, A: 36},
		color.NRGBA{R: 54, G: 36, B: 30, A: 255},
		false,
	)

	fy := padTop + sh + int(math.Round(bezel+34*s))
	blit(dst, note, padX-int(math.Round(bezel)), fy)
	blit(dst, stamp, cw-padX+int(math.Round(bezel))-width(stamp), fy+int(s))
	return dst
}

// 2. 原生窗口 (Window) — replaces messy dot-grid Browser
func renderWindow(src *image.NRGBA, s, padding float64, title, caption, date string, theme int) *image.NRGBA {
	paint := themePaint(TemplateWindow, theme)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	padX := int(math.Round(72 * s * padding))
	padTop := int(math.Round(64 * s * padding))
	tImg := renderTextReg(title, 13.0*s, paint(color.NRGBA{R: 60, G: 66, B: 78, A: 235}), false, sw-int(140*s))
	foot := strings.Join(nonempty(caption, date), "   ·   ")
	fImg := renderTextReg(foot, 12.5*s, paint(color.NRGBA{R: 78, G: 88, B: 108, A: 215}), false, sw)
	barH := max(int(38*s), height(tImg)+int(10*s))
	footerH := 0
	if caption != "" || date != "" {
		footerH = max(int(48*s), height(fImg)+int(30*s))
	}
	padBot := int(math.Round(66*s*padding)) + footerH
	winW := sw
	winH := barH + sh
	cw, ch := winW+padX*2, winH+padTop+padBot
	dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))

	// Soft luminous studio mist gradient (clean, zero busy dots)
	fillMeshGradient(dst, paint(color.NRGBA{R: 230, G: 236, B: 245, A: 255}), []meshStop{
		{0.16, 0.14, 0.85, paint(color.NRGBA{R: 214, G: 229, B: 252, A: 210})},
		{0.86, 0.22, 0.78, paint(color.NRGBA{R: 234, G: 222, B: 248, A: 180})},
		{0.52, 0.92, 0.75, paint(color.NRGBA{R: 242, G: 245, B: 250, A: 200})},
	}, 1.8)

	rad := 14.0 * s
	drawStudioShadow(dst, padX, padTop, winW, winH, rad, s, color.NRGBA{R: 18, G: 28, B: 52, A: 255}, 0.24, 0.13)

	// Compose window into a clean rounded canvas so top bar + image share crisp outer radius
	winCanvas := image.NewNRGBA(image.Rect(0, 0, winW, winH))
	// Crisp frosted white title bar
	for y := 0; y < barH; y++ {
		t := float64(y) / float64(max(1, barH-1))
		v := uint8(math.Round(251 - 6*t))
		headerColor := paint(color.NRGBA{R: v, G: v, B: v + 1, A: 255})
		for x := 0; x < winW; x++ {
			winCanvas.SetNRGBA(x, y, headerColor)
		}
	}
	// Copy screenshot right underneath title bar
	draw.Draw(winCanvas, image.Rect(0, barH, winW, winH), src, src.Bounds().Min, draw.Src)
	// Subtle 1px hairline separator
	drawHLine(winCanvas, 0, winW, barH-1, max(1, int(math.Round(s))), paint(color.NRGBA{R: 0, G: 0, B: 0, A: 22}))

	// macOS traffic lights
	dotY := float64(barH) * 0.5
	dotR := 5.8 * s
	lights := []color.NRGBA{
		{R: 255, G: 95, B: 87, A: 255},
		{R: 254, G: 188, B: 46, A: 255},
		{R: 40, G: 200, B: 64, A: 255},
	}
	for i, c := range lights {
		cx := float64(18+i*20) * s
		fillCircleAA(winCanvas, cx, dotY, dotR, c)
	}
	// Centered clean title (no clunky white pill box!)
	if tImg != nil {
		tx := (winW - tImg.Bounds().Dx()) / 2
		ty := (barH - tImg.Bounds().Dy()) / 2
		blit(winCanvas, tImg, tx, ty)
	}

	stampRoundedImage(dst, winCanvas, padX, padTop, rad, paint(color.NRGBA{R: 255, G: 255, B: 255, A: 170}), max(1.0, 1.0*s))
	// Crisp outer 1px subtle dark hairline for light-on-light definition
	drawRoundedBox(dst, padX, padTop, winW, winH, rad, color.NRGBA{}, paint(color.NRGBA{R: 15, G: 23, B: 42, A: 28}), max(1.0, 1.0*s))

	if footerH > 0 {
		// Well below the shadow!
		fy := padTop + winH + int(math.Round(42*s))
		if fImg != nil {
			blit(dst, fImg, (cw-fImg.Bounds().Dx())/2, fy)
		}
	}
	return dst
}

// 3. 终端展台 (Terminal) — Ray.so inspired dark studio showcase
func renderTerminal(src *image.NRGBA, s, padding float64, title, caption, date string, theme int) *image.NRGBA {
	paint := themePaint(TemplateTerminal, theme)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	padX := int(math.Round(72 * s * padding))
	padY := int(math.Round(66 * s * padding))
	tImg := renderTextReg(title, 12.5*s, paint(color.NRGBA{R: 196, G: 204, B: 222, A: 230}), true, sw-int(120*s))
	dImg := renderTextReg(date, 11.5*s, paint(color.NRGBA{R: 132, G: 142, B: 166, A: 200}), true)
	cImg := renderTextReg(caption, 11.5*s, paint(color.NRGBA{R: 158, G: 168, B: 190, A: 225}), true, sw-width(dImg)-int(42*s))
	barH := max(int(38*s), height(tImg)+int(10*s))
	innerPad := int(math.Round(12 * s))
	statusH := max(int(32*s), height(cImg)+int(10*s))
	winW := sw + innerPad*2
	winH := barH + sh + innerPad + statusH
	cw, ch := winW+padX*2, winH+padY*2
	dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))

	// Rich Ray.so deep violet-indigo glow backdrop
	fillMeshGradient(dst, paint(color.NRGBA{R: 19, G: 17, B: 34, A: 255}), []meshStop{
		{0.18, 0.16, 0.78, paint(color.NRGBA{R: 92, G: 66, B: 210, A: 190})},
		{0.85, 0.82, 0.78, paint(color.NRGBA{R: 48, G: 132, B: 206, A: 155})},
		{0.80, 0.18, 0.60, paint(color.NRGBA{R: 162, G: 76, B: 178, A: 115})},
	}, 2.4)

	rad := 14.0 * s
	drawStudioShadow(dst, padX, padY, winW, winH, rad, s, color.NRGBA{R: 4, G: 4, B: 14, A: 255}, 0.52, 0.30)

	term := image.NewNRGBA(image.Rect(0, 0, winW, winH))
	fillSolid(term, paint(color.NRGBA{R: 22, G: 25, B: 34, A: 255}))
	headerColor := paint(color.NRGBA{R: 30, G: 34, B: 46, A: 255})
	for y := 0; y < barH; y++ {
		for x := 0; x < winW; x++ {
			term.SetNRGBA(x, y, headerColor)
		}
	}
	drawHLine(term, 0, winW, barH-1, max(1, int(math.Round(s))), paint(color.NRGBA{R: 255, G: 255, B: 255, A: 18}))

	dotY := float64(barH) * 0.5
	dotR := 5.6 * s
	lights := []color.NRGBA{
		{R: 255, G: 95, B: 87, A: 255},
		{R: 254, G: 188, B: 46, A: 255},
		{R: 40, G: 200, B: 64, A: 255},
	}
	for i, c := range lights {
		fillCircleAA(term, float64(18+i*20)*s, dotY, dotR, c)
	}
	if tImg != nil {
		blit(term, tImg, (winW-tImg.Bounds().Dx())/2, (barH-tImg.Bounds().Dy())/2)
	}

	stampRoundedImage(term, src, innerPad, barH+innerPad/2, 8.0*s, paint(color.NRGBA{R: 255, G: 255, B: 255, A: 26}), max(1.0, 0.8*s))

	// Subtle bottom status bar
	sy := winH - statusH
	drawHLine(term, 0, winW, sy, max(1, int(math.Round(s))), paint(color.NRGBA{R: 255, G: 255, B: 255, A: 16}))
	fillCircleAA(term, 18*s, float64(sy+statusH/2), 3.6*s, paint(color.NRGBA{R: 96, G: 196, B: 255, A: 235}))
	if cImg != nil {
		blit(term, cImg, int(math.Round(30*s)), sy+(statusH-cImg.Bounds().Dy())/2)
	}
	if dImg != nil {
		blit(term, dImg, winW-int(math.Round(18*s))-dImg.Bounds().Dx(), sy+(statusH-dImg.Bounds().Dy())/2)
	}

	stampRoundedImage(dst, term, padX, padY, rad, paint(color.NRGBA{R: 255, G: 255, B: 255, A: 68}), max(1.0, 1.0*s))
	return dst
}

// 4. 刊物卡片 (Editorial) — Swiss / Kinfolk minimalist card (replaces sticky_note & old editorial)
func renderEditorial(src *image.NRGBA, s, padding float64, title, caption, date string, theme int) *image.NRGBA {
	paint := themePaint(TemplateEditorial, theme)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	outerX := int(math.Round(60 * s * padding))
	outerY := int(math.Round(56 * s * padding))
	cardPadX := int(math.Round(40 * s))
	cardPadTop := int(math.Round(38 * s))
	cardPadBot := int(math.Round(36 * s))

	dImg := renderTextReg(date, 12.5*s, paint(color.NRGBA{R: 130, G: 126, B: 120, A: 220}), true)
	tImg := renderTextBold(title, 26.0*s, paint(color.NRGBA{R: 24, G: 26, B: 30, A: 255}), false, sw-width(dImg)-int(12*s))
	cImg := renderTextReg(caption, 14.5*s, paint(color.NRGBA{R: 86, G: 84, B: 80, A: 235}), false, sw-int(12*s))
	headH := 0
	if tImg != nil || dImg != nil {
		headH = max(height(tImg), height(dImg)) + int(math.Round(24*s))
	}
	footH := 0
	if cImg != nil {
		footH = cImg.Bounds().Dy() + int(math.Round(26*s))
	}

	cardW := sw + cardPadX*2
	cardH := cardPadTop + headH + sh + footH + cardPadBot
	cw, ch := cardW+outerX*2, cardH+outerY*2
	dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))

	// Warm stone gallery surface
	fillMeshGradient(dst, paint(color.NRGBA{R: 233, G: 229, B: 222, A: 255}), []meshStop{
		{0.2, 0.15, 0.9, paint(color.NRGBA{R: 244, G: 240, B: 234, A: 195})},
		{0.85, 0.85, 0.9, paint(color.NRGBA{R: 220, G: 215, B: 206, A: 185})},
	}, 2.2)

	cardRad := 18.0 * s
	drawStudioShadow(dst, outerX, outerY, cardW, cardH, cardRad, s, color.NRGBA{R: 38, G: 32, B: 24, A: 255}, 0.18, 0.10)
	drawRoundedBox(dst, outerX, outerY, cardW, cardH, cardRad, paint(color.NRGBA{R: 252, G: 251, B: 248, A: 255}), paint(color.NRGBA{R: 0, G: 0, B: 0, A: 18}), max(1.0, 1.0*s))

	curY := outerY + cardPadTop
	if tImg != nil || dImg != nil {
		blit(dst, tImg, outerX+cardPadX, curY)
		if dImg != nil {
			blit(dst, dImg, outerX+cardW-cardPadX-dImg.Bounds().Dx(), curY+(max(height(tImg), height(dImg))-dImg.Bounds().Dy())/2)
		}
		curY += max(height(tImg), height(dImg)) + int(math.Round(12*s))
		drawHLine(dst, outerX+cardPadX, outerX+cardW-cardPadX, curY, max(1, int(math.Round(s))), paint(color.NRGBA{R: 28, G: 26, B: 24, A: 22}))
		curY += int(math.Round(12 * s))
	}

	// Inner shot with gentle lift and concentric corners
	drawTintedShadowLayer(dst, outerX+cardPadX, curY, sw, sh, 10.0*s, 18*s, 6*s, color.NRGBA{R: 20, G: 20, B: 24, A: 255}, 0.15)
	stampRoundedImage(dst, src, outerX+cardPadX, curY, 10.0*s, paint(color.NRGBA{R: 0, G: 0, B: 0, A: 28}), max(1.0, 1.0*s))
	curY += sh

	if cImg != nil {
		curY += int(math.Round(24 * s))
		// Refined thin editorial accent bar
		barW := max(2, int(math.Round(2.5*s)))
		drawRoundedBox(dst, outerX+cardPadX, curY+int(math.Round(2*s)), barW, cImg.Bounds().Dy()-int(math.Round(4*s)), float64(barW)*0.5, paint(color.NRGBA{R: 196, G: 98, B: 68, A: 220}), color.NRGBA{}, 0)
		blit(dst, cImg, outerX+cardPadX+int(math.Round(12*s)), curY)
	}
	return dst
}

// 5. 发布分栏 (Spotlight) — Apple / Linear Keynote launch card (replaces old Slide)
func renderSpotlight(src *image.NRGBA, s, padding float64, title, caption, date string, theme int) *image.NRGBA {
	paint := themePaint(TemplateSpotlight, theme)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	// Balanced 16:9-ish widescreen composition with generous left typography column
	leftW := int(math.Round(float64(sw) * 0.44))
	padL := int(math.Round(64 * s * padding))
	padR := int(math.Round(56 * s * padding))
	padY := int(math.Round(60 * s * padding))
	gap := int(math.Round(44 * s))
	bezel := 8.0 * s

	tImg := textrender.Render(title, textrender.Options{
		FontSize: 32.0 * s,
		Color:    paint(color.NRGBA{R: 248, G: 250, B: 255, A: 255}),
		Weight:   0.4,
		MaxWidth: leftW,
	})
	cImg := textrender.Render(caption, textrender.Options{
		FontSize: 16.0 * s,
		Color:    paint(color.NRGBA{R: 196, G: 208, B: 232, A: 225}),
		MaxWidth: leftW,
	})

	blockH := 0
	if tImg != nil {
		blockH += tImg.Bounds().Dy()
	}
	if cImg != nil {
		if blockH > 0 {
			blockH += int(math.Round(18 * s))
		}
		blockH += cImg.Bounds().Dy()
	}
	cw := padL + leftW + gap + sw + padR
	ch := max(sh, blockH+int(48*s)) + padY*2
	dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))

	// Linear / Apple keynote dark radial glow
	fillMeshGradient(dst, paint(color.NRGBA{R: 13, G: 16, B: 28, A: 255}), []meshStop{
		{0.18, 0.25, 0.72, paint(color.NRGBA{R: 48, G: 96, B: 224, A: 175})},
		{0.78, 0.20, 0.78, paint(color.NRGBA{R: 122, G: 74, B: 228, A: 165})},
		{0.68, 0.88, 0.72, paint(color.NRGBA{R: 28, G: 148, B: 210, A: 135})},
	}, 2.4)

	// Right hero glass-framed screenshot
	shotX := padL + leftW + gap
	shotY := (ch - sh) / 2
	stampGlassFramedShot(
		dst, src, shotX, shotY, s, 12.0*s, bezel,
		paint(color.NRGBA{R: 255, G: 255, B: 255, A: 30}),
		paint(color.NRGBA{R: 255, G: 255, B: 255, A: 86}),
		paint(color.NRGBA{R: 255, G: 255, B: 255, A: 44}),
		paint(color.NRGBA{R: 4, G: 6, B: 18, A: 255}),
		true,
	)

	// Left typography block (clean, zero PPT pill badge!)
	curY := (ch - blockH) / 2
	if tImg != nil {
		blit(dst, tImg, padL, curY)
		curY += tImg.Bounds().Dy() + int(math.Round(18*s))
	}
	if cImg != nil {
		blit(dst, cImg, padL, curY)
	}

	// Restrained bottom-left metadata
	meta := date
	if meta != "" {
		meta += "  ·  SnipGo"
	} else {
		meta = "SnipGo"
	}
	if mImg := renderTextReg(meta, 12.0*s, paint(color.NRGBA{R: 168, G: 182, B: 212, A: 165}), true); mImg != nil {
		blit(dst, mImg, padL, ch-padY-mImg.Bounds().Dy()+int(math.Round(8*s)))
	}
	return dst
}

// 6. 评审工单 (Review) — Linear / GitHub clean engineering card
func renderReview(src *image.NRGBA, s, padding float64, title, caption, date string, theme int) *image.NRGBA {
	paint := themePaint(TemplateReview, theme)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	outerX := int(math.Round(56 * s * padding))
	outerY := int(math.Round(52 * s * padding))
	inPad := int(math.Round(24 * s))
	badgeText := [...]string{"REVIEW", "ISSUE", "FIXED", "NOTE"}[theme]
	bTxt := renderTextBold(badgeText, 11.5*s, paint(color.NRGBA{R: 180, G: 83, B: 9, A: 255}), true)
	pillH := int(math.Round(24 * s))
	pillW := bTxt.Bounds().Dx() + int(math.Round(28*s))
	dImg := renderTextReg(date, 12.0*s, paint(color.NRGBA{R: 120, G: 130, B: 148, A: 220}), true)
	tImg := renderTextBold(title, 16.5*s, paint(color.NRGBA{R: 24, G: 30, B: 42, A: 255}), false, sw-pillW-width(dImg)-int(24*s))
	dimStr := fmt.Sprintf("%d × %d px", sw, sh)
	mImg := renderTextReg(dimStr, 11.5*s, paint(color.NRGBA{R: 128, G: 138, B: 156, A: 220}), true)
	cImg := renderTextReg(caption, 13.0*s, paint(color.NRGBA{R: 72, G: 82, B: 100, A: 240}), false, sw-width(mImg)-int(14*s))
	headH := max(int(56*s), height(tImg)+int(16*s))
	footH := max(int(46*s), height(cImg)+int(16*s))

	cardW := sw + inPad*2
	cardH := headH + inPad + sh + inPad + footH
	cw, ch := cardW+outerX*2, cardH+outerY*2
	dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))

	// Cool neutral engineering backdrop
	fillMeshGradient(dst, paint(color.NRGBA{R: 236, G: 240, B: 246, A: 255}), []meshStop{
		{0.18, 0.15, 0.85, paint(color.NRGBA{R: 246, G: 248, B: 252, A: 205})},
		{0.85, 0.88, 0.85, paint(color.NRGBA{R: 222, G: 228, B: 238, A: 190})},
	}, 1.6)

	rad := 14.0 * s
	drawStudioShadow(dst, outerX, outerY, cardW, cardH, rad, s, color.NRGBA{R: 15, G: 23, B: 42, A: 255}, 0.16, 0.09)
	drawRoundedBox(dst, outerX, outerY, cardW, cardH, rad, paint(color.NRGBA{R: 255, G: 255, B: 255, A: 255}), paint(color.NRGBA{R: 15, G: 23, B: 42, A: 28}), max(1.0, 1.0*s))

	// Clean header separator & footer tint
	drawHLine(dst, outerX+1, outerX+cardW-1, outerY+headH, max(1, int(math.Round(s))), paint(color.NRGBA{R: 15, G: 23, B: 42, A: 18}))
	drawHLine(dst, outerX+1, outerX+cardW-1, outerY+cardH-footH, max(1, int(math.Round(s))), paint(color.NRGBA{R: 15, G: 23, B: 42, A: 18}))

	// Left title
	if tImg != nil {
		blit(dst, tImg, outerX+inPad, outerY+(headH-tImg.Bounds().Dy())/2)
	}

	// Restrained Linear-style status pill (soft tint bg + crisp status dot + dark crimson text)
	pillX := outerX + cardW - inPad - pillW
	pillY := outerY + (headH-pillH)/2
	drawRoundedBox(dst, pillX, pillY, pillW, pillH, float64(pillH)*0.5, paint(color.NRGBA{R: 254, G: 243, B: 199, A: 255}), paint(color.NRGBA{R: 245, G: 158, B: 11, A: 95}), max(1.0, 0.9*s))
	fillCircleAA(dst, float64(pillX)+11*s, float64(pillY)+float64(pillH)*0.5, 3.2*s, paint(color.NRGBA{R: 217, G: 119, B: 6, A: 255}))
	blit(dst, bTxt, pillX+int(math.Round(19*s)), pillY+(pillH-bTxt.Bounds().Dy())/2)

	// Date subtly left of pill
	if dImg != nil {
		blit(dst, dImg, pillX-int(math.Round(14*s))-dImg.Bounds().Dx(), outerY+(headH-dImg.Bounds().Dy())/2)
	}

	// Screenshot with clean 1px border & gentle depth (no cheesy corner red brackets!)
	shotX, shotY := outerX+inPad, outerY+headH+inPad
	drawTintedShadowLayer(dst, shotX, shotY, sw, sh, 8.0*s, 14*s, 4*s, color.NRGBA{R: 15, G: 23, B: 42, A: 255}, 0.12)
	stampRoundedImage(dst, src, shotX, shotY, 8.0*s, paint(color.NRGBA{R: 15, G: 23, B: 42, A: 32}), max(1.0, 1.0*s))

	// Footer: caption left, crisp mono pixel dims right
	fy := outerY + cardH - footH
	if cImg != nil {
		blit(dst, cImg, outerX+inPad, fy+(footH-cImg.Bounds().Dy())/2)
	}
	if mImg != nil {
		blit(dst, mImg, outerX+cardW-inPad-mImg.Bounds().Dx(), fy+(footH-mImg.Bounds().Dy())/2)
	}
	return dst
}
