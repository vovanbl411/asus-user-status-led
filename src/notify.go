package main

import (
	"context"
	"os/exec"
	"time"
)

const (
	micIcon   = "microphone-sensitivity-high"
	mutedIcon = "microphone-sensitivity-muted"
)

type notification struct {
	icon, title, body string
}

var modeNotifications = map[mode]notification{
	auto: {micIcon, "Automatic mode", "LED follows microphone activity."},
	busy: {micIcon, "Busy mode", "LED forced on."},
	off:  {mutedIcon, "Off mode", "LED disabled."},
}

func (n notification) send(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "busctl", "--user", "--timeout=2s", "call",
		"org.freedesktop.Notifications", "/org/freedesktop/Notifications",
		"org.freedesktop.Notifications", "Notify", "susssasa{sv}i",
		"ASUS User-status LED", "0", n.icon, n.title, n.body, "0", "0", "3000").Run()
}

func notifyCapture(ctx context.Context, on bool) {
	n := notification{mutedIcon, "LED turned off", "Microphone capture session ended."}
	if on {
		n = notification{micIcon, "LED turned on", "Microphone capture session started."}
	}
	n.send(ctx)
}
