#!/bin/sh
# A stick install rehearsed in a container: the robot's own two install steps (develop_config of its usb_event_proc.sh
# and S99developer, read from a robot with firmware 1.1.074, the same in 1.1.069; without their sounds and unmount, a
# restart = the next step called), then our boot hook and the real program: on a new robot, on one like ours after online updates (the program in
# slots, a password and MQTT settings saved, an update marker left), with an update that never comes up, and with a
# power cut while the robot unpacks the stick. H_InstallRehearsal.py starts it.
# Prints PASS / FAIL lines, exit 1 on any FAIL.
set -u
WANT=$1
MODEL=$2 # /meta/model: W-S20, W-S10
DIR=/opt/wlab/sweepbot/hbetterbot
# the program takes a loopback caller for its relay tunnel (no home-only routes): ask from the home network
API=http://$(hostname -i):8080/api
PASSWORD=rehearsal-password
fails=0
check() {
	if eval "$2"; then echo "PASS $1"; else echo "FAIL $1"; fails=$((fails + 1)); fi
}
field() { grep -o "\"$1\":[^,}]*" | head -1 | cut -d: -f2- | tr -d '"'; }

adduser -D wlab
mkdir -p /mnt/developer /data /overlay /meta
echo $MODEL >/meta/model
echo one >/overlay/app1.img
echo two >/overlay/app2.img

# a start with the stick in: usb_event_proc.sh. $1 = what ends its wait for the stick to come out: "out" (taken out, it
# restarts by itself) or "dead" (its sound fails after a minute, seen on a real robot: it ends without a restart)
unpack() {
	touch /dev/sda1
	cp /in/develop-tools-hbetterbot.zip /mnt/developer/
	restarted=no
	if [ -d /mnt/developer ] && [ -f /mnt/developer/develop-tools-*.zip ]; then
		if [ ! -f /data/develop_version ]; then
			ZipFilename=$(ls -A /mnt/developer)
			cp /mnt/developer/${ZipFilename} /data/
			unzip -q /data/${ZipFilename} -d /data/
			rm /data/${ZipFilename} -f
			[ -f /overlay/app1.img ] && mv /overlay/app1.img /overlay/app1_bak.img
			[ -f /overlay/app2.img ] && mv /overlay/app2.img /overlay/app2_bak.img
			if [ "$1" = out ]; then
				(sleep 2; rm -f /dev/sda1) &
				while [ -e /dev/sda1 ]; do sleep 1; done
				restarted=yes
			fi
		else
			echo "the stick was refused: /data/develop_version is there"
		fi
	fi
	rm -f /mnt/developer/*
}

stick() {
	unpack out
	developer
}

# S99developer, its upper layer being / here
developer() {
	if [ -d /data/develop_tools ]; then
		cp -ar /data/develop_tools/* /
		rm -f /*.mp3 /develop_version
		[ -f /overlay/app1_bak.img ] && mv /overlay/app1_bak.img /overlay/app1.img
		[ -f /overlay/app2_bak.img ] && mv /overlay/app2_bak.img /overlay/app2.img
		cp /data/develop_tools/develop_version /data/
		rm /data/develop_tools -rf
	fi
}

boot() {
	/etc/init.d/S99hbetterbot start
	i=0
	until wget -q -O /tmp/status $API/robot 2>/dev/null; do
		i=$((i + 1))
		[ $i -gt 60 ] && break
		sleep 1
	done
	sleep 2 # the confirm follows the first page
}

# the hook, its loop and the program it runs, ended by their ids (a power-off)
power_off() {
	for p in $(ps -o pid,args | grep -e 'while true' -e 'hbetterbot -config' -e 'S99hbetterbot start' | grep -v grep | awk '{print $1}'); do
		kill -9 $p 2>/dev/null
	done
	sleep 1
}

# $1: home/password/first on a new robot, session/start after that
token() {
	wget -q -O - --header 'Content-Type: application/json' --post-data "{\"password\":\"$PASSWORD\"}" $API/$1 | field token
}

topic() {
	wget -q -O - --header "Authorization: Bearer ${1:-none}" $API/home/mqtt | field baseTopic
}

echo "== a new robot"
stick
check "installed: the stick's marker left for the boot" '[ -f /data/develop_version ]'
check "installed: the service link" '[ "$(readlink /etc/systemd/system/multi-user.target.wants/hbetterbot.service)" = ../hbetterbot.service ]'
check "installed: hook 755, sudoers 440, unit 644" '[ "$(stat -c %a /etc/init.d/S99hbetterbot)/$(stat -c %a /etc/sudoers.d/wlab-nopasswd)/$(stat -c %a /etc/systemd/system/hbetterbot.service)" = 755/440/644 ]'
check "installed: the program is a plain file" '[ -f $DIR/hbetterbot ] && [ ! -L $DIR/hbetterbot ]'
check "installed: SwitchBot's two images are back in place" '[ "$(cat /overlay/app1.img)$(cat /overlay/app2.img)" = onetwo ] && [ ! -f /overlay/app1_bak.img ]'
boot
sleep 62
check "a minute after the start: a stick can run again" '[ ! -f /data/develop_version ]'
check "booted: the program runs as wlab" 'ps -o user,args | grep "hbetterbot -config" | grep -v grep | grep -q "^ *wlab"'
check "booted: our version answers ($WANT)" '[ "$(field version </tmp/status)" = "$WANT" ]'
check "booted: asks for a new password" '[ "$(field needsPassword </tmp/status)" = true ]'
check "booted: serves the stick's page" 'wget -q -O - http://127.0.0.1:8080/ | cmp -s - $DIR/web/index.html'
check "booted: the hook's file holds no log lines" '! grep -q "level=" $DIR/hbetterbot.log'
check "booted: the program keeps its own log" 'grep -q "H Better Bot starting" $DIR/logs/hbetterbot.log'
TOKEN=$(token home/password/first)
check "the MQTT topic of a new install is hbetterbot" '[ "$(topic $TOKEN)" = hbetterbot ]'
SHORT=${MODEL#W-}
ID=switchbot_$(echo $SHORT | tr A-Z a-z)
check "the same stick names this robot $SHORT ($ID)" 'grep -q "this robot.* model=$SHORT " $DIR/logs/hbetterbot.log && grep -q "deviceId=$ID" $DIR/logs/hbetterbot.log'

echo "== a robot like ours: slots, settings, an update left unconfirmed"
power_off
cp $DIR/hbetterbot /tmp/new-program
printf '#!/bin/sh\necho "old program a"\nexec sleep 3600\n' >$DIR/hbetterbot.a
printf '#!/bin/sh\necho "old program b"\nexec sleep 3600\n' >$DIR/hbetterbot.b
chmod 755 $DIR/hbetterbot.a $DIR/hbetterbot.b
ln -sfn hbetterbot.b $DIR/hbetterbot
mkdir -p $DIR/web.b
echo "the page of b" >$DIR/web.b/index.html
echo -n "1.0.3" >$DIR/web.b/.build-version
printf '{"mqttBroker":"","baseTopic":"house-robot"}' >$DIR/runtime.json
echo -n ".a" >$DIR/hbetterbot.update-pending
chown -R wlab:wlab $DIR
stick
# the robot's cp is busybox's: it puts the file in place of the link (the next online update adopts it into slot a)
check "reinstalled: the stick's program in place of the link" '[ ! -L $DIR/hbetterbot ] && cmp -s $DIR/hbetterbot /tmp/new-program'
check "reinstalled: both old slots untouched" 'grep -q "old program a" $DIR/hbetterbot.a && grep -q "old program b" $DIR/hbetterbot.b'
check "reinstalled: settings and password kept" '[ -s $DIR/auth.json ] && [ -s $DIR/runtime.json ]'
boot
check "rebooted: the stick's version answers" '[ "$(field version </tmp/status)" = "$WANT" ]'
check "rebooted: the password is kept" '[ "$(field needsPassword </tmp/status)" = false ]'
check "rebooted: serves the stick's page, not the old slot's" 'wget -q -O - http://127.0.0.1:8080/ | cmp -s - $DIR/web/index.html'
i=0
while [ -f $DIR/hbetterbot.update-pending ] && [ $i -lt 70 ]; do
	i=$((i + 1))
	sleep 1
done
check "rebooted: the update marker confirmed away after 45 s serving" '[ ! -f $DIR/hbetterbot.update-pending ]'
check "and the program kept running" '[ "$(wget -q -O - $API/robot | field version)" = "$WANT" ]'
TOKEN=$(token session/start)
check "the saved MQTT topic is kept (house-robot)" '[ "$(topic $TOKEN)" = house-robot ]'

echo "== an update that never comes up"
power_off
printf '#!/bin/sh\necho "a new build that dies"\nexit 1\n' >$DIR/hbetterbot.a
chmod 755 $DIR/hbetterbot.a
ln -sfn hbetterbot.a $DIR/hbetterbot
echo -n ".b" >$DIR/hbetterbot.update-pending
boot
check "the hook went back to the slot the marker names" '[ "$(readlink $DIR/hbetterbot)" = hbetterbot.b ]'
check "and the program there answers" '[ "$(field version </tmp/status)" = "$WANT" ]'
power_off
echo -n "../../etc" >$DIR/hbetterbot.update-pending
ln -sfn hbetterbot.a $DIR/hbetterbot
/etc/init.d/S99hbetterbot start
sleep 7
check "a marker that names no slot changes no link" '[ "$(readlink $DIR/hbetterbot)" = hbetterbot.a ] && [ ! -f $DIR/hbetterbot.update-pending ]'
check "and says so in the hook's file" 'grep -q "names no slot" $DIR/hbetterbot.log'
power_off

echo "== a power cut while the robot unpacks the stick"
# develop_config stopped inside unzip: the program half written, develop_version (the zip's last entry) not yet out
rm -f /data/develop_version # the robot ran longer than a minute before this
cp /in/develop-tools-hbetterbot.zip /data/
unzip -q /data/develop-tools-hbetterbot.zip -x develop_tools/develop_version -d /data/
head -c 100000 /data/develop_tools$DIR/hbetterbot >/tmp/half && cat /tmp/half >/data/develop_tools$DIR/hbetterbot
# the next start: S99developer copies what is there, S99hbetterbot runs the broken program, the stick is still in
developer
check "cut off: the half program was copied over" 'cmp -s $DIR/hbetterbot /tmp/half'
check "cut off: no install marker, so the stick runs again" '[ ! -f /data/develop_version ]'
/etc/init.d/S99hbetterbot start
sleep 6
power_off
stick
check "the stick ran again: the whole program in place" 'cmp -s $DIR/hbetterbot /tmp/new-program'
boot
check "and it answers with the stick's version" '[ "$(field version </tmp/status)" = "$WANT" ]'
power_off

echo "== the stick stays in, the robot is switched off and on once (as on a real robot, 16.12.2026)"
rm -rf /data/develop_version $DIR
unpack dead
check "left in: the robot doesn't restart by itself" '[ $restarted = no ] && [ -d /data/develop_tools ]'
check "left in: SwitchBot's images are set aside, so its own app waits too" '[ ! -f /overlay/app1.img ]'
# switched off and on: S99developer finishes, restarts; the next start still has the stick in
developer
check "off and on: installed, the images are back" 'cmp -s $DIR/hbetterbot /tmp/new-program && [ "$(cat /overlay/app1.img)" = one ]'
unpack dead
check "the next start with the stick in: nothing is installed again" '[ ! -d /data/develop_tools ] && [ -f /overlay/app1.img ]'
boot
check "and our version answers" '[ "$(field version </tmp/status)" = "$WANT" ]'
sleep 62
check "a stick left in keeps the marker, so no later start installs again" '[ -f /data/develop_version ]'
power_off
unpack dead
check "a later start with it: SwitchBot's app stays in place" '[ -f /overlay/app1.img ]'
rm -f /dev/sda1
boot
sleep 62
check "a start without it: the next stick can install again" '[ ! -f /data/develop_version ]'
power_off

echo "== $fails failed"
[ $fails -eq 0 ]
