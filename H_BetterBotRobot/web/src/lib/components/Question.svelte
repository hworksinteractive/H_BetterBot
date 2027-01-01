<script lang="ts">
	import { answer, question } from '$lib/state/question.svelte';
	import { Dialog } from '$lib/kit';

	// the words stay while the dialog fades out
	let shown = $state(question.now);
	$effect.pre(() => {
		if (question.now) shown = question.now;
	});
</script>

<Dialog bind:open={() => !!question.now, (open) => !open && answer(false)} title={shown?.title ?? ''} description={shown?.text}>
	{#snippet footer()}
		<button type="button" class="hb-btn" data-variant="outline" onclick={() => answer(false)}>Cancel</button>
		<button type="button" class="hb-btn" onclick={() => answer(true)}>{shown?.yes}</button>
	{/snippet}
</Dialog>
