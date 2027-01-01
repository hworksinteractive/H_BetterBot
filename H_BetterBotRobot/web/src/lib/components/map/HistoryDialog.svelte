<script lang="ts">
	import type { MapEditor } from '$lib/state/mapEditor.svelte';
	import { runTitle } from '$lib/robot/mode';
	import { duration, runClock } from '$lib/robot/format';
	import { Dialog } from '$lib/kit';

	// The robot's last runs, by day; picking one shows its path on the map.
	let { m }: { m: MapEditor } = $props();
	let open = $state(false);

	export function show() {
		open = true;
		m.openHistory();
	}
	function pick(id: string) {
		open = false;
		m.showRun(id);
	}
</script>

<Dialog bind:open title="Cleaning history">
	{#if m.runs === null}
		<p class="text-muted-foreground text-sm">Loading…</p>
	{:else if m.runs.length === 0}
		<p class="text-muted-foreground text-sm">No runs saved yet. The robot keeps the last 100, each with the path it drove.</p>
	{:else}
		<div class="space-y-1">
			{#each m.daysOfRuns as day (day.day)}
				<p class="text-muted-foreground pt-2 text-xs font-semibold">{day.day}</p>
				{#each day.runs as run (run.id)}
					<button type="button" onclick={() => pick(run.id)} class="bg-background hover:bg-accent flex w-full items-center rounded-lg border px-3 py-2 text-left">
						<span class="flex-1">
							<span class="block text-sm font-medium">{runTitle(run.mode)}</span>
							<span class="text-muted-foreground block text-xs">{duration(run.seconds)}{run.areaM2 > 0 ? ` · about ${run.areaM2.toFixed(1)} m²` : ''}</span>
						</span>
						<span class="text-muted-foreground text-xs">{runClock(run.started)}</span>
					</button>
				{/each}
			{/each}
		</div>
	{/if}
</Dialog>
