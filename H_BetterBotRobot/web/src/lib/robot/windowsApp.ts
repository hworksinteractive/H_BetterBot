// The Windows app shows these pages under its own window bar. To have one bar instead of two, it puts the page links
// and Sign out into that bar and this page leaves its own out. The app only asks and calls; nothing here can reach it.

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
