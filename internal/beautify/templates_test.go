package beautify

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestRenderAllTemplatesAndThemes(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 260, 150))
	for y := range 150 {
		for x := range 260 {
			c := color.NRGBA{R: 34, G: 40, B: 52, A: 255}
			if x > 24 && x < 236 && y > 24 && y < 126 {
				c = color.NRGBA{R: 250, G: 251, B: 254, A: 255}
			}
			src.SetNRGBA(x, y, c)
		}
	}

	metas := AllTemplates()
	if len(metas) != 6 {
		t.Fatalf("expected 6 templates, got %d", len(metas))
	}

	for _, meta := range metas {
		themes := TemplateThemes(meta.Kind)
		if len(themes) != 4 {
			t.Fatalf("template %s has too few themes: %d", meta.Name, len(themes))
		}
		for themeIdx := range len(themes) {
			for _, pad := range []TemplatePadding{PadCompact, PadNormal, PadWide} {
				for _, sample := range []string{"", "SnipGo 模板验收", strings.Repeat("设计 Plan ", 12)} {
					out := RenderTemplate(src, 1.0, TemplateOptions{
						Kind:     meta.Kind,
						Theme:    themeIdx,
						Title:    sample,
						Caption:  sample,
						ShowDate: true,
						DateText: "2026.11.19",
						Padding:  pad,
					})
					if out == nil || out.Bounds().Dx() <= 260 || out.Bounds().Dy() <= 150 {
						t.Fatalf("template %s theme %d invalid output bounds: %v", meta.Name, themeIdx, out)
					}
				}
			}
		}
	}

	cOut := RenderTemplate(src, 1.0, TemplateOptions{Kind: TemplateBackdrop, Padding: PadCompact})
	nOut := RenderTemplate(src, 1.0, TemplateOptions{Kind: TemplateBackdrop, Padding: PadNormal})
	wOut := RenderTemplate(src, 1.0, TemplateOptions{Kind: TemplateBackdrop, Padding: PadWide})
	if !(cOut.Bounds().Dx() < nOut.Bounds().Dx() && nOut.Bounds().Dx() < wOut.Bounds().Dx()) {
		t.Fatalf("expected monotonic width across padding modes: compact=%d normal=%d wide=%d",
			cOut.Bounds().Dx(), nOut.Bounds().Dx(), wOut.Bounds().Dx())
	}
}

func BenchmarkStudio1080p(b *testing.B) {
	src := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i] = 255
	}
	for _, meta := range AllTemplates() {
		b.Run(TemplateKindKey(meta.Kind), func(b *testing.B) {
			opts := DefaultTemplateOptions()
			opts.Kind = meta.Kind
			opts.Title = "Studio 走查"
			opts.Caption = "Retina export"
			for b.Loop() {
				RenderTemplate(src, 2, opts)
			}
		})
	}
}
