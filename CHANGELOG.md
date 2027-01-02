# Changelog

All notable changes to H Better Bot are listed here. Versions follow [Semantic Versioning](https://semver.org/).
The robot software, the phone app and the Windows app share one version number and belong together: update all three.

## 1.7.3 (2027-01-02)

**Fixed**

- The water levels *Very high* and *Custom* can be switched on now. In every version before this one, *Unlock* ended with
  an error and the robot kept its own levels. Changing *Custom* and *Restore original water settings* had the same
  problem. Nothing on the robot was damaged by it.

**Other SwitchBot robots**

- The robot software now recognizes an S10 and uses its own name and settings. We haven't tried it on a real one yet.
  The README says what we expect to work on the S10, S10 Plus, S20 Pro and S20 Mini, and how you can help us test.

## 1.7.2 (2027-01-02)

**New: talk through the robot**

- **Talk**, a new switch in Remote Control (RC in the phone app): while it is on, the robot says what you say, from its
  own speaker. In the phone app and the Windows app, at home and from anywhere. It is off until you switch it on, and
  goes off with the controls.
- The Windows app lets you choose the microphone, and says so when the chosen one gives no sound.
- It works in one direction only, because the robot has no microphone. Right next to the robot it leaves out parts of your
  voice, so that it doesn't start to howl.
- The robot's own voice is silent while the controls are armed.

**Driving**

- The robot stays where you drove it. It no longer drives back to its dock by itself after a drive, except when its
  battery gets down to 15%.
- **Dock** has its own button: below the arrows in the phone app, below Arm controls on the robot's Remote Control page.

## 1.7.1 (2027-01-01)

**The Windows app**

- The robot's System page starts with **Software updates**: the version of the robot and of the app, Check for updates,
  What's new and the update buttons, like in the phone app's Settings. Updates and About keeps them too.

**The robot**

- Driving: when the connection drops while you drive, the robot stops within a second, and if it started on its dock it
  drives back there by itself about a minute later. Before, a slow answer inside the robot could leave it standing in the
  room. It also finds its way back after a restart of our software in the middle of a drive.
- The System page shows when somebody away from home is watching the camera or driving, and since when.
- SSH turns itself off 24 hours after you switch it on. Updates never need it. If it was on before this update, it goes off
  24 hours after it.
- Camera or driving already taken: the message now says that somebody else is using it.

**The phone app**

- Settings shows when SSH turns itself off.
- Check now gives up sooner when GitHub doesn't answer, instead of searching for a long time.

## 1.7.0 (2027-01-01)

**The phone app and the Windows app**

- **Update the robot from anywhere.** The button works away from home too, through your relay or VPN. While the robot isn't
  on its dock, is cleaning or has too little charge, the button is locked and says why. A robot that still runs an older
  version needs this one update at home; after it, updates work from anywhere.

**The phone app**

- Check now in Settings: a new version opens right away, with what's new and Update now. Updates stays where it is instead
  of moving to the top of the page.
- Opening Settings while a new version waits shows it at once, also when the page was scrolled down before.
- Fixed: unlocking Very high and Custom water, or changing Custom water, away from home made the app forget your relay.
- Fixed: after a change from Wi-Fi to mobile data, Check now could wait and then say that GitHub can't be reached.

**The Windows app**

- Updates and About: Check for updates stands beside the app's version, and Update now comes up in the same place.

**The robot**

- Takes the go for an update from outside the home too, from somebody who is signed in. It still installs only our newest
  signed release, and only on its dock. Installing files sent to it stays at home only.

**Your own relay**

- The guide now has every command, from signing in to the server to the running relay.

## 1.6.8 (2027-01-01)

**The phone app and the Windows app**

- They say who made H Better Bot and why: a hobby side project by H Software, a brand of H Works Interactive, made for our
  own SwitchBot robots. Unofficial, not affiliated with SwitchBot, and not backed or supported by them.

**The robot**

- Nothing new, only the version number.

## 1.6.7 (2027-01-01)

**The phone app and the Windows app**

- Our studio's footer at the end of *Settings* (phone) and *Updates and About* (Windows), with three buttons: Discord,
  GitHub and email. Use them for help, bugs and ideas.
- "What's new" shows plain sentences: no more web addresses or table marks in the text.

**The robot**

- Nothing new, only the version number. All three parts always have the same one.

## 1.6.6 (2027-01-01)

First public release.

**The robot**

- Live camera, driving by hand, and every cleaning mode of the SwitchBot S20 from your own network: vacuum, mop, vac and
  mop, vac then mop, four suction levels, whole home, rooms in the order you choose, or an area you draw.
- *Bypass sensors* while driving: for a robot that thinks it is stuck although you can see it isn't. Off until you switch
  it on, and off again after every drive.
- Up to five water levels. Low and Medium are SwitchBot's own, High and Very high are tuned by us, and Custom sets how
  long the pump runs and how long it waits.
- Up to five passes: after two passes the robot washes its mop, charges first if the battery is under 40%, and cleans the
  same rooms again. If the battery runs low, it charges at its dock and carries on. Stop, Dock or another clean cancels
  the rest.
- The map: rename, merge and split rooms, floor types, no-go zones, the trail while it cleans, and a history of past cleans.
- The robot's own settings (auto-empty, drying, carpet boost, child lock, volume and more) as switches. While the
  SwitchBot cloud is on they are locked and show how the robot is set; with the cloud off you change them here.
- When the robot stops somewhere or misses something (stuck, a brush blocked, a water tank empty), the apps say what is
  wrong and what to do.
- Works with Home Assistant over MQTT, with the SwitchBot app's names for the cleaning type.
- H Better Bot never changes SwitchBot's own system: everything it adds sits in one separate layer, and a factory reset
  of the robot removes it completely.

**The apps**

- Windows: the robot's page in its own window, a tray icon by the clock, an optional start with Windows, and one place
  that prepares the install stick, updates the robot and installs the phone app over USB or Wi-Fi.
- Android: finds the robot on the Wi-Fi or scans its code, and signs in once.
- Away from home through your own VPN or your own relay server.

**Installing and updating**

- One USB stick installs everything, also on a robot that runs Mundus: H Better Bot switches Mundus off at its first start.
- The robot, the phone app and the Windows app update from our GitHub releases. The robot installs only signed releases, next
  to the version it runs, and goes back by itself if the new one doesn't start.
- Every download is listed with its SHA-256 checksum in `SHA256SUMS`, signed in `SHA256SUMS.sig`.

**Safety and privacy**

- Too many wrong passwords in a row have to wait, and a changed password signs every device out.
- The robot has its own random id. The apps remember the robot they signed in to and send nothing, not the password and
  not the sign-in, to a different robot that answers at the same address.
- Commands an MQTT broker kept from earlier are ignored, and lines typed straight at the robot's control program need
  `allowTerminalCommands`.
