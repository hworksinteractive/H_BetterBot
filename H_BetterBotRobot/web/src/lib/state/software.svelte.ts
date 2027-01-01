import { getSoftware } from '$lib/sdk';

// The robot program's version and whether a newer one waits. Asked once per page load; a failed ask is tried again
// the next time.
class Software {
	current = $state('');
	latest = $state('');
	updateWaiting = $state(false);
	#asked = false;

	async load() {
		if (this.#asked) return;
		this.#asked = true;
		try {
			const update = await getSoftware();
			this.current = update.current ?? '';
			this.latest = update.latest ?? '';
			this.updateWaiting = update.available ?? false;
		} catch {
			this.#asked = false;
		}
	}
}

export const software = new Software();
