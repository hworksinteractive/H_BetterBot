<!-- A modal: title, optional description, the body, an optional footer row of buttons.
     The close button is the last thing inside, after the footer (the page tests count buttons from the top). -->
<script lang="ts">
	import { Dialog } from 'bits-ui';
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';

	let {
		open = $bindable(false),
		title,
		description,
		class: cls = '',
		children,
		footer
	}: {
		open?: boolean;
		title: string;
		description?: string;
		class?: string;
		children?: Snippet;
		footer?: Snippet;
	} = $props();
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="hb-dialog-overlay" />
		<Dialog.Content class="hb-dialog {cls}">
			<div class="hb-dialog-head">
				<Dialog.Title class="hb-dialog-title">{title}</Dialog.Title>
				{#if description}
					<Dialog.Description class="hb-dialog-desc">{description}</Dialog.Description>
				{/if}
			</div>
			{@render children?.()}
			{#if footer}
				<div class="hb-dialog-foot">{@render footer()}</div>
			{:else}
				<div class="hb-dialog-more"></div>
			{/if}
			<Dialog.Close class="hb-btn hb-dialog-close" data-variant="ghost" data-size="icon-sm">
				<Icon name="close" />
				<span class="hb-sr">Close</span>
			</Dialog.Close>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
