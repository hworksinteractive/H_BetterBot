<script lang="ts">
	import * as api from '$lib/sdk';
	import type { Dashboard } from '$lib/state/dashboard.svelte';

	let { d }: { d: Dashboard } = $props();

	let picked = $state<Record<string, boolean>>({});
	const pickedIds = $derived(d.rooms.filter((r) => picked[r.id]).map((r) => r.id));

	const hint = $derived.by(() => {
		if (pickedIds.length === 0) return 'Pick rooms to clean only those. Hold and drag to change their order.';
		return pickedIds.length === 1 ? '1 room picked.' : `${pickedIds.length} rooms picked. They are cleaned in the order shown.`;
	});
	const cleanName = $derived(pickedIds.length === 0 ? 'Clean rooms' : `Clean ${pickedIds.length} room${pickedIds.length > 1 ? 's' : ''}`);

	// Laying the rooms out: hold one (mouse or finger) for a moment, drag it, let go. A quick tap still picks the room,
	// a drag never does.
	const HOLD_MS = 350;
	const SLOP_PX = 8;
	let held = $state<{ id: string; pointer: number; x: number; y: number; dragging: boolean } | null>(null);
	let holdTimer: ReturnType<typeof setTimeout> | undefined;
	let swallowClick = false;

	function press(e: PointerEvent, id: string) {
		if (e.button !== 0 || !(e.currentTarget instanceof HTMLElement)) return;
		e.currentTarget.setPointerCapture(e.pointerId);
		held = { id, pointer: e.pointerId, x: e.clientX, y: e.clientY, dragging: false };
		clearTimeout(holdTimer);
		holdTimer = setTimeout(() => {
			if (held?.id === id) held.dragging = true;
		}, HOLD_MS);
	}

	function move(e: PointerEvent) {
		if (held?.pointer !== e.pointerId) return;
		if (!held.dragging) {
			// moved before the hold: no drag (a phone may be scrolling the page)
			if (Math.hypot(e.clientX - held.x, e.clientY - held.y) > SLOP_PX) letGo();
			return;
		}
		const id = held.id;
		const over = document
			.elementsFromPoint(e.clientX, e.clientY)
			.map((el) => el.closest<HTMLElement>('[data-room-id]'))
			.find((el) => el && el.dataset.roomId !== id)?.dataset.roomId;
		const from = d.rooms.findIndex((r) => r.id === id);
		const to = d.rooms.findIndex((r) => r.id === over);
		if (from >= 0 && to >= 0 && from !== to) {
			const rooms = [...d.rooms];
			rooms.splice(to, 0, ...rooms.splice(from, 1));
			d.rooms = rooms;
		}
	}

	function release(e: PointerEvent) {
		if (held?.pointer !== e.pointerId) return;
		const dropped = held.dragging;
		letGo();
		if (dropped) {
			// the click that may follow the drop must not pick the room; if none comes, the next real click counts
			swallowClick = true;
			setTimeout(() => (swallowClick = false), 60);
			d.saveOrder(d.rooms.map((r) => r.id));
		}
	}

	function letGo() {
		clearTimeout(holdTimer);
		held = null;
	}

	function tap(id: string) {
		if (swallowClick) swallowClick = false;
		else picked[id] = !picked[id];
	}

	// a finger dragging a room must not scroll the page, and only a non-passive touchmove can stop that
	function holdPageStill(node: HTMLElement) {
		const still = (e: TouchEvent) => {
			if (held?.dragging) e.preventDefault();
		};
		node.addEventListener('touchmove', still, { passive: false });
		return { destroy: () => node.removeEventListener('touchmove', still) };
	}

	function cleanPicked() {
		const rooms = pickedIds;
		d.act('rooms', () => api.cleanRooms({ rooms }), rooms.length > 1 ? `Cleaning ${rooms.length} rooms` : 'Cleaning the room');
		picked = {};
	}
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title">Rooms</h2>
	</div>
	<div class="hb-card-body">
		<div class="flex flex-wrap gap-2" use:holdPageStill>
			{#each d.rooms as r (r.id)}
				{@const dragged = held?.dragging && held.id === r.id}
				<button
					type="button"
					data-room-id={r.id}
					disabled={d.offline}
					onclick={() => tap(r.id)}
					onpointerdown={(e) => press(e, r.id)}
					onpointermove={move}
					onpointerup={release}
					onpointercancel={release}
					oncontextmenu={(e) => e.preventDefault()}
					style={dragged ? 'touch-action: none' : ''}
					aria-pressed={!!picked[r.id]}
					class="hb-chip touch-manipulation {dragged ? 'ring-primary scale-105 shadow-lg ring-2' : ''}"
				>
					{r.name}
				</button>
			{/each}
			{#if d.rooms.length === 0}
				<span class="text-muted-foreground">No rooms yet: the robot maps them on its first clean.</span>
			{/if}
		</div>
		{#if d.rooms.length > 0}
			<div class="mt-4 flex flex-wrap items-center justify-end gap-3">
				<p class="text-muted-foreground flex-1 basis-56 text-xs">{hint}</p>
				<button type="button" class="hb-btn" data-variant="secondary" disabled={!!d.busy || d.offline || pickedIds.length === 0} onclick={cleanPicked}>{cleanName}</button>
			</div>
		{/if}
	</div>
</section>
