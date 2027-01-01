import { requireSignedIn } from '$lib/state/session.svelte';
import type { LayoutLoad } from './$types';

export const load: LayoutLoad = () => requireSignedIn();
