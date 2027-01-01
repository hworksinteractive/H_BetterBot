import { base } from '$app/paths';
import type { IconName } from '$lib/kit/icons';

export type Direction = 'forward' | 'left' | 'right';

/** Left to right as the buttons lie. No way back: the robot has no eyes behind. */
export const DIRECTIONS: { id: Direction; key: string; name: string; icon: IconName }[] = [
	{ id: 'left', key: 'A', name: 'Turn left', icon: 'turn-left' },
	{ id: 'forward', key: 'W', name: 'Forward', icon: 'forward' },
	{ id: 'right', key: 'D', name: 'Turn right', icon: 'turn-right' }
];

// The robot keeps a dropped session, standing still, for 20 s: coming back within this goes on without backing off the
// dock again.
const COME_BACK_MS = 15000;
// The robot stops by itself when it hears nothing, so what is held is said again and again.
const REPEAT_MS = 180;

const STOPPED = 'The robot ended driving, or it is not available';

// Driving by hand. Nothing moves before arm(), and a drive lasts only as long as something is held.
export class Driving {
	armed = $state(false);
	/** From arm() to the end of the session, reconnects included. */
	inSession = $state(false);
	/** The headlight; the robot switches it off when the session ends. */
	light = $state(false);
	/** Bypass sensors: a press gets past what the robot's sensors say. Off after every session and every drop. */
	bypass = $state(false);
	vacuumOff = $state(true);
	status = $state('Disarmed');
	/** What is held, and by which key or finger. */
	held = $state<{ direction: Direction; by: string | number } | null>(null);
	#socket: WebSocket | null = null;
	#repeat: ReturnType<typeof setInterval> | undefined;
	/** When the connection dropped while armed; 0 when it didn't. */
	#droppedAt = 0;

	arm() {
		if (this.#socket) return;
		const url = new URL(`${base}/api/drive`, location.href);
		url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
		const socket = new WebSocket(url);
		this.#socket = socket;
		this.inSession = true;
		this.status = 'Getting ready to drive…';
		const current = () => this.#socket === socket;
		// the session is over on the robot's side: nothing more is said to it, a word now could stop it on its way home
		const over = (why: string) => {
			this.#socket = null;
			socket.close();
			this.disarm(why);
		};

		socket.onopen = () => {
			if (!current()) return socket.close();
			// open again, but too late: the robot may have let go, and arming would start over, backing off the dock
			if (this.#droppedAt && Date.now() - this.#droppedAt >= COME_BACK_MS) return over('Connection lost');
			socket.send(this.vacuumOff ? 'arm-quiet' : 'arm');
		};
		socket.onmessage = ({ data }) => {
			if (!current()) return;
			// "ended: <why>": the robot is done with this session (15 minutes without a move), no drop to come back from
			if (typeof data === 'string' && data.startsWith('ended: ')) return over(data.slice('ended: '.length).trim() || STOPPED);
			if (data !== 'armed') return;
			this.armed = true;
			this.status = this.#droppedAt ? 'Armed, connected again' : 'Armed';
			this.#droppedAt = 0;
			this.#repeat = setInterval(() => {
				// a line that is still busy gets no more words: old ones must not pile up
				if (socket.readyState === WebSocket.OPEN && socket.bufferedAmount === 0) socket.send(this.held?.direction ?? 'idle');
			}, REPEAT_MS);
		};
		socket.onclose = () => {
			if (!current()) return;
			if (!this.armed && !this.#droppedAt) return this.disarm(STOPPED);
			this.#droppedAt ||= Date.now();
			if (Date.now() - this.#droppedAt >= COME_BACK_MS) return this.disarm('Connection lost');
			// the robot has stopped the wheels; nothing moves until the next press
			clearInterval(this.#repeat);
			this.#socket = null;
			this.held = null;
			this.armed = false;
			this.light = false;
			this.bypass = false;
			this.status = 'Connection lost, connecting again…';
			setTimeout(() => this.#droppedAt && this.arm(), 1000);
		};
	}

	disarm(status = 'Disarmed') {
		clearInterval(this.#repeat);
		const socket = this.#socket;
		this.#socket = null;
		if (socket?.readyState === WebSocket.OPEN) socket.send('disarm');
		socket?.close();
		this.#droppedAt = 0;
		this.held = null;
		this.inSession = false;
		this.armed = false;
		this.light = false;
		this.bypass = false;
		this.status = status;
	}

	/** Starts moving; one thing at a time, the first one held wins. */
	hold(direction: Direction, by: string | number) {
		if (!this.armed || this.held) return;
		this.held = { direction, by };
		this.#say(direction);
	}

	/** Stops when what held it lets go; without `by`, whatever holds it. */
	release(by?: string | number) {
		if (!this.held || (by !== undefined && this.held.by !== by)) return;
		this.held = null;
		this.#say('idle');
	}

	setLight(on: boolean) {
		if (!this.armed) return;
		this.light = on;
		this.#say(on ? 'light-on' : 'light-off');
	}

	setBypass(on: boolean) {
		if (!this.armed) return;
		this.release();
		this.bypass = on;
		this.#say(on ? 'bypass-on' : 'bypass-off');
	}

	#say(word: string) {
		if (this.#socket?.readyState === WebSocket.OPEN) this.#socket.send(word);
	}
}
