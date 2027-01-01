<script lang="ts">
	import * as api from '$lib/sdk';
	import { MOST_AREAS, ROOM_GRAYS, ZONE_LOOK, type MapEditor } from '$lib/state/mapEditor.svelte';
	import { Icon, Menu } from '$lib/kit';

	let { m }: { m: MapEditor } = $props();

	const areasHint = $derived.by(() => {
		if (m.areas.length === 0) return 'Add an area, then drag it and pull its corner to size it.';
		if (m.activeArea !== null) return 'Drag it to move · ✓ when it fits';
		return m.areas.length === 1 ? '1 area' : `${m.areas.length} areas`;
	});
	const heading = 'text-muted-foreground px-1 text-xs font-semibold uppercase tracking-wide';
	const row = (picked: boolean) => `group flex items-center gap-1 rounded-md pr-1 text-sm ${picked ? 'bg-primary-dim' : 'hover:bg-accent'}`;
	const pencil = (picked: boolean) => `text-muted-foreground hover:text-foreground rounded p-1 opacity-0 group-hover:opacity-100 ${picked ? 'opacity-100' : ''}`;
</script>

<!-- at phone width the list sits under the map; from md on, left of it -->
<aside class="order-2 flex max-h-[45%] w-full shrink-0 flex-col overflow-y-auto border-t md:order-1 md:max-h-none md:w-72 md:border-r md:border-t-0">
	<div class="space-y-2 border-b p-3">
		<h2 class={heading}>Clean an area</h2>
		{#if m.areasLocked}
			<p class="px-1 text-sm">{m.areas.length > 1 ? `Cleaning ${m.areas.length} areas` : 'Cleaning this area'}</p>
			<button type="button" class="hb-btn w-full" data-variant="destructive" data-size="sm" disabled={m.busy} onclick={() => m.run('Stop', () => api.stopCleaning(), 'Stopped')}>Stop</button>
		{:else}
			<p class="text-muted-foreground px-1 text-xs">{areasHint}</p>
			<div class="flex gap-2">
				<button type="button" class="hb-btn" data-variant="secondary" data-size="sm" disabled={m.busy || m.areas.length >= MOST_AREAS} onclick={() => m.addArea()}><Icon name="target-area" class="size-4" /> Add an area</button>
				<button type="button" class="hb-btn flex-1" data-size="sm" disabled={m.busy || m.areas.length === 0} onclick={() => m.cleanAreas()}><Icon name="run-start" class="size-4" /> {m.areas.length > 1 ? `Clean ${m.areas.length}` : 'Clean area'}</button>
			</div>
		{/if}
	</div>
	<div class="space-y-1 p-3">
		<h2 class={heading}>Rooms</h2>
		{#each m.rooms as r (r.id)}
			<div class={row(!!m.picked[r.id])}>
				<button type="button" onclick={(e) => m.pick(r.id, e)} class="flex flex-1 items-center gap-2 truncate px-2 py-1.5 text-left">
					<span class="size-3 shrink-0 rounded-sm" style="background: {ROOM_GRAYS[r.colorType % ROOM_GRAYS.length]}"></span>
					<span class="flex-1 truncate">{r.name}</span>
				</button>
				<button type="button" title="Edit" onclick={() => (m.picked = { [r.id]: true })} class={pencil(!!m.picked[r.id])}>
					<Icon name="edit" class="size-3.5" />
				</button>
			</div>
		{/each}
	</div>

	<div class="space-y-1 border-t p-3">
		<div class="flex items-center justify-between px-1">
			<h2 class="text-muted-foreground text-xs font-semibold uppercase tracking-wide">Zones</h2>
			<Menu
				title="Add zone"
				align="end"
				disabled={m.busy}
				triggerClass="text-muted-foreground hover:text-foreground rounded p-0.5"
				items={[
					{ label: 'Carpet', icon: 'zone-carpet', onSelect: () => m.startZone('carpet') },
					{ label: 'No-go zone', icon: 'zone-no-go', onSelect: () => m.startZone('no_go') },
					{ label: 'No-mop zone', icon: 'zone-no-mop', onSelect: () => m.startZone('no_mop') }
				]}
			>
				{#snippet trigger()}<Icon name="plus" class="size-4" />{/snippet}
			</Menu>
		</div>
		{#each m.editableZones as z (z.id)}
			{@const look = ZONE_LOOK[z.kind]}
			<div class={row(!!m.picked[z.id])}>
				<button type="button" onclick={(e) => m.pick(z.id, e)} class="flex flex-1 items-center gap-2 truncate px-2 py-1.5 text-left">
					<svg viewBox="0 0 12 12" class="size-3 shrink-0" aria-hidden="true">
						<rect x="0.75" y="0.75" width="10.5" height="10.5" fill={look.color} fill-opacity="0.25" stroke={look.color} stroke-width="1.2" stroke-dasharray="2.5 1.5" />
						{#if z.kind === 'no_go'}<path d="M0.75 7.5L7.5 0.75M3.5 11.25L11.25 3.5" stroke={ZONE_LOOK.no_go.color} stroke-opacity="0.7" stroke-width="0.9" />{/if}
					</svg>
					<span class="truncate">{m.zoneName(z)}</span>
				</button>
				<button type="button" title="Edit shape" onclick={() => m.editZone(z)} class={pencil(!!m.picked[z.id])}>
					<Icon name="edit" class="size-3.5" />
				</button>
			</div>
		{/each}
		{#if m.editableZones.length === 0}
			<p class="text-muted-foreground px-1 py-1 text-xs">No zones. Add one with +.</p>
		{/if}
	</div>
</aside>
