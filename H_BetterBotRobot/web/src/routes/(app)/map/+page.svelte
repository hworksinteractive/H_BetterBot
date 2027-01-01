<script lang="ts">
	import { onMount } from 'svelte';
	import { MapEditor, PICKED_RED } from '$lib/state/mapEditor.svelte';
	import { Icon } from '$lib/kit';
	import MapSidebar from '$lib/components/map/MapSidebar.svelte';
	import MapCanvas from '$lib/components/map/MapCanvas.svelte';
	import MapPanel from '$lib/components/map/MapPanel.svelte';
	import NameDialog from '$lib/components/map/NameDialog.svelte';
	import FloorDialog from '$lib/components/map/FloorDialog.svelte';
	import HistoryDialog from '$lib/components/map/HistoryDialog.svelte';

	const m = new MapEditor();
	onMount(() => m.start());

	let floorOpen = $state(false);
	let renameDialog: NameDialog;
	let mergeDialog: NameDialog;
	let historyDialog: HistoryDialog;
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && m.closePanel()} />

<!-- at phone width the map is on top and the list under it; from md on the list sits left -->
<div class="flex h-[calc(100dvh-var(--hb-bars))] flex-col md:flex-row">
	<MapSidebar {m} />

	<!-- the top row is kept free for the run shown and the history button -->
	<div class="bg-card relative order-1 flex min-h-0 flex-1 flex-col overflow-hidden pt-14 md:order-2">
		{#if m.map && m.frame}
			<MapCanvas {m} map={m.map} f={m.frame} />

			<div class="absolute right-3 top-3 flex items-center gap-2">
				{#if m.pathTitle}
					<span class="bg-background flex items-center gap-1 rounded-full border py-1.5 pl-3 text-xs {m.shownRun ? 'pr-1' : 'pr-3'}">
						{#if m.track?.running && !m.shownRun}<span class="size-2 rounded-full" style="background: {PICKED_RED}"></span>{/if}
						{m.pathTitle}
						{#if m.shownRun}
							<button type="button" title="Back to the live map" onclick={() => (m.shownRun = null)} class="text-muted-foreground hover:text-foreground rounded-full p-1"><Icon name="close" class="size-3.5" /></button>
						{/if}
					</span>
				{/if}
				<button type="button" class="hb-btn" data-variant="secondary" data-size="icon" title="Cleaning history" aria-label="Cleaning history" onclick={() => historyDialog.show()}><Icon name="history" class="size-4" /></button>
			</div>
			{#if m.panelOpen}
				<MapPanel {m} onfloor={() => (floorOpen = true)} onrename={() => renameDialog.ask(m.oneRoom?.name)} onmerge={() => mergeDialog.ask()} />
			{/if}
		{:else}
			<p class="text-muted-foreground p-8 text-center text-sm">Reading the map…</p>
		{/if}
	</div>
</div>

<NameDialog bind:this={renameDialog} title="Rename room" field="Name" id="rn" action="Save" onsave={(name) => m.rename(name)} />
<NameDialog bind:this={mergeDialog} title="Merge {m.pickedRooms.length} rooms" field="Merged room name" id="mn" placeholder="(keeps first room's name)" action="Merge" onsave={(name) => m.merge(name)} />
<FloorDialog {m} bind:open={floorOpen} />
<HistoryDialog bind:this={historyDialog} {m} />
