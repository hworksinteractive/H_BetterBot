<script lang="ts">
	import { software } from '$lib/state/software.svelte';
	import { Icon } from '$lib/kit';

	const plain = (v: string) => v.replace(/^v/, '');
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title flex items-center gap-2"><Icon name="update" class="size-5" /> Software</h2>
	</div>
	<div class="hb-card-body">
		<p class="text-muted-foreground text-sm">
			{#if software.current}H Better Bot {plain(software.current)}{software.updateWaiting && software.latest ? `, and ${plain(software.latest)} is ready` : ''}.{/if}
			Updates are installed from the H Better Bot phone app or the Windows app.
		</p>
		<p class="text-muted-foreground mt-2 text-sm">H Better Bot never changes SwitchBot's own system: a factory reset of the robot removes it completely.</p>
	</div>
</section>
