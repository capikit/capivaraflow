// The server sums a resource up in English, for the terminal; the ones people
// see most have words of their own on the screen.

const known: [RegExp, string][] = [
	[/^never ran$/, 'infra.said.neverRan'],
	[/^(?<n>\d+) running$/, 'infra.said.running'],
	[/^last run: (?<status>\w+)$/, 'infra.said.lastRun'],
	[/^1 key$/, 'infra.said.key'],
	[/^(?<n>\d+) keys$/, 'infra.said.keys'],
	[/^empty$/, 'infra.said.empty'],
	[/^not built yet$/, 'infra.said.notBuilt'],
	[/^(?<n>\d+) using it$/, 'infra.said.using'],
	[/^(?<net>[\da-f.:]+\/\d+), (?<n>\d+) using it$/, 'infra.said.usingNet'],
	[/^1 address or range$/, 'infra.said.address'],
	[/^(?<n>\d+) addresses or ranges$/, 'infra.said.addresses'],
	[/^guards everything that comes in$/, 'infra.said.guardsAll'],
	[/^guards (?<what>.+)$/, 'infra.said.guards'],
	[/^(?<ready>\d+)\/(?<desired>\d+) ready, (?<n>\d+) paused$/, 'infra.said.somePaused'],
	[/^(?<ready>\d+)\/(?<desired>\d+) ready, (?<n>\d+) of the version before$/, 'infra.said.before'],
	[/^(?<at>.+) \((?<n>\d+) ready\)$/, 'infra.said.answers'],
	[/^(?<at>.+) → (?<n>\d+) ready$/, 'infra.said.leads'],
	[/^(?<used>[\d.]+ [KMGT]?B) of (?<all>[\d.]+ [KMGT]?B)$/, 'infra.said.ofSize']
];

export interface Said {
	/** The text of the dictionary. */
	key: string;
	/** What goes in it: a number, or how a run ended (status). */
	vars: Record<string, string>;
	/** A job whose schedule is held. */
	paused: boolean;
}

/** What a summary says, or null when only the server's words say it. */
export function readSummary(summary: string): Said | null {
	const bare = summary.replace(/ \(paused\)$/, '');
	for (const [is, key] of known) {
		const m = is.exec(bare);
		if (m) return { key, vars: { ...m.groups }, paused: bare !== summary };
	}
	return null;
}
