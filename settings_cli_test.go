package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/Lumiaqian/mygo-ui-sdk/uitest"
	"github.com/egoist/mygo/ui"

	"snipgo/locales"
)

func testCLIInstallation(t *testing.T) cliInstallation {
	t.Helper()
	home := t.TempDir()
	exe := filepath.Join(home, "Snip Go's binary")
	if err := os.WriteFile(exe, []byte("test executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	return cliInstallation{home: home, executable: exe}
}

func TestCLIInstallationChecksLinkTarget(t *testing.T) {
	cli := testCLIInstallation(t)
	if cli.installed() {
		t.Fatal("missing link reported installed")
	}
	if err := os.MkdirAll(filepath.Dir(cli.link()), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, target string
		installed    bool
	}{
		{"relative", "../../" + filepath.Base(cli.executable), true},
		{"dangling", "../../missing", false},
		{"other executable", "/bin/sh", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.Symlink(tc.target, cli.link()); err != nil {
				t.Fatal(err)
			}
			defer os.Remove(cli.link())
			if got := cli.installed(); got != tc.installed {
				t.Fatalf("installed = %v, want %v", got, tc.installed)
			}
			if err := cli.install(); err == nil {
				t.Fatal("install overwrote an existing link")
			}
			if target, err := os.Readlink(cli.link()); err != nil || target != tc.target {
				t.Fatalf("link = %q, %v, want %q", target, err, tc.target)
			}
		})
	}
}

func TestCLIPathUsesLoginShell(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("tests the macOS shell and PATH lookup")
	}
	cli := testCLIInstallation(t)
	if err := cli.install(); err != nil {
		t.Fatal(err)
	}
	// Model a Finder-launch environment and only write startup files under
	// the fixture home. Each profile supplies its own PATH.
	t.Setenv("HOME", cli.home)
	t.Setenv("ZDOTDIR", cli.home)
	t.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin")
	t.Setenv("SHELL", "/bin/false")

	for dir, target := range map[string]string{"alternate bins": cli.link(), "shadow": "/bin/sh"} {
		path := filepath.Join(cli.home, dir)
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(path, "snipgo")); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, shell, profile, script string
		want                         cliStatus
	}{
		{"visible", "/bin/zsh", ".zprofile", "echo starting; export PATH=\"$HOME/.local/bin:$PATH\"", cliOnPATH},
		{"alternate relative path", "/bin/zsh", ".zprofile", "cd 'alternate bins'; export PATH=.:/usr/bin:/bin", cliOnPATH},
		{"missing", "/bin/zsh", ".zprofile", "export PATH=/usr/bin:/bin", cliMissingFromPATH},
		{"shadowed", "/bin/zsh", ".zprofile", "export PATH=\"$HOME/shadow:$HOME/.local/bin:/usr/bin:/bin\"", cliMissingFromPATH},
		{"startup exits with failure", "/bin/zsh", ".zprofile", "echo starting; exit 1", cliPATHCheckFailed},
		{"startup exits without a result", "/bin/zsh", ".zprofile", "echo starting; exit 0", cliPATHCheckFailed},
		{"bash", "/bin/bash", ".bash_profile", "export PATH=\"$HOME/.local/bin:$PATH\"", cliOnPATH},
		{"tcsh", "/bin/tcsh", ".login", "setenv PATH \"$HOME/.local/bin:${PATH}\"", cliOnPATH},
		{"missing shell", cli.executable + "-missing", ".zprofile", "", cliPATHCheckFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(cli.home, tc.profile), []byte(tc.script+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if got := cli.pathStatusInShell(ctx, tc.shell); got != tc.want {
				t.Errorf("path status = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("startup times out", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(cli.home, ".zprofile"), []byte("exec /bin/sleep 30\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		if got := cli.pathStatusInShell(ctx, "/bin/zsh"); got != cliPATHCheckFailed || ctx.Err() != context.DeadlineExceeded {
			t.Fatalf("path status = %v, context = %v, want failed probe after deadline", got, ctx.Err())
		}
	})
}

func TestCommandLineSettingStates(t *testing.T) {
	for _, lang := range []struct {
		tag, install, installed, absent, checking, available, missing, failed string
	}{
		{
			tag: "zh-Hans", install: "安装命令行工具", installed: "已安装", absent: "未安装",
			checking: "正在检查登录 shell 的 PATH…", available: "登录 shell 可通过 PATH 找到 snipgo。",
			missing: "登录 shell 的 PATH 未指向此 SnipGo。请将 ~/.local/bin 加入 PATH，并排在其他同名命令所在目录之前。",
			failed:  "无法检查登录 shell 的 PATH。",
		},
		{
			tag: "en", install: "Install CLI", installed: "Installed", absent: "Not installed",
			checking: "Checking the login shell’s PATH…", available: "The login shell can find snipgo on PATH.",
			missing: "The login shell’s PATH doesn’t resolve to this SnipGo. Put ~/.local/bin before any other snipgo.",
			failed:  "Couldn’t check the login shell’s PATH.",
		},
	} {
		t.Run(lang.tag, func(t *testing.T) {
			useTestLocale(t, lang.tag)
			sw := settingsWindow{cli: testCLIInstallation(t)}
			clicks := 0
			tt := ui.NewTesterWith(func() {
				withAppTheme(func() {
					tahoe.SettingsSection(locales.CommandLineAndAgent(), func() {
						paintCommandLineSetting(sw.cliStatus.Get, func() {
							clicks++
							sw.installCLI()
						})
					})
				})
			}, settingsMinW, 220, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 1.5, ReduceMotion: true}})
			tt.SetLocale(lang.tag)
			t.Cleanup(func() { tt.SetLocale("") })

			status := func(want string) {
				t.Helper()
				if info, ok := tt.AccessByRole(ui.RoleStatus, want); !ok || info.Offscreen || info.Bounds.H == 0 {
					t.Fatalf("status %q not visible, found %+v", want, tt.Texts())
				}
			}
			installedButton := func() ui.AccessInfo {
				t.Helper()
				info, ok := tt.AccessByRole(ui.RoleButton, lang.installed)
				if !ok || !info.Disabled || info.Offscreen {
					t.Fatalf("installed button = %+v, want visible disabled button", info)
				}
				if _, ok := tt.AccessByRole(ui.RoleButton, lang.install); ok {
					t.Fatal("install action still exposed after installation")
				}
				return info
			}
			uitest.AssertAgentReady(t, tt, uitest.AuditOptions{
				RequiredInteractive: []string{lang.install}, RequiredLabels: []string{lang.absent}, RequireFocusable: true,
			})
			status(lang.absent)
			if err := tt.Click(lang.install); err != nil {
				t.Fatal(err)
			}
			if !sw.cli.installed() || clicks != 1 {
				t.Fatalf("clicks=%d, installed=%v after install", clicks, sw.cli.installed())
			}
			tt.Frame()
			status(lang.checking)
			tt.ClickAt(installedButton().Bounds.Center())
			tt.Key(0, ui.KeyTab)
			tt.Key(0, ui.KeySpace)
			if clicks != 1 {
				t.Fatalf("disabled button triggered installation again, clicks=%d", clicks)
			}
			for _, state := range []struct {
				status cliStatus
				text   string
			}{
				{cliOnPATH, lang.available},
				{cliMissingFromPATH, lang.missing},
				{cliPATHCheckFailed, lang.failed},
			} {
				sw.cliStatus.Set(state.status)
				tt.Frame()
				status(state.text)
				installedButton()
			}
			opts := uitest.AuditOptions{
				RequiredLabels: []string{lang.installed, lang.failed}, RequireFocusable: true,
			}
			uitest.AssertAgentReady(t, tt, opts)
			uitest.AssertThemeParity(t, tt, opts)
			uitest.AssertDirectionParity(t, tt, opts)
		})
	}
}
