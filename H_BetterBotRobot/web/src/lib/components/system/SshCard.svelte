<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import * as api from '$lib/sdk';
	import type { Ssh } from '$lib/sdk';
	import { runDay, timeOf } from '$lib/robot/format';
	import { Icon, Switch } from '$lib/kit';

	let ssh = $state<Ssh | null>(null);
	let newKey = $state('');
	let busy = $state('');

	async function load() {
		try {
			ssh = await api.getSsh();
		} catch (e) {
			toast.error(api.errorText(e, 'Could not read the SSH settings'));
		}
	}

	/** Sends one change and shows the robot's SSH state after it; the failure names what was tried. */
	async function change(what: string, send: () => Promise<unknown>, done: string, failed: string) {
		busy = what;
		try {
			await send();
			toast.success(done);
			await load();
		} catch (e) {
			toast.error(`${failed}: ${api.errorText(e)}`);
		} finally {
			busy = '';
		}
	}

	const turn = (enabled: boolean) => change('ssh', () => api.setSsh({ enabled }), enabled ? 'SSH is on' : 'SSH is off', 'SSH');
	const remove = (key: string) => change('rmkey', () => api.removeSshKey({ key }), 'Key removed', 'Remove key');
	function add() {
		const key = newKey.trim();
		if (key)
			change(
				'addkey',
				async () => {
					await api.addSshKey({ key });
					newKey = '';
				},
				'Key added',
				'Add key'
			);
	}

	onMount(load);
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title flex items-center gap-2"><Icon name="terminal" class="size-5" /> SSH access</h2>
	</div>
	<div class="hb-card-body space-y-4">
		{#if ssh}
			<div class="flex items-center justify-between gap-4">
				<div>
					<label class="hb-label font-normal" for="ssh-switch">SSH on your home network</label>
					<p class="text-muted-foreground text-xs">
						{#if ssh.enabled && ssh.until}Turns itself off on {runDay(Date.parse(ssh.until))} at {timeOf(ssh.until)}.{:else}Turns itself off 24 hours after you switch it on.{/if} Updates don't need it.
					</p>
				</div>
				<Switch id="ssh-switch" checked={ssh.enabled} disabled={busy === 'ssh'} onCheckedChange={turn} />
			</div>
			<hr class="hb-sep" />
			<div class="space-y-2">
				<span class="hb-label">Authorized keys</span>
				{#each ssh.keys ?? [] as k (k.key)}
					<div class="flex items-center gap-2 rounded-md border p-2 text-sm">
						<span class="text-muted-foreground shrink-0">{k.type}</span>
						<code class="flex-1 truncate text-xs">{k.comment || k.key.slice(0, 24) + '…'}</code>
						<button type="button" class="text-destructive p-1" title="Remove" onclick={() => remove(k.key)}><Icon name="delete" class="size-4" /></button>
					</div>
				{:else}
					<p class="text-muted-foreground text-xs">No keys installed.</p>
				{/each}
			</div>
			<div class="space-y-1.5">
				<label class="hb-label" for="nk">Add a public key</label>
				<textarea id="nk" bind:value={newKey} rows="2" placeholder="ssh-ed25519 AAAA… name@computer" class="hb-input h-auto py-2 font-mono text-xs"></textarea>
				<button type="button" class="hb-btn" data-size="sm" disabled={busy === 'addkey' || !newKey.trim()} onclick={add}>Add key</button>
			</div>
		{/if}
	</div>
</section>
