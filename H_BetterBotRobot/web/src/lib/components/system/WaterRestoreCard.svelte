<script lang="ts">
	import { toast } from 'svelte-sonner';
	import * as api from '$lib/sdk';
	import { ask } from '$lib/state/question.svelte';
	import { Icon } from '$lib/kit';

	// The robot keeps its own pump table the first time it is changed; this puts it back.
	let restoring = $state(false);

	async function restore() {
		const text = 'Very high and Custom will be hidden until you unlock them again.';
		if (!(await ask({ title: 'Put back the water settings the robot came with?', text, yes: 'Put back' }))) return;
		restoring = true;
		try {
			await api.restoreOriginalWater();
			toast.success('The original water settings are back.');
		} catch (e) {
			toast.error(api.errorText(e, 'Could not restore the water settings.'));
		} finally {
			restoring = false;
		}
	}
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title flex items-center gap-2"><Icon name="water-custom" class="size-5" /> Water settings</h2>
	</div>
	<div class="hb-card-body">
		<p class="text-muted-foreground text-sm">
			Unlocking the extra water levels changes the robot's own pump settings. The original settings are kept on the robot and can be put back here at any time. The robot must be on its dock.
		</p>
	</div>
	<div class="hb-card-foot">
		<button type="button" class="hb-btn" data-variant="outline" onclick={restore} disabled={restoring}>{restoring ? 'Restoring…' : 'Restore original water settings'}</button>
	</div>
</section>
