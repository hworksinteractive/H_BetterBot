import { base } from '$app/paths';
import { redirect } from '@sveltejs/kit';
import { requireSignedOut, session } from '$lib/state/session.svelte';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	if (await session.needsPassword()) redirect(302, `${base}/setup`);
	await requireSignedOut();
};
