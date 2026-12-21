export type Session = {
	username: string;
	csrf: string;
	expiresAt: string;
	onboarding: boolean;
};

export type Settings = { dashboardName: string; onboarding: boolean; hostname: string; version: string };
export type SessionRecord = { id: string; createdAt: string; expiresAt: string; current: boolean };
export type Audit = { action: string; target: string; outcome: string; at: string };
export type Overview = {
	sampledAt?: string | null;
	logicalCPUs?: number;
	ramTotal?: number | null;
	ramUsed?: number | null;
	diskTotal?: number | null;
	diskUsed?: number | null;
	hostname: string;
	distribution: string;
	uptimeSeconds: number | null;
	cpuPercent: number | null;
	ramPercent: number | null;
	diskPercent: number | null;
	networkReceived: number | null;
	networkSent: number | null;
	runningServices: number | null;
	projects: number | null;
	activeIncidents: number | null;
};
export type Entry = { name: string; path: string; type: string; size: number; mode: string; modifiedAt: string; uid?: number; gid?: number };
export type Service = { name: string; status: string; pid?: number; enabled?: boolean; kind: string; manageable: boolean };
export type InventoryItem = Service & { projectPath?: string; stack?: string; ports?: string[] };
export type CodexWindow = { usedPercent: number | null; windowDurationMins: number | null; resetsAt: number | null };
export type CodexBucket = { limitId: string; limitName?: string; primary?: CodexWindow; secondary?: CodexWindow };
export type CodexModel = {
	id: string;
	model: string;
	displayName: string;
	description: string;
	isDefault: boolean;
	defaultReasoningEffort?: string;
	supportedReasoningEfforts?: { reasoningEffort: string; description: string }[];
};
export type RAGChunk = { path: string; startLine: number; endLine: number; score: number; snippet: string };
export type RAGResult = {
	searchMode?: 'hybrid-local' | 'hybrid-model' | 'keyword-fallback';
	indexedFiles: number;
	totalBytes: number;
	totalChunks: number;
	truncated: boolean;
	query: string;
	chunks: RAGChunk[];
};
export type BuildUsage = {
	inputTokens: number;
	cachedInputTokens: number;
	outputTokens: number;
	reasoningOutputTokens: number;
	totalTokens: number;
	modelContextWindow?: number | null;
};
export type BuildFile = {
	path: string;
	action: 'upsert' | 'delete';
	content: string;
	status?: 'create' | 'update' | 'delete';
	currentContent?: string;
};
export type ProjectBuildResponse = {
	searchMode?: RAGResult['searchMode'];
	summary: string;
	model?: string;
	usage?: BuildUsage | null;
	context: RAGChunk[];
	files: BuildFile[];
};
export type ProjectApplyResponse = { applied: number; runtime: string; files: string[]; liveUrl?: string; deployError?: string; deploymentQueued?: boolean };
export type ProjectSummary = { name: string; path: string; runtime: string };
export type Project = ProjectSummary & { id: string | number; createdAt: string; liveUrl?: string; deployError?: string; deploymentQueued?: boolean };
export type Incident = { id: string; title: string; severity: string; status: string; summary: string; firstSeen: string; lastSeen: string; service?: string };
export type ProcessRAGReport = {
	searchMode: string;
	indexedDocs: number;
	totalBytes: number;
	totalChunks: number;
	truncated: boolean;
	query: string;
	chunks: RAGChunk[];
	capabilities: {
		manageableSystemd: boolean;
		canStart: boolean;
		canRestart: boolean;
		canCatalog: boolean;
		canWorkerRepair: boolean;
		canWorkload: boolean;
		projectId?: string;
		projectRuntime?: string;
	};
};
export type ProcessDiagnosisPlan = {
	id?: string;
	service: string;
	kind: string;
	action: string;
	executable: boolean;
	observedStatus: string;
	diagnosis: string;
	risk?: string;
	commands?: string[];
	checkCommand?: string;
	repair?: { command: string[]; check: string[] };
	expiresAt?: string;
	searchMode: string;
	ragChunks: RAGChunk[];
	logEvidence?: string;
	logStatus?: string;
	projectId?: string;
};
export type PendingAILogin = { verificationUrl: string; userCode: string };
export type AIStatus = {
	available: boolean;
	connected: boolean;
	inferenceVerified?: boolean;
	personalAccountAvailable: boolean;
	accountType?: 'chatgpt' | 'apiKey';
	pendingLogin?: PendingAILogin;
	loginError?: string;
	reason?: string;
};

export class APIError extends Error {
	constructor(public status: number, message: string, public details?: Record<string, unknown>) {
		super(message);
	}
}

let sessionToken: string | undefined;

export function setSessionToken(value?: string) {
	sessionToken = value;
}

export async function request(path: string, init: RequestInit = {}) {
	const method = init.method ?? 'GET';
	const headers = new Headers(init.headers);
	const token = sessionToken;
	if (!['GET', 'HEAD'].includes(method) && path !== '/login' && token) headers.set('X-CSRF-Token', token);
	const response = await fetch('/api' + path, { ...init, headers, credentials: 'same-origin', cache: 'no-store' });
	if (response.ok) return response;
	if (response.status === 401 && token && token === sessionToken && path !== '/login' && path !== '/session') {
		window.dispatchEvent(new Event('oppsai-session-ended'));
	}
	const body: unknown = await response.json().catch(() => null);
	const details = body && typeof body === 'object' && !Array.isArray(body) ? body as Record<string, unknown> : undefined;
	const fallback = response.status === 502
		? 'Gateway error (502). Check the OppsAi dashboard service and reverse proxy before retrying.'
		: 'Request failed (' + response.status + ')';
	throw new APIError(response.status, typeof details?.error === 'string' ? details.error : fallback, details);
}

export async function api<T = void>(path: string, method = 'GET', body?: unknown, signal?: AbortSignal): Promise<T> {
	const response = await request(path, {
		method, signal,
		...(body === undefined ? {} : {
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify(body)
		})
	});
	if (response.status === 204) return undefined as T;
	return response.json() as Promise<T>;
}

export function websocket(path: string) {
	const url = new URL('/api' + path, window.location.href);
	url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
	return new WebSocket(url);
}

export function errorMessage(error: unknown) {
	return error instanceof Error ? error.message : 'The operation failed.';
}

export function formatBytes(value?: number | null) {
	if (value == null) return '—';
	const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
	const exponent = value === 0 ? 0 : Math.max(0, Math.min(Math.floor(Math.log(Math.abs(value)) / Math.log(1024)), units.length - 1));
	return (value / 1024 ** exponent).toLocaleString(undefined, { maximumFractionDigits: 1 }) + ' ' + units[exponent];
}

export function formatDate(value: string) {
	const date = new Date(value);
	return Number.isNaN(date.valueOf()) ? '—' : date.toLocaleString();
}

export function pathParam(path: string) {
	return '?path=' + encodeURIComponent(path);
}

function isLoopbackHost(hostname: string): boolean {
	return (
		hostname === 'localhost' ||
		hostname.endsWith('.localhost') ||
		hostname === '127.0.0.1' ||
		hostname === '::1' ||
		hostname === '[::1]'
	);
}

export function safeLiveURL(
	value: string | undefined,
	projectId: string | number | undefined,
	dashboardLocation?: { host: string; hostname: string }
): string | undefined {
	if (!value) return undefined;
	const location =
		dashboardLocation ??
		(typeof window !== 'undefined'
			? { host: window.location.host, hostname: window.location.hostname }
			: undefined);
	if (!location?.host) return undefined;
	try {
		const url = new URL(value);
		if (url.username || url.password) return undefined;
		const hostClean = url.hostname.replace(/\.$/, '').toLowerCase();
		const dashboardHostClean = location.hostname.replace(/\.$/, '').toLowerCase();
		if (url.protocol === 'https:') {
			if (hostClean !== dashboardHostClean) return url.href;
			// Shared hosting is sandboxed by the server. Only permit the exact
			// project root on the configured dashboard host, never dashboard APIs.
			if (projectId === undefined || !/^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/.test(String(projectId))) return undefined;
			return url.host.toLowerCase() === location.host.toLowerCase() &&
				url.pathname === '/p/' + encodeURIComponent(projectId) + '/' &&
				!url.search && !url.hash ? url.href : undefined;
		}
		if (url.protocol === 'http:' && isLoopbackHost(hostClean) && url.port) {
			return url.host.toLowerCase() !== location.host.toLowerCase() ? url.href : undefined;
		}
		return undefined;
	} catch {
		return undefined;
	}
}
