package main

import (
	"errors"
	"image"
	"testing"

	"snipgo/internal/capture"
)

func TestAllowCaptureDecision(t *testing.T) {
	oldHas, oldProbe, oldPrompt := hasScreenPermission, probeScreenCapture, promptPermissionAsync
	defer func() { hasScreenPermission, probeScreenCapture, promptPermissionAsync = oldHas, oldProbe, oldPrompt }()

	var probes, prompts int
	promptPermissionAsync = func(*app) { prompts++ }
	a := &app{}

	cases := []struct {
		name      string
		has       bool
		probeErr  error
		wantErr   error
		wantProbe int
		wantPromt int
	}{
		{"预检通过", true, capture.ErrPermissionDenied, nil, 0, 0},
		{"预检失败且探测被拒", false, capture.ErrPermissionDenied, capture.ErrPermissionDenied, 1, 1},
		{"预检假阴性探测成功", false, nil, nil, 1, 0},
		{"预检失败探测其他错误", false, errors.New("选区不在屏幕上"), nil, 1, 0},
	}
	for _, c := range cases {
		probes, prompts = 0, 0
		hasScreenPermission = func() bool { return c.has }
		probeScreenCapture = func(*app) error { probes++; return c.probeErr }
		err := a.allowCapture()
		if !errors.Is(err, c.wantErr) || probes != c.wantProbe || prompts != c.wantPromt {
			t.Fatalf("%s: err=%v probes=%d prompts=%d", c.name, err, probes, prompts)
		}
	}
}

func TestRecordingProbesBeforePrompting(t *testing.T) {
	oldHas, oldProbe, oldPrompt := hasScreenPermission, probeScreenCapture, promptPermissionAsync
	t.Cleanup(func() { hasScreenPermission, probeScreenCapture, promptPermissionAsync = oldHas, oldProbe, oldPrompt })
	hasScreenPermission = func() bool { return false }
	var probes, prompts int
	probeScreenCapture = func(*app) error { probes++; return capture.ErrPermissionDenied }
	promptPermissionAsync = func(*app) { prompts++ }
	a := &app{}
	a.startRecording(image.Rect(240, 280, 720, 520))
	if probes != 1 || prompts != 1 || a.recording != nil {
		t.Fatalf("probes=%d prompts=%d recording=%v", probes, prompts, a.recording)
	}
}
