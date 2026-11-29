# asus-user-status-led — architecture

[Русская версия](ARCHITECTURE.ru.md)

## Components

One Go executable provides the CLI and daemon. The CLI reads and changes
the selected mode. The unprivileged daemon applies LED policy, and systemd
manages it as a user service.
PipeWire supplies the capture topology. A narrow udev rule grants the
daemon access to the LED. The kernel and firmware provide the hardware
interface and key event outside this project.

## Build and installation

Build from the repository root with Go 1.21 or later.

```bash
go build -o user-status-led ./src
```

The build uses only the Go standard library and needs no C compiler.
At runtime, systemd manages the user service, udev sets LED permissions,
and `auto` uses PipeWire and `pw-dump`. Desktop notifications use
`busctl`, the user D-Bus session, and a Freedesktop-compatible notification
daemon. The [installation instructions](README.md#installation) cover
the executable, service, and udev rule.

## Modes and persistence

| Mode | LED policy |
| --- | --- |
| `auto` | Follow microphone capture sessions. |
| `busy` | Force the LED on. |
| `off` | Force the LED off. |

The selected mode lives at
`${XDG_STATE_HOME:-~/.local/state}/user-status-led/mode`. A missing file
means `auto`. An invalid stored mode is an error when read.

`status` only reads the selected mode. `set` selects a mode and `cycle`
advances through `auto → busy → off → auto`. The CLI atomically replaces
the mode file and then runs
`systemctl --user restart user-status-led.service`. The daemon reads the
persisted mode at startup and applies the LED state before monitoring
PipeWire in `auto`.

A persistence or restart failure produces a nonzero exit status. If the
restart fails after a successful write, the saved mode takes effect on
the next successful start. Restart reuses the systemd service lifecycle
and avoids a separate control API or polling. It may briefly turn the
LED off.

## PipeWire and AUTO

The LED is on in `auto` when an active link connects an `Audio/Source`
node to a running `Stream/Input/Audio` node. It stays on if an application
mutes the microphone while keeping that capture session open. The LED
indicates session activity. Hardware microphone mute is outside this
policy.

A running capture stream or the `media.category=Capture` property alone
would include output monitors such as Noctalia Spectrum. The source class
and active link distinguish microphone capture. The predicate also excludes
`Audio/Source/Virtual` and uses topology independently of application and
node names.

`pw-dump --monitor` emits an initial JSON array and then arrays of changes.
The daemon uses the stream to decide when to take a fresh `pw-dump`
snapshot, which is the source of truth for AUTO. A snapshot is triggered
by a typed `PipeWire:Interface:Node` or `PipeWire:Interface:Link` event, or
by a type-less removal (`{ "id": N, "info": null }`) whose ID belonged to
a Node or Link in the last snapshot. The daemon replaces that ID set
after each snapshot and uses it only to recognise removals.

Each plain `pw-dump` creates a PipeWire client. Responding to its Client
add/remove events would trigger more snapshots indefinitely, so unrelated
events are ignored. Fresh snapshots avoid the need to maintain an
incremental topology cache or poll PipeWire.

## LED control and permissions

The daemon writes `0` or `1` to
`/sys/class/leds/:status/brightness`. It skips writes when the desired
brightness equals its last applied value. On shutdown it attempts to
turn the LED off.

The udev rule matches only `SUBSYSTEM=="leds"`, `KERNEL==":status"` and
the `asus-nb-wmi` platform parent and driver. It sets the brightness
attribute to `root:user-status-led` with mode `0660`. The dedicated group
allows the daemon to run unprivileged without granting access to unrelated
LEDs or requiring a privileged helper.

## Desktop notifications

The CLI and daemon use `busctl --user` as a client of
`org.freedesktop.Notifications.Notify`. Each notification requests a
3000 ms display timeout with a standard icon and empty actions and hints.

After a successful restart, `set` and `cycle` attempt one notification
for the selected mode, even if LED brightness stays the same. The
`Type=simple` service provides no readiness acknowledgement for physical
brightness. Failed persistence, failed restart, and `status` are silent.

In AUTO, a successful runtime transition from `0` to `1` reports the
start of microphone capture. The reverse transition reports its end.
Startup and restart evaluation, shutdown, failed writes, and unchanged
brightness are silent.

Delivery is enabled by default and is best effort. The D-Bus call has
a 2 s timeout and the subprocess has a 3 s timeout. Each notification is
attempted once. A missing `busctl`, unavailable user bus or notification
daemon, nonzero exit, or timeout leaves LED operation and an otherwise
successful CLI result intact.

## Compositor integration

On the verified hardware, Fn+1 sends ASUS firmware event `0x61`. The
`asus-wmi` driver reports `KEY_SWITCHVIDEOMODE`, which maps to the
`XF86Display` keysym. A compositor binding can handle the key as exposed
by the kernel.

The [optional configuration examples](examples/) bind that keysym to
`~/.local/bin/user-status-led cycle` without key repeat. The compositor
only launches the CLI. The daemon uses the persisted mode and has no
compositor dependency.
