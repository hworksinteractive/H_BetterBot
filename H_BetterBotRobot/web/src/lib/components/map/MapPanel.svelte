<script lang="ts">
	import { ZONE_LOOK, type MapEditor } from '$lib/state/mapEditor.svelte';
	import { Icon, type IconName } from '$lib/kit';

	// What can be done with what is picked, or the steps of a drawing or a zone edit.
	let { m, onfloor, onrename, onmerge }: { m: MapEditor; onfloor: () => void; onrename: () => void; onmerge: () => void } = $props();

	const tool = 'w-full justify-start';
	// the Floor button shows the picked room's own floor
	const FLOOR_ICONS: Record<string, IconName> = { wood_floor_h: 'floor-planks-across', wood_floor_v: 'floor-planks-down', ceramic: 'floor-tile', tatami: 'floor-tatami' };
</script>

<!-- over the map; on a phone under it, so it hides no room -->
<div class="bg-background/95 p-3 text-sm max-sm:relative max-sm:grid max-sm:grid-cols-2 max-sm:gap-2 max-sm:border-t sm:absolute sm:left-3 sm:top-3 sm:w-60 sm:space-y-2 sm:rounded-lg sm:border sm:shadow-lg">
	<button type="button" title="Close (Esc)" onclick={() => m.closePanel()} class="text-muted-foreground hover:text-foreground absolute right-1.5 top-1.5 rounded p-1">
		<Icon name="close" class="size-4" />
	</button>
	{#if m.drawing}
		{@const split = m.drawing.kind === 'split'}
		<p class="max-sm:col-span-2 pr-6 font-medium">{m.drawing.kind === 'split' ? 'Split room' : `Add ${ZONE_LOOK[m.drawing.zone].name} zone`}</p>
		<p class="max-sm:col-span-2 text-muted-foreground text-xs">{split ? 'Click two points for the split line' : 'Click two opposite corners'} ({m.clicks.length}/2)</p>
		<input class="hb-input max-sm:col-span-2" bind:value={m.drawName} placeholder={split ? 'New room name' : 'Zone name (optional)'} />
		<button type="button" class="hb-btn w-full max-sm:col-span-2" data-size="sm" disabled={m.busy || m.clicks.length < 2} onclick={() => m.finishDrawing()}><Icon name="check" class="size-4" /> Confirm</button>
	{:else if m.zoneEdit}
		<p class="max-sm:col-span-2 flex items-center gap-1.5 font-medium"><Icon name="move" class="size-4" /> Edit zone</p>
		<p class="max-sm:col-span-2 text-muted-foreground text-xs">Drag the box to move it, a corner to change its size.</p>
		<input class="hb-input max-sm:col-span-2" bind:value={m.zoneEdit.name} placeholder="Zone name" />
		<button type="button" class="hb-btn w-full" data-size="sm" disabled={m.busy} onclick={() => m.saveZone()}><Icon name="check" class="size-4" /> Save</button>
		<button type="button" class="hb-btn text-destructive w-full" data-variant="outline" data-size="sm" disabled={m.busy} onclick={() => m.removeZone(m.zoneEdit!.id)}><Icon name="delete" class="size-4" /> Delete zone</button>
	{:else}
		{@const rooms = m.pickedRooms.length}
		{@const zones = m.pickedZones.length}
		<p class="max-sm:col-span-2 text-muted-foreground text-xs">{rooms + zones} selected</p>
		{#if rooms >= 1}
			<button type="button" class="hb-btn {tool}" data-size="sm" disabled={m.busy} onclick={() => m.cleanRooms()}><Icon name="run-start" class="size-4" /> Clean {rooms === 1 ? 'this room' : `${rooms} rooms`}</button>
		{/if}
		{#if m.oneRoom}
			<button type="button" class="hb-btn {tool}" data-variant="secondary" data-size="sm" disabled={m.busy} onclick={onfloor}><Icon name={FLOOR_ICONS[m.oneRoom.floor] ?? 'floor-planks-across'} class="size-4" /> Floor</button>
			<button type="button" class="hb-btn {tool}" data-variant="secondary" data-size="sm" disabled={m.busy} onclick={onrename}><Icon name="room-rename" class="size-4" /> Rename room</button>
			<button type="button" class="hb-btn {tool}" data-variant="secondary" data-size="sm" disabled={m.busy} onclick={() => m.startSplit()}><Icon name="room-split" class="size-4" /> Split room</button>
		{/if}
		{#if rooms >= 2}
			<button type="button" class="hb-btn {tool}" data-variant="secondary" data-size="sm" disabled={m.busy} onclick={onmerge}><Icon name="room-merge" class="size-4" /> Merge {rooms} rooms</button>
		{/if}
		{#if m.oneZone}
			{@const zone = m.oneZone}
			<button type="button" class="hb-btn {tool}" data-variant="secondary" data-size="sm" disabled={m.busy} onclick={() => m.editZone(zone)}><Icon name="move" class="size-4" /> Edit zone shape</button>
		{/if}
		{#if zones >= 1}
			<button type="button" class="hb-btn text-destructive {tool}" data-variant="secondary" data-size="sm" disabled={m.busy} onclick={() => m.deletePickedZones()}><Icon name="delete" class="size-4" /> Delete {zones} zone{zones > 1 ? 's' : ''}</button>
		{/if}
	{/if}
</div>
