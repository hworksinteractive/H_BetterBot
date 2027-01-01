import { toast } from 'svelte-sonner';
import { download } from '$lib/robot/download';

// MP4 where the browser can write it (Chromium, so the Windows app too), WebM elsewhere.
const FORMATS = ['video/mp4;codecs=avc1', 'video/mp4', 'video/webm;codecs=vp9', 'video/webm'];

// A page's first recorder may need seconds to start, the later ones none.
const ENCODER_READY = 10_000;
// Stopped sooner than this after its start, a recorder may give an empty file.
const SHORTEST_VIDEO = 300;

const pause = (ms: number) => new Promise<void>((done) => setTimeout(done, ms));

/**
 * Records a canvas. The browser takes a picture only when something is drawn, so the canvas is drawn onto itself all along:
 * a camera that stands still keeps its time in the video, and one stopped at once still gets its first picture.
 */
function recorderOf(canvas: HTMLCanvasElement): MediaRecorder {
	const pen = canvas.getContext('2d');
	const redraw = setInterval(() => pen?.drawImage(canvas, 0, 0), 100);
	const recorder = new MediaRecorder(canvas.captureStream(10), { mimeType: FORMATS.find((f) => MediaRecorder.isTypeSupported(f)) });
	recorder.addEventListener('stop', () => clearInterval(redraw));
	return recorder;
}

let prepared = false;

/** Gets the slow first recorder out of the way with one nobody sees; called when the camera starts. */
export function prepareRecording() {
	if (prepared) return;
	prepared = true;
	const recorder = recorderOf(document.createElement('canvas'));
	recorder.onstart = () => recorder.stop();
	recorder.start();
}

// A video of the live picture: every picture is drawn on a canvas, and the browser records the canvas.
export class Recording {
	on = $state(false);
	/** Seconds in the video so far; null until the browser really records. */
	seconds = $state<number | null>(null);
	#canvas: HTMLCanvasElement | null = null;
	#recorder: Promise<MediaRecorder | null> = Promise.resolve(null);
	#clock: ReturnType<typeof setInterval> | undefined;
	#videos = 0;

	/** Starts a video that opens with this picture. */
	start(first: Blob) {
		if (this.on) return;
		this.on = true;
		this.#recorder = this.#record(first, ++this.#videos);
	}

	/** Gives the recorder as soon as it can be stopped without losing the video. */
	async #record(first: Blob, video: number): Promise<MediaRecorder | null> {
		const running = () => this.on && this.#videos === video;
		const image = await createImageBitmap(first).catch(() => null);
		if (!image) {
			if (running()) this.stop();
			toast.error('The video could not be started. Try again.');
			return null;
		}
		// the first picture's size stays for the whole video: a canvas that changes size breaks the recording
		const canvas = document.createElement('canvas');
		canvas.width = image.width - (image.width % 2);
		canvas.height = image.height - (image.height % 2);
		canvas.getContext('2d')?.drawImage(image, 0, 0, canvas.width, canvas.height);
		image.close();
		if (running()) this.#canvas = canvas;

		const recorder = recorderOf(canvas);
		const parts: Blob[] = [];
		recorder.ondataavailable = (e) => parts.push(e.data);
		recorder.onstop = () => {
			if (running()) this.stop(); // the browser gave up by itself
			const file = new Blob(parts, { type: recorder.mimeType });
			if (file.size) download(file, recorder.mimeType.includes('mp4') ? 'mp4' : 'webm');
			else toast.error('The video could not be saved. Record it again.');
		};
		const started = new Promise<void>((ready) => {
			recorder.onstart = () => {
				if (running()) this.#count();
				ready();
			};
		});
		recorder.start(1000);
		await Promise.race([started, pause(ENCODER_READY)]);
		await pause(SHORTEST_VIDEO);
		return recorder;
	}

	/** The next picture of the video. */
	async add(picture: Blob) {
		if (!this.#canvas) return;
		const image = await createImageBitmap(picture).catch(() => null); // a broken one: the video keeps the one before
		if (!image) return;
		this.#canvas?.getContext('2d')?.drawImage(image, 0, 0, this.#canvas.width, this.#canvas.height);
		image.close();
	}

	/** Ends the video and saves it. */
	stop() {
		this.on = false;
		this.seconds = null;
		clearInterval(this.#clock);
		this.#canvas = null;
		this.#recorder.then((recorder) => recorder?.state === 'recording' && recorder.stop());
	}

	#count() {
		const from = performance.now();
		this.seconds = 0;
		this.#clock = setInterval(() => (this.seconds = Math.floor((performance.now() - from) / 1000)), 500);
	}
}
