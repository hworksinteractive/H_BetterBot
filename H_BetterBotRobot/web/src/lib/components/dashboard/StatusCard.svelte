<script lang="ts">
	import * as api from '$lib/sdk';
	import type { Dashboard } from '$lib/state/dashboard.svelte';
	import { CLEAN_TYPES, SUCTION, passChoices, passesStatus } from '$lib/robot/mode';
	import { levelChoices, type Choice } from '$lib/robot/water';
	import { batteryIcon, needsAHand, stateDetail, stateLook } from '$lib/robot/status';
	import { Icon } from '$lib/kit';

	let { d }: { d: Dashboard } = $props();

	const state = $derived(d.robot?.state);
	const look = $derived(stateLook(d.robot, d.offline));
	const detail = $derived(stateDetail(d.robot, d.offline, d.clock, d.lastRun, d.now));
	const ready = $derived(!!d.robot && !d.offline && !d.busy);

	// the one big button does what makes sense now
	const main = $derived.by(() => {
		if (state === 'cleaning' || state === 'returning') return { name: 'Pause', icon: 'run-pause', look: 'light', send: () => api.pauseCleaning(), done: 'Paused' } as const;
		if (state === 'paused') return { name: 'Resume', icon: 'run-resume', look: undefined, send: () => api.resumeCleaning(), done: 'Resumed' } as const;
		return { name: 'Clean the whole home', icon: 'run-start', look: undefined, send: () => api.cleanRooms({ rooms: [] }), done: 'Cleaning started' } as const;
	});
	const tiles = $derived([
		{ name: 'Stop', icon: 'run-stop', can: state === 'cleaning' || state === 'paused' || state === 'returning', send: () => api.stopCleaning(), done: 'Stopped' },
		{ name: 'Dock', icon: 'robot-to-dock', can: state !== 'docked' && state !== 'returning', send: () => api.sendHome(), done: 'Going back to the dock' },
		{ name: 'Find', icon: 'robot-locate', can: true, send: () => api.findRobot(), done: 'The robot is calling out' }
	] as const);

	// what a clean started now does: "Vac and mop · Standard · Low water · Once"; a line may break only between the parts
	const plan = $derived.by(() => {
		const nameOf = (choices: Choice[], value: string) => choices.find((c) => c.value === value)?.label;
		const water = d.mode.type === 'sweep' ? undefined : nameOf(levelChoices(d.water), d.mode.water);
		return [nameOf(CLEAN_TYPES, d.mode.type), nameOf(SUCTION, d.mode.fan), water && `${water} water`, nameOf(passChoices(d.passesMax), d.mode.passes)]
			.filter((part) => !!part)
			.map((part) => part!.replaceAll(' ', '\u00a0'))
			.join('\u00a0· ');
	});
</script>

<section class="hb-card">
	<div class="hb-card-body">
		<div class="flex items-center gap-3">
			<span class="hb-dot size-3" data-tone={look.tone}></span>
			<h2 class="flex-1 text-2xl font-semibold tracking-tight" data-testid="robot-state">{look.name}</h2>
			{#if d.robot}
				<span class="flex items-center gap-1.5 text-sm font-medium {d.offline ? 'text-muted-foreground' : ''}">
					<Icon name={batteryIcon(d.robot.battery, d.robot.charging)} class="size-5" />
					{d.robot.battery < 0 ? '—' : `${d.robot.battery}%`}
				</span>
			{/if}
		</div>
		<!-- keeps its room when there is nothing to say, so the button under it stays where it is -->
		{#if detail || state !== 'error'}<p class="text-muted-foreground mt-1 min-h-5">{detail}</p>{/if}

		{#if d.robot && !d.offline}
			{@const r = d.robot}
			{#each r.problems ?? [] as problem (problem.says)}
				<div class="hb-note mt-4" data-tone={needsAHand(r) ? 'problem' : 'warn'} data-testid="robot-problem">
					<Icon name="robot-stuck" />
					<p><b>{problem.says}</b>{#if problem.help}<br />{problem.help}{/if}</p>
				</div>
			{/each}
			{#if !r.problems?.length && (r.errorCode || r.state === 'error')}
				<div class="hb-note mt-4" data-tone="problem">
					<Icon name="robot-stuck" />
					<p><b>The robot reports a problem.</b> Look at the robot: brushes, wheels and water tanks are the usual causes.{r.errorCode ? ` Problem number: ${r.errorCode}.` : ''}</p>
				</div>
			{/if}
			{#if r.passes}
				{@const status = passesStatus(r.passes)}
				<div class="hb-note mt-4">
					<Icon name="passes-3" />
					<p><b>{status.title}</b><br />{status.detail}</p>
					<button type="button" class="hb-btn" data-variant="outline" data-size="sm" disabled={!!d.busy} onclick={() => d.act('passes', () => api.cancelPasses(), 'The other passes are canceled')}>Cancel the other passes</button>
				</div>
			{:else if r.passesNote}
				<div class="hb-note mt-4"><Icon name="info" /><p>{r.passesNote}</p></div>
			{/if}
		{/if}

		<button type="button" class="hb-btn mt-4 w-full" data-variant={main.look} data-size="lg" disabled={!ready} onclick={() => d.act('main', main.send, main.done)}>
			<Icon name={main.icon} />
			{main.name}
		</button>
		<a href="#cleaning-mode" class="text-muted-foreground hover:text-foreground flex items-center justify-between gap-2 px-1 py-3 transition-colors">
			{plan || '\u00a0'}
			<Icon name="chevron-right" class="size-4" />
		</a>
		<div class="hb-tiles">
			{#each tiles as t (t.name)}
				<button type="button" class="hb-tile" disabled={!ready || !t.can} onclick={() => d.act(t.name, t.send, t.done)}>
					<Icon name={t.icon} class="size-6" />
					{t.name}
				</button>
			{/each}
		</div>
	</div>
</section>
