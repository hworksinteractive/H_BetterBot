<script lang="ts">
	import { toast } from 'svelte-sonner';
	import * as api from '$lib/sdk';
	import { Icon } from '$lib/kit';

	const SHORTEST = 8;
	let current = $state('');
	let next = $state('');
	let again = $state('');
	let saving = $state(false);
	const ready = $derived(current.length > 0 && next.length >= SHORTEST && next === again);

	async function change() {
		saving = true;
		try {
			// the answer carries the new session cookie, so this page stays signed in
			await api.changePassword({ currentPassword: current, newPassword: next });
			current = next = again = '';
			toast.success('New password saved');
		} catch (e) {
			toast.error(api.errorText(e, 'Could not change the password'));
		} finally {
			saving = false;
		}
	}
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title flex items-center gap-2"><Icon name="key" class="size-5" /> Robot's password</h2>
	</div>
	<div class="hb-card-body space-y-4">
		<div class="space-y-1.5">
			<label class="hb-label" for="cp">Current password</label>
			<input class="hb-input" id="cp" type="password" bind:value={current} autocomplete="current-password" />
		</div>
		<div class="grid gap-4 sm:grid-cols-2">
			<div class="space-y-1.5">
				<label class="hb-label" for="np">New password</label>
				<input class="hb-input" id="np" type="password" bind:value={next} autocomplete="new-password" />
			</div>
			<div class="space-y-1.5">
				<label class="hb-label" for="np2">Confirm new password</label>
				<input class="hb-input" id="np2" type="password" bind:value={again} autocomplete="new-password" />
			</div>
		</div>
		<p class="text-muted-foreground text-xs">At least {SHORTEST} characters.</p>
	</div>
	<div class="hb-card-foot">
		<button type="button" class="hb-btn" onclick={change} disabled={saving || !ready}>{saving ? 'Saving…' : 'Change password'}</button>
	</div>
</section>
