import { toast } from 'svelte-sonner';
import * as api from '$lib/sdk';
import type { Map, MapRoom, HistoryRun, Trail, Zone } from '$lib/sdk';
import { MapFrame, boxAround, boxShape, runsByDay, type Box } from '$lib/robot/mapframe';
import { duration, runClock } from '$lib/robot/format';

/** How each zone kind is drawn: grays like the phone app's map, red only marks what gets cleaned. */
export const ZONE_LOOK: Record<string, { color: string; name: string }> = {
	carpet: { color: '#9a8f86', name: 'Carpet' },
	no_go: { color: '#e6e6e6', name: 'No-go' },
	no_mop: { color: '#b8b8b8', name: 'No-mop' },
	base: { color: '#a3a3a3', name: 'Dock' },
	other: { color: '#a3a3a3', name: 'Other' }
};
/** Rooms are grays (the floor texture shows on top); a picked room turns this red. */
export const ROOM_GRAYS = ['#707070', '#5c5c5c', '#828282', '#4e4e4e', '#909090'];
export const PICKED_RED = '#e53935';

/** Drawing on the map: a split line across one room, or the two corners of a new zone. */
export type Drawing = { kind: 'split'; roomId: string } | { kind: 'zone'; zone: string };
/** A zone being reshaped, in meters. */
export type ZoneEdit = Box & { id: string; kind: string; name: string };

// At most this many areas to clean at once, and how long a started area clean may take to show up on the robot.
export const MOST_AREAS = 10;
const AREA_START_WAIT_MS = 90_000;

// Everything the map page shows and changes: the map, the robot's path (asked every 3 s), what is picked, and the
// edits in progress. The components draw it and pass the pointer in.
export class MapEditor {
	map = $state<Map | null>(null);
	track = $state<Trail | null>(null);
	/** A run picked from the history: its path shows instead of the live one until closed. */
	shownRun = $state<HistoryRun | null>(null);
	runs = $state<HistoryRun[] | null>(null);
	picked = $state<Record<string, boolean>>({});
	busy = $state(false);

	/** Areas to clean, in meters. */
	areas = $state<Box[]>([]);
	activeArea = $state<number | null>(null);
	// After "Clean area" the areas stay put until that run is over; a start that never shows up frees them after 90 s.
	#areaRunSince = $state(0);
	#areaRunSeen = false;
	areasLocked = $derived(this.#areaRunSince > 0);

	drawing = $state<Drawing | null>(null);
	/** The points clicked while drawing, in map pixels. */
	clicks = $state<[number, number][]>([]);
	drawName = $state('');
	zoneEdit = $state<ZoneEdit | null>(null);

	frame = $derived(this.map ? new MapFrame(this.map) : null);
	rooms = $derived<MapRoom[]>(this.map?.rooms ?? []);
	zones = $derived<Zone[]>(this.map?.zones ?? []);
	/** The dock and unknown markers can't be edited. */
	editableZones = $derived(this.zones.filter((z) => z.kind !== 'base' && z.kind !== 'other'));
	pickedRooms = $derived(this.rooms.filter((r) => this.picked[r.id]).map((r) => r.id));
	pickedZones = $derived(this.editableZones.filter((z) => this.picked[z.id]).map((z) => z.id));
	oneRoom = $derived(this.pickedRooms.length === 1 ? (this.rooms.find((r) => r.id === this.pickedRooms[0]) ?? null) : null);
	oneZone = $derived(this.pickedZones.length === 1 ? (this.editableZones.find((z) => z.id === this.pickedZones[0]) ?? null) : null);
	panelOpen = $derived(!!(this.drawing || this.zoneEdit || this.pickedRooms.length || this.pickedZones.length));
	daysOfRuns = $derived(runsByDay(this.runs ?? []));

	constructor() {
		$effect(() => {
			const since = this.#areaRunSince;
			if (!since) return;
			if (this.track?.running) {
				this.#areaRunSeen = true;
				return;
			}
			if (this.#areaRunSeen) {
				this.#freeAreas();
				return;
			}
			// not started yet: a timer of its own, so the wait holds even while the path can't be read
			const timer = setTimeout(() => this.#freeAreas(), Math.max(0, AREA_START_WAIT_MS - (Date.now() - since)));
			return () => clearTimeout(timer);
		});
	}

	/** Loads the map and keeps asking for the path; returns the stop. */
	start() {
		this.load();
		this.loadTrack();
		const poll = setInterval(() => this.loadTrack(), 3000);
		return () => clearInterval(poll);
	}

	async load() {
		try {
			this.map = await api.getMap();
		} catch (e) {
			toast.error(api.errorText(e, 'Failed to load map'));
		}
	}

	async loadTrack() {
		this.track = await api.getTrail().catch(() => this.track);
	}

	/** The path on the map: the picked run's, else the live one. */
	path = $derived.by(() => {
		const from = this.shownRun ?? this.track;
		return this.frame?.path(from?.points, from?.actions) ?? { clean: '', drive: '' };
	});

	/** The line over the map that says what the path is. */
	pathTitle = $derived.by((): string => {
		const run = this.shownRun;
		if (run) return `Run ${runClock(run.started)} · ${duration(run.seconds)}${run.areaM2 > 0 ? ` · about ${run.areaM2.toFixed(1)} m²` : ''}`;
		const t = this.track;
		if (!t || !(t.points?.length ?? 0)) return '';
		const took = duration(t.seconds ?? 0);
		// no cleaning stroke yet: driving by remote, a trip to the dock, or a clean still on its way to its work
		const cleaning = (t.actions ?? []).some((a) => a === 1 || a === 2);
		if (t.running) return cleaning ? `Cleaning now · ${took}` : `On the way · ${took}`;
		return t.started ? `Last run ${runClock(t.started)} · ${took}` : '';
	});

	/** A zone's own name, else its kind numbered among its kind ("No-go 2"). Robots name new zones in Chinese. */
	zoneName(z: Zone): string {
		const named = z.name && [...z.name].every((c) => c.charCodeAt(0) <= 127);
		if (named) return z.name;
		const kind = ZONE_LOOK[z.kind].name;
		const sameKind = this.editableZones.filter((x) => x.kind === z.kind);
		return sameKind.length <= 1 ? kind : `${kind} ${sameKind.findIndex((x) => x.id === z.id) + 1}`;
	}

	/** Sends one change, says how it went and shows the robot's map after it; false when it failed. */
	async run(what: string, send: () => Promise<unknown>, done: string): Promise<boolean> {
		this.busy = true;
		try {
			await send();
			toast.success(done);
			this.picked = {};
			await this.load();
			return true;
		} catch (e) {
			toast.error(`${what} failed: ${api.errorText(e)}`);
			// a part of it may have gone through (one of several zones)
			this.map = await api.getMap().catch(() => this.map);
			return false;
		} finally {
			this.busy = false;
		}
	}

	/** A click on a room or zone: picks only it, or adds it with Ctrl, Cmd or Shift. */
	pick(id: string, e: MouseEvent) {
		if (this.drawing || this.zoneEdit) return;
		if (e.metaKey || e.ctrlKey || e.shiftKey) this.picked[id] = !this.picked[id];
		else this.picked = { [id]: true };
	}

	// ---- rooms

	cleanRooms() {
		const ids = [...this.pickedRooms];
		this.run('Clean', () => api.cleanRooms({ rooms: ids }), ids.length === 1 ? 'Cleaning 1 room' : `Cleaning ${ids.length} rooms`);
	}

	setFloor(floor: string) {
		const room = this.oneRoom;
		if (room) this.run('Floor', () => api.setRoomFloor({ id: room.id, floor }), 'Floor saved');
	}

	rename(name: string) {
		const room = this.oneRoom;
		if (room) this.run('Rename', () => api.renameRoom({ id: room.id, name }), 'Room renamed');
	}

	merge(name: string) {
		const ids = [...this.pickedRooms];
		this.run('Merge', () => api.mergeRooms({ ids, name }), 'Rooms merged');
	}

	// ---- drawing a split line or a new zone

	startSplit() {
		if (this.oneRoom) this.#draw({ kind: 'split', roomId: this.oneRoom.id });
	}

	startZone(zone: string) {
		this.#draw({ kind: 'zone', zone });
		this.picked = {};
	}

	#draw(drawing: Drawing) {
		this.drawing = drawing;
		this.clicks = [];
		this.drawName = '';
	}

	/** A click while drawing: two points make the line or the box; a third starts over. */
	addClick(at: [number, number]) {
		this.clicks = this.clicks.length >= 2 ? [at] : [...this.clicks, at];
	}

	stopDrawing() {
		this.drawing = null;
		this.clicks = [];
	}

	finishDrawing() {
		const f = this.frame;
		if (!this.drawing || this.clicks.length < 2 || !f) return;
		const [a, b] = this.clicks;
		const drawing = this.drawing;
		const name = this.drawName;
		this.stopDrawing();
		if (drawing.kind === 'split') {
			const line: [number, number, number, number] = [f.x(a[0]), f.y(a[1]), f.x(b[0]), f.y(b[1])];
			this.run('Split', () => api.splitRoom({ id: drawing.roomId, line, newName: name }), 'Room split');
		} else {
			const geometry = boxShape({ x0: f.x(a[0]), y0: f.y(a[1]), x1: f.x(b[0]), y1: f.y(b[1]) });
			this.run('Add zone', () => api.addZone({ kind: drawing.zone, geometry, name }), 'Zone added');
		}
	}

	// ---- zones

	editZone(z: Zone) {
		this.picked = { [z.id]: true };
		this.drawing = null;
		this.zoneEdit = { id: z.id, kind: z.kind, name: this.zoneName(z), ...boxAround(z.geometry) };
	}

	stopZoneEdit() {
		this.zoneEdit = null;
	}

	saveZone() {
		const e = this.zoneEdit;
		if (!e) return;
		this.zoneEdit = null;
		this.run('Save zone', () => api.changeZone({ id: e.id, name: e.name, geometry: boxShape(e) }), 'Zone updated');
	}

	removeZone(id: string) {
		this.zoneEdit = null;
		this.run('Delete', () => api.removeZone({ id }), 'Zone deleted');
	}

	deletePickedZones() {
		const ids = [...this.pickedZones];
		this.run(
			'Delete',
			async () => {
				for (const id of ids) await api.removeZone({ id });
			},
			`Deleted ${ids.length} zone${ids.length > 1 ? 's' : ''}`
		);
	}

	/** Esc or the panel's close: ends the edit or the drawing, else lets go of what is picked. */
	closePanel() {
		if (this.zoneEdit) this.stopZoneEdit();
		else if (this.drawing) this.stopDrawing();
		else this.picked = {};
	}

	// ---- areas

	/** A new 1.5 m square in the middle of the map. */
	addArea() {
		const f = this.frame;
		if (!f || !this.map) return;
		const x = f.x(this.map.width / 2);
		const y = f.y(this.map.height / 2);
		this.areas = [...this.areas, { x0: x - 0.75, y0: y - 0.75, x1: x + 0.75, y1: y + 0.75 }];
		this.activeArea = this.areas.length - 1;
		this.picked = {};
	}

	removeArea(i: number) {
		this.areas = this.areas.filter((_, k) => k !== i);
		this.activeArea = null;
	}

	async cleanAreas() {
		const shapes = this.areas.map(boxShape);
		this.activeArea = null;
		// locked at once; a start the robot refuses frees them again
		this.#areaRunSince = Date.now();
		this.#areaRunSeen = false;
		const started = await this.run('Clean area', () => api.cleanAreas({ areas: shapes }), shapes.length === 1 ? 'Cleaning 1 area' : `Cleaning ${shapes.length} areas`);
		if (!started) this.#freeAreas();
	}

	#freeAreas() {
		this.#areaRunSince = 0;
		this.#areaRunSeen = false;
	}

	// ---- the history

	async openHistory() {
		this.runs = null;
		try {
			this.runs = await api.listHistory();
		} catch (e) {
			this.runs = [];
			toast.error(api.errorText(e, 'Could not load the history'));
		}
	}

	async showRun(id: string) {
		try {
			this.shownRun = await api.getHistoryRun(id);
		} catch (e) {
			toast.error(api.errorText(e, 'Could not load that run'));
		}
	}
}
