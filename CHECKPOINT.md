# asus-user-status-led — checkpoint

Current verified state and the next step. Accepted decisions live in
`AGENTS.md`.

## Kernel / hardware

- ASUS User-status LED support is working locally through `asus-wmi`.
- LED ABI: `/sys/class/leds/:status`.
- `max_brightness = 1`.
- Physical ON/OFF through brightness `1`/`0`: PASS.
- The upstream-style kernel patch has already been developed separately;
  kernel work is outside this repository.

## Permissions — CLOSED / PASS

- Dedicated group `user-status-led` exists.
- User `vladimir` is a member.
- The udev permission model was tested.
- Unprivileged writes to `brightness` work.
- Physical ON/OFF works without privilege escalation.
- Reboot persistence was verified.

## Fn+1 — CLOSED / PASS

Verified live path:

```text
Fn+1 -> firmware event 0x61 -> KEY_SWITCHVIDEOMODE -> XF86Display -> Wayland/Niri
```

- Event delivery: PASS.
- Press/release behaviour: PASS.
- No existing active Niri conflict for `XF86Display`.
- No kernel change is required.

## PipeWire AUTO semantics — CLOSED / PASS

Rejected predicates:

- any running `Stream/Input/Audio`;
- any `media.category=Capture`.

Reason: Noctalia Spectrum creates a running capture stream from an audio
sink monitor and would create a false positive.

Verified examples:

- Noctalia Spectrum:
  `Audio/Sink monitor -> Noctalia Stream/Input/Audio` — must NOT activate
  AUTO.
- Controlled `pw-record`:
  `Digital Microphone Audio/Source -> pw-record Stream/Input/Audio` —
  represents microphone use.
- Real Vesktop voice call:
  `Digital Microphone Audio/Source -> vesktop Stream/Input/Audio`
  - active call: microphone graph present;
  - application-level mute: graph remains present;
  - call ended: microphone capture node and links disappear.

Accepted AUTO semantics:

- active microphone session -> ON;
- no microphone consumer -> OFF;
- application-level mute while the capture session remains active -> still
  ON.

## PipeWire monitor format

Verified for `pw-dump --monitor`:

- immediately emits the initial full state;
- then emits separate JSON arrays for graph changes;
- removals appear as objects such as `{ "id": N, "info": null }`.

Accepted implementation model:

- monitor = wakeup source;
- plain `pw-dump` = source of truth;
- no local incremental graph cache.

## Python baseline at `89cedf64c15800d473c4d5e3e1a9f599df6cb92e`

Design is accepted, including the CLI-to-daemon v0 control path: atomic
mode persistence followed by a systemd user service restart. The
documentation architecture gate is closed.

Public documentation is bilingual (`README.md`/`README.ru.md`,
`ARCHITECTURE.md`/`ARCHITECTURE.ru.md`); `AGENTS.md` and this file remain
English-only.

The reviewed userspace implementation included:

- `user-status-led` — CLI and daemon, Python 3 standard library only;
- `systemd/user-status-led.service` — systemd user unit;
- `udev/70-asus-user-status-led.rules` — narrow LED permission rule;
- `examples/niri/user-status-led.kdl` — byte-for-byte relocation of the
  Niri binding installed on the target system.

Static validation passed before live acceptance: `py_compile`, `--help`,
missing-state and invalid-state behaviour, atomic persistence with no
rollback on restart failure, offline synthetic checks of the monitor
JSON parser, the AUTO predicate, and the relevant-event filtering, plus
`niri validate` (niri 26.04).

## Python live acceptance — ASUS ExpertBook B5402CBA

```text
Manual modes ................ PASS
AUTO idle ................... PASS
pw-record capture ........... PASS
Noctalia negative-control ... PASS
Vesktop call ................ PASS
Vesktop app mute ............ PASS
Fn+1 mode cycle ............. PASS
CPU-loop fix ................ PASS

Restart flicker ............. PASS (Umbriel + Noctalia)
Reboot/login lifecycle ...... OPEN
```

- Manual modes: permissions, service, `busy` -> LED ON, `off` -> LED OFF,
  mode persistence.
- AUTO idle: brightness `0`, service active, one long-lived
  `pw-dump --monitor --no-colors`, no plain `pw-dump` loop, daemon CPU
  effectively idle (example: 393 ms CPU over 35 s, 16.7 MiB RSS).
- Controlled capture: `pw-record` active -> LED ON; stopped -> LED OFF;
  no CPU-loop regression.
- Noctalia Spectrum active: LED stays OFF (sink-monitor path rejected),
  CPU low.
- Real Vesktop call: LED OFF before, ON during the call, ON through
  application-level mute and unmute, OFF after leaving. The short PipeWire
  teardown before the LED returns to `0` is normal observed behaviour.
  Vesktop itself kept running, so AUTO follows the capture session, not
  the process lifetime.
- Fn+1 cycle: one press produces one mode transition
  (`auto -> busy -> off -> auto`); `repeat=false` accepted. Returning to
  `auto` during an active call immediately re-evaluates PipeWire and sets
  brightness `1`. The service stayed active throughout.
- Runtime health after cycling and audio activity: service active, one
  `pw-dump --monitor`, no plain `pw-dump` loop, low daemon CPU (example:
  1.979 s CPU over ~2 min 26 s wall time).

Historical note: the first AUTO live test exposed a self-induced
`pw-dump` monitor/snapshot feedback loop (roughly 67% daemon CPU).
Relevant-event filtering fixed it; hardware re-acceptance passed.

## Compositor examples

| Example | Offline configuration validation | Live key binding |
| --- | --- | --- |
| [Niri](examples/niri/user-status-led.kdl) | `niri validate` passed with Niri 26.04. The relocated snippet matches the verified binding byte for byte. | PASS on the ASUS ExpertBook B5402CBA. |
| [Hyprland](examples/hyprland/user-status-led.lua) | `luac -p` and Hyprland 0.57.2 `--verify-config` passed. | Unverified. |
| [Umbriel](examples/umbriel/user-status-led.toml) | Umbriel 0.1.0 `config validate --json` passed both for the snippet and after insertion into a copy of the packaged configuration. | PASS with the Python implementation under Umbriel + Noctalia. |

Upstream references cover binding placement, repeat, and command execution
for each compositor. [Niri key bindings](https://github.com/niri-wm/niri/blob/v26.04/docs/wiki/Configuration%3A-Key-Bindings.md),
[Hyprland Lua example](https://github.com/hyprwm/Hyprland/blob/v0.57.2/example/hyprland.lua),
[Hyprland binding parser](https://github.com/hyprwm/Hyprland/blob/v0.57.2/src/config/lua/bindings/LuaBindingsToplevel.cpp),
[Hyprland command executor](https://github.com/hyprwm/Hyprland/blob/v0.57.2/src/config/supplementary/executor/Executor.cpp),
[Umbriel keybinds](https://github.com/noctalia-dev/umbriel/blob/59ce4b67fd9e7dfbf9aa0a4cba2d9724e5484821/docs/user/keybinds.md),
[Umbriel actions](https://github.com/noctalia-dev/umbriel/blob/59ce4b67fd9e7dfbf9aa0a4cba2d9724e5484821/docs/user/actions.md).

## Python desktop notifications

### Standalone transport probe — PASS

The owner ran this command in the target Umbriel + Noctalia session:

```bash
busctl --user --timeout=2s call \
    org.freedesktop.Notifications \
    /org/freedesktop/Notifications \
    org.freedesktop.Notifications \
    Notify 'susssasa{sv}i' \
    "ASUS User-status LED" \
    0 \
    "microphone-sensitivity-high" \
    "Busy mode" \
    "User-status LED forced on." \
    0 \
    0 \
    3000
```

D-Bus returned notification ID `u 4376`. Noctalia displayed the expected
icon, title, body, and application name.

### Implementation and offline validation — PASS

The CLI attempts a mode notification after atomic persistence and a
successful restart. The daemon attempts an AUTO notification after a
successful runtime LED transition during PipeWire monitoring. Both use
the same bounded, best-effort `busctl --user` call.

Python syntax compilation and CLI help comparison passed. All 12
isolated fixture checks passed. They covered state defaults and errors,
atomic replacement and restart failure, exact notification arguments
and ordering, silent startup and shutdown, successful and failed LED
writes, and isolation of notification transport failures. PipeWire
predicate, monitor parsing, relevant-event filtering, and Noctalia
Spectrum rejection also passed. The fixtures used temporary files and
mocked subprocesses. A separate test with a local stand-in for `busctl`
confirmed that the subprocess timed out after 3 s.

### Integrated Umbriel + Noctalia acceptance

The owner confirmed manual and AUTO capture notifications on the ASUS
ExpertBook B5402CBA. Fn+1 advanced one mode per key press, with no duplicate
notifications and acceptable restart flicker. A real Vesktop call kept AUTO
active through mute and unmute. Returning to AUTO during active capture
turned on the LED, and Noctalia Spectrum did not trigger it.

After these checks the service was in `auto` and had been active for
158 seconds. Its cgroup showed 661 ms cumulative CPU time, 18.9 MiB current
memory, and 25.4 MiB peak memory. The two tasks were the Python daemon and
one `pw-dump --monitor --no-colors` process. This owner-observed service
status is baseline evidence from a live session. It provides no controlled
performance comparison.

## Go candidate — offline validation

The candidate is on `feat/go-migration` at the reviewed Python baseline,
with the migration in the working tree. Go 1.21 is the minimum because
`context.AfterFunc` interrupts a blocked monitor read on cancellation.
Validation used `go1.27.2-X:nodwarf5` on Linux amd64.

- `gofmt -l src` reported no files. `go vet ./src`, `go test ./src`,
  `CGO_ENABLED=0 go build -o user-status-led ./src`, and
  `git diff --check` passed.
- Go checks used the installed toolchain with `GOTOOLCHAIN=local`,
  `GOPROXY=off`, and `GOSUMDB=off`. The project is the sole module and
  the compiled executable is statically linked.
- Temporary files and stand-in commands covered state compatibility and
  atomic replacement, restart and notification ordering, AUTO topology
  and event filtering, stream errors, LED writes, notification failures,
  signal cancellation, and child reaping. The monitor cleanup fixture
  forced termination after the 10-second grace period.
- The Python baseline and Go candidate matched across 15 CLI cases and a
  shared AUTO fixture. Go read a state file written by Python. The AUTO
  comparison covered Client event filtering, a known removal, Noctalia
  Spectrum rejection, transition notification arguments, and clean shutdown.
- The systemd unit, udev rule, and compositor examples match the baseline.

The build and fixtures used no live LED or desktop integration. The Go
candidate has no hardware acceptance results.

## Go candidate — open live acceptance

Repeat the hardware and desktop checks with the Go binary after owner review.
Cover manual modes and notifications, AUTO idle and capture transitions,
Vesktop call and mute behaviour, Noctalia Spectrum rejection, return to AUTO
during active capture, capture monitoring without a snapshot loop, and clean
shutdown. On Umbriel + Noctalia, check Fn+1 cycling, one transition per key
press, notification duplication, and visible restart flicker.

Also verify notification daemon unavailability in the desktop session and
the reboot/login lifecycle, including saved mode, udev permissions, service
startup, AUTO evaluation, and Fn+1. Live compositor checks for the Go
candidate remain open, including Niri and Hyprland. Hyprland's example has
only been validated offline.
