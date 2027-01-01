<script lang="ts">
	import { onMount } from 'svelte';
	import { Dashboard } from '$lib/state/dashboard.svelte';
	import StatusCard from '$lib/components/dashboard/StatusCard.svelte';
	import CleanModeCard from '$lib/components/dashboard/CleanModeCard.svelte';
	import RoomsCard from '$lib/components/dashboard/RoomsCard.svelte';
	import BaseStationCard from '$lib/components/dashboard/BaseStationCard.svelte';
	import RobotSettingsCard from '$lib/components/dashboard/RobotSettingsCard.svelte';

	const d = new Dashboard();
	onMount(() => d.start());
</script>

<!-- on a wide window: what the robot does on the left, how it cleans on the right -->
<main class="mx-auto max-w-6xl space-y-4 p-4 sm:p-6">
	<h1 class="text-xl font-semibold tracking-tight">{d.robot?.robotName || 'SwitchBot S20'}</h1>
	<div class="grid gap-4 lg:grid-cols-2">
		<div class="flex flex-col gap-4 *:last:flex-1">
			<StatusCard {d} />
			<RoomsCard {d} />
		</div>
		<CleanModeCard {d} />
	</div>
	<BaseStationCard {d} />
	<RobotSettingsCard {d} />
</main>
