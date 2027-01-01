<!-- On / off, always as the parent holds it: a change the robot refuses never shows as done.
     `label` names it for screen readers when no <label for> points at its id. `locked` = it can't be changed here, but
     still shows clearly what it is set to, with a lock on its thumb (`disabled` only fades it). -->
<script lang="ts">
	import { Switch } from 'bits-ui';
	import Icon from './Icon.svelte';

	let {
		checked = false,
		disabled = false,
		locked = false,
		onCheckedChange,
		id,
		label,
		class: cls = ''
	}: {
		checked?: boolean;
		disabled?: boolean;
		locked?: boolean;
		onCheckedChange?: (checked: boolean) => void;
		id?: string;
		label?: string;
		class?: string;
	} = $props();
</script>

<Switch.Root bind:checked={() => checked, (on) => onCheckedChange?.(on)} disabled={disabled || locked} data-locked={locked || undefined} {id} aria-label={label} class="hb-switch {cls}">
	<Switch.Thumb class="hb-switch-thumb">
		{#if locked}<Icon name="lock" />{/if}
	</Switch.Thumb>
</Switch.Root>
