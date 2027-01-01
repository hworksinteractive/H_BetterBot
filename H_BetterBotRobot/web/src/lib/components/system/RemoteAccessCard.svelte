<script lang="ts">
	import type { User } from '$lib/sdk';
	import type { RemoteAccess } from '$lib/state/remoteAccess.svelte';
	import { timeOf } from '$lib/robot/format';
	import { ask } from '$lib/state/question.svelte';
	import { Icon, Switch } from '$lib/kit';

	let { r }: { r: RemoteAccess } = $props();
	let setupText = $state('');

	const on = $derived(!!r.status && r.status.state !== 'off');
	const BADGES: Record<string, { text: string; tone?: 'calm' | 'warn' | 'problem' }> = {
		connected: { text: 'Connected', tone: 'calm' },
		connecting: { text: 'Connecting…', tone: 'warn' },
		waiting: { text: 'Not connected', tone: 'problem' },
		off: { text: 'Off' }
	};
	const badge = $derived(r.status ? BADGES[r.status.state] : undefined);
	const line = $derived.by(() => {
		const s = r.status;
		if (!s) return '';
		if (s.state === 'connected') return `Connected to ${s.server} since ${timeOf(s.since)}.`;
		if (s.state === 'connecting') return `Connecting to ${s.server}…`;
		if (s.state === 'waiting') {
			const why = s.error ?? 'not connected';
			return `${why.charAt(0).toUpperCase() + why.slice(1)}. Next try at ${timeOf(s.retry)}.`;
		}
		return 'Not set up on this robot.';
	});
	// the cleaning history the robot sends to the relay
	const history = $derived.by(() => {
		const s = r.status;
		if (!s || s.state === 'off') return '';
		if (s.runsOff) return 'This relay keeps no cleaning history: the runs stay on the robot.';
		if (s.runsError) return `Cleaning history upload failed: ${s.runsError}`;
		if (s.runsSynced) return `Cleaning history on the server: up to date, checked at ${timeOf(s.runsSynced)}.`;
		return '';
	});

	// what callers from away may use; both start off
	const AWAY_SWITCHES = [
		{ key: 'camera', name: 'Camera from away', about: 'Lets the apps show the camera through the relay.' },
		{ key: 'drive', name: 'Driving from away', about: 'Lets the apps drive the robot through the relay. Only drive when you know the way is clear.' }
	] as const;
	const from = (u: User) => `${u.away ? 'from away' : 'at home'}, since ${timeOf(u.since)}`;
	// who has the camera or the controls this minute
	const now = $derived([
		...(r.inUse?.camera ? [`The camera is being watched ${from(r.inUse.camera)}.`] : []),
		...(r.inUse?.driving ? [`The robot is being driven ${from(r.inUse.driving)}.`] : [])
	]);

	async function connect() {
		if (await r.connect(setupText)) setupText = '';
	}
	async function turnOff() {
		const text = 'The robot leaves the relay, and the apps reach it only at home (or through your VPN).';
		if (await ask({ title: 'Turn remote access off?', text, yes: 'Turn off' })) r.turnOff();
	}
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title flex items-center gap-2">
			<Icon name="link-away" class="size-5" /> Remote access
			{#if badge}<span class="hb-badge ml-auto" data-variant="secondary"><span class="hb-dot" data-tone={badge.tone}></span>{badge.text}</span>{/if}
		</h2>
	</div>
	<div class="hb-card-body space-y-4">
		<p class="text-muted-foreground text-sm">
			To use the robot away from home, the simplest way is a VPN such as Tailscale: the robot's home address then works everywhere and nothing here needs to change. If you run your own relay server instead, paste the setup text it printed. Either way nothing is opened on your router.
		</p>
		{#if on}
			<p class="text-sm">{line}</p>
			{#if history}<p class="text-muted-foreground text-xs">{history}</p>{/if}
		{:else}
			<div class="space-y-1.5">
				<label class="hb-label" for="setup">Relay setup text</label>
				<textarea
					id="setup"
					bind:value={setupText}
					rows="3"
					spellcheck="false"
					autocomplete="off"
					placeholder="HBB1.…"
					class="hb-input h-auto py-2 font-mono text-xs break-all"
				></textarea>
			</div>
		{/if}
		{#if r.inUse}
			<div class="space-y-1 text-sm" aria-live="polite">
				{#each now as words (words)}
					<p class="flex items-center gap-2"><span class="hb-dot" data-tone="warn"></span>{words}</p>
				{:else}
					<p class="text-muted-foreground">Nobody is watching the camera or driving right now.</p>
				{/each}
			</div>
		{/if}
		{#if r.options}
			{@const options = r.options}
			<hr class="hb-sep" />
			<div class="space-y-3">
				{#each AWAY_SWITCHES as o (o.key)}
					<div class="flex items-center justify-between gap-4">
						<div>
							<label class="hb-label font-normal" for="away-{o.key}">{o.name}</label>
							<p class="text-muted-foreground text-xs">{o.about}</p>
						</div>
						<Switch id="away-{o.key}" checked={options[o.key]} disabled={r.busy === 'options'} onCheckedChange={(v) => r.setOption({ [o.key]: v })} />
					</div>
				{/each}
				<p class="text-muted-foreground text-xs">SSH, Home Assistant, the password and this page always stay home-only. From outside, the apps can only tell the robot to fetch our newest signed release.</p>
			</div>
		{/if}
	</div>
	<div class="hb-card-foot">
		{#if on}
			<button type="button" class="hb-btn" data-variant="outline" onclick={turnOff} disabled={r.busy === 'relay'}>Turn remote access off</button>
		{:else}
			<button type="button" class="hb-btn" onclick={connect} disabled={r.busy === 'relay' || !setupText.trim()}>{r.busy === 'relay' ? 'Connecting…' : 'Connect to the relay'}</button>
		{/if}
	</div>
</section>
