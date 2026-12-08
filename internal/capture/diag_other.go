//go:build !darwin

package capture

import (
	"image"

	"snipgo/internal/capturediag"
)

func DiagnosticWindows(*capturediag.Trace, string, image.Rectangle) {}
