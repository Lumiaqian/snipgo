package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigTemplatePrefsRoundTripAndNormalization(t *testing.T) {
	dir := t.TempDir()
	cfg := Default(dir)
	cfg.TemplateKind = "terminal"
	cfg.TemplateTheme = 2
	cfg.TemplatePadding = "wide"
	cfg.TemplateHideDate = true

	if err := Save(dir, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got := Load(dir, dir)
	if got.TemplateKind != "terminal" || got.TemplateTheme != 2 ||
		got.TemplatePadding != "wide" || !got.TemplateHideDate {
		t.Fatalf("template prefs roundtrip mismatch: %+v", got)
	}

	// 非法/越界字段应被 Normalize 兜底；历史配置未写 template_hide_date 时默认保留日期水印（false）。
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{
  "template_kind": "unknown_tpl",
  "template_theme": -3,
  "template_padding": "huge"
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fallback := Load(dir, dir)
	if fallback.TemplateKind != "backdrop" || fallback.TemplateTheme != 0 ||
		fallback.TemplatePadding != "normal" || fallback.TemplateHideDate {
		t.Fatalf("Normalize fallback mismatch: %+v", fallback)
	}
}

func TestLegacyTemplateSettings(t *testing.T) {
	for _, tc := range []struct {
		key, theme, want string
		index            int
	}{
		{"review", "", "review", 1}, {"review", `,"template_theme":1`, "review", 0}, {"review", `,"template_theme":99`, "review", 0}, {"browser", "", "window", 0}, {"slide", "", "spotlight", 0}, {"sticky_note", "", "editorial", 0}, {"polaroid", "", "backdrop", 0}, {"receipt", "", "backdrop", 0}, {"film", "", "backdrop", 0}, {"postcard", "", "backdrop", 0},
	} {
		dir := t.TempDir()
		data := fmt.Sprintf(`{"template_kind":%q%s,"template_padding":"wide","template_hide_date":true}`, tc.key, tc.theme)
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got := Load(dir, dir)
		if got.TemplateKind != tc.want || got.TemplateTheme != tc.index || got.TemplatePadding != "wide" || !got.TemplateHideDate {
			t.Fatalf("%s -> %+v", data, got)
		}
		if err := Save(dir, got); err != nil {
			t.Fatal(err)
		}
		if again := Load(dir, dir); again != got {
			t.Fatalf("repeated migration: %+v -> %+v", got, again)
		}
	}
}
