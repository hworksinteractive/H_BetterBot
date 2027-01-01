<script lang="ts">
	import '../app.css';
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { page } from '$app/state';
	import Question from '$lib/components/Question.svelte';
	import { Toaster } from '$lib/kit';
	import { inWindowsApp } from '$lib/robot/windowsApp';
	import { onSessionEnded } from '$lib/sdk';
	import { session } from '$lib/state/session.svelte';

	let { children } = $props();

	// Any request the robot turns away ends the session, not only the page's first one. The Windows app signs in again
	// by itself and loads the page anew, so in its window the sign-in waits for that and only shows when it doesn't come.
	let leaving = false;
	onSessionEnded(async () => {
		if (leaving) return;
		leaving = true;
		const again = inWindowsApp && (await session.backWithin(4000));
		leaving = false;
		if (again) return;
		session.signOut();
		const here = page.url.pathname;
		if (here !== `${base}/login` && here !== `${base}/setup`) goto(`${base}/login`);
	});
</script>

<Toaster richColors position="top-center" />
<Question />

{@render children()}
