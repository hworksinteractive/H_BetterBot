<script lang="ts">
	import { onMount } from 'svelte';
	import { base } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import * as api from '$lib/sdk';
	import type { Cloud } from '$lib/sdk';
	import { ask } from '$lib/state/question.svelte';
	import { Icon, Switch } from '$lib/kit';

	let cloud = $state<Cloud | null>(null);
	let busy = $state(false);
	/** Just switched: the robot's own app restarts, which takes its link down for a moment. */
	let restarting = $state(false);
	let restarted: ReturnType<typeof setTimeout>;

	// With the cloud off the robot still holds an MQTT session, to the robot's own local endpoint instead of SwitchBot:
	// "connected" alone would read as if the cloud were in use. Losing that local session matters, because the robot
	// won't clean without one.
	const link = $derived.by(() => {
		if (!cloud) return null;
		if (restarting && !cloud.connected) return { text: 'Connecting…', tone: 'calm' };
		if (cloud.enabled) return cloud.connected ? { text: 'Connected to SwitchBot', tone: 'calm' } : { text: 'Not connected', tone: 'warn' };
		return cloud.connected ? { text: 'Off, home network only', tone: 'calm' } : { text: 'Off, local link down', tone: 'problem' };
	});

	async function load(quietly = false) {
		try {
			cloud = await api.getCloud();
		} catch (e) {
			if (!quietly) toast.error(api.errorText(e, 'Could not read the cloud switch'));
		}
	}

	async function turn(enabled: boolean) {
		const text = 'The SwitchBot app, its schedules and voice assistants stop working until you turn it on again. This page, our apps and Home Assistant keep working.';
		if (!enabled && !(await ask({ title: 'Turn the SwitchBot cloud off?', text, yes: 'Turn off' }))) return;
		busy = true;
		try {
			await api.setCloud({ enabled });
			toast.success(enabled ? 'The SwitchBot cloud is on' : 'The SwitchBot cloud is off');
			restarting = true;
			clearTimeout(restarted);
			restarted = setTimeout(() => (restarting = false), 90_000);
			await load();
		} catch (e) {
			toast.error(api.errorText(e, 'Could not change the cloud switch'));
		} finally {
			busy = false;
		}
	}

	onMount(() => {
		load();
		const poll = setInterval(() => busy || load(true), 5000);
		return () => {
			clearInterval(poll);
			clearTimeout(restarted);
		};
	});
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title flex items-center gap-2"><Icon name="cloud" class="size-5" /> SwitchBot cloud</h2>
	</div>
	<div class="hb-card-body space-y-3">
		<p class="text-muted-foreground text-sm">
			On, the SwitchBot app works side by side with ours, and the robot's settings are changed there. Off, the robot talks to no SwitchBot server, and you change its settings on the <a class="text-foreground underline underline-offset-4" href="{base}/#robot-settings">Dashboard</a>.
		</p>
		{#if cloud}
			<div class="flex items-center justify-between">
				<label class="hb-label font-normal" for="cloud-switch">Use the SwitchBot cloud</label>
				<Switch id="cloud-switch" checked={cloud.enabled} disabled={busy} onCheckedChange={turn} />
			</div>
			<div class="flex flex-wrap gap-2 text-xs">
				{#if link}<span class="hb-badge" data-variant="secondary"><span class="hb-dot" data-tone={link.tone}></span>{link.text}</span>{/if}
				<span class="hb-badge" data-variant="outline">{cloud.bound ? 'Account linked' : 'No account linked'}</span>
			</div>
			{#if !cloud.enabled && !cloud.connected && !restarting}
				<div class="hb-note" data-tone="problem"><Icon name="alert" /><p>The robot won't clean while its local link is down. Turn the cloud on again if this stays.</p></div>
			{/if}
		{/if}
	</div>
</section>
