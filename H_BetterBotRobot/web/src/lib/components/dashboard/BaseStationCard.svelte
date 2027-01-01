<script lang="ts">
	import * as api from '$lib/sdk';
	import type { Dashboard } from '$lib/state/dashboard.svelte';
	import { Icon } from '$lib/kit';

	let { d }: { d: Dashboard } = $props();

	// what the station does for the robot, by the robot's numbers
	const jobs = [
		{ action: 1, name: 'Wash mop', icon: 'station-wash', done: 'Washing the mop' },
		{ action: 2, name: 'Dry mop', icon: 'station-dry', done: 'Drying the mop' },
		{ action: 3, name: 'Stop drying', icon: 'station-dry-stop', done: 'Drying stopped' },
		{ action: 4, name: 'Empty bin', icon: 'station-empty-bin', done: 'Emptying the dust bin' }
	] as const;
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title">Mop and bin</h2>
	</div>
	<div class="hb-card-body">
		<div class="hb-tiles max-sm:grid-flow-row max-sm:grid-cols-2">
			{#each jobs as j (j.action)}
				<button type="button" class="hb-tile" disabled={!d.robot || d.offline || !!d.busy} onclick={() => d.act(j.name, () => api.stationAction({ action: j.action }), j.done)}>
					<Icon name={j.icon} class="size-6" />
					{j.name}
				</button>
			{/each}
		</div>
	</div>
</section>
