# Water levels

The S20 wets its mop with short squirts from a small pump. A water level decides how long each squirt lasts and how
long the robot waits before the next one.

| Level | What it is |
|---|---|
| Low | The SwitchBot app's one drop: a 0.2 second squirt every 40 seconds. |
| Medium | The SwitchBot app's two drops: a 0.2 second squirt every 30 seconds. |
| High | The robot's own High waits 50 seconds between squirts. With the extra levels unlocked it is our tuning: a 0.2 second squirt every 10 seconds. |
| Very high | Curated by us, our pick for mopping: a 0.2 second squirt every 8 seconds. Plenty of water for a really clean floor, and the trips back to refill stay reasonable. |
| Custom | Your own setting: you choose the squirt (0.1 to 1 second) and the wait (6 to 60 seconds), within the limits below. |

The info button next to the cleaning mode shows each level with the timing your robot really uses, and about how long a
full tank lasts with it.

## Unlocking Very high and Custom

These two need a change in the robot's own pump settings. With the robot **resting on its dock**, open the cleaning
mode and choose **Unlock**. The robot restarts its motors for a few seconds, checks that the new settings were
loaded, and goes back to the old ones by itself if anything goes wrong. The original settings are kept on the robot.

## Limits

How often the pump squirts matters more than how long: each squirt costs about the same water however short it is.
The robot therefore refuses any setting wetter than a 0.2 second squirt every 6 seconds. The app shows about how long
a full tank lasts with your setting; we worked that out from two tank tests, so yours may differ by a few minutes.

Wet floors can be slippery and too much water can harm wood. Try a new setting on tiles first.

## Putting the original settings back

**System → Restore original water settings.** Very high and Custom disappear until you unlock them again; a stored
level above High goes back to High. If a SwitchBot firmware update replaces the pump settings, H Better Bot notices
and switches a stored Very high or Custom back to High by itself.
