import type {
	ConfigFile,
	ImageBuild,
	Job,
	Lifecycle,
	ParamOption,
	ParamSpec,
	Probe,
	Route,
	SecretRef,
	Service,
	ServiceHealth,
	Volume
} from '#lib/types.js';

// Forms for the infrastructure resources: the fields (drawn by SpecForm)
// and the conversion between a resource and the form's flat values.

export type Values = Record<string, any>;
type Pair = { name: string; value: string };

/** splitArgs turns a command line into its words; quotes group words. */
export function splitArgs(line: string): string[] {
	const out: string[] = [];
	let cur = '';
	let quote = '';
	let has = false;
	for (const ch of line) {
		if (quote) {
			if (ch === quote) quote = '';
			else cur += ch;
		} else if (ch === '"' || ch === "'") {
			quote = ch;
			has = true;
		} else if (/\s/.test(ch)) {
			if (has || cur) out.push(cur);
			cur = '';
			has = false;
		} else cur += ch;
	}
	if (has || cur) out.push(cur);
	return out;
}

/** joinArgs is splitArgs' inverse, quoting words with spaces. */
export function joinArgs(args?: string[]): string {
	return (args ?? [])
		.map((a) => (a !== '' && !/[\s"']/.test(a) ? a : a.includes("'") ? `"${a}"` : `'${a}'`))
		.join(' ');
}

const pairs = (env?: Record<string, string>): Pair[] =>
	Object.entries(env ?? {}).map(([name, value]) => ({ name, value }));
function envOf(list: Pair[] | undefined): Record<string, string> | undefined {
	const env: Record<string, string> = {};
	for (const p of list ?? []) if (p.name?.trim()) env[p.name.trim()] = p.value ?? '';
	return Object.keys(env).length ? env : undefined;
}
const num = (v: unknown): number | undefined => {
	const n = Number(v);
	return v === undefined || v === '' || Number.isNaN(n) ? undefined : n;
};
const volumesOf = (list: Volume[] | undefined): Volume[] | undefined =>
	(list ?? [])
		.filter((v) => v.source?.trim() && v.target?.trim())
		.map((v) => ({ source: v.source.trim(), target: v.target.trim(), readOnly: !!v.readOnly }));

const volumeFields: ParamSpec[] = [
	{ name: 'source', label: 'Volume name or server path', type: 'string', placeholder: 'app-data' },
	{ name: 'target', label: 'Path in the container', type: 'string', placeholder: '/data' },
	{ name: 'readOnly', label: 'Read only', type: 'boolean' }
];
const network: ParamSpec = {
	name: 'network',
	label: 'Network',
	description: 'infra.network.help',
	type: 'options',
	default: 'private',
	noExpr: true,
	options: [
		{ value: 'private', label: 'Private (with internet)' },
		{ value: 'isolated', label: 'Isolated (no network)' },
		{ value: 'host', label: 'Server network (shares its ports)' }
	]
};
// Where a new resource goes; an existing one changes project with "Move to…".
const project = (projects: ParamOption[]): ParamSpec => ({
	name: 'projectId',
	label: 'Project',
	type: 'options',
	noExpr: true,
	options: [{ value: '', label: 'No project' }, ...projects]
});

// --- health checks and stopping ----------------------------------------------

type ProbeKind = 'startup' | 'readiness' | 'liveness';
const probeKinds: ProbeKind[] = ['readiness', 'liveness', 'startup'];
const probeGroups: Record<ProbeKind, string> = {
	readiness: 'Readiness check',
	liveness: 'Liveness check',
	startup: 'Startup check'
};

// The fields of one check, named after its kind (readinessType, livenessPath…).
function probeFields(k: ProbeKind): ParamSpec[] {
	const group = probeGroups[k];
	const any = { [`${k}Type`]: ['http', 'tcp', 'exec'] };
	return [
		{
			name: `${k}Type`,
			label: 'Check',
			type: 'options',
			default: '',
			noExpr: true,
			group,
			description: `infra.${k}.help`,
			options: [
				{
					value: '',
					label: k === 'readiness' ? 'Automatic (the first port accepts connections)' : 'None'
				},
				{ value: 'http', label: 'HTTP request' },
				{ value: 'tcp', label: 'TCP connection' },
				{ value: 'exec', label: 'Command in the container' }
			]
		},
		{
			name: `${k}Path`,
			label: 'Path',
			type: 'string',
			placeholder: '/health',
			group,
			showIf: { [`${k}Type`]: ['http'] }
		},
		{
			name: `${k}Port`,
			label: 'Container port',
			type: 'number',
			placeholder: '80',
			group,
			description: 'infra.probe.port.help',
			showIf: { [`${k}Type`]: ['http', 'tcp'] }
		},
		{
			name: `${k}Command`,
			label: 'Command',
			type: 'string',
			placeholder: 'cat /tmp/ready',
			group,
			description: 'infra.probe.command.help',
			showIf: { [`${k}Type`]: ['exec'] }
		},
		{
			name: `${k}Delay`,
			label: 'Wait after start (seconds)',
			type: 'number',
			placeholder: '0',
			group,
			showIf: any
		},
		{
			name: `${k}Period`,
			label: 'Check every (seconds)',
			type: 'number',
			placeholder: '5',
			group,
			showIf: any
		},
		{
			name: `${k}Timeout`,
			label: 'Time limit per check (seconds)',
			type: 'number',
			placeholder: '3',
			group,
			showIf: any
		},
		{
			name: `${k}Failures`,
			label: 'Failures in a row before acting',
			type: 'number',
			placeholder: '3',
			group,
			showIf: any
		}
	];
}

/** lifecycleFields: how containers stop and how much output they keep. */
const lifecycleFields: ParamSpec[] = [
	{
		name: 'stopSignal',
		label: 'Stop signal',
		type: 'string',
		placeholder: 'SIGTERM',
		group: 'Stopping and logs',
		description: 'infra.stopSignal.help'
	},
	{
		name: 'stopTimeoutSec',
		label: 'Grace period before a forced stop (seconds)',
		type: 'number',
		placeholder: '10',
		group: 'Stopping and logs'
	},
	{
		name: 'logMaxSizeMb',
		label: 'Log size before rotating (MB)',
		type: 'number',
		placeholder: '10',
		group: 'Stopping and logs'
	},
	{
		name: 'logMaxFiles',
		label: 'Log files kept',
		type: 'number',
		placeholder: '3',
		group: 'Stopping and logs'
	}
];

const lifecycleToForm = (l: Lifecycle): Values => ({
	stopSignal: l.stopSignal ?? '',
	stopTimeoutSec: l.stopTimeoutSec || undefined,
	logMaxSizeMb: l.logMaxSizeMb || undefined,
	logMaxFiles: l.logMaxFiles || undefined
});
const lifecycleFromForm = (v: Values): Lifecycle => ({
	stopSignal: (v.stopSignal ?? '').trim() || undefined,
	stopTimeoutSec: num(v.stopTimeoutSec),
	logMaxSizeMb: num(v.logMaxSizeMb),
	logMaxFiles: num(v.logMaxFiles)
});

const timed = (p: Probe) =>
	!!(p.initialDelaySec || p.periodSec || p.timeoutSec || p.failureThreshold);

function probeToForm(k: ProbeKind, p: Probe | undefined, firstTarget?: number): Values {
	// A readiness TCP check on the first port with the default timings is
	// what capivaraflow does anyway: show it as automatic.
	if (!p || (k === 'readiness' && p.type === 'tcp' && p.port === firstTarget && !timed(p)))
		return {};
	return {
		[`${k}Type`]: p.type ?? (p.command?.length ? 'exec' : p.path ? 'http' : 'tcp'),
		[`${k}Path`]: p.path ?? '',
		[`${k}Port`]: p.port || undefined,
		[`${k}Command`]: joinArgs(p.command),
		[`${k}Delay`]: p.initialDelaySec || undefined,
		[`${k}Period`]: p.periodSec || undefined,
		[`${k}Timeout`]: p.timeoutSec || undefined,
		[`${k}Failures`]: p.failureThreshold || undefined
	};
}

function probeFromForm(k: ProbeKind, v: Values, firstTarget?: number): Probe | undefined {
	const type = v[`${k}Type`] as Probe['type'] | '' | undefined;
	if (!type) return undefined;
	const p: Probe = { type };
	if (type === 'http') p.path = (v[`${k}Path`] ?? '').trim() || '/';
	if (type === 'exec') p.command = splitArgs(v[`${k}Command`] ?? '');
	else p.port = num(v[`${k}Port`]) ?? firstTarget;
	const timings: [keyof Probe, string][] = [
		['initialDelaySec', 'Delay'],
		['periodSec', 'Period'],
		['timeoutSec', 'Timeout'],
		['failureThreshold', 'Failures']
	];
	for (const [key, field] of timings) {
		const n = num(v[`${k}${field}`]);
		if (n) (p as Record<string, unknown>)[key] = n;
	}
	return p;
}

/** rolloutFields: when a rolling update has failed and whether it goes back. */
const rolloutFields: ParamSpec[] = [
	{
		name: 'progressDeadlineSec',
		label: 'Time for an update to get ready (seconds)',
		type: 'number',
		placeholder: '600',
		group: 'Updates',
		description: 'infra.progressDeadline.help'
	},
	{
		name: 'autoRollback',
		label: 'Go back to the last working version when an update fails',
		type: 'boolean',
		default: true,
		group: 'Updates'
	}
];

/**
 * registryField picks the login an image is pulled with. Rarely needed:
 * empty uses the workspace's registry connection for the image's registry,
 * so it sits in a group that opens on demand.
 */
function registryField(registries: ParamOption[]): ParamSpec {
	return {
		name: 'registry',
		label: 'Registry login',
		type: 'options',
		noExpr: true,
		options: [{ value: '', label: 'Automatic' }, ...registries],
		group: 'Private image',
		description: 'infra.registry.help'
	};
}

// --- applications ------------------------------------------------------------

export function serviceSpecs(
	projects: ParamOption[],
	editing: boolean,
	connections: ParamOption[] = [],
	registries: ParamOption[] = []
): ParamSpec[] {
	return [
		...(editing
			? []
			: [
					{
						name: 'name',
						label: 'Name',
						type: 'string',
						required: true,
						placeholder: 'web',
						description: 'infra.name.help'
					} as ParamSpec
				]),
		...(editing ? [] : [project(projects)]),
		{
			name: 'image',
			label: 'Image',
			type: 'string',
			required: true,
			placeholder: 'nginx:1.27-alpine'
		},
		{
			name: 'command',
			label: 'Command',
			type: 'string',
			placeholder: 'npm start',
			description: 'infra.command.help'
		},
		{
			name: 'replicas',
			label: 'Copies (replicas)',
			type: 'number',
			default: 1,
			description: 'infra.replicas.help'
		},
		{
			name: 'ports',
			label: 'Ports',
			type: 'collection',
			description: 'infra.ports.help',
			fields: [
				{ name: 'target', label: 'Container port', type: 'number', placeholder: '80' },
				{ name: 'port', label: 'Server port', type: 'number', placeholder: '8080' },
				{ name: 'public', label: 'Reachable from other machines', type: 'boolean' }
			]
		},
		...configSpecs(connections),
		{
			name: 'volumes',
			label: 'Volumes',
			type: 'collection',
			fields: volumeFields,
			description: 'infra.volumes.help'
		},
		network,
		{
			name: 'restart',
			label: 'When a copy stops',
			type: 'options',
			default: 'always',
			noExpr: true,
			options: [
				{ value: 'always', label: 'Always start it again' },
				{ value: 'on-failure', label: 'Start it again only if it failed' },
				{ value: 'never', label: 'Leave it stopped' }
			]
		},
		{ name: 'memoryMb', label: 'Memory limit per copy (MB)', type: 'number' },
		{ name: 'cpus', label: 'CPU limit per copy', type: 'number', placeholder: '0.5' },
		...probeKinds.flatMap(probeFields),
		...lifecycleFields,
		...rolloutFields,
		registryField(registries)
	];
}

export function serviceToForm(s?: Service, projectId = ''): Values {
	if (!s)
		return { projectId, replicas: 1, network: 'private', restart: 'always', autoRollback: true };
	const h: ServiceHealth = s.health ?? {};
	// The older one-check form is a readiness check.
	const readiness = h.readiness ?? (h.path || h.port ? { path: h.path, port: h.port } : undefined);
	// A port only the readiness check names is a container port reachable
	// through routes only: list it first, as it was entered.
	const ports = [...(s.ports ?? [])];
	if (readiness?.port && !ports.some((p) => p.target === readiness.port))
		ports.unshift({ target: readiness.port, port: 0, public: false });
	const first = ports[0]?.target;
	return {
		name: s.name,
		projectId: s.projectId,
		image: s.image,
		registry: s.registry ?? '',
		command: joinArgs(s.command),
		replicas: s.replicas,
		ports: ports.map((p) => ({ ...p, port: p.port || undefined })),
		...configToForm(s),
		volumes: s.volumes ?? [],
		network: s.network,
		restart: s.restart,
		memoryMb: s.memoryMb || undefined,
		cpus: s.cpus || undefined,
		...probeToForm('readiness', readiness, first),
		...probeToForm('liveness', h.liveness, first),
		...probeToForm('startup', h.startup, first),
		...lifecycleToForm(s),
		progressDeadlineSec: s.progressDeadlineSec || undefined,
		autoRollback: s.autoRollback !== false
	};
}

export function serviceFromForm(v: Values, cur?: Service): Partial<Service> {
	const ports = (v.ports ?? [])
		.map((p: any) => ({ port: num(p.port) ?? 0, target: num(p.target) ?? 0, public: !!p.public }))
		.filter((p: any) => p.target > 0);
	const first: number | undefined = ports[0]?.target;
	const health: ServiceHealth = {};
	for (const k of probeKinds) {
		const p = probeFromForm(k, v, first);
		if (p) health[k] = p;
	}
	// Without a readiness check: the first container port accepts
	// connections (which also keeps a port reachable through routes only).
	if (!health.readiness && first) health.readiness = { type: 'tcp', port: first };
	return {
		name: cur?.name ?? (v.name ?? '').trim(),
		projectId: v.projectId,
		image: (v.image ?? '').trim(),
		registry: v.registry || undefined,
		command: v.command ? splitArgs(v.command) : undefined,
		replicas: num(v.replicas) ?? 1,
		// A port without a server port is reachable only through routes.
		ports: ports.filter((p: any) => p.port > 0),
		health: Object.keys(health).length ? health : undefined,
		...configFromForm(v),
		volumes: volumesOf(v.volumes),
		network: v.network ?? 'private',
		restart: v.restart ?? 'always',
		memoryMb: num(v.memoryMb),
		cpus: num(v.cpus),
		stopped: cur?.stopped ?? false,
		...lifecycleFromForm(v),
		progressDeadlineSec: num(v.progressDeadlineSec),
		autoRollback: v.autoRollback === false ? false : undefined
	};
}

// --- routes ------------------------------------------------------------------

export function routeSpecs(
	projects: ParamOption[],
	services: ParamOption[],
	apps: ParamOption[],
	editing: boolean,
	system = false
): ParamSpec[] {
	return [
		...(editing
			? []
			: [
					{
						name: 'name',
						label: 'Name',
						type: 'string',
						required: true,
						placeholder: 'shop',
						description: 'infra.name.help'
					} as ParamSpec
				]),
		...(editing ? [] : [project(projects)]),
		{
			name: 'host',
			label: 'Domain',
			type: 'string',
			placeholder: 'shop.example.com',
			required: true,
			description: 'route.host.help'
		},
		{
			name: 'path',
			label: 'Path',
			type: 'string',
			placeholder: '/',
			description: 'route.path.help'
		},
		{
			name: 'tls',
			label: 'HTTPS',
			type: 'options',
			default: 'auto',
			noExpr: true,
			options: [
				{ value: 'auto', label: 'Automatic certificate' },
				{ value: 'manual', label: "capivaraflow's certificate" },
				{ value: 'off', label: 'Off (plain HTTP)' }
			],
			description: 'route.tls.help'
		},
		{
			name: 'kind',
			label: 'Send to',
			type: 'options',
			default: 'service',
			noExpr: true,
			options: [
				{ value: 'service', label: 'An application' },
				{ value: 'app', label: 'An app' },
				...(system ? [{ value: 'panel', label: "capivaraflow's panel" }] : [])
			]
		},
		{
			name: 'service',
			label: 'Application',
			type: 'options',
			noExpr: true,
			options: services,
			showIf: { kind: ['service'] }
		},
		{
			name: 'port',
			label: 'Container port',
			type: 'number',
			placeholder: '80',
			showIf: { kind: ['service'] },
			description: 'route.port.help'
		},
		{
			name: 'stripPath',
			label: 'Remove the path before passing the request on',
			type: 'boolean',
			showIf: { kind: ['service'] }
		},
		{
			name: 'app',
			label: 'App',
			type: 'options',
			noExpr: true,
			options: apps,
			showIf: { kind: ['app'] },
			description: 'route.app.help'
		}
	];
}

export function routeToForm(r?: Route, projectId = ''): Values {
	if (!r) return { projectId, path: '/', kind: 'service', tls: 'auto' };
	return {
		name: r.name,
		projectId: r.projectId,
		host: r.host ?? '',
		path: r.path,
		tls: r.tls || 'auto',
		kind: r.panel ? 'panel' : r.app ? 'app' : 'service',
		service: r.service ?? '',
		port: r.port || undefined,
		stripPath: !!r.stripPath,
		app: r.app ?? ''
	};
}

export function routeFromForm(v: Values, cur?: Route): Partial<Route> {
	const toApp = v.kind !== 'service';
	return {
		name: cur?.name ?? (v.name ?? '').trim(),
		projectId: v.projectId,
		host: (v.host ?? '').trim(),
		path: (v.path ?? '/').trim() || '/',
		tls: (v.tls as Route['tls']) || 'auto',
		service: toApp ? undefined : v.service,
		port: toApp ? undefined : num(v.port),
		stripPath: toApp ? false : !!v.stripPath,
		app: v.kind === 'app' ? v.app : undefined,
		panel: v.kind === 'panel'
	};
}

// --- jobs --------------------------------------------------------------------

export function jobSpecs(
	projects: ParamOption[],
	editing: boolean,
	connections: ParamOption[] = [],
	registries: ParamOption[] = []
): ParamSpec[] {
	return [
		...(editing
			? []
			: [
					{
						name: 'name',
						label: 'Name',
						type: 'string',
						required: true,
						placeholder: 'render-video',
						description: 'infra.name.help'
					} as ParamSpec
				]),
		...(editing ? [] : [project(projects)]),
		{ name: 'image', label: 'Image', type: 'string', required: true, placeholder: 'alpine:3.20' },
		{
			name: 'command',
			label: 'Command',
			type: 'string',
			placeholder: 'sh -c "echo hello"',
			description: 'infra.command.help'
		},
		{
			name: 'schedule',
			label: 'Schedule',
			type: 'string',
			placeholder: '0 * * * *',
			description: 'job.schedule.help'
		},
		{ name: 'timeoutSec', label: 'Time limit (seconds)', type: 'number', default: 3600 },
		...configSpecs(connections),
		{
			name: 'volumes',
			label: 'Volumes',
			type: 'collection',
			fields: volumeFields,
			description: 'infra.volumes.help'
		},
		network,
		{ name: 'memoryMb', label: 'Memory limit (MB)', type: 'number' },
		{ name: 'cpus', label: 'CPU limit', type: 'number', placeholder: '1' },
		...jobPolicyFields,
		...lifecycleFields,
		registryField(registries)
	];
}

const policyGroup = 'When it fails or overlaps';

/** jobPolicyFields: retries, overlapping scheduled runs and kept history. */
const jobPolicyFields: ParamSpec[] = [
	{
		name: 'retries',
		label: 'Retries after a failure',
		type: 'number',
		placeholder: '0',
		group: policyGroup,
		description: 'job.retries.help'
	},
	{
		name: 'concurrency',
		label: 'If a scheduled run finds one still running',
		type: 'options',
		default: 'skip',
		noExpr: true,
		group: policyGroup,
		description: 'job.concurrency.help',
		options: [
			{ value: 'skip', label: 'Skip the new run' },
			{ value: 'queue', label: 'Start it when the current one ends' },
			{ value: 'replace', label: 'Stop the current one and start the new' }
		]
	},
	{
		name: 'historyLimit',
		label: 'Runs kept',
		type: 'number',
		placeholder: '50',
		group: policyGroup,
		description: 'job.historyLimit.help'
	}
];

export function jobToForm(j?: Job, projectId = ''): Values {
	if (!j) return { projectId, network: 'private', timeoutSec: 3600 };
	return {
		name: j.name,
		projectId: j.projectId,
		image: j.image,
		registry: j.registry ?? '',
		command: joinArgs(j.command),
		schedule: j.schedule ?? '',
		timeoutSec: j.timeoutSec,
		...configToForm(j),
		volumes: j.volumes ?? [],
		network: j.network,
		memoryMb: j.memoryMb || undefined,
		cpus: j.cpus || undefined,
		retries: j.retries || undefined,
		concurrency: j.concurrency || 'skip',
		historyLimit: j.historyLimit && j.historyLimit !== 50 ? j.historyLimit : undefined,
		...lifecycleToForm(j)
	};
}

export function jobFromForm(v: Values, cur?: Job): Partial<Job> {
	return {
		name: cur?.name ?? (v.name ?? '').trim(),
		projectId: v.projectId,
		image: (v.image ?? '').trim(),
		registry: v.registry || undefined,
		command: v.command ? splitArgs(v.command) : undefined,
		schedule: (v.schedule ?? '').trim(),
		paused: cur?.paused ?? false,
		timeoutSec: num(v.timeoutSec) ?? 3600,
		...configFromForm(v),
		volumes: volumesOf(v.volumes),
		network: v.network ?? 'private',
		memoryMb: num(v.memoryMb),
		cpus: num(v.cpus),
		retries: num(v.retries) ?? 0,
		concurrency: v.concurrency || 'skip',
		historyLimit: num(v.historyLimit),
		...lifecycleFromForm(v)
	};
}

// --- images capivaraflow builds ---------------------------------------------------

const recipeTemplate = `from: python:3.12-slim
packages: [ffmpeg]
pip: []
workdir: /app
cmd: [python3, app.py]
`;

export function imageSpecs(volumes: ParamOption[], editing: boolean): ParamSpec[] {
	const specs: ParamSpec[] = [
		{
			name: 'kind',
			label: 'Defined by',
			type: 'options',
			default: 'recipe',
			noExpr: true,
			options: [
				{ value: 'recipe', label: 'Recipe' },
				{ value: 'dockerfile', label: 'Dockerfile' },
				...(volumes.length ? [{ value: 'context', label: 'A Dockerfile kept in a volume' }] : [])
			]
		},
		{
			name: 'recipe',
			label: 'Recipe',
			type: 'code',
			language: 'yaml',
			noExpr: true,
			showIf: { kind: ['recipe'] },
			description: 'image.recipe.help'
		},
		{
			name: 'dockerfile',
			label: 'Dockerfile',
			type: 'code',
			language: 'dockerfile',
			noExpr: true,
			showIf: { kind: ['dockerfile'] },
			description: 'image.dockerfile.help'
		},
		{ name: 'args', label: 'Build arguments', type: 'keyvalue', showIf: { kind: ['dockerfile', 'context'] } }
	];
	// The build context: a folder of one of the workspace's volumes.
	if (volumes.length)
		specs.splice(
			3,
			0,
			{
				name: 'contextVolume',
				label: 'Files from volume',
				type: 'options',
				noExpr: true,
				options: [{ value: '', label: 'None' }, ...volumes],
				description: 'image.context.help'
			},
			{
				name: 'contextPath',
				label: 'Folder in the volume',
				type: 'string',
				placeholder: 'video',
				showIf: { contextVolume: volumes.map((v) => v.value) }
			},
			{
				name: 'contextDockerfile',
				label: 'Dockerfile among those files',
				type: 'string',
				placeholder: 'Dockerfile',
				showIf: { kind: ['context'] },
				description: 'image.contextDockerfile.help'
			}
		);
	if (!editing)
		specs.unshift({
			name: 'name',
			label: 'Name',
			type: 'string',
			placeholder: 'video-tools',
			required: true,
			description: 'image.name.help'
		});
	return specs;
}

export function imageToForm(b?: ImageBuild): Values {
	if (!b) return { kind: 'recipe', recipe: recipeTemplate, contextVolume: '' };
	return {
		name: b.name,
		kind: b.context?.dockerfile ? 'context' : b.dockerfile ? 'dockerfile' : 'recipe',
		recipe: b.recipe ?? recipeTemplate,
		dockerfile: b.dockerfile ?? '',
		contextVolume: b.context?.volume ?? '',
		contextPath: b.context?.path ?? '',
		contextDockerfile: b.context?.dockerfile ?? 'Dockerfile',
		args: pairs(b.args)
	};
}

export function imageFromForm(v: Values, cur?: ImageBuild): Partial<ImageBuild> {
	const dockerfile = v.kind === 'dockerfile';
	const fromFiles = v.kind === 'context';
	return {
		name: cur?.name ?? (v.name ?? '').trim(),
		projectId: cur?.projectId,
		recipe: dockerfile || fromFiles ? undefined : v.recipe,
		dockerfile: dockerfile ? v.dockerfile : undefined,
		context: v.contextVolume
			? {
					volume: v.contextVolume,
					path: (v.contextPath ?? '').trim(),
					dockerfile: fromFiles ? (v.contextDockerfile ?? '').trim() || 'Dockerfile' : undefined
				}
			: undefined,
		args: dockerfile || fromFiles ? envOf(v.args) : undefined
	};
}

// --- configuration and secrets (applications and jobs) ----------------------

// Variables take a value or a field of a connection (read when a container
// starts, never shown); files hold text or a connection's field.
type EnvRow = { name?: string; source?: string; value?: string; secret?: string; key?: string };
type FileRow = {
	path?: string;
	source?: string;
	content?: string;
	secret?: string;
	key?: string;
	mode?: string;
};

function configSpecs(connections: ParamOption[]): ParamSpec[] {
	const fromConnection = { source: ['connection'] };
	return [
		{
			name: 'env',
			label: 'Environment variables',
			type: 'collection',
			description: 'infra.env.help',
			fields: [
				{ name: 'name', label: 'Name', type: 'string', placeholder: 'DB_PASSWORD' },
				{
					name: 'source',
					label: 'Value from',
					type: 'options',
					default: 'value',
					noExpr: true,
					options: [
						{ value: 'value', label: 'Typed here' },
						{ value: 'connection', label: 'A connection' }
					]
				},
				{ name: 'value', label: 'Value', type: 'string', showIf: { source: ['value'] } },
				{
					name: 'secret',
					label: 'Connection',
					type: 'options',
					noExpr: true,
					options: connections,
					showIf: fromConnection
				},
				{
					name: 'key',
					label: 'Field of the connection',
					type: 'string',
					placeholder: 'password',
					showIf: fromConnection
				}
			]
		},
		{
			name: 'files',
			label: 'Files',
			type: 'collection',
			description: 'infra.files.help',
			fields: [
				{
					name: 'path',
					label: 'Path in the container',
					type: 'string',
					placeholder: '/etc/app/config.yaml'
				},
				{
					name: 'source',
					label: 'Content from',
					type: 'options',
					default: 'text',
					noExpr: true,
					options: [
						{ value: 'text', label: 'Typed here' },
						{ value: 'connection', label: 'A connection' }
					]
				},
				{
					name: 'content',
					label: 'Content',
					type: 'code',
					language: 'plain',
					filenameFrom: 'path',
					noExpr: true,
					showIf: { source: ['text'] }
				},
				{
					name: 'secret',
					label: 'Connection',
					type: 'options',
					noExpr: true,
					options: connections,
					showIf: fromConnection
				},
				{
					name: 'key',
					label: 'Field of the connection',
					type: 'string',
					placeholder: 'password',
					showIf: fromConnection
				},
				{
					name: 'mode',
					label: 'Permissions',
					type: 'string',
					placeholder: '0644',
					description: 'infra.files.mode.help'
				}
			]
		}
	];
}

/** configToForm turns an application's or job's env and files into rows. */
export function configToForm(x: {
	env?: Record<string, string>;
	secretEnv?: Record<string, SecretRef>;
	files?: ConfigFile[];
}): Values {
	const env: EnvRow[] = [
		...Object.entries(x.env ?? {}).map(([name, value]) => ({ name, source: 'value', value })),
		...Object.entries(x.secretEnv ?? {}).map(([name, r]) => ({
			name,
			source: 'connection',
			secret: r.secret,
			key: r.key
		}))
	].sort((a, b) => a.name.localeCompare(b.name));
	const files: FileRow[] = (x.files ?? []).map((f) => ({
		path: f.path,
		source: f.secret ? 'connection' : 'text',
		content: f.content ?? '',
		secret: f.secret,
		key: f.key,
		mode: f.mode ?? ''
	}));
	return { env, files };
}

/** configFromForm is configToForm's inverse; empty rows are dropped. */
export function configFromForm(v: Values): {
	env?: Record<string, string>;
	secretEnv?: Record<string, SecretRef>;
	files?: ConfigFile[];
} {
	const env: Record<string, string> = {};
	const secretEnv: Record<string, SecretRef> = {};
	for (const r of (v.env ?? []) as EnvRow[]) {
		const name = r.name?.trim();
		if (!name) continue;
		if (r.source === 'connection')
			secretEnv[name] = { secret: r.secret ?? '', key: (r.key ?? '').trim() };
		else env[name] = r.value ?? '';
	}
	const files: ConfigFile[] = [];
	for (const r of (v.files ?? []) as FileRow[]) {
		const path = r.path?.trim();
		if (!path) continue;
		const mode = r.mode?.trim() || undefined;
		files.push(
			r.source === 'connection'
				? { path, secret: r.secret ?? '', key: (r.key ?? '').trim(), mode }
				: { path, content: r.content ?? '', mode }
		);
	}
	return {
		env: Object.keys(env).length ? env : undefined,
		secretEnv: Object.keys(secretEnv).length ? secretEnv : undefined,
		files: files.length ? files : undefined
	};
}
