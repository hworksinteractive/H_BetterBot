<script lang="ts">
	import { Dialog } from '$lib/kit';

	// Asks for one name: a room's new name, or the name of rooms merged into one.
	let { title, field, id, placeholder, action, onsave }: { title: string; field: string; id: string; placeholder?: string; action: string; onsave: (name: string) => void } = $props();

	let open = $state(false);
	let name = $state('');

	export function ask(start = '') {
		name = start;
		open = true;
	}
	function save() {
		open = false;
		onsave(name);
	}
</script>

<Dialog bind:open {title}>
	<div class="space-y-1.5"><label class="hb-label" for={id}>{field}</label><input class="hb-input" {id} bind:value={name} {placeholder} onkeydown={(e) => e.key === 'Enter' && save()} /></div>
	{#snippet footer()}
		<button type="button" class="hb-btn" data-variant="ghost" onclick={() => (open = false)}>Cancel</button>
		<button type="button" class="hb-btn" onclick={save}>{action}</button>
	{/snippet}
</Dialog>
