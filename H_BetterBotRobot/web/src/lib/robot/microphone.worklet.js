// @ts-nocheck the names of the sound thread are unknown to the checker
// Runs beside the page, on the browser's sound thread: the microphone at whatever rate it has goes in, 16-bit mono sound
// at 16 kHz comes out, 40 ms at a time.
const RATE = 16000;

class Microphone extends AudioWorkletProcessor {
	#out = new Int16Array(RATE / 25);
	#filled = 0;
	// the sample under way is the mean of the sound it covers
	#covers = sampleRate / RATE;
	#sum = 0;
	#covered = 0;

	process([input]) {
		for (const x of input[0] ?? []) {
			for (let left = 1; left > 0; ) {
				const take = Math.min(left, this.#covers - this.#covered);
				this.#sum += x * take;
				this.#covered += take;
				left -= take;
				if (this.#covers - this.#covered < 1e-6) this.#next();
			}
		}
		return true;
	}

	#next() {
		this.#out[this.#filled++] = Math.max(-1, Math.min(1, this.#sum / this.#covers)) * 32767;
		this.#sum = this.#covered = 0;
		if (this.#filled < this.#out.length) return;
		this.port.postMessage(this.#out.slice().buffer);
		this.#filled = 0;
	}
}

registerProcessor('microphone', Microphone);
