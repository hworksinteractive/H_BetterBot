<script lang="ts">
	import { base } from '$app/paths';
	import type { RobotSetting } from '$lib/sdk';
	import type { Dashboard } from '$lib/state/dashboard.svelte';
	import { sentenceCase } from '$lib/robot/format';
	import { Choices, Icon, Slider, Switch } from '$lib/kit';

	// The robot's own settings. While the SwitchBot cloud is on, the robot takes them only from the SwitchBot app: they
	// show how it is set and are locked here.
	let { d }: { d: Dashboard } = $props();

	const settings = $derived(d.settings ?? []);
	const locked = $derived(settings.some((s) => s.locked));
	const switches = $derived(settings.filter((s) => s.kind === 'toggle'));
	const others = $derived(settings.filter((s) => s.kind !== 'toggle'));

	// where a slider is while it is dragged; the robot gets it when it is let go
	let dragged = $state<Record<string, number>>({});

	async function letGo(s: RobotSetting, value: number) {
		if (value !== s.number) await d.changeSetting(s.key, value);
		delete dragged[s.key];
	}
</script>

{#if settings.length}
	<section class="hb-card scroll-mt-18" id="robot-settings">
		<div class="hb-card-head">
			<h2 class="hb-card-title flex items-center gap-2">
				Robot settings
				{#if locked}<Icon name="lock" class="text-muted-foreground size-4.5" />{/if}
			</h2>
			<p class="hb-card-desc" data-testid="settings-lock">
				{#if locked}
					Locked while the SwitchBot cloud is on: change them in the SwitchBot app. To change them here, turn the cloud off
					{#if base}
						at home, under System.
					{:else}
						under <a class="text-foreground underline underline-offset-4" href="/system">System</a>.
					{/if}
				{:else}
					The SwitchBot cloud is off, so you change them here.
				{/if}
			</p>
		</div>
		<div class="hb-card-body grid gap-x-10 lg:grid-cols-2">
			<div>
				{#each switches as s (s.key)}
					<label class="flex min-h-12 items-center justify-between gap-4 border-b py-1.5 lg:last:border-b-0" class:cursor-pointer={!s.locked} for="setting-{s.key}">
						{sentenceCase(s.name)}
						<Switch id="setting-{s.key}" checked={s.on} locked={s.locked} disabled={d.offline} onCheckedChange={(on) => d.changeSetting(s.key, on ? 1 : 0)} />
					</label>
				{/each}
			</div>
			<div>
				{#each others as s (s.key)}
					{@const name = sentenceCase(s.name)}
					<div class="flex min-h-12 justify-between gap-x-4 gap-y-2 border-b py-1.5 last:border-b-0 max-sm:flex-col max-sm:py-3 sm:items-center">
						<span>{name}</span>
						{#if s.kind === 'choice'}
							<Choices
								label={name}
								size="sm"
								value={String(s.number)}
								items={(s.options ?? []).map((o) => ({ value: String(o.value), label: o.label }))}
								locked={s.locked}
								disabled={d.offline}
								onpick={(v) => d.changeSetting(s.key, +v)}
							/>
						{:else}
							{@const value = dragged[s.key] ?? s.number}
							<div class="flex w-full items-center gap-4 sm:w-64">
								<Slider {value} max={s.max} label={name} locked={s.locked} disabled={d.offline} onValueChange={(v) => (dragged[s.key] = v)} onValueCommit={(v) => letGo(s, v)} />
								<span class="w-8 text-right font-medium tabular-nums">{value}</span>
							</div>
						{/if}
					</div>
				{/each}
			</div>
		</div>
	</section>
{/if}
