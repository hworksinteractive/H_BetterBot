<script lang="ts">
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { errorText } from '$lib/sdk';
	import { session } from '$lib/state/session.svelte';
	import { Icon } from '$lib/kit';

	// the robot refuses shorter ones too
	const SHORTEST = 8;

	let password = $state('');
	let again = $state('');
	let sending = $state(false);
	let problem = $state('');

	const short = $derived(password.length > 0 && password.length < SHORTEST);
	const differs = $derived(again.length > 0 && password !== again);
	const ready = $derived(password.length >= SHORTEST && password === again);

	async function setPassword(event: SubmitEvent) {
		event.preventDefault();
		problem = '';
		sending = true;
		try {
			await session.setPassword(password);
			await goto(`${base}/`);
		} catch (e) {
			problem = errorText(e, 'Could not set the password.');
		}
		sending = false;
	}
</script>

<svelte:head><title>Set up · H Better Bot</title></svelte:head>

<div class="flex min-h-screen items-center justify-center p-4">
	<section class="hb-card w-full sm:max-w-md">
		<div class="hb-card-head">
			<h2 class="hb-card-title flex items-center gap-2"><Icon name="shield-check" class="size-5" /> Secure this robot</h2>
			<p class="hb-card-desc">
				Anyone on this network can reach the robot until it has a password. Choose one now. You will need it to sign in from any device.
			</p>
		</div>
		<div class="hb-card-body">
			<form class="grid gap-4" onsubmit={setPassword}>
				<div class="grid gap-2">
					<label class="hb-label" for="password">Robot's password</label>
					<input class="hb-input" id="password" type="password" bind:value={password} autocomplete="new-password" required />
					<p class="text-muted-foreground text-xs">
						{#if short}<span class="text-destructive">At least {SHORTEST} characters.</span>{:else}At least {SHORTEST} characters.{/if}
					</p>
				</div>
				<div class="grid gap-2">
					<label class="hb-label" for="confirm">Confirm password</label>
					<input class="hb-input" id="confirm" type="password" bind:value={again} autocomplete="new-password" required />
					{#if differs}<p class="text-destructive text-xs">Passwords do not match.</p>{/if}
				</div>
				{#if problem}<p class="text-destructive text-sm">{problem}</p>{/if}
				<button type="submit" class="hb-btn w-full" disabled={sending || !ready}>{sending ? 'Saving…' : 'Set password and continue'}</button>
			</form>
		</div>
	</section>
</div>
