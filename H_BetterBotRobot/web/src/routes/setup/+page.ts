import { requireNoPassword } from '$lib/state/session.svelte';
import type { PageLoad } from './$types';

export const load: PageLoad = () => requireNoPassword();
