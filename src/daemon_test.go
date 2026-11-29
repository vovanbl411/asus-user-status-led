package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDaemonMonitorErrors(t *testing.T) {
	for _, test := range []struct {
		name, action, want string
	}{
		{"unexpected EOF", "exit 7", "exited unexpectedly"},
		{"malformed JSON", "printf '%s' '[}]'; exec /bin/sleep 60", "cannot parse"},
		{"truncated JSON", "printf '%s' '[{'; exit 0", "unexpected EOF"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t)
			f.script("pw-dump", `if [ "${1:-}" = --monitor ]; then
    printf '%s\n' "$$" > "$FIXTURE/monitor.pid"
    `+test.action+`
fi
printf '%s' '`+captureGraph+`'`)
			f.script("busctl", `printf 'unexpected notification\n' >> "$FIXTURE/trace"`)
			if got := f.invoke(1, "daemon"); !strings.Contains(got, test.want) {
				t.Fatal(got)
			}
			if got := contents(t, f.led); got != "0" {
				t.Fatal(got)
			}
			absent(t, f.trace)
			assertReaped(t, filepath.Join(f.dir, "monitor.pid"))
		})
	}
}

func TestFailedRuntimeWriteIsSilent(t *testing.T) {
	f := newFixture(t)
	f.script("pw-dump", `if [ "${1:-}" = --monitor ]; then
    printf '%s\n' "$$" > "$FIXTURE/monitor.pid"
    printf '%s' '[{"type":"PipeWire:Interface:Node"}]'
    exec /bin/sleep 60
fi
if [ -f "$FIXTURE/first" ]; then
    /bin/mv "$FIXTURE/brightness" "$FIXTURE/old-brightness"
    /bin/mkdir "$FIXTURE/brightness"
    printf '%s' '`+captureGraph+`'
else
    : > "$FIXTURE/first"
    printf '%s' '[]'
fi`)
	f.script("busctl", `printf 'unexpected notification\n' >> "$FIXTURE/trace"`)
	if got := f.invoke(1, "daemon"); !strings.Contains(got, "cannot write") {
		t.Fatal(got)
	}
	absent(t, f.trace)
	assertReaped(t, filepath.Join(f.dir, "monitor.pid"))
}

func TestSignalsInManualModes(t *testing.T) {
	for _, test := range []struct {
		mode, initial, applied string
		signal                 syscall.Signal
	}{
		{"busy", "0\n", "1", syscall.SIGINT},
		{"off", "1\n", "0", syscall.SIGTERM},
	} {
		t.Run(test.mode, func(t *testing.T) {
			f := newFixture(t)
			if err := os.Mkdir(filepath.Dir(f.mode), 0700); err != nil {
				t.Fatal(err)
			}
			f.write(f.mode, test.mode+"\n")
			f.write(f.led, test.initial)
			f.script("pw-dump", `printf 'unexpected PipeWire\n' >> "$FIXTURE/trace"`)
			f.script("busctl", `printf 'unexpected notification\n' >> "$FIXTURE/trace"`)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			cmd := f.command(ctx, "daemon")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { cancel(); _ = cmd.Wait() }()
			waitFor(t, f.led, test.applied)
			if err := cmd.Process.Signal(test.signal); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
			if got := contents(t, f.led); got != "0" {
				t.Fatal(got)
			}
			absent(t, f.trace)
		})
	}
}

func TestSignalDuringPipeWireAndNotification(t *testing.T) {
	for _, stage := range []string{"initial snapshot", "runtime snapshot", "notification"} {
		t.Run(stage, func(t *testing.T) {
			f := newFixture(t)
			t.Setenv("BLOCK_AT", stage)
			f.write(f.led, "1\n")
			f.script("pw-dump", `if [ "${1:-}" = --monitor ]; then
    printf '%s\n' "$$" > "$FIXTURE/monitor.pid"
    printf '%s' '[{"type":"PipeWire:Interface:Node"}]'
    exec /bin/sleep 60
fi
if [ "$BLOCK_AT" = "initial snapshot" ] || { [ "$BLOCK_AT" = "runtime snapshot" ] && [ -f "$FIXTURE/initial" ]; }; then
    printf '%s\n' "$$" > "$FIXTURE/blocked.pid"
    exec /bin/sleep 60
fi
if [ -f "$FIXTURE/initial" ]; then
    printf '%s' '[]'
else
    : > "$FIXTURE/initial"
    printf '%s' '`+captureGraph+`'
fi`)
			f.script("busctl", `printf '%s\n' "$$" > "$FIXTURE/blocked.pid"
exec /bin/sleep 60`)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			cmd := f.command(ctx, "daemon")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { cancel(); _ = cmd.Wait() }()
			pidfile := filepath.Join(f.dir, "blocked.pid")
			waitFor(t, pidfile, "")
			start := time.Now()
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Fatalf("shutdown took %v", elapsed)
			}
			if got := contents(t, f.led); got != "0" {
				t.Fatal(got)
			}
			assertReaped(t, pidfile)
			if stage != "initial snapshot" {
				assertReaped(t, filepath.Join(f.dir, "monitor.pid"))
			}
		})
	}
}

func TestDaemonRuntimeTransitions(t *testing.T) {
	f := newFixture(t)
	f.script("pw-dump", `if [ "${1:-}" = --monitor ]; then
    [ "$*" = "--monitor --no-colors" ]
    printf '%s\n' "$$" > "$FIXTURE/monitor.pid"
    printf '%s' '[{"type":"PipeWire:Interface:Client","id":99}][{"id":99,"info":null}]'
    printf '%s' '[{"type":"PipeWire:Interface:Node"}][{"id":3,"info":null}]'
    printf '%s' '[{"id":4,"info":null}][{"type":"PipeWire:Interface:Link"}]'
    exec /bin/sleep 60
fi
n=0
if [ -f "$FIXTURE/count" ]; then read -r n < "$FIXTURE/count"; fi
n=$((n + 1))
printf '%s\n' "$n" > "$FIXTURE/count"
case "$n" in
    1|4) printf '%s' '`+captureGraph+`' ;;
    2) printf '%s' '`+strings.Replace(captureGraph, `"id":3`, `"id":4`, 1)+`' ;;
    3) printf '%s' '[]' ;;
    *) exit 42 ;;
esac`)
	f.script("busctl", `read -r led < "$FIXTURE/brightness" || :
printf '%s:%s:%s:%s\n' "$led" "${11}" "${12}" "${13}" >> "$FIXTURE/trace"
exit 42`)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := f.command(ctx, "daemon")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	want := []string{
		"0:" + mutedIcon + ":LED turned off:Microphone capture session ended.",
		"1:" + micIcon + ":LED turned on:Microphone capture session started.",
	}
	waitFor(t, f.trace, strings.Join(want, "\n")+"\n")
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if got := contents(t, filepath.Join(f.dir, "count")); got != "4\n" {
		t.Fatal(got)
	}
	if got := contents(t, f.trace); got != strings.Join(want, "\n")+"\n" {
		t.Fatal(got)
	}
	if got := contents(t, f.led); got != "0" {
		t.Fatal(got)
	}
	assertReaped(t, filepath.Join(f.dir, "monitor.pid"))
}

func TestMonitorForcesCleanupAfterTimeout(t *testing.T) {
	f := newFixture(t)
	f.script("pw-dump", `if [ "${1:-}" = --monitor ]; then
    trap '' TERM
    printf '%s\n' "$$" > "$FIXTURE/monitor.pid"
    exec /bin/sleep 60
fi
printf '%s' '`+captureGraph+`'`)
	ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
	defer cancel()
	cmd := f.command(ctx, "daemon")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	pidfile := filepath.Join(f.dir, "monitor.pid")
	waitFor(t, pidfile, "")
	start := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 10*time.Second || elapsed > 13*time.Second {
		t.Fatalf("forced cleanup took %v", elapsed)
	}
	if got := contents(t, f.led); got != "0" {
		t.Fatal(got)
	}
	assertReaped(t, pidfile)
}
