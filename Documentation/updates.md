# Updates

Every part of H Better Bot updates from this repository's [releases](../../../releases). Nothing about you or your
robot is sent when an app checks: it only asks GitHub for the newest release.

Each release lists every file with its SHA-256 checksum in `SHA256SUMS`, and that list is signed (`SHA256SUMS.sig`).
The Windows app and the robot check the signature with a key built into them, so a changed or broken download is
refused, even one that came from this page.

## The Windows app

The app checks when it starts and once a day (**Updates and About → Check for updates** turns this off). You find the same
buttons on the robot's **System** page inside the app, under **Software updates**. When a new
version is out, a strip under the tool bar says so, with **What's new** and **Update**. The app downloads the new
version, checks it, closes and opens again as the new version. Your settings stay.

The Windows app also brings the phone app up to date: on the **Phones** page, every phone connected by USB or Wi-Fi
gets the new version with one click.

## The phone app

The app checks once a day (**Settings → Updates → Check for updates** turns this off) and tells you when a new
version is out. **What's new** shows the changes, **Update** downloads it and opens Android's installer, which asks
you to confirm. Your robot, password and settings stay.

## The robot

The robot software shows its version in both apps: **Settings → Robot** on the phone, the **Updates and
About** page and the robot's **System** page in the Windows app. When a newer version is out, both apps tell you, at home and away.

You can start the update **from anywhere** in both apps: on the robot's Wi-Fi, through your VPN or through your relay. A
robot that still runs a version before 1.7.0 needs one update at home first. While the robot isn't on its dock, is
cleaning or has too little charge, the button is locked and says why.

Before you update:

- The robot is **on its dock and charging**, switched on, and not cleaning or being driven.
- Its battery is at 20% or more.

**From the phone:** **Settings → Robot → Update the robot**. The robot downloads the update itself, so it
needs the internet.

**From the Windows app:** **Update the robot** on the strip, on the **Updates and About** page or on the **System** page. At home it opens **Set up
robot**: the app downloads the update, checks it and sends it to the robot over your Wi-Fi, so the robot itself doesn't
need the internet. Away from home it asks you once on the same page, and then the robot downloads the update itself,
like with the phone app.

Either way, the robot checks that the update is a signed H Better Bot release, installs it beside the version it runs
now and restarts into it: about a minute without the app. Then the app shows the new version; with the password saved
in the app it signs in again by itself. If the new version doesn't start, the robot goes back to the one before by
itself.

**Don't switch the robot off or lift it off its dock while it updates.**

The robot never installs an older version than the one it runs, and never anything that isn't signed for H Better Bot.
That is why starting an update from outside is safe: whoever is signed in can only tell the robot to fetch our newest
signed release, not hand it a file.
