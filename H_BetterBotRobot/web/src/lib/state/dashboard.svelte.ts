import { toast } from 'svelte-sonner';
import * as api from '$lib/sdk';
import type { HistoryRun, Mode, RobotSetting, Room, RobotStatus, Water } from '$lib/sdk';
import type { RunClock } from '$lib/robot/status';

/** The clean mode as the dashboard's pickers hold it. */
export type ModePicks = { type: string; fan: string; water: string; passes: string };

// The dashboard's view of the robot: its state and clean mode (asked every 3 s), the rooms, its settings and its water
// levels. The mode lives on the robot, never as a copy here: Home Assistant and the SwitchBot app change the same one.
export class Dashboard {
	/** The robot's last answer; null until the first. */
	robot = $state<RobotStatus | null>(null);
	/** The last ask got no answer. */
	offline = $state(false);
	/** The clean going on. */
	clock = $state<RunClock | null>(null);
	/** The newest clean that is over. */
	lastRun = $state<HistoryRun | null>(null);
	now = $state(Date.now());
	rooms = $state<Room[]>([]);
	settings = $state<RobotSetting[] | null>(null);
	water = $state<Water | null>(null);
	/** Empty until the robot has told its mode: a pick saves the whole mode, so nothing can be picked before. */
	mode = $state<ModePicks>({ type: '', fan: '', water: '', passes: '' });
	/** The most passes a clean can have: 5 until the robot says its own number, so the boxes don't jump. */
	passesMax = $state(5);
	/** The command being sent, "" when none. */
	busy = $state('');
	/** The pump table changes only while the robot rests on its dock: its motor driver restarts to load it. */
	restingOnDock = $derived(!!this.robot?.docked && this.robot?.state === 'docked');

	#orderSaving: Promise<void> | null = null;
	#orderWanted: string[] | null = null;
	// a pick nobody has sent yet, whether one is being sent, and how many were made: an answer older than a pick is not shown
	#unsent = false;
	#sending = false;
	#picks = 0;
	// whether lastRun was asked for since the robot last cleaned
	#lastRunAsked = false;

	/** Loads everything and keeps asking; returns the stop. */
	start() {
		this.refresh();
		this.#loadOnce();
		const poll = setInterval(() => this.refresh(), 3000);
		// back from the SwitchBot app: a setting may have been changed there
		const seen = () => document.visibilityState === 'visible' && this.loadSettings();
		document.addEventListener('visibilitychange', seen);
		return () => {
			clearInterval(poll);
			document.removeEventListener('visibilitychange', seen);
		};
	}

	async #loadOnce() {
		await Promise.all([
			api.getRooms().then((rooms) => (this.rooms = rooms), () => {}), // else no rooms are shown
			api.getWater().then((water) => (this.water = water), () => {}), // else the levels every robot has
			this.loadSettings()
		]);
	}

	async loadSettings() {
		this.settings = await api.getRobotSettings().catch(() => this.settings ?? []);
	}

	/** Changes one of the robot's own settings: an option's value, a number, or 1 and 0 for on and off. */
	async changeSetting(key: string, value: number) {
		try {
			const now = await api.changeRobotSetting(key, { value });
			this.settings = this.settings?.map((s) => (s.key === key ? now : s)) ?? null;
		} catch (e) {
			toast.error(`Not changed: ${api.errorText(e)}`);
			await this.loadSettings();
		}
	}

	async refresh() {
		try {
			this.robot = await api.getStatus();
			this.offline = false;
		} catch {
			this.offline = true;
		}
		this.now = Date.now();
		await Promise.all([this.loadMode(), this.#loadRun()]);
	}

	/** The times under the state: this clean's start while one is going on, else the last clean. */
	async #loadRun() {
		const state = this.robot?.state;
		if (this.offline || !state) return;
		if (state === 'cleaning' || state === 'paused') {
			this.#lastRunAsked = false;
			if (!this.clock) {
				const trail = await api.getTrail().catch(() => null);
				if (trail?.running && trail.started) this.clock = { started: trail.started };
			}
			if (this.clock) this.clock.pausedAt = state === 'paused' ? (this.clock.pausedAt ?? Date.now()) : undefined;
			return;
		}
		this.clock = null;
		if (this.#lastRunAsked) return;
		this.#lastRunAsked = true;
		const runs = await api.listHistory().catch(() => null);
		this.lastRun = runs?.filter((r) => r.ended > 0).reduce<HistoryRun | null>((a, b) => (a && a.started > b.started ? a : b), null) ?? null;
	}

	async loadMode() {
		const picks = this.#picks;
		try {
			const mode = await api.getMode();
			if (this.#sending || picks !== this.#picks) return;
			this.#showMode(mode);
			this.passesMax = mode.passesMax ?? this.passesMax;
		} catch {
			// the next poll tries again
		}
	}

	/** Shows the pick at once and saves the mode on the robot, one save at a time: the newest picks win. */
	async setMode(field: keyof ModePicks, value: string) {
		this.mode[field] = value;
		this.#picks++;
		this.#unsent = true;
		if (this.#sending) return;
		this.#sending = true;
		let refused = false;
		while (this.#unsent) {
			this.#unsent = false;
			const m = this.mode;
			try {
				const saved = await api.setMode({ type: m.type, suction: +m.fan, water: +m.water, passes: +m.passes });
				refused = false;
				if (!this.#unsent) this.#showMode(saved);
			} catch (e) {
				refused = true;
				toast.error(`Mode not changed: ${api.errorText(e)}`);
			}
		}
		this.#sending = false;
		if (refused) await this.loadMode();
	}

	#showMode(m: Mode) {
		this.mode = { type: m.type, fan: String(m.suction), water: String(m.water), passes: String(m.passes) };
	}

	/** Sends one command, says how it went, then shows the robot's state after it. */
	async act(what: string, send: () => Promise<unknown>, done: string) {
		this.busy = what;
		try {
			await send();
			toast.success(done);
		} catch (e) {
			toast.error(`Not done: ${api.errorText(e)}`);
		} finally {
			this.busy = '';
			await this.refresh();
		}
	}

	/**
	 * Stores the room order on the robot, so both phones show it too. One save at a time, the newest order wins; a
	 * failed save says why and shows the robot's order again.
	 */
	saveOrder(ids: string[]) {
		this.#orderWanted = ids;
		this.#orderSaving ??= (async () => {
			while (this.#orderWanted) {
				const sent = this.#orderWanted;
				try {
					const saved = await api.setRoomOrder({ ids: sent });
					if (this.#orderWanted === sent) {
						this.#orderWanted = null;
						if (saved.length) this.rooms = saved;
					}
				} catch (e) {
					this.#orderWanted = null;
					toast.error(`Room order not saved: ${api.errorText(e)}`);
					this.rooms = await api.getRooms().catch(() => this.rooms);
				}
			}
			this.#orderSaving = null;
		})();
	}
}
