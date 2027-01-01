import { goto } from '$app/navigation';
import { base } from '$app/paths';
import { redirect } from '@sveltejs/kit';
import * as api from '$lib/sdk';

// Whether this browser is signed in. The session cookie is HttpOnly, so the page can only ask the robot; and the robot
// signs sessions with a key it holds in memory, so a cookie from before a robot restart no longer counts.
class Session {
	signedIn = $state(false);
	#known = false;

	async check(): Promise<boolean> {
		if (!this.#known) {
			this.#known = true;
			this.signedIn = await api.getSession().then(
				() => true,
				() => false
			);
		}
		return this.signedIn;
	}

	/** Waits, then says whether somebody else signed this browser in again. */
	async backWithin(ms: number): Promise<boolean> {
		await new Promise((later) => setTimeout(later, ms));
		return api.getSession().then(
			() => true,
			() => false
		);
	}

	/** A robot fresh from the install has no password yet. */
	async needsPassword(): Promise<boolean> {
		try {
			return (await api.getRobot()).needsPassword ?? false;
		} catch {
			return false;
		}
	}

	async signIn(password: string) {
		await api.signIn({ password });
		this.#set(true);
	}

	async setPassword(password: string) {
		await api.setFirstPassword({ password });
		this.#set(true);
	}

	// Only the robot can clear an HttpOnly cookie.
	async signOut() {
		try {
			await api.signOut();
		} finally {
			this.#set(false);
		}
	}

	#set(signedIn: boolean) {
		this.signedIn = signedIn;
		this.#known = true;
	}
}

export const session = new Session();

// The routes' load guards.

export async function requireSignedIn() {
	if (await session.needsPassword()) redirect(302, `${base}/setup`);
	if (!(await session.check())) redirect(302, `${base}/login`);
}

export async function requireSignedOut() {
	if (await session.check()) redirect(302, `${base}/`);
}

export async function requireNoPassword() {
	if (!(await session.needsPassword())) redirect(302, `${base}/login`);
}

/** Signs out and goes to the sign-in page, after the robot cleared the cookie (else the session would live on). */
export async function signOutAndLeave() {
	await session.signOut();
	await goto(`${base}/login`);
}
