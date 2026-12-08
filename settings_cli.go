package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type cliStatus uint8

const (
	cliNotInstalled cliStatus = iota
	cliCheckingPATH
	cliOnPATH
	cliMissingFromPATH
	cliPATHCheckFailed
)

type cliInstallation struct {
	home       string
	executable string
}

func currentCLIInstallation() cliInstallation {
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	return cliInstallation{home: home, executable: exe}
}

func (cli cliInstallation) valid() bool {
	return filepath.IsAbs(cli.home) && filepath.IsAbs(cli.executable)
}

func (cli cliInstallation) link() string {
	return filepath.Join(cli.home, ".local", "bin", "snipgo")
}

func (cli cliInstallation) installed() bool {
	return cli.valid() && cli.matches(cli.link())
}

func (cli cliInstallation) matches(path string) bool {
	found, err := os.Stat(path)
	if err != nil || !found.Mode().IsRegular() || found.Mode().Perm()&0o111 == 0 {
		return false
	}
	exe, err := os.Stat(cli.executable)
	return err == nil && os.SameFile(found, exe)
}

func (cli cliInstallation) install() error {
	if _, err := os.Stat(cli.executable); err != nil {
		return err
	}
	link := cli.link()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	return os.Symlink(cli.executable, link)
}

func (cli cliInstallation) loginPathStatus(ctx context.Context) cliStatus {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return cli.pathStatusInShell(ctx, accountLoginShell(ctx))
}

func accountLoginShell(ctx context.Context) string {
	// Finder launches can lack SHELL. Use the macOS account record for this UID.
	out, err := exec.CommandContext(ctx, "/usr/bin/dscacheutil", "-q", "user", "-a", "uid", strconv.Itoa(os.Getuid())).Output()
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if shell, ok := strings.CutPrefix(line, "shell: "); ok {
			return strings.TrimSpace(shell)
		}
	}
	return ""
}

// Resolve the first executable on the login shell's exported PATH. The fixed
// command reports its working directory and result between NULs, so startup
// messages cannot be mistaken for a path. It never invokes the found binary.
const cliPathCommand = `/bin/sh -c 'path=$(/usr/bin/which snipgo); status=$?; printf "\000snipgo-path\000%s\000%s\000" "$PWD" "$path"; exit "$status"'`

func (cli cliInstallation) pathStatusInShell(ctx context.Context, shell string) cliStatus {
	if !filepath.IsAbs(shell) {
		return cliPATHCheckFailed
	}
	var cmd *exec.Cmd
	switch name := filepath.Base(shell); name {
	case "csh", "tcsh":
		// csh/tcsh require -l to be the only argument. Use login(1)'s
		// leading dash convention so the shell can also take -c.
		cmd = exec.CommandContext(ctx, shell, "-c", cliPathCommand)
		cmd.Args[0] = "-" + name
	default:
		cmd = exec.CommandContext(ctx, shell, "-l", "-c", cliPathCommand)
	}
	cmd.Dir = cli.home
	cmd.Env = append(cmd.Environ(), "SHELL="+shell)
	cmd.WaitDelay = 200 * time.Millisecond // Bound stdout inherited by startup helpers.
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return cliPATHCheckFailed
	}
	_, record, ok := strings.Cut(string(out), "\x00snipgo-path\x00")
	fields := strings.SplitN(record, "\x00", 3)
	if !ok || len(fields) != 3 || !filepath.IsAbs(fields[0]) {
		return cliPATHCheckFailed
	}
	dir, found := fields[0], fields[1]
	if err != nil {
		var exitErr *exec.ExitError
		if found == "" && errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return cliMissingFromPATH
		}
		return cliPATHCheckFailed
	}
	if found == "" {
		return cliPATHCheckFailed
	}
	if !filepath.IsAbs(found) {
		// Keep any ".." after symlinks for the filesystem to resolve.
		found = dir + string(os.PathSeparator) + found
	}
	if cli.matches(found) {
		return cliOnPATH
	}
	return cliMissingFromPATH
}
