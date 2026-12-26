import { useState, useEffect, useRef, useCallback, type FormEvent } from 'react';
import { useParams, Link, useNavigate, useSearchParams } from 'react-router-dom';
import {
  getApp, deleteApp, startApp, stopApp, restartApp, updateApp, uploadZip,
  getAppLogs, streamAppLogs, listEnvs, replaceEnvs, listDomains, addDomain, removeDomain,
  listDeployments, deployApp, rollbackDeployment, getDeploymentLogs, streamDeploymentLogs,
  rotateWebhookSecret, getSystemInfo, errMsg, findInvalidEnv,
  type App, type EnvVar, type DomainEntry, type Deployment, type SystemInfo,
} from '../api';
import { ExternalLinkIcon, ChevronIcon } from '../components/Icons';
import { toast } from '../components/toastBus';
import { relativeTime, exactTime, duration } from '../lib/time';
import { appUrl, serverHost } from '../lib/appUrl';
import { repoLabel } from '../lib/repo';
import ConfirmDialog from '../components/ConfirmDialog';
import DeployPanel, { type DeployState } from '../components/DeployPanel';
import EnvEditor from '../components/EnvEditor';
import Layout from '../components/Layout';
import LogViewer from '../components/LogViewer';

function formatMemory(mb: number): string {
  if (mb >= 1024) return `${(mb / 1024).toFixed(1)} GB`;
  if (mb > 0) return `${mb.toFixed(1)} MB`;
  return '—';
}

type Tab = 'overview' | 'logs' | 'deployments' | 'configuration';

const TAB_KEYS: Tab[] = ['overview', 'logs', 'deployments', 'configuration'];

function isTab(v: string | null): v is Tab {
  return !!v && (TAB_KEYS as string[]).includes(v);
}

export default function AppDetail() {
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const [app, setApp] = useState<App | null>(null);
  const [notFound, setNotFound] = useState(false);
  // The active tab lives in the URL so tabs survive refresh and can be
  // linked to directly (?tab=logs).
  const [searchParams, setSearchParams] = useSearchParams();
  const rawTab = searchParams.get('tab');
  const tab: Tab = isTab(rawTab) ? rawTab : 'overview';
  const setTab = (t: Tab) => {
    setSearchParams(t === 'overview' ? {} : { tab: t }, { replace: true });
  };
  const [logs, setLogs] = useState<string[]>([]);
  const [envs, setEnvs] = useState<EnvVar[]>([]);
  const [domains, setDomains] = useState<DomainEntry[]>([]);
  const [newDomain, setNewDomain] = useState('');
  const [envError, setEnvError] = useState('');
  const [domainError, setDomainError] = useState('');
  const [configError, setConfigError] = useState('');
  const [envsDirtySince, setEnvsDirtySince] = useState(false);
  const [envsEdited, setEnvsEdited] = useState(false);
  const [confirmingRotate, setConfirmingRotate] = useState(false);
  const [actionLoading, setActionLoading] = useState('');
  const [editing, setEditing] = useState(false);
  const [editName, setEditName] = useState('');
  const [editStartCmd, setEditStartCmd] = useState('');
  const [editBuildCmd, setEditBuildCmd] = useState('');
  const [editPort, setEditPort] = useState('');
  const [editRepoUrl, setEditRepoUrl] = useState('');
  const [editBranch, setEditBranch] = useState('');
  const [editWorkDir, setEditWorkDir] = useState('');
  const [editHealthPath, setEditHealthPath] = useState('');
  const [deployments, setDeployments] = useState<Deployment[]>([]);
  const [expandedDep, setExpandedDep] = useState<string | null>(null);
  const [expandedDepLines, setExpandedDepLines] = useState<string[]>([]);
  const [copied, setCopied] = useState(false);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [confirmingAction, setConfirmingAction] = useState<'stop' | 'restart' | null>(null);
  const [rollbackTarget, setRollbackTarget] = useState<Deployment | null>(null);
  const [system, setSystem] = useState<SystemInfo | null>(null);
  const [deployPanel, setDeployPanel] = useState<DeployState | null>(null);
  const deployStreamRef = useRef<EventSource | null>(null);

  useEffect(() => {
    getSystemInfo().then(setSystem).catch(() => { /* transient */ });
  }, []);

  const loadApp = useCallback(async () => {
    try {
      setApp(await getApp(id!));
    } catch (err) {
      if (errMsg(err).toLowerCase().includes('not found')) setNotFound(true);
    }
  }, [id]);

  const loadLogs = useCallback(async () => {
    try {
      const res = await getAppLogs(id!);
      setLogs(res.lines);
    } catch { /* transient */ }
  }, [id]);

  const loadEnvs = useCallback(async () => {
    try { setEnvs(await listEnvs(id!)); } catch { /* transient */ }
  }, [id]);

  const loadDomains = useCallback(async () => {
    try { setDomains(await listDomains(id!)); } catch { /* transient */ }
  }, [id]);

  const loadDeployments = useCallback(async () => {
    try { setDeployments(await listDeployments(id!)); } catch { /* transient */ }
  }, [id]);

  useEffect(() => {
    if (!id) return;
    loadApp();
    loadEnvs();
    loadDomains();
    loadDeployments();
    const metricInterval = setInterval(() => {
      loadApp();
      loadDeployments();
    }, 5000);
    return () => clearInterval(metricInterval);
  }, [id, loadApp, loadEnvs, loadDomains, loadDeployments]);

  /*
  Live deploy panel. followDeploy attaches to a deployment's SSE log
  stream; it is used both for deploys started here and for ones that
  arrive from outside (webhook pushes), which the poller below spots.
  */
  const followDeploy = useCallback((depId: string) => {
    deployStreamRef.current?.close();
    setDeployPanel({ depId, lines: [], status: 'running' });
    const source = streamDeploymentLogs(id!, depId);
    deployStreamRef.current = source;

    source.onmessage = e => {
      setDeployPanel(prev =>
        prev && prev.depId === depId
          ? { ...prev, lines: [...prev.lines.slice(-999), e.data] }
          : prev
      );
    };
    source.addEventListener('done', () => {
      source.close();
      listDeployments(id!).then(deps => {
        setDeployments(deps);
        const dep = deps.find(d => d.id === depId);
        setDeployPanel(prev => prev && prev.depId === depId
          ? { ...prev, status: dep?.status, detail: dep?.detail }
          : prev);
      }).catch(() => { /* transient */ });
      loadApp();
      loadLogs();
    });
    source.onerror = () => {
      // Stream dropped (proxy, restart); the poller keeps history fresh.
      source.close();
      setDeployPanel(prev => (prev && prev.depId === depId ? { ...prev, status: undefined } : prev));
    };
  }, [id, loadApp, loadLogs]);

  useEffect(() => () => deployStreamRef.current?.close(), []);

  // Attach to deploys started elsewhere (webhooks, another tab).
  useEffect(() => {
    const running = deployments.find(d => d.status === 'running');
    if (running && (!deployPanel || (deployPanel.depId !== running.id && deployPanel.status !== 'running'))) {
      followDeploy(running.id);
    }
  }, [deployments, deployPanel, followDeploy]);

  // App runtime logs stream live over SSE; fall back to polling if the
  // stream can't connect.
  useEffect(() => {
    if (!id) return;
    let pollInterval: ReturnType<typeof setInterval> | null = null;
    const source = streamAppLogs(id);

    source.onmessage = e => {
      setLogs(prev => [...prev.slice(-499), e.data]);
    };
    source.onerror = () => {
      source.close();
      if (!pollInterval) {
        loadLogs();
        pollInterval = setInterval(loadLogs, 3000);
      }
    };

    return () => {
      source.close();
      if (pollInterval) clearInterval(pollInterval);
    };
  }, [id, loadLogs]);

  async function handleAction(label: string, action: () => Promise<unknown>) {
    setActionLoading(label);
    try {
      await action();
      await loadApp();
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setActionLoading('');
    }
  }

  async function handleDeploy() {
    try {
      const res = await deployApp(id!);
      if (res.deployment_id) followDeploy(res.deployment_id);
      await loadDeployments();
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function handleUpload(file: File) {
    setActionLoading('upload');
    try {
      await uploadZip(id!, file);
      await handleDeploy();
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setActionLoading('');
    }
  }

  async function handleRollback() {
    if (!rollbackTarget) return;
    const target = rollbackTarget;
    setRollbackTarget(null);
    try {
      const res = await rollbackDeployment(id!, target.id);
      if (res.deployment_id) followDeploy(res.deployment_id);
      await loadDeployments();
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function toggleDeploymentLog(depId: string) {
    if (expandedDep === depId) {
      setExpandedDep(null);
      return;
    }
    try {
      const res = await getDeploymentLogs(id!, depId);
      setExpandedDepLines(res.lines);
      setExpandedDep(depId);
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function copyWebhookUrl() {
    if (!app) return;
    const url = `${window.location.origin}/hooks/${app.id}?secret=${app.webhook_secret}`;
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      toast('Could not copy. Copy the URL manually.', 'error');
    }
  }

  async function handleRotateSecret() {
    setConfirmingRotate(false);
    try {
      const res = await rotateWebhookSecret(id!);
      setApp(prev => (prev ? { ...prev, webhook_secret: res.webhook_secret } : prev));
      toast('Webhook secret regenerated. The old URL no longer works.');
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function handleDelete() {
    setConfirmingDelete(false);
    try {
      await deleteApp(id!);
      navigate('/');
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function saveEnvs(e: FormEvent) {
    e.preventDefault();
    setEnvError('');
    const toSave = envs.filter(e => e.key.trim() !== '');
    const invalid = findInvalidEnv(toSave);
    if (invalid) {
      setEnvError(invalid);
      return;
    }
    try {
      await replaceEnvs(id!, toSave);
      await loadEnvs();
      setEnvsEdited(false);
      if (app?.status === 'running') {
        setEnvsDirtySince(true);
        toast('Saved. Restart to apply the new environment.');
      } else {
        toast('Environment variables saved');
      }
    } catch (err) {
      setEnvError(errMsg(err));
    }
  }

  async function handleAddDomain(e: FormEvent) {
    e.preventDefault();
    const domain = newDomain.trim().toLowerCase();
    if (!domain) return;
    setDomainError('');
    try {
      await addDomain(id!, domain);
      setNewDomain('');
      await loadDomains();
      toast('Domain added. HTTPS turns on once its DNS points here.');
    } catch (err) {
      setDomainError(errMsg(err));
    }
  }

  async function handleRemoveDomain(domain: string) {
    setDomainError('');
    try {
      await removeDomain(id!, domain);
      await loadDomains();
      toast('Domain removed');
    } catch (err) {
      setDomainError(errMsg(err));
    }
  }

  function startEditing() {
    if (!app) return;
    setEditName(app.name);
    setEditStartCmd(app.start_command);
    setEditBuildCmd(app.build_command || '');
    setEditPort(String(app.port));
    setEditRepoUrl(app.repo_url || '');
    setEditBranch(app.branch || '');
    setEditWorkDir(app.work_dir || '');
    setEditHealthPath(app.health_path || '');
    setConfigError('');
    setEditing(true);
  }

  async function handleSaveConfig(e: FormEvent) {
    e.preventDefault();
    if (!app) return;
    setConfigError('');
    // These only take effect once the code is fetched and built again.
    const needsDeploy = editBranch !== (app.branch || '') || editRepoUrl !== (app.repo_url || '')
      || editBuildCmd !== (app.build_command || '');
    try {
      await updateApp(id!, {
        name: editName,
        start_command: editStartCmd,
        build_command: editBuildCmd,
        port: parseInt(editPort, 10) || undefined,
        repo_url: editRepoUrl || undefined,
        branch: editBranch || undefined,
        work_dir: editWorkDir || undefined,
        health_path: editHealthPath,
      });
      setEditing(false);
      await loadApp();
      toast(needsDeploy ? 'Saved. Deploy to apply it.' : 'Saved. Restart to apply it.');
    } catch (err) {
      setConfigError(errMsg(err));
    }
  }

  if (notFound) {
    return (
      <Layout title="Not found">
        <div className="container">
          <div className="empty-state fade-in">
            <p style={{ fontSize: 15, marginBottom: 8 }}>App not found</p>
            <p>It may have been deleted, or the link is stale.</p>
            <Link to="/" className="btn btn-primary btn-sm">
              Back to apps
            </Link>
          </div>
        </div>
      </Layout>
    );
  }

  if (!app) {
    return (
      <Layout>
        <div className="container">
          <div className="flex-center gap-sm" style={{ padding: '40px 0', justifyContent: 'center' }}>
            <span className="spinner" />
          </div>
        </div>
      </Layout>
    );
  }

  const url = appUrl(app, system);
  const host = serverHost(system);
  const deploying = deployPanel?.status === 'running';
  const status = deploying && app.status !== 'running' ? 'deploying' : app.status;
  const uploaded = !app.repo_url && !app.work_dir;
  const liveDeployId = deployments.find(d => d.status === 'success')?.id;

  const tabs: { key: Tab; label: string; count?: number }[] = [
    { key: 'overview', label: 'Overview' },
    { key: 'logs', label: 'Logs' },
    { key: 'deployments', label: 'Deployments', count: deployments.length },
    { key: 'configuration', label: 'Configuration' },
  ];

  return (
    <Layout title={app.name} crumb={app.name}>
      <div className="container fade-in">
        <div className="app-detail-header">
          <div className="app-detail-title">
            <div className="app-detail-name" title={app.name}>{app.name}</div>
            <div className="app-detail-meta">
              <span className={`badge badge-${status}`}>{status}</span>
              {app.status === 'running' && url && (
                <a className="app-url" href={url.href} target="_blank" rel="noreferrer">
                  {url.label}
                  <ExternalLinkIcon />
                </a>
              )}
            </div>
          </div>
          <div className="app-actions">
            {uploaded ? (
              <label className="btn btn-primary btn-sm">
                {actionLoading === 'upload' ? <span className="spinner" /> : 'Upload new version'}
                <input
                  type="file"
                  accept=".zip"
                  className="visually-hidden"
                  disabled={!!actionLoading || deploying}
                  onChange={e => {
                    const f = e.target.files?.[0];
                    e.target.value = '';
                    if (f) handleUpload(f);
                  }}
                />
              </label>
            ) : (
              <button className="btn btn-primary btn-sm" onClick={handleDeploy} disabled={!!actionLoading || deploying}>
                Deploy
              </button>
            )}
            {app.status !== 'running' ? (
              <button
                className="btn btn-secondary btn-sm"
                onClick={() => handleAction('start', () => startApp(id!))}
                disabled={!!actionLoading || deploying}
              >
                {actionLoading === 'start' ? <span className="spinner" /> : 'Start'}
              </button>
            ) : (
              <button
                className="btn btn-secondary btn-sm"
                onClick={() => setConfirmingAction('stop')}
                disabled={!!actionLoading}
              >
                {actionLoading === 'stop' ? <span className="spinner" /> : 'Stop'}
              </button>
            )}
            {app.status === 'running' && (
              <button
                className="btn btn-secondary btn-sm"
                onClick={() => setConfirmingAction('restart')}
                disabled={!!actionLoading}
              >
                {actionLoading === 'restart' ? <span className="spinner" /> : 'Restart'}
              </button>
            )}
          </div>
        </div>

        {deployPanel && (
          <DeployPanel deploy={deployPanel} app={app} url={url} onDismiss={() => setDeployPanel(null)} />
        )}

        {app.status === 'running' && app.port_check === 'mismatch' && (
          <div className="warning-banner">
            <span>
              Running, but nothing is listening on port {app.url_port}
              {app.listening_ports && app.listening_ports.length > 0
                ? `. The process is listening on ${app.listening_ports.join(', ')} instead`
                : ''}
              . Make sure the app reads the PORT environment variable.
            </span>
          </div>
        )}

        {envsDirtySince && app.status === 'running' && (
          <div className="warning-banner">
            <span>Environment changes are saved but the running process still has the old values.</span>
            <button
              className="btn btn-sm btn-secondary"
              onClick={() => { setEnvsDirtySince(false); setConfirmingAction('restart'); }}
            >
              Restart now
            </button>
          </div>
        )}

        <div className="tabs-wrap">
          <div
            className="tabs"
            role="tablist"
            aria-label="App sections"
            onKeyDown={e => {
              if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return;
              e.preventDefault();
              const idx = TAB_KEYS.indexOf(tab);
              const next = TAB_KEYS[(idx + (e.key === 'ArrowRight' ? 1 : TAB_KEYS.length - 1)) % TAB_KEYS.length];
              setTab(next);
              document.getElementById(`tab-${next}`)?.focus();
            }}
          >
            {tabs.map(t => (
              <button
                key={t.key}
                id={`tab-${t.key}`}
                role="tab"
                aria-selected={tab === t.key}
                aria-controls="app-tabpanel"
                tabIndex={tab === t.key ? 0 : -1}
                className={`tab ${tab === t.key ? 'tab-active' : ''}`}
                onClick={() => setTab(t.key)}
              >
                {t.label}
                {t.count !== undefined && t.count > 0 && <span className="tab-count">{t.count}</span>}
              </button>
            ))}
          </div>
        </div>

        <div id="app-tabpanel" role="tabpanel" aria-labelledby={`tab-${tab}`}>

        {tab === 'overview' && (
          <>
            {app.status === 'running' ? (
              <div className="metrics-bar fade-in">
                <div className="metrics-bar-item">
                  <span className="metrics-bar-value">{app.cpu_percent}%</span>
                  <span className="metrics-bar-label">CPU</span>
                </div>
                <div className="metrics-bar-item">
                  <span className="metrics-bar-value">{formatMemory(app.memory_mb)}</span>
                  <span className="metrics-bar-label">Memory</span>
                </div>
              </div>
            ) : !deploying && deployPanel?.status !== 'failed' && (
              <div className="list-empty flex-center gap-md" style={{ flexWrap: 'wrap', marginBottom: 24 }}>
                <span>
                  {app.status === 'crashed'
                    ? 'The app kept crashing, so flightdeck stopped restarting it. The reason is at the end of the logs.'
                    : 'The app is stopped.'}
                </span>
                {app.status === 'crashed' && (
                  <button className="btn btn-sm btn-secondary" onClick={() => setTab('logs')}>View logs</button>
                )}
              </div>
            )}

            <dl className="facts">
              {url && app.status !== 'stopped' && (
                <div>
                  <dt>Address</dt>
                  <dd>
                    <a href={url.href} target="_blank" rel="noreferrer">{url.label}</a>
                    {host && url.label !== `${host}:${app.url_port}` && (
                      <span className="fact-note">also {host}:{app.url_port}</span>
                    )}
                  </dd>
                </div>
              )}
              <div>
                <dt>Source</dt>
                <dd>{app.repo_url ? `${repoLabel(app.repo_url)} (${app.branch})` : app.work_dir || 'Uploaded files'}</dd>
              </div>
              {deployments[0] && (
                <div>
                  <dt>Last deploy</dt>
                  <dd>
                    {relativeTime(deployments[0].started_at)}, {deployments[0].status}
                    {deployments[0].commit_msg && <span className="fact-note">{deployments[0].commit_msg}</span>}
                  </dd>
                </div>
              )}
              {domains.length === 0 && (
                <div>
                  <dt>Domain</dt>
                  <dd><button className="btn-link" onClick={() => setTab('configuration')}>Add your own, with HTTPS</button></dd>
                </div>
              )}
              {app.repo_url && !deployments.some(d => d.triggered_by === 'webhook') && (
                <div>
                  <dt>Auto deploy</dt>
                  <dd><button className="btn-link" onClick={() => setTab('configuration')}>Deploy on every push</button></dd>
                </div>
              )}
            </dl>

            {logs.length > 0 && !deploying && (
              <div className="section">
                <div className="section-header">
                  <h2 className="section-title">Recent logs</h2>
                  <button className="btn btn-text" onClick={() => setTab('logs')}>All logs</button>
                </div>
                <pre className="log-output log-tail">{logs.slice(-8).join('\n')}</pre>
              </div>
            )}
          </>
        )}

        {tab === 'logs' && (
          <LogViewer
            lines={logs}
            filename={`${app.name}.log`}
            emptyText="Waiting for output..."
            capNotice={logs.length >= 500 ? 'Showing the last 500 lines. Download for the full file.' : undefined}
          />
        )}

        {tab === 'deployments' && (
          deployments.length > 0 ? (
            <div className="section">
              {deployments.map(d => (
                <DeploymentRow
                  key={d.id}
                  d={d}
                  isLive={d.id === liveDeployId}
                  expanded={expandedDep === d.id}
                  expandedLines={expandedDepLines}
                  appName={app.name}
                  onToggleLog={toggleDeploymentLog}
                  onRollback={setRollbackTarget}
                  canRollback={d.status === 'success' && !!d.commit_sha && d.id !== liveDeployId}
                />
              ))}
            </div>
          ) : (
            <p className="list-empty">
              No deployments yet.
            </p>
          )
        )}

        {tab === 'configuration' && (
          <>
            <div className="section">
              <div className="section-header">
                <h2 className="section-title">Configuration</h2>
                {!editing && <button className="btn btn-secondary btn-sm" onClick={startEditing}>Edit</button>}
              </div>
              {editing ? (
                <form onSubmit={handleSaveConfig}>
                  <div className="config-grid">
                    <div className="form-group">
                      <label htmlFor="edit-name">App name</label>
                      <input id="edit-name" value={editName} onChange={e => setEditName(e.target.value)} />
                    </div>
                    <div className="form-group">
                      <label htmlFor="edit-start">Start command</label>
                      <input id="edit-start" value={editStartCmd} onChange={e => setEditStartCmd(e.target.value)} />
                    </div>
                    <div className="form-group">
                      <label htmlFor="edit-build">Build command</label>
                      <input id="edit-build" value={editBuildCmd} onChange={e => setEditBuildCmd(e.target.value)} placeholder="e.g. npm install" />
                    </div>
                    <div className="form-group">
                      <label htmlFor="edit-port">Port</label>
                      <input id="edit-port" value={editPort} onChange={e => setEditPort(e.target.value.replace(/\D/g, ''))} placeholder="e.g. 3000" />
                    </div>
                    <div className="form-group">
                      <label htmlFor="edit-repo">Repository URL</label>
                      <input id="edit-repo" value={editRepoUrl} onChange={e => setEditRepoUrl(e.target.value)} placeholder="https://github.com/..." />
                    </div>
                    <div className="form-group">
                      <label htmlFor="edit-branch">Branch</label>
                      <input id="edit-branch" value={editBranch} onChange={e => setEditBranch(e.target.value)} placeholder="main" />
                    </div>
                    {app.work_dir && (
                      <div className="form-group">
                        <label htmlFor="edit-workdir">Working directory</label>
                        <input id="edit-workdir" value={editWorkDir} onChange={e => setEditWorkDir(e.target.value)} placeholder="/home/deploy/my-app" />
                      </div>
                    )}
                    <div className="form-group">
                      <label htmlFor="edit-health">Health check path</label>
                      <input id="edit-health" value={editHealthPath} onChange={e => setEditHealthPath(e.target.value)} placeholder="/health" />
                      <p className="form-hint">Enables zero-downtime deploys. Your app must listen on $PORT.</p>
                    </div>
                  </div>
                  {configError && <p className="error-msg">{configError}</p>}
                  <div className="flex gap-sm mt-sm">
                    <button type="submit" className="btn btn-primary btn-sm">Save</button>
                    <button type="button" className="btn btn-secondary btn-sm" onClick={() => setEditing(false)}>Cancel</button>
                  </div>
                </form>
              ) : (
                <div className="config-grid">
                  <div className="config-item">
                    <span className="config-item-label">Start command</span>
                    <span className="config-item-value">{app.start_command}</span>
                  </div>
                  {app.build_command && (
                    <div className="config-item">
                      <span className="config-item-label">Build command</span>
                      <span className="config-item-value">{app.build_command}</span>
                    </div>
                  )}
                  <div className="config-item">
                    <span className="config-item-label">Source</span>
                    <span className="config-item-value">
                      {app.repo_url
                        ? `${app.repo_url} (${app.branch || 'main'})`
                        : app.work_dir || 'Local / uploaded'}
                    </span>
                  </div>
                  <div className="config-item">
                    <span className="config-item-label">Port</span>
                    <span className="config-item-value">{app.port}</span>
                  </div>
                  {app.health_path && (
                    <div className="config-item">
                      <span className="config-item-label">Health check</span>
                      <span className="config-item-value">{app.health_path} (zero-downtime deploys on)</span>
                    </div>
                  )}
                </div>
              )}
            </div>

            <div className="section">
              <h2 className="section-title">Environment Variables</h2>
              <form onSubmit={saveEnvs}>
                {envs.length === 0 && (
                  <p className="list-empty">No variables yet. They are passed to the app when it builds and starts.</p>
                )}
                <EnvEditor envs={envs} onChange={next => { setEnvs(next); setEnvsEdited(true); }} />
                {envError && <p className="error-msg">{envError}</p>}
                <div className="flex gap-sm mt-md" hidden={!envsEdited}>
                  <button type="submit" className="btn btn-primary btn-sm">Save changes</button>
                </div>
              </form>
            </div>

            <div className="section">
              <h2 className="section-title">Domains</h2>
              {domains.length === 0 && (
                <p className="list-empty">
                  {host
                    ? <>Point an A record at <code>{host}</code>, then add the domain here. HTTPS is automatic.</>
                    : 'Point a DNS A record at this server, then add the domain here. HTTPS is automatic.'}
                </p>
              )}
              {domains.map(d => (
                <div key={d.id} className="domain-row">
                  <span>{d.domain}</span>
                  <button className="btn btn-ghost btn-sm" onClick={() => handleRemoveDomain(d.domain)}>Remove</button>
                </div>
              ))}
              {system && !system.caddy.running && (
                <p className="error-msg">Caddy isn't running, so domains can't be served. <Link to="/">Set it up</Link> first.</p>
              )}
              {domainError && <p className="error-msg">{domainError}</p>}
              <form onSubmit={handleAddDomain} className="flex gap-sm mt-sm">
                <input placeholder="example.com" aria-label="Domain" value={newDomain} onChange={e => setNewDomain(e.target.value)} style={{ flex: 1 }} />
                <button type="submit" className="btn btn-primary btn-sm" disabled={!newDomain.trim() || !system?.caddy.running}>Add domain</button>
              </form>
            </div>

            {app.webhook_secret && app.repo_url && (
              <div className="section">
                <h2 className="section-title">Push to Deploy</h2>
                <p className="form-hint" style={{ marginBottom: 8 }}>
                  Add this URL as a webhook in your GitHub repo (Settings, Webhooks) with content type
                  application/json. Every push to <code>{app.branch || 'main'}</code> then deploys.
                </p>
                <div className="webhook-row">
                  <code className="webhook-url">{window.location.origin}/hooks/{app.id}?secret={'•'.repeat(12)}</code>
                  <button className="btn btn-secondary btn-sm" onClick={copyWebhookUrl}>
                    {copied ? 'Copied' : 'Copy URL'}
                  </button>
                  <button className="btn btn-ghost btn-sm" onClick={() => setConfirmingRotate(true)}>
                    Regenerate
                  </button>
                </div>
              </div>
            )}

            <div className="section">
              <h2 className="section-title">Danger Zone</h2>
              <div className="danger-zone">
                <div className="danger-zone-text">
                  <div className="danger-zone-title">Delete this app</div>
                  {app.work_dir
                    ? 'Stops the app and removes it from flightdeck. Your directory stays on the server.'
                    : 'Stops the app and removes it from flightdeck, including its app directory and logs.'}
                </div>
                <button className="btn btn-danger btn-sm" onClick={() => setConfirmingDelete(true)}>Delete app</button>
              </div>
            </div>
          </>
        )}
        </div>
      </div>

      <ConfirmDialog
        open={rollbackTarget !== null}
        title={`Roll back to ${rollbackTarget?.commit_sha.slice(0, 7)}?`}
        message={`The working tree is reset to "${rollbackTarget?.commit_msg || rollbackTarget?.commit_sha.slice(0, 7)}" and the app restarts${app.health_path ? ' with zero downtime' : ''}. The next deploy returns to the branch tip.`}
        confirmLabel="Roll back"
        onConfirm={handleRollback}
        onCancel={() => setRollbackTarget(null)}
      />

      <ConfirmDialog
        open={confirmingAction !== null}
        title={confirmingAction === 'stop' ? `Stop ${app.name}?` : `Restart ${app.name}?`}
        message={confirmingAction === 'stop'
          ? 'The app goes offline until you start it again. Anything it is serving right now is interrupted.'
          : 'The app restarts with its current configuration. There is a brief moment of downtime.'}
        confirmLabel={confirmingAction === 'stop' ? 'Stop app' : 'Restart app'}
        onConfirm={() => {
          const action = confirmingAction;
          setConfirmingAction(null);
          if (action === 'stop') handleAction('stop', () => stopApp(id!));
          if (action === 'restart') handleAction('restart', () => restartApp(id!));
        }}
        onCancel={() => setConfirmingAction(null)}
      />

      <ConfirmDialog
        open={confirmingRotate}
        title="Regenerate webhook secret?"
        message="The current webhook URL stops working immediately. Update GitHub or your CI with the new URL after regenerating."
        confirmLabel="Regenerate"
        danger
        onConfirm={handleRotateSecret}
        onCancel={() => setConfirmingRotate(false)}
      />

      <ConfirmDialog
        open={confirmingDelete}
        title={`Delete ${app.name}?`}
        message={app.work_dir
          ? 'This stops the app and removes it from flightdeck. Your directory on the server is left untouched.'
          : 'This stops the app and removes it from flightdeck, including its app directory and logs.'}
        confirmLabel="Delete app"
        danger
        onConfirm={handleDelete}
        onCancel={() => setConfirmingDelete(false)}
      />
    </Layout>
  );
}

interface DeploymentRowProps {
  d: Deployment;
  isLive: boolean;
  expanded: boolean;
  expandedLines: string[];
  appName: string;
  canRollback: boolean;
  onToggleLog: (depId: string) => void;
  onRollback: (d: Deployment) => void;
}

/*
The whole row is one affordance: click to expand the captured log.
Roll back lives inside the expansion, next to the log it would revert
to, instead of crowding every row with a destructive ghost button.
*/
function DeploymentRow({ d, isLive, expanded, expandedLines, appName, canRollback, onToggleLog, onRollback }: DeploymentRowProps) {
  const dur = duration(d.started_at, d.finished_at);
  const message = d.commit_msg || (d.detail ? d.detail.split('\n')[0] : '');
  return (
    <div>
      <button
        type="button"
        className="deployment-row"
        aria-expanded={expanded}
        onClick={() => onToggleLog(d.id)}
      >
        <span className={`badge badge-${d.status === 'success' ? 'running' : d.status === 'failed' ? 'crashed' : 'deploying'}`}>
          {d.status}
        </span>
        {isLive && <span className="badge badge-running" title="This deployment is currently serving">live</span>}
        <span className="deployment-trigger">{d.triggered_by}</span>
        <span className="deployment-msg" title={message}>{message}</span>
        {d.commit_sha && (
          <span className="deployment-commit" title={d.commit_sha}>{d.commit_sha.slice(0, 7)}</span>
        )}
        <span className="deployment-time" title={exactTime(d.started_at)}>{relativeTime(d.started_at)}</span>
        {dur && <span className="deployment-time">{dur}</span>}
        <span className={`deployment-chevron ${expanded ? 'deployment-chevron-open' : ''}`} aria-hidden="true">
          <ChevronIcon />
        </span>
      </button>
      {expanded && (
        <div className="deployment-expanded">
          <LogViewer
            lines={expandedLines}
            filename={`${appName}-deploy.log`}
            emptyText="No log was captured for this deployment (it predates deploy logging)."
            compact
          />
          {canRollback && (
            <div className="deployment-expanded-actions">
              <button className="btn btn-secondary btn-sm" onClick={() => onRollback(d)}>
                Roll back to this deployment
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
