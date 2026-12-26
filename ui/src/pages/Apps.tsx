import { useState, useEffect, useCallback, useMemo } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import {
  listApps, getStatus, createSampleApp, installRuntime, errMsg,
  type App, type Status, type ServerSnapshot,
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

type SortKey = 'name' | 'status' | 'deployed';

const statusRank: Record<string, number> = {
  crashed: 0, error: 1, restarting: 2, deploying: 3, running: 4, stopped: 5,
};

export default function Apps() {
  const [apps, setApps] = useState<App[]>([]);
  const [status, setStatus] = useState<Status | null>(null);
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
      getStatus().then(setStatus).catch(() => { /* transient */ }),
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

  return (
    <Layout>
      <div className="container">

        {status && !status.caddy.running && (
          <div className="warning-banner fade-in">
            <span>Domains and HTTPS are off because Caddy, the web server, isn't running.</span>
            <button className="btn btn-secondary btn-sm" onClick={handleFixCaddy} disabled={fixingCaddy}>
              {fixingCaddy ? <><span className="spinner" /> Setting up...</> : 'Set it up'}
            </button>
          </div>
        )}

        {apps.length > 0 && (
          <header className="overview fade-in">
            <Headline apps={apps} status={status} />
            {status?.server && <ServerUsage server={status.server} />}
          </header>
        )}

        {apps.length > 3 && (
          <div className="app-filters">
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

                  <CardUrl app={app} status={status} />

                  <div className="app-card-footer">
                    <span>
                      {app.status === 'running' && `${formatMemory(app.memory_mb)} · ${app.cpu_percent}% CPU`}
                    </span>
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

/*
The one thing people open a dashboard to find out, said in words. The
server decides what counts as a problem, so this, the CLI, and agents
always agree.
*/
function Headline({ apps, status }: { apps: App[]; status: Status | null }) {
  // The missing web server has its own banner with a fix button.
  const problems = (status?.problems || []).filter(p => p.app || status?.caddy.running);
  const running = apps.filter(a => a.status === 'running').length;

  if (problems.length > 0) {
    return (
      <div>
        <h1 className="headline"><span className="beacon beacon-warn" />{problems.length === 1 ? 'One thing needs' : `${problems.length} things need`} a look</h1>
        <ul className="problems">
          {problems.map(p => {
            const app = apps.find(a => a.name === p.app);
            return (
              <li key={(p.app || '') + p.message}>
                {app && <Link to={`/apps/${app.id}`}>{app.name}</Link>} {p.message}
              </li>
            );
          })}
        </ul>
      </div>
    );
  }
  return (
    <h1 className="headline">
      <span className={`beacon ${running > 0 ? 'beacon-ok' : ''}`} />
      {running === 0 ? 'Nothing is running'
        : running < apps.length ? `${running} of ${apps.length} apps running`
          : running === 1 ? 'Your app is running' : `All ${running} apps are running`}
    </h1>
  );
}

function ServerUsage({ server }: { server: ServerSnapshot }) {
  const gb = (mb: number) => (mb / 1024).toFixed(mb < 10240 ? 1 : 0);
  const rows: [string, string, number][] = [
    ['CPU', `${server.cpu_percent.toFixed(0)}%`, server.cpu_percent],
    ['Memory', `${gb(server.memory_used_mb)} of ${gb(server.memory_total_mb)} GB`, 100 * server.memory_used_mb / (server.memory_total_mb || 1)],
    ['Disk', `${gb(server.disk_used_mb)} of ${gb(server.disk_total_mb)} GB`, 100 * server.disk_used_mb / (server.disk_total_mb || 1)],
  ];
  return (
    <dl className="usage">
      {rows.map(([label, text, pct]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{text}</dd>
          <span className={`usage-bar ${pct >= 90 ? 'usage-bar-high' : ''}`}><span style={{ width: `${Math.min(pct, 100)}%` }} /></span>
        </div>
      ))}
    </dl>
  );
}

function CardUrl({ app, status }: { app: App; status: Status | null }) {
  const url = app.status === 'running' || app.domains.length > 0 ? appUrl(app, status) : null;
  if (!url) return <span className="app-card-url">No address while stopped</span>;
  return (
    <a className="app-card-url app-card-domain-link" href={url.href} target="_blank" rel="noreferrer" title={url.label}>
      {url.label}
    </a>
  );
}
