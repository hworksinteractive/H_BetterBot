<svelte:options namespace="svg" />

<script lang="ts">
	// Floor textures in real sizes (planks 20 cm x 1.2 m, tiles 60 cm, tatami 90 x 180 cm) and the no-go stripes, 25 cm
	// apart like the phone app's. u = map pixels per meter.
	let { u }: { u: number } = $props();
	const line = { stroke: 'white', 'stroke-opacity': '0.16', 'stroke-width': '0.35', fill: 'none' };
</script>

<defs>
	<pattern id="pl-h" patternUnits="userSpaceOnUse" width={1.2 * u} height={0.4 * u}>
		<path {...line} d={`M0 0H${1.2 * u}M0 ${0.2 * u}H${1.2 * u}M0 0V${0.2 * u}M${0.6 * u} ${0.2 * u}V${0.4 * u}`} />
	</pattern>
	<pattern id="pl-v" patternUnits="userSpaceOnUse" width={0.4 * u} height={1.2 * u}>
		<path {...line} d={`M0 0V${1.2 * u}M${0.2 * u} 0V${1.2 * u}M0 0H${0.2 * u}M${0.2 * u} ${0.6 * u}H${0.4 * u}`} />
	</pattern>
	<pattern id="tile" patternUnits="userSpaceOnUse" width={0.85 * u} height={0.85 * u}>
		<path {...line} d={`M0 0L${0.85 * u} ${0.85 * u}M0 ${0.85 * u}L${0.85 * u} 0`} />
	</pattern>
	<pattern id="tatami" patternUnits="userSpaceOnUse" width={0.9 * u} height={1.8 * u}>
		<rect width={0.9 * u} height={1.8 * u} {...line} />
	</pattern>
	<pattern id="nogo" patternUnits="userSpaceOnUse" width={0.25 * u} height={0.25 * u} patternTransform="rotate(45)">
		<line x1="0" y1="0" x2="0" y2={0.25 * u} stroke="#e6e6e6" stroke-opacity="0.7" stroke-width="0.5" />
	</pattern>
</defs>
