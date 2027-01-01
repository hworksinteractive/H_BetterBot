# Installing H Better Bot on the robot

> **You do this at your own risk.** It runs on our own SwitchBot S20 (firmware 1.1.074) every day. That doesn't
> promise it will work on yours. H Better Bot is an unofficial hobby project by H Software, a brand of H Works Interactive:
> not affiliated with SwitchBot, and not backed or supported by them.
>
> It doesn't change SwitchBot's own system: that part stays read-only, and everything H Better Bot adds lives in one
> separate layer. A factory reset removes all of it ([section 4](#4-going-back-to-switchbots-software)). If the robot
> loses power during the first install, start again with the stick in: the install starts over.

## 1. The first install, from a USB stick

A robot that still runs SwitchBot's own software gets its first install from a USB stick. The stick installs
H Better Bot itself. A robot that runs Mundus takes the same stick: H Better Bot switches Mundus off at its first start
and leaves Mundus' folder as it was. If Mundus turned the SwitchBot cloud off, turn it back on in Mundus before you put
the stick in: H Better Bot has its own cloud switch and can't put back the files Mundus set aside.

### With the Windows app (easiest)

On the app's Find page choose **Install from a USB stick** and follow it:

1. **Before you start**: read the risks and tick that you understand.
2. **The stick**: plug it into the PC and choose it. The app shows what's on it; copy anything you want to keep, then
   choose **Erase and prepare** and answer **Yes** when Windows asks. The app carries the install file of its own
   version: it erases the stick, copies the file onto it and checks the copy. The stick keeps its name. Then it ejects the stick (as Eject in
   Explorer does), so you can take it out right away; if a window or file on the stick is still open, the app says so.
3. **On the robot**: switch it off (the switch is under the magnetic cover on top), lift off the cover around the
   buttons (clips, it takes some force), plug the stick into the USB-C port under it (a plain USB stick: a card reader may
   not be recognized), put the robot on its dock and
   switch it on. It says a few words in Chinese while it copies the install file.
4. **Take the stick out** when the robot repeats the same sentence. That's Chinese for "please take the stick out", and
   the robot waits for that. If you hear nothing, take it out two minutes after you switched the robot on. The robot then
   starts again by itself and finishes the install, which takes a few minutes. Don't switch it off in between.
5. **Choose the robot's password** in the app as soon as the app finds the robot: until it's set, anyone on your Wi-Fi
   could set it. Then put the cover back.

If the robot isn't there after five minutes, check that the stick is out and switch the robot off and on again, once.
The install file is on the robot by then, and it finishes the install when it starts. Keep the stick as it is: it can do
the install again if you ever need it (the robot keeps its settings and password).

The app then shows the H Better Bot version the robot runs and opens its page.

### By hand (Mac, Linux)

Download `develop-tools-hbetterbot-<version>.zip`, `SHA256SUMS` and `SHA256SUMS.sig` from the
[latest release](../../../releases/latest) and check the zip as in [section 2](#by-hand-mac-linux-1)
(`grep develop-tools SHA256SUMS | shasum -a 256 -c`). The stick needs an MBR partition table with one FAT32 partition
(Windows formats FAT32 only up to 32 GB, so on a bigger stick make the partition smaller), and in it a folder
`developer` with that zip as its only file. The robot reads the stick only that way: any other file in `developer`
and it does nothing. On a Mac, run `dot_clean -m /Volumes/<stick name>` before you eject it, so no hidden `._` file
sits next to the zip. Then follow steps 3 to 5 above; when the robot's page opens at `http://<robot-address>:8080`,
set the robot's password right away.

## 2. Updating H Better Bot

A robot with H Better Bot updates itself (System → H Better Bot updates, or the apps). This section is for updating it
from the Windows app's **Set up robot**, or by hand.

Before you start, the robot sits on its dock and is not cleaning.

### With the Windows app (easiest)

1. Download `H_BetterBot-<version>-win-x64.zip` from the [latest release](../../../releases/latest), unzip it and run
   `H_BetterBot.exe` (see [pc-app.md](pc-app.md) if Windows warns you).
2. Choose **Set up robot**. The app looks for the robot on your network; if it can't find it, type its address.
3. The app reads what the robot runs and tells you whether there is a newer version for it.
4. Enter the robot's password and choose **Install**. The app downloads the robot files from the release, checks
   them, sends them to the robot, waits while it restarts (about a minute) and checks the new version.

If the new version doesn't start, the robot goes back to the one before by itself and the app says so. Nothing is
broken; you can try again or [report a problem](../../../issues).

### By hand (Mac, Linux)

Download `H_BetterBotRobot-<version>-linux-arm64`, `H_BetterBotRobot-<version>-web.tar.gz`, `SHA256SUMS` and
`SHA256SUMS.sig` from the [latest release](../../../releases/latest) into one folder and check them:

```sh
grep H_BetterBotRobot SHA256SUMS | shasum -a 256 -c    # Linux: sha256sum -c instead of shasum -a 256 -c
```

Both lines must say `OK`. To check that the list itself is ours, save the project's public key
[`H_ReleaseSigning.pub.pem`](../H_BetterBotWindows/Assets/H_ReleaseSigning.pub.pem) into the same folder:

```sh
openssl dgst -sha256 -verify H_ReleaseSigning.pub.pem -signature SHA256SUMS.sig SHA256SUMS
```

It must say `Verified OK`. The robot makes the same check itself before every update. Then sign in and see what the
robot runs:

```sh
ROBOT=http://<robot-address>:8080
read -rsp 'Robot password: ' PW; echo
TOKEN=$(curl -s -X POST "$ROBOT/api/session/start" -H 'Content-Type: application/json' \
  -d "{\"password\":\"$PW\"}" | sed -E 's/.*"token" *: *"([^"]+)".*/\1/')
curl -s "$ROBOT/api/software" -H "Authorization: Bearer $TOKEN"
```

Go on only if `current` is older than the version you downloaded. With the robot on its dock, send the files:

```sh
V=<version>
curl -X POST "$ROBOT/api/home/software/upload" -H "Authorization: Bearer $TOKEN" \
  -F binary=@H_BetterBotRobot-$V-linux-arm64 -F web=@H_BetterBotRobot-$V-web.tar.gz \
  -F sums=@SHA256SUMS -F sig=@SHA256SUMS.sig
```

The robot answers `{"ok":true}` and restarts. If it answers that it must be on its dock, or that it is being driven, do
that first and send the files again. Nothing is changed when it answers:

- that the build isn't signed, or that the signature doesn't match: send all four files of one release, as they were
  downloaded;
- that it doesn't go back to an older version: the robot already runs a newer release than these files;
- that the new build doesn't start: the files are not an H Better Bot build for this robot.

After about a minute check it:

```sh
curl -s "$ROBOT/api/robot"
```

It should show `"product":"H Better Bot"` and the new version. The robot keeps the previous version and goes back to
it by itself if the new one doesn't start.

(If your password contains `"` or `\`, use the Windows app or sign in on the robot's page instead of this snippet.)

## 3. After the install or update

- Open the robot's page: the footer shows the H Better Bot version.
- **System → Connect a phone or computer** shows the code for the phone app.
- Camera and driving from outside your home start switched off: see **System → Remote access**.

## 4. Going back to SwitchBot's software

H Better Bot sits in one layer on top of SwitchBot's own system, which it never changes. A
factory reset of the robot clears that layer: the robot starts again with only SwitchBot's own software, the way it
was before the first install. There are two ways to start one:

- in the SwitchBot app, the robot's **factory reset** (not just removing the robot from your account);
- with a USB stick (FAT32) holding a folder `factory` with a file named `factory_reset` in it, plugged into the robot
  the same way as the install stick in section 1.

Removing the robot from your SwitchBot account and pairing it again is not a factory reset: H Better Bot stays.

A factory reset also clears what SwitchBot's software keeps there: the maps, the Wi-Fi and the pairing with your
SwitchBot account. Set the robot up again in the SwitchBot app afterwards. To use H Better Bot again, start over at
[section 1](#1-the-first-install-from-a-usb-stick).

An update of SwitchBot's own software can also take the H Better Bot part away (the robot then runs only SwitchBot's
software). Install it again from section 1.

## What we tried, and what we only rehearsed

H Better Bot runs on our own robot every day, and the robot's own tools unpacked our install file there without a
problem. The steps with the stick are the ones our robot's log shows from its first install, which was Mundus:
SwitchBot's USB script treats both files the same way. We rehearsed our own stick against a copy of that script, but we haven't started a
new robot from it yet. These cases are only rehearsed or read from the robot's scripts too:

- the power goes out in the middle of the first install;
- the stick on a robot that runs Mundus;
- a factory reset, and installing again after it or after an update of SwitchBot's software.

If something goes differently for you, please [open an issue](../../../issues).

**SwitchBot's firmware:** we use version 1.1.074. We also compared it with the older 1.1.069: SwitchBot's USB script and
the water settings are the same in both. Other versions should work too, but we can't promise it. On a version whose water
settings we don't know, H Better Bot leaves them alone and only SwitchBot's own water levels are offered.
