# Building from source

| Part | Folder | Tools |
|---|---|---|
| Robot software (Go server + web page) | `H_BetterBotRobot/` | Docker, or Go and Node.js with pnpm |
| Android app | `H_BetterBotAndroid/` | JDK 17 and the Android SDK (Gradle wrapper included) |
| Windows app | `H_BetterBotWindows/` | .NET SDK 10, Python 3 |
| Relay | `H_BetterBotRelay/` | Docker |

Builds from source have no update source: they never look for updates online (the official releases add the
repository with the build options shown below). The commands run from the repository's root folder.

### Robot software

The server is one Go program for the robot's 64-bit ARM Linux; the web page is a static SvelteKit site.

```sh
cd H_BetterBotRobot/server
go test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-X main.version=1.7.3" -o hbetterbot .

cd ../web
pnpm install --frozen-lockfile
pnpm check
pnpm build          # the site lands in build/
```

Without Go or Node.js on the PC, the same commands run in Docker (`golang:1.26` and `node:24-alpine` images) with the
folder mounted. The official releases add `-X main.updateRepo=hworksinteractive/H_BetterBot` for online updates.

### Android app

```sh
cd H_BetterBotAndroid
./gradlew :mobile:testDebugUnitTest :mobile:assembleDebug
```

The APK lands in `mobile/build/outputs/apk/debug/`. A release build (`:mobile:assembleRelease`) needs a signing key of
your own; a phone that has our signed app installed refuses an update signed with another key, so uninstall ours first.
The official releases add `-Phbb.updateRepo=hworksinteractive/H_BetterBot`.

### Windows app

The app carries the file it writes on a USB stick, so build the robot software above first and pack it:

```sh
python H_BetterBotRobot/usb/H_BuildRobotZip.py --bin H_BetterBotRobot/server/hbetterbot --web H_BetterBotRobot/web/build --out H_BetterBotWindows/Assets/develop-tools-hbetterbot.zip --version 1.7.3

cd H_BetterBotWindows
dotnet publish -c Release -o out
```

`out/H_BetterBot.exe` is the whole app in one file (.NET 10, self-contained). The official releases add
`-p:UpdateRepo=hworksinteractive/H_BetterBot`. To work on the app itself, `dotnet build -c Debug` needs no robot software.

### Relay

`H_BetterBotRelay/README.md` describes the server setup (Docker Compose with Caddy).

## Installing your own robot build

H Better Bot installs only builds that carry the project's signature, and never one older than the version it runs.
A build of your own has no signature, so the robot refuses it until you allow unsigned builds on that robot: over SSH
(switch it on under **System → SSH access**, it stays on for 24 hours),
add `"allowUnsignedUpdates": true` to `/opt/wlab/sweepbot/hbetterbot/hbetterbot.json` and restart the robot. Keep the file
valid JSON: with a broken one the server doesn't start until the file is fixed. Take the line out again to go back to
signed releases only. A signature that is there but doesn't match is refused either way.

## Raw commands from Home Assistant

The robot's control program takes commands as plain lines of text. Home Assistant's `vacuum.send_command` can send it
such lines only when `"allowTerminalCommands": true` is in the same `hbetterbot.json`. Leave it off unless your own
automations need it: a wrong line can move the robot. Everything Home Assistant finds by itself works without it.

Pull requests are welcome, but this is a hobby project: answers can take a while.
