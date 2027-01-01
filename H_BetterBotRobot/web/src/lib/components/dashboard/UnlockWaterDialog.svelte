<script lang="ts">
	import { toast } from 'svelte-sonner';
	import * as api from '$lib/sdk';
	import type { Dashboard } from '$lib/state/dashboard.svelte';
	import { Dialog } from '$lib/kit';

	let { open = $bindable(false), d }: { open: boolean; d: Dashboard } = $props();
	let installing = $state(false);

	async function install() {
		installing = true;
		try {
			d.water = await api.addExtraWaterLevels();
			open = false;
			toast.success('Extra water levels installed: High, Very high and Custom are ready.');
		} catch (e) {
			toast.error(api.errorText(e, 'Could not install the extra water levels.'));
		} finally {
			installing = false;
		}
	}
</script>

<Dialog bind:open title="Unlock more water levels" description="This adjusts the robot's own pump settings once, so that High, Very high and Custom each give more water than the level below.">
	<div class="space-y-2 text-sm">
		<p class="text-muted-foreground">The robot must be resting on its dock. It takes about ten seconds, and the robot restarts its motors for a few of them. The original settings are kept on the robot, so this can be undone from the System page.</p>
		{#if !d.restingOnDock}
			<p class="text-destructive">Put the robot on its dock first.</p>
		{/if}
	</div>
	{#snippet footer()}
		<button type="button" class="hb-btn" data-variant="outline" onclick={() => (open = false)}>Not now</button>
		<button type="button" class="hb-btn" onclick={install} disabled={installing || !d.restingOnDock}>{installing ? 'Installing…' : 'Unlock'}</button>
	{/snippet}
</Dialog>
