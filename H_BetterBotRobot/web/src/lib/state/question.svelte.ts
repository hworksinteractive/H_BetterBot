type Question = { title: string; text: string; yes: string };

/** The question on the page now (Question.svelte shows it), null when there is none. */
export const question = $state<{ now: Question | null }>({ now: null });

let answered: ((yes: boolean) => void) | null = null;

/** Asks before something that is not easily undone; closing the question means no. */
export function ask(q: Question): Promise<boolean> {
	answer(false);
	question.now = q;
	return new Promise((done) => (answered = done));
}

export function answer(yes: boolean) {
	question.now = null;
	answered?.(yes);
	answered = null;
}
