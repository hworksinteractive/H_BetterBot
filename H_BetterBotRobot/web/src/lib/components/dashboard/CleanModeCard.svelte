<script lang="ts">
	import type { Dashboard } from '$lib/state/dashboard.svelte';
	import { CLEAN_TYPES, SUCTION, passChoices } from '$lib/robot/mode';
	import { levelChoices } from '$lib/robot/water';
	import { seconds } from '$lib/robot/format';
	import { Choices, Icon } from '$lib/kit';
	import ModeInfoDialog from './ModeInfoDialog.svelte';
	import CustomWaterDialog from './CustomWaterDialog.svelte';
	import UnlockWaterDialog from './UnlockWaterDialog.svelte';

	let { d }: { d: Dashboard } = $props();

	let infoOpen = $state(false);
	let unlockOpen = $state(false);
	let customDialog: CustomWaterDialog;

	const mops = $derived(d.mode.type !== 'sweep');
	const levels = $derived(levelChoices(d.water));
	const pickers = $derived([
		{ field: 'type', name: 'What to do', choices: CLEAN_TYPES, inARow: 2 },
		{ field: 'fan', name: 'Suction', choices: SUCTION },
		{ field: 'water', name: mops ? 'Water' : 'Water (only when mopping)', choices: levels, inARow: 3, off: !mops },
		{ field: 'passes', name: 'Passes', choices: passChoices(d.passesMax), inARow: 3 }
	] as const);
	const custom = $derived(d.water?.tuned && d.water.custom && d.mode.water === String(d.water.custom.level) ? d.water.custom : null);
</script>

<section class="hb-card scroll-mt-18" id="cleaning-mode">
	<div class="hb-card-head">
		<h2 class="hb-card-title">Cleaning mode</h2>
		<div class="hb-card-action -my-2 -mr-2">
			<button type="button" class="hb-btn text-muted-foreground" data-variant="ghost" data-size="icon" aria-label="What these settings do" onclick={() => (infoOpen = true)}>
				<Icon name="info" class="size-5" />
			</button>
		</div>
	</div>
	<div class="hb-card-body space-y-4">
		{#each pickers as p (p.field)}
			<div class="space-y-2">
				<div class="hb-label text-muted-foreground font-normal">{p.name}</div>
				<Choices label={p.name} value={d.mode[p.field]} items={[...p.choices]} inARow={'inARow' in p ? p.inARow : undefined} disabled={d.offline || !d.mode.type || ('off' in p && p.off)} onpick={(v) => d.setMode(p.field, v)} />
				{#if p.field === 'water' && mops}
					{#if d.water && d.mode.water && !levels.some((l) => l.value === d.mode.water)}
						<div class="hb-note" data-tone="warn"><Icon name="alert" /><p>The robot is set to a water level its pump can't do right now. Pick a level above.</p></div>
					{/if}
					{#if d.water && !d.water.tuned}
						<div class="hb-note">
							<p>More water levels (Very high and your own Custom setting) need a one-time change on the robot.</p>
							<button type="button" class="hb-btn" data-variant="outline" data-size="sm" onclick={() => (unlockOpen = true)}>Unlock</button>
						</div>
					{:else if d.water?.tuned && d.mode.water === '4'}
						<div class="hb-note" data-testid="very-high-note"><Icon name="info" /><p>Very high is curated by us: plenty of water for a really clean floor, and the trips back to refill stay reasonable.</p></div>
					{:else if custom}
						<div class="hb-note">
							<Icon name="water-custom" />
							<p><b>Custom:</b> a {seconds(custom.onMs)} squirt every {seconds(custom.offMs)}</p>
							<button type="button" class="hb-btn" data-variant="outline" data-size="sm" onclick={() => customDialog.show()}>Change</button>
						</div>
					{/if}
				{:else if p.field === 'passes' && +d.mode.passes > 2}
					<div class="hb-note" data-testid="passes-disclaimer"><Icon name="info" /><p>The SwitchBot app goes up to 2 passes. With 3 or more the battery may run low, so the robot can stop at its dock to charge between passes and then carry on. How many passes one charge covers depends on your home, so try it once to find out.</p></div>
				{/if}
			</div>
		{/each}
	</div>
</section>

<ModeInfoDialog bind:open={infoOpen} water={d.water} passesMax={d.passesMax} />
<CustomWaterDialog bind:this={customDialog} {d} />
<UnlockWaterDialog bind:open={unlockOpen} {d} />
