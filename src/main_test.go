package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Only the test binary can run against a substitute brightness file.
func TestMain(m *testing.M) {
	if len(os.Args) >= 3 && os.Args[2] == "--" {
		os.Exit(run(os.Args[3:], os.Args[1]))
	}
	os.Exit(m.Run())
}

type fixture struct {
	t                     *testing.T
	dir, mode, led, trace string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	dir := t.TempDir()
	f := fixture{t: t, dir: dir,
		mode:  filepath.Join(dir, prog, "mode"),
		led:   filepath.Join(dir, "brightness"),
		trace: filepath.Join(dir, "trace"),
	}
	t.Setenv("PATH", dir)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("FIXTURE", dir)
	f.write(f.led, "0\n")
	return f
}

func (f fixture) write(path, data string) {
	f.t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) script(name, body string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte("#!/bin/sh\nset -eu\n"+body+"\n"), 0700); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) command(ctx context.Context, args ...string) *exec.Cmd {
	f.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		f.t.Fatal(err)
	}
	return exec.CommandContext(ctx, exe, append([]string{f.led, "--"}, args...)...)
}

func (f fixture) invoke(code int, args ...string) string {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	out, err := f.command(ctx, args...).CombinedOutput()
	var exit *exec.ExitError
	if (code == 0 && err != nil) || (code != 0 && (!errors.As(err, &exit) || exit.ExitCode() != code)) {
		f.t.Fatalf("%v: want exit %d, got %v\n%s", args, code, err, out)
	}
	return string(out)
}

func contents(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %s to be absent, stat error = %v", path, err)
	}
}

func TestCLIStateAndNotificationOrdering(t *testing.T) {
	f := newFixture(t)
	if got := f.invoke(0, "status"); got != "auto\n" {
		t.Fatal(got)
	}
	f.invoke(0, "--help")
	for _, cmd := range []string{"status", "set", "cycle", "daemon"} {
		f.invoke(0, cmd, "--help")
	}
	f.invoke(2)
	f.invoke(2, "invalid")
	f.invoke(2, "set")
	f.invoke(2, "set", "invalid")
	f.invoke(2, "status", "extra")
	absent(t, f.mode)
	t.Setenv("XDG_STATE_HOME", "")
	if got := f.invoke(0, "status"); got != "auto\n" {
		t.Fatal(got)
	}
	fallback := filepath.Join(f.dir, ".local", "state", prog, "mode")
	if err := os.MkdirAll(filepath.Dir(fallback), 0700); err != nil {
		t.Fatal(err)
	}
	f.write(fallback, "off\n")
	if got := f.invoke(0, "status"); got != "off\n" {
		t.Fatal(got)
	}
	t.Setenv("XDG_STATE_HOME", f.dir)

	f.script("systemctl", `read -r mode < "$FIXTURE/user-status-led/mode"
printf 'restart:%s:%s\n' "$*" "$mode" >> "$FIXTURE/trace"`)
	f.script("busctl", `read -r mode < "$FIXTURE/user-status-led/mode"
printf 'notify:%s\n' "$mode" >> "$FIXTURE/trace"
printf '%s\n' "$@" > "$FIXTURE/notify-args"`)
	f.invoke(0, "set", "busy")
	info, err := os.Stat(f.mode)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("mode file: %v, %v", info, err)
	}
	if got := contents(t, f.mode); got != "busy\n" {
		t.Fatal(got)
	}
	wantArgs := []string{"--user", "--timeout=2s", "call", "org.freedesktop.Notifications",
		"/org/freedesktop/Notifications", "org.freedesktop.Notifications", "Notify", "susssasa{sv}i",
		"ASUS User-status LED", "0", micIcon, "Busy mode", "LED forced on.", "0", "0", "3000"}
	if got := contents(t, filepath.Join(f.dir, "notify-args")); got != strings.Join(wantArgs, "\n")+"\n" {
		t.Fatalf("notification arguments: %s", got)
	}

	// An already-open descriptor keeps seeing the old file after replacement.
	old, err := os.Open(f.mode)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	for _, want := range []string{"off\n", "auto\n", "busy\n"} {
		f.invoke(0, "cycle")
		if got := f.invoke(0, "status"); got != want {
			t.Fatalf("want %q, got %q", want, got)
		}
	}
	if oldInfo, err := old.Stat(); err != nil || os.SameFile(oldInfo, mustStat(t, f.mode)) {
		t.Fatalf("mode was not atomically replaced: %v", err)
	}
	trace := contents(t, f.trace)
	const restart = "restart:--user restart user-status-led.service:"
	if want := restart + "busy\nnotify:busy\n" + restart + "off\nnotify:off\n" +
		restart + "auto\nnotify:auto\n" + restart + "busy\nnotify:busy\n"; trace != want {
		t.Fatalf("command order:\n%s", trace)
	}

	// Same format and surrounding whitespace accepted by the Python reader.
	f.write(f.mode, " \t off\r\n")
	if got := f.invoke(0, "status"); got != "off\n" {
		t.Fatal(got)
	}
	f.write(f.mode, "invalid\n")
	for _, cmd := range []string{"status", "cycle", "daemon"} {
		if got := f.invoke(1, cmd); !strings.Contains(got, "invalid mode") {
			t.Fatal(got)
		}
	}
	f.script("systemctl", "exit 17")
	if got := f.invoke(1, "set", "auto"); !strings.Contains(got, "exit status 17") {
		t.Fatal(got)
	}
	if got := contents(t, f.mode); got != "auto\n" {
		t.Fatal(got)
	}
	if err := os.Remove(f.mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.mode, 0700); err != nil {
		t.Fatal(err)
	}
	f.script("systemctl", `printf 'unexpected restart\n' >> "$FIXTURE/trace"`)
	if got := f.invoke(1, "set", "busy"); !strings.Contains(got, "save mode") {
		t.Fatal(got)
	}
	if got := contents(t, f.trace); got != trace {
		t.Fatal(got)
	}
	entries, err := os.ReadDir(filepath.Dir(f.mode))
	if err != nil || len(entries) != 1 || entries[0].Name() != "mode" {
		t.Fatalf("unexpected state directory entries: %v, %v", entries, err)
	}
}

func mustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestLEDWrites(t *testing.T) {
	f := newFixture(t)
	l, err := openLED(f.led)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.write(false); err != nil || contents(t, f.led) != "0\n" {
		t.Fatalf("initial redundant write: %v", err)
	}
	if err := l.write(true); err != nil || l.applied != 1 || contents(t, f.led) != "1" {
		t.Fatalf("set brightness: %v", err)
	}
	if err := os.Remove(f.led); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.led, 0700); err != nil {
		t.Fatal(err)
	}
	if err := l.write(false); err == nil || l.applied != 1 {
		t.Fatalf("failed LED write: applied=%d, error=%v", l.applied, err)
	}
	if _, err := openLED(f.led); err == nil {
		t.Fatal("write probe accepted a directory")
	}
}

func waitFor(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil && (want == "" || string(data) == want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s (want %q)", path, want)
}

func assertReaped(t *testing.T, pidfile string) {
	t.Helper()
	pid, err := strconv.Atoi(strings.TrimSpace(contents(t, pidfile)))
	if err != nil || pid < 2 {
		t.Fatalf("invalid child PID: %d, %v", pid, err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("child %d still present: %v", pid, err)
	}
}

func TestNotificationFailures(t *testing.T) {
	f := newFixture(t)
	f.script("systemctl", "exit 0")
	f.invoke(0, "set", "busy") // busctl missing
	f.script("busctl", "exit 42")
	f.invoke(0, "set", "off")
	f.script("busctl", `printf '%s\n' "$$" > "$FIXTURE/notify.pid"
exec /bin/sleep 60`)
	start := time.Now()
	f.invoke(0, "set", "auto")
	if elapsed := time.Since(start); elapsed < 3*time.Second || elapsed > 6*time.Second {
		t.Fatalf("notification timeout took %v", elapsed)
	}
	assertReaped(t, filepath.Join(f.dir, "notify.pid"))
}
