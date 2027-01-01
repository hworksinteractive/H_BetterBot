<script lang="ts">
	import type { Map } from '$lib/sdk';
	import type { MapFrame, Box } from '$lib/robot/mapframe';
	import { PICKED_RED, ROOM_GRAYS, ZONE_LOOK, type MapEditor } from '$lib/state/mapEditor.svelte';
	import FloorPatterns from './FloorPatterns.svelte';

	let { m, map, f }: { m: MapEditor; map: Map; f: MapFrame } = $props();

	const FLOOR_PATTERN: Record<string, string> = { wood_floor_h: 'pl-h', wood_floor_v: 'pl-v', ceramic: 'tile', tatami: 'tatami' };
	// an area is at least this many meters wide and high
	const SMALLEST_AREA = 0.3;
	// the area's buttons sit this far outside its corners, in map pixels
	const BUTTON_GAP = 3.2;

	let svg = $state<SVGSVGElement>();
	// how many map pixels one screen pixel is: the names keep one size on screen, on a small map and on a big one
	let wide = $state(0);
	let high = $state(0);
	const px = $derived(wide && high ? Math.max(map.width / wide, map.height / high) : 0.3);
	// What the pointer holds: an area (moved or sized from its button) or the zone being edited (moved or by a corner).
	type Grab =
		| { what: 'area'; how: 'move' | 'resize'; i: number; from: [number, number]; was: Box }
		| { what: 'zone'; how: 'move'; from: [number, number]; was: Box }
		| { what: 'zone'; how: 'corner'; corner: string };
	let grab: Grab | null = null;

	/** The pointer in map pixels. */
	function pixel(e: PointerEvent): [number, number] {
		const p = new DOMPoint(e.clientX, e.clientY).matrixTransform(svg!.getScreenCTM()!.inverse());
		return [p.x, p.y];
	}
	/** The pointer in meters. */
	function meters(e: PointerEvent): [number, number] {
		const [col, row] = pixel(e);
		return [f.x(col), f.y(row)];
	}
	function hold(e: PointerEvent, g: Grab) {
		e.stopPropagation();
		grab = g;
		svg?.setPointerCapture(e.pointerId);
	}
	const ordered = (b: Box): Box => ({ x0: Math.min(b.x0, b.x1), y0: Math.min(b.y0, b.y1), x1: Math.max(b.x0, b.x1), y1: Math.max(b.y0, b.y1) });

	function down(e: PointerEvent) {
		if (m.drawing) m.addClick(pixel(e));
		else if (!m.zoneEdit) {
			// a click on the empty map lets go of everything
			const on = (e.target as Element).tagName;
			if (on === 'svg' || on === 'image') {
				m.picked = {};
				m.activeArea = null;
			}
		}
	}

	function areaDown(i: number, e: PointerEvent) {
		if (m.areasLocked) return;
		m.activeArea = i;
		hold(e, { what: 'area', how: 'move', i, from: meters(e), was: { ...m.areas[i] } });
	}

	function areaButton(i: number, button: string, e: PointerEvent) {
		if (button === 'delete') {
			e.stopPropagation();
			m.removeArea(i);
		} else if (button === 'done') {
			e.stopPropagation();
			m.activeArea = null;
		} else hold(e, { what: 'area', how: button === 'move' ? 'move' : 'resize', i, from: meters(e), was: ordered(m.areas[i]) });
	}

	function move(e: PointerEvent) {
		const g = grab;
		if (!g || (g.what === 'zone' && !m.zoneEdit)) return;
		const [x, y] = meters(e);
		if (g.what === 'zone' && g.how === 'corner') {
			m.zoneEdit = { ...m.zoneEdit!, [g.corner.includes('x0') ? 'x0' : 'x1']: x, [g.corner.includes('y0') ? 'y0' : 'y1']: y };
			return;
		}
		const dx = x - g.from[0];
		const dy = y - g.from[1];
		const w = g.was;
		const moved = { x0: w.x0 + dx, y0: w.y0 + dy, x1: w.x1 + dx, y1: w.y1 + dy };
		if (g.what === 'zone') m.zoneEdit = { ...m.zoneEdit!, ...moved };
		// sizing pulls the bottom right corner on screen by the drag (the button sits outside it, so snapping to the
		// pointer would jump); the top left stays
		else if (g.how === 'resize') m.areas[g.i] = { x0: w.x0, y1: w.y1, x1: Math.max(w.x1 + dx, w.x0 + SMALLEST_AREA), y0: Math.min(w.y0 + dy, w.y1 - SMALLEST_AREA) };
		else m.areas[g.i] = moved;
	}

	function up(e: PointerEvent) {
		if (grab) {
			grab = null;
			svg?.releasePointerCapture(e.pointerId);
		}
	}

	const editBox = $derived(m.zoneEdit && f.rect(m.zoneEdit));
	const corners = $derived.by(() => {
		const z = m.zoneEdit;
		if (!z) return [];
		return [
			{ corner: 'x0y0', x: f.col(z.x0), y: f.row(z.y0) },
			{ corner: 'x1y0', x: f.col(z.x1), y: f.row(z.y0) },
			{ corner: 'x1y1', x: f.col(z.x1), y: f.row(z.y1) },
			{ corner: 'x0y1', x: f.col(z.x0), y: f.row(z.y1) }
		];
	});
	const newZone = $derived.by(() => {
		if (m.drawing?.kind !== 'zone' || m.clicks.length < 2) return null;
		const [a, b] = m.clicks;
		return { x: Math.min(a[0], b[0]), y: Math.min(a[1], b[1]), w: Math.abs(a[0] - b[0]), h: Math.abs(a[1] - b[1]), color: ZONE_LOOK[m.drawing.zone].color };
	});
	const clickable = $derived(m.drawing || m.zoneEdit ? '' : 'cursor-pointer');
	const label = 'pointer-events-none fill-foreground';
</script>

<div class="min-h-0 w-full flex-1" bind:clientWidth={wide} bind:clientHeight={high}>
	<svg
		bind:this={svg}
		data-testid="map-svg"
		viewBox="0 0 {map.width} {map.height}"
		preserveAspectRatio="xMidYMid meet"
		class="h-full w-full touch-none select-none {m.drawing ? 'cursor-crosshair' : ''}"
		style="image-rendering: pixelated;"
		onpointerdown={down}
		onpointermove={move}
		onpointerup={up}
		role="presentation"
	>
		<FloorPatterns u={f.perMeter} />
		<!-- the robot's grid is white floor and black walls: inverted, the floor is dark and the walls light, like the app;
		     what the robot doesn't know takes the page's own color behind the map -->
		<image href={map.imagePng} x="0" y="0" width={map.width} height={map.height} opacity="0.75" style="filter: invert(1) contrast(1.2) brightness(0.88);" />

		{#each m.rooms as r (r.id)}
			{@const picked = m.picked[r.id]}
			{@const gray = ROOM_GRAYS[r.colorType % ROOM_GRAYS.length]}
			{#if r.floor && FLOOR_PATTERN[r.floor]}
				<polygon points={f.points(r.geometry)} fill="url(#{FLOOR_PATTERN[r.floor]})" class="pointer-events-none" />
			{/if}
			<polygon
				points={f.points(r.geometry)}
				fill={picked ? PICKED_RED : gray}
				fill-opacity={picked ? 0.45 : 0.3}
				stroke={picked ? PICKED_RED : gray}
				stroke-width={picked ? 1.4 : 0.5}
				class="outline-none {clickable}"
				role="button"
				tabindex="-1"
				onclick={(e) => m.pick(r.id, e)}
				onkeydown={() => {}}
			/>
		{/each}

		{#each m.zones as z (z.id)}
			{@const color = ZONE_LOOK[z.kind].color}
			{#if z.kind === 'base'}
				{@const [x, y] = f.middle(z.geometry)}
				<circle cx={x} cy={y} r="2.2" fill={color} stroke="white" stroke-width="0.6" />
			{:else if m.zoneEdit?.id !== z.id}
				<polygon
					points={f.points(z.geometry)}
					fill={color}
					fill-opacity={m.picked[z.id] ? 0.5 : 0.25}
					stroke={color}
					stroke-width={m.picked[z.id] ? 1.2 : 0.6}
					stroke-dasharray={z.kind === 'no_go' ? '2 1.2' : ''}
					class="outline-none {clickable}"
					role="button"
					tabindex="-1"
					onclick={(e) => m.pick(z.id, e)}
					onkeydown={() => {}}
				/>
				{#if z.kind === 'no_go'}<polygon points={f.points(z.geometry)} fill="url(#nogo)" class="pointer-events-none" />{/if}
			{/if}
		{/each}

		<path d={m.path.drive} fill="none" stroke="white" stroke-opacity="0.28" stroke-width="0.3" stroke-linecap="round" class="pointer-events-none" />
		<path d={m.path.clean} fill="none" stroke="white" stroke-opacity="0.92" stroke-width="0.5" stroke-linecap="round" stroke-linejoin="round" class="pointer-events-none" />

		{#each m.areas as a, i (i)}
			{@const b = f.rect(a)}
			{@const active = m.activeArea === i}
			<rect x={b.x} y={b.y} width={b.w} height={b.h} fill={PICKED_RED} fill-opacity={active ? 0.3 : 0.18} stroke={PICKED_RED} stroke-width={active ? 0.7 : 0.9} class={m.areasLocked ? '' : 'cursor-move'} role="presentation" onpointerdown={(e) => areaDown(i, e)} />
			{#if active}
				{@const o = BUTTON_GAP}
				<rect x={b.x - o} y={b.y - o} width={b.w + 2 * o} height={b.h + 2 * o} fill="none" stroke="white" stroke-width="0.4" stroke-dasharray="2 1.4" class="pointer-events-none" />
				<text x={b.x + b.w / 2} y={b.y + b.h + o + 6} text-anchor="middle" class={label} style="font-size: {13 * px}px; paint-order: stroke; stroke: var(--background); stroke-width: {3 * px}px;">{Math.abs(a.x1 - a.x0).toFixed(2)}m x {Math.abs(a.y1 - a.y0).toFixed(2)}m</text>
				{#each [{ k: 'delete', x: b.x - o, y: b.y - o }, { k: 'done', x: b.x + b.w + o, y: b.y - o }, { k: 'move', x: b.x - o, y: b.y + b.h + o }, { k: 'resize', x: b.x + b.w + o, y: b.y + b.h + o }] as button (button.k)}
					<g transform="translate({button.x} {button.y})" class="cursor-pointer" role="presentation" onpointerdown={(e) => areaButton(i, button.k, e)}>
						<circle r="2.8" fill="white" />
						<g stroke="#121212" stroke-width="0.45" stroke-linecap="round" fill="none">
							{#if button.k === 'delete'}<path d="M-1.1 -1.1L1.1 1.1M-1.1 1.1L1.1 -1.1" />
							{:else if button.k === 'done'}<path d="M-1.2 0L-0.35 0.9L1.3 -0.9" />
							{:else if button.k === 'move'}<path d="M-1.5 0H1.5M0 -1.5V1.5M-1.5 0L-0.9 -0.5M-1.5 0L-0.9 0.5M1.5 0L0.9 -0.5M1.5 0L0.9 0.5M0 -1.5L-0.5 -0.9M0 -1.5L0.5 -0.9M0 1.5L-0.5 0.9M0 1.5L0.5 0.9" />
							{:else}<path d="M-1.3 -0.3V-1.3H-0.3M1.3 0.3V1.3H0.3" />{/if}
						</g>
					</g>
				{/each}
			{/if}
		{/each}

		{#each m.rooms as r (r.id + '-l')}
			{@const [x, y] = f.middle(r.geometry)}
			<text {x} {y} text-anchor="middle" class={label} style="font-size: {15 * px}px; font-weight: 500; paint-order: stroke; stroke: var(--background); stroke-width: {4 * px}px;">{r.name}</text>
		{/each}

		{#if editBox && m.zoneEdit}
			{@const color = ZONE_LOOK[m.zoneEdit.kind].color}
			<rect x={editBox.x} y={editBox.y} width={editBox.w} height={editBox.h} fill={color} fill-opacity="0.4" stroke={color} stroke-width="1.2" class="cursor-move" role="presentation" onpointerdown={(e) => hold(e, { what: 'zone', how: 'move', from: meters(e), was: { ...m.zoneEdit! } })} />
			{#each corners as c (c.corner)}
				<circle cx={c.x} cy={c.y} r="2.4" fill="white" stroke={color} stroke-width="1" class="cursor-pointer" role="presentation" onpointerdown={(e) => hold(e, { what: 'zone', how: 'corner', corner: c.corner })} />
			{/each}
		{/if}

		{#if m.drawing?.kind === 'split' && m.clicks.length === 2}
			{@const [a, b] = m.clicks}
			<line x1={a[0]} y1={a[1]} x2={b[0]} y2={b[1]} stroke="white" stroke-width="1.2" stroke-dasharray="2 1.5" />
		{/if}
		{#if newZone}
			<rect x={newZone.x} y={newZone.y} width={newZone.w} height={newZone.h} fill={newZone.color} fill-opacity="0.35" stroke={newZone.color} stroke-width="1" />
		{/if}
		{#each m.clicks as p, i (i)}
			<circle cx={p[0]} cy={p[1]} r="1.4" fill="white" />
		{/each}
	</svg>
</div>
