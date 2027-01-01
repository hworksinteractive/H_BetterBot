<!-- One number on a track. `label` names the thumb for screen readers (it is the part with role=slider).
     `locked` = not to be changed here: it stays readable, with a lock on its thumb, like the switch. -->
<script lang="ts">
	import { Slider } from 'bits-ui';
	import Icon from './Icon.svelte';

	let {
		value,
		min = 0,
		max = 100,
		step = 1,
		disabled = false,
		locked = false,
		onValueChange,
		onValueCommit,
		label,
		class: cls = ''
	}: {
		value: number;
		min?: number;
		max?: number;
		step?: number;
		disabled?: boolean;
		locked?: boolean;
		onValueChange?: (value: number) => void;
		/** when the thumb is let go */
		onValueCommit?: (value: number) => void;
		label?: string;
		class?: string;
	} = $props();
</script>

<Slider.Root type="single" {value} {min} {max} {step} disabled={disabled || locked} data-locked={locked || undefined} {onValueChange} {onValueCommit} class="hb-slider {cls}">
	{#snippet children({ thumbItems })}
		<span class="hb-slider-track">
			<Slider.Range class="hb-slider-range" />
		</span>
		{#each thumbItems as thumb (thumb.index)}
			<Slider.Thumb class="hb-slider-thumb" index={thumb.index} aria-label={label}>
				{#if locked}<Icon name="lock" />{/if}
			</Slider.Thumb>
		{/each}
	{/snippet}
</Slider.Root>
