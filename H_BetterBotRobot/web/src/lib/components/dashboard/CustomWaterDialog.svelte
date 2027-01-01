<script lang="ts">
	import { toast } from 'svelte-sonner';
	import * as api from '$lib/sdk';
	import type { Dashboard } from '$lib/state/dashboard.svelte';
	import { CUSTOM_PRESETS, tankMinutes, wetness } from '$lib/robot/water';
	import { seconds } from '$lib/robot/format';
	import { Choices, Dialog, Slider } from '$lib/kit';

	let { d }: { d: Dashboard } = $props();

	// the sliders work on their own values until Save
	let open = $state(false);
	let on = $state(200);
	let off = $state(6000);
	let saving = $state(false);

	const tank = $derived(tankMinutes(d.water, on, off));
	const tooWet = $derived(!!d.water && tank < d.water.custom.minTankMinutes - 1e-9);

	const preset = $derived(CUSTOM_PRESETS.find((p) => p.on === on && p.off === off));

	function start(name: string) {
		const p = CUSTOM_PRESETS.find((p) => p.name === name);
		if (p) [on, off] = [p.on, p.off];
	}

	export function show() {
		on = d.water?.custom.onMs || 200;
		off = d.water?.custom.offMs || 6000;
		open = true;
	}

	// the robot refuses this unless it rests on its dock
	async function save() {
		saving = true;
		try {
			d.water = await api.setCustomWater({ onMs: on, offMs: off });
			open = false;
			toast.success(`Custom water saved: a ${seconds(on)} squirt every ${seconds(off)}.`);
		} catch (e) {
			toast.error(api.errorText(e, 'Could not save the custom water setting.'));
		} finally {
			saving = false;
		}
	}
</script>

<Dialog bind:open title="Custom water" description="The pump gives the mop short squirts while it cleans. Choose how long each squirt lasts and how long the robot waits before the next one.">
	{#if d.water}
		{@const limits = d.water.custom}
		<div class="space-y-5 text-sm">
			<Choices label="Starting points" size="sm" value={preset?.name ?? ''} items={CUSTOM_PRESETS.map((p) => ({ value: p.name, label: p.name }))} onpick={start} />
			<div class="space-y-2">
				<div class="flex justify-between"><span class="hb-label">Squirt length</span><span class="tabular-nums">{seconds(on)}</span></div>
				<Slider value={on} onValueChange={(v) => (on = v)} min={limits.minOnMs} max={limits.maxOnMs} step={50} label="Squirt length" />
			</div>
			<div class="space-y-2">
				<div class="flex justify-between"><span class="hb-label">Wait between squirts</span><span class="tabular-nums">{seconds(off)}</span></div>
				<Slider value={off} onValueChange={(v) => (off = v)} min={limits.minOffMs} max={limits.maxOffMs} step={500} label="Wait between squirts" />
			</div>
			<div class="rounded-md border px-3 py-2">
				<b>{wetness(tank)}:</b>
				<span class="text-muted-foreground">a full tank lasts about {tank.toFixed(0)} min of mopping.</span>
				{#if tooWet}
					<p class="text-destructive mt-1">That is wetter than the robot allows: a full tank must last at least {limits.minTankMinutes.toFixed(0)} min. Use a shorter squirt or a longer wait.</p>
				{:else if tank < 8}
					<p class="text-muted-foreground mt-1">This is a lot of water. Try it on a small area first and keep an eye on the floor, especially wood.</p>
				{/if}
			</div>
			{#if !d.restingOnDock}
				<p class="text-muted-foreground">Saving needs the robot on its dock: the robot restarts its motors for a few seconds.</p>
			{/if}
		</div>
	{/if}
	{#snippet footer()}
		<button type="button" class="hb-btn" data-variant="outline" onclick={() => (open = false)}>Cancel</button>
		<button type="button" class="hb-btn" onclick={save} disabled={saving || tooWet || !d.restingOnDock}>{saving ? 'Saving…' : 'Save'}</button>
	{/snippet}
</Dialog>
