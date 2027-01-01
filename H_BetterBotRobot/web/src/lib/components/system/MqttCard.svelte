<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import * as api from '$lib/sdk';
	import type { Mqtt } from '$lib/sdk';
	import { Icon } from '$lib/kit';

	// The Home Assistant link. The password is never read back: empty keeps the one the robot has.
	let saved = $state<Mqtt | null>(null);
	let broker = $state('');
	let username = $state('');
	let password = $state('');
	let baseTopic = $state('');
	let discovery = $state('');
	let saving = $state(false);

	const link = $derived.by((): { text: string; tone?: 'calm' | 'problem' } => {
		if (!saved?.broker) return { text: 'Off' };
		return saved.connected ? { text: 'Connected', tone: 'calm' } : { text: 'Not connected', tone: 'problem' };
	});

	async function load() {
		try {
			saved = await api.getMqtt();
			({ broker, username, baseTopic, discoveryPrefix: discovery } = saved);
		} catch (e) {
			toast.error(api.errorText(e, 'Could not read the MQTT settings'));
		}
	}

	async function save() {
		saving = true;
		try {
			saved = await api.setMqtt({ broker, username, password, baseTopic, discoveryPrefix: discovery });
			password = '';
			toast.success(broker ? 'Saved. Connecting to the broker again…' : 'Home Assistant is off');
			// the robot reconnects in the background: show how that went, and leave the fields alone
			setTimeout(async () => (saved = await api.getMqtt().catch(() => saved)), 2500);
		} catch (e) {
			toast.error(`Not saved: ${api.errorText(e)}`);
		} finally {
			saving = false;
		}
	}

	onMount(load);
</script>

<section class="hb-card">
	<div class="hb-card-head">
		<h2 class="hb-card-title flex items-center gap-2">
			<Icon name="plug" class="size-5" /> Home Assistant (MQTT)
			{#if saved}<span class="hb-badge ml-auto" data-variant="secondary"><span class="hb-dot" data-tone={link.tone}></span>{link.text}</span>{/if}
		</h2>
	</div>
	<div class="hb-card-body space-y-4">
		<div class="space-y-1.5">
			<label class="hb-label" for="broker">Broker URL</label>
			<input class="hb-input" id="broker" bind:value={broker} placeholder="tcp://mqtt.example.com:1883" />
		</div>
		<div class="grid gap-4 sm:grid-cols-2">
			<div class="space-y-1.5"><label class="hb-label" for="u">Username</label><input class="hb-input" id="u" bind:value={username} placeholder="(optional)" autocomplete="off" /></div>
			<div class="space-y-1.5"><label class="hb-label" for="p">Password</label><input class="hb-input" id="p" type="password" bind:value={password} placeholder={saved?.hasPassword ? '•••••• (unchanged)' : '(optional)'} autocomplete="new-password" /></div>
		</div>
		<div class="grid gap-4 sm:grid-cols-2">
			<!-- a blank topic keeps the one in use, so that is what it shows -->
			<div class="space-y-1.5"><label class="hb-label" for="bt">Base topic</label><input class="hb-input" id="bt" bind:value={baseTopic} placeholder={saved?.baseTopic || 'hbetterbot'} /></div>
			<div class="space-y-1.5"><label class="hb-label" for="dp">Discovery prefix</label><input class="hb-input" id="dp" bind:value={discovery} placeholder="homeassistant" /></div>
		</div>
	</div>
	<div class="hb-card-foot"><button type="button" class="hb-btn" onclick={save} disabled={saving || !(broker || saved?.broker)}>{saving ? 'Saving…' : broker || !saved?.broker ? 'Save and connect' : 'Turn off'}</button></div>
</section>
