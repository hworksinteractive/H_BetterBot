<!-- A small action menu: a trigger (its content is the `trigger` snippet) and a list of items. With `look` the trigger is a
     button of the kit; `picked` marks the item that holds now. -->
<script lang="ts">
	import { DropdownMenu } from 'bits-ui';
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';
	import type { IconName } from './icons';

	type Item = { label: string; onSelect: () => void; icon?: IconName; disabled?: boolean; picked?: boolean };

	let {
		items,
		trigger,
		title,
		disabled = false,
		align = 'start',
		look,
		triggerClass = '',
		class: cls = ''
	}: {
		items: Item[];
		trigger: Snippet;
		title?: string;
		disabled?: boolean;
		align?: 'start' | 'center' | 'end';
		look?: 'outline' | 'secondary' | 'ghost';
		triggerClass?: string;
		class?: string;
	} = $props();
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger class="{look ? 'hb-btn' : 'hb-menu-trigger'} {triggerClass}" data-variant={look} {disabled} {title} aria-label={title}>
		{@render trigger()}
	</DropdownMenu.Trigger>
	<DropdownMenu.Portal>
		<DropdownMenu.Content class="hb-pop hb-menu {cls}" {align} sideOffset={4}>
			{#each items as item, i (i)}
				<DropdownMenu.Item class="hb-menu-item" onSelect={item.onSelect} disabled={item.disabled}>
					{#if item.icon}<Icon name={item.icon} />{/if}
					{item.label}
					{#if item.picked}<Icon name="check" class="ml-auto shrink-0" />{/if}
				</DropdownMenu.Item>
			{/each}
		</DropdownMenu.Content>
	</DropdownMenu.Portal>
</DropdownMenu.Root>
