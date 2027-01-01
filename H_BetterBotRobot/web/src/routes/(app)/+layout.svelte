<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { page } from '$app/state';
	import { Icon, type IconName } from '$lib/kit';
	import { inWindowsApp, offerBar } from '$lib/robot/windowsApp';
	import { signOutAndLeave } from '$lib/state/session.svelte';
	import { software } from '$lib/state/software.svelte';

	let { children } = $props();

	// System changes how the robot is reached, so it is home-network only: a relay's copy of the page leaves it out.
	const pages: { path: string; name: string; icon: IconName }[] = [
		{ path: '/', name: 'Dashboard', icon: 'home' },
		{ path: '/map', name: 'Map', icon: 'map' },
		{ path: '/remote', name: 'Remote Control', icon: 'drive' },
		...(base ? [] : [{ path: '/system', name: 'System', icon: 'settings' as const }])
	];
	const here = $derived(page.url.pathname.slice(base.length) || '/');
	const isHere = (path: string) => (path === '/' ? here === '/' : here.startsWith(path));
	const current = $derived(pages.find((p) => isHere(p.path)));

	software.load();
	if (inWindowsApp) onMount(() => offerBar({ pages, current: () => current?.path, open: (path) => goto(base + path), signOut: signOutAndLeave, tell: (text) => toast(text) }));
</script>

<svelte:head><title>{current ? `${current.name} · H Better Bot` : 'H Better Bot'}</title></svelte:head>

{#snippet links()}
	<!-- on a phone the pages are tabs at the bottom, like in the phone app; the Windows app has the wide ones in its bar -->
	<nav class="{inWindowsApp ? 'sm:hidden' : ''} bg-background flex gap-1 max-sm:fixed max-sm:inset-x-0 max-sm:bottom-0 max-sm:h-16 max-sm:border-t max-sm:px-2">
		{#each pages as p (p.path)}
			{@const open = isHere(p.path)}
			<a
				href={base + p.path}
				aria-label={p.name}
				aria-current={open ? 'page' : undefined}
				class="flex items-center justify-center gap-1.5 rounded-lg text-sm font-medium transition-colors max-sm:flex-1 max-sm:flex-col max-sm:gap-1 max-sm:text-xs sm:px-3 sm:py-1.5 {open
					? 'text-foreground sm:bg-primary-dim'
					: 'text-muted-foreground hover:text-foreground'}"
			>
				<span class="max-sm:rounded-full max-sm:px-4 max-sm:py-0.5 {open ? 'max-sm:bg-primary-dim' : ''}"><Icon name={p.icon} class="size-5 sm:size-4" /></span>
				<span>{p.name}</span>
			</a>
		{/each}
	</nav>
{/snippet}

<div class="bg-background text-foreground flex min-h-dvh flex-col max-sm:pb-16">
	{#if inWindowsApp}
		{@render links()}
	{:else}
		<header class="bg-background sticky top-0 z-10 h-14 border-b">
			<div class="mx-auto flex h-full max-w-6xl items-center gap-1 px-4 sm:px-6">
				<a href="{base}/" class="mr-4 flex items-center gap-2" aria-label="H Better Bot">
					<img src="{base}/logo.svg" alt="" class="size-8" />
					<span class="font-semibold tracking-tight">H Better Bot</span>
				</a>
				{@render links()}
				<button type="button" class="hb-btn ml-auto" data-variant="ghost" data-size="icon" onclick={signOutAndLeave} aria-label="Sign out" title="Sign out">
					<Icon name="sign-out" class="size-5" />
				</button>
			</div>
		</header>
	{/if}

	<div class="flex-1">
		{@render children()}
	</div>

	<!-- the map fills the window -->
	{#if !isHere('/map')}
		<footer class="text-muted-foreground mx-auto w-full max-w-6xl px-4 pb-6 text-xs sm:px-6">
			H Better Bot · {software.current}
		</footer>
	{/if}
</div>
