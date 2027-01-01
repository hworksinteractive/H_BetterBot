<!-- A small action menu: a trigger (its content is the `trigger` snippet) and a list of items. -->
<script lang="ts">
	import { DropdownMenu } from 'bits-ui';
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';
	import type { IconName } from './icons';

	type Item = { label: string; onSelect: () => void; icon?: IconName; disabled?: boolean };

	let {
		items,
		trigger,
		title,
		disabled = false,
		align = 'start',
		triggerClass = '',
		class: cls = ''
	}: {
		items: Item[];
		trigger: Snippet;
		title?: string;
		disabled?: boolean;
		align?: 'start' | 'center' | 'end';
		triggerClass?: string;
		class?: string;
	} = $props();
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger class="hb-menu-trigger {triggerClass}" {disabled} {title} aria-label={title}>
		{@render trigger()}
	</DropdownMenu.Trigger>
	<DropdownMenu.Portal>
		<DropdownMenu.Content class="hb-pop hb-menu {cls}" {align} sideOffset={4}>
			{#each items as item (item.label)}
				<DropdownMenu.Item class="hb-menu-item" onSelect={item.onSelect} disabled={item.disabled}>
					{#if item.icon}<Icon name={item.icon} />{/if}
					{item.label}
				</DropdownMenu.Item>
			{/each}
		</DropdownMenu.Content>
	</DropdownMenu.Portal>
</DropdownMenu.Root>
