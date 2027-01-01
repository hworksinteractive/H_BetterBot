# Your own relay (optional)

The relay lets you open your robot in a browser or in the app from anywhere, without a VPN on the phone. It runs on a server that
belongs to you. Nothing goes through a server of ours.

```
phone or PC  ---- HTTPS ---->  your relay  <---- tunnel ----  robot at home
```

The robot calls the relay, not the other way round. You don't open a port at home for the robot.

**Do you need it?** Most people don't. A VPN app such as Tailscale is easier to set up, and nothing is reachable from the internet. Take
the relay if you want a normal web link, or if you can't install a VPN app on the devices you use.

## What you need

| | |
|---|---|
| A server that is always on | A small rented Linux server (VPS) with 1 GB of memory is plenty. A home server works too if your router can forward ports 80 and 443 to it. Some internet providers don't allow that; then take a VPS or the VPN |
| An address | A domain or subdomain that points to the server, for example `robot.example.com`. Free dynamic DNS names work as well |
| The robot | With the H Better Bot software and **a password set**. The relay is one door, the robot's password is the second one |

Ports 80 and 443 must be free. If the server already runs a website, use another server for the relay.

## Set it up

**1. Point the address to the server.** At the company where you have the domain, add an `A` record for `robot.example.com` with the
server's IP address. This can take a few minutes. On a home server, forward the ports 80 and 443 (TCP) in your router to it.

**2. Sign in to the server and install Docker.** On your PC open a terminal (on Windows: PowerShell) and type `ssh root@` followed by the
server's IP address. The company you rent the server from gave you the name (often `root`) and the password. Then run this on the server:

```
curl -fsSL https://get.docker.com | sudo sh
```

If it says that `sudo` is not found, leave that word out, here and below.

**3. Download the relay and start the setup**, still on the server, with your own address in the last line:

```
sudo apt install -y git
git clone --depth 1 https://github.com/hworksinteractive/H_BetterBot.git
cd H_BetterBot/H_BetterBotRelay
sudo ./setup.sh robot.example.com
```

The first line is for Ubuntu and Debian. On other systems install `git` the way you install programs there.

After about a minute it prints a **text for the robot** and a **link for your browsers**.

**4. Connect the robot.** At home, open the robot's page, go to *System > Remote access*, and paste the text. A few seconds later the
page says that the robot is connected.

**5. Connect your devices.** Open the link once in the browser of every phone or computer that may use the robot. From then on
`https://robot.example.com` is enough. For the app, open *System > Connect a phone or computer* on the robot's page at home and scan the code
with the app: it then knows the relay too. The camera and driving are off from outside until you switch them on under *Remote access*.

**6. Try it.** Switch the phone's Wi-Fi off and open the address over mobile data. You should see the robot's sign-in page.

## Keep it private

The text and the link work like a key to your home: whoever has the link reaches the sign-in page of a machine with a camera.

- Send the link only to your own devices.
- Somebody without the key gets an empty "not found" page, whatever they try.
- The password, the system pages and sending the robot a file only work at home. The relay never passes them on, not even with the key.
  From outside, the apps can only tell the robot to fetch our newest signed release.
- Lost a phone, or sent the link to the wrong person? `sudo ./setup.sh --new-keys` locks everybody out and prints new ones. Paste the new
  text into the robot and open the new link on your devices.
- Keep the server up to date. On most systems: `sudo apt update && sudo apt upgrade`.

## Everyday things

Sign in to the server, type `cd H_BetterBot/H_BetterBotRelay`, then run what you need:

| | |
|---|---|
| Show the text and the link again | `sudo ./setup.sh` |
| Change the address | `sudo ./setup.sh new.example.com`, then paste the new text into the robot |
| Update | `sudo docker compose pull && sudo docker compose up -d` |
| Stop | `sudo docker compose down` |
| Remove everything | `sudo docker compose down --volumes`, then delete the folder |

The relay starts by itself after a restart of the server.

## If something does not work

| You see | What to do |
|---|---|
| "Permission denied" or "command not found" when you start the setup | Start it with `sudo sh setup.sh robot.example.com` |
| An empty "not found" page (404) | The relay works, but this browser doesn't have the key. Open the connect link once. If it still says so, the key was changed: `sudo ./setup.sh` shows the current link |
| "The robot is not connected to the relay right now." | The robot is off, has no Wi-Fi, or has an old text. Look at *System > Remote access* on the robot, paste the text again |
| The browser warns about the certificate, or no page at all | The address doesn't point to this server yet, or port 80 or 443 is closed. Check the `A` record and the firewall (some VPS companies have their own in the control panel). Then `sudo docker compose restart caddy`, and look at `sudo docker compose logs caddy` |
| "Port is already allocated" or "already in use" | Another web server runs on this machine. Stop it, or use another server |
| The picture stutters | The upload of your internet line at home is the limit. Lower the picture quality on the robot's page |

## How it works

Two small programs run in Docker. [Caddy](https://caddyserver.com) takes the HTTPS connections, gets the free certificate and checks the
relay key: 64 random characters, sent by the app as the header `X-Relay-Key`, or kept by the browser in a cookie that scripts can't read.
[chisel](https://github.com/jpillora/chisel) holds the tunnel the robot dials. The robot knows the fingerprint of the relay's key, so it
talks to no other server, and its login can open one port inside the relay and nothing else. That port is not reachable from outside.

The relay stores no pictures, no runs and no accounts. It keeps the certificate, the two keys and small technical logs.
