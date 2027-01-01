import { base } from '$app/paths';
import { download } from '$lib/robot/download';
import { readPictures } from '$lib/robot/mjpeg';
import { Recording, prepareRecording } from './recording.svelte';

// no picture for this long: the line is dead, ask again
const FIRST_PICTURE_MS = 5000;
const NEXT_PICTURE_MS = 3500;
// a picture this much later than the best one seen is late; this many in a row and old video piles up on the way
const LATE_MS = 1500;
const LATE_PICTURES = 3;
// refusals in a row (somebody else watches, the last stream isn't let go yet) before the reason stays on screen
const MOST_REFUSALS = 5;

/** The robot said no to the camera, in its own words. */
class Refused extends Error {}

// The robot's live picture. A stream that breaks, stalls or falls behind is asked for again until stop().
export class LiveCamera {
	on = $state(false);
	status = $state('Camera off');
	/** The newest picture as an address for an <img>; "" while there is none. */
	picture = $state('');
	recording = new Recording();
	#newest: Blob | null = null;
	#request: AbortController | undefined;
	// counts the starts and stops: a loop that finds another number is over
	#run = 0;

	async start() {
		if (this.on) return;
		this.on = true;
		this.status = 'Connecting…';
		prepareRecording();
		const run = ++this.#run;
		let refusals = 0;
		while (run === this.#run) {
			let why = 'the stream ended';
			try {
				await this.#watch(run, () => (refusals = 0));
			} catch (e) {
				why = e instanceof Error ? e.message : String(e);
				if (run === this.#run && e instanceof Refused && ++refusals >= MOST_REFUSALS) this.stop(why);
			}
			if (run !== this.#run) return;
			console.warn(`[H Better Bot camera] asking again: ${why}`);
			this.#show(null);
			this.status = 'Reconnecting…';
			await new Promise((done) => setTimeout(done, refusals ? 2000 : 800));
		}
	}

	stop(status = 'Camera off') {
		this.recording.stop();
		this.#run++;
		this.#request?.abort();
		this.on = false;
		this.status = status;
		this.#show(null);
	}

	takePicture() {
		if (this.#newest) download(this.#newest, 'jpg');
	}

	record() {
		if (this.#newest) this.recording.start(this.#newest);
	}

	/** One stream, from the ask to its end. Throws why it ended early. */
	async #watch(run: number, onOpen: () => void) {
		const request = new AbortController();
		this.#request = request;
		const giveUpAfter = (ms: number, why: string) => setTimeout(() => request.abort(new Error(why)), ms);
		let patience = giveUpAfter(FIRST_PICTURE_MS, 'no first picture');
		try {
			const answer = await fetch(`${base}/api/camera/live`, { signal: request.signal, cache: 'no-store' });
			const said = answer.ok ? '' : await refusal(answer);
			if (run !== this.#run) return;
			if (answer.status === 401) return this.stop('Sign in again to view the camera');
			// not allowed from here (the relay's switch): asking again changes nothing
			if (answer.status === 403) return this.stop(said);
			if (!answer.ok || !answer.body) throw new Refused(said);
			onOpen();
			// how far behind the pictures are, against the best one of this stream: the two clocks needn't agree
			let bestLag = Infinity;
			let late = 0;
			await readPictures(answer.body, (picture, takenAt) => {
				if (run !== this.#run) return;
				this.#show(picture);
				this.status = 'Live';
				this.recording.add(picture);
				if (takenAt) {
					const lag = Date.now() - takenAt;
					bestLag = Math.min(bestLag, lag);
					late = lag - bestLag > LATE_MS ? late + 1 : 0;
					if (late >= LATE_PICTURES) request.abort(new Error('the video fell behind'));
				}
				clearTimeout(patience);
				patience = giveUpAfter(NEXT_PICTURE_MS, 'no next picture');
			});
		} finally {
			clearTimeout(patience);
			request.abort();
		}
	}

	#show(picture: Blob | null) {
		if (this.picture) URL.revokeObjectURL(this.picture);
		this.#newest = picture;
		this.picture = picture ? URL.createObjectURL(picture) : '';
	}
}

/** Why the robot refused: {"error": …} or a plain sentence. A page of HTML (a proxy's) says nothing. */
async function refusal(answer: Response): Promise<string> {
	let why = (await answer.text().catch(() => '')).trim();
	try {
		why = String(JSON.parse(why).error ?? '');
	} catch {
		// a plain sentence
	}
	if (!why || why.startsWith('<')) return 'The camera is not available';
	return why.charAt(0).toUpperCase() + why.slice(1);
}
