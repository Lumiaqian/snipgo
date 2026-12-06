package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"snipgo/internal/beautify"
)

func TestJSONContract(t *testing.T) {
	for _, tc := range []struct {
		args []string
		exit int
	}{{[]string{"version", "--json"}, 0}, {[]string{"template", "--list", "--json"}, 0}, {[]string{"ocr", "--json"}, 2}, {[]string{"redact", "missing-test-image", "--json"}, 2}} {
		var out, diag bytes.Buffer
		code := Run(context.Background(), tc.args, "vTest", nil, &out, &diag)
		var r response
		if code != tc.exit || !json.Valid(out.Bytes()) || json.Unmarshal(out.Bytes(), &r) != nil || r.OK != (code == 0) || r.Command != tc.args[0] || diag.Len() != 0 {
			t.Errorf("%s: exit %d, out %s, stderr %s", tc.args, code, &out, &diag)
		}
	}
}

func TestReviewThemeNumbers(t *testing.T) {
	ctx := context.Background()
	data, err := execute(ctx, "template", []string{"--list"}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range data.(fields)["templates"].([]fields) {
		if entry["kind"] == "review" {
			names = entry["themes"].([]string)
		}
	}
	if !slices.Equal(names, []string{"问题", "待评审", "已修复", "说明"}) {
		t.Fatalf("published themes: %v", names)
	}
	src := image.NewNRGBA(image.Rect(0, 0, 320, 120))
	dir := t.TempDir()
	input := filepath.Join(dir, "input.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	for index, studio := range []int{1, 0, 2, 3} {
		out := filepath.Join(dir, "card.png")
		_, err := execute(ctx, "template", []string{input, "--kind", "review", "--theme", strconv.Itoa(index), "--date=false", "--out", out}, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		expected := beautify.RenderTemplate(src, 1, beautify.TemplateOptions{Kind: beautify.TemplateReview, Theme: studio, Padding: beautify.PadNormal})
		buf.Reset()
		if err := png.Encode(&buf, expected); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(out)
		if err != nil || !bytes.Equal(got, buf.Bytes()) {
			t.Fatalf("theme %d did not render studio theme %d: %v", index, studio, err)
		}
	}
}

func TestLocaleChangesOnlyHumanHelp(t *testing.T) {
	run := func(args ...string) (string, string, int) {
		t.Helper()
		var out, diag bytes.Buffer
		code := Run(context.Background(), args, "vTest", nil, &out, &diag)
		return out.String(), diag.String(), code
	}
	t.Setenv("MYGO_LOCALE", "")
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	originalHelp, _, _ := run("help", "record", "--json")
	originalTemplates, _, _ := run("template", "--list", "--json")
	originalError, _, originalExit := run("ocr", "--format=invalid", "--json")

	t.Setenv("LC_ALL", "en_US.UTF-8")
	english, diag, code := run("help", "record")
	if code != 0 || diag != "" || !strings.Contains(english, "Recordings are silent by default") ||
		!strings.Contains(english, "--system-audio") {
		t.Fatalf("human help = %q, stderr=%q, exit=%d", english, diag, code)
	}
	if got, _, _ := run("help", "record", "--json"); got != originalHelp || !strings.Contains(got, recordAudioHelp) {
		t.Fatalf("JSON help changed with locale: %s", got)
	}
	if got, _, _ := run("template", "--list", "--json"); got != originalTemplates {
		t.Fatalf("JSON template metadata changed with locale: %s", got)
	}
	if got, _, exit := run("ocr", "--format=invalid", "--json"); got != originalError || exit != originalExit {
		t.Fatalf("JSON error contract changed: %s, exit %d", got, exit)
	}
}
