<script lang="ts">
	import { onDestroy } from 'svelte';
	import * as api from '$lib/sdk';
	import { LiveCamera } from '$lib/state/camera.svelte';
	import { DIRECTIONS, Driving } from '$lib/state/driving.svelte';
	import { ask, question } from '$lib/state/question.svelte';
	import { Icon, Switch, type IconName } from '$lib/kit';

	const camera = new LiveCamera();
	const drive = new Driving();
	onDestroy(() => {
		drive.disarm();
		camera.stop();
	});

	let box: HTMLDivElement;
	let full = $state(false);
	let flash = $state(false);
	const recording = camera.recording;
	const clock = (seconds: number) => `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;

	function takePicture() {
		camera.takePicture();
		flash = true;
		setTimeout(() => (flash = false), 300);
	}

	function toggleFull() {
		// a browser may refuse (no real window, a policy): the button then does nothing
		if (full) document.exitFullscreen().catch(() => {});
		else box.requestFullscreen().catch(() => {});
	}

	// a robot program from before this switch ends the drive at its word, so it shows only where the robot says it takes it
	let canBypass = $state(false);
	$effect(() => {
		void drive.armed; // asked again then, if the robot didn't answer when the page opened
		if (!canBypass) api.getStatus().then((robot) => (canBypass = robot.canBypass), () => {});
	});

	async function setBypass(on: boolean) {
		drive.release();
		const text =
			"Use this only when you can see that the robot is free, but it thinks it is stuck or stops at something that isn't there.\n\n" +
			'While you hold a button it then drives on, whatever its edge and bumper sensors say. It can fall down stairs, push things over and get damaged. ' +
			'Never use it to force the robot past a real obstacle, or near stairs, children or pets. You use it at your own risk.\n\n' +
			'It goes off by itself when you disarm the controls.';
		if (on && !(await ask({ title: 'Bypass the sensors?', text, yes: 'Bypass sensors' }))) return;
		drive.setBypass(on);
	}

	function keydown(e: KeyboardEvent) {
		if (question.now || e.repeat || e.altKey || e.ctrlKey || e.metaKey) return;
		if (e.target instanceof HTMLElement && e.target.closest('input, textarea, select, [contenteditable]')) return;
		const direction = DIRECTIONS.find((d) => e.code === `Key${d.key}`);
		if (!direction) return;
		e.preventDefault();
		drive.hold(direction.id, e.code);
	}

	const heldName = $derived(DIRECTIONS.find((d) => d.id === drive.held?.direction)?.name);
	const tone = $derived(drive.bypass ? 'warn' : drive.armed ? 'busy' : drive.inSession ? 'warn' : undefined);
	const overlay = 'grid size-10 place-items-center rounded-full bg-black/55 text-white hover:bg-black/75 focus-visible:outline-2 focus-visible:outline-white';
</script>

{#snippet onPicture(name: string, icon: IconName, onclick: () => void, title = name)}
	<button type="button" class={overlay} aria-label={name} {title} {onclick}><Icon name={icon} class="size-5" /></button>
{/snippet}

<!-- driving stops when the page is no longer looked at -->
<svelte:window onkeydown={keydown} onkeyup={(e) => drive.release(e.code)} onblur={() => drive.disarm()} />
<svelte:document onvisibilitychange={() => drive.disarm()} onfullscreenchange={() => (full = document.fullscreenElement === box)} />

<main class="mx-auto max-w-6xl space-y-4 p-4 sm:p-6">
	<h1 class="text-xl font-semibold tracking-tight">Remote Control</h1>
	<div class="grid items-start gap-4 md:grid-cols-[minmax(0,1fr)_18rem]">
		<div bind:this={box} class="relative aspect-[4/3] overflow-hidden bg-black {full ? '' : 'rounded-[1.25rem]'}">
			{#if camera.picture}
				<img class="h-full w-full object-contain" src={camera.picture} alt="Live view from the robot" />
				{#if flash}<div class="pointer-events-none absolute inset-0 bg-white/60"></div>{/if}
				{#if recording.on}
					<div class="absolute left-3 top-3 flex items-center gap-1.5 rounded-full bg-black/85 px-3 py-1 text-xs font-medium text-white tabular-nums">
						<span class="hb-dot" data-tone={recording.seconds === null ? undefined : 'busy'}></span>{recording.seconds === null ? 'Starting…' : `REC ${clock(recording.seconds)}`}
					</div>
				{/if}
				<div class="absolute inset-x-3 bottom-3 flex items-center gap-2">
					<button type="button" class="mr-auto flex h-10 items-center gap-2 rounded-full bg-black/55 px-4 text-sm font-medium text-white hover:bg-black/75 focus-visible:outline-2 focus-visible:outline-white" onclick={() => camera.stop()}><Icon name="camera-off" class="size-4" /> Stop camera</button>
					{@render onPicture('Take a picture', 'photo', takePicture)}
					{#if !recording.on}
						{@render onPicture('Record a video', 'record', () => camera.record())}
					{:else}
						{@render onPicture('Stop recording', 'run-stop', () => recording.stop())}
					{/if}
					{#if full}
						{@render onPicture('Leave full screen', 'fullscreen-exit', toggleFull, 'Leave full screen (Esc)')}
					{:else}
						{@render onPicture('Full screen', 'fullscreen', toggleFull)}
					{/if}
				</div>
			{:else}
				<div class="grid h-full place-content-center justify-items-center gap-4 p-4 text-center">
					<Icon name={camera.on ? 'camera-on' : 'camera-off'} class="size-10 text-white/40" />
					<p class="text-sm text-white/70" aria-live="polite">{camera.status}</p>
					<button type="button" class="hb-btn" data-variant={camera.on ? 'secondary' : undefined} onclick={() => (camera.on ? camera.stop() : camera.start())}>
						<Icon name={camera.on ? 'camera-off' : 'camera-on'} />
						{camera.on ? 'Stop camera' : 'Start camera'}
					</button>
				</div>
			{/if}
		</div>

		<section class="hb-card" aria-label="Driving">
			<div class="hb-card-head">
				<h2 class="hb-card-title">Driving</h2>
			</div>
			<div class="hb-card-body space-y-4">
				<p class="flex items-center gap-2.5 text-base font-semibold" aria-live="polite">
					<span class="hb-dot" data-tone={tone}></span>
					{heldName ?? drive.status}{drive.bypass ? ', sensors bypassed' : ''}
				</p>
				<div class="hb-tiles">
					{#each DIRECTIONS as d (d.id)}
						<button
							type="button"
							class="hb-tile h-20 touch-none"
							aria-label={d.name}
							aria-keyshortcuts={d.key}
							aria-pressed={drive.held?.direction === d.id}
							disabled={!drive.armed}
							onpointerdown={(e) => {
								if (e.button !== 0) return;
								e.currentTarget.setPointerCapture(e.pointerId);
								drive.hold(d.id, e.pointerId);
							}}
							onpointerup={(e) => drive.release(e.pointerId)}
							onpointercancel={(e) => drive.release(e.pointerId)}
							onlostpointercapture={(e) => drive.release(e.pointerId)}
							onkeydown={(e) => {
								if ((e.code !== 'Space' && e.code !== 'Enter') || e.repeat) return;
								e.preventDefault();
								drive.hold(d.id, e.code);
							}}
							onblur={() => drive.release()}
						>
							<Icon name={d.icon} class="size-7" />
							<kbd class="pointer-coarse:hidden font-sans">{d.key}</kbd>
						</button>
					{/each}
				</div>
				<button type="button" class="hb-btn w-full" data-variant={drive.inSession ? 'light' : undefined} onclick={() => (drive.inSession ? drive.disarm() : drive.arm())}>
					<Icon name={drive.inSession ? 'lock' : 'unlock'} />
					{drive.inSession ? 'Disarm controls' : 'Arm controls'}
				</button>
				<p class="text-muted-foreground text-xs">Keep the robot in sight. Hold a button to move, let go to stop. On the dock it backs off about 50 cm first.</p>
				<hr class="hb-sep" />
				<div class="flex items-center justify-between gap-4">
					<div>
						<label class="hb-label font-normal" for="headlight">Headlight</label>
						<p class="text-muted-foreground mt-1 text-xs">Works while the controls are armed.</p>
					</div>
					<Switch id="headlight" checked={drive.light} disabled={!drive.armed} onCheckedChange={(on) => drive.setLight(on)} />
				</div>
				<div class="flex items-center justify-between gap-4">
					<div>
						<label class="hb-label font-normal" for="vacuum-off">Vacuum off while driving</label>
						<p class="text-muted-foreground mt-1 text-xs">Choose before you arm the controls.</p>
					</div>
					<Switch id="vacuum-off" checked={drive.vacuumOff} disabled={drive.inSession} onCheckedChange={(off) => (drive.vacuumOff = off)} />
				</div>
				{#if canBypass}
					<div class="flex items-center justify-between gap-4">
						<div>
							<label class="hb-label font-normal" for="bypass">Bypass sensors</label>
							<p class="text-muted-foreground mt-1 text-xs">Only when you see that it is free, but it thinks it is stuck. Off again when you disarm.</p>
						</div>
						<Switch id="bypass" checked={drive.bypass} disabled={!drive.armed} onCheckedChange={setBypass} />
					</div>
				{/if}
			</div>
		</section>
	</div>
</main>
