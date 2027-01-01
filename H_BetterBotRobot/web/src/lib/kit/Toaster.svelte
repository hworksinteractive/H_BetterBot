<!-- svelte-sonner with our colors and icons; the page is always dark.
     With richColors, info toasts stay charcoal (sonner's are blue); success, error and warning keep their colors. -->
<script lang="ts">
	import { Toaster, type ToasterProps } from 'svelte-sonner';
	import Icon from './Icon.svelte';

	let props: ToasterProps = $props();

	const colors = [
		'--normal-bg: var(--popover)',
		'--normal-text: var(--popover-foreground)',
		'--normal-border: var(--border)',
		'--info-bg: var(--popover)',
		'--info-text: var(--popover-foreground)',
		'--info-border: var(--border)'
	].join('; ');
</script>

<Toaster theme="dark" class="hb-toaster" style={colors} {...props}>
	{#snippet loadingIcon()}<Icon name="loader" class="hb-spin" size={16} />{/snippet}
	{#snippet successIcon()}<Icon name="success" size={16} />{/snippet}
	{#snippet errorIcon()}<Icon name="error" size={16} />{/snippet}
	{#snippet infoIcon()}<Icon name="info" size={16} />{/snippet}
	{#snippet warningIcon()}<Icon name="alert" size={16} />{/snippet}
</Toaster>
