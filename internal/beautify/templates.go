package beautify

import (
	"image"
	"image/color"
	"strings"
	"time"

	"snipgo/locales"
)

// TemplateKind 表示预设创意/实用模板类型。
type TemplateKind int

const (
	TemplateBackdrop TemplateKind = iota
	TemplateWindow
	TemplateTerminal
	TemplateEditorial
	TemplateSpotlight
	TemplateReview
	templateCount
)

// TemplatePadding 控制模板四周留白尺度。
type TemplatePadding int

const (
	PadCompact TemplatePadding = iota
	PadNormal
	PadWide
)

// TemplateMeta 描述一套模板的展示元信息与输入提示。
type TemplateMeta struct {
	Kind               TemplateKind
	Name               string
	ShortDesc          string
	TitlePlaceholder   string
	CaptionPlaceholder string
}

// TemplateTheme 描述模板内单套纸张/画框配色方案。
type TemplateTheme struct {
	Name    string
	Preview color.NRGBA
	Accent  color.NRGBA
}

// TemplateOptions 控制模板渲染的风格、文案、日期水印与留白。
type TemplateOptions struct {
	Kind     TemplateKind
	Theme    int
	Title    string
	Caption  string
	ShowDate bool
	DateText string // 可选自定义/测试固定日期；为空时默认当天 YYYY.MM.DD
	Padding  TemplatePadding
}

// DefaultTemplateOptions 返回默认光影画布模板配置。
func DefaultTemplateOptions() TemplateOptions {
	return TemplateOptions{
		Kind:     TemplateBackdrop,
		Theme:    0,
		ShowDate: true,
		Padding:  PadNormal,
	}
}

// AllTemplates 返回全部 6 套内置模板的元数据。
func AllTemplates() []TemplateMeta { return TemplatesIn("") }

// TemplatesIn returns the template metadata in the requested UI language.
func TemplatesIn(tag string) []TemplateMeta {
	m := locales.In(tag)
	return []TemplateMeta{
		{TemplateBackdrop, m.TemplateBackdrop(), m.TemplateBackdropDescription(), m.OptionalTitle(), m.OptionalCaption()},
		{TemplateWindow, m.TemplateWindow(), m.TemplateWindowDescription(), m.OptionalTitle(), m.OptionalCaption()},
		{TemplateTerminal, m.TemplateTerminal(), m.TemplateTerminalDescription(), m.OptionalTitle(), m.OptionalCaption()},
		{TemplateEditorial, m.TemplateEditorial(), m.TemplateEditorialDescription(), m.OptionalTitle(), m.OptionalCaption()},
		{TemplateSpotlight, m.TemplateSpotlight(), m.TemplateSpotlightDescription(), m.OptionalTitle(), m.OptionalCaption()},
		{TemplateReview, m.TemplateReview(), m.TemplateReviewDescription(), m.OptionalTitle(), m.OptionalCaption()},
	}
}

// TemplateMetaByKindIn returns the localized metadata for one template.
func TemplateMetaByKindIn(k TemplateKind, tag string) TemplateMeta {
	templates := TemplatesIn(tag)
	for _, m := range templates {
		if m.Kind == k {
			return m
		}
	}
	return templates[0]
}

// TemplateThemes 返回指定模板的可选配色方案。
func TemplateThemes(k TemplateKind) []TemplateTheme { return TemplateThemesIn(k, "") }

// TemplateThemesIn localizes the display names while preserving theme order and colors.
func TemplateThemesIn(k TemplateKind, tag string) []TemplateTheme {
	m := locales.In(tag)
	switch k {
	case TemplateBackdrop:
		return []TemplateTheme{
			{m.ThemeDuskBlue(), color.NRGBA{25, 33, 57, 255}, color.NRGBA{12, 16, 28, 255}},
			{m.ThemeWarmApricot(), color.NRGBA{233, 187, 161, 255}, color.NRGBA{116, 93, 80, 255}},
			{m.ThemeGlacier(), color.NRGBA{187, 222, 215, 255}, color.NRGBA{93, 111, 107, 255}},
			{m.ThemeGraphite(), color.NRGBA{67, 67, 73, 255}, color.NRGBA{33, 33, 36, 255}},
		}
	case TemplateWindow:
		return []TemplateTheme{
			{m.ThemeWhiteWindow(), color.NRGBA{218, 228, 237, 255}, color.NRGBA{109, 114, 118, 255}},
			{m.ThemeFrostedNight(), color.NRGBA{52, 57, 71, 255}, color.NRGBA{26, 28, 35, 255}},
			{m.ThemeSandGallery(), color.NRGBA{230, 217, 200, 255}, color.NRGBA{115, 108, 100, 255}},
			{m.ThemeBlueWindow(), color.NRGBA{52, 66, 117, 255}, color.NRGBA{26, 33, 58, 255}},
		}
	case TemplateTerminal:
		return []TemplateTheme{
			{m.ThemeNightPurple(), color.NRGBA{73, 65, 102, 255}, color.NRGBA{36, 32, 51, 255}},
			{m.ThemeWarmObsidian(), color.NRGBA{88, 67, 61, 255}, color.NRGBA{44, 33, 30, 255}},
			{m.ThemeEmerald(), color.NRGBA{40, 77, 67, 255}, color.NRGBA{20, 38, 33, 255}},
			{m.ThemePaleGray(), color.NRGBA{219, 226, 232, 255}, color.NRGBA{109, 113, 116, 255}},
		}
	case TemplateEditorial:
		return []TemplateTheme{
			{m.ThemeIvory(), color.NRGBA{233, 229, 222, 255}, color.NRGBA{116, 114, 111, 255}},
			{m.ThemeSwissWhite(), color.NRGBA{244, 244, 244, 255}, color.NRGBA{122, 122, 122, 255}},
			{m.ThemeObsidian(), color.NRGBA{62, 64, 67, 255}, color.NRGBA{31, 32, 33, 255}},
			{m.ThemeSage(), color.NRGBA{202, 210, 192, 255}, color.NRGBA{101, 105, 96, 255}},
		}
	case TemplateSpotlight:
		return []TemplateTheme{
			{m.ThemeOceanAurora(), color.NRGBA{37, 57, 97, 255}, color.NRGBA{18, 28, 48, 255}},
			{m.ThemeMinimalWhite(), color.NRGBA{239, 239, 239, 255}, color.NRGBA{119, 119, 119, 255}},
			{m.ThemeSunset(), color.NRGBA{220, 147, 126, 255}, color.NRGBA{110, 73, 63, 255}},
			{m.ThemeMidnightGraphite(), color.NRGBA{56, 58, 66, 255}, color.NRGBA{28, 29, 33, 255}},
		}
	case TemplateReview:
		return []TemplateTheme{
			{m.ThemeForReview(), color.NRGBA{232, 205, 145, 255}, color.NRGBA{116, 102, 72, 255}},
			{m.ThemeIssue(), color.NRGBA{224, 171, 171, 255}, color.NRGBA{112, 85, 85, 255}},
			{m.ThemeFixed(), color.NRGBA{169, 215, 188, 255}, color.NRGBA{84, 107, 94, 255}},
			{m.ThemeNote(), color.NRGBA{169, 197, 223, 255}, color.NRGBA{84, 98, 111, 255}},
		}
	}
	return nil
}

func padFactor(p TemplatePadding) float64 {
	switch p {
	case PadCompact:
		return 0.68
	case PadWide:
		return 1.32
	default:
		return 1.0
	}
}

func resolveDate(opts TemplateOptions) string {
	if !opts.ShowDate {
		return ""
	}
	if d := strings.TrimSpace(opts.DateText); d != "" {
		return d
	}
	return time.Now().Format("2006.01.02")
}

// TemplateKindKey 返回可序列化的模板标识键，用于配置持久化。
func TemplateKindKey(k TemplateKind) string {
	switch k {
	case TemplateBackdrop:
		return "backdrop"
	case TemplateWindow:
		return "window"
	case TemplateTerminal:
		return "terminal"
	case TemplateEditorial:
		return "editorial"
	case TemplateSpotlight:
		return "spotlight"
	case TemplateReview:
		return "review"
	}
	return "backdrop"
}

// ParseTemplateKind 将序列化键解析为 TemplateKind；不认识时返回 false。
func ParseTemplateKind(s string) (TemplateKind, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "backdrop", "polaroid", "receipt", "film", "postcard":
		return TemplateBackdrop, true
	case "window", "browser":
		return TemplateWindow, true
	case "terminal":
		return TemplateTerminal, true
	case "editorial", "sticky_note":
		return TemplateEditorial, true
	case "spotlight", "slide":
		return TemplateSpotlight, true
	case "review":
		return TemplateReview, true
	}
	return TemplateBackdrop, false
}

// TemplatePaddingKey 返回可序列化的留白尺寸标识键。
func TemplatePaddingKey(p TemplatePadding) string {
	switch p {
	case PadCompact:
		return "compact"
	case PadWide:
		return "wide"
	default:
		return "normal"
	}
}

// ParseTemplatePadding 将序列化键解析为 TemplatePadding，默认返回 PadNormal。
func ParseTemplatePadding(s string) TemplatePadding {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "compact":
		return PadCompact
	case "wide":
		return PadWide
	default:
		return PadNormal
	}
}

// RenderTemplate 按照指定创意/实用模板与文案选项合成高清成图。
func RenderTemplate(src *image.NRGBA, scale float64, opts TemplateOptions) *image.NRGBA {
	if src == nil || src.Bounds().Empty() {
		return src
	}
	if scale <= 0 {
		scale = 2.0
	}
	themes := TemplateThemes(opts.Kind)
	themeIdx := 0
	if len(themes) > 0 {
		themeIdx = ((opts.Theme % len(themes)) + len(themes)) % len(themes)
	}
	opts.Theme = themeIdx

	render := renderBackdrop
	switch opts.Kind {
	case TemplateWindow:
		render = renderWindow
	case TemplateTerminal:
		render = renderTerminal
	case TemplateEditorial:
		render = renderEditorial
	case TemplateSpotlight:
		render = renderSpotlight
	case TemplateReview:
		render = renderReview
	case TemplateBackdrop:
		if opts.Theme == 1 {
			render = renderBackdropWarm
		}
	}
	return render(src, scale, padFactor(opts.Padding), opts.Title, opts.Caption, resolveDate(opts), opts.Theme)
}
