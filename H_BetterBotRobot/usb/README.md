# The robot's first install, from a USB stick

A robot that still runs SwitchBot's own software takes H Better Bot from a USB stick: an MBR stick with one FAT32
partition and in it `developer/develop-tools-hbetterbot-<version>.zip` as the only file. How to make one and what to
do on the robot: [Documentation/install-robot.md](../../Documentation/install-robot.md). The Windows app makes the stick
itself and carries this file.

## What the robot does with it

Two scripts of SwitchBot's own, read from a robot (we change neither):

1. With the stick in at start, its USB script takes the one `developer/develop-tools-*.zip`, unpacks it to
   `/data/develop_tools/` and restarts. It does nothing when `/data/develop_version` exists.
2. At the next start, its developer script copies `develop_tools/*` over the robot's writable layer (`cp -ar`), keeps
   `develop_version` in `/data`, removes the folder and restarts again.

What the zip holds:

| In the zip | On the robot | |
|---|---|---|
| `opt/wlab/sweepbot/hbetterbot/hbetterbot` | the program | static linux/arm64 |
| `opt/wlab/sweepbot/hbetterbot/hbetterbot.json` | its settings file | no MQTT broker, no topic: the program's own, `hbetterbot` |
| `opt/wlab/sweepbot/hbetterbot/web/` | the robot's page | |
| `etc/init.d/S99hbetterbot` | the boot hook | [robot/S99hbetterbot](robot/S99hbetterbot) |
| `etc/systemd/system/hbetterbot.service` + its `multi-user.target.wants` link | runs the hook at every start | |
| `etc/sudoers.d/wlab-nopasswd` | lets the program (user wlab) restart services | |
| `develop_version` (last entry) | marks the robot as installed | the hook removes it at every start |

`develop_version` comes last, so a power cut while the robot unpacks leaves no marker and the stick simply runs
again.

On a robot that ran Mundus before, our hook turns Mundus's service off and puts its hook aside at the first start
(`/etc/init.d/S99mundus.hbb-disabled`), so the two never race for the page port; Mundus's own folder stays as it was.

## Building and checking

```sh
python H_BuildRobotZip.py --bin <program> --web <built page> --out develop-tools-hbetterbot-1.6.8.zip --version 1.6.8
python H_VerifyRobotZip.py develop-tools-hbetterbot-1.6.8.zip
python -m unittest H_RobotZip_test
python H_InstallRehearsal.py <built page>
```

`H_BuildRobotZip.py` writes every entry itself (Unix modes, the symlink, LF text), so it builds the same zip on
Windows. `H_VerifyRobotZip.py` holds every entry outside the program's folder to a fixed list of names, kinds and
modes that a real robot is known to take, with the unit and sudoers files byte for byte. `H_InstallRehearsal.py` runs the robot's two copy steps and our
hook in a container, with the real program: on a new robot, on one that has the program in update slots with its
settings and an unfinished update, with an update that never comes up, and with a power cut while it unpacks. Every release builds the zip with the
program and page of that release and publishes it beside them.
