<script lang="ts">
	import type { Water } from '$lib/sdk';
	import { levelText } from '$lib/robot/water';
	import { Dialog } from '$lib/kit';

	let { open = $bindable(false), water, passesMax }: { open: boolean; water: Water | null; passesMax: number } = $props();

	const sections = [
		{
			title: 'What to do',
			rows: [
				['Vacuum', 'Suction only, no water.'],
				['Mop', 'Water and the mop only, no suction.'],
				['Vac and mop', 'Vacuums and mops in the same pass.'],
				['Vac then mop', 'Vacuums the whole area first, then goes over it again mopping.']
			]
		},
		{
			title: 'Suction',
			rows: [
				['Quiet', 'About 65% suction power. Quietest.'],
				['Standard', 'About 69% suction power.'],
				['Strong', 'About 77% suction power.'],
				['Max', "100%, the robot's own top speed. Below 80% battery the robot trims it a little by itself so the battery lasts."]
			]
		}
	];
</script>

{#snippet row(name: string, text: string)}
	<p><b>{name}</b> <span class="text-muted-foreground">{text}</span></p>
{/snippet}

<Dialog bind:open title="Cleaning mode">
	<div class="space-y-4 text-sm">
		{#each sections as s (s.title)}
			<div>
				<div class="mb-1 font-semibold">{s.title}</div>
				{#each s.rows as [name, text] (name)}{@render row(name, text)}{/each}
			</div>
		{/each}
		<div>
			<div class="mb-1 font-semibold">Water (only when mopping)</div>
			<p class="text-muted-foreground mb-1">The pump gives the mop short squirts. Each level is how long a squirt lasts and how long the pause after it is.</p>
			{#each water?.levels ?? [] as w (w.level)}
				<p data-testid="water-info-row"><b>{w.label}</b> <span class="text-muted-foreground">{levelText(water, w)}</span></p>
			{/each}
			<p class="text-muted-foreground mt-1">Every run starts with a short soak of the mop. More water empties the tank sooner: when it runs dry the robot goes back to its dock by itself, refills (under a minute) and carries on.</p>
		</div>
		<div>
			<div class="mb-1 font-semibold">Passes</div>
			{@render row('Once', 'Covers the area one time.')}
			{@render row('Twice', 'Goes over it a second time. Cleaner, takes about twice as long.')}
			{@render row(
				`3 to ${passesMax} passes`,
				'For very dirty floors. The robot cleans twice, goes back to wash its mop, charges first if the battery is under 40%, then cleans the same rooms again until all passes are done. If the battery runs low, the robot charges at its dock and carries on. Stop, Dock or another clean cancels the rest.'
			)}
		</div>
		<p class="text-muted-foreground">
			These settings are stored on the robot, so runs started from the SwitchBot app or a schedule use them too (with 3 passes or more
			those run twice: the extra passes come only with cleans started here, in the H Better Bot app or from Home Assistant).
		</p>
	</div>
</Dialog>
