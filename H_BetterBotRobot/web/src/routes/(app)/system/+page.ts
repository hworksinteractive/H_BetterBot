import { redirect } from '@sveltejs/kit';
import { base } from '$app/paths';
import type { PageLoad } from './$types';

// The System page changes how the robot is reached (SSH, cloud, MQTT, password): home network only, so a relay's own copy has none.
export const load: PageLoad = () => {
	if (base) redirect(302, `${base}/`);
};
