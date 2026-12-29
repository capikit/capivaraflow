import type { AppDevice, AppStyle, AppTheme } from '#lib/types.js';
import { ownHref } from './mount.js';

// Turns an app's theme and the style of a section or block into CSS. The
// server only lets hex colours and plain addresses through, so the values can
// go into a style attribute as they are.

const FONTS: Record<string, string> = {
	serif: "Georgia, 'Iowan Old Style', 'Palatino Linotype', 'Times New Roman', serif",
	rounded: "ui-rounded, 'Nunito', 'Hiragino Maru Gothic ProN', 'Arial Rounded MT Bold', system-ui, sans-serif",
	mono: "'JetBrains Mono Variable', ui-monospace, monospace"
};
export const FONT_CHOICES = ['', 'sans', 'serif', 'rounded', 'mono'];

/** Black or white, whichever reads better on a hex colour. */
export function contrast(hex: string): string {
	let h = hex.replace('#', '');
	if (h.length <= 4) h = [...h].map((c) => c + c).join('');
	const [r, g, b] = [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
	return 0.2126 * r + 0.7152 * g + 0.0722 * b > 0.4 ? '#0f1626' : '#ffffff';
}

/** Variables that restate text and line colours from --foreground and --background. */
const derived = [
	'--muted-foreground: color-mix(in oklch, var(--foreground) 62%, var(--background))',
	'--muted: color-mix(in oklch, var(--foreground) 7%, var(--background))',
	'--secondary: color-mix(in oklch, var(--foreground) 10%, var(--background))',
	'--accent: color-mix(in oklch, var(--foreground) 10%, var(--background))',
	'--border: color-mix(in oklch, var(--foreground) 16%, var(--background))',
	'--input: color-mix(in oklch, var(--foreground) 26%, var(--background))'
];

export function themeStyle(th: AppTheme | undefined): string {
	if (!th) return '';
	const css: string[] = [];
	if (th.accent) css.push(`--primary: ${th.accent}`, `--ring: ${th.accent}`, `--primary-foreground: ${contrast(th.accent)}`, `--chart-1: ${th.accent}`);
	if (th.background) css.push(`--background: ${th.background}`);
	if (th.text) css.push(`--foreground: ${th.text}`);
	if (th.surface) css.push(`--card: ${th.surface}`, `--popover: ${th.surface}`);
	else if (th.background) css.push('--card: color-mix(in oklch, var(--foreground) 4%, var(--background))', '--popover: var(--card)');
	if (th.background || th.text) css.push(...derived);
	if (th.font && FONTS[th.font]) css.push(`--font-ui: ${FONTS[th.font]}`);
	if (th.headingFont && th.headingFont !== 'sans' && FONTS[th.headingFont]) css.push(`--font-head: ${FONTS[th.headingFont]}`);
	else if (th.headingFont === 'sans') css.push("--font-head: 'IBM Plex Sans Variable'");
	if (th.radius !== undefined && th.radius !== null) css.push(`--radius: ${th.radius}px`, `--radius-panel: ${Math.round(th.radius * 1.6)}px`);
	return css.join('; ');
}

/** The class that forces a colour scheme on the app, if its theme asks for one. */
export const themeClass = (th: AppTheme | undefined) => (th?.mode === 'dark' ? 'dark' : th?.mode === 'light' ? 'light' : '');

const SHADOW: Record<string, string> = {
	sm: '0 1px 2px rgb(0 0 0 / 8%), 0 1px 1px rgb(0 0 0 / 5%)',
	md: '0 4px 12px rgb(0 0 0 / 10%), 0 1px 3px rgb(0 0 0 / 7%)',
	lg: '0 14px 36px rgb(0 0 0 / 16%), 0 3px 8px rgb(0 0 0 / 8%)'
};

/** Colours, picture, corners, border and shadow shared by sections and blocks. */
function surface(st: AppStyle): string[] {
	const css: string[] = [];
	if (st.image) {
		const dim = st.overlay ? `linear-gradient(rgb(0 0 0 / ${st.overlay}%), rgb(0 0 0 / ${st.overlay}%)), ` : '';
		css.push(`background-image: ${dim}url("${ownHref(st.image)}")`, 'background-size: cover', 'background-position: center');
	}
	if (st.background) css.push(`background-color: ${st.background}`);
	if (st.color) css.push(`color: ${st.color}`, `--foreground: ${st.color}`, `--card-foreground: ${st.color}`, `--muted-foreground: color-mix(in oklch, ${st.color} 72%, transparent)`);
	if (st.radius !== undefined && st.radius !== null) css.push(`border-radius: ${st.radius}px`);
	if (st.border) css.push(`border: 1px solid ${st.border}`);
	if (st.shadow && SHADOW[st.shadow]) css.push(`box-shadow: ${SHADOW[st.shadow]}`);
	if (st.align) css.push(`text-align: ${st.align}`);
	return css;
}

const VALIGN: Record<string, string> = { top: 'flex-start', middle: 'center', bottom: 'flex-end' };

export function sectionStyle(st: AppStyle | undefined): string {
	if (!st) return '';
	const css = surface(st);
	if (st.padding !== undefined && st.padding !== null) css.push(`padding-block: ${st.padding}px`);
	// A section with a height of its own is a column, so its content can sit
	// at the top, the middle or the bottom of it.
	if (st.minHeight) css.push(`min-height: ${st.minHeight}px`, 'display: flex', 'flex-direction: column', `justify-content: ${VALIGN[st.valign ?? ''] ?? 'flex-start'}`);
	return css.join('; ');
}

/** Whether the block draws its own box (so the card a block usually has steps back). */
export const boxed = (st: AppStyle | undefined) => !!st && !!(st.background || st.border || st.image || st.shadow);

export function blockStyle(st: AppStyle | undefined): string {
	if (!st) return '';
	const css = surface(st);
	if (st.padding !== undefined && st.padding !== null) css.push(`padding: ${st.padding}px`);
	else if (boxed(st) && st.frame !== 'card') css.push('padding: 16px');
	return css.join('; ');
}

export const hiddenOn = (st: AppStyle | undefined, device: AppDevice) => !!st?.hide?.includes(device);

/** The width class of a section's content. */
export const widthClass = (st: AppStyle | undefined) =>
	st?.width === 'full' ? 'max-w-none' : st?.width === 'wide' ? 'max-w-[1440px]' : st?.width === 'narrow' ? 'max-w-3xl' : 'max-w-6xl';

/** Which kind of screen a width in px is. */
export const deviceOf = (width: number): AppDevice => (width < 640 ? 'phone' : width < 1024 ? 'tablet' : 'desktop');

/** A link or picture address a block may use: a web address, a path or an
 * anchor here, a mail or phone link. Anything else (javascript:, data:)
 * is dropped; the server refuses them too. */
export function safeHref(v: unknown): string | undefined {
	const s = typeof v === 'string' ? v.trim() : '';
	return /^(https?:\/\/|\/|#|mailto:|tel:)/i.test(s) ? ownHref(s) : undefined;
}
