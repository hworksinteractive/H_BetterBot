import { base } from '$app/paths';

/** A WebSocket to the robot, as safe as the page itself. */
export function openLine(path: string) {
	const url = new URL(`${base}${path}`, location.href);
	url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
	return new WebSocket(url);
}
