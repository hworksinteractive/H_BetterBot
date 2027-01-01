// The app's own pages. The app sends its whole state after every change; this file only draws it and sends
// back small commands. Typed text and focus survive the redraws.
"use strict";

const host = window.chrome && window.chrome.webview;
const send = (cmd, extra) => host && host.postMessage(Object.assign({ cmd }, extra || {}));

let state = null;
let lastJson = "";
const local = {
	addTab: "usb", adding: false, password: "", typed: "", setupTyped: "", pairAddress: "", pairCode: "", connectAddress: "", remember: true,
	// Add a phone: the phones ready when it opened, when the pairing worked, the typed-address field shown by hand, the phone just added
	readyAtOpen: [], pairedSince: 0, connectOpen: false, addedId: null, addedName: "",
	// Set up robot's second password field; Install on a new robot: its two ticks, the typed address, the new password twice
	password2: "", usbAccept: false, usbBackedUp: false, usbTyped: "", usbPassword: "", usbAgain: "", usbRedo: null,
};
let waitTimer = null;
let usbClock = null;
let shownTrouble = "";
let shownRobotStep = "";

const esc = (s) => String(s == null ? "" : s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const btn = (label, cmd, attrs = "", cls = "") => `<button type="button" class="${cls}" data-cmd="${cmd}" ${attrs}>${label}</button>`;
const waitText = (seconds) => seconds < 60 ? `${seconds} second${seconds === 1 ? "" : "s"}` : seconds === 60 ? "1 minute" : `${Math.ceil(seconds / 60)} minutes`;
const spinner = '<span class="spinner" aria-hidden="true"></span>';
// [tone]: "" = watch out, "danger", "done" or "busy"; [html] is ready for the page
const notice = (html, tone = "") => `<div class="notice ${tone}">${tone === "busy" ? spinner : hIcon(tone === "done" ? "success" : "alert")}<div>${html}</div></div>`;

function pageTop(title, actions = "") {
	// with no robot yet, the way back is the Find page
	const back = btn(hIcon("back") + (state.hasRobot ? " Back to the robot" : " Find your robot"), "back", "", "back");
	return `<div class="top">${back}<h1 class="grow">${esc(title)}</h1>${actions}</div>`;
}

// ------------------------------------------------------------------ pages

function findPage() {
	const f = state.find;
	let html = state.hasRobot ? pageTop("Find another robot") : "<h1>Find your robot</h1>";

	if (f.confirm) {
		const c = f.confirm;
		html += `<div class="card"><h2>Connect to ${esc(c.name)}?</h2>
			<div class="row"><div class="grow"><div class="line">At home</div><div class="mono">${esc(c.home)}</div></div></div>
			${c.relay ? `<div class="row"><div class="grow"><div class="line">Away from home, through your relay</div><div class="mono">${esc(c.relay)}</div></div></div>
			${notice("Only connect through a relay you set up yourself.")}` : ""}
			<div class="buttons">${btn("Connect", "find.confirm")}${btn("Cancel", "find.cancel", "", "quiet")}</div></div>`;
		return html;
	}

	html += '<div class="card">';
	if (f.running) {
		html += `<p class="waiting">${spinner} Looking for robots on your network…</p><div class="bar"><div style="width:${Math.round(f.progress * 100)}%"></div></div>`;
	}
	if (f.robots.length) {
		html += f.robots.map((r) => `<div class="row"><div class="grow"><div class="title">${esc(r.title)}</div>
			<div class="line">${esc(r.line)} · <span class="mono">${esc(r.address)}</span></div></div>
			${btn("Open", "find.open", `data-address="${esc(r.address)}"`)}</div>`).join("");
	} else if (f.done && !f.running) {
		html += `<h2>No robot found.</h2><p class="muted">The robot and this PC must be on the same network. Some routers keep guest networks apart.</p>
			<div class="buttons">${btn("Look again", "find.start", "", "quiet")}</div>`;
	}
	if (f.devRobot) html += '<p class="muted small">Development: only the robot given with --robot is asked.</p>';
	html += "</div>";

	html += `<div class="card"><h2>Type the address</h2>
		<div class="field"><input type="text" id="typed" placeholder="192.168.1.20" autocomplete="off" spellcheck="false">
		${btn("Connect", "find.typed", "", "quiet")}</div>
		${f.error ? `<p class="error">${esc(f.error)}</p>` : ""}
		<div class="buttons">${btn("Paste a connect link", "find.paste", "", "quiet")}</div></div>`;
	if (!state.hasRobot) {
		html += `<div class="card"><h2>A new robot?</h2>
			<p class="muted">A robot that still runs SwitchBot's own software doesn't show up here. Its first install goes from a USB stick, and the app walks you through it.</p>
			<div class="buttons">${btn("Install from a USB stick", "page", 'data-name="usb"', "quiet")}</div></div>`;
	}
	return html;
}

function passwordPage() {
	const p = state.password;
	const wait = p.waitSeconds;
	// no way back to the robot's page from here: it would only show its own sign-in
	let html = "<h1>Sign in</h1>";
	html += `<div class="card"><p>The robot's password for <b>${esc(p.name)}</b> <span class="mono muted">${esc(p.address)}</span></p>
		<input type="password" id="password" autocomplete="current-password" ${p.busy ? "disabled" : ""}>
		<label class="check"><input type="checkbox" id="remember" ${local.remember ? "checked" : ""}> Remember it on this PC</label>
		<p class="muted small">Kept in Windows' own password store. It is never sent anywhere but to the robot.</p>
		${wait > 0 ? `<p class="error">Too many tries. Try again in <span id="wait">${waitText(wait)}</span>.</p>` : ""}
		${p.error ? `<p class="error">${esc(p.error)}</p>` : ""}
		<div class="buttons">${btn(p.busy ? spinner + " Signing in" : "Sign in", "password.submit", p.busy || wait > 0 ? "disabled" : "")}
		${btn("Find another robot", "page", 'data-name="find"', "quiet")}</div></div>`;
	return html;
}

function unreachablePage() {
	// a stranger's robot at the home address: nothing goes to it; "Sign in again" is for the user's own robot, reset or replaced
	const other = state.unreachable.other;
	const title = other ? "A different robot answers here" : state.unreachable.notOurs ? "This isn't an H Better Bot robot" : "Can't reach the robot";
	return `<h1>${title}</h1><div class="card"><p>${esc(state.unreachable.text)}</p>
		<p class="muted small waiting">${spinner} Trying again every few seconds.</p>
		<div class="buttons">${btn("Try again", "unreachable.retry")}${other ? btn("Sign in again", "unreachable.repair", "", "quiet") : ""}${btn("Find robot", "page", 'data-name="find"', "quiet")}</div></div>`;
}

function phonesPage() {
	const p = state.phones;
	const actions = p.toolsReady
		? btn(local.adding ? "Close" : "Add a phone", "local.adding", "", "quiet") + (p.canUpdateAll ? btn("Update all", "phones.all") : "")
		: "";
	let html = pageTop("Phones", actions);

	if (!p.toolsReady) {
		html += `<div class="card"><h2>Google's Android tools</h2>
			<p>To talk to phones, H Better Bot uses Google's Android tools. They are downloaded from Google now, not from us.</p>
			${p.downloading ? `<p class="waiting">${spinner} Downloading from Google…</p><div class="bar"><div style="width:${Math.round(p.progress * 100)}%"></div></div>` :
			`<div class="buttons">${btn("Download from Google", "phones.tools")}${btn("Not now", "back", "", "quiet")}</div>`}
			${p.error ? `<p class="error">${esc(p.error)}</p>` : ""}</div>`;
		return html;
	}

	if (local.addedId) html += notice(`${esc(local.addedName)} is added.`, "done");
	if (p.note) html += notice(esc(p.note), p.noteBusy ? "busy" : "");
	if (p.noApp) html += notice(`${esc(p.noApp)} The list still shows what each phone has.`);
	if (p.error) html += `<p class="error">${esc(p.error)}</p>`;

	if (p.firstInstallDone) {
		html += `<div class="card side"><h2>Now open H Better Bot on the phone and tap Scan code or paste a link.</h2>
			${p.canShowCode ? `<p class="muted">The code is on the robot's System page, under Connect a phone or computer.</p>${btn("Show the connect code", "phones.code", "", "quiet")}`
			: '<p class="muted">At home, open the robot\'s System page and show the code under Connect a phone or computer.</p>'}</div>`;
	}

	html += '<div class="card">';
	if (!p.phones.length) {
		html += '<p class="muted" style="margin:0">No phone connected. Plug one in with a USB cable, or choose Add a phone.</p>';
	}
	html += p.phones.map((ph) => `<div class="row${ph.id === local.addedId ? " new" : ""}"><div class="grow"><div class="title">${esc(ph.model)} <span class="line">· ${esc(ph.how)}</span></div>
		<div class="line">${ph.busy ? spinner + " " : ""}${esc(ph.line)}</div>${ph.error ? `<p class="error small">${esc(ph.error)}</p>` : ""}</div>
		${ph.action === "install" ? btn("Install", "phones.install", `data-id="${esc(ph.id)}"`) :
		ph.action === "update" ? btn("Update", "phones.install", `data-id="${esc(ph.id)}"`) :
		ph.upToDate ? '<span class="ok" aria-label="Up to date">' + hIcon("check") + '</span>' : ""}
		${ph.canForget ? btn("Forget", "phones.forget", `data-id="${esc(ph.id)}" title="Take this phone off the list"`, "quiet") : ""}</div>`).join("");
	html += "</div>";
	if (p.forgotten) {
		const one = p.forgotten === 1;
		html += `<p class="muted small hidden-phones">${one ? "1 forgotten phone is not shown." : `${p.forgotten} forgotten phones are not shown.`}
			${btn(one ? "Show it again" : "Show them again", "phones.forgotten", "", "link")}</p>`;
	}

	if (p.headsets) {
		html += `<p class="muted small">${p.headsets === 1 ? "A VR headset is connected too. It isn't listed: the phone app is for phones."
			: "VR headsets are connected too. They aren't listed: the phone app is for phones."}</p>`;
	}
	if (local.adding) html += addPhone(p);
	return html;
}

function addPhone(p) {
	const tabs = `<div class="tabs" role="tablist">${btn("USB cable", "local.tab", 'data-tab="usb"', local.addTab === "usb" ? "on" : "")}${btn("Wi-Fi", "local.tab", 'data-tab="wifi"', local.addTab === "wifi" ? "on" : "")}</div>`;
	const dev = `On the phone, open <b>Settings › About phone › Software information</b> and tap <b>Build number</b> seven times. <b>Developer options</b> appear in Settings.`;
	let steps;
	if (local.addTab === "usb") {
		steps = `<ol class="how"><li>${dev}</li>
			<li>In <b>Developer options</b>, switch on <b>USB debugging</b>.</li>
			<li>Plug the phone into this PC with a USB cable.</li>
			<li>On the phone, tap <b>Allow</b> when it asks about this computer (tick <b>Always allow from this computer</b>). The phone appears in the list by itself.</li></ol>`;
	} else {
		// After a pairing the phone joins the list by itself (the panel then closes). Only when it hasn't after 15 s, or
		// when asked for a phone paired before, does the typed address come in.
		const waited = local.pairedSince && Date.now() - local.pairedSince >= 15000;
		const connect = `<div class="field"><input type="text" id="connectAddress" placeholder="IP address and port" autocomplete="off" spellcheck="false">
			${btn(p.pairing ? spinner : "Connect", "phones.connect", p.pairing ? "disabled" : "", "quiet")}</div>`;
		const pair = p.paired
			? '<div class="paired"><span class="tick" aria-hidden="true">' + hIcon("check") + '</span> Paired</div>'
			: `<div class="field"><input type="text" id="pairAddress" placeholder="IP address and port" autocomplete="off" spellcheck="false">
				<input type="text" id="pairCode" placeholder="Wi-Fi pairing code" autocomplete="off" inputmode="numeric" maxlength="6" style="max-width:180px">
				${btn(p.pairing ? spinner : "Pair", "phones.pair", p.pairing ? "disabled" : "", "quiet")}</div>`;
		steps = `<ol class="how"><li>${dev}</li>
			<li>Put the phone on the same Wi-Fi as this PC. In <b>Developer options</b>, open <b>Wireless debugging</b> and switch it on.</li>
			<li>Tap <b>Pair device with pairing code</b>, then type what the phone shows:${pair}</li>
			${!p.paired ? "" : waited
				? `<li>Not in the list yet? Type the address and port shown at the top of the Wireless debugging screen:${connect}</li>`
				: `<li><span class="waiting">${spinner} Waiting for the phone to join the list…</span></li>`}</ol>
			${p.pairError ? `<p class="error">${esc(p.pairError)}</p>` : ""}
			${p.paired ? "" : local.connectOpen
				? `<p class="muted small">Paired this phone before? Type the address and port shown at the top of the Wireless debugging screen:</p>${connect}`
				: `<p class="small">Paired this phone before? ${btn("Connect by address", "local.connect", "", "link")}</p>`}`;
	}
	return `<div class="card"><h2>Add a phone</h2>${tabs}${steps}</div>`;
}

function setupPage() {
	const s = state.setup;
	const order = ["find", "check", "signin", "install"];
	const at = s.step === "done" ? 3 : s.step === "stopped" ? Math.max(1, order.indexOf(s.lastStep || "check")) : order.indexOf(s.step);
	const numbers = `<div class="numbers">${["Find", "Check", "Sign in", "Install"].map((n, i) =>
		`<span class="${i === at ? "on" : i < at ? "done" : ""}">${i + 1} ${n}</span>`).join("")}</div>`;
	let html = pageTop(s.updates ? "Update the robot" : "Set up robot") + numbers;

	if (s.step === "find") {
		if (s.homeOnly) return html + '<div class="card"><p>Set up robot works only at home, on the robot\'s network. Away from home, your robot\'s update is under Updates and About.</p><div class="buttons">' + btn("Open Updates and About", "page", 'data-name="updates"', "quiet") + "</div></div>";
		html += '<div class="card"><h2>Which robot?</h2>';
		if (s.searching) html += `<p class="waiting">${spinner} Looking for robots on your network…</p>`;
		html += s.robots.map((r) => `<div class="row"><div class="grow"><div class="title">${esc(r.title)}</div>
			<div class="line">${esc(r.line)} · <span class="mono">${esc(r.address)}</span></div></div>
			${btn("Check", "setup.pick", `data-address="${esc(r.address)}"`, "quiet")}</div>`).join("");
		html += `<div class="field" style="margin-top:12px"><input type="text" id="setupTyped" placeholder="Or type the address: 192.168.1.20" autocomplete="off" spellcheck="false">
			${btn("Check", "setup.typed", "", "quiet")}</div>${s.error ? `<p class="error">${esc(s.error)}</p>` : ""}
			<p class="muted small new-robot">A new robot that still runs SwitchBot's own software? ${btn("Install from a USB stick", "page", 'data-name="usb"', "link")}</p></div>`;
		return html;
	}

	html += `<div class="card"><h2>${esc(s.title)}</h2>${s.target ? `<p class="mono muted small">${esc(s.target)}</p>` : ""}`;
	if (s.text) html += `<p>${esc(s.text)}</p>`;
	let buttons = "";
	if (s.busy && s.step === "check") html += `<p class="waiting">${spinner} Reading what the robot runs…</p>`;

	if (s.step === "signin") {
		const fresh = s.newPassword;
		html += `<input type="password" id="password" autocomplete="${fresh ? "new-password" : "current-password"}" ${fresh ? 'placeholder="Password (at least 8 characters)"' : ""} ${s.busy ? "disabled" : ""}>
			${fresh ? `<input type="password" id="password2" placeholder="The same password again" autocomplete="new-password" ${s.busy ? "disabled" : ""}>` : ""}
			<label class="check"><input type="checkbox" id="remember" ${local.remember ? "checked" : ""}> Remember it on this PC</label>`;
		buttons = btn(s.busy ? spinner + (fresh ? " Setting it" : " Signing in") : fresh ? "Set the password" : "Sign in", "setup.signin", s.busy ? "disabled" : "");
	}
	if (s.step === "install") {
		html += notice("Leave the robot on its dock and don't switch it off.");
		// before the install starts: what happens, and that a factory reset takes it all off again
		if (s.button === "install") html += `<ul class="facts">
				<li>Before you start: the robot is on its dock and charging, and nobody drives it or starts a clean until it's done.</li>
				<li>This PC downloads the update and checks that it comes from H Better Bot. The robot installs it next to the version it runs now and restarts: about a minute without the app.</li>
				<li>If the new version doesn't start, the robot goes back to the one it had by itself.</li>
				<li>H Better Bot is an unofficial hobby project by H Software, not affiliated with SwitchBot or supported by them, and you install it at your own risk. It never changes SwitchBot's own system, and a factory reset of the robot removes it completely.</li>
			</ul>`;
		html += `<ul class="steps">${s.lines.map((l) => `<li class="${l.state}">${esc(l.text)}</li>`).join("")}</ul>`;
		if (s.button === "install") buttons = btn("Install", "setup.install");
	}
	if (s.step === "stopped" && s.lines.some((l) => l.state !== "wait")) {
		html += `<ul class="steps">${s.lines.map((l) => `<li class="${l.state}">${esc(l.text)}</li>`).join("")}</ul>`;
	}
	if (s.step === "done") buttons = btn("Open the robot", "setup.open") + btn("Install the phone app", "setup.phone", "", "quiet");
	if (s.step === "check" && s.button === "continue") buttons = btn("Continue", "setup.continue");
	if (s.step === "stopped") {
		buttons = {
			close: btn("Close", "back", "", "quiet"),
			usb: btn("Install from a USB stick", "page", 'data-name="usb"') + btn("Close", "back", "", "quiet"),
			check: btn("Check again", "setup.check", "", "quiet"),
			retry: btn("Try again", "setup.check") + btn("Report a problem", "link", 'data-to="problem"', "quiet"),
		}[s.button] || "";
		buttons += btn("Find another robot", "setup.other", "", "quiet");
	}
	if (s.error) html += `<p class="error">${esc(s.error)}</p>`;
	if (buttons) html += `<div class="buttons">${buttons}</div>`;
	return html + "</div>";
}

// Install on a new robot: the first install from a USB stick, for a robot that still runs SwitchBot's own software
function usbPage() {
	const u = state.usb;
	const at = { start: 0, stick: 1, robot: 2, wait: 3, password: 3, done: 4 }[u.step];
	const numbers = `<div class="numbers">${["Before you start", "The stick", "On the robot", "Install", "Ready"].map((n, i) =>
		`<span class="${i === at ? "on" : i < at ? "done" : ""}">${i + 1} ${n}</span>`).join("")}</div>`;
	const back = (to) => btn("Back", "usb.go", `data-to="${to}"`, "quiet");
	let html = pageTop("Install on a new robot") + numbers;

	if (u.step === "start") {
		html += `<div class="card"><h2>Before you start</h2>
			${notice("We did this on our own SwitchBot S20 and it worked. That doesn't promise it will work on yours: changing the robot's software is not without risk, and you do it at your own responsibility.")}
			<ul class="facts">
				<li>H Better Bot is an unofficial hobby project by H Software, a brand of H Works Interactive. It isn't affiliated with SwitchBot, and SwitchBot doesn't back or support it.</li>
				<li>We did it on robot firmware 1.1.074. Yours is in the SwitchBot app: the robot › Settings (the gear) › Firmware &amp; Battery.</li>
				<li>It doesn't change SwitchBot's own system: everything H Better Bot adds sits in one separate layer. A factory reset of the robot removes it all again (the maps, Wi-Fi and pairing start over in the SwitchBot app).</li>
				<li>If the robot loses power during the install, it may refuse the stick until a factory reset.</li>
			</ul>
			<label class="check"><input type="checkbox" id="usbAccept" ${local.usbAccept ? "checked" : ""}> I understand, and I do this at my own risk.</label></div>
			<div class="card"><h2>What you need</h2>
			<ul class="facts">
				<li>A USB stick. Everything on it will be erased. An SD card in a card reader doesn't work.</li>
				<li>A way to plug it into the robot's USB-C port: a stick with a USB-C plug, like we used, or a simple USB-C adapter (OTG). Straight in works best: through a hub the robot may not see the stick.</li>
				<li>The robot set up in the SwitchBot app, on your Wi-Fi, charged and on its dock.</li>
				<li>About 15 minutes for the robot.</li>
			</ul>
			<div class="buttons">${btn("Continue", "usb.accept", local.usbAccept ? "" : "disabled")}</div></div>`;
		return html;
	}

	if (u.step === "stick") {
		// the stick just prepared stays on the page once it's out of this PC
		const gone = u.done && !u.sticks.some((s) => s.id === u.done.id) ? u.done : null;
		const picked = u.sticks.find((s) => s.id === u.picked) || (gone && gone.id === u.picked ? { ...gone, ready: true, gone: true } : undefined);
		const working = u.prepare !== "" && u.prepare !== "done";
		const steps = () => `<ul class="steps">${u.lines.map((l) => `<li class="${l.state}">${esc(l.text)}</li>`).join("")}</ul>`;
		const why = u.error ? `<p class="error">${esc(u.error)}</p>` : "";
		// Back stands beside the button that goes on; with no such button yet, in the card that lists the sticks
		const goesOn = picked && !picked.problem;
		const leave = working ? "" : back("start");
		const open = (s) => btn("Open the stick", "usb.open", `data-id="${esc(s.id)}"`, "quiet");
		html += '<div class="card"><h2>Choose the USB stick</h2>';
		if (!u.sticks.length && !gone) html += `<p class="waiting">${spinner} Plug the USB stick into this PC.</p>`;
		html += u.sticks.map((s) => `<button type="button" class="row stick${s.id === u.picked ? " on" : ""}" data-cmd="usb.pick" data-id="${esc(s.id)}"
			role="radio" aria-checked="${s.id === u.picked}" ${working ? "disabled" : ""}><span class="dot" aria-hidden="true"></span>
			<span class="grow"><span class="title">${esc(s.name)} <span class="line">· ${esc(s.size)}</span></span>
			<span class="line">${esc([s.where, s.label, s.ready ? "Ready for the robot" : s.used].filter(Boolean).join(" · "))}</span>
			${s.problem ? `<span class="error small">${esc(s.problem)}</span>` : ""}</span>${s.ready ? '<span class="ok" aria-label="Ready">' + hIcon("check") + '</span>' : ""}</button>`).join("");
		if (gone) html += `<button type="button" class="row stick on" disabled><span class="dot" aria-hidden="true"></span>
			<span class="grow"><span class="title">${esc(gone.name)} <span class="line">· ${esc(gone.size)}</span></span>
			<span class="line">Ready for the robot · ${u.eject === "out" ? "Safe to take out" : "Out of this PC"}</span></span><span class="ok" aria-label="Ready">${hIcon("check")}</span></button>`;
		if (u.listError) html += `<p class="error">${esc(u.listError)}</p>`;
		if (u.standIn) html += '<p class="muted small">Development: a folder plays the stick (--usb-stand-in).</p>';
		if (!goesOn && leave) html += `<div class="buttons">${leave}</div>`;
		html += "</div>";

		if (picked && u.prepare === "done") {
			// Windows lets go of the stick right after: until then it may still write its own folder onto it
			const held = u.eject === "held" && !picked.gone;
			const again = " If it goes into a PC first, choose it here again.";
			const ready = held ? "The stick is ready. Windows is still using it: close any window or file open on it, then choose Eject. Take it out after that."
				: u.eject === "trying" && !picked.gone ? "The stick is ready. Windows is finishing with it, one moment."
				: u.eject === "out" ? "The stick is ready. Windows has let go of it, so you can take it out now. Plug it into the robot next." + again
				: picked.gone ? "The stick is ready. Plug it into the robot next." + again
				: "The stick is ready. Take it out of this PC and plug it into the robot next." + again;
			html += `<div class="card">${notice(ready, held ? "" : "done")}${steps()}
				<div class="buttons">${btn("Continue", "usb.go", 'data-to="robot"')}${held ? btn("Eject", "usb.eject", "", "quiet") : ""}${leave}</div></div>`;
		} else if (picked && picked.ready && !working && local.usbRedo !== picked.id) {
			html += `<div class="card">${notice("This stick is ready already. You can use it as it is.", "done")}
				<div class="buttons">${btn("Continue", "usb.go", 'data-to="robot"')}${btn("Prepare it again", "usb.redo", `data-id="${esc(picked.id)}"`, "quiet")}${leave}</div></div>`;
		} else if (picked && !picked.problem && !u.manual) {
			// the app erases and fills the stick
			html += `<div class="card"><h2>Erase ${esc(picked.name)}${picked.where ? ` (${esc(picked.where)})` : ""}</h2>
				${picked.parts > 0 ? notice("Everything on this USB stick will be erased. Afterwards it may hold only the robot's install file, so nothing else can stay on it. Back up the content of this USB stick before proceeding.", "danger") : ""}
				${picked.big ? notice(`This drive is ${esc(picked.size)}, far bigger than a stick for the robot needs to be. Make sure it's the stick and not a backup drive.`) : ""}`;
			if (working || u.lines.some((l) => l.state === "fail")) html += steps() + why;
			else html += why;
			if (!working) {
				html += `${picked.empty ? "" : `<div class="buttons">${open(picked)}</div>`}
					<label class="check"><input type="checkbox" id="usbBackedUp" ${local.usbBackedUp ? "checked" : ""}> ${picked.empty
						? "I know everything on this USB stick will be erased." : "I've backed up the content of this USB stick."}</label>
					<div class="buttons">${btn("Erase and prepare", "usb.prepare", `data-id="${esc(picked.id)}" ${local.usbBackedUp ? "" : "disabled"}`)}${leave}</div>
					<p class="muted small">Windows asks for permission to erase the stick: choose Yes.</p>`;
			}
			if (!working) html += `<p class="muted small">${btn("Format the stick yourself instead", "usb.manual", 'data-on="1"', "link")}</p>`;
			html += "</div>";
		} else if (picked && !picked.problem && u.manual) {
			// the user formats the stick; the app checks it and only adds the file
			const checks = [
				[picked.letter, "Windows shows it as a drive", picked.parts === 0 ? "It has no partition yet." : "It has no drive letter."],
				[picked.mbr, "MBR partition table", picked.style ? `It uses ${picked.style}.` : "It has no partition table."],
				[picked.parts === 1, "One partition", picked.parts > 1 ? `It has ${picked.parts}.` : ""],
				[picked.fat32, "Formatted as FAT32", picked.format ? `It's ${picked.format}. NTFS and exFAT don't work.` : ""],
				[picked.clean, "Nothing else on it", picked.letter ? "Other files are on it." : ""],
			];
			html += `<div class="card"><h2>Format the stick yourself</h2>
				<p>The robot reads the stick only when it has an MBR partition table, one partition formatted as FAT32, and nothing on it but the robot's file.</p>
				<ul class="checks">${checks.map(([ok, text, why]) => `<li class="${ok ? "ok" : "bad"}">${esc(text)}${!ok && why ? ` <span class="muted">${esc(why)}</span>` : ""}</li>`).join("")}</ul>`;
			if (!picked.fits && !working) {
				const formatOk = picked.letter && picked.mbr && picked.parts === 1 && picked.fat32;
				if (formatOk) {
					const names = picked.extra.join(", ") + (picked.extraMore ? ` and ${picked.extraMore} more` : "");
					html += `<h2 class="later">Make room for the robot's file</h2>
						<p>Back up the other files, then delete them from the stick. It may hold only the robot's file.</p>
						${names ? `<p class="muted small">On it now: <span class="mono">${esc(names)}</span>. Hidden files count too: in File Explorer, View, Show, Hidden items shows them.</p>` : ""}
						<div class="buttons">${open(picked)}</div>`;
				} else if (picked.explorerCan) {
					html += `<h2 class="later">Format it in File Explorer</h2><ol class="how">
						<li>Back up the content of this USB stick. Formatting erases it.</li>
						<li>In File Explorer, right-click the stick (${esc(picked.where)}) and choose <b>Format</b>.</li>
						<li>File system: <b>FAT32</b>. Tick <b>Quick Format</b>. Choose <b>Start</b>, then OK.</li></ol>`;
				} else {
					const why = picked.parts === 0 ? "the stick has no partition yet"
						: !picked.letter ? "Windows shows no drive for the stick (if taking it out and plugging it in again doesn't help, it's formatted for another system)"
						: !picked.mbr ? `the stick uses a ${picked.style || "different"} partition table`
						: picked.parts > 1 ? "the stick has more than one partition"
						: `the stick's partition is ${picked.partSize}, and Windows offers FAT32 only up to 32 GB`;
					html += `<h2 class="later">Format it with Rufus</h2>
						<p>Windows' own Format can't do it here: ${esc(why)}. Rufus can, and it's free.</p><ol class="how">
						<li>Back up the content of this USB stick. Rufus erases it.</li>
						<li>Get Rufus and open it. ${btn("Open rufus.ie", "link", 'data-to="rufus"', "link")}</li>
						<li>Device: <b>${esc(picked.name)} (${esc(picked.size)})</b>. Boot selection: <b>Non bootable</b>. Partition scheme: <b>MBR</b>. File system: <b>FAT32</b> (it may say Large FAT32).</li>
						<li>Choose <b>START</b> and confirm.</li></ol>
						<p class="muted small">Rufus asks for Windows' permission too. If you can't give it on this PC, do this on another PC, or use a stick of 32 GB or smaller.</p>`;
				}
				html += '<p class="muted small">The app checks the stick again by itself once you have changed it.</p>';
			}
			if (working || u.lines.some((l) => l.state === "fail")) html += steps() + why;
			else html += why;
			if (!working) {
				html += `<div class="buttons">${btn("Copy the install file", "usb.copy", `data-id="${esc(picked.id)}" ${picked.fits ? "" : "disabled"}`)}${leave}</div>
					<p class="muted small">Nothing is erased: the app only adds the robot's file. No permission is needed.</p>`;
			}
			if (!working) html += `<p class="muted small">${btn("Let the app prepare the stick instead", "usb.manual", 'data-on="0"', "link")}</p>`;
			html += "</div>";
		}
		html += `<p class="muted small">The stick installs H Better Bot ${esc(u.appVersion)}, the version of this app. The robot's settings, if it had H Better Bot before, stay.</p>`;
		return html;
	}

	if (u.step === "robot") {
		html += `<div class="card"><h2>On the robot</h2>${u.eject === "held"
			? `${notice("Windows is still using the stick: close any window or file open on it, then choose Eject. Take it out after that.")}
				<div class="buttons">${btn("Eject", "usb.eject", "", "quiet")}</div>`
			: u.eject === "out" ? notice("Windows has let go of the stick: you can take it out of this PC now.", "done")
			: u.eject === "trying" ? notice("Windows is finishing with the stick, one moment.", "busy") : ""}<ol class="how">
			<li>Switch the robot off. The switch is under the magnetic cover on top.</li>
			<li>Lift off the cover around the buttons. It's held by clips and takes some force. Under it is a USB-C port.</li>
			<li>Plug the stick into that port: straight in, or through the USB-C adapter.</li>
			<li>Put the robot on its dock and switch it on. It says a few words in Chinese while it copies the install file.</li>
			<li><b>Take the stick out when it repeats the same sentence.</b> That's Chinese for "please take the stick out", and it waits for that. If you hear nothing, take it out two minutes after you switched the robot on.</li>
			<li>The robot starts again by itself and finishes the install.</li></ol>
			${notice("Don't switch the robot off in between, unless this app tells you to.")}
			<div class="buttons">${btn("The stick is out", "usb.go", 'data-to="wait"')}${back("stick")}</div></div>`;
		return html;
	}

	if (u.step === "wait") {
		html += `<div class="card"><h2>Installing on the robot</h2>
			<p class="waiting">${spinner} ${u.waitSeconds < 300 ? "This takes a few minutes. Don't switch the robot off." : "This takes longer than usual."} <span class="muted" id="usbClock"></span></p>
			<p class="muted small">The app looks for the robot on your network by itself and goes on when it answers.</p>`;
		if (u.waitSeconds >= 300) {
			html += `<h2 class="later">Still nothing?</h2><ul class="facts">
				<li><b>Check that the stick is out, then switch the robot off and on again, once.</b> The install file is on the robot by now, and it finishes the install when it starts.</li>
				<li>If the robot never spoke, the install didn't start. Switch it off, check the stick and the adapter, plug the stick in and switch the robot on again. A plain stick, straight in, works most often.</li>
				<li>The robot must be on the same Wi-Fi as this PC. A guest Wi-Fi often keeps devices apart: put this PC on the main one.</li>
				<li>If you know the robot's address (your router's list of devices shows it), type it:</li></ul>
				<div class="field"><input type="text" id="usbTyped" placeholder="192.168.1.20" autocomplete="off" spellcheck="false">${btn("Check", "usb.typed", "", "quiet")}</div>
				${u.typedError ? `<p class="error">${esc(u.typedError)}</p>` : ""}`;
		}
		html += `<div class="buttons">${back("robot")}</div></div>`;
		return html;
	}

	if (u.step === "password") {
		html += `<div class="card"><h2>Choose a password for the robot</h2>
			<p>The install worked. Choose the robot's password now: until it's set, anyone on your Wi-Fi could set it.</p>
			<p class="mono muted small">${esc(u.robot)}</p>
			<input type="password" id="usbPassword" placeholder="Password (at least 8 characters)" autocomplete="new-password" ${u.busy ? "disabled" : ""}>
			<input type="password" id="usbAgain" placeholder="The same password again" autocomplete="new-password" ${u.busy ? "disabled" : ""}>
			<label class="check"><input type="checkbox" id="remember" ${local.remember ? "checked" : ""}> Remember it on this PC</label>
			${u.passwordError ? `<p class="error">${esc(u.passwordError)}</p>` : ""}
			<div class="buttons">${btn(u.busy ? spinner + " Setting it" : "Set the password", "usb.password", u.busy ? "disabled" : "")}
			${u.passwordTaken ? btn("Go on", "usb.go", 'data-to="done"', "quiet") : ""}</div></div>`;
		return html;
	}

	html += `<div class="card"><h2>The robot is ready</h2>
		${notice(`The install is done. The robot${u.robot ? ` at <span class="mono">${esc(u.robot)}</span>` : ""} runs H Better Bot${u.version ? ` ${esc(u.version)}` : ""}.`, "done")}
		<p>Put the cover back on the robot. If the stick is still in it, take it out first.</p>
		<p class="muted small">Keep the stick as it is: it can do this install again if you ever need it.</p>
		<div class="buttons">${btn("Open the robot's page", "usb.open-robot")}${btn("Install on another robot", "usb.restart", "", "quiet")}</div></div>`;
	return html;
}

// GitHub's notes as plain text: only what is new (not the files under "Downloads"), links as their words, no marks
const plainNotes = (md) => String(md || "").replace(/\r/g, "").split(/^## Downloads\s*$/mi)[0]
	.replace(/^#+ */gm, "").replace(/\[([^\]]+)\]\([^)]+\)/g, "$1").replace(/\*\*|__|`/g, "").replace(/^[-*] /gm, "• ").trim();

// the robot's update started from away: asked once, then followed to its end
function robotUpdateCard(up) {
	if (up.step === "none") return "";
	if (up.step === "asking") return `<div class="card" id="robotUpdate"><h2>Update the robot to H Better Bot ${esc(up.to)}?</h2>
		<p>Before you update, make sure that:</p>
		<ul class="facts"><li>the robot is on its dock and charging,</li><li>it is switched on, on your home Wi-Fi and has internet,</li><li>nobody drives it or starts a clean until it's done.</li></ul>
		<p class="muted small later">The robot checks that the update comes from H Better Bot, installs it next to the version it runs now and restarts H Better Bot: about a minute without the app. If the new version doesn't start, the robot goes back to the one it had by itself. Don't switch the robot off while it updates.</p>
		<p class="muted small">H Better Bot is an unofficial hobby project by H Software, not affiliated with SwitchBot or supported by them, and you update at your own risk. It never changes SwitchBot's own system, and a factory reset of the robot removes it completely.</p>
		<div class="buttons">${btn("Update now", "updates.robot.start")}${btn("Not now", "updates.robot.close", "", "quiet")}</div></div>`;
	if (up.step === "working") return `<div class="card" id="robotUpdate"><h2>Updating the robot to ${esc(up.to)}</h2><p><span class="waiting">${spinner} ${esc(up.text)}</span></p></div>`;
	return `<div class="card" id="robotUpdate"><h2>${up.step === "done" ? "The robot is updated" : "The robot wasn't updated"}</h2><p${up.step === "failed" ? ' class="error"' : ""}>${esc(up.text)}</p>
		<div class="buttons">${btn("OK", "updates.robot.close", "", "quiet")}</div></div>`;
}

// the studio's sign and the three ways to reach us
function studioFooter() {
	const link = (to, name, tip) => `<button type="button" class="reach" data-cmd="link" data-to="${to}" title="${tip}"><img src="${to}.png" alt="">${name}</button>`;
	return `<footer class="studio"><img src="studio_footer.png" alt="H Software, brand of H Works Interactive">
		<p>Need help or have a suggestion?</p>
		<div>${link("discord", "Discord", "Join our Discord")}${state.app.updatesEnabled ? link("github", "GitHub", "H Better Bot on GitHub") : ""}${link("email", "Email", "support@hworksinteractive.com")}</div></footer>`;
}

function updatesPage() {
	const u = state.updates;
	const a = u.app;
	let html = pageTop("Updates and About");

	if (u.updated) {
		html += `<div class="card side"><h2>Updated to ${esc(u.updated.version)}</h2>${u.updated.notes ? `<div class="notes">${esc(plainNotes(u.updated.notes))}</div>` : ""}</div>`;
	}

	// the check and what it finds share one row: "Update now" comes up where "Check for updates" was pressed
	const checked = u.checking ? `<span class="waiting">${spinner} Checking…</span>`
		: esc(u.message || (a.available ? "" : u.lastChecked ? `Last checked ${u.lastChecked}` : "Not checked yet"));
	html += '<div class="card">';
	html += `<div class="row"><div class="grow"><div class="title">This app</div><div class="line">${a.available
		? `H Better Bot ${esc(a.version)} · ${esc(a.available)} is available${a.skipped ? " (skipped)" : ""}` : `H Better Bot ${esc(a.version)}`}</div>
		${checked ? `<div class="line">${checked}</div>` : ""}</div>
		${a.installing ? "" : a.available ? btn("Check again", "updates.check", u.checking ? "disabled" : "", "quiet") + btn("Update now", "updates.install")
			: btn("Check for updates", "updates.check", u.checking ? "disabled" : "", "quiet")}</div>`;
	if (u.robot.known) {
		// at home the install page sends the files; away the robot is told to fetch them itself
		const r = u.robot;
		const line = !r.version ? "Not known yet" : `H Better Bot ${r.version}${r.available ? ` · ${r.available} is available` : ""}`;
		const offered = r.available && (r.home || r.away) && r.update.step !== "working";
		html += `<div class="row"><div class="grow"><div class="title">Robot software</div><div class="line">${esc(line)}</div>
			${offered && r.locked ? `<div class="line">${esc(r.locked)}</div>` : ""}</div>
			${!offered ? "" : r.locked ? btn("Update the robot", "updates.robot", "disabled", "quiet")
				: r.home ? btn("Update the robot", "page", 'data-name="setup"', "quiet") : btn("Update the robot", "updates.robot", "", "quiet")}</div>`;
		// what it asks and how it ended stand right under the button that was pressed
		const card = robotUpdateCard(r.update);
		if (card) html += `</div>${card}<div class="card">`;
	}
	html += `<div class="row"><div class="grow"><div class="title">Phones</div><div class="line">${u.phones.known
		? (u.phones.behind ? `${u.phones.behind} of ${u.phones.known} can be updated` : "Up to date") : "See which phones have the app, and update them."}</div></div>
		${btn("Open Phones", "page", 'data-name="phones"', "quiet")}</div>`;
	html += "</div>";

	if (a.installing || a.error) {
		html += `<div class="card"><h2>Updating to ${esc(a.available || "")}</h2><ul class="steps">${a.lines.map((l, i) =>
			`<li class="${l.state}">${esc(l.text)}${i === 0 && l.state === "now" ? ` ${Math.round(a.progress * 100)}%` : ""}</li>`).join("")}</ul>
			${a.error ? `<p class="error">${esc(a.error)}</p><div class="buttons">${btn("Try again", "updates.install")}</div>` : ""}</div>`;
	}

	if (a.available && a.notes) {
		html += `<div class="card"><h2>What's new in ${esc(a.available)}</h2><div class="notes">${esc(plainNotes(a.notes))}</div>
			<div class="buttons">${btn("View on GitHub", "link", 'data-to="release"', "quiet")}${a.skipped ? "" : btn("Skip this version", "updates.skip", "", "quiet")}</div></div>`;
	}

	html += `<div class="card">
		<label class="switch"><span class="grow">Check for updates once a day</span><input type="checkbox" role="switch" data-setting="checkUpdates" ${state.app.checkUpdates ? "checked" : ""}></label>
		<label class="switch"><span class="grow">Start with Windows<br><span class="muted small">Starts next to the clock, without the window.</span></span><input type="checkbox" role="switch" data-setting="startWithWindows" ${state.app.startWithWindows ? "checked" : ""}></label>
		<p class="muted small">Updates come from the project's GitHub releases and are checked against our signature before they are installed.</p></div>`;

	html += `<div class="card"><h2>About</h2>
		<p class="muted">H Better Bot is developed by H Software, a brand of H Works Interactive. It's a hobby side project our team made for our own SwitchBot robots, free and open source (MIT).</p>
		<p class="muted">It's an unofficial app: not affiliated with SwitchBot, and not backed or supported by them.</p>
		${state.app.updatesEnabled ? `<div class="buttons">${btn("Guides", "link", 'data-to="guides"', "quiet")}${btn("Report a problem", "link", 'data-to="problem"', "quiet")}</div>` : ""}</div>`;
	return html + studioFooter();
}

// ------------------------------------------------------------------ drawing

// A redraw replaces every button, and one replaced between the press and the release gets no click. So a new state from
// the app waits until the mouse button is up again, a second at most.
let pressedAt = 0;
let drawLater = null;
function drawWhenReleased() {
	clearTimeout(drawLater);
	drawLater = null;
	const left = pressedAt + 1000 - Date.now();
	if (left > 0) drawLater = setTimeout(drawWhenReleased, left);
	else draw();
}
document.addEventListener("pointerdown", () => { pressedAt = Date.now(); });
for (const up of ["pointerup", "pointercancel"]) document.addEventListener(up, () => {
	pressedAt = 0;
	if (drawLater) setTimeout(drawWhenReleased); // after the click this release makes
});

function draw() {
	if (!state) return;
	const active = document.activeElement;
	const focusId = active && active.id;
	const sel = focusId && active.setSelectionRange ? [active.selectionStart, active.selectionEnd] : null;

	const pages = { find: findPage, password: passwordPage, unreachable: unreachablePage, phones: phonesPage, setup: setupPage, updates: updatesPage, usb: usbPage };
	const page = pages[state.page];
	document.getElementById("page").innerHTML = page ? page() : "";

	// what went wrong is never left below the window's edge; once, so the page can still be scrolled
	const trouble = document.querySelector("#page .error");
	if (trouble && trouble.textContent !== shownTrouble) trouble.scrollIntoView({ block: "nearest" });
	shownTrouble = trouble ? trouble.textContent : "";
	// the same for the robot's update: every new step of it comes into view once
	const robotStep = state.page === "updates" ? state.updates.robot.update.step : "";
	const robotCard = document.getElementById("robotUpdate");
	if (robotCard && robotStep !== shownRobotStep) robotCard.scrollIntoView({ block: "nearest" });
	shownRobotStep = robotStep;

	for (const id of ["typed", "password", "password2", "setupTyped", "pairAddress", "pairCode", "connectAddress", "usbTyped", "usbPassword", "usbAgain"]) {
		const el = document.getElementById(id);
		if (el) el.value = local[id];
	}
	if (focusId) {
		const el = document.getElementById(focusId);
		if (el) {
			el.focus();
			if (sel && el.setSelectionRange) el.setSelectionRange(sel[0], sel[1]);
		}
	} else {
		const first = document.querySelector("#page input[type=password], #page input[type=text]");
		if (first && (state.page === "password" || state.setup.step === "signin" || (state.page === "usb" && state.usb.step === "password"))) first.focus();
	}

	// the minutes since the robot was switched on, counted here between the app's updates
	clearInterval(usbClock);
	if (state.page === "usb" && state.usb.step === "wait") {
		const since = Date.now() - state.usb.waitSeconds * 1000;
		const tick = () => {
			const el = document.getElementById("usbClock");
			const s = Math.floor((Date.now() - since) / 1000);
			if (el) el.textContent = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
		};
		tick();
		usbClock = setInterval(tick, 1000);
	}

	clearInterval(waitTimer);
	if (state.page === "password" && state.password.waitSeconds > 0) {
		let left = state.password.waitSeconds;
		waitTimer = setInterval(() => {
			left -= 1;
			const el = document.getElementById("wait");
			if (left <= 0) {
				clearInterval(waitTimer);
				state.password.waitSeconds = 0;
				draw();
			} else if (el) {
				el.textContent = waitText(left);
			}
		}, 1000);
	}
}

// While Add a phone is open: a phone that wasn't ready when it opened and is ready now has just been added. The panel
// closes and the phone is marked in the list for a few seconds, so it's plain that it worked.
function watchAdded() {
	const p = state.phones;
	if (!p || !local.adding || !p.toolsReady) return;
	if (p.paired && !local.pairedSince) {
		local.pairedSince = Date.now();
		setTimeout(draw, 15000);
	}
	const fresh = p.phones.find((ph) => ph.ready && !local.readyAtOpen.includes(ph.id));
	if (fresh) {
		local.adding = false;
		local.addedId = fresh.id;
		local.addedName = fresh.model;
		setTimeout(() => {
			if (local.addedId === fresh.id) local.addedId = null;
			draw();
		}, 6000);
	}
}

function run(button) {
	const cmd = button.dataset.cmd;
	switch (cmd) {
		case "local.adding":
			local.adding = !local.adding;
			if (local.adding) {
				local.readyAtOpen = state.phones.phones.filter((ph) => ph.ready).map((ph) => ph.id);
				local.pairedSince = 0;
				local.connectOpen = false;
				local.addedId = null;
				send("phones.addOpen");
			}
			draw();
			return;
		case "local.connect": local.connectOpen = true; draw(); return;
		case "local.tab": local.addTab = button.dataset.tab; draw(); return;
		case "find.typed": send(cmd, { text: local.typed }); return;
		case "password.submit": send(cmd, { password: local.password, remember: local.remember }); local.password = ""; return;
		case "setup.signin": send(cmd, { password: local.password, again: local.password2, remember: local.remember }); local.password = ""; local.password2 = ""; return;
		case "setup.typed": send(cmd, { text: local.setupTyped }); return;
		case "phones.pair": send(cmd, { address: local.pairAddress, code: local.pairCode }); local.pairCode = ""; return;
		case "phones.connect": send(cmd, { address: local.connectAddress }); return;
		case "usb.accept": send(cmd, { accepted: local.usbAccept }); return;
		case "usb.pick": local.usbBackedUp = false; local.usbRedo = null; break;
		case "usb.redo": local.usbRedo = button.dataset.id; local.usbBackedUp = false; draw(); return;
		case "usb.prepare": send(cmd, { id: button.dataset.id, backedUp: local.usbBackedUp }); local.usbBackedUp = false; return;
		case "usb.manual": local.usbBackedUp = false; send(cmd, { on: button.dataset.on === "1" }); return;
		case "usb.typed": send(cmd, { text: local.usbTyped }); return;
		case "usb.password": send(cmd, { password: local.usbPassword, again: local.usbAgain, remember: local.remember }); local.usbPassword = ""; local.usbAgain = ""; return;
		case "usb.restart": local.usbAccept = false; local.usbBackedUp = false; break;
	}
	send(cmd, { address: button.dataset.address, id: button.dataset.id, name: button.dataset.name, to: button.dataset.to });
}

document.addEventListener("click", (e) => {
	const b = e.target.closest("button[data-cmd]");
	if (b && !b.disabled) run(b);
});

document.addEventListener("input", (e) => {
	const t = e.target;
	if (t.id && t.id in local) local[t.id] = t.type === "checkbox" ? t.checked : t.value;
});

document.addEventListener("change", (e) => {
	const t = e.target;
	if (t.id === "remember") local.remember = t.checked;
	// the ticks that unlock a button
	if (t.id === "usbAccept" || t.id === "usbBackedUp") draw();
	if (t.dataset.setting) send("setting." + t.dataset.setting, { value: t.checked });
});

// Enter in a field presses the button next to it
document.addEventListener("keydown", (e) => {
	if (e.key !== "Enter" || e.target.tagName !== "INPUT" || e.target.type === "checkbox") return;
	const scope = e.target.closest(".field, .card");
	const b = scope && scope.querySelector("button[data-cmd]:not([disabled])");
	if (b) {
		e.preventDefault();
		run(b);
	}
});

if (host) {
	host.addEventListener("message", (e) => {
		const json = JSON.stringify(e.data);
		if (json === lastJson) return;
		lastJson = json;
		state = e.data;
		watchAdded();
		drawWhenReleased();
	});
	send("ready");
}
