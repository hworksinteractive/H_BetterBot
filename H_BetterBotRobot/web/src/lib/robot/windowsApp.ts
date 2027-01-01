// The Windows app shows these pages under its own window bar. To have one bar instead of two, it puts the page links
// and Sign out into that bar and this page leaves its own out. The other way round, this page can say a few fixed words
// to the app, for the update buttons on the System page.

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

/** "updates" asks for the news; the others press a button of the app. */
export const tellApp = (word: 'updates' | 'updates.check' | 'updates.install' | 'updates.robot') => webView()?.postMessage(word);

/** Calls back with every news about updates. An app from before 1.7.1 never answers. Returns how to stop. */
export function onAppUpdates(show: (news: AppUpdates) => void) {
	const app = inWindowsApp ? webView() : undefined;
	if (!app) return () => {};
	const hear = (e: Event) => {
		const news = (e as MessageEvent).data?.updates;
		if (news) show(news);
	};
	app.addEventListener('message', hear);
	tellApp('updates');
	return () => app.removeEventListener('message', hear);
}
