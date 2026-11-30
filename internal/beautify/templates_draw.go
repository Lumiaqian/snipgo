package beautify

import (
	"image"
	"image/color"
	"math"
)

func drawRoundedBox(dst *image.NRGBA, x0, y0, w, h int, rad float64, fill, stroke color.NRGBA, strokeW float64) {
	b := dst.Bounds()
	minX := max(b.Min.X, x0-2)
	maxX := min(b.Max.X, x0+w+2)
	minY := max(b.Min.Y, y0-2)
	maxY := min(b.Max.Y, y0+h+2)
	cx := float64(x0) + float64(w)*0.5
	cy := float64(y0) + float64(h)*0.5
	hx := float64(w) * 0.5
	hy := float64(h) * 0.5
	rad = min(rad, min(hx, hy))
	for y := minY; y < maxY; y++ {
		py := float64(y) + 0.5
		for x := minX; x < maxX; x++ {
			px := float64(x) + 0.5
			d := roundedRectSDF(px-cx, py-cy, hx, hy, rad)
			if d < 0.5 {
				cov := min(1, 0.5-d) * (float64(fill.A) / 255.0)
				blendPixel(dst, x, y, fill, cov)
			}
			if strokeW > 0 {
				sd := math.Abs(d+strokeW*0.5) - strokeW*0.5
				if sd < 0.5 {
					sc := min(1, 0.5-sd) * (float64(stroke.A) / 255.0)
					blendPixel(dst, x, y, stroke, sc)
				}
			}
		}
	}
}

func stampRoundedImage(dst, src *image.NRGBA, ox, oy int, rad float64, rimCol color.NRGBA, rimW float64) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	cx := float64(ox) + float64(sw)*0.5
	cy := float64(oy) + float64(sh)*0.5
	hx := float64(sw) * 0.5
	hy := float64(sh) * 0.5
	rad = min(rad, min(hx, hy))
	db := dst.Bounds()
	for y := range sh {
		dy := oy + y
		if dy < db.Min.Y || dy >= db.Max.Y {
			continue
		}
		py := float64(dy) + 0.5
		for x := range sw {
			dx := ox + x
			if dx < db.Min.X || dx >= db.Max.X {
				continue
			}
			px := float64(dx) + 0.5
			d := roundedRectSDF(px-cx, py-cy, hx, hy, rad)
			if d >= 0.5 {
				continue
			}
			cov := min(1, 0.5-d)
			c := src.NRGBAAt(sb.Min.X+x, sb.Min.Y+y)
			if c.A > 0 {
				blendPixel(dst, dx, dy, c, cov*(float64(c.A)/255.0))
			}
			if rimW > 0 {
				rd := math.Abs(d+rimW*0.5) - rimW*0.5
				if rd < 0.5 {
					blendPixel(dst, dx, dy, rimCol, min(1, 0.5-rd)*0.55)
				}
			}
		}
	}
}

func fillCircleAA(dst *image.NRGBA, cx, cy, r float64, col color.NRGBA) {
	b := dst.Bounds()
	minX := max(b.Min.X, int(math.Floor(cx-r-2)))
	maxX := min(b.Max.X, int(math.Ceil(cx+r+2)))
	minY := max(b.Min.Y, int(math.Floor(cy-r-2)))
	maxY := min(b.Max.Y, int(math.Ceil(cy+r+2)))
	for y := minY; y < maxY; y++ {
		for x := minX; x < maxX; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) - r
			if d < 0.5 {
				blendPixel(dst, x, y, col, min(1, 0.5-d)*(float64(col.A)/255.0))
			}
		}
	}
}

type meshStop struct {
	x, y float64 // normalized [0, 1]
	r    float64 // influence radius in normalized space
	col  color.NRGBA
}

// fillMeshGradient renders a silky multi-anchor radial mesh gradient with subtle deterministic grain.
func fillMeshGradient(dst *image.NRGBA, base color.NRGBA, stops []meshStop, grain float64) {
	b := dst.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	if w <= 0 || h <= 0 {
		return
	}
	br, bg, bb := float64(base.R), float64(base.G), float64(base.B)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		ny := (float64(y-b.Min.Y) + 0.5) / h
		rowOff := dst.PixOffset(b.Min.X, y)
		for x := b.Min.X; x < b.Max.X; x++ {
			nx := (float64(x-b.Min.X) + 0.5) / w
			cr, cg, cb := br, bg, bb
			for _, st := range stops {
				dx := nx - st.x
				dy := ny - st.y
				dist := math.Sqrt(dx*dx+dy*dy) / st.r
				if dist < 1.0 {
					// Smooth cosine-like falloff (C2 smoothstep)
					t := 1.0 - dist
					wgt := t * t * t * (t*(t*6-15) + 10) * (float64(st.col.A) / 255.0)
					cr = cr*(1-wgt) + float64(st.col.R)*wgt
					cg = cg*(1-wgt) + float64(st.col.G)*wgt
					cb = cb*(1-wgt) + float64(st.col.B)*wgt
				}
			}
			if grain > 0 {
				// Fast deterministic hash noise [-grain, +grain] to remove 8-bit banding
				h32 := uint32(x*374761393 + y*668265263)
				h32 = (h32 ^ (h32 >> 13)) * 1274126177
				h32 ^= h32 >> 16
				n := (float64(h32&0xFFFF)/32767.5 - 1.0) * grain
				cr += n
				cg += n
				cb += n
			}
			idx := rowOff + (x-b.Min.X)*4
			dst.Pix[idx] = clampByte(cr)
			dst.Pix[idx+1] = clampByte(cg)
			dst.Pix[idx+2] = clampByte(cb)
			dst.Pix[idx+3] = 255
		}
	}
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

// drawStudioShadow draws a realistic two-layer (ambient + contact) tinted drop shadow.
func drawStudioShadow(dst *image.NRGBA, x0, y0, w, h int, radius, s float64, tint color.NRGBA, ambientAlpha, contactAlpha float64) {
	drawTintedShadowLayer(dst, x0, y0, w, h, radius, 42*s, 18*s, tint, ambientAlpha)
	drawTintedShadowLayer(dst, x0, y0, w, h, radius, 12*s, 4*s, tint, contactAlpha)
}

func drawTintedShadowLayer(dst *image.NRGBA, x0, y0, w, h int, radius, blur, offY float64, tint color.NRGBA, strength float64) {
	b := dst.Bounds()
	ix0, iy0 := float64(x0), float64(y0)
	ix1, iy1 := float64(x0+w), float64(y0+h)
	cx, cy := (ix0+ix1)*0.5, (iy0+iy1)*0.5
	hx, hy := float64(w)*0.5, float64(h)*0.5
	box := image.Rect(
		max(b.Min.X, int(ix0-blur-3)),
		max(b.Min.Y, int(iy0+offY-blur-3)),
		min(b.Max.X, int(math.Ceil(ix1+blur+3))),
		min(b.Max.Y, int(math.Ceil(iy1+offY+blur+3))),
	)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		py := float64(y) + 0.5
		for x := box.Min.X; x < box.Max.X; x++ {
			px := float64(x) + 0.5
			d := roundedRectSDF(px-cx, py-(cy+offY), hx, hy, radius)
			if d >= blur {
				continue
			}
			// Gaussian-like smooth tail
			u := max(0, d) / blur
			t := 1.0 - u
			alpha := strength * t * t * t
			if alpha > 0.001 {
				blendPixel(dst, x, y, tint, alpha)
			}
		}
	}
}

// stampGlassFramedShot renders a concentric translucent glass bezel + rounded screenshot + specular hairline ring.
func stampGlassFramedShot(dst, src *image.NRGBA, ox, oy int, s float64, innerRad, bezel float64, bezelFill, bezelStroke, innerRim color.NRGBA, shadowTint color.NRGBA, darkBg bool) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	bz := int(math.Round(bezel))
	fx, fy := ox-bz, oy-bz
	fw, fh := sw+bz*2, sh+bz*2
	outerRad := innerRad + bezel

	amb, con := 0.24, 0.14
	if darkBg {
		amb, con = 0.42, 0.26
	}
	drawStudioShadow(dst, fx, fy, fw, fh, outerRad, s, shadowTint, amb, con)
	if bz > 0 {
		drawRoundedBox(dst, fx, fy, fw, fh, outerRad, bezelFill, bezelStroke, max(1.0, 1.0*s))
	}
	stampRoundedImage(dst, src, ox, oy, innerRad, innerRim, max(1.0, 1.0*s))
}
