//go:build !darwin

package vision

import (
	"errors"
	"image"

	"snipgo/internal/uitext"
	"snipgo/locales"
)

// Recognize 在非 macOS 平台返回不支持错误。
func Recognize(*image.NRGBA) (Result, error) {
	return Result{}, uitext.WithText(errors.New("当前平台不支持离线 OCR"), locales.VisionOCRUnavailable)
}

// Cutout 在非 macOS 平台返回不支持错误。
func Cutout(*image.NRGBA) (*image.NRGBA, error) {
	return nil, uitext.WithText(errors.New("当前平台不支持离线主体抠图"), locales.VisionCutoutUnavailable)
}
