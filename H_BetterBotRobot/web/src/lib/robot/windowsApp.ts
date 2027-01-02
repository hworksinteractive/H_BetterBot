// The Windows app shows these pages under its own window bar. To have one bar instead of two, it puts the page links
// and Sign out into that bar and this page leaves its own out. The other way round, this page can say a few fixed words
// to the app, for the update buttons on the System page and for the microphone.

import type { Listener } from './microphone';

export interface WindowBar {
	pages: { path: string; name: string; icon: string }[];
	/** The path of the page that is open now. */
	current: () => string | undefined;
	open: (path: string) => void;
	signOut: () => void;
	/** Shows a short line on the page, like how to leave full screen. */
	tell: (text: string) => void;
}

declare global {
	interface Window {
		hbbBar?: WindowBar;
	}
}

export const inWindowsApp = navigator.userAgent.includes('H_BetterBotWindows/');
document.documentElement.classList.toggle('windows-app', inWindowsApp);

/** Hands the bar's content to the app; it looks again whenever the page's title changes. Returns how to take it back. */
export function offerBar(bar: WindowBar) {
	window.hbbBar = bar;
	return () => delete window.hbbBar;
}

/** Where the app's version and the robot's stand, as the app tells it. */
export interface AppUpdates {
	checking: boolean;
	message?: string | null;
	lastChecked?: string | null;
	app: { version: string; available?: string | null; installing: boolean };
	robot: { version?: string | null; available?: string | null; locked?: string | null; updating: boolean };
}

interface WebView extends EventTarget {
	postMessage: (word: string) => void;
}
const webView = () => (window as { chrome?: { webview?: WebView } }).chrome?.webview;

type Word = 'updates' | 'updates.check' | 'updates.install' | 'updates.robot' | 'microphones' | 'microphone.on' | 'microphone.off' | `microphone.use ${string}`;

/** "updates" and "microphones" ask for the news; the others press a button of the app or switch its microphone. */
export const tellApp = (word: Word) => webView()?.postMessage(word);

// asks the app for its news about something and calls back with each; returns how to stop
function follow<News>(what: 'updates' | 'microphones', show: (news: News) => void) {
	const app = inWindowsApp ? webView() : undefined;
	if (!app) return () => {};
	const hear = (e: Event) => {
		const news = (e as MessageEvent).data?.[what];
		if (news) show(news);
	};
	app.addEventListener('message', hear);
	tellApp(what);
	return () => app.removeEventListener('message', hear);
}

/** Calls back with every news about updates. An app from before 1.7.1 never answers. Returns how to stop. */
export const onAppUpdates = (show: (news: AppUpdates) => void) => follow('updates', show);

/** The PC's microphones and the id of the one Talk uses; "" = the one Windows uses for calls. */
export interface Microphones {
	chosen: string;
	all: { id: string; name: string }[];
}

/** The same for the microphones. */
export const onMicrophones = (show: (news: Microphones) => void) => follow('microphones', show);

// an app from before 1.7.2 never answers
const APP_ANSWERS_MS = 4000;

/** The PC's microphone through the app: the robot's page has no https at home, and no browser gives it the microphone then. */
export function appMicrophone({ opening, hear, lost }: Listener): Promise<void> {
	const app = webView();
	return new Promise((opened, failed) => {
		let open = false;
		const close = () => {
			clearTimeout(tooOld);
			app?.removeEventListener('message', listen);
			tellApp('microphone.off');
		};
		const fail = (why: string) => {
			close();
			if (open) lost(why);
			else failed(new Error(why));
		};
		const listen = (e: Event) => {
			const { sound, noMicrophone } = (e as MessageEvent).data ?? {};
			if (noMicrophone) return fail(noMicrophone);
			if (typeof sound !== 'string') return;
			if (!open) {
				open = true;
				clearTimeout(tooOld);
				opened();
			}
			hear(Uint8Array.from(atob(sound), (c) => c.charCodeAt(0)).buffer);
		};
		const tooOld = setTimeout(() => fail('Update H Better Bot on this PC to talk through the robot.'), APP_ANSWERS_MS);
		app?.addEventListener('message', listen);
		opening(close);
		tellApp('microphone.on');
	});
}
