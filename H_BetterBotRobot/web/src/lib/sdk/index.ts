import { base } from '$app/paths';
import * as client from './client';

// The page and its API come from the same place: the robot, or a relay that serves its copy under a base path.
client.defaults.baseUrl = base;

// These answer 401 to the caller that asked (a wrong password, or "not signed in" when that is the question), so
// they don't end the session.
const ANSWERS_ITS_OWN_401 = ['/api/session/start', '/api/home/password/first', '/api/robot', '/api/session'];

let sessionEnded: (() => void) | undefined;

/** Runs when the robot turns a request away with 401: the session is over. */
export function onSessionEnded(handler: () => void) {
	sessionEnded = handler;
}

// the route only: with a relay's base path in front and no query; compared by its end, since /api/robot is also the start of
// /api/robot/dock, whose 401 does end the session
const routeOf = (input: RequestInfo | URL) =>
	new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, location.href).pathname;

// The session is an HttpOnly cookie: nothing to attach, and nothing a script on the page could read.
client.defaults.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
	const answer = await fetch(input, { ...init, credentials: 'same-origin' });
	if (answer.status === 401) {
		// A relay with its own sign-in in front of the robot marks its 401 (the robot never does): a reload lands on
		// the relay's form, the only one that can let this browser in.
		if (answer.headers.get('X-HWorks-Gate')) window.location.assign(`${base}/`);
		else if (!ANSWERS_ITS_OWN_401.some((path) => routeOf(input).endsWith(path))) sessionEnded?.();
	}
	return answer;
};

/** What went wrong in the robot's own words, else the fallback. A request that got no answer at all says so. */
export function errorText(error: unknown, fallback = 'Something went wrong. Please try again.'): string {
	if (error instanceof TypeError) return "The robot didn't answer. Check the connection and try again.";
	const said = (error as { data?: { detail?: string; title?: string; error?: string } })?.data;
	return said?.detail ?? said?.title ?? said?.error ?? fallback;
}

export * from './client';
