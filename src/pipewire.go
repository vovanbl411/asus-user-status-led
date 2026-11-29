package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	pwNode = "PipeWire:Interface:Node"
	pwLink = "PipeWire:Interface:Link"
)

type pwObject struct {
	ID   *uint32         `json:"id"`
	Type string          `json:"type"`
	Info json.RawMessage `json:"info"`
}

type pwInfo struct {
	State  string  `json:"state"`
	Output *uint32 `json:"output-node-id"`
	Input  *uint32 `json:"input-node-id"`
	Props  struct {
		MediaClass string `json:"media.class"`
	} `json:"props"`
}

func pwObjects(raw json.RawMessage, allowSingle bool) ([]pwObject, error) {
	raw = bytes.TrimSpace(raw)
	var values []json.RawMessage
	switch {
	case len(raw) > 0 && raw[0] == '[':
		if err := json.Unmarshal(raw, &values); err != nil {
			return nil, err
		}
	case allowSingle && len(raw) > 0 && raw[0] == '{':
		values = []json.RawMessage{raw}
	default:
		return nil, errors.New("expected a PipeWire object array")
	}

	objects := make([]pwObject, 0, len(values))
	for _, value := range values {
		if value[0] != '{' {
			continue
		}
		var obj pwObject
		if err := json.Unmarshal(value, &obj); err != nil {
			return nil, err
		}
		objects = append(objects, obj)
	}
	return objects, nil
}

func evaluateAuto(objects []pwObject) (bool, map[uint32]struct{}, error) {
	known := make(map[uint32]struct{})
	sources := make(map[uint32]struct{})
	inputs := make(map[uint32]struct{})
	var links []pwInfo
	for _, obj := range objects {
		if obj.Type != pwNode && obj.Type != pwLink {
			continue
		}
		if obj.ID != nil {
			known[*obj.ID] = struct{}{}
		}
		if len(obj.Info) == 0 || obj.Info[0] != '{' {
			continue
		}
		var info pwInfo
		if err := json.Unmarshal(obj.Info, &info); err != nil {
			return false, nil, err
		}
		switch {
		case obj.Type == pwLink:
			if info.State == "active" && info.Output != nil && info.Input != nil {
				links = append(links, info)
			}
		case obj.ID == nil:
			continue
		case info.Props.MediaClass == "Audio/Source":
			sources[*obj.ID] = struct{}{}
		case info.Props.MediaClass == "Stream/Input/Audio" && info.State == "running":
			inputs[*obj.ID] = struct{}{}
		}
	}
	for _, link := range links {
		_, source := sources[*link.Output]
		_, input := inputs[*link.Input]
		if source && input {
			return true, known, nil
		}
	}
	return false, known, nil
}

func relevantEvent(objects []pwObject, known map[uint32]struct{}) bool {
	for _, obj := range objects {
		if obj.Type == pwNode || obj.Type == pwLink {
			return true
		}
		if obj.Type == "" && obj.ID != nil && string(obj.Info) == "null" {
			if _, ok := known[*obj.ID]; ok {
				return true
			}
		}
	}
	return false
}

func snapshot(ctx context.Context) (bool, map[uint32]struct{}, error) {
	cmd := exec.CommandContext(ctx, "pw-dump")
	// Bound the wait even if a descendant inherits the output pipe.
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if detail := strings.TrimSpace(string(exit.Stderr)); detail != "" {
				return false, nil, fmt.Errorf("pw-dump failed: %s", detail)
			}
		}
		return false, nil, fmt.Errorf("pw-dump failed: %w", err)
	}
	objects, err := pwObjects(data, false)
	if err != nil {
		return false, nil, fmt.Errorf("cannot parse pw-dump output: %w", err)
	}
	on, known, err := evaluateAuto(objects)
	if err != nil {
		return false, nil, fmt.Errorf("cannot parse pw-dump output: %w", err)
	}
	return on, known, nil
}

func watchPipeWire(ctx context.Context, l *led) error {
	on, known, err := snapshot(ctx)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	if err := l.write(on); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Own the pipe so cancellation can interrupt Decode even before Wait.
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	cmd := exec.CommandContext(ctx, "pw-dump", "--monitor", "--no-colors")
	cmd.Stdout, cmd.Stderr = writer, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second
	err = cmd.Start()
	writer.Close()
	if err != nil {
		return fmt.Errorf("cannot start pw-dump monitor: %w", err)
	}
	stopRead := context.AfterFunc(ctx, func() { reader.Close() })
	defer func() {
		cancel()
		stopRead()
		_ = cmd.Wait()
	}()

	decoder := json.NewDecoder(reader)
	for ctx.Err() == nil {
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			if errors.Is(err, io.EOF) {
				return errors.New("pw-dump --monitor exited unexpectedly (end of output)")
			}
			return fmt.Errorf("cannot parse pw-dump --monitor output: %w", err)
		}
		objects, err := pwObjects(raw, true)
		if err != nil {
			return fmt.Errorf("cannot parse pw-dump --monitor output: %w", err)
		}
		if !relevantEvent(objects, known) {
			continue
		}
		on, known, err = snapshot(ctx)
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			break
		}
		previous := l.applied
		if err := l.write(on); err != nil {
			return err
		}
		if l.applied != previous {
			notifyCapture(ctx, on)
		}
	}
	return nil
}
