#!/bin/sh
# Sets the relay up and prints the two things you need afterwards: the text for the robot and the link for your browsers.
#   ./setup.sh robot.example.com     the first time (your own address)
#   ./setup.sh                       show both again
#   ./setup.sh --new-keys            lock everybody out and make new ones (a lost phone, a link sent to the wrong person)
set -eu
cd "$(dirname "$0")"
umask 077

fail() { echo; echo "Stopped: $*" >&2; exit 1; }
random() { head -c 32 /dev/urandom | od -An -v -tx1 | tr -d ' \n'; }
saved() { sed -n "s/^$1=//p" .env 2>/dev/null | head -n 1; }

command -v docker >/dev/null 2>&1 || fail "Docker is not installed. See step 2 in README.md."
docker compose version >/dev/null 2>&1 || fail "Docker is there, but not its 'compose' part. See step 2 in README.md."
docker info >/dev/null 2>&1 || fail "Docker does not answer. Start it, or run this script with sudo."

HOST=$(saved RELAY_HOST)
KEY=$(saved RELAY_KEY)
FRESH=no
case "${1:-}" in
	--new-keys) [ -n "$HOST" ] || fail "nothing is set up yet, start with ./setup.sh robot.example.com"; FRESH=yes ;;
	-*) fail "unknown option $1" ;;
	?*) HOST=$1 ;;
esac
if [ -z "$HOST" ]; then
	printf "The address of this relay (for example robot.example.com): "
	read -r HOST
fi
HOST=$(printf '%s' "$HOST" | tr 'A-Z' 'a-z' | sed 's,^https*://,,; s,/.*$,,')
printf '%s' "$HOST" | grep -Eq '^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$' || fail "'$HOST' is not an address like robot.example.com"

mkdir -p secrets
if [ -z "$KEY" ] || [ "$FRESH" = yes ]; then KEY=$(random); fi
printf 'RELAY_HOST=%s\nRELAY_KEY=%s\n' "$HOST" "$KEY" > .env

# The robot's login may open this one port inside the tunnel and nothing else.
if [ ! -s secrets/password ] || [ "$FRESH" = yes ]; then random > secrets/password; fi
PASSWORD=$(cat secrets/password)
printf '{ "robot:%s": ["^R:0\\\\.0\\\\.0\\\\.0:41000$"] }\n' "$PASSWORD" > secrets/users.json

if [ ! -s secrets/tunnel.key ]; then
	docker compose run --rm --no-deps -T -v "$PWD/secrets:/new" tunnel server --keygen /new/tunnel.key >/dev/null 2>&1 || fail "could not make the tunnel's key (docker compose run failed)"
fi

echo "Starting the relay ..."
docker compose up -d --quiet-pull || fail "Docker could not start it. If a port is 'already in use', another web server runs on this machine."
docker compose restart tunnel >/dev/null 2>&1

FINGERPRINT=
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
	FINGERPRINT=$(docker compose logs --no-log-prefix tunnel 2>/dev/null | sed -n 's/.*Fingerprint \([A-Za-z0-9+/=]*\).*/\1/p' | tail -n 1)
	[ -n "$FINGERPRINT" ] && break
	sleep 1
done
[ -n "$FINGERPRINT" ] || fail "the tunnel does not start, look at: docker compose logs tunnel"

# 404 is right: the relay is up and shows nothing to somebody without the key.
ANSWER=000
if command -v curl >/dev/null 2>&1; then
	echo "Waiting for the HTTPS certificate (up to a minute) ..."
	for _ in 1 2 3 4 5 6 7 8 9 10 11 12; do
		ANSWER=$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "https://$HOST/" || true)
		[ "$ANSWER" = 404 ] && break
		sleep 5
	done
fi

TEXT=$(printf '{"v":1,"relayUrl":"https://%s","relayKey":"%s","tunnelUrl":"https://%s/tunnel","user":"robot","password":"%s","remote":"R:0.0.0.0:41000:127.0.0.1:8080","fingerprint":"%s"}' \
	"$HOST" "$KEY" "$HOST" "$PASSWORD" "$FINGERPRINT" | base64 | tr -d '\n=' | tr '+/' '-_')

echo
if [ "$ANSWER" = 404 ]; then
	echo "The relay is running and has its certificate."
else
	echo "The relay is running, but https://$HOST could not be checked from here (answer: $ANSWER)."
	echo "Open it in a browser. An empty 'not found' page is right. Anything else: see \"If something does not work\" in README.md."
fi
cat <<END

1) FOR THE ROBOT. At home, open the robot's page, go to System > Remote access and paste this text:

HBB1.$TEXT

2) FOR YOUR BROWSERS. Open this link once on every phone or computer that may use the robot:

https://$HOST/connect?key=$KEY

Both are private, like the key to your home. ./setup.sh shows them again, ./setup.sh --new-keys makes new ones.
END
