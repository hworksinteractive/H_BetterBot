<script lang="ts">
	import { toast } from 'svelte-sonner';
	import type { RemoteAccess } from '$lib/state/remoteAccess.svelte';
	import { Icon } from '$lib/kit';

	let { r }: { r: RemoteAccess } = $props();

	async function copy() {
		if (!r.link) return;
		try {
			await navigator.clipboard.writeText(r.link.link);
			toast.success('Link copied');
		} catch {
			toast.error('Copying is blocked here: select the link and copy it by hand.');
		}
	}
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title flex items-center gap-2"><Icon name="qr-code" class="size-5" /> Connect a phone or computer</h2>
	</div>
	<div class="hb-card-body space-y-3">
		<p class="text-muted-foreground text-sm">
			In the H Better Bot app, tap <b>Scan code or paste a link</b> and point the camera at this code. The PC app can take the link instead. It holds the robot's address{r.link?.remote ? ' and your relay key' : ''}, never the password: each device still signs in with the robot's password once.
		</p>
		{#if r.linkQr}
			<div class="mx-auto w-48 rounded-md bg-white p-2">{@html r.linkQr}</div>
			<p class="text-muted-foreground text-center text-xs break-all">{r.link?.home}{r.link?.remote ? ` · ${r.link.remote}` : ''}</p>
		{/if}
	</div>
	<div class="hb-card-foot justify-center">
		<button type="button" class="hb-btn" data-variant="outline" onclick={copy} disabled={!r.link}>Copy link</button>
	</div>
</section>
