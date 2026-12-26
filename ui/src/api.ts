const BASE = '/api';

export function errMsg(err: unknown): string {
  return err instanceof Error ? err.message : 'Something went wrong';
}

function getToken(): string | null {
  return localStorage.getItem('token');
}

export function setToken(token: string) {
  localStorage.setItem('token', token);
}

export function clearToken() {
  localStorage.removeItem('token');
}

export function isAuthenticated(): boolean {
  return !!getToken();
}

/*
Connectivity bus: request() reports whether the server is reachable and
the shared Layout shows a banner while it isn't. Background pollers
otherwise swallow network errors silently.
*/
let connListener: ((offline: boolean) => void) | null = null;
let isOffline = false;

export function subscribeConnectivity(fn: ((offline: boolean) => void) | null) {
  connListener = fn;
  fn?.(isOffline);
}

function setOffline(v: boolean) {
  if (isOffline !== v) {
    isOffline = v;
    connListener?.(v);
  }
}

export const SESSION_EXPIRED_KEY = 'session_expired';

// needsAuth: a git token would probably fix this.
export class ApiError extends Error {
  needsAuth: boolean;
  constructor(message: string, needsAuth: boolean) {
    super(message);
    this.needsAuth = needsAuth;
  }
}

async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...((options.headers as Record<string, string>) || {}),
  };

  const token = getToken();
  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }

  let res: Response;
  try {
    res = await fetch(`${BASE}${path}`, { ...options, headers });
  } catch (err) {
    setOffline(true);
    throw err instanceof TypeError ? new Error("Can't reach the server") : err;
  }
  setOffline(false);

  // A 401 on a normal call means the session expired; a 401 from the
  // login endpoint itself is just wrong credentials and stays inline.
  if (res.status === 401 && path !== '/auth/login') {
    clearToken();
    sessionStorage.setItem(SESSION_EXPIRED_KEY, '1');
    window.location.href = '/login';
    throw new Error('Session expired');
  }

  const data = await res.json();
  if (!res.ok) {
    throw new ApiError(data.error || 'Request failed', !!data.needs_auth);
  }
  return data as T;
}

export const getSetupStatus = () =>
  request<{ needs_setup: boolean }>('/setup/status');

export const completeSetup = (setupCode: string, username: string, password: string) =>
  request<{ token: string }>('/setup', {
    method: 'POST',
    body: JSON.stringify({ setup_code: setupCode, username, password }),
  });

export const login = (username: string, password: string) =>
  request<{ token: string }>('/auth/login', {
    method: 'POST',
    body: JSON.stringify({ username, password }),
  });

export const changePassword = (current: string, newPassword: string) =>
  request('/auth/password', {
    method: 'POST',
    body: JSON.stringify({ current, new: newPassword }),
  });

export interface App {
  id: string;
  name: string;
  port: number;
  // Port the app is actually serving on right now; after a zero-downtime
  // deploy this can be the standby port, so links should use it.
  url_port: number;
  start_command: string;
  build_command: string;
  work_dir: string;
  webhook_secret: string;
  health_path: string;
  status: string;
  repo_url: string | null;
  branch: string | null;
  domains: string[];
  cpu_percent: number;
  memory_mb: number;
  created_at: string;
  last_deploy_at?: string;
  last_deploy_status?: string;
  last_deploy_msg?: string;
  // "ok" | "mismatch"; absent when unknown (stopped or just started).
  port_check?: string;
  listening_ports?: number[];
}

export const listApps = () => request<App[]>('/apps');
export const getApp = (id: string) => request<App>(`/apps/${id}`);
export const deleteApp = (id: string) => request(`/apps/${id}`, { method: 'DELETE' });
export const startApp = (id: string) => request(`/apps/${id}/start`, { method: 'POST' });
export const stopApp = (id: string) => request(`/apps/${id}/stop`, { method: 'POST' });
export const restartApp = (id: string) => request(`/apps/${id}/restart`, { method: 'POST' });
export const getAppLogs = (id: string, lines = 100) =>
  request<{ lines: string[] }>(`/apps/${id}/logs?lines=${lines}`);

/*
Live log tail over Server-Sent Events. EventSource can't set headers,
so the JWT rides along as a query parameter.
*/
export function streamAppLogs(id: string): EventSource {
  const token = getToken() || '';
  return new EventSource(`${BASE}/apps/${id}/logs/stream?token=${encodeURIComponent(token)}`);
}

export interface Deployment {
  id: string;
  triggered_by: string;
  status: 'running' | 'success' | 'failed';
  detail: string;
  commit_sha: string;
  commit_msg: string;
  started_at: string;
  finished_at: string | null;
  // The version the app runs now.
  live?: boolean;
}

export const listDeployments = (id: string) =>
  request<Deployment[]>(`/apps/${id}/deployments`);

export interface RecentDeployment extends Deployment {
  app_id: string;
  app_name: string;
}

// The newest deployments across all apps.
export const listRecentDeployments = () => request<RecentDeployment[]>('/deployments');

export const deployApp = (id: string) =>
  request<{ deployment_id: string }>(`/apps/${id}/deploy`, { method: 'POST' });

export const rollbackDeployment = (appId: string, depId: string) =>
  request<{ deployment_id: string }>(`/apps/${appId}/deployments/${depId}/rollback`, { method: 'POST' });

export const getDeploymentLogs = (appId: string, depId: string) =>
  request<{ lines: string[]; running: boolean }>(`/apps/${appId}/deployments/${depId}/logs`);

/*
Live deploy output over SSE. The server sends an "event: done" when the
deploy finishes so the client can close instead of reconnecting.
*/
export function streamDeploymentLogs(appId: string, depId: string): EventSource {
  const token = getToken() || '';
  return new EventSource(`${BASE}/apps/${appId}/deployments/${depId}/logs/stream?token=${encodeURIComponent(token)}`);
}

export const createSampleApp = () => request<App>('/apps/sample', { method: 'POST' });

export const createApp = (data: {
  name: string;
  start_command: string;
  build_command?: string;
  port?: number;
  repo_url?: string;
  branch?: string;
  work_dir?: string;
  health_path?: string;
}) => request<App>('/apps', { method: 'POST', body: JSON.stringify(data) });

export const updateApp = (id: string, data: {
  name?: string;
  start_command?: string;
  build_command?: string;
  port?: number;
  repo_url?: string;
  branch?: string;
  work_dir?: string;
  health_path?: string;
}) => request<App>(`/apps/${id}`, { method: 'PUT', body: JSON.stringify(data) });

export const rotateWebhookSecret = (appId: string) =>
  request<{ webhook_secret: string }>(`/apps/${appId}/webhook-secret`, { method: 'POST' });

async function sendZip<T>(path: string, file: File): Promise<T> {
  const form = new FormData();
  form.append('file', file);
  const res = await fetch(`${BASE}${path}`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${getToken()}` },
    body: form,
  });
  const data = await res.json();
  if (!res.ok) throw new Error(data.error || 'Upload failed');
  return data as T;
}

export const uploadZip = (appId: string, file: File) =>
  sendZip<{ message: string }>(`/apps/${appId}/upload`, file);

// What the server worked out about some code that isn't an app yet.
export interface Detected {
  runtime: string;
  label: string;
  build_command: string;
  start_command: string;
  branch: string;
  runtime_ready: boolean;
}

export const detectRepo = (repoUrl: string) =>
  request<Detected>('/detect', { method: 'POST', body: JSON.stringify({ repo_url: repoUrl }) });
export const detectFolder = (workDir: string) =>
  request<Detected>('/detect', { method: 'POST', body: JSON.stringify({ work_dir: workDir }) });
export const detectZip = (file: File) => sendZip<Detected>('/detect', file);

export const installRuntime = (name: string) =>
  request<{ message: string; output: string }>('/system/install', {
    method: 'POST',
    body: JSON.stringify({ name }),
  });

export interface EnvVar {
  key: string;
  value: string;
}

/*
Mirrors the server-side rule: keys must be valid shell identifiers. Returns an error
message for the first invalid entry, or null.
*/
export function findInvalidEnv(envs: EnvVar[]): string | null {
  for (const e of envs) {
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(e.key)) {
      return `Invalid variable name "${e.key}": use letters, digits, and underscores, and don't start with a digit`;
    }
    if (/[\n\r]/.test(e.value)) {
      return `Value of "${e.key}" must not contain newlines`;
    }
  }
  return null;
}

export const listEnvs = (appId: string) => request<EnvVar[]>(`/apps/${appId}/envs`);
export const replaceEnvs = (appId: string, envs: EnvVar[]) =>
  request(`/apps/${appId}/envs`, { method: 'PUT', body: JSON.stringify(envs) });

export interface DomainEntry {
  id: string;
  domain: string;
}

export const listDomains = (appId: string) => request<DomainEntry[]>(`/apps/${appId}/domains`);
export const addDomain = (appId: string, domain: string) =>
  request<DomainEntry>(`/apps/${appId}/domains`, {
    method: 'POST',
    body: JSON.stringify({ domain }),
  });
export const removeDomain = (appId: string, domain: string) =>
  request(`/apps/${appId}/domains/${domain}`, { method: 'DELETE' });

export interface Settings {
  panel_domain: string | null;
  admin_username: string;
  has_git_token: boolean;
  notify_discord: string;
  notify_telegram_token: string;
  notify_telegram_chat: string;
  notify_webhook: string;
}

export const updateNotifications = (data: {
  discord: string;
  telegram_token: string;
  telegram_chat: string;
  webhook: string;
}) => request('/settings/notifications', { method: 'PUT', body: JSON.stringify(data) });

export const testNotifications = () =>
  request('/settings/notifications/test', { method: 'POST' });

export interface RuntimeInfo {
  name: string;
  version: string;
  installed: boolean;
}

export interface CaddyStatus {
  running: boolean;
  version?: string;
}

export interface SystemInfo {
  runtimes: RuntimeInfo[];
  caddy: CaddyStatus;
  os: string;
  arch: string;
  server_ip: string;
  version: string;
}

export const getSettings = () => request<Settings>('/settings');
export const updatePanelDomain = (domain: string) =>
  request('/settings/domain', { method: 'PUT', body: JSON.stringify({ domain }) });
export const updateGitToken = (token: string) =>
  request('/settings/git-token', { method: 'PUT', body: JSON.stringify({ token }) });
export const getSystemInfo = () => request<SystemInfo>('/system');

export interface ApiToken {
  id: string;
  name: string;
  scope: string;
  created_at: string;
  last_used: string | null;
}

export interface CreatedApiToken {
  id: string;
  name: string;
  scope: string;
  token: string;
}

export const listApiTokens = () => request<ApiToken[]>('/tokens');
export const createApiToken = (name: string, scope: string) =>
  request<CreatedApiToken>('/tokens', {
    method: 'POST',
    body: JSON.stringify({ name, scope }),
  });
export const deleteApiToken = (id: string) => request(`/tokens/${id}`, { method: 'DELETE' });

export interface ServerSnapshot {
  cpu_percent: number;
  memory_used_mb: number;
  memory_total_mb: number;
  disk_used_mb: number;
  disk_total_mb: number;
  timestamp: string;
}

export interface AppSample {
  cpu_percent: number;
  memory_mb: number;
  timestamp: string;
}

// Both cover the last hour, one sample every 30 seconds.
export const getServerMetrics = () => request<{ snapshots: ServerSnapshot[] }>('/system/metrics');
export const getAppMetrics = (id: string) => request<{ samples: AppSample[] }>(`/apps/${id}/metrics`);

export interface Problem {
  app?: string;
  message: string;
  // Visitors can't reach the app.
  down?: boolean;
  // The app's own words, from its log.
  reason?: string;
  missing_env?: string;
  last_good?: { id: string; commit_sha: string; commit_msg: string };
}

export interface Status {
  healthy: boolean;
  problems: Problem[];
  server?: ServerSnapshot;
  server_ip: string;
  caddy: { running: boolean };
}

export const getStatus = () => request<Status>('/status');

// What the dashboard needs to picture an app.
export interface Face {
  kind: 'page' | 'text' | '';
  embed: boolean;
  title?: string;
  color?: string;
  text?: string;
  error_code?: number;
}

export const getFace = (id: string) => request<Face>(`/apps/${id}/face`);
