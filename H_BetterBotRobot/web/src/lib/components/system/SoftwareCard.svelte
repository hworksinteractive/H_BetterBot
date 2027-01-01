<script lang="ts">
	import { onMount } from 'svelte';
	import { software } from '$lib/state/software.svelte';
	import { onAppUpdates, tellApp, type AppUpdates } from '$lib/robot/windowsApp';
	import { Icon } from '$lib/kit';

	// inside the Windows app the card has its update buttons; anywhere else it says where they are
	let news = $state<AppUpdates | null>(null);
	onMount(() => onAppUpdates((n) => (news = n)));

	const plain = (v: string) => v.replace(/^v/, '');
	const versionLine = (v: string, available?: string | null) => `H Better Bot ${plain(v)}${available ? ` · ${available} is available` : ''}`;
	const checked = $derived(news?.message || (news?.app.available ? '' : news?.lastChecked ? `Last checked ${news.lastChecked}` : 'Not checked yet'));
</script>

{#snippet line(title: string, version: string, note: string)}
	<div class="min-w-0 flex-1">
		<p class="text-sm font-medium">{title}</p>
		<p class="text-muted-foreground text-sm">{version}</p>
		{#if note}<p class="text-muted-foreground text-xs">{note}</p>{/if}
	</div>
{/snippet}

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title flex items-center gap-2"><Icon name="update" class="size-5" /> Software updates</h2>
	</div>
	<div class="hb-card-body space-y-4">
		{#if news}
			{@const { app, robot, checking } = news}
			<div class="flex flex-wrap items-center gap-3">
				{@render line('This app', versionLine(app.version, app.available), checking ? 'Checking…' : checked)}
				<button type="button" class="hb-btn" data-variant="outline" disabled={checking || app.installing} onclick={() => tellApp('updates.check')}>
					{app.available ? 'Check again' : 'Check for updates'}
				</button>
				{#if app.available}
					<button type="button" class="hb-btn" disabled={app.installing} onclick={() => tellApp('updates.install')}>{app.installing ? 'Updating…' : 'Update now'}</button>
				{/if}
			</div>
			<hr class="hb-sep" />
			<div class="flex flex-wrap items-center gap-3">
				{@render line('Robot software', versionLine(robot.version || software.current, robot.available), robot.available && !robot.updating ? (robot.locked ?? '') : '')}
				{#if robot.available}
					<button type="button" class="hb-btn" disabled={robot.updating || !!robot.locked} onclick={() => tellApp('updates.robot')}>
						{robot.updating ? 'Updating…' : 'Update the robot'}
					</button>
				{/if}
			</div>
		{:else}
			<p class="text-sm">
				{#if software.current}{versionLine(software.current, software.updateWaiting ? plain(software.latest) : '')}{/if}
			</p>
			<p class="text-muted-foreground text-sm">Updates are installed from the H Better Bot phone app (Settings) or the Windows app (Updates and About).</p>
		{/if}
		<p class="text-muted-foreground text-xs">H Better Bot never changes SwitchBot's own system: a factory reset of the robot removes it completely.</p>
	</div>
</section>
