import { toast } from 'svelte-sonner';
import QRCode from 'qrcode';
import * as api from '$lib/sdk';
import type { AwayLink, Away, AwayOptions, InUse } from '$lib/sdk';

// Reaching the robot from away: its relay connection (asked every 5 s while the page is open), what callers from away
// may use, and the connect link the apps scan. The link holds the robot's address and, with a relay, the relay's key;
// never the password.
export class RemoteAccess {
	status = $state<Away | null>(null);
	options = $state<AwayOptions | null>(null);
	/** Who has the camera or the controls right now. */
	inUse = $state<InUse | null>(null);
	link = $state<AwayLink | null>(null);
	linkQr = $state('');
	/** The page was opened through a relay: the robot answers 403 to everything on it. */
	away = $state(false);
	busy = $state('');

	start() {
		this.load();
		this.loadOptions();
		this.loadLink();
		const poll = setInterval(() => this.load(), 5000);
		return () => clearInterval(poll);
	}

	// a failed ask keeps the last status rather than a message every 5 s
	async load() {
		try {
			this.status = await api.getAway();
			this.away = false;
			this.inUse = await api.getInUse();
		} catch (e) {
			if ((e as { status?: number })?.status === 403) this.away = true;
		}
	}

	async loadOptions() {
		try {
			this.options = await api.getAwayOptions();
		} catch {
			// no switches shown
		}
	}

	async loadLink() {
		try {
			this.link = await api.getAwayLink();
			this.linkQr = await QRCode.toString(this.link.link, { type: 'svg', margin: 1, errorCorrectionLevel: 'M' });
		} catch {
			this.link = null;
			this.linkQr = '';
		}
	}

	/** Connects to the relay the setup text names; the link then carries its key. */
	async connect(text: string): Promise<boolean> {
		return this.#change(() => api.setUpAway({ text }), 'Relay saved. The robot is connecting to it now.', 'Could not use that setup text');
	}

	async turnOff(): Promise<boolean> {
		return this.#change(() => api.turnOffAway(), 'Remote access is off.', 'Could not turn remote access off');
	}

	async #change(send: () => Promise<Away>, done: string, failed: string): Promise<boolean> {
		this.busy = 'relay';
		try {
			this.status = await send();
			toast.success(done);
			this.loadLink();
			return true;
		} catch (e) {
			toast.error(api.errorText(e, failed));
			return false;
		} finally {
			this.busy = '';
		}
	}

	async setOption(change: Partial<AwayOptions>) {
		if (!this.options) return;
		this.busy = 'options';
		try {
			this.options = await api.setAwayOptions({ ...this.options, ...change });
		} catch (e) {
			toast.error(api.errorText(e, 'Could not save that'));
		} finally {
			this.busy = '';
		}
	}
}
