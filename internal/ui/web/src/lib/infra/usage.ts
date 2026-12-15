// Compact text for what containers use: CPU in percent of one core (as
// "kubectl top" shows millicores), memory in binary units.

export function bytes(n: number): string {
	if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(1)} GB`;
	if (n >= 1 << 20) return `${Math.round(n / (1 << 20))} MB`;
	return `${Math.max(0, Math.round(n / 1024))} KB`;
}

export function cpu(percent: number): string {
	return percent < 10 ? `${percent.toFixed(1)}%` : `${Math.round(percent)}%`;
}

/** Memory in use, with the limit when one is set ("85 MB / 256 MB"). */
export function memory(used: number, limit?: number): string {
	return limit ? `${bytes(used)} / ${bytes(limit)}` : bytes(used);
}

/** How full the limit is, 0..1, or null without a limit. */
export function fill(used: number, limit?: number): number | null {
	return limit ? Math.min(1, used / limit) : null;
}
