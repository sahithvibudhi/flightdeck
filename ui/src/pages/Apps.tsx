import { useState, useEffect, useCallback, useMemo } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import {
  listApps, getSystemInfo, getServerMetrics, createSampleApp, installRuntime, errMsg,
  type App, type SystemInfo, type ServerMetricsHistory,
} from '../api';
import { relativeTime, exactTime, parseTimestamp } from '../lib/time';
import { repoLabel } from '../lib/repo';
import { appUrl } from '../lib/appUrl';
import { toast } from '../components/toastBus';
import Layout from '../components/Layout';

function formatMemory(mb: number): string {
  if (mb >= 1024) return `${(mb / 1024).toFixed(1)} GB`;
  if (mb > 0) return `${mb.toFixed(1)} MB`;
  return '—';
}

function formatCapacity(usedMb: number, totalMb: number): { numbers: string; unit: string } {
  if (totalMb >= 1024) {
    return { numbers: `${(usedMb / 1024).toFixed(1)} / ${(totalMb / 1024).toFixed(1)}`, unit: 'GB' };
  }
  return { numbers: `${usedMb.toFixed(0)} / ${totalMb.toFixed(0)}`, unit: 'MB' };
}

function percentUsed(used: number, total: number): string {
  if (total <= 0) return '';
  return `${(used / total * 100).toFixed(0)}% used`;
}

/*
Without an explicit max the bars scale to the visible window with a
little headroom, so slow-moving series (memory, disk) still show their
shape instead of a flat floor against total capacity.
*/
function Sparkline({ data, max }: { data: number[]; max?: number }) {
  const bars = data.slice(-30);
  // Two or three wide blocks say nothing; wait for a real trend.
  if (bars.length < 10) return null;
  const ceil = max || Math.max(...bars, 0.001) * 1.2;
  return (
    <div className="sparkline">
      {bars.map((v, i) => (
        <div
          key={i}
          className={`sparkline-bar ${i === bars.length - 1 ? 'sparkline-bar-active' : ''}`}
          style={{ height: `${Math.max((v / ceil) * 100, 2)}%` }}
        />
      ))}
    </div>
  );
}

type SortKey = 'name' | 'status' | 'deployed';

const statusRank: Record<string, number> = {
  crashed: 0, error: 1, restarting: 2, deploying: 3, running: 4, stopped: 5,
};

export default function Apps() {
  const [apps, setApps] = useState<App[]>([]);
  const [system, setSystem] = useState<SystemInfo | null>(null);
  const [metrics, setMetrics] = useState<ServerMetricsHistory | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [query, setQuery] = useState('');
  const [sort, setSort] = useState<SortKey>('name');
  const [sampleLoading, setSampleLoading] = useState(false);
  const [repo, setRepo] = useState('');
  const [fixingCaddy, setFixingCaddy] = useState(false);
  const navigate = useNavigate();

  const loadAll = useCallback(async () => {
    await Promise.all([
      listApps().then(setApps).catch(() => { /* transient */ }),
      getSystemInfo().then(setSystem).catch(() => { /* transient */ }),
      getServerMetrics().then(setMetrics).catch(() => { /* transient */ }),
    ]);
    setLoaded(true);
  }, []);

  useEffect(() => {
    loadAll();
    const interval = setInterval(loadAll, 5000);
    return () => clearInterval(interval);
  }, [loadAll]);

  // "/" jumps to search, like every list UI worth using.
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const t = e.target as HTMLElement;
      if (e.key === '/' && t.tagName !== 'INPUT' && t.tagName !== 'TEXTAREA' && t.tagName !== 'SELECT') {
        e.preventDefault();
        document.querySelector<HTMLInputElement>('.app-search')?.focus();
      }
    }
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  async function handleDeploySample() {
    setSampleLoading(true);
    try {
      const app = await createSampleApp();
      navigate(`/apps/${app.id}`);
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setSampleLoading(false);
    }
  }

  async function handleFixCaddy() {
    setFixingCaddy(true);
    try {
      await installRuntime('caddy');
      await loadAll();
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setFixingCaddy(false);
    }
  }

  const visibleApps = useMemo(() => {
    const q = query.trim().toLowerCase();
    const filtered = q
      ? apps.filter(a =>
          a.name.toLowerCase().includes(q) ||
          (a.repo_url || '').toLowerCase().includes(q) ||
          a.domains.some(d => d.toLowerCase().includes(q)))
      : apps;
    return [...filtered].sort((a, b) => {
      if (sort === 'status') {
        return (statusRank[a.status] ?? 9) - (statusRank[b.status] ?? 9) || a.name.localeCompare(b.name);
      }
      if (sort === 'deployed') {
        const ta = parseTimestamp(a.last_deploy_at || '')?.getTime() ?? 0;
        const tb = parseTimestamp(b.last_deploy_at || '')?.getTime() ?? 0;
        return tb - ta || a.name.localeCompare(b.name);
      }
      return a.name.localeCompare(b.name);
    });
  }, [apps, query, sort]);

  const latest = metrics?.snapshots?.[metrics.snapshots.length - 1];

  return (
    <Layout>
      <div className="container">

        {system && !system.caddy.running && (
          <div className="warning-banner fade-in">
            <span>Domains and HTTPS are off because Caddy, the web server, isn't running.</span>
            <button className="btn btn-secondary btn-sm" onClick={handleFixCaddy} disabled={fixingCaddy}>
              {fixingCaddy ? <><span className="spinner" /> Setting up...</> : 'Set it up'}
            </button>
          </div>
        )}

        {!loaded ? (
          <div className="server-overview">
            {[0, 1, 2, 3].map(i => <div key={i} className="skeleton skeleton-stat" />)}
          </div>
        ) : latest && metrics && apps.length > 0 && (
          <div className="server-overview fade-in">
            <div className="server-stat">
              <span className="server-stat-label">CPU</span>
              <span className="server-stat-value">{latest.cpu_percent.toFixed(0)}<span className="server-stat-unit">%</span></span>
              <Sparkline data={metrics.snapshots.map(s => s.cpu_percent)} max={100} />
            </div>
            <div className="server-stat">
              <span className="server-stat-label">Memory <span className="server-stat-unit-inline">{formatCapacity(latest.memory_used_mb, latest.memory_total_mb).unit}</span></span>
              <span className="server-stat-value">{formatCapacity(latest.memory_used_mb, latest.memory_total_mb).numbers}</span>
              <span className="server-stat-pct">{percentUsed(latest.memory_used_mb, latest.memory_total_mb)}</span>
              <Sparkline data={metrics.snapshots.map(s => s.memory_used_mb)} />
            </div>
            <div className="server-stat">
              <span className="server-stat-label">Disk <span className="server-stat-unit-inline">{formatCapacity(latest.disk_used_mb, latest.disk_total_mb).unit}</span></span>
              <span className="server-stat-value">{formatCapacity(latest.disk_used_mb, latest.disk_total_mb).numbers}</span>
              <span className="server-stat-pct">{percentUsed(latest.disk_used_mb, latest.disk_total_mb)}</span>
              <Sparkline data={metrics.snapshots.map(s => s.disk_used_mb)} />
            </div>
            <div className="server-stat">
              <span className="server-stat-label">Apps</span>
              <span className="server-stat-value">{apps.filter(a => a.status === 'running').length}<span className="server-stat-unit">/{apps.length}</span></span>
              {system && (
                <Link to="/settings" className="runtime-summary" title="Manage runtimes in Settings">
                  <span className={`runtime-pill runtime-pill-compact ${system.caddy.running ? 'runtime-pill-ok' : 'runtime-pill-down'}`}>
                    <span className="runtime-dot" />
                    Caddy {system.caddy.running ? '' : 'down'}
                  </span>
                  <span className="runtime-summary-count">
                    {system.runtimes.filter(r => r.installed).length} runtimes ready
                  </span>
                </Link>
              )}
            </div>
          </div>
        )}

        {apps.length > 0 && <div className="page-header">
          <span className="page-title">Apps</span>
          {apps.length > 1 && (
            <div className="flex-center gap-sm">
              <input
                type="search"
                className="app-search"
                placeholder="Search apps"
                aria-label="Search apps"
                value={query}
                onChange={e => setQuery(e.target.value)}
              />
              <select
                className="app-sort"
                aria-label="Sort apps"
                value={sort}
                onChange={e => setSort(e.target.value as SortKey)}
              >
                <option value="name">Sort: name</option>
                <option value="status">Sort: status</option>
                <option value="deployed">Sort: last deploy</option>
              </select>
            </div>
          )}
        </div>}

        {!loaded ? (
          <div className="app-grid">
            {[0, 1, 2].map(i => <div key={i} className="skeleton skeleton-card" />)}
          </div>
        ) : apps.length > 0 ? (
          visibleApps.length > 0 ? (
            <div className="app-grid">
              {visibleApps.map(app => (
                <div key={app.id} className="app-card">
                  <div className="app-card-header">
                    {/* Stretched link: the name anchor covers the card. */}
                    <Link to={`/apps/${app.id}`} className="app-card-name app-card-link" title={app.name}>{app.name}</Link>
                    <span className={`badge badge-${app.status}`}>{app.status}</span>
                  </div>

                  <div className={`app-card-repo ${!app.repo_url ? 'app-card-repo-none' : ''}`} title={app.repo_url || undefined}>
                    {app.repo_url ? repoLabel(app.repo_url) : 'No repository'}
                  </div>

                  <div className="app-card-metrics">
                    <div className="app-card-metric">
                      <span className="app-card-metric-value">
                        {app.status === 'running' ? `${app.cpu_percent}%` : '—'}
                      </span>
                      <span className="app-card-metric-label">CPU</span>
                    </div>
                    <div className="app-card-metric">
                      <span className="app-card-metric-value">
                        {app.status === 'running' ? formatMemory(app.memory_mb) : '—'}
                      </span>
                      <span className="app-card-metric-label">Memory</span>
                    </div>
                  </div>

                  <div className="app-card-footer">
                    <CardUrl app={app} system={system} />
                    {app.last_deploy_at ? (
                      <span
                        className={`app-card-deployed ${app.last_deploy_status === 'failed' ? 'app-card-deployed-failed' : ''}`}
                        title={exactTime(app.last_deploy_at)}
                      >
                        {app.last_deploy_status === 'failed' ? 'failed deploy' : 'deployed'} {relativeTime(app.last_deploy_at)}
                      </span>
                    ) : (
                      <span className="app-card-deployed" title={exactTime(app.created_at)}>
                        created {relativeTime(app.created_at)}
                      </span>
                    )}
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <p className="list-empty">No apps match "{query}".</p>
          )
        ) : (
          <div className="first-app fade-in">
            <h1 className="step-title">Deploy your first app</h1>
            <p className="step-subtitle">Paste a Git repository. Flightdeck works out how to build and run it.</p>
            <form
              className="first-app-form"
              onSubmit={e => { e.preventDefault(); navigate(`/deploy?repo=${encodeURIComponent(repo.trim())}`); }}
            >
              <input
                className="input-lg"
                aria-label="Repository URL"
                value={repo}
                onChange={e => setRepo(e.target.value)}
                placeholder="https://github.com/you/your-app"
                autoFocus
              />
              <button type="submit" className="btn btn-primary btn-lg" disabled={!repo.trim()}>Continue</button>
            </form>
            <div className="first-app-alt">
              <button className="btn-link" onClick={handleDeploySample} disabled={sampleLoading}>
                {sampleLoading ? 'Starting...' : 'Try a sample app'}
              </button>
              <Link to="/deploy" className="btn-link">Upload a zip or use a folder</Link>
              <Link to="/settings?tab=agents" className="btn-link">Deploy with a coding agent</Link>
            </div>
          </div>
        )}
      </div>
    </Layout>
  );
}

function CardUrl({ app, system }: { app: App; system: SystemInfo | null }) {
  const url = app.status === 'running' || app.domains.length > 0 ? appUrl(app, system) : null;
  if (!url) return <span />;
  return (
    <a className="app-card-domain app-card-domain-link" href={url.href} target="_blank" rel="noreferrer" title={url.label}>
      {url.label}
    </a>
  );
}
