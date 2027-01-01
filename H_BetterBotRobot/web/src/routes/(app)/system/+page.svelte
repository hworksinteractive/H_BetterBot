<script lang="ts">
	import { onMount } from 'svelte';
	import { RemoteAccess } from '$lib/state/remoteAccess.svelte';
	import { Icon } from '$lib/kit';
	import MqttCard from '$lib/components/system/MqttCard.svelte';
	import CloudCard from '$lib/components/system/CloudCard.svelte';
	import RemoteAccessCard from '$lib/components/system/RemoteAccessCard.svelte';
	import ConnectCard from '$lib/components/system/ConnectCard.svelte';
	import SshCard from '$lib/components/system/SshCard.svelte';
	import SoftwareCard from '$lib/components/system/SoftwareCard.svelte';
	import PasswordCard from '$lib/components/system/PasswordCard.svelte';
	import StudioFooter from '$lib/components/system/StudioFooter.svelte';
	import WaterRestoreCard from '$lib/components/system/WaterRestoreCard.svelte';

	// the relay card and the connect card share one picture of remote access
	const r = new RemoteAccess();
	onMount(() => r.start());
</script>

<main class="mx-auto max-w-6xl space-y-4 p-4 sm:p-6">
	<h1 class="text-xl font-semibold tracking-tight">System</h1>
	{#if r.away}
		<div class="hb-note"><Icon name="home-only" /><p>These settings work only on your home network (or through your VPN), so nobody can change them from outside.</p></div>
	{/if}
	<!-- two columns on a wide window; the cards read down the first, then the second -->
	<div class="gap-4 *:mb-4 *:break-inside-avoid lg:columns-2">
		<SoftwareCard />
		<ConnectCard {r} />
		<RemoteAccessCard {r} />
		<MqttCard />
		<CloudCard />
		<PasswordCard />
		<SshCard />
		<WaterRestoreCard />
	</div>
	<StudioFooter />
</main>
