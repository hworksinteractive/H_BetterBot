# Troubleshooting

**The app can't find the robot.** Phone and robot must be on the same Wi-Fi (or the VPN must be on). Check the
robot's address in your router and type it in by hand. When it worked before, the router may have given the robot a new
address: tap **Find my robot** (phone) or **Find robot** (Windows). Some routers keep guests or "IoT" networks apart.

**"This robot only answers on the home network or through your VPN".** You reached the robot from a public address,
for example through a port forward. Use a VPN or a relay instead.

**"Too many wrong passwords".** After five wrong passwords the robot waits before it takes the next one, up to
15 minutes. From home your own phone is not affected by guesses from outside.

**The camera or driving says it is off "for access from outside the home".** Switch it on at home under
**System → Remote access**.

**Very high and Custom are gone.** A firmware update or a reset put the robot's original pump settings back. Unlock
them again (the robot must be on its dock).

**The robot thinks it is stuck, but it isn't.** Its edge sensors look for a drop in the floor. A dark mat, a threshold or
the foot of a table can look like one, and then the robot backs off every time you drive forward and can't go to its dock.
If you can see that it is free: open the remote control, arm the controls and switch on **Bypass sensors**. While you hold
a button the robot then drives on, for up to 15 seconds per press. Drive it onto open floor, disarm, and send it to its dock.
The switch goes off by itself when you disarm. With it on, nothing stops the robot at stairs or real obstacles, so never use
it to force the robot through, or near stairs, children or pets.

**The robot stands in a room after a drive.** It stays where you drove it, also when the connection dropped. Send it home
with **Dock**. When its battery gets down to 15%, it drives home by itself.

**Talk stays quiet or misses words.** The robot is as loud as its volume in the SwitchBot app. Right next to the robot, parts
of your voice are left out so that it doesn't start to howl: go into another room or speak closer to the microphone. On a
PC, look below the switch which microphone is chosen: with a silent one, the app says so.

**SSH is off again.** It turns itself off 24 hours after you switch it on (**System → SSH access**, at home only). Updates
don't need it.

**Something else.** Open an issue in this repository with what you did, what you expected, and the robot's version
from **System → Software updates** on its page. Please never post passwords, setup texts or keys.
