import type { Water, WaterLevel } from '$lib/sdk';
import type { IconName } from '$lib/kit/icons';
import { seconds } from './format';

// The robot's pump gives the mop a squirt, then pauses. Low and Medium are SwitchBot's; once the extra levels are
// installed High and Very high are our tuning and Custom is the user's own.

export type Choice = { value: string; label: string; icon?: IconName };

/** The levels a robot without the extra levels knows. */
export const STOCK_LEVELS: Choice[] = [
	{ value: '1', label: 'Low', icon: 'water-1' },
	{ value: '2', label: 'Medium', icon: 'water-2' },
	{ value: '3', label: 'High', icon: 'water-3' }
];

/** Starting points for Custom. */
export const CUSTOM_PRESETS = [
	{ name: 'Light', on: 200, off: 10000 },
	{ name: 'Wet', on: 200, off: 8000 },
	{ name: 'Extra wet', on: 200, off: 6000 },
	{ name: 'Long squirts', on: 500, off: 10000 }
];

const DROPS: IconName[] = ['water-1', 'water-2', 'water-3', 'water-4', 'water-5'];

/** The robot's levels, each with as many drops as its number; the user's own Custom level has its own icon. */
export function levelChoices(water: Water | null): Choice[] {
	const levels = water?.levels ?? [];
	if (!levels.length) return STOCK_LEVELS;
	return levels.map((w) => ({
		value: String(w.level),
		label: w.label,
		icon: water?.tuned && w.level === water.custom.level ? 'water-custom' : DROPS[Math.min(Math.max(w.level, 1), 5) - 1]
	}));
}

/**
 * Minutes of mopping one full tank lasts, from the robot's water model. A squirt costs about the same water however
 * short it is, so the pause counts most.
 */
export function tankMinutes(water: Water | null, on: number, off: number): number {
	if (!water || on + off <= 0) return 0;
	const c = water.custom;
	const perMinute = (60000 / (on + off)) * (c.squirtUnits + (c.openUnitsPerSecond * on) / 1000);
	return perMinute > 0 ? c.tankUnits / perMinute : 0;
}

/** How wet a full tank lasting this many minutes feels. */
export function wetness(tank: number): string {
	if (tank >= 20) return 'Damp';
	if (tank >= 10) return 'Wet';
	return tank >= 8 ? 'Very wet' : 'Extra wet';
}

/** One level in words for the mode's info dialog. */
export function levelText(water: Water | null, w: WaterLevel): string {
	const tuned = !!water?.tuned;
	const custom = tuned && w.level === water?.custom.level;
	const timed = !!(w.onMs && w.offMs);
	let who = "The robot's own setting";
	if (w.level === 1 || w.level === 2) who = `The SwitchBot app's ${w.level === 1 ? 'one drop' : 'two drops'}`;
	else if (custom) who = 'Your own setting';
	else if (tuned && w.level === 3) who = "Our tuning, wetter than the robot's own High";
	else if (tuned && w.level === 4) who = 'Curated by us, our pick for mopping';
	// the robot's own High pauses longer than its Low; the extra levels put that right
	const low = water?.levels?.find((l) => l.level === 1);
	let more = '';
	if (custom) more = ' Pick it, then press Change to set the squirt and the pause, within limits that keep the floor safe.';
	else if (!tuned && w.level === 3 && w.offMs && low?.offMs && low.offMs < w.offMs) more = ' That is less water than Low until you unlock more levels.';
	else if (tuned && w.level === 4) more = ' Plenty of water for a really clean floor, and the trips back to refill stay reasonable.';
	if (!timed) return `${who}.${more}`;
	const tank = Math.round(tankMinutes(water, w.onMs, w.offMs));
	return `${who}: a ${seconds(w.onMs)} squirt every ${seconds(w.offMs)}.${more} A full tank lasts about ${tank} min.`;
}
