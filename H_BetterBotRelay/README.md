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

**2. Install Docker on the server.** Sign in to the server and run:

```
curl -fsSL https://get.docker.com | sudo sh
```

**3. Copy this folder to the server and start the setup** with your own address:

```
cd relay
sudo ./setup.sh robot.example.com
```

After about a minute it prints a **text for the robot** and a **link for your browsers**.

**4. Connect the robot.** At home, open the robot's page, go to *System > Remote access*, and paste the text. A few seconds later the
page says that the robot is connected.

**5. Connect your devices.** Open the link once in the browser of every phone or computer that may use the robot. From then on
`https://robot.example.com` is enough. In the app, the remote connection is set up on the same page of the robot.

**6. Try it.** Switch the phone's Wi-Fi off and open the address over mobile data. You should see the robot's sign-in page.

## Keep it private

The text and the link work like a key to your home: whoever has the link reaches the sign-in page of a machine with a camera.

- Send the link only to your own devices.
- Somebody without the key gets an empty "not found" page, whatever they try.
- Changing the password, updates and the system pages only work at home. The relay never passes them on, not even with the key.
- Lost a phone, or sent the link to the wrong person? `sudo ./setup.sh --new-keys` locks everybody out and prints new ones. Paste the new
  text into the robot and open the new link on your devices.
- Keep the server up to date. On most systems: `sudo apt update && sudo apt upgrade`.

## Everyday things

Run these in the `relay` folder.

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
