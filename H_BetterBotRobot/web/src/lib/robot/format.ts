// How the page writes times and lengths. The phone app writes them the same way.

/** A pump time: "6 s", "1.5 s", "0.25 s". */
export function seconds(ms: number): string {
	if (ms % 1000 === 0) return `${ms / 1000} s`;
	return `${(ms / 1000).toFixed(ms % 100 === 0 ? 1 : 2)} s`;
}

/** How long a run took: "45 s", "12 min", "1 h 5 min". */
export function duration(s: number): string {
	if (s < 60) return `${s} s`;
	if (s < 3600) return `${Math.floor(s / 60)} min`;
	return `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`;
}

/** A time of day, 24 hours everywhere (milliseconds since 1970). */
export function runClock(ms: number): string {
	return new Date(ms).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
}

/** The local time of a moment the robot reports as text; "" for none. */
export function timeOf(iso?: string): string {
	return iso ? runClock(Date.parse(iso)) : '';
}

/** The day a run belongs to in the history list: "Thu, 31.12". */
export function runDay(ms: number): string {
	return new Date(ms).toLocaleDateString([], { weekday: 'short', day: '2-digit', month: '2-digit' });
}

/** A name of the robot's in the page's own style: "Auto-Empty Dust" becomes "Auto-empty dust", "AI" stays. */
export function sentenceCase(name: string): string {
	return name
		.split(' ')
		.map((word, i) => (word === word.toUpperCase() ? word : i === 0 ? word[0] + word.slice(1).toLowerCase() : word.toLowerCase()))
		.join(' ');
}
