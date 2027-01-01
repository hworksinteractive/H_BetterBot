# H Better Bot on the robot

The program that runs on the SwitchBot S20. It drives the robot's own controller (`control_center`), serves the
robot's web page and its JSON API on `:8080`, joins Home Assistant over MQTT when a broker is set, and updates
itself from signed releases. The apps talk to the same API.

This page is for developers. Installing it on a robot: [Documentation/install-robot.md](../../Documentation/install-robot.md).

## How it talks to the robot

Two ways in, both local to the robot:

- **The function API.** `control_center` opens an HTTP service on a random port with a token, and prints both on its
  text terminal. Cleaning, docking, relocating and the station's jobs go through it as the robot's own function calls,
  so the robot runs them the way its own app would (`internal/funcapi`, `internal/controller`).
- **The text terminal** on `127.0.0.1:50000`: state, room names and the few commands the function API has no call for
  (`internal/bot`).

## Build and test

```sh
go test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-X main.version=1.6.6" -o hbetterbot .
```

The page is built from `../web` (`pnpm install`, `pnpm run build`); the program serves it from `web/` beside itself.

## Configure

Nothing is needed: every setting has a default for a stock robot, and the rest is set on the web page. To change a
default, pass a JSON file with `-config` (`hbetterbot.example.json` shows the usual keys; an unknown key is an error, so a
typo never passes silently). Settings saved on the page go
to `runtime.json` and win over the file.

Other flags: `-openapi` writes `openapi.json` and exits; `-selftest` checks that a new build can run here, which the
updater does before it switches to it, and which also refuses a build that is not in the folder its settings name.
An update that never comes up is undone by the boot hook ([../usb/robot/S99hbetterbot](../usb/robot/S99hbetterbot))
in plain shell.

On the robot everything lives in `/opt/wlab/sweepbot/hbetterbot/`: the program `hbetterbot` (a link to the slot in
use, `hbetterbot.a` or `hbetterbot.b`), its settings `hbetterbot.json`, its log in `logs/hbetterbot.log`.

## Layout

```
internal/startup         defaults, the JSON file, runtime.json over them
internal/access          the one admin password (bcrypt)
internal/funcapi         control_center's function API: its port and token, the calls
internal/controller      the robot's functions by name, map files, the property cache
internal/bot             the text terminal, state, rooms, the water pump
internal/bus             control words on the robot's internal ZeroMQ bus
internal/robotsettings   the robot settings shown in the apps, the page and Home Assistant
internal/homeassistant   MQTT: Home Assistant discovery and the bridge
internal/roomgrid        room outlines to map cells and back
internal/lastrun         the path of the last cleaning
internal/passes          cleaning a room more than once in one task
internal/guess           a command's result shown before the robot reports it
internal/roomorder       the room order chosen by the user
internal/remoteaccess    reaching the robot through a relay server, away from home
internal/localcloud      a local stand-in for the vendor's cloud
internal/device          the SwitchBot cloud switch and its stand-ins, SSH, the water pump
internal/software        A/B program slots, signed releases, checksums
internal/httpapi         the JSON API, sign-in, the page and the camera stream
internal/safefile        state files a power cut can't leave half written
internal/robotid         the robot's own random id
```

Every `/api/*` route needs a signed-in token except `/api/robot`, `/api/home/password/first`, `/api/session/start` and `/api/session/end`.
A test in `internal/httpapi` walks every route in `openapi.json` and fails if one answers without a token; the few
routes hidden from the spec are named in it by hand.
