<p align="center"><img src="H_Common/Branding/H_BetterBotLogo.png" width="120" alt="H Better Bot"></p>

# H Better Bot

**An unofficial alternative to the SwitchBot app for the SwitchBot S20 robot vacuum, developed by H Software, a brand of
H Works Interactive.**
Drive the robot like an RC car from your PC or your phone while you watch its live camera, at home or from anywhere,
and clean deeper with stronger mopping and up to five passes.

H Better Bot replaces the everyday controls of the official app with deeper ones. It runs as a Windows app, an Android app
and the robot's own web page, at home or through your own server when you're away. It is free and open source.

**Who made it, and why?** H Better Bot is a hobby side project. The H Software team made it for our own SwitchBot robots and
shares it as it is. It is an unofficial app: we are not affiliated with SwitchBot, and SwitchBot doesn't back, endorse or
support it.

<p align="center"><img src="Documentation/images/windows-app.jpg" width="100%" alt="The Windows app: the dashboard, the cleaning options, what each water level does, the map, remote control with the camera, the System page and the tray menu"></p>
<p align="center"><img src="Documentation/images/android-app.jpg" width="100%" alt="The Android app: Home, the cleaning options, custom water, the water levels, the map, driving with the camera and the light on, and Settings"></p>

**Found a bug or have an idea?** Join our [Discord](https://hworksinteractive.com/discordinvite) and tell us, or
[open an issue](../../issues) here on GitHub.

## What it does

- **The robot's camera.** Watch the live picture while the robot cleans, take pictures and record videos.
- **Drive mode.** Steer the robot like an RC car while you watch its camera, with the headlight on when it's dark.
  Drive it from your PC with the keyboard or from your phone, at home or from anywhere, with the vacuum on or off while
  you drive. When it thinks it is stuck but you can see that it isn't, *Bypass sensors* lets you drive it out by hand.
- **Talk through the robot.** Switch on *Talk* while you drive and the robot says what you say, from its own speaker. It
  works at home and from anywhere, but only in one direction: the robot has no microphone.
- **Even mopping, no streaks.** Have you noticed the lines your S20 leaves on the floor after it mops? Even on
  SwitchBot's highest water level (two drops) the mop never gets wet all the way across, so it leaves streaks instead of
  one even trail, on any floor. And the SwitchBot app has no setting for more water. H Better Bot controls the pump
  itself: *High* and *Very high* are our own tuned settings that soak the whole mop evenly, so the floor dries
  without lines. *Custom* lets you choose how long each squirt lasts and how many seconds pass before the
  next one. The robot refuses settings that would flood the floor, and the original water settings can be put back at
  any time.
- **Up to five passes.** The SwitchBot app stops at two. Choose 3 to 5 passes for a more thorough clean: after two passes
  the robot washes its mop, charges first if the battery is under 40%, and cleans the same rooms again.
- **Real apps, not only a browser page.** A Windows app with updates from GitHub built in, which also installs
  the robot software and the phone app for you, and an Android app. The Windows app sits in the tray, next to the clock,
  and can start with Windows, so the vacuum is one click away on your PC, just like on your phone. An iPhone app is planned.
- **At home or from anywhere.** On your home Wi-Fi it talks to the robot directly. Away from home it works through your
  own VPN, or your own home server or VPS as a relay. Nothing goes through our servers.
- **Keeps the SwitchBot cloud.** The SwitchBot app and its schedules keep working side by side. You
  don't have to choose. While the cloud is connected, the robot's own settings (auto-empty, drying, carpet boost,
  obstacle avoidance, child lock, volume and a few more) are shown but locked: those are changed only in the official
  SwitchBot app. They can be changed from H Better Bot only if you
  [turn off the SwitchBot cloud](Documentation/switchbot-cloud.md).
- **Your map, your way.** Rename, merge and split rooms, set floor types, draw no-go zones and choose the room order.
  With the SwitchBot cloud connected the map stays editable, and your changes show up in the SwitchBot app as well.
- **Cleaning history.** Every run is kept with the path the robot drove, in the apps and in the browser.
- **Works with Home Assistant** over MQTT.

## Inspired by Mundus

H Better Bot was inspired by [Mundus](https://github.com/bwees/mundus) by Brandon Wees, the project that first gave the
S20 local control from a web page at home. We wrote our code from scratch and went much deeper: the live camera, RC
driving, control over the pump and more passes. H Better Bot also adds a real Windows app and a real Android app, and it
works away from home too, through your own VPN or our relay on your own VPS or home server.

## Before you start

You need:

- A **SwitchBot S20**. We tested on firmware **1.1.074**. Some other SwitchBot robots might work too, see
  [Other SwitchBot robots](#other-switchbot-robots).
- A **USB stick** (everything on it is erased) and a way to plug it into the robot's USB-C port: a stick with a USB-C
  plug, or a USB-C adapter (OTG) or hub. For the first install only.
- A **Windows PC** for the Windows app. Any computer with a browser can use the robot's web page.
- An **Android phone** for the phone app (optional).
- About 30 minutes for the robot and the apps together.

### Other SwitchBot robots

**S10, S10 Plus, S20 Pro and S20 Mini.** We only have an S20, so it's the only robot we've tested. Its software also
carries the settings for the S10, S10 Plus, S20 Pro and S20 Mini, and most of it is the same for all of them. This is
what we expect there:

- **Should work:** cleaning, pause and dock, the map and rooms, suction, the water levels *Low*, *Medium* and *High*,
  driving, and Talk.
- **Not sure:** the camera. It may sit in a different place in the S10's software.
- **Won't work yet:** the water levels *Very high* and *Custom* on the S10, S10 Plus and S20 Mini. H Better Bot
  recognizes these robots and leaves their pump settings alone until we've checked them on a real one.

Do you have one of these, or another SwitchBot robot? Talk to us on [Discord](https://hworksinteractive.com/discordinvite)
or [open an issue](../../issues). We'd love to test it together with you and fix what doesn't work.

## Safety first

- **You do this at your own risk.** It runs on our own SwitchBot S20 every day, but that doesn't promise it will work
  on yours. Changing the robot's software may affect your warranty. H Better Bot is an unofficial hobby project: not
  affiliated with SwitchBot, and not backed or supported by them.
- **It doesn't change SwitchBot's own system.** That part of the robot stays read-only; everything H Better Bot adds
  lives in one separate layer. A factory reset of the robot removes all of it, and the robot runs only SwitchBot's own
  software again. You then set it up again in the SwitchBot app: maps, Wi-Fi and pairing start over. See
  [Going back to SwitchBot's software](Documentation/install-robot.md#4-going-back-to-switchbots-software).
- **During the first install, follow the steps in their order** and don't switch the robot off in between. The robot
  waits until you take the stick out, then it starts again by itself and finishes.
- **Drive only when you can see where the robot goes.** Drive mode does not promise to stop at stairs or obstacles,
  and with *Bypass sensors* on it won't. Use that switch only for a robot that you can see is free.
- **Strong mopping is a lot of water.** Try new water settings on a tiled floor first, and be careful with wood.
- **The robot has a camera in your home.** Set a strong password. Camera and driving from outside your home are
  off until you switch them on.

## Install

1. **Give the robot a fixed address.** In your router, reserve an IP address for the robot (often called *DHCP
   reservation* or *static lease*). Then the apps always find it at the same place.
2. **Install H Better Bot from a USB stick.** Download the Windows app from the
   [latest release](../../releases/latest), open it and choose **Install from a USB stick**. It prepares the stick for
   you (it erases it, so copy your files off first), tells you what to do on the robot, waits for the install and sets
   the robot's password. No Windows PC? See [the USB stick by hand](Documentation/install-robot.md).
   A robot that runs Mundus takes the same stick: H Better Bot switches Mundus off and takes its place. If Mundus turned
   the SwitchBot cloud off, turn it back on in Mundus first, so the robot's own cloud files are back in place.
3. **Install the phone app.** Download the `.apk` from the [latest release](../../releases/latest), or let the
   Windows app install it for you over USB or Wi-Fi. See [the phone app guide](Documentation/phone-app.md).
4. **Connect the phone.** On the robot's web page open **System**, find **Connect a phone or computer**, and scan the
   code with the app (**Scan code or paste a link**). Sign in with the robot's password once. At home the app's
   **Find my robot** finds it on the Wi-Fi by itself.

## Using it away from home

You have two choices. Neither one opens anything on your router.

- **A VPN (recommended).** Install [Tailscale](https://tailscale.com) (free for personal use) on your phone and on one
  device at home that is always on, and let that device share the robot's address. The app then works everywhere with
  the same address as at home. See [the VPN guide](Documentation/away-vpn.md).
- **Your own relay server.** If you have a small server or VPS, run our relay on it with Docker. You get a web address
  for the robot and no VPN app on the phone. See [the relay guide](Documentation/away-relay.md).

**Please do not forward a port on your router to the robot.** The robot then faces the whole internet with only its
password in front. H Better Bot refuses such connections by default.

## Water levels

*Low*, *Medium* and *High* work right away. *Very high* and *Custom* need the robot's pump settings changed once:
open the cleaning mode on the robot's page or in the app and choose **Unlock** while the robot rests on its dock. The
original settings are kept on the robot, and **System → Restore original water settings** puts them back.
See [the water guide](Documentation/water.md).

## Updates

The Windows app, the phone app and the robot all update from our GitHub releases, and every download is
checked against a signed list before it is installed. When there is a new version, the apps tell you; one click or
tap installs it. Both apps also show when the robot has an update waiting and can start it from anywhere, and
the Windows app updates the phone app on every connected phone. See [how updates work](Documentation/updates.md).

## Going back to SwitchBot's software

A factory reset takes H Better Bot off: the robot starts again with only SwitchBot's own software. See
[Going back to SwitchBot's software](Documentation/install-robot.md#4-going-back-to-switchbots-software).

## Troubleshooting

See [what to do when something doesn't work](Documentation/troubleshooting.md).

## Building from source

See [how to build it yourself](Documentation/building.md).

## License and credits

MIT License, see [LICENSE](LICENSE). The libraries it uses are in the [list of libraries](THIRD_PARTY_NOTICES.md).
SwitchBot and S20 are trademarks of their owner and are used here only to say which robot this software works with.
The names and logos of H Works Interactive, H Software, Discord and GitHub belong to their owners and aren't part of the
MIT License.
