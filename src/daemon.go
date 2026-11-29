package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
)

const ledBrightness = "/sys/class/leds/:status/brightness"

type led struct {
	path    string
	applied int
}

func openLED(path string) (*led, error) {
	// Validate write access even if the initial brightness needs no change.
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s for writing: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	l := &led{path: path, applied: -1}
	if value, err := os.ReadFile(path); err == nil {
		if brightness, err := strconv.Atoi(strings.TrimSpace(string(value))); err == nil {
			l.applied = brightness
		}
	}
	return l, nil
}

func (l *led) write(on bool) error {
	value, data := 0, "0"
	if on {
		value, data = 1, "1"
	}
	if l.applied == value {
		return nil
	}
	if err := os.WriteFile(l.path, []byte(data), 0666); err != nil {
		return fmt.Errorf("cannot write %s: %w", l.path, err)
	}
	l.applied = value
	return nil
}

func runDaemon(path, brightness string) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	err := daemon(ctx, path, brightness)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func daemon(ctx context.Context, path, brightness string) error {
	m, err := readMode(path)
	if err != nil {
		return err
	}
	l, err := openLED(brightness)
	if err != nil {
		return err
	}
	defer func() {
		if err := l.write(false); err != nil {
			fmt.Fprintf(os.Stderr, "%s: warning: could not turn LED off: %v\n", prog, err)
		}
	}()

	if ctx.Err() != nil {
		return nil
	}
	if m == auto {
		return watchPipeWire(ctx, l)
	}
	if err := l.write(m == busy); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}
