import type { PassesProgress, HistoryRun } from '$lib/sdk';
import type { Choice } from './water';

export const CLEAN_TYPES: Choice[] = [
	{ value: 'sweep', label: 'Vacuum', icon: 'mode-vacuum' },
	{ value: 'mop', label: 'Mop', icon: 'mode-mop' },
	{ value: 'sweep_mop', label: 'Vac and mop', icon: 'mode-vac-and-mop' },
	{ value: 'first_sweep_then_mop', label: 'Vac then mop', icon: 'mode-vac-then-mop' }
];

export const SUCTION: Choice[] = [
	{ value: '1', label: 'Quiet', icon: 'suction-1' },
	{ value: '2', label: 'Standard', icon: 'suction-2' },
	{ value: '3', label: 'Strong', icon: 'suction-3' },
	{ value: '4', label: 'Max', icon: 'suction-4' }
];

/** Once, Twice, then "3 passes" up to max. */
export function passChoices(max: number): Choice[] {
	const icons = ['passes-3', 'passes-4', 'passes-5'] as const;
	const more = Array.from({ length: max - 2 }, (_, i): Choice => ({ value: String(i + 3), label: `${i + 3} passes`, icon: icons[Math.min(i, 2)] }));
	return [{ value: '1', label: 'Once', icon: 'passes-1' }, { value: '2', label: 'Twice', icon: 'passes-2' }, ...more];
}

const WATER_NAMES = ['', 'Low', 'Medium', 'High', 'Very high', 'Custom'];

/** A run of the history in words: "Vac and mop · High". */
export function runTitle(mode: HistoryRun['mode'] | undefined): string {
	if (!mode) return 'Cleaning run';
	const what = CLEAN_TYPES.find((t) => t.value === mode.type)?.label ?? mode.type;
	if (mode.type === 'sweep') return what;
	return `${what} · ${WATER_NAMES[mode.water] ?? `Water ${mode.water}`}`;
}

/**
 * A clean of 3 passes or more in words: the run going on, or what the next one waits for. The phone app says the
 * same.
 */
export function passesStatus(p: PassesProgress): { title: string; detail: string } {
	if (p.running > 0) {
		const title = p.running === 1 ? `Pass ${p.done + 1} of ${p.total}` : `Passes ${p.done + 1} and ${p.done + 2} of ${p.total}`;
		// "charge": this run got the battery low; the robot carries on by itself once it charged
		const detail = p.waiting === 'charge' ? 'The battery got low: the robot charges at its dock, then carries on.' : 'Back on the dock, the robot washes its mop and goes again.';
		return { title, detail };
	}
	const waitsFor: Record<string, string> = {
		dock: 'The next starts once the robot is back on its dock.',
		wash: 'The next starts after the mop wash.',
		battery: `The next starts when the battery reaches ${p.needBattery ?? 40}%.`,
		start: 'The next starts in a moment.'
	};
	return { title: `${p.done} of ${p.total} passes done`, detail: waitsFor[p.waiting ?? 'wash'] ?? waitsFor.wash };
}
