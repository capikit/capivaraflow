// Confirmations and short text questions, asked with the app's own dialogs
// (AskDialogs.svelte, mounted once in the app layout) instead of the
// browser's confirm() and prompt().

type Confirm = { kind: 'confirm'; title: string; body?: string; action: string; alt?: string; destructive: boolean; resolve: (ok: boolean | 'alt') => void };
type Prompt = { kind: 'prompt'; title: string; body?: string; label: string; value: string; action: string; optional?: boolean; max?: number; resolve: (v: string | null) => void };

export const asking = $state<{ current: Confirm | Prompt | null }>({ current: null });

export function confirmAction(opts: { title: string; body?: string; action: string; destructive?: boolean }): Promise<boolean> {
	asking.current?.resolve(null as never);
	return new Promise((resolve) => {
		asking.current = { kind: 'confirm', destructive: false, ...opts, resolve: (ok) => resolve(ok === true) };
	});
}

/** A confirmation with a second way out (alt), such as "leave without saving". */
export function chooseAction(opts: { title: string; body?: string; action: string; alt: string }): Promise<boolean | 'alt'> {
	asking.current?.resolve(null as never);
	return new Promise((resolve) => {
		asking.current = { kind: 'confirm', destructive: false, ...opts, resolve };
	});
}

/** Asks for a short text (max: its longest); with optional, an empty answer resolves to ''. */
export function askText(opts: { title: string; body?: string; label: string; value?: string; action: string; optional?: boolean; max?: number }): Promise<string | null> {
	asking.current?.resolve(null as never);
	return new Promise((resolve) => {
		asking.current = { kind: 'prompt', value: '', ...opts, resolve };
	});
}
