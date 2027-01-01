# Away from home with your own relay server

If you have a small Linux server or VPS with Docker and a domain name, you can run our relay on it. The robot dials
out to the relay, so nothing on your router is opened, and you get a web address for the robot without a VPN app.

The relay is in the [`H_BetterBotRelay/`](../H_BetterBotRelay/README.md) folder of this repository, with its own step-by-step guide. In short:

1. Point a domain name at your server and run `./setup.sh` from the `H_BetterBotRelay/` folder.
2. It prints one **setup text** that starts with `HBB1.`.
3. At home, open the robot's web page, go to **System → Remote access**, paste the setup text and press
   **Connect to the relay**.
4. Open **System → Connect a phone or computer** and scan the code with the app again: it now holds the relay's
   address and key too.
5. If you want the camera and driving from outside, switch on **Camera from away** and **Driving from away** on the
   same page.

Only paste a setup text from a relay **you** run: whoever runs the relay can reach your robot's sign-in page.

