# The Windows app

The Windows app shows the robot's own page in a window of its own, finds the robot on your network, installs and
updates the phone app, installs H Better Bot on a robot and updates it, and keeps the robot one click away next to the
clock.

## Install

Download `H_BetterBot-<version>-win-x64.zip` from the [latest release](../../../releases/latest), unzip it into a folder
of your own (Documents or Desktop, not Program Files, so it can update itself) and run `H_BetterBot.exe`.

**"Windows protected your PC":** the app is not signed with a paid certificate, so Windows does not know it yet.
Choose **More info → Run anyway**. On some Windows 11 PCs *Smart App Control* blocks unsigned apps completely; then
use the robot's web page in your browser instead. Every release lists the files' SHA-256 checksums so you can check
your download.

The app shows the robot's page with Microsoft's **WebView2**, which comes with Windows 11 and most Windows 10 PCs.
If it is missing, the app says so and links to Microsoft's download.

## The first start

The app looks for robots on your network (a few seconds). Choose **Open** next to yours, or type its address, or
paste the connect link from the robot's page (**System → Connect a phone or computer → Copy**). A link that also
carries your relay lets the app reach the robot away from home; the app shows both addresses before it uses them.

Then type the robot's password once. With **Remember it on this PC** the app keeps it in Windows' own password
store (*Control Panel → Credential Manager → Windows Credentials*, listed as "H Better Bot/…"); it is only ever sent
to the robot. The app signs the robot's page in with it, so you don't type it again there.

The app also remembers which robot it signed in to (the robot's own id). If a different
robot answers at the same address, for example on another network, the app sends it nothing and says **A different
robot answers here**. Back on your own network it works again by itself. Reset or replaced your robot? Choose **Sign in
again** and type its password.

Did your router give the robot a new address? Choose **Find robot**: the list marks it as **Your robot**. Its name and
your relay stay; you type its password once more.

## The window

- One bar on top instead of a Windows title bar: the pages of the robot (**Dashboard**, **Map**, **Remote Control**,
  **System**), its state and battery, **Phones**, full screen (F11) and the menu. Drag the window by the bar, double-click
  it to maximize.
- The menu has **Set up robot**, **Find another robot**, **Open in Chrome** (or **Open in browser** when Chrome isn't
  installed), **Sign out**, **Pictures and videos**, **Start with Windows**, **Check for updates**, **About** and **Quit**.
- Below: the robot's own page, the same one your browser shows. Inside the app its **System** page also has the update
  buttons for the app and the robot.
- **Talk** on **Remote Control** plays your voice from the robot while the controls are armed. Choose the microphone right
  below the switch; the app listens only while Talk is on. In a browser it works only over https, not at the robot's own
  address at home.
- If the robot doesn't answer, the app says so instead of showing an error page, and tries again every few seconds.
- **Sign out** forgets the robot's password on this PC and shows the app's sign-in again.
- Closing the window keeps the app running next to the clock. **Quit** ends it.

## Next to the clock

The icon shows the robot's state with a small mark: none when it is docked or resting, a red dot while it cleans,
an amber dot when it is paused or can't be reached, a warning sign when it needs attention. Hover over it for the
state, click it to open the window. Right-click it for **Open**, **Start cleaning**, **Dock**, **Check for
updates**, **Start with Windows** and **Quit**.

**Start with Windows** is off until you switch it on. Then the app starts quietly next to the clock when you sign
in to Windows.

## Phones

**Phones** lists every Android phone this PC can see, which version of the app it has, and **Install** or **Update**
per phone (**Update all** when several are behind).

The first time, the app asks before it downloads Google's *Android platform tools* (adb) from Google. They are not
part of our download and are kept in the app's own folder.

**Add a phone** shows the steps for both ways:

- **USB cable:** switch on *Developer options* (Settings → About phone → Software information → tap *Build number*
  seven times), then *USB debugging*, plug the phone in and tap **Allow** on the phone.
- **Wi-Fi:** phone and PC on the same Wi-Fi, *Developer options → Wireless debugging* on, then *Pair device with
  pairing code*: type the address, port and code the phone shows. Paired phones are remembered.

After a first install, open H Better Bot on the phone and scan the connect code on the robot's System page.

## Set up robot

Updates H Better Bot on a robot. It works only at home, on the robot's network; away from home, your robot's update is on
the **Updates and About** page. A robot without H Better Bot gets it from **Install from a USB stick**.

1. **Find:** the robot from the list, or its address.
2. **Check:** the app reads what the robot runs before it changes anything. It stops when the robot doesn't run
   H Better Bot (then it offers **Install from a USB stick**), or when the robot is already up to date.
3. **Sign in** with the robot's password.
4. **Install:** the robot must rest on its dock. The app downloads the robot's files, checks them against the
   release's signature, sends them, waits for the restart and checks the new version.

If the new version doesn't start, the robot goes back to the one before by itself, and the app tells you so.

## Updates

The app checks this project's GitHub releases when it starts and once a day (switch it off on the **Updates and
About** page). A new version shows a strip under the top bar: **What's new**, **Update now**, **Later**. Every
download is checked against the project's signature before it is used; a download that fails the check is thrown
away and nothing changes.

When the robot runs an older version than the newest release, the strip says **H Better Bot x is ready
for the robot** with **Update the robot**, and the **Updates and About** page shows it under **Robot software**. The robot's
**System** page has the same buttons under **Software updates**, once the robot runs 1.7.1 or newer.
At home, Update the robot opens **Set up robot**: the PC downloads and checks the files and installs them as above. Away
from home the robot is asked to download and install the update itself. See [Updates](updates.md).

## When something goes wrong

The app keeps a short log of unexpected errors in `%LOCALAPPDATA%\H_BetterBot\error.log`. Attach it when you
[report a problem](../../../issues). Its settings and downloads are in the same folder; quit the app and delete the
folder to reset it (a saved password stays in Windows' Credential Manager until you choose **Sign out** or remove it there).
