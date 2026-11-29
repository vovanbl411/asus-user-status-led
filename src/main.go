package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	prog    = "user-status-led"
	service = "user-status-led.service"
)

type mode string

const (
	auto mode = "auto"
	busy mode = "busy"
	off  mode = "off"
)

func (m mode) valid() bool {
	return m == auto || m == busy || m == off
}

func (m mode) next() mode {
	switch m {
	case auto:
		return busy
	case busy:
		return off
	default:
		return auto
	}
}

func modePath() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := homeDir()
		if err != nil {
			return "", fmt.Errorf("locate state directory: %w", err)
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, prog, "mode"), nil
}

func homeDir() (string, error) {
	if home, ok := os.LookupEnv("HOME"); ok {
		return home + "/", nil
	}
	// A login session supplies HOME. For local accounts outside a session,
	// resolve the UID without introducing a libc or external command dependency.
	accounts, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return "", err
	}
	uid := strconv.Itoa(os.Getuid())
	for _, line := range strings.Split(string(accounts), "\n") {
		fields := strings.SplitN(line, ":", 7)
		if len(fields) == 7 && fields[2] == uid && fields[5] != "" {
			return fields[5], nil
		}
	}
	return "", fmt.Errorf("HOME is unset and UID %s has no local home directory", uid)
}

func readMode(path string) (mode, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return auto, nil
	}
	if err != nil {
		return "", err
	}
	m := mode(strings.TrimSpace(string(data)))
	if !m.valid() {
		return "", fmt.Errorf("invalid mode %q in %s; expected one of: auto, busy, off", m, path)
	}
	return m, nil
}

func writeMode(path string, m mode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0777); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".mode.*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())

	_, err = f.WriteString(string(m) + "\n")
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func selectMode(path string, m mode) error {
	if err := writeMode(path, m); err != nil {
		return fmt.Errorf("save mode: %w", err)
	}
	cmd := exec.Command("systemctl", "--user", "restart", service)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("systemctl --user restart %s failed: %w; the persisted mode will be applied on the next successful service start", service, err)
	}
	modeNotifications[m].send(context.Background())
	return nil
}

const usage = `Usage: user-status-led {status,set,cycle,daemon} ...

Control the ASUS User-status LED.

  status               print the selected mode
  set {auto,busy,off}   select a mode and apply it
  cycle                advance to the next mode (auto -> busy -> off -> auto)
  daemon               run the daemon (used by the systemd user service)

  -h, --help           show help
`

func help(arg string) bool {
	return arg == "-h" || arg == "--help"
}

func run(args []string, brightness string) int {
	m, done, code := parse(args)
	if done {
		return code
	}
	err := runCommand(args[0], m, brightness)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", prog, err)
		return 1
	}
	return 0
}

func parse(args []string) (mode, bool, int) {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return "", true, 2
	}
	if help(args[0]) {
		fmt.Print(usage)
		return "", true, 0
	}

	command, rest := args[0], args[1:]
	var pattern string
	switch command {
	case "status", "cycle", "daemon":
		pattern = command
	case "set":
		pattern = "set {auto,busy,off}"
	default:
		fmt.Fprintf(os.Stderr, "%s: unknown command %q\n%s", prog, command, usage)
		return "", true, 2
	}
	for _, arg := range rest {
		if arg == "--" {
			break
		}
		if help(arg) {
			fmt.Printf("Usage: %s %s\n", prog, pattern)
			return "", true, 0
		}
	}

	switch {
	case command == "set":
		if len(rest) > 0 && rest[0] == "--" {
			rest = rest[1:]
		}
		if len(rest) == 1 && mode(rest[0]).valid() {
			return mode(rest[0]), false, 0
		}
	case len(rest) == 0:
		return "", false, 0
	}
	fmt.Fprintf(os.Stderr, "Usage: %s %s\n%s: invalid arguments for %s\n", prog, pattern, prog, command)
	return "", true, 2
}

func runCommand(command string, m mode, brightness string) error {
	path, err := modePath()
	if err != nil {
		return err
	}
	if command == "set" {
		return selectMode(path, m)
	}
	if command == "daemon" {
		return runDaemon(path, brightness)
	}
	current, err := readMode(path)
	if err != nil {
		return err
	}
	if command == "cycle" {
		return selectMode(path, current.next())
	}
	fmt.Println(current)
	return nil
}

func main() {
	os.Exit(run(os.Args[1:], ledBrightness))
}
