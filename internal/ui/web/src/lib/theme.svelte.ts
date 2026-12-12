import { setTheme as setModeTheme, theme as modeTheme } from 'mode-watcher';

/**
 * Visual themes: palette families, each with light and dark variants.
 * mode-watcher stores the choice ("llmflow.theme") and sets data-theme on
 * <html> before the first paint; the light/dark mode is chosen separately.
 */
export const themes = [
	{ id: 'porcelain', swatch: ['#F5F6F8', '#3550E6', '#14171F'] },
	{ id: 'indigo', swatch: ['#0E1222', '#22D3EE', '#E8EAF6'] },
	{ id: 'paper', swatch: ['#F7F6F2', '#4F7A28', '#1F1D1A'] }
] as const;

export type ThemeId = (typeof themes)[number]['id'];

export const theme = {
	get current(): ThemeId {
		const t = modeTheme.current;
		return themes.some((x) => x.id === t) ? (t as ThemeId) : 'porcelain';
	}
};

export function setTheme(id: ThemeId) {
	setModeTheme(id);
}
