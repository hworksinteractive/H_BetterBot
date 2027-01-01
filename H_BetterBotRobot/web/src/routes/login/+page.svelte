<script lang="ts">
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { errorText } from '$lib/sdk';
	import { session } from '$lib/state/session.svelte';
	import { Icon } from '$lib/kit';

	let password = $state('');
	let sending = $state(false);
	let problem = $state('');

	async function signIn(event: SubmitEvent) {
		event.preventDefault();
		problem = '';
		sending = true;
		try {
			await session.signIn(password);
			await goto(`${base}/`);
		} catch (e) {
			problem = errorText(e, 'Incorrect password.');
		}
		sending = false;
	}
</script>

<svelte:head><title>Sign in · H Better Bot</title></svelte:head>

<div class="flex min-h-screen flex-col items-center justify-center gap-6 p-4">
	<div class="flex items-center gap-3">
		<img src="{base}/logo.svg" alt="" class="size-14" />
		<span class="text-2xl font-semibold tracking-tight">H Better Bot</span>
	</div>
	<section class="hb-card w-full sm:max-w-md">
		<div class="hb-card-head">
			<h2 class="hb-card-title flex items-center gap-2"><Icon name="lock" class="size-5" /> Sign in</h2>
			<p class="hb-card-desc">Enter the robot's password.</p>
		</div>
		<div class="hb-card-body">
			<form class="grid gap-4" onsubmit={signIn}>
				<div class="grid gap-2">
					<label class="hb-label" for="password">Password</label>
					<input class="hb-input" id="password" type="password" bind:value={password} autocomplete="current-password" required />
				</div>
				{#if problem}<p class="text-destructive text-sm">{problem}</p>{/if}
				<button type="submit" class="hb-btn w-full" disabled={sending || !password}>{sending ? 'Signing in…' : 'Sign in'}</button>
			</form>
		</div>
	</section>
</div>
