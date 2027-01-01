<script lang="ts">
	import type { MapEditor } from '$lib/state/mapEditor.svelte';
	import { Dialog } from '$lib/kit';

	// The floor of the picked room: the robot lays its cleaning lines along the planks.
	let { m, open = $bindable(false) }: { m: MapEditor; open: boolean } = $props();

	const FLOORS = [
		{ id: 'wood_floor_h', name: 'Planks, left to right', icon: 'M0 9H36M0 18H36M0 27H36M12 0V9M24 9V18M12 18V27M24 27V36' },
		{ id: 'wood_floor_v', name: 'Planks, top to bottom', icon: 'M9 0V36M18 0V36M27 0V36M0 12H9M9 24H18M18 12H27M27 24H36' },
		{ id: 'ceramic', name: 'Tile', icon: 'M0 0L36 36M0 36L36 0M-18 0L18 36M18 0L54 36M18 0L-18 36M54 0L18 36' },
		{ id: 'tatami', name: 'Tatami', icon: 'M18 0V36M0 18H18' }
	];

	function pick(floor: string) {
		open = false;
		m.setFloor(floor);
	}
</script>

<Dialog bind:open title="Floor of {m.oneRoom?.name ?? 'room'}" description="Planks show which way they run on this map; the robot uses this when it plans its lines.">
	<div class="grid gap-2">
		{#each FLOORS as floor (floor.id)}
			{@const now = m.oneRoom?.floor === floor.id}
			<button
				type="button"
				disabled={now || m.busy}
				onclick={() => pick(floor.id)}
				class="flex items-center gap-3 rounded-lg border p-2 text-left text-sm {now ? 'border-primary bg-primary/20' : 'hover:bg-accent'}"
			>
				<svg viewBox="0 0 36 36" class="size-9 shrink-0 rounded bg-secondary">
					<g stroke="white" stroke-opacity="0.75" stroke-width="1.5" fill="none">
						<path d={floor.icon} />
						{#if floor.id === 'tatami'}<rect x="1" y="1" width="34" height="34" />{/if}
					</g>
				</svg>
				<span class="flex-1">{floor.name}</span>
				{#if now}<span class="text-primary text-xs font-semibold">Now</span>{/if}
			</button>
		{/each}
	</div>
</Dialog>
