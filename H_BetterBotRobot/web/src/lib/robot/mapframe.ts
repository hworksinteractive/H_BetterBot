import type { Map, HistoryRun } from '$lib/sdk';
import { runDay } from './format';

// The map picture is a grid of map pixels with row 0 at the top; the robot works in meters with y going up. The frame
// turns one into the other. Shapes come from the robot as flat lists: x0, y0, x1, y1, ...

export type Box = { x0: number; y0: number; x1: number; y1: number };

export class MapFrame {
	constructor(private map: Map) {}

	/** Map pixels per meter. */
	get perMeter() {
		return 1 / this.map.resolution;
	}
	col(x: number) {
		return (x - this.map.originX) / this.map.resolution;
	}
	row(y: number) {
		return this.map.height - (y - this.map.originY) / this.map.resolution;
	}
	x(col: number) {
		return this.map.originX + col * this.map.resolution;
	}
	y(row: number) {
		return this.map.originY + (this.map.height - row) * this.map.resolution;
	}

	/** A shape as the points attribute of an SVG polygon. */
	points(shape: number[] | null): string {
		const flat = shape ?? [];
		const out: string[] = [];
		for (let i = 0; i + 1 < flat.length; i += 2) out.push(`${this.col(flat[i]).toFixed(2)},${this.row(flat[i + 1]).toFixed(2)}`);
		return out.join(' ');
	}

	/** The middle of a shape's corners, in map pixels. */
	middle(shape: number[] | null): [number, number] {
		const flat = shape ?? [];
		let sx = 0;
		let sy = 0;
		const n = Math.floor(flat.length / 2);
		for (let i = 0; i < n; i++) {
			sx += this.col(flat[2 * i]);
			sy += this.row(flat[2 * i + 1]);
		}
		return n ? [sx / n, sy / n] : [0, 0];
	}

	/** A box in meters as a rectangle in map pixels. */
	rect(b: Box) {
		const x = this.col(Math.min(b.x0, b.x1));
		const y = this.row(Math.max(b.y0, b.y1));
		return { x, y, w: this.col(Math.max(b.x0, b.x1)) - x, h: this.row(Math.min(b.y0, b.y1)) - y };
	}

	/**
	 * A driven path as two SVG paths: the cleaning strokes (actions 1 = edge lap, 2 = lines) and the driving between
	 * them. A segment counts as cleaning when both its ends do.
	 */
	path(points: number[] | null | undefined, actions: number[] | null | undefined) {
		const p = points ?? [];
		const a = actions ?? [];
		const cleaning = (i: number) => a[i] === 1 || a[i] === 2;
		let clean = '';
		let drive = '';
		for (let i = 1; i < p.length / 2; i++) {
			const step = `M${this.col(p[2 * i - 2]).toFixed(2)} ${this.row(p[2 * i - 1]).toFixed(2)}L${this.col(p[2 * i]).toFixed(2)} ${this.row(p[2 * i + 1]).toFixed(2)}`;
			if (cleaning(i) && cleaning(i - 1)) clean += step;
			else drive += step;
		}
		return { clean, drive };
	}
}

/** A box as the robot's shape list, corners counterclockwise from the lowest x and y. */
export function boxShape(b: Box): number[] {
	const left = Math.min(b.x0, b.x1);
	const right = Math.max(b.x0, b.x1);
	const low = Math.min(b.y0, b.y1);
	const high = Math.max(b.y0, b.y1);
	return [left, low, right, low, right, high, left, high];
}

/** The box around a shape. */
export function boxAround(shape: number[] | null): Box {
	const flat = shape ?? [];
	const xs = flat.filter((_, i) => i % 2 === 0);
	const ys = flat.filter((_, i) => i % 2 === 1);
	return { x0: Math.min(...xs), y0: Math.min(...ys), x1: Math.max(...xs), y1: Math.max(...ys) };
}

/** The history's runs grouped by the day they started, newest first as the robot lists them. */
export function runsByDay(runs: HistoryRun[]): { day: string; runs: HistoryRun[] }[] {
	const days: { day: string; runs: HistoryRun[] }[] = [];
	for (const run of runs) {
		const day = runDay(run.started);
		if (days.at(-1)?.day !== day) days.push({ day, runs: [] });
		days.at(-1)!.runs.push(run);
	}
	return days;
}
