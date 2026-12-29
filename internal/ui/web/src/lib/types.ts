export type Role = 'owner' | 'admin' | 'editor' | 'viewer';
export interface User { id: string; email: string; name: string; isAdmin: boolean; locale: string; welcomed: boolean; createdAt: string; disabledAt?: string; lastLoginAt?: string }
export interface Invite { id: string; label: string; createdAt: string; expiresAt: string; usedAt?: string; usedBy?: string }
export interface Workspace { id: string; name: string; role: Role; createdAt?: string; system?: boolean }
export interface Position { x: number; y: number }
export interface GraphNode {
	id: string; type: string; name: string; params: Record<string, unknown>; position: Position;
	disabled?: boolean; notes?: string; credential?: string; pinnedData?: Record<string, unknown>[];
	retryOnFail?: number; continueOnFail?: boolean;
}
export interface GraphEdge { id: string; source: string; sourcePort: string; target: string; targetPort: string }
/** Canvas annotation drawn behind the steps (Markdown text). */
export interface GraphNote {
	id: string; text: string; position: Position; width: number; height: number; color?: string;
	/** Ids of the steps the note frames; the automatic layout fits it around them. */
	around?: string[];
}
/** What the server shows instead of a secret's value (a step's secret
 * parameter, a connection's secret field). Sending it back keeps the value. */
export const SECRET_MARK = '••••••••';

export const NOTE_COLORS = ['yellow', 'blue', 'green', 'pink', 'purple', 'gray'] as const;
export interface Graph { nodes: GraphNode[]; edges: GraphEdge[]; notes?: GraphNote[] }
export interface Workflow {
	id: string; workspaceId: string; projectId: string; folderId: string; name: string; description: string; graph: Graph; revision: number;
	active: boolean; publishedVersionId: string | null; publishedRevision: number; createdAt: string; updatedAt: string;
	/** Workflow called (at its "When a workflow fails" step) when a run fails; "" for none. */
	errorWorkflowId?: string;
	failing?: Failing;
}
/** A published version whose runs keep failing; nextTry while its schedule waits longer because of it. */
export interface Failing { runs: number; since: string; lastAt: string; executionId?: string; error?: string; nextTry?: string; /** What fails is looking for news (a feed, a mailbox): there were no runs. */ check?: boolean }
export interface WorkflowSummary {
	id: string; projectId: string; folderId: string; name: string; description: string; active: boolean; publishedVersionId: string | null;
	nodeCount: number; nodeTypes: string[]; updatedAt: string; lastStatus?: string; lastRunAt?: string; failing?: Failing;
}
export interface Version { id: string; workflowId: string; number: number; message: string; createdAt: string; graph: Graph }
export type ExecStatus = 'queued' | 'running' | 'success' | 'error' | 'canceled' | 'skipped' | 'waiting';
export type Item = Record<string, unknown>;
export interface NodeRun {
	id: string; nodeId: string; nodeName: string; status: ExecStatus; input: Item[] | null;
	output: Record<string, Item[]> | null; error?: string; startedAt: string; durationMs: number; logs?: LogLine[];
}
export interface Execution {
	id: string; workflowId: string; status: ExecStatus; mode: string; graph: Graph; error?: string;
	/** Empty when the draft ran: a test. */
	versionId?: string | null;
	createdAt: string; startedAt: string | null; finishedAt: string | null; nodeRuns?: NodeRun[]; triggerData?: Item;
	/** A check run changed nothing; plan is what it would change. */
	check?: boolean; plan?: PlanStep[];
}
export interface PlanStep {
	nodeId: string; nodeName: string; status: 'change' | 'none' | 'skipped' | 'error';
	changes?: { action: string; target?: string; detail?: string }[]; unchanged?: number; error?: string;
}
export interface ExecutionSummary {
	id: string; workflowId: string; workflowName: string; status: ExecStatus; mode: string; error?: string; check?: boolean;
	createdAt: string; startedAt: string | null; finishedAt: string | null;
}
export interface ParamOption { value: string; label: string }
export interface ParamSpec {
	name: string; label: string; type: 'string' | 'number' | 'boolean' | 'options' | 'json' | 'code' | 'collection' | 'keyvalue' | 'workflow' | 'table' | 'column' | 'image';
	description?: string; default?: unknown; required?: boolean; options?: ParamOption[]; placeholder?: string;
	multiline?: boolean; language?: string; languageFrom?: string; filenameFrom?: string; languageDefaults?: Record<string, string>; languageEditors?: Record<string, string>; secret?: boolean; fields?: ParamSpec[]; showIf?: Record<string, string[]>; noExpr?: boolean;
	/** Shown under "Advanced", closed until someone opens it. */
	advanced?: boolean;
	/** Fields with the same group are drawn together in a section that opens on demand. */
	group?: string;
}
export interface NodeType {
	type: string; version: number; displayName: string; description: string; category: string; layer: string; product?: string; icon: string;
	/** The product's logo, drawn instead of icon: a module's own (logo, logoDark: addresses) or one we carry (brand, a simple-icons slug; brandBy picks it from a setting). */
	/** From a module capivaraflow's authors did not check. */
	community?: boolean;
	brand?: string; logo?: string; logoDark?: string; brandBy?: { param: string; values: Record<string, string> };
	kind: 'trigger' | 'action' | 'logic'; risk: 'read' | 'write' | 'destructive'; params: ParamSpec[];
	inputs: string[]; outputs: string[]; dynamicOutputs?: { param: string; labelKey?: string; fallback: boolean };
	credentials?: string[]; agentHints?: string; source: string;
	/** 'module': the trigger listens at /hooks/m/<workflow id>, an address to paste at the service. */
	webhook?: string;
	/** An example of the item the trigger starts a run with. */
	sample?: Record<string, unknown>;
}
/** A node module: official (in the list capivaraflow signs, installed or not) or of the community. */
export interface ModuleInfo {
	module: string; version: string; name: string; description?: string; product?: string; license?: string;
	icon?: string; logo?: string; logoDark?: string; brand?: string;
	/** while it is only being looked at: the description in the interface's other languages */
	descriptions?: Record<string, string>;
	hosts: string[]; nodes: string[]; triggers: string[]; credentials: string[];
	/** it also reaches the server written in its connection */
	ownServer?: boolean;
	/** the names of its steps and triggers */
	adds: string[];
	source?: string; digest?: string; error?: string;
	/** official: made and signed by capivaraflow */
	included?: boolean;
	/** its steps can be used */
	installed: boolean;
	/** written by someone else; nobody at capivaraflow checked it */
	community?: boolean;
	/** a newer version to install, and the one from before to go back to */
	update?: string; previous?: string;
	/** the capivaraflow it asks for, when this one is too old */
	needs?: string;
}
/** How a connection signs in to an account at the service (it is then authorized in the browser). */
export interface OAuthSpec { authUrl: string; tokenUrl: string; scopes?: string[]; help?: string }
export interface OAuthStatus { connected: boolean; /** it was connected, and somebody has to sign in again */ ended?: boolean; renews: boolean; expiresAt?: string; connectedAt?: string }
export interface CredentialType { name: string; displayName: string; icon: string; fields: ParamSpec[]; oauth?: OAuthSpec; /** the server can try it */ tests?: boolean }
export interface Credential { id: string; name: string; type: string; createdAt: string; updatedAt: string; connected?: boolean }
/** How capivaraflow reaches a provider: an official API, or a coding tool installed on the server. */
export type ProviderAccess = 'api' | 'cli';
export interface Provider {
	id: string; kind: string; name: string; defaultModel: string; fromEnv: boolean; baseUrl?: string;
	access?: ProviderAccess; installed?: boolean;
}
export interface ProviderKind {
	kind: string; name: string; access: ProviderAccess; key: 'required' | 'optional' | 'none'; baseUrl: 'required' | 'optional' | 'none';
	modelHint?: string; binary?: string; installed?: boolean; signIn?: string;
}
export interface Part {
	type: 'text' | 'tool_call' | 'tool_result' | 'thinking' | 'redacted_thinking' | 'summary';
	text?: string; id?: string; name?: string; input?: unknown; content?: string; isError?: boolean; hidden?: boolean;
	/** A subagent record (delegate_task results) or a summary's details. */
	meta?: SubagentRecord & SummaryMeta;
}
/** How a summary part replaced older messages for the model. */
export interface SummaryMeta { auto?: boolean; messages?: number; keepFrom?: string; focus?: string }
/** How full the model's context window is (GET /conversation/context). */
export interface ContextInfo { model: string; used: number; window: number; compactAt: number; small: boolean; external?: boolean }
/** How much the model reasons before answering; '' is the default (high). */
export type AgentEffort = '' | 'off' | 'low' | 'medium' | 'high' | 'max';
export type SubagentRole = 'researcher' | 'tester' | 'reviewer';
export interface SubagentRecord {
	role: SubagentRole; title?: string; model?: string; status: 'running' | 'done' | 'error';
	steps: { id: string; name: string; status: string }[]; report?: string;
}
export interface ChatMessage {
	id: string; role: 'user' | 'assistant'; parts: Part[]; provider?: string; model?: string; createdAt: string;
	inputTokens?: number; outputTokens?: number;
}
export interface Interaction {
	id: string; kind: 'patch' | 'run' | 'question' | 'credential' | 'infra' | 'table'; conversationId: string;
	summary?: string; diff?: string[]; operations?: unknown[]; risk?: string;
	/** the steps of a test that change something */
	acts?: { step: string; type: string; risk: 'write' | 'destructive' }[];
	/** how the assistant ends the pauses of a test: nobody else is asked there */
	answers?: { step: string; answer: 'approved' | 'rejected' | 'timeout' | 'call' }[];
	/** the workflow it is about, when the conversation belongs to none */
	workflow?: { id: string; name: string };
	/** the steps a change adds, changes and takes out, by name */
	steps?: Partial<Record<'added' | 'changed' | 'removed', string[]>>;
	questions?: { id: string; question: string; options?: string[]; multiSelect?: boolean; placeholder?: string }[];
	credentialType?: string; name?: string; reason?: string;
	/** the columns of a table that would go, with what its rows hold in them */
	table?: string; columns?: string[]; rows?: number;
}
/** A paused step of a run, and what it waits for. */
export interface Wait {
	id: string; executionId: string; nodeId: string; nodeName: string; kind: 'approval' | 'webhook' | 'time';
	info: { title?: string; message?: string; approveLabel?: string; rejectLabel?: string; comment?: 'none' | 'optional' | 'required' };
	createdAt: string; deadline?: string;
	/** only for those who may answer */
	links?: { resumeUrl: string; approvalUrl: string };
}
export type AgentMode = 'plan' | 'ask' | 'auto';
export interface ServerEvent { type: string; data: any; at: string }

export interface Project { id: string; workspaceId: string; name: string; description: string; createdAt: string; updatedAt: string }
/** A project with what it holds; infra counts containers, domains, jobs, volumes and images together. */
export interface ProjectSummary extends Project {
	workflows: number; folders: number; tables: number; apps: number; infra: number;
	containers: number; domains: number; jobs: number; volumes: number; images: number;
}
export interface Folder { id: string; projectId: string; parentId: string; name: string; createdAt: string }
export interface ProjectCounts { workflows: number; tables: number; apps: number; infra: number; containers: number; domains: number; jobs: number; volumes: number; images: number }
export interface ProjectView { project: Project; folders: Folder[]; workflows: WorkflowSummary[]; counts?: ProjectCounts }
export interface LogLine { time: string; message: string }
export interface AuditEvent {
	id: string; workspaceId: string; projectId?: string; workflowId?: string; executionId?: string;
	userId?: string; userName?: string; actor: 'user' | 'agent' | 'workflow' | 'system'; action: string;
	target?: string; targetName?: string; ip?: string; via?: string; details?: Record<string, any>; createdAt: string;
}
export interface ServicePort { port: number; target: number; public: boolean }
export interface ServiceReplica {
	id: string; name: string; state: string; current: boolean; ready: boolean; exitCode: number; startedAt?: string;
	/** What the health checks say about a running copy. */
	check?: 'starting' | 'unready' | 'unhealthy';
}
export interface ServiceStatus {
	desired: number; ready: number; updating: boolean; restarts: number; lastError?: string;
	replicas: ServiceReplica[]; endpoints: { address: string; target: number; error?: string }[];
	healthRestarts?: number;
	/** The current revision's rollout. */
	rollout?: RolloutStatus;
}
export type RolloutState = 'progressing' | 'complete' | 'failed' | 'rolled-back';
export interface RolloutStatus { revision: number; state: RolloutState; reason?: string; restoredFrom?: number }
/** One numbered definition of an application (the last 10 are kept). */
export interface ServiceRevision {
	id: string; serviceId: string; number: number; spec: Service; template: string;
	source: string; actor?: string; actorName?: string; changes: string[]; restoredFrom?: number;
	state: Exclude<RolloutState, 'rolled-back'>; reason?: string; createdAt: string;
}
/** A health check of an application's copies (a Kubernetes probe, simplified). */
export interface Probe {
	type?: 'http' | 'tcp' | 'exec'; path?: string; port?: number; command?: string[];
	initialDelaySec?: number; periodSec?: number; timeoutSec?: number; failureThreshold?: number;
}
export interface ServiceHealth {
	/** The older one-check form: a readiness check. */
	path?: string; port?: number;
	startup?: Probe; readiness?: Probe; liveness?: Probe;
}
/** How containers stop and how much output they keep; empty means the engine's defaults. */
export interface Lifecycle { stopSignal?: string; stopTimeoutSec?: number; logMaxSizeMb?: number; logMaxFiles?: number }
export interface Volume { source: string; target: string; readOnly?: boolean }
export interface Service {
	id: string; projectId: string; workflowId?: string; name: string; image: string; registry?: string; command?: string[]; env?: Record<string, string>;
	replicas: number; network: string; ports?: ServicePort[]; volumes?: Volume[]; restart: string; stopped: boolean;
	memoryMb?: number; cpus?: number; health?: ServiceHealth; updatedAt: string;
	secretEnv?: Record<string, SecretRef>; files?: ConfigFile[];
	stopSignal?: string; stopTimeoutSec?: number; logMaxSizeMb?: number; logMaxFiles?: number;
	/** A rolling update fails when no new copy gets ready for this long (default 600). */
	progressDeadlineSec?: number;
	/** false: a failed update stays; absent: it goes back to the last complete revision. */
	autoRollback?: boolean;
	revision?: number;
}
/** A field of a connection, by the connection's name. */
export interface SecretRef { secret: string; key: string }
/** A file written into containers: text, or a connection's field. */
export interface ConfigFile { path: string; content?: string; secret?: string; key?: string; mode?: string }
export interface ServiceView extends Service { status: ServiceStatus }
export type RouteTLS = 'auto' | 'manual' | 'off';
// A route's HTTPS certificate, computed by the server.
export interface CertStatus {
	state: 'off' | 'manual' | 'disabled' | 'pending' | 'issued' | 'error';
	issuer?: string; notBefore?: string; notAfter?: string; error?: string; nextTry?: string;
}
export interface Route {
	id: string; projectId: string; name: string; host?: string; path: string; service?: string; port?: number; app?: string; panel?: boolean;
	stripPath?: boolean; tls?: RouteTLS; tlsStatus?: CertStatus; updatedAt: string;
}
export interface Job {
	id: string; projectId: string; name: string; image: string; registry?: string; command?: string[]; env?: Record<string, string>; volumes?: Volume[];
	network: string; memoryMb?: number; cpus?: number; schedule?: string; paused?: boolean; timeoutSec: number; updatedAt: string;
	secretEnv?: Record<string, SecretRef>; files?: ConfigFile[];
	stopSignal?: string; stopTimeoutSec?: number; logMaxSizeMb?: number; logMaxFiles?: number;
	/** retries: tries again after a failure; concurrency: skip | queue | replace (scheduled runs); historyLimit: runs kept. */
	retries?: number; concurrency?: 'skip' | 'queue' | 'replace'; historyLimit?: number;
}
export interface JobRun {
	id: string; jobId: string; trigger: string; status: 'running' | 'success' | 'error'; exitCode: number; error?: string;
	output?: string; startedAt: string; finishedAt?: string;
	/** attempt n of attempts (retries + 1); retryOf: the first attempt; retryAt: when a failed attempt is tried again. */
	attempt?: number; attempts?: number; retryOf?: string; retryAt?: string;
}
export interface JobView extends Job { running: number; nextRun?: string; lastRun?: JobRun }
export interface VolumeView { name: string; sizeMb: number; created: string; usedBy: string[]; projectId: string }
export interface VolumeEntry { name: string; dir: boolean; size: number; modTime: string }
export interface ContainerInfo {
	id: string; name: string; image: string; state: string; exitCode: number; createdAt: string; startedAt?: string;
	labels?: Record<string, string>; ports?: { host: number; container: number; hostIp?: string }[]; network?: string; ip?: string;
	engine: string; limited: boolean; note?: string;
}
export interface ContainerLog { time?: string; stream?: string; text: string; /** The copy that wrote it, when a container has several. */ copy?: string }
export interface ImageInfo { id: string; tags: string[]; sizeMb: number; created: string; lastUsed?: string; inUse?: boolean }
/** What a running container uses now (GET /infra/usage); cpuPercent 100 is one core. */
export interface ContainerUsage {
	id: string; name: string; cpuPercent: number; memoryBytes: number; memoryLimitBytes?: number; cpuLimit?: number;
}
/** An application's copies summed. */
export interface AppUsage {
	id: string; name: string; replicas: number; cpuPercent: number; memoryBytes: number; memoryLimitBytes?: number;
}
export interface UsageReport { available: boolean; note?: string; containers: ContainerUsage[]; applications: AppUsage[] }
/** POST /images/prune. */
export interface PruneResult {
	removed: { id: string; tags: string[]; sizeMb: number; lastUsed: string }[];
	freedMb: number; diskBefore: number; diskAfter: number; skipped?: string;
}
/** An image capivaraflow builds, used as local/<name>. */
export interface ImageBuild {
	id: string; projectId: string; name: string; recipe?: string; dockerfile?: string;
	context?: { volume: string; path?: string; dockerfile?: string }; args?: Record<string, string>;
	status: 'new' | 'building' | 'ready' | 'failed'; imageId?: string; builtAt?: string; error?: string; log?: string;
	steps?: number; cached?: number; updatedAt: string;
}

export type ColumnType = 'text' | 'number' | 'boolean' | 'date' | 'json';
export type DataColumn = { name: string; type: ColumnType };
export type DataTable = {
	name: string; columns: DataColumn[]; rows: number; createdAt: string; updatedAt: string;
	/** Where the table sits; "" for no project (or the project root). */
	projectId: string; folderId: string;
};
export type DataRow = Record<string, unknown> & { id: number; created_at: string; updated_at: string };

/** A low-code app: pages of blocks bound to tables and workflows. */
export type AppAccess = 'internal' | 'restricted' | 'public';
export interface AppLink { id: string; appId: string; label: string; createdAt: string; lastUsedAt?: string }
/** Styling a section or a block takes on top of the app's theme; every field is optional. */
export interface AppStyle {
	background?: string; color?: string; image?: string; overlay?: number; padding?: number; radius?: number; border?: string;
	shadow?: '' | 'sm' | 'md' | 'lg'; align?: '' | 'left' | 'center' | 'right'; valign?: '' | 'top' | 'middle' | 'bottom';
	weight?: '' | 'normal' | 'medium' | 'bold'; minHeight?: number; size?: '' | 'sm' | 'lg' | 'xl';
	frame?: '' | 'card' | 'plain'; width?: '' | 'narrow' | 'wide' | 'full'; hide?: AppDevice[];
}
export type AppDevice = 'phone' | 'tablet' | 'desktop';
export interface AppTheme {
	accent?: string; mode?: '' | 'light' | 'dark'; background?: string; surface?: string; text?: string;
	font?: string; headingFont?: string; radius?: number;
	/** docs: a site to read (menu in groups, search, headings of the page). */
	layout?: string;
}
export interface AppBlock {
	id: string; type: string; x: number; y: number; w: number; h: number; props: Record<string, any>; style?: AppStyle;
	/** Only for who does not edit the app: whether the block has all it needs (its author reads what is missing instead). */
	ready?: boolean;
}
export interface AppSection { id: string; name?: string; style?: AppStyle; blocks: AppBlock[] }
export interface AppFilter { id: string; label: string; kind: 'period' | 'select' | 'search'; column?: string; options?: string[]; table?: string; default?: string }
export interface AppPage { id: string; title: string; path: string; group?: string; summary?: string; source?: string; sections: AppSection[]; filters?: AppFilter[]; refresh?: number }
export interface App {
	id: string; workspaceId: string; projectId?: string; name: string; slug: string; description?: string;
	/** A picture (its address) for the home screen of a phone and the browser's tab. */
	icon?: string;
	access: AppAccess; theme: AppTheme; pages: AppPage[]; createdAt: string; updatedAt: string;
	/** Where people open it when a domain leads to it; the server says it, nothing saves it. */
	url?: string;
}
/** An app as it was after a change (GET /apps/{id}/versions; app only when one is asked for). */
export interface AppVersion {
	number: number;
	/** Where the change came from; empty for what the app was before versions were kept. */
	source: '' | 'form' | 'assistant' | 'cli' | 'api' | 'mcp';
	actorName?: string; restoredFrom?: number; current?: boolean; createdAt: string; updatedAt: string;
	/** What it changed: the titles of the pages, and the rest of the app. */
	changes: { added?: string[]; changed?: string[]; removed?: string[]; order?: boolean; look?: boolean; details?: boolean };
	app?: App;
}
/** An app as the page that opens it receives it: whole for who may edit it, and
 *  what its pages are drawn from for everybody else. */
export interface PublicApp { id: string; name: string; description?: string; icon?: string; theme: App['theme']; pages: AppPage[]; canEdit: boolean; signedIn?: boolean }
/** Something the system did to or noticed about an application, job or route; repeats are merged (count). */
export interface InfraEvent {
	id: string; workspaceId: string; projectId?: string; kind: 'application' | 'job' | 'route'; objectId: string; objectName: string;
	type: 'normal' | 'warning'; reason: string; message: string; count: number; firstSeen: string; lastSeen: string;
}

/** Agent rooms: people and several AI agents discussing (internal/room). */
export interface Room {
	id: string; workspaceId: string; projectId?: string; workflowId?: string; name: string; createdBy: string;
	plainCalls: 'everyone' | 'nobody'; acknowledged: string[]; createdAt: string; updatedAt: string;
}
export interface RoomListItem extends Room { agents: string[]; busy: boolean; workflowName?: string }
export interface RoomParticipant {
	id: string; roomId: string; name: string; providerId: string; model?: string; instruction?: string; position: number; createdAt: string;
}
export type RoomMessageState = 'thinking' | 'answered' | 'failed' | 'stopped';
export interface RoomMessage {
	id: string; roomId: string; seq: number; authorKind: 'person' | 'agent'; authorId: string; authorName: string;
	provider?: string; model?: string; text: string; replyTo?: string; roundId?: string; kind: 'message' | 'comment' | 'task';
	state?: RoomMessageState; error?: string; decision?: boolean; mentions?: string[]; taskId?: string; createdAt: string;
	/** what an agent's answer used */
	inputTokens?: number; outputTokens?: number;
}
export type RoomTaskState = 'assigned' | 'queued' | 'running' | 'done' | 'failed';
export interface RoomTask {
	id: string; roomId: string; messageId?: string; assigneeId: string; scope: string; workflowId?: string; state: RoomTaskState;
	createdBy: string; approvedBy?: string; conversationId?: string; resultMessageId?: string; error?: string; createdAt: string; updatedAt: string;
}
export interface RoomProvider { id: string; kind: string; name: string; remote: boolean; found: boolean }
export interface RoomView {
	room: Room; participants: RoomParticipant[]; tasks: RoomTask[]; decisions: RoomMessage[]; providers: RoomProvider[];
	busy: boolean; pending: (Interaction & { onlyBy?: string })[]; canPost: boolean; canManage: boolean;
}
