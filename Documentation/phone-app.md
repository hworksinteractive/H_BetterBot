# The phone app (Android)

## Install

**From the Windows app (easiest):** plug the phone in with a USB cable, or use Wi-Fi, and choose **Phones** in the
Windows app. It walks you through the phone's settings (developer options, USB or wireless debugging), installs the
app and later updates it. It works with several phones at once.

**By hand:** download `H_BetterBot-<version>.apk` from the [latest release](../../../releases/latest) on the phone and
open it. Android asks you to allow installing apps from your browser or file manager the first time.

The app is signed with our key. Its SHA-256 certificate fingerprint, the same for every version:

`5E:17:CC:06:28:F5:EB:41:FF:BB:EF:08:8F:2B:00:5A:B3:BE:36:74:2B:E9:ED:3A:B9:86:0D:DE:24:86:D3:E6`

To check a download yourself: `apksigner verify --print-certs H_BetterBot-<version>.apk` (Android SDK build tools)
prints it in small letters without the colons.

## Connect

1. On the robot's web page open **System → Connect a phone or computer**.
2. In the app tap **Scan code or paste a link** and point the camera at the code.
3. Check the addresses the app shows, confirm, and sign in with the robot's password.

You can also type the robot's address by hand on the sign-in screen.

## Updates

The app updates itself from this project's releases: when a new version is out, Home shows **Version x is
available** with **What's new** and **Later**. **Update now** downloads it, checks its checksum from the release's
`SHA256SUMS` and hands it to Android, which installs it only when it is signed with the same key as the app you have
(the first time, Android asks you to allow installs from H Better Bot).

**The robot's software** is updated from **Settings → Robot**: the app shows which version the robot runs, and
**Update the robot** when a newer one is out. The robot downloads the update itself and checks its signature, so it
needs internet. It works from anywhere, with the robot on its dock. See [Updates](updates.md).

## Good to know

- One camera viewer and one driver at a time: a second phone is told that somebody else is using it.
- Lost the connection while driving? The robot stops within a second and waits where it is. Drive on, or tap **Dock**. Only
  when its battery gets down to 15% does it drive home by itself.
- **Talk** (**RC**, with the controls armed) plays your voice from the robot, as loud as the robot's own voice. The first
  time, Android asks for the microphone. The app listens only while Talk is on. The robot has no microphone, so you can't
  hear the room.
- The app remembers the password encrypted on the phone if you allow it, so it can sign in again by itself.
- The app also remembers which robot it signed in to (the robot's own id). If a different
  robot answers at your home address, for example on another Wi-Fi that uses the same addresses, the app sends it nothing,
  not your password and not your sign-in, and says so. Back on your own Wi-Fi it works again by itself. Reset or replaced
  your robot? Tap **Sign in again**.
- Did your router give the robot a new address? When Home says **Can't reach the robot**, tap **Find my robot**. The app
  knows your robot by its id, keeps its name and your relay, and asks for the password once more.
- **Passes:** once, twice, 3, 4 or 5 passes. With 3 or more the robot cleans
  twice, washes its mop, charges first if the battery is under 40%, and cleans the same rooms again; Home shows how far it is and has **Cancel the
  other passes**. If the battery runs low, the robot charges at its dock and carries on. Stop, Dock or another clean cancels the rest
  too. The SwitchBot app goes up to 2 passes: how many one charge covers depends on your home, so try it once. Schedules and the SwitchBot app run at most twice.
