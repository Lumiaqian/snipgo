package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image/gif"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"snipgo/internal/agentapi"
	"snipgo/internal/beautify"
)

var commands = []string{"status", "version", "help", "ocr", "redact", "cutout", "template", "diff", "gif", "windows", "history", "clipboard", "timeline", "pin", "capture", "record"}

func Known(name string) bool { return slices.Contains(commands, name) }

type GIFExporter func(context.Context, string, string, float64, float64, int, int) error
type fields = map[string]any

func Run(ctx context.Context, args []string, version string, export GIFExporter, stdout, stderr io.Writer) int {
	cmd := args[0]
	jsonMode := slices.Contains(args[1:], "--json")
	args = slices.DeleteFunc(slices.Clone(args[1:]), func(s string) bool { return s == "--json" })
	data, err := execute(ctx, cmd, args, version, export)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	var fail *Failure
	if err != nil {
		code := "PROCESS_FAILED"
		switch {
		case errors.Is(err, context.Canceled):
			code = "CANCELED"
		case errors.Is(err, errArgs), errors.Is(err, os.ErrNotExist):
			code = "INVALID_ARGS"
		case errors.Is(err, os.ErrPermission):
			code = "PERMISSION_DENIED"
		}
		if !errors.As(err, &fail) {
			fail = &Failure{Code: code, Message: err.Error()}
		}
	}
	if cmd == "help" && fail == nil && !jsonMode {
		localizeHelp(data.(fields))
	}
	return writeResponse(stdout, stderr, cmd, data, fail, jsonMode)
}

var errArgs = agentapi.ErrInvalidArgs

func execute(ctx context.Context, cmd string, args []string, version string, export GIFExporter) (any, error) {
	switch cmd {
	case "windows", "history", "clipboard", "timeline", "pin", "capture", "record":
		return callDesktop(ctx, cmd, args)
	}
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	var out, format, style, kind, padding, mode, title, caption string
	var list, date bool
	var theme, trim, threshold, width, fps int
	var ratio, limit, scale, start, end float64
	switch cmd {
	case "ocr":
		f.StringVar(&format, "format", "text", "")
	case "redact":
		f.StringVar(&style, "style", "erase", "")
	case "cutout":
		f.IntVar(&trim, "trim-pad", -1, "")
	case "template":
		f.BoolVar(&list, "list", false, "")
		f.StringVar(&kind, "kind", "backdrop", "")
		f.StringVar(&padding, "padding", "normal", "")
		f.IntVar(&theme, "theme", 0, "")
		f.StringVar(&title, "title", "", "")
		f.StringVar(&caption, "caption", "", "")
		f.BoolVar(&date, "date", true, "")
		f.Float64Var(&scale, "scale", 1, "")
	case "diff":
		f.StringVar(&mode, "mode", "heatmap", "")
		f.IntVar(&threshold, "threshold", 12, "")
		f.Float64Var(&ratio, "ratio", 0.5, "")
		f.Float64Var(&limit, "max-diff-percent", 100, "")
	case "gif":
		f.IntVar(&width, "width", 960, "")
		f.IntVar(&fps, "fps", 15, "")
		f.Float64Var(&start, "start", 0, "")
		f.Float64Var(&end, "end", 0, "")
	}
	writes := slices.Contains([]string{"redact", "cutout", "template", "diff", "gif"}, cmd)
	if writes {
		f.StringVar(&out, "out", "", "")
	}
	var paths []string
	for len(args) > 0 {
		if args[0] == "--" {
			paths = append(paths, args[1:]...)
			break
		}
		if args[0] == "-" || !strings.HasPrefix(args[0], "-") {
			paths = append(paths, args[0])
			args = args[1:]
			continue
		}
		if err := f.Parse(args); err != nil {
			return nil, fmt.Errorf("%w: %v", errArgs, err)
		}
		args = f.Args()
	}
	switch cmd {
	case "help", "version", "status":
		if cmd == "help" && len(paths) == 1 && (paths[0] == "clipboard" || paths[0] == "timeline") {
			usage := "clipboard list | clipboard search TEXT"
			if paths[0] == "timeline" {
				usage = "timeline"
			}
			return fields{"command": paths[0], "usage": usage + " [--since today|Nd] [--type text|url|image|file|screenshot] [--app NAME] [--favorite] [--limit 1..100] [--json]", "access": "Requires desktop and clipboard history access. Screenshots are available in timeline only."}, nil
		}
		if cmd == "help" && slices.Equal(paths, []string{"template"}) {
			return fields{"command": "template", "theme": templateThemeHelp}, nil
		}
		if cmd == "help" && slices.Equal(paths, []string{"record"}) {
			return fields{"command": "record", "audio": recordAudioHelp}, nil
		}
		if len(paths) != 0 {
			return nil, errArgs
		}
		switch cmd {
		case "help":
			return fields{"commands": commands, "record_audio": recordAudioHelp, "template_theme": templateThemeHelp}, nil
		case "status":
			dir, err := os.UserConfigDir()
			if err != nil {
				return nil, err
			}
			var running any
			if runtime.GOOS == "darwin" {
				result, err := exec.CommandContext(ctx, "/usr/bin/lsappinfo", "find", "bundleid=app.snipgo").Output()
				if err == nil {
					running = strings.TrimSpace(string(result)) != ""
				}
			}
			var permission any
			enabled, ready := false, false
			result, err := callDesktop(ctx, "status", nil)
			var failure *Failure
			if err == nil {
				if result, ok := result.(map[string]any); ok {
					permission = result["screen_capture_authorized"]
					enabled = true
					ready = true
					running = true
				}
			} else if errors.As(err, &failure) && failure.Code == "HOST_NOT_RUNNING" {
				enabled = true
			}
			return fields{"version": version, "host_running": running, "socket_path": filepath.Join(dir, "app.snipgo", "agent.sock"), "screen_capture_authorized": permission, "tier1_ready": true, "tier2_ready": ready, "agent_ipc_enabled": enabled}, nil
		}
		return fields{"version": version}, nil
	case "template":
		if list {
			if len(paths) != 0 || out != "" {
				return nil, errArgs
			}
			var entries []fields
			for _, m := range beautify.AllTemplates() {
				studio := beautify.TemplateThemes(m.Kind)
				themes := make([]string, len(studio))
				for i := range themes {
					themes[i] = studio[agentapi.StudioThemeIndex(m.Kind, i)].Name
				}
				entries = append(entries, fields{"kind": beautify.TemplateKindKey(m.Kind), "name": m.Name, "themes": themes})
			}
			return fields{"templates": entries}, nil
		}
	}
	n := 1
	if cmd == "diff" {
		n = 2
	}
	if len(paths) != n || writes && out == "" {
		return nil, errArgs
	}
	if cmd == "gif" {
		if width <= 0 || width > 4096 || fps < 1 || fps > 60 || !(start >= 0 && (end == 0 || end > start)) || math.IsInf(start, 0) || math.IsInf(end, 0) {
			return nil, errArgs
		}
		if _, err := os.Stat(paths[0]); err != nil {
			return nil, err
		}
		if err := export(ctx, paths[0], out, start, end, width, fps); err != nil {
			return nil, err
		}
		info, err := os.Stat(out)
		if err != nil {
			return nil, err
		}
		file, err := os.Open(out)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		size, err := gif.DecodeConfig(file)
		if err != nil {
			return nil, err
		}
		return fields{"out": out, "width": size.Width, "height": size.Height, "bytes": info.Size(), "fps": fps, "over_github_10mb": info.Size() > 10<<20}, nil
	}
	return agentapi.ProcessImage(ctx, paths, agentapi.ImageOptions{Command: cmd, Out: out, Format: format, Style: style, Kind: kind, Padding: padding, Mode: mode, Title: title, Caption: caption, Date: date, Theme: theme, Trim: trim, Threshold: threshold, Ratio: ratio, Limit: limit, Scale: scale})
}

const templateThemeHelp = "--theme 使用 template --list --json 返回的从 0 开始的主题序号。review 保留旧版顺序：0 问题、1 待评审、2 已修复、3 说明。省略 --theme 时使用 0。"

const recordAudioHelp = "默认静音。--window 配合 --system-audio 仅录制目标应用的音频，可能包含该应用其他窗口或标签页的声音。无法确认隔离时，在采集前报错。--rect 配合 --system-audio 录制系统音频。Agent 不可开启麦克风。GIF 无音轨，请使用 MP4 验证声音。"
