export class APIError extends Error {
  constructor(message: string, readonly status: number, readonly requestId?: string, readonly code?: string) {
    super(message)
  }
}

async function request<T>(path: string, data?: object, signal?: AbortSignal) {
  const response = await fetch(`/api/v1${path}`, {
    credentials: 'same-origin',
    signal,
    ...(data && { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) }),
  })
  if (!response.ok) {
    const body = await response.json().catch(() => null)
    throw new APIError(body?.error?.message ?? `Request failed (HTTP ${response.status}).`, response.status,
      body?.error?.requestId, body?.error?.code)
  }
  if (response.status === 204) return undefined as T
  return await response.json() as T
}

type Credentials = { username: string; password: string }
type Identity = { username: string }
export type DiscoverySource = 'processes' | 'listeners' | 'services'
export type Session = Identity & {
  role: 'administrator' | 'viewer'
  permissions: Array<'session:read' | 'session:revoke' | 'password:change' | 'server:read' | 'setup:complete'>
  setupComplete: boolean
  discoverySources: DiscoverySource[] | null
  availableDiscoverySources: DiscoverySource[]
}
type Usage = { percent: number; usedBytes: number; totalBytes: number }
export type NetworkInterface = {
  index: number; name: string; up: boolean; loopback: boolean; mtu: number; addresses: string[] | null
}
export type Host = {
  hostname: string; os: string; architecture: string; listenAddress: string; uptimeSeconds: number | null; cpuPercent: number | null;
  memory: Usage | null; dataDisk: Usage | null;
  loadAverages: { oneMinute: number; fiveMinutes: number; fifteenMinutes: number } | null;
  networkInterfaces: NetworkInterface[] | null;
}
export type ProcessPage = {
  processes: Array<{ pid: number; name: string; state: string; cpuPercent: number | null; memoryBytes: number | null }>;
  nextAfterPid: number | null;
}
export type ListeningSocket = { family: 'ipv4' | 'ipv6' | 'dualStack'; address: string; port: number }
export type SystemService = {
  name: string; description?: string; loadState?: string; activeState?: string; subState?: string; unitFileState?: string
}
export type SystemServiceDetail = SystemService & {
  mainPid?: number; tasksCurrent?: number; memoryBytes?: number; cpuTimeSeconds?: number
}

export const api = {
  health: () => request<{ status: 'ok' }>('/health'),
  ready: () => request<{ status: 'ready' }>('/ready'),
  version: () => request<{ version: string }>('/version'),
  setupStatus: () => request<{ required: boolean }>('/setup'),
  validateSetupToken: (token: string) => request<void>('/setup/validate-token', { token }),
  setup: (body: Credentials & { token: string }) => request<{ required: false }>('/setup/administrator', body),
  completeSetup: (discoverySources?: DiscoverySource[]) => request<void>('/setup/complete', { discoverySources }),
  login: (body: Credentials) => request<Identity>('/auth/login', body),
  logout: () => request<void>('/auth/logout', {}),
  changePassword: (body: { currentPassword: string; newPassword: string }) => request<void>('/auth/password', body),
  session: () => request<Session>('/auth/session'),
  host: () => request<Host>('/server'),
  processes: (afterPid: number | null) => request<ProcessPage>(
    afterPid === null ? '/server/processes' : `/server/processes?afterPid=${afterPid}`,
  ),
  listeners: () => request<{ listeners: ListeningSocket[] }>('/server/listeners'),
  services: () => request<{ services: SystemService[] }>('/server/services'),
  serviceDetail: (name: string, signal: AbortSignal) => request<SystemServiceDetail>(
    `/server/services/detail?${new URLSearchParams({ name })}`, undefined, signal,
  ),
}
