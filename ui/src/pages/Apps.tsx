import { useState, useEffect, useCallback, useMemo, type CSSProperties } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import {
  listApps, getStatus, getServerMetrics, listRecentDeployments, installRuntime, errMsg,
  type App, type Status, type RecentDeployment, type Problem,
} from '../api';
import { relativeTime, exactTime, parseTimestamp, duration } from '../lib/time';
import { memoryText, plural, deployedBy } from '../lib/format';
import { appUrl } from '../lib/appUrl';
import { calmMood } from '../lib/mood';
import { toast } from '../components/toastBus';
import Layout from '../components/Layout';
import Hills, { type HillSample, type HillMark } from '../components/Hills';
import SiteWindow from '../components/SiteWindow';
import { FixButtons } from '../components/Fixes';
import Deploy from './Deploy';

// How many apps get a window. The rest are in the list.
const SKYLINE = 5;

export default function Apps() {
  const [loaded, setApps] = useState<App[] | null>(null);
  const [status, setStatus] = useState<Status | null>(null);
  const [samples, setSamples] = useState<HillSample[]>([]);
  const [recent, setRecent] = useState<RecentDeployment[]>([]);
  const [query, setQuery] = useState('');
  const [fixingCaddy, setFixingCaddy] = useState(false);
  const navigate = useNavigate();

  const load = useCallback(async () => {
    await Promise.all([
      getStatus().then(setStatus).catch(() => { /* transient */ }),
      listRecentDeployments().then(setRecent).catch(() => { /* transient */ }),
      getServerMetrics().then(m => setSamples(m.snapshots.map(s => ({
        at: parseTimestamp(s.timestamp)?.getTime() ?? 0, cpu: s.cpu_percent, mem: s.memory_used_mb,
      })))).catch(() => { /* transient */ }),
      listApps().then(setApps).catch(() => { /* transient */ }),
    ]);
  }, []);

  useEffect(() => {
    load();
    const interval = setInterval(load, 5000);
    return () => clearInterval(interval);
  }, [load]);

  const running = useMemo(() => new Set(recent.filter(d => d.status === 'running').map(d => d.app_id)), [recent]);
  const problems = useMemo(() => status?.problems || [], [status]);
  const down = problems.filter(p => p.down);
  // An app in a crash loop is up for a second between crashes. It counts as
  // down until it stays up, so nothing here flickers.
  const apps = useMemo(() => loaded?.map(a => (
    a.status === 'running' && problems.some(p => p.down && p.app === a.name) ? { ...a, status: 'crashed' } : a
  )) ?? null, [loaded, problems]);

  // Whatever needs you comes first, then what changed last.
  const ordered = useMemo(() => {
    const rank = (a: App) => (problems.some(p => p.app === a.name) ? 0 : running.has(a.id) ? 1 : a.status === 'running' ? 2 : 3);
    const when = (a: App) => parseTimestamp(a.last_deploy_at || a.created_at)?.getTime() ?? 0;
    return [...(apps || [])].sort((a, b) => rank(a) - rank(b) || when(b) - when(a) || a.name.localeCompare(b.name));
  }, [apps, problems, running]);

  const listed = useMemo(() => {
    const q = query.trim().toLowerCase();
    return !q ? ordered : ordered.filter(a =>
      [a.name, a.repo_url || '', ...a.domains].some(s => s.toLowerCase().includes(q)));
  }, [ordered, query]);

  async function fixCaddy() {
    setFixingCaddy(true);
    try {
      await installRuntime('caddy');
      await load();
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setFixingCaddy(false);
    }
  }

  if (apps === null) return <Layout mood={calmMood()} hero={<div className="hero-home" />} />;
  if (apps.length === 0) return <Deploy first />;

  const skyline = ordered.slice(0, SKYLINE);
  const columns = { '--n': skyline.length } as CSSProperties;
  const marks: HillMark[] = recent.map(d => ({
    id: d.id,
    at: parseTimestamp(d.started_at)?.getTime() ?? 0,
    label: d.status === 'running' ? `${d.app_name} is deploying` : `${d.app_name}${d.status === 'failed' ? ' failed' : ''}`,
    tone: d.status === 'running' ? 'busy' : d.status === 'failed' ? 'bad' : 'ok',
  }));

  return (
    <Layout
      mood={down.length > 0 ? 'storm' : calmMood()}
      hero={
        <>
          <div className="hero-home">
            <Headline apps={apps} status={status} deploying={recent.filter(d => d.status === 'running').map(d => d.app_name)} />
            {problems.length === 1 && down.length === 1 && <OneProblem apps={apps} problem={down[0]} />}
            {status && !status.caddy.running && (
              <div className="actions">
                <button className="btn btn-main" onClick={fixCaddy} disabled={fixingCaddy}>
                  {fixingCaddy ? <><span className="spinner" /> Setting it up</> : 'Set up Caddy'}
                </button>
              </div>
            )}
          </div>
          <div className="skyline" style={columns}>
            {skyline.map(app => (
              <Link
                key={app.id}
                to={`/apps/${app.id}`}
                className={`rise rise-${app.status === 'running' ? 'up' : running.has(app.id) ? 'half' : 'down'}`}
                aria-label={`${app.name}, ${running.has(app.id) ? 'deploying' : app.status}`}
              >
                <SiteWindow app={app} url={appUrl(app, status)} />
              </Link>
            ))}
          </div>
        </>
      }
      hills={<Hills of="This server" samples={samples} memTotal={status?.server?.memory_total_mb || 0} marks={marks} />}
    >
      <ul className="names" style={columns}>
        {skyline.map(app => <AppName key={app.id} app={app} deploying={running.has(app.id)} problem={problems.find(p => p.app === app.name)} />)}
      </ul>

      <section className={`all-apps ${apps.length > SKYLINE ? '' : 'phone-only'}`}>
        <div className="section-head">
          <h2>All apps</h2>
          {apps.length > SKYLINE && (
            <input type="search" className="search" placeholder="Find an app" aria-label="Find an app" value={query} onChange={e => setQuery(e.target.value)} />
          )}
        </div>
        <ul className="rows">
          {listed.map(app => {
            const url = appUrl(app, status);
            return (
              <li key={app.id} className="app-row">
                <Link to={`/apps/${app.id}`} className="app-row-link">
                  <Dot app={app} deploying={running.has(app.id)} />
                  <strong>{app.name}</strong>
                </Link>
                <span className="dim app-row-note">{note(app, running.has(app.id), problems.find(p => p.app === app.name))}</span>
                <span className="dim num">{app.status === 'running' ? memoryText(app.memory_mb) : ''}</span>
                {app.status === 'running' && url
                  ? <a className="app-row-url" href={url.href} target="_blank" rel="noreferrer">{url.label}</a>
                  : <span />}
              </li>
            );
          })}
        </ul>
        {listed.length === 0 && <p className="dim">No app matches "{query}".</p>}
      </section>

      {recent.length > 0 && (
        <section>
          <h2>Lately</h2>
          <ul className="rows">
            {recent.slice(0, 6).map(d => (
              <li key={d.id}>
                <button className="lately" onClick={() => navigate(`/apps/${d.app_id}?tab=deployments`)}>
                  <span className="mono dim lately-sha">{d.commit_sha.slice(0, 7)}</span>
                  <strong>{d.app_name}</strong>
                  <span className="lately-msg">{d.commit_msg || 'Deployed'}</span>
                  <span className={d.status === 'failed' ? 'bad' : 'dim'}>{d.status === 'failed' ? 'Failed' : d.status === 'running' ? 'Deploying' : deployedBy(d.triggered_by)}</span>
                  <span className="dim" title={exactTime(d.started_at)}>{relativeTime(d.started_at)}</span>
                  <span className="dim num">{duration(d.started_at, d.finished_at)}</span>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </Layout>
  );
}

/*
The one thing people open a dashboard to find out, said in words. The
server decides what counts as a problem, so this, the CLI, and agents
always agree.
*/
function Headline({ apps, status, deploying }: { apps: App[]; status: Status | null; deploying: string[] }) {
  const problems = status?.problems || [];
  const up = apps.filter(a => a.status === 'running').length;
  const coming = deploying.length === 1 ? ` ${deploying[0]} is on its way.` : deploying.length > 1 ? ` ${deploying.length} are on their way.` : '';

  if (problems.length === 1) {
    const [p] = problems;
    return p.down ? (
      <>
        <h1>{p.app} is down</h1>
        <p className="lead">{p.reason ? <>Its log says: <q>{p.reason}</q></> : 'It keeps crashing, and its log is empty.'}</p>
      </>
    ) : (
      <>
        <h1>One thing to look at</h1>
        <p className="lead"><ProblemText apps={apps} problem={p} /></p>
      </>
    );
  }
  if (problems.length > 1) {
    return (
      <>
        <h1>{problems.length} things to look at</h1>
        <ul className="lead problems">
          {problems.slice(0, 4).map(p => <li key={(p.app || '') + p.message}><ProblemText apps={apps} problem={p} /></li>)}
          {problems.length > 4 && <li>and {problems.length - 4} more</li>}
        </ul>
      </>
    );
  }
  if (up === 0) {
    return (
      <>
        <h1>{deploying.length > 0 ? 'Nearly there' : 'Nothing is up'}</h1>
        <p className="lead">{coming.trim() || 'Open an app and press Start to bring it back.'}</p>
      </>
    );
  }
  return (
    <>
      <h1>{calmMood() === 'night' ? 'All quiet' : 'All clear'}</h1>
      <p className="lead">{apps.length === 1 ? 'Your app is up.' : up === apps.length ? `All ${up} apps are up.` : `${plural(up, 'app is', 'apps are')} up.`}{coming}</p>
    </>
  );
}

function ProblemText({ apps, problem }: { apps: App[]; problem: Problem }) {
  const app = apps.find(a => a.name === problem.app);
  if (!app) return <>{problem.message}.</>;
  return <><Link to={`/apps/${app.id}`}>{app.name}</Link> {problem.message}.</>;
}

function OneProblem({ apps, problem }: { apps: App[]; problem: Problem }) {
  const navigate = useNavigate();
  const app = apps.find(a => a.name === problem.app);
  if (!app) return null;
  return <FixButtons app={app} problem={problem} onLog={() => navigate(`/apps/${app.id}?tab=logs`)} />;
}

function Dot({ app, deploying }: { app: App; deploying: boolean }) {
  const tone = deploying ? 'busy' : app.status === 'running' ? 'ok' : app.status === 'stopped' ? 'off' : 'bad';
  return <span className={`dot dot-${tone}`} />;
}

function note(app: App, deploying: boolean, problem?: Problem): string {
  if (deploying) return 'Deploying now';
  if (problem?.down) return 'Down, it keeps crashing';
  if (app.status === 'stopped') return 'Stopped';
  if (problem) return `It ${problem.message}`;
  if (!app.last_deploy_at) return `Added ${relativeTime(app.created_at)}`;
  return [app.last_deploy_msg, relativeTime(app.last_deploy_at)].filter(Boolean).join(', ');
}

function AppName({ app, deploying, problem }: { app: App; deploying: boolean; problem?: Problem }) {
  return (
    <li>
      <Link to={`/apps/${app.id}`} title={app.name}><Dot app={app} deploying={deploying} /><strong>{app.name}</strong></Link>
      <span className={problem?.down ? 'bad' : 'dim'}>{note(app, deploying, problem)}</span>
      {app.status === 'running' && <span className="dim num">{memoryText(app.memory_mb)}</span>}
    </li>
  );
}
