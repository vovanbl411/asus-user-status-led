# asus-user-status-led

Project contract for agents working in this repository: stable rules and
accepted decisions only. Current verified state and the next step live in
`CHECKPOINT.md`.

## Scope

This repository owns only the userspace policy and integration for the ASUS
User-status LED exposed by the upstream-style `asus-wmi` LED class interface.

Verified hardware context:

- ASUS ExpertBook B5402CBA;
- ASUS WMI device ID `0x00040019`;
- Linux LED ABI: `/sys/class/leds/:status`;
- binary brightness: `0` / `1`.

The kernel implementation is not part of this repository; kernel support is
an external prerequisite.

This repository does not own:

- kernel support;
- ASUS WMI firmware implementation;
- remapping the kernel input event;
- generic conferencing software integration unrelated to LED policy.

## Engineering principles

Prefer:

- minimal implementation;
- reproducible behaviour;
- evidence-based changes;
- standard Linux interfaces;
- small validated stages.

Do not add additional hardening, abstractions, frameworks, IPC layers,
refactoring, automation, CI, tests, packaging infrastructure, or
architectural layers unless a concrete problem requires them.

Do not reopen already validated design decisions without new material
evidence.

## Accepted architecture

The implementation uses:

- Go with the standard library only, with source under `src/`;
- one unprivileged user daemon;
- a small CLI exposed by the same executable;
- a systemd user service;
- mode changes propagated to the daemon by restarting that service;
- one narrow udev rule for LED write permissions.

The CLI and daemon are compositor-independent. Optional compositor
configuration examples live in `examples/`.

Use `busctl --user` as an outbound client of the standard Freedesktop
Notifications D-Bus interface.

Do not introduce:

- a custom D-Bus service or API;
- a custom Unix socket API;
- a root daemon;
- periodic polling;
- direct PipeWire bindings;
- application-specific logic.

## Modes

- Supported modes: `auto`, `busy`, `off`.
- Default mode: `auto`.
- Cycle order: `auto -> busy -> off -> auto`.
- `busy`: LED forced ON.
- `off`: LED forced OFF.
- `auto`: LED follows microphone-session activity detected from PipeWire
  topology.
- Application-level microphone mute does NOT disable `auto` busy state if
  the microphone capture session remains active.

## AUTO predicate

AUTO is ON when there is an active microphone consumer represented by an
active PipeWire connection from a real `Audio/Source` to a running
`Stream/Input/Audio` client. AUTO is OFF when no such microphone consumer
exists.

Do not:

- identify applications by name;
- hardcode Vesktop, Telegram, Firefox, Zoom, etc.;
- hardcode the current microphone node name;
- treat every `Stream/Input/Audio` or every `media.category=Capture` node as
  microphone activity.

A sink monitor such as the Noctalia Spectrum capture path must not activate
the LED. `Audio/Source/Virtual` is not included in the accepted predicate
because no verified requirement exists for it.

## PipeWire observation model

- `pw-dump --monitor` is used only as an event/wakeup source.
- Monitor events are filtered: a fresh authoritative snapshot is taken only
  for events that can affect the AUTO predicate.
- Regular `pw-dump` is the authoritative full snapshot used to evaluate the
  current AUTO state.

Event filtering rules:

- an event containing a typed `PipeWire:Interface:Node` or
  `PipeWire:Interface:Link` object is relevant;
- a type-less removal event (`{ "id": N, "info": null }`) is relevant only
  when `N` is in the Node/Link ID set collected from the last authoritative
  snapshot;
- that ID set exists solely to classify type-less removal events, is
  replaced wholesale after every fresh snapshot, and is not an incremental
  topology cache;
- events containing only unrelated object types (Client, Device, Module,
  Metadata) must not cause re-evaluation — in particular the Client
  add/remove events produced by snapshot helpers themselves.

Reason: `pw-dump --monitor` outputs an initial full JSON array and then
additional JSON arrays describing graph changes and removals. Maintaining a
custom incremental PipeWire object cache is unnecessary complexity for this
project. Unfiltered events are also incorrect: every plain `pw-dump`
snapshot is itself a PipeWire client, so its Client add/remove events would
induce further snapshots in a self-sustaining feedback loop (observed on
hardware as a severe CPU loop in `auto`).

Do not implement a custom graph synchronizer unless future evidence requires
it.

## State

Persist the selected mode under XDG state storage:

```text
${XDG_STATE_HOME:-~/.local/state}/user-status-led/mode
```

If no state exists, use `auto`.

Accepted CLI surface:

- `user-status-led status`
- `user-status-led set auto`
- `user-status-led set busy`
- `user-status-led set off`
- `user-status-led cycle`
- `user-status-led daemon` (systemd service entry point)

Preserve this CLI surface.

## CLI-to-daemon control path

The persisted mode file is the single source of truth for the daemon.

- `user-status-led set <mode>` and `user-status-led cycle`:
  1. determine the new mode;
  2. atomically persist it;
  3. run `systemctl --user restart user-status-led.service`;
  4. after a successful restart, attempt one notification for the selected
     mode.
- Exit non-zero if mode persistence or the restart fails.
- Do not roll the persisted mode back if the restart fails; the requested
  mode is applied on the next successful service start.
- `user-status-led status` only reads the persisted mode and never restarts
  the service.
- On startup the daemon reads the persisted mode, evaluates and applies the
  LED state immediately, and only then enters PipeWire monitoring.

The systemd service restart is the only mechanism for applying CLI mode
changes to the daemon.

Do not introduce a signal/reload mechanism unless live acceptance
demonstrates a concrete problem (for example, objectionable visible
flicker). A brief LED-off transition during restart is accepted.

## Fn+1 integration

Verified input path:

```text
Fn+1 -> firmware event 0x61 -> KEY_SWITCHVIDEOMODE -> XF86Display
```

Compositors can bind `XF86Display` to `~/.local/bin/user-status-led cycle`
without kernel input remapping. Examples disable repeat where needed.

## Privilege boundary

LED sysfs attribute: `/sys/class/leds/:status/brightness`.

Accepted privilege model:

- dedicated group: `user-status-led`;
- `brightness` becomes `root:user-status-led`, mode `0660`;
- permissions are applied through a narrow udev rule matching the ASUS LED;
- the daemon remains unprivileged.

Verified udev topology:

- device: `SUBSYSTEM=="leds"`, `KERNEL==":status"`;
- parent: `KERNELS=="asus-nb-wmi"`, `SUBSYSTEMS=="platform"`,
  `DRIVERS=="asus-nb-wmi"`.

Do not replace this with:

- a root daemon;
- doas/sudo on every write;
- a polkit helper;
- broader permissions on unrelated LEDs.

## LED behaviour

The daemon writes only `0` and `1` to
`/sys/class/leds/:status/brightness`.

Avoid redundant writes when the desired physical LED state has not changed.

Turn the LED OFF (best effort) during clean shutdown so stale state is not
intentionally left behind.

## Desktop notifications

- Manual notifications describe the selected policy, even when brightness
  stays the same. The `Type=simple` unit provides no LED readiness
  acknowledgement. A persistence or restart failure suppresses the mode
  notification. `status` stays silent.
- In AUTO, notify only after a successful runtime brightness transition
  during PipeWire monitoring. Use the daemon's existing applied LED state
  to detect transitions. Initial state application (including after a
  restart), the shutdown reset, and unchanged brightness do not produce
  AUTO notifications.
- Notifications are enabled by default. Bound each attempt with both D-Bus
  and subprocess timeouts. Delivery failures, including missing `busctl`
  or an unavailable notification daemon, leave LED operation and successful
  CLI exit status intact. Make one attempt per eligible notification.

## Documentation and languages

- Write public documentation for users and maintainers. Explain how to use
  the current project and why it works that way.
- Keep verified evidence and open acceptance gates in `CHECKPOINT.md`.
  Git history retains implementation history.
- `AGENTS.md` and `CHECKPOINT.md` are English-only canonical internal
  project files; do not create Russian mirrors for them.
- Public-facing documentation is bilingual: English documents use the
  normal `.md` name, Russian mirrors use `.ru.md`.
- English is authoritative if an accidental semantic mismatch appears.
- Mirrored EN/RU documents must be updated together whenever their shared
  content changes.
- Translation must preserve meaning, scope, status, caveats, and
  architecture; it must not introduce independent facts or decisions.
- Mirrored public documents carry reciprocal language links near the top:
  `README.md` ↔ `README.ru.md`, `ARCHITECTURE.md` ↔ `ARCHITECTURE.ru.md`.
- Document the current design in `ARCHITECTURE.md` and its Russian mirror.
