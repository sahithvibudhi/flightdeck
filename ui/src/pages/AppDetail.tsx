import { useState, useEffect, useRef, useCallback } from 'react';
import { useParams, Link, useSearchParams } from 'react-router-dom';
import {
  getApp, startApp, stopApp, restartApp, uploadZip, getAppLogs, streamAppLogs, getStatus, getAppMetrics,
  listDeployments, deployApp, rollbackDeployment, streamDeploymentLogs, errMsg,
  type App, type Deployment, type Status,
} from '../api';
import { toast } from '../components/toastBus';
import { relativeTime, exactTime, parseTimestamp, duration } from '../lib/time';
import { memory } from '../lib/format';
import { calmMood, type Mood } from '../lib/mood';
import { appUrl } from '../lib/appUrl';
import { repoLabel } from '../lib/repo';
import ConfirmDialog from '../components/ConfirmDialog';
import Layout from '../components/Layout';
import Hills, { type HillSample, type HillMark } from '../components/Hills';
import SiteWindow from '../components/SiteWindow';
import LogViewer from '../components/LogViewer';
import DeployHistory from '../components/DeployHistory';
import AppSettings from '../components/AppSettings';
import { LaunchHero, LaunchDeck, type DeployState } from '../components/Launch';
import { FixButtons, SetEnvForm } from '../components/Fixes';

type Tab = 'overview' | 'logs' | 'deployments' | 'configuration';

const TABS: { key: Tab; label: string }[] = [
  { key: 'overview', label: 'Overview' },
  { key: 'logs', label: 'Logs' },
  { key: 'deployments', label: 'Deploys' },
  { key: 'configuration', label: 'Settings' },
];

export default function AppDetail() {
  const { id } = useParams<{ id: string }>();
  const [app, setApp] = useState<App | null>(null);
  const [notFound, setNotFound] = useState(false);
  // The section lives in the URL so it survives refresh and can be
  // linked to directly (?tab=logs).
  const [searchParams, setSearchParams] = useSearchParams();
  const tab: Tab = TABS.find(t => t.key === searchParams.get('tab'))?.key || 'overview';
  const setTab = (t: string) => {
    setSearchParams(t === 'overview' ? {} : { tab: t }, { replace: true });
    window.scrollTo(0, 0);
  };
  const [status, setStatus] = useState<Status | null>(null);
  const [samples, setSamples] = useState<HillSample[]>([]);
  const [logs, setLogs] = useState<string[]>([]);
  const [deployments, setDeployments] = useState<Deployment[]>([]);
  const [actionLoading, setActionLoading] = useState('');
  const [confirmingStop, setConfirmingStop] = useState(false);
  const [rollbackTarget, setRollbackTarget] = useState<Deployment | null>(null);
  const [deployPanel, setDeployPanel] = useState<DeployState | null>(null);
  const deployStreamRef = useRef<EventSource | null>(null);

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

  const loadDeployments = useCallback(async () => {
    try { setDeployments(await listDeployments(id!)); } catch { /* transient */ }
  }, [id]);

  const loadStatus = useCallback(async () => {
    try {
      const [st, m] = await Promise.all([getStatus(), getAppMetrics(id!)]);
      setStatus(st);
      setSamples(m.samples.map(s => ({
        at: parseTimestamp(s.timestamp)?.getTime() ?? 0, cpu: s.cpu_percent, mem: s.memory_mb,
      })));
    } catch { /* transient */ }
  }, [id]);

  useEffect(() => {
    if (!id) return;
    const load = () => {
      loadApp();
      loadDeployments();
      loadStatus();
    };
    load();
    const metricInterval = setInterval(load, 5000);
    return () => clearInterval(metricInterval);
  }, [id, loadApp, loadDeployments, loadStatus]);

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
      loadStatus();
      loadLogs();
    });
    source.onerror = () => {
      // Stream dropped (proxy, restart); the poller keeps history fresh.
      source.close();
      setDeployPanel(prev => (prev && prev.depId === depId ? { ...prev, status: undefined } : prev));
    };
  }, [id, loadApp, loadStatus, loadLogs]);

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
      await Promise.all([loadApp(), loadStatus()]);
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

  if (notFound) {
    return (
      <Layout
        title="Not found"
        mood={calmMood()}
        hero={
          <div className="hero-home">
            <h1>No such app</h1>
            <p className="lead">It may have been deleted, or the link is old.</p>
            <div className="actions"><Link to="/" className="btn btn-main">All apps</Link></div>
          </div>
        }
      />
    );
  }

  if (!app) return <Layout mood={calmMood()} hero={<div className="hero-app" />} />;

  const url = appUrl(app, status);
  const deploying = deployPanel?.status === 'running';
  const problem = status?.problems.find(p => p.app === app.name);
  const down = !deploying && !!problem?.down;
  const uploaded = !app.repo_url && !app.work_dir;
  const good = deployments.filter(d => d.status === 'success');
  const live = good[0];
  const lastTook = live ? duration(live.started_at, live.finished_at) : '';
  const launching = tab === 'overview' && deployPanel;
  // The sun is up when a deploy lands, whatever the hour. An app that never
  // worked is still being set up; a red sky is for something people used.
  const mood: Mood = deploying ? 'dawn' : launching && deployPanel.status === 'success' && !down ? 'day' : down ? (live ? 'storm' : 'dawn') : calmMood();

  const marks: HillMark[] = deployments.map(d => ({
    id: d.id,
    at: parseTimestamp(d.started_at)?.getTime() ?? 0,
    label: d.status === 'failed' ? 'Deploy failed' : d.status === 'running' ? 'Deploying' : d.commit_msg ? clip(d.commit_msg) : 'Deployed',
    tone: d.status === 'failed' || (down && d.id === live?.id) ? 'bad' : d.status === 'running' ? 'busy' : 'ok',
  }));

  const deployButton = uploaded ? (
    <label className="btn btn-main btn-big">
      {actionLoading === 'upload' ? <span className="spinner" /> : 'Upload a new version'}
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
    <button className="btn btn-main btn-big" onClick={handleDeploy} disabled={!!actionLoading || deploying}>Deploy</button>
  );

  const heroes: Record<Tab, React.ReactNode> = {
    overview: launching ? (
      <LaunchHero deploy={deployPanel} app={app} url={url} lastTook={lastTook} />
    ) : (
      <div className="hero-app">
        <div className="hero-app-text">
          <h1 className={app.name.length > 14 ? 'long' : ''} title={app.name}>{app.name}</h1>
          <p className="lead">
            {down ? (problem?.reason ? <>Down. Its log says: <q>{problem.reason}</q></> : 'Down. It keeps crashing, and its log is empty.')
              : app.status === 'running' ? `Up${live ? `, deployed ${relativeTime(live.started_at)}` : ''}`
                : 'Stopped'}
          </p>
          {app.status === 'running' && !down && url && (
            <p className="lead"><a href={url.href} target="_blank" rel="noreferrer">{url.label}</a></p>
          )}
          {down && problem ? (
            <FixButtons app={app} problem={problem} onLog={() => setTab('logs')} />
          ) : (
            <div className="actions">
              {deployButton}
              {app.status === 'running' ? (
                <>
                  <button className="btn btn-glass btn-big" onClick={() => handleAction('restart', () => restartApp(id!))} disabled={!!actionLoading}>
                    {actionLoading === 'restart' ? <span className="spinner" /> : 'Restart'}
                  </button>
                  <button className="btn btn-glass btn-big" onClick={() => setConfirmingStop(true)} disabled={!!actionLoading}>
                    {actionLoading === 'stop' ? <span className="spinner" /> : 'Stop'}
                  </button>
                </>
              ) : (
                <button className="btn btn-glass btn-big" onClick={() => handleAction('start', () => startApp(id!))} disabled={!!actionLoading}>
                  {actionLoading === 'start' ? <span className="spinner" /> : 'Start'}
                </button>
              )}
            </div>
          )}
        </div>
        <div className={`rise rise-${app.status === 'running' && !down ? 'up' : 'down'}`}><SiteWindow app={down ? { ...app, status: 'crashed' } : app} url={url} /></div>
      </div>
    ),
    logs: (
      <div className="hero-short">
        <h1>Logs</h1>
        <p className="lead">{down && problem?.reason ? <q>{problem.reason}</q> : app.status === 'running' ? 'Live from the app.' : 'The app is not running. This is the last it said.'}</p>
      </div>
    ),
    deployments: (
      <div className="hero-short hero-short-split">
        <div>
          <h1>Deploys</h1>
          <p className="lead">{app.repo_url ? 'Any version that worked can be put back.' : 'Every deploy, with its log.'}</p>
        </div>
        <div className="actions">{deployButton}</div>
      </div>
    ),
    configuration: (
      <div className="hero-short">
        <h1>Settings</h1>
        <p className="lead">{app.repo_url ? `${repoLabel(app.repo_url)}, ${app.branch} branch` : app.work_dir || 'Uploaded files'}</p>
      </div>
    ),
  };

  const [mem, memUnit] = memory(app.memory_mb);

  return (
    <Layout
      title={app.name}
      app={app.name}
      mood={mood}
      sections={TABS}
      section={tab}
      onSection={setTab}
      hero={heroes[tab]}
      hills={<Hills of={app.name} samples={samples} memTotal={status?.server?.memory_total_mb || 0} marks={marks} stopped={app.status === 'stopped' && !launching} />}
    >
      {tab === 'overview' && launching && (
        <LaunchDeck
          deploy={deployPanel}
          app={app}
          url={url}
          problem={problem}
          onDomain={() => setTab('configuration')}
          onDone={() => setDeployPanel(null)}
          onRetry={handleDeploy}
          onFixed={() => { setDeployPanel(null); loadApp(); loadStatus(); }}
        />
      )}

      {tab === 'overview' && !launching && (
        <>
          {down && problem?.missing_env && <SetEnvForm app={app} name={problem.missing_env} onDone={() => { loadApp(); loadStatus(); }} />}

          {app.status === 'running' && app.port_check === 'mismatch' && (
            <p className="notice">
              Nothing is listening on port {app.url_port}
              {app.listening_ports && app.listening_ports.length > 0 ? `; the app is on ${app.listening_ports.join(', ')} instead` : ''}
              , so its address won't work. Make the app read the <code>PORT</code> variable.
            </p>
          )}

          {app.status === 'running' && (
            <dl className="specs">
              <div><dt>Memory</dt><dd>{mem}<small>{memUnit}</small></dd></div>
              <div><dt>CPU, of one core</dt><dd>{app.cpu_percent}<small>%</small></dd></div>
              {lastTook && <div><dt>Last deploy took</dt><dd>{lastTook}</dd></div>}
              <div><dt>Port</dt><dd>{app.url_port}</dd></div>
            </dl>
          )}

          <div className="split">
            <section>
              <div className="section-head"><h2>Deploys</h2>{deployments.length > 3 && <button className="link" onClick={() => setTab('deployments')}>All {deployments.length}</button>}</div>
              {deployments.length === 0 && <p className="dim">None yet.</p>}
              <ul className="rows">
                {deployments.slice(0, 3).map(d => (
                  <li key={d.id} className="mini-deploy">
                    {d.commit_sha && <span className="mono dim">{d.commit_sha.slice(0, 7)}</span>}
                    <span className="mini-deploy-msg">{d.commit_msg || 'Deployed'}</span>
                    <span className={d.status === 'failed' || (down && d.id === live?.id) ? 'bad' : d.id === live?.id && app.status === 'running' ? 'ok' : 'dim'} title={exactTime(d.started_at)}>
                      {d.status === 'failed' ? 'Failed' : d.id === live?.id && down ? 'Crashing' : d.id === live?.id && app.status === 'running' ? 'Live' : relativeTime(d.started_at)}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
            <section>
              <h2>About</h2>
              <dl className="facts">
                <div><dt>Code</dt><dd>{app.repo_url ? `${repoLabel(app.repo_url)}, ${app.branch}` : app.work_dir || 'Uploaded files'}</dd></div>
                <div>
                  <dt>Your own domain</dt>
                  <dd>{app.domains.length > 0 ? app.domains.join(', ') : <button className="link" onClick={() => setTab('configuration')}>Add one</button>}</dd>
                </div>
                {app.repo_url && (
                  <div>
                    <dt>Deploy on every push</dt>
                    <dd>{deployments.some(d => d.triggered_by === 'webhook') ? 'On' : <button className="link" onClick={() => setTab('configuration')}>Set it up</button>}</dd>
                  </div>
                )}
              </dl>
            </section>
          </div>
        </>
      )}

      {tab === 'logs' && (
        <>
          {down && problem?.missing_env && <SetEnvForm app={app} name={problem.missing_env} onDone={() => { loadApp(); loadStatus(); }} />}
          <LogViewer
            lines={logs}
            filename={`${app.name}.log`}
            emptyText="Nothing yet. New lines appear here."
            capNotice={logs.length >= 500 ? 'These are the last 500 lines.' : undefined}
          />
        </>
      )}

      {tab === 'deployments' && (
        <DeployHistory app={app} deployments={deployments} liveId={live?.id} down={down} busy={deploying} onRollback={setRollbackTarget} />
      )}

      {tab === 'configuration' && (
        <AppSettings
          key={app.id}
          app={app}
          status={status}
          onChange={loadApp}
          onDeploy={() => { setTab('overview'); handleDeploy(); }}
        />
      )}

      <ConfirmDialog
        open={rollbackTarget !== null}
        title={`Go back to ${rollbackTarget?.commit_msg || rollbackTarget?.commit_sha.slice(0, 7)}?`}
        message={`${app.name} is built and started again from that version${app.health_path ? ', with no downtime' : ''}. Your next deploy brings back the newest code.`}
        confirmLabel="Go back"
        onConfirm={() => { setTab('overview'); handleRollback(); }}
        onCancel={() => setRollbackTarget(null)}
      />

      <ConfirmDialog
        open={confirmingStop}
        title={`Stop ${app.name}?`}
        message="It goes offline until you start it again."
        confirmLabel="Stop"
        onConfirm={() => { setConfirmingStop(false); handleAction('stop', () => stopApp(id!)); }}
        onCancel={() => setConfirmingStop(false)}
      />
    </Layout>
  );
}

const clip = (s: string) => (s.length > 24 ? `${s.slice(0, 23)}…` : s);
