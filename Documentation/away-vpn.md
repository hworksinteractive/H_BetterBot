# Away from home with a VPN (recommended)

A VPN puts your phone "at home" wherever you are. The app keeps using the robot's home address, nothing on your
router is opened, and nothing about the robot is reachable from the internet.

This guide uses [Tailscale](https://tailscale.com), which is free for personal use. Other VPNs work the same way
(WireGuard on your router, ZeroTier, NetBird).

We use [our own relay](away-relay.md) for our robot, so this guide follows Tailscale's own instructions and hasn't been
tried by us step by step. If a step looks different for you, please [open an issue](../../../issues).

## What you need

- A free Tailscale account.
- The Tailscale app on your phone (and on any PC you want to use away from home).
- **One device at home that is always on** and can run Tailscale: a Home Assistant box (Tailscale add-on), a
  Raspberry Pi, a NAS, or a PC that never sleeps. The robot itself does not run Tailscale; this device shares the
  robot's address with your phone.

## Set it up

1. Install Tailscale on the always-on device and sign in.
2. Let it share **only the robot's address**. On a Linux device or a Raspberry Pi:

   ```sh
   sudo tailscale set --advertise-routes=<robot-address>/32
   ```

   In the Home Assistant add-on, put `<robot-address>/32` under *Advertise routes*. On Windows, see Tailscale's
   *subnet router* guide.
3. Open the [Tailscale admin console](https://login.tailscale.com/admin/machines), find that device, open
   **Edit route settings** and approve the route.
4. Install Tailscale on your phone and sign in with the same account. Leave it switched on.
5. Done: the H Better Bot app now reaches the robot at its home address from anywhere.

## Good to know

- Invite only people you would also let onto your home Wi-Fi: through the VPN they count as being at home.
- Android runs one VPN at a time. If you use another VPN app, it replaces Tailscale while it is on.
- Over the VPN the camera runs at home quality, about 300 KB per second: keep an eye on your mobile data.
