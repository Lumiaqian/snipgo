package uitext

import (
	"errors"
	"fmt"
	"testing"
)

func TestDesktopTextLeavesErrorContractIntact(t *testing.T) {
	cause := errors.New("legacy machine message")
	language := "zh-Hans"
	translated := WithText(cause, func() string {
		if language == "en" {
			return "translated error"
		}
		return "截图失败"
	})
	err := fmt.Errorf("capture: %w", translated)
	if !errors.Is(err, translated) {
		t.Fatal("the translated error must work as a sentinel")
	}
	if got := Error(err); got != "截图失败" {
		t.Fatalf("source display text = %q", got)
	}
	language = "en"
	if got := Error(err); got != "translated error" || !errors.Is(err, cause) {
		t.Fatalf("desktop error = %q, original cause = %v", got, errors.Is(err, cause))
	}
	if got := err.Error(); got != "capture: legacy machine message" {
		t.Fatalf("machine error = %q", got)
	}
}
