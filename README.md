# asus-user-status-led

[Русская версия](README.ru.md)

Control the ASUS User-status LED from your Linux session. In `auto` mode
the LED follows microphone capture sessions. Use `busy` to keep it on or
`off` to keep it off.

Verified hardware: ASUS ExpertBook B5402CBA, ASUS WMI device `0x00040019`.
The kernel must expose `/sys/class/leds/:status` with binary brightness.

## Build

Build from the repository root with Go 1.21 or later. The build uses only
the Go standard library and needs no C compiler.

```bash
go build -o user-status-led ./src
```

## Runtime requirements

- Linux with systemd, udev, and kernel support for the ASUS User-status LED.
  Kernel support is provided separately.
- PipeWire and `pw-dump` for `auto`.
- For desktop notifications, `busctl`, a user D-Bus session, and a
  Freedesktop-compatible notification daemon.

## Installation

After building, run these steps from the account that will control the LED.

1. Create the dedicated group if needed, then add your account to it.

   ```bash
   sudo groupadd --system user-status-led    # skip if the group already exists
   sudo usermod -aG user-status-led "$USER"
   ```

2. Install the udev rule and apply it to the LED. The rule gives the group
   write access only to the ASUS brightness attribute.

   ```bash
   sudo install -m 644 udev/70-asus-user-status-led.rules /etc/udev/rules.d/
   sudo udevadm control --reload
   sudo udevadm trigger --action=add /sys/class/leds/:status
   ```

3. Log out and back in so the user service can use the new group
   membership. Then install the executable and start the user service.

   ```bash
   install -Dm755 user-status-led ~/.local/bin/user-status-led
   install -Dm644 systemd/user-status-led.service ~/.config/systemd/user/user-status-led.service
   systemctl --user daemon-reload
   systemctl --user enable --now user-status-led.service
   ```

If the service was running before installation, restart it with
`systemctl --user restart user-status-led.service` to use the new executable.

## CLI usage

| Command | Effect |
| --- | --- |
| `user-status-led status` | Print the selected mode. |
| `user-status-led set auto` | Follow microphone capture sessions. |
| `user-status-led set busy` | Keep the LED on. |
| `user-status-led set off` | Keep the LED off. |
| `user-status-led cycle` | Advance through `auto → busy → off → auto`. |

The default mode is `auto`. `set` and `cycle` save the selected mode and
restart the user service. The LED may briefly turn off during restart.
In `auto`, the LED stays on during application-level mute if microphone
capture continues. Output-monitor capture, such as Noctalia Spectrum,
and sources classified as `Audio/Source/Virtual` do not trigger it.

## Optional Fn+1 shortcut

On the verified laptop, Fn+1 is exposed as `XF86Display`. Add the
binding from the example to your existing configuration. Check whether
`XF86Display` is already bound before adding it.

- [Niri](examples/niri/user-status-led.kdl) — verified on the laptop.
- [Hyprland](examples/hyprland/user-status-led.lua) — Lua configuration example, checked offline.
- [Umbriel](examples/umbriel/user-status-led.toml) — TOML configuration example, checked offline.

Each binding runs `~/.local/bin/user-status-led cycle` once per press.
The CLI also works directly from a terminal.

## Desktop notifications

After a successful restart, `set` and `cycle` try to show the selected
mode, even if brightness stays the same. The restart result does not
confirm the physical LED state. In `auto`, notifications report
successful LED transitions during capture monitoring. Startup, shutdown,
and `status` are silent. Notification delivery is best effort and
optional for LED operation.

See [Architecture](ARCHITECTURE.md) for how mode selection, PipeWire,
and LED permissions fit together.
