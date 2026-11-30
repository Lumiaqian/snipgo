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
	"snipgo/internal/beautify"
	"strconv"
	"testing"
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
