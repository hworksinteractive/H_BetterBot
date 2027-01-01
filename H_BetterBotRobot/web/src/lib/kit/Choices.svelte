<!-- One of a few, all of them in sight: a box each, with its icon over its name. Shows `value` as the parent holds it, so a
     pick the robot refuses doesn't stay. `inARow` is how many fit in a row on a phone, `size="sm"` puts them beside a name.
     `locked` = not to be changed here, but the one that is set stays readable. -->
<script lang="ts">
	import Icon from './Icon.svelte';
	import type { IconName } from './icons';

	type Item = { value: string; label: string; icon?: IconName };

	let {
		value,
		items,
		onpick,
		label,
		inARow,
		size,
		disabled = false,
		locked = false
	}: {
		value: string;
		items: Item[];
		onpick: (value: string) => void;
		label: string;
		inARow?: number;
		size?: 'sm';
		disabled?: boolean;
		locked?: boolean;
	} = $props();
</script>

<div class="hb-choices" role="group" aria-label={label} data-size={size} data-locked={locked || undefined} style:--hb-in-a-row={inARow}>
	{#each items as item (item.value)}
		<button type="button" class="hb-choice" aria-pressed={item.value === value} disabled={disabled || locked} onclick={() => item.value !== value && onpick(item.value)}>
			{#if item.icon}<Icon name={item.icon} class="size-5" />{/if}
			{item.label}
		</button>
	{/each}
</div>
