package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/uitest"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"snipgo/internal/annotate"
	"snipgo/internal/beautify"
	"snipgo/internal/cliplog"
	"snipgo/internal/config"
	"snipgo/internal/crop"
	"snipgo/internal/session"
	"snipgo/internal/store"
	"snipgo/internal/vision"
	"snipgo/locales"
)

func matrixWindow(name string, w, h int) uitest.MatrixSize {
	return uitest.MatrixSize{Name: name, Width: float32(w), Height: float32(h)}
}

type responsiveView struct {
	class, name         string
	contentPanel, hover bool
	sizes               func(float32) []uitest.MatrixSize
	view                func(uitest.MatrixCase) func()
	required            func(uitest.MatrixCase) []string
	omitAtMin           func() []string
}

func fixedResponsiveSizes(w, h, minW, minH int) func(float32) []uitest.MatrixSize {
	return func(float32) []uitest.MatrixSize {
		return []uitest.MatrixSize{matrixWindow("default", w, h), matrixWindow("minimum", minW, minH)}
	}
}

func TestSnipGoResponsiveMatrix(t *testing.T) {
	root := os.Getenv("SNIPGO_MATRIX_DIR")
	previous := getActiveTheme()
	setActiveTheme(appThemeState{})
	t.Cleanup(func() { setActiveTheme(previous) })
	setLocale := useTestLocale(t, "en")
	dir := t.TempDir()
	sample := makeTestSampleImage(360, 210)
	a := &app{cfg: config.Default(dir), picturesDir: dir}
	newPin := func(c uitest.MatrixCase) *pinWin {
		w, h := int(c.Size.Width), int(c.Size.Height)
		bmp := ui.NewBitmap(sample)
		return &pinWin{origW: w, origH: h, curW: w, curH: h, zoom: 1, opacity: 100, annot: annotate.NewCanvas(),
			img: sample, baseImg: sample, bmp: bmp, baseBmp: bmp, png: []byte{1}}
	}
	readyTemplate := func() *templateWindow {
		tw := &templateWindow{srcImg: sample, srcScale: 2, previewSrc: sample, previewScale: 2, opts: beautify.DefaultTemplateOptions()}
		tw.refreshPreview()
		return tw
	}
	clips := newClipApp(t, cliplog.Sample{Text: "Release notes", App: "Notes"})
	windows := []responsiveView{
		{class: "capture", name: "selection", sizes: fixedResponsiveSizes(1160, 680, 800, 520),
			view: func(c uitest.MatrixCase) func() { return matrixSelection(c, sample, image.Rect(90, 94, 420, 280)) },
			required: func(c uitest.MatrixCase) []string {
				labels := []string{locales.Copy(), locales.Cancel(), locales.Magnify()}
				if c.Size.Name == "default" {
					return append(labels, locales.Record())
				}
				return labels
			}},
		{class: "capture", name: "edge-selection", sizes: fixedResponsiveSizes(1000, 620, 760, 480),
			view: func(c uitest.MatrixCase) func() {
				w, h := int(c.Size.Width), int(c.Size.Height)
				return matrixSelection(c, sample, image.Rect(w-112, h-96, w-12, h-14))
			}, required: func(uitest.MatrixCase) []string { return []string{locales.Ocr(), locales.Copy(), locales.Cancel()} }},
		{class: "capture", name: "color-loupe", sizes: fixedResponsiveSizes(1000, 620, 700, 490),
			view: func(c uitest.MatrixCase) func() { return matrixSelection(c, sample, image.Rectangle{}) }},
		{class: "capture", name: "delay", sizes: func(scale float32) []uitest.MatrixSize {
			return []uitest.MatrixSize{matrixWindow("fixed", int(countdownWinW*scale), int(countdownWinH*scale))}
		}, view: func(uitest.MatrixCase) func() {
			return func() { a.paintCountdownView(&countdownSession{remaining: 3}) }
		},
			required: func(uitest.MatrixCase) []string { return []string{locales.CaptureImmediately(), locales.Cancel()} }},
		{class: "recording", name: "frozen-countdown", sizes: func(scale float32) []uitest.MatrixSize {
			w, h := recordingCountdownSize(true, scale)
			return []uitest.MatrixSize{matrixWindow("fixed", w, h)}
		}, view: func(uitest.MatrixCase) func() {
			cd := &recordCountdown{deadline: time.Now().Add(3 * time.Second), fromFrozen: true}
			return func() { paintRecordCountdown(cd) }
		}, required: func(uitest.MatrixCase) []string { return []string{locales.StartNow(), locales.Cancel()} }},
		{class: "recording", name: "paused-controls", sizes: func(scale float32) []uitest.MatrixSize {
			return []uitest.MatrixSize{matrixWindow("fixed", int(360*scale), int(44*scale))}
		}, view: func(uitest.MatrixCase) func() {
			r := &regionRecording{started: time.Now().Add(-8 * time.Second), pausedAt: time.Now(), micDenied: true, system: true}
			return func() { a.paintRecording(r) }
		}, required: func(uitest.MatrixCase) []string {
			return []string{locales.Resume(), locales.SystemAudio(), locales.Microphone(), locales.Stop()}
		}},
		{class: "record-studio", name: "gif", contentPanel: true, sizes: fixedResponsiveSizes(780, 580, 700, 520),
			view: func(uitest.MatrixCase) func() {
				r := &recordStudio{source: "fixture.mp4", format: 1, duration: 8, end: 8, width: 1, rate: 1}
				return func() { a.paintRecordStudio(r) }
			}, required: func(uitest.MatrixCase) []string { return []string{"GIF", "1280", "30", locales.GenerateGIF()} }},
		{class: "record-studio", name: "mp4", contentPanel: true, sizes: fixedResponsiveSizes(780, 580, 700, 520),
			view: func(uitest.MatrixCase) func() {
				r := &recordStudio{source: "fixture.mp4", output: "fixture.mp4", duration: 8, end: 8, hadAudio: true}
				return func() { a.paintRecordStudio(r) }
			}, required: func(uitest.MatrixCase) []string {
				return []string{"MP4", locales.MuteExport(), locales.Save(), locales.CopyFile()}
			}},
		{class: "template", name: "studio", contentPanel: true, sizes: fixedResponsiveSizes(templateWinW, templateWinH, templateMinW, templateMinH),
			view: func(uitest.MatrixCase) func() { tw := readyTemplate(); return func() { a.paintTemplateView(tw) } },
			required: func(uitest.MatrixCase) []string {
				return []string{locales.DragPNG(), locales.SavePNG(), locales.Pin(), locales.CopyRenderedImage()}
			}},
		{class: "history", name: "clipboard", contentPanel: true, sizes: fixedResponsiveSizes(browserWinW, browserWinH, 540, 320),
			view: func(uitest.MatrixCase) func() {
				hw := &historyWindow{}
				hw.page.Set(historyClipboard)
				return func() { clips.paintHistoryView(hw) }
			},
			required: func(uitest.MatrixCase) []string {
				return []string{locales.ClipScreens(), locales.ClipTitle(), locales.ClipTimeline(), locales.ClipSearch(), locales.ClipSource(), locales.ClipAll(), locales.ClipAllDates(), locales.Copy(), locales.ClipPaste(), locales.ClipStar(), locales.ClipDelete(), locales.ClipClear(), locales.ClipResume()}
			}},
		{class: "history", name: "two-cards", contentPanel: true, sizes: fixedResponsiveSizes(historyWinW, historyWinH, 540, 320),
			view: func(uitest.MatrixCase) func() {
				now := time.Date(2026, 1, 2, 12, 30, 0, 0, time.UTC)
				hw := &historyWindow{entries: []store.Entry{
					{ID: "a", Width: 2560, Height: 1440, CreatedAt: now},
					{ID: "b", Width: 1536, Height: 864, CreatedAt: now.Add(-time.Minute)},
				}, thumbs: map[string]*ui.Bitmap{"a": ui.NewBitmap(sample), "b": ui.NewBitmap(sample)}}
				return func() { a.paintHistoryView(hw) }
			}, required: func(uitest.MatrixCase) []string {
				return []string{locales.ClearAll(), locales.HistoryEntry(1), locales.HistoryEntry(2)}
			}},
		{class: "ocr", name: "table-links", contentPanel: true, sizes: fixedResponsiveSizes(ocrWinW, ocrWinH, ocrMinW, ocrMinH),
			view: func(uitest.MatrixCase) func() {
				tbl := vision.Table{Rows: [][]string{{"Column", "Value"}, {"Screenshot", "First row"}, {"OCR", "Second row"}}, Cols: 2}
				ow := &ocrWindow{text: tbl.Markdown(), plainText: "Fixture OCR", hasTable: true, table: tbl, mode: ocrModeMarkdown,
					links: []string{"https://example.org/synthetic", "https://example.org/table", "https://example.org/end"}}
				return func() { a.paintOCRView(ow) }
			}, required: func(uitest.MatrixCase) []string {
				return []string{locales.CopyMarkdown(), locales.OcrRetry(), locales.PinNote()}
			}},
		{class: "ocr", name: "editable-text", contentPanel: true, sizes: fixedResponsiveSizes(ocrWinW, ocrWinH, ocrMinW, ocrMinH),
			view: func(uitest.MatrixCase) func() {
				ow := &ocrWindow{text: "Synthetic OCR result\nThe captured content has two lines."}
				return func() { a.paintOCRView(ow) }
			}, required: func(uitest.MatrixCase) []string {
				return []string{locales.OcrText(), locales.CopyAllText(), locales.OcrRetry()}
			}},
		{class: "update", name: "available", contentPanel: true, sizes: fixedResponsiveSizes(updateWinW, updateWinH, 440, 360),
			view: func(uitest.MatrixCase) func() {
				u := &updateManager{state: updAvailable, canSelfUpdate: true, release: &updateCandidate{
					Version: "0.2.0", Notes: "## Synthetic release notes\n- Content for layout verification\n- Long details continue on scroll.", Size: 24 << 20}}
				return func() { a.paintUpdateView(u) }
			}, required: func(uitest.MatrixCase) []string {
				return []string{locales.Skip(), locales.Later(), locales.UpdateNow()}
			}},
		{class: "update", name: "downloading", contentPanel: true, sizes: fixedResponsiveSizes(updateWinW, updateWinH, 440, 360),
			view: func(uitest.MatrixCase) func() {
				u := &updateManager{state: updDownloading, downloaded: 12 << 20, total: 24 << 20}
				return func() { a.paintUpdateView(u) }
			}, required: func(uitest.MatrixCase) []string { return []string{locales.CancelDownload()} }},
		{class: "long-capture", name: "stitching", sizes: func(scale float32) []uitest.MatrixSize {
			return []uitest.MatrixSize{matrixWindow("fixed", int(scrollCtrlW*scale), int(float32(scrollCtrlH)*min(1.3, scale)))}
		}, view: func(uitest.MatrixCase) func() {
			sc := &scrollCaptureSession{preview: ui.NewBitmap(sample), pxW: 1024, pxH: 2400, frames: 7}
			return func() { a.paintScrollCtrlView(sc) }
		}, required: func(uitest.MatrixCase) []string {
			return []string{locales.CancelScrollCapture(), locales.SaveScrollCapture(), locales.FinishCopy()}
		}},
		{class: "pin", name: "hover-tools", hover: true, sizes: fixedResponsiveSizes(430, 250, 240, 120),
			view: func(c uitest.MatrixCase) func() { p := newPin(c); return func() { a.pinView(p) } },
			required: func(c uitest.MatrixCase) []string {
				labels := []string{locales.DragFile(), locales.EditAnnotations(), locales.CopyPin(), locales.ClosePin()}
				if c.Size.Name == "minimum" {
					labels = append(labels, locales.MorePinActions())
				}
				return labels
			},
			omitAtMin: func() []string {
				return []string{locales.SubjectCutout(), locales.Ocr(), locales.ClickThrough(), locales.CollapsePin()}
			}},
		{class: "pin", name: "annotation-tools", hover: true, sizes: fixedResponsiveSizes(490, 300, 240, 120),
			view: func(c uitest.MatrixCase) func() {
				p := newPin(c)
				p.editMode = true
				p.annot.Tool = annotate.ToolArrow
				return func() { a.pinView(p) }
			},
			required: func(c uitest.MatrixCase) []string {
				if c.Size.Name == "minimum" {
					return []string{locales.Done(), locales.EditAnnotations()}
				}
				return []string{locales.Done()}
			},
			omitAtMin: func() []string {
				labels := append(pinAnnotationMenuLabels(), locales.StrokeFine(), locales.StrokeMedium(), locales.StrokeThick())
				for i := range annotate.Palette {
					labels = append(labels, locales.ColorNumber(i+1))
				}
				return labels
			}},
		{class: "pin", name: "collapsed", sizes: func(scale float32) []uitest.MatrixSize {
			return []uitest.MatrixSize{matrixWindow("fixed", int(collapsedPillW*scale), int(collapsedPillH*scale))}
		}, view: func(c uitest.MatrixCase) func() { p := newPin(c); p.collapsed = true; return func() { a.pinView(p) } },
			required: func(uitest.MatrixCase) []string { return []string{locales.Expand()} }},
	}
	for _, variant := range []struct {
		name, label string
		text        func() string
		action      func()
		color       bool
	}{
		{name: "color", label: "#3B82F6", color: true},
		{name: "action", text: locales.SettingsSaved},
		{name: "microphone", text: locales.MicUnavailable, action: func() {}},
	} {
		windows = append(windows, responsiveView{class: "toast", name: variant.name, sizes: func(scale float32) []uitest.MatrixSize {
			label := locales.CopiedValue(variant.label)
			if variant.text != nil {
				label = variant.text()
			}
			w := toastWidthForText(label)
			if variant.action != nil {
				w += 110
			}
			return []uitest.MatrixSize{matrixWindow("fixed", int(float32(w)*scale), int(36*scale))}
		}, view: func(uitest.MatrixCase) func() {
			label := variant.label
			if variant.text != nil {
				label = variant.text()
			}
			toast := &colorToastWin{text: label, hasColor: variant.color, col: color.NRGBA{R: 59, G: 130, B: 246, A: 255}}
			return func() { paintToastView(toast, variant.action) }
		}, required: func(uitest.MatrixCase) []string {
			if variant.action != nil {
				return []string{locales.OpenSettings()}
			}
			return nil
		}})
	}
	for tab, name := range []string{"appearance", "shortcuts", "general"} {
		windows = append(windows, responsiveView{class: "settings", name: name, contentPanel: true,
			sizes: fixedResponsiveSizes(settingsWinW, settingsWinH, settingsMinW, settingsMinH),
			view: func(uitest.MatrixCase) func() {
				sw := &settingsWindow{draft: a.cfg, tab: tab}
				return func() { a.paintSettingsView(sw) }
			}, required: func(uitest.MatrixCase) []string {
				labels := []string{locales.Appearance(), locales.Shortcuts(), locales.General(), locales.RestoreDefaults(), locales.Done()}
				switch tab {
				case 0:
					labels = append(labels, locales.FollowSystem(), locales.GlassFrosted(), locales.Automatic(), locales.AccentGraphite())
				case 1:
					labels = append(labels, locales.RecordShortcutIdle(locales.RegionCapture()))
				case 2:
					labels = append(labels, locales.Language(), locales.OpenAtLogin())
				}
				return labels
			}})
	}
	for _, window := range windows {
		t.Run(window.class+"/"+window.name, func(t *testing.T) {
			for _, lang := range []string{"en", "zh-Hans"} {
				for _, scale := range []float32{1, 1.5} {
					setLocale(lang)
					var clip uitest.ClipOptions
					var omissions []matrixOmission
					var unmount func()
					path := ""
					if root != "" {
						path = filepath.Join(root, window.class, window.name)
					}
					build := func(c uitest.MatrixCase) func() {
						mounted := ui.NewSignal(true)
						unmount = func() { mounted.Set(false) }
						view := window.view(c)
						return func() { ui.Show(mounted, view) }
					}
					uitest.AssertResponsiveMatrix(t, build, uitest.MatrixOptions{
						Locales: []string{lang}, TextScales: []float32{scale}, Sizes: window.sizes(scale), SnapshotDir: path,
						Accessibility: []uitest.MatrixAccessibility{
							{Name: "standard", Preferences: ui.Preferences{ReduceMotion: true}},
							{Name: "reduced", Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}},
							{Name: "contrast", Preferences: ui.Preferences{ReduceMotion: true, HighContrast: true}},
							{Name: "reduced-contrast", Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true, HighContrast: true}},
						},
						Audit: func(c uitest.MatrixCase) uitest.AuditOptions {
							opts := uitest.AuditOptions{RequireFocusable: true, DisallowRawKeyNames: true}
							if window.required != nil {
								opts.RequiredInteractive = window.required(c)
							}
							return opts
						},
						Prepare: func(t *testing.T, tt *ui.Tester, c uitest.MatrixCase) {
							t.Cleanup(func() { tt.SetLocale("") })
							// Unmount first so locale changes stop rebuilding this view.
							t.Cleanup(unmount)
							if window.contentPanel {
								tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 76})
							}
							if window.hover {
								tt.MoveTo(ui.Point{X: c.Size.Width / 2, Y: c.Size.Height / 2})
							}
							tt.Advance(time.Second)
							clip, omissions = matrixClipOptions(tt, c, window)
						},
						Clip: func(uitest.MatrixCase) uitest.ClipOptions { return clip },
						Verify: func(t *testing.T, tt *ui.Tester, c uitest.MatrixCase) {
							if path != "" {
								writeMatrixEvidence(t, filepath.Join(path, c.Name()+".json"), tt, omissions)
							}
							checkMatrixCriticalGeometry(t, tt, c, window)
						},
					})
				}
			}
		})
	}
}

func matrixSelection(c uitest.MatrixCase, sample *image.NRGBA, rect image.Rectangle) func() {
	o := &overlay{bounds: image.Rect(0, 0, int(c.Size.Width), int(c.Size.Height))}
	a := &app{overlays: []*overlay{o}}
	frames := []crop.Screen{{Bounds: o.bounds, Scale: 1, Pixels: sample}}
	a.session = &session.Session{UI: testOCRUI{}, OnMain: func(fn func()) { fn() },
		Launch: func(gen int) { a.session.Deliver(gen, session.Snapshot{Frames: frames}, nil) }}
	if rect.Empty() {
		// The sampled pixels use fixture coordinates, independent of the real desktop.
		a.session.StartColorPicker()
		a.session.InitCursor(66, 72)
		a.session.SampleColorToPalette(nil)
		a.session.InitCursor(172, 132)
		a.session.SampleColorToPalette(nil)
		o.setPixels(sample)
	} else {
		a.session.StartFrozen()
		a.session.BeginDrag(0, float64(rect.Min.X), float64(rect.Min.Y))
		a.session.MoveDrag(0, float64(rect.Max.X), float64(rect.Max.Y))
		a.session.EndDrag()
		a.session.Annotations().Tool = annotate.ToolLoupe
		o.setPixels(sample)
	}
	return a.selectionView(o)
}

func TestCaptureToolbarFlipsAboveSelectionOnFirstFrame(t *testing.T) {
	useTestLocale(t, "en")
	const width, height = 760, 480
	selection := image.Rect(642, 387, 746, 466)
	sample := makeTestSampleImage(width, height)
	for _, scale := range []float32{1, 1.5} {
		t.Run(fmt.Sprintf("%.0f%%", 100*scale), func(t *testing.T) {
			view := matrixSelection(uitest.MatrixCase{Size: matrixWindow("edge", width, height)}, sample, selection)
			tt := ui.NewTesterWith(view, width, height, ui.TesterOptions{
				Dark: true, Preferences: ui.Preferences{TextScale: scale},
			})
			assertAbove := func(frame int) {
				t.Helper()
				main, mainOK := tt.AccessByRole(ui.RoleToolbar, locales.AnnotationToolbar())
				detail, detailOK := tt.AccessByRole(ui.RoleToolbar, locales.AnnotationStyleToolbar())
				gap := float32(selection.Min.Y) - detail.Bounds.Y - detail.Bounds.H
				if !mainOK || !detailOK || main.Bounds.Y < 0 || gap < 7 || gap > 9 {
					t.Errorf("frame %d should have both toolbars 8pt above the selection: main=%+v detail=%+v gap=%g",
						frame, main.Bounds, detail.Bounds, gap)
				}
			}
			assertAbove(1)
			tt.Frame()
			assertAbove(2)
		})
	}
}

type matrixOmission struct {
	Target uitest.ClipTarget
	Reason string
}

// Permit only a vertical intersection with an actual scroll ancestor. A
// control wider than its scroll viewport remains a clipping failure even if
// it is currently below the viewport.
func matrixClipOptions(tt *ui.Tester, c uitest.MatrixCase, window responsiveView) (uitest.ClipOptions, []matrixOmission) {
	opts := uitest.ClipOptions{Viewport: ui.Size{Width: c.Size.Width, Height: c.Size.Height}}
	var permitted []matrixOmission
	nodes := tt.AccessAll()
	byID := make(map[uint64]*ui.AccessInfo, len(nodes))
	for i := range nodes {
		byID[nodes[i].ID] = &nodes[i]
	}
	targets := map[uitest.ClipTarget]int{}
	for _, node := range nodes {
		b := node.UnclippedBounds
		key := uitest.ClipTarget{Role: node.Role, Name: node.Name}
		occurrence := targets[key]
		targets[key]++
		key.Occurrence = occurrence
		// Segmented slots have zero geometry until their track is first laid out.
		// The General cases also wheel these exact radios fully into view.
		deferredRadio := window.class == "settings" && window.name == "general" && node.Role == ui.RoleRadio &&
			b.W == 0 && slices.Contains(generalScrollRadios(), node.Name)
		if !deferredRadio && (node.Name == "" || b.W <= 1 || b.H <= 1 || node.Bounds.H+1 >= b.H) {
			continue
		}
		for parent := byID[node.ParentID]; parent != nil; parent = byID[parent.ParentID] {
			if parent.Role != ui.RoleScroll {
				continue
			}
			port := parent.UnclippedBounds
			insideWidth := b.X >= port.X-1 && b.X+b.W <= port.X+port.W+1
			outsideHeight := b.Y < port.Y-1 || b.Y+b.H > port.Y+port.H+1
			if insideWidth && outsideHeight || deferredRadio && b.Y >= port.Y+port.H-1 {
				opts.IgnoreClip = append(opts.IgnoreClip, key)
				permitted = append(permitted, matrixOmission{key, "vertical scroll"})
				break
			}
		}
	}
	if c.Size.Name == "minimum" && window.omitAtMin != nil {
		measured := uitest.CheckNoClip(tt, nil, opts)
		labels := window.omitAtMin()
		for _, finding := range measured {
			if slices.Contains(labels, finding.Target.Name) && finding.Kind == uitest.ClipHidden && finding.Wanted.W > 0 && finding.Visible.W == 0 {
				opts.IgnoreClip = append(opts.IgnoreClip, finding.Target)
				permitted = append(permitted, matrixOmission{finding.Target, "narrow toolbar menu"})
			}
		}
	}
	return opts, permitted
}

func generalScrollRadios() []string {
	return []string{locales.Seconds(3), locales.Seconds(5), locales.Seconds(10), "HEX", "RGB", "OKLCH", "Tailwind"}
}

func pinAnnotationMenuLabels() []string {
	return []string{locales.Rectangle(), locales.Ellipse(), locales.Arrow(), locales.Highlighter(),
		locales.StepNumber(), locales.Pixelate(), locales.Text(), locales.Spotlight(), locales.SeamlessErase(), locales.Magnifier(), locales.UndoPinAnnotation()}
}

func checkMatrixCriticalGeometry(t *testing.T, tt *ui.Tester, c uitest.MatrixCase, window responsiveView) {
	t.Helper()
	switch window.class + "/" + window.name {
	case "capture/selection", "capture/edge-selection":
		main, okMain := tt.AccessByRole(ui.RoleToolbar, locales.AnnotationToolbar())
		detail, okDetail := tt.AccessByRole(ui.RoleToolbar, locales.AnnotationStyleToolbar())
		color, okColor := tt.AccessByRole(ui.RoleRadio, locales.ColorNumber(1))
		if !okMain || !okDetail || !okColor || math.Abs(float64(main.Bounds.X-detail.Bounds.X)) > 1 ||
			math.Abs(float64(main.Bounds.Y+main.Bounds.H+5-detail.Bounds.Y)) > 1 || color.Bounds.X < detail.Bounds.X+5 {
			t.Errorf("annotation controls should sit in the aligned, padded capsule: main=%+v detail=%+v color=%+v", main.Bounds, detail.Bounds, color.Bounds)
		}
		draw, _ := tt.AccessNamed(locales.RectangleShort())
		copyAction, _ := tt.AccessNamed(locales.Copy())
		if math.Abs(float64(draw.Bounds.Y+draw.Bounds.H/2-copyAction.Bounds.Y-copyAction.Bounds.H/2)) > 1 {
			t.Errorf("capture tool and action capsules should share one centerline: %+v and %+v", draw.Bounds, copyAction.Bounds)
		}
		if window.name == "edge-selection" && main.Bounds.Y+main.Bounds.H >= c.Size.Height-96 {
			t.Errorf("capture toolbar must flip above the bottom-edge selection: %+v", main.Bounds)
		}
		if _, menu := tt.AccessNamed(locales.MoreCaptureTools()); menu {
			if err := tt.Click(locales.MoreCaptureTools()); err != nil {
				t.Fatal(err)
			}
			for _, label := range []string{locales.Redact(), locales.Cutout(), locales.Template(), locales.Ruler(), locales.LongCapture(), locales.Record()} {
				if !slices.Contains(tt.Menu(), label) {
					t.Errorf("capture overflow lost %q", label)
				}
			}
			tt.CloseMenu()
		}
	case "capture/color-loupe":
		tag, ok := tt.AccessNamed("HEX")
		if !ok || tag.Bounds.H <= 1 {
			t.Error("the captured color format badge must be visible")
		}
	case "settings/appearance":
		scale := c.Accessibility.Preferences.TextScale
		for _, group := range []struct {
			name   string
			width  float32
			labels []string
		}{
			{locales.SettingsWindowTitle(), c.Size.Width - 36, []string{locales.Appearance(), locales.Shortcuts(), locales.General()}},
			{locales.AppearanceMode(), c.Size.Width - 66, []string{locales.FollowSystem(), locales.LightAppearance(), locales.DarkAppearance()}},
			{locales.LiquidGlass(), c.Size.Width - 66, []string{locales.GlassClear(), locales.Standard(), locales.GlassFrosted()}},
		} {
			node, ok := tt.AccessByRole(ui.RoleRadioGroup, group.name)
			if !ok || math.Abs(float64(node.Bounds.W-group.width)) > 2 {
				t.Errorf("segment %q: width=%g want %g", group.name, node.Bounds.W, group.width)
			}
			for _, label := range group.labels {
				item, ok := tt.AccessByRole(ui.RoleRadio, label)
				ink := ui.ShapeText(label, style.Of(style.FontSize(11.5*scale*1.08), style.FontWeight(600)), 0).Width
				if !ok || item.Bounds.W < ink || math.Abs(float64(item.Bounds.Y+item.Bounds.H/2-node.Bounds.Y-node.Bounds.H/2)) > 1 {
					t.Errorf("segment %q cannot show %.1fpt of text at the track center: %+v within %+v", label, ink, item.Bounds, node.Bounds)
				}
			}
		}
		auto, ok := tt.AccessByRole(ui.RoleRadio, locales.Automatic())
		if !ok || !auto.Checked {
			t.Error("Auto must be the checked radio when the system accent is active")
		}
	case "settings/general":
		for _, label := range generalScrollRadios() {
			revealUIControl(t, tt, ui.Point{X: c.Size.Width / 2, Y: c.Size.Height / 2}, label)
		}
	case "ocr/table-links":
		cell, ok := tt.AccessNamed(locales.OcrCellValue(1, 1, "Column"))
		if !ok || cell.Bounds.H < 14 {
			t.Fatalf("OCR table has no readable body: %+v", cell.Bounds)
		}
	case "pin/hover-tools":
		if c.Size.Name == "minimum" {
			bar, ok := tt.AccessByRole(ui.RoleToolbar, locales.PinToolbar())
			if !ok || bar.Bounds.X < 5 || bar.Bounds.X+bar.Bounds.W > c.Size.Width-5 {
				t.Errorf("pin hover capsule must clear both pin edges: %+v", bar.Bounds)
			}
			if err := tt.Click(locales.MorePinActions()); err != nil {
				t.Fatal(err)
			}
			for _, item := range []string{locales.PinCutoutMenu(), locales.ExtractText(), locales.ClickThroughCompare(), locales.CollapsePinMenu()} {
				if !slices.Contains(tt.Menu(), item) {
					t.Errorf("narrow pin menu lost %q", item)
				}
			}
			tt.CloseMenu()
		}
	case "pin/annotation-tools":
		if c.Size.Name == "minimum" {
			if err := tt.Click(locales.EditAnnotations()); err != nil {
				t.Fatal(err)
			}
			menu := tt.Menu()
			for _, label := range pinAnnotationMenuLabels() {
				if !slices.Contains(menu, label) {
					t.Errorf("narrow annotation toolbar menu lost %q", label)
				}
			}
			if err := tt.ChooseMenuItem(locales.PinStyleToolbar(), locales.ColorNumber(2)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func writeMatrixEvidence(t *testing.T, path string, tt *ui.Tester, permitted []matrixOmission) {
	t.Helper()
	record := struct {
		Allowed []matrixOmission
		Visible []uitest.SnapshotEntry
		Layout  []ui.AccessInfo
	}{permitted, uitest.Snapshot(tt), tt.AccessAll()}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestOfficialShortcutRecorderClearsExistingShortcut(t *testing.T) {
	initial, _ := ui.ParseKeyShortcut("Cmd+Shift+2")
	value := ui.NewSignal(initial)
	tt := ui.NewTester(func() { ui.ShortcutRecorder(value).Label("Capture Region") }, 240, 70)
	if err := tt.Click("Capture Region"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDelete)
	if value.Peek() != (ui.KeyShortcut{}) {
		t.Fatalf("pinned upstream behavior changed: Delete recorded as %s, wanted empty", fmt.Sprint(value.Peek()))
	}
	if _, ok := formatRecordedShortcut(0, ui.KeyDelete, ui.KeyDelete); ok {
		t.Fatal("SnipGo's shortcut contract must refuse unmodified Delete")
	}
}

func TestLiveAppearancePreviewAndToastTheme(t *testing.T) {
	useTestLocale(t, "en")
	previous := getActiveTheme()
	t.Cleanup(func() { setActiveTheme(previous) })
	cfg := config.Default(t.TempDir())
	cfg.ThemeAppearance = "light"
	setActiveTheme(themeStateFromConfig(cfg))
	a := &app{cfg: cfg}
	sw := &settingsWindow{draft: cfg}
	settings := ui.NewTester(func() { a.paintSettingsView(sw) }, settingsWinW, settingsWinH)
	settings.SetTitleBar(ui.TitleBar{Height: 46, Left: 76})
	toast := ui.NewTester(func() { paintToastView(&colorToastWin{text: locales.SettingsSaved()}, nil) }, 200, 36)
	settings.Advance(time.Second)
	toast.Frame()
	click := func(label string) {
		t.Helper()
		if err := settings.Click(label); err != nil {
			t.Fatal(err)
		}
		settings.Advance(time.Second)
		toast.Advance(time.Second)
	}
	preview, ok := settings.AccessNamed(locales.AppearancePreview())
	if !ok {
		t.Fatal("missing Liquid Glass preview")
	}
	y := int(preview.Bounds.Y)
	glass := image.Rect(180, y+68, 310, y+115)
	standardImage, standardToast := settings.Image(), toast.Image()
	click(locales.GlassClear())
	clearImage, clearToast := settings.Image(), toast.Image()
	click(locales.GlassFrosted())
	frostedImage, frostedToast := settings.Image(), toast.Image()
	for _, pair := range [][2]image.Image{{standardImage, clearImage}, {clearImage, frostedImage}, {standardImage, frostedImage}} {
		if !differentPixels(pair[0], pair[1], glass) {
			t.Fatal("changing Glass Level did not redraw the mounted preview material")
		}
	}
	for _, pair := range [][2]image.Image{{standardToast, clearToast}, {clearToast, frostedToast}, {standardToast, frostedToast}} {
		if !differentPixels(pair[0], pair[1], clearToast.Bounds()) {
			t.Fatal("changing Glass Level did not redraw the mounted Toast material")
		}
	}
	click(locales.AccentGraphite())
	graphite := toast.Image()
	if !differentPixels(graphite, frostedToast, image.Rect(10, 6, 34, 30)) {
		t.Error("the already-mounted Toast icon did not pick up the new accent color")
	}
	settings.Key(0, ui.KeyRight)
	auto, ok := settings.AccessByRole(ui.RoleRadio, locales.Automatic())
	if !ok || !auto.Focused {
		t.Errorf("keyboard focus must wrap from the last accent back to Auto: %+v", auto)
	}
	settings.Key(0, ui.KeySpace)
	if auto, _ := settings.AccessByRole(ui.RoleRadio, locales.Automatic()); !auto.Checked {
		t.Errorf("Space must select the focused Auto radio: %+v", auto)
	}
	click(locales.DarkAppearance())
	if !differentPixels(graphite, toast.Image(), graphite.Bounds()) || !differentPixels(frostedImage, settings.Image(), glass) {
		t.Error("changing appearance did not redraw the already-mounted Settings and Toast views")
	}
}

func differentPixels(a, b image.Image, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if a.At(x, y) != b.At(x, y) {
				return true
			}
		}
	}
	return false
}
