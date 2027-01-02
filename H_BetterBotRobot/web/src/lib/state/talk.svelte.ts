import { openLine } from '$lib/robot/line';
import { openMicrophone } from '$lib/robot/microphone';

// The robot answers every piece of sound. More than this many without an answer, 0.6 s: the line is too slow and gets no
// more, or a stop would wait behind old words.
const MOST_UNHEARD = 15;
const NO_ANSWER_MS = 3000;
const LOST = 'The robot no longer plays your voice. Turn on Talk again.';
// a microphone that works is never this quiet, not even in a silent room; seen over two seconds of sound
const SILENCE = 10;
const LISTEN_BYTES = 64000;

// The driver's voice, played by the robot. Goes over its own connection, so a stop never waits behind it.
export class Talk {
	on = $state(false);
	/** The robot plays what the microphone hears. */
	live = $state(false);
	/** The browser may be asking for the microphone. */
	asking = $state(false);
	/** The microphone gives no sound at all: muted, or the wrong one. */
	silent = $state(false);
	/** Why it went off by itself. */
	problem = $state('');
	#closeMicrophone: (() => void) | undefined;
	#socket: WebSocket | undefined;
	// counts the starts and stops: a start that finds another number is over
	#run = 0;
	#heardNothing = 0;
	#unheard = 0;
	#answeredAt = 0;

	async start() {
		if (this.on) return;
		this.on = true;
		this.problem = '';
		const run = ++this.#run;
		this.asking = true;
		try {
			await openMicrophone({
				opening: (close) => (run === this.#run ? (this.#closeMicrophone = close) : close()),
				hear: (sound) => {
					if (run !== this.#run) return;
					this.#listen(sound);
					this.#send(sound);
				},
				lost: (why) => run === this.#run && this.stop(why)
			});
			if (run !== this.#run) return;
		} catch (e) {
			if (run === this.#run) this.stop((e as Error).message);
			return;
		} finally {
			if (run === this.#run) this.asking = false;
		}

		const socket = openLine('/api/drive/talk');
		this.#socket = socket;
		this.#unheard = 0;
		socket.onmessage = ({ data }) => {
			if (run !== this.#run) return;
			if (data === 'talking') this.live = true;
			else if (data === 'heard') {
				this.#unheard--;
				this.#answeredAt = Date.now();
			} else if (typeof data === 'string' && data.startsWith('ended: ')) this.stop(data.slice('ended: '.length));
		};
		socket.onclose = () => run === this.#run && this.stop(LOST);
	}

	/** Another microphone: it has its own two seconds. */
	again() {
		this.#heardNothing = 0;
		this.silent = false;
	}

	#send(sound: ArrayBuffer) {
		if (!this.live || this.#socket?.readyState !== WebSocket.OPEN) return;
		if (this.#unheard === 0) this.#answeredAt = Date.now();
		if (this.#unheard < MOST_UNHEARD) {
			this.#unheard++;
			this.#socket.send(sound);
		} else if (Date.now() - this.#answeredAt > NO_ANSWER_MS) this.stop(LOST);
	}

	#listen(sound: ArrayBuffer) {
		if (new Int16Array(sound).some((value) => Math.abs(value) >= SILENCE)) this.#heardNothing = -Infinity;
		else this.#heardNothing += sound.byteLength;
		this.silent = this.#heardNothing >= LISTEN_BYTES;
	}

	stop(problem = '') {
		this.again();
		this.#run++;
		this.#closeMicrophone?.();
		this.#closeMicrophone = undefined;
		this.#socket?.close();
		this.#socket = undefined;
		this.on = this.live = this.asking = false;
		this.problem = problem;
	}
}
