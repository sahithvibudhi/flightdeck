import type { App, Problem } from '../api';
import { deployStages, isErrorLine, oldVersionStillUp } from '../lib/deployLog';
import { SetEnvForm } from './Fixes';
import LogViewer from './LogViewer';
import SiteWindow from './SiteWindow';

export interface DeployState {
  depId: string;
  lines: string[];
  // Unset when the log stream dropped before the outcome was known.
  status?: 'running' | 'success' | 'failed';
  detail?: string;
}

interface LaunchProps {
  deploy: DeployState;
  app: App;
  url: { href: string; label: string } | null;
}

/*
A deploy, watched. The app's window comes up over the horizon a stage at
a time, and only stands clear once the app has really answered. While an
older version keeps serving, its window stays where it is.
*/
export function LaunchHero({ deploy, app, url, lastTook }: LaunchProps & { lastTook: string }) {
  const { stages, current } = deployStages(deploy.lines, app);
  const running = deploy.status === 'running';
  const serving = app.status === 'running' && (!running || oldVersionStillUp(deploy.lines));
  const step = serving ? 'up' : running ? `at-${Math.max(0, 4 - stages.length + current)}` : 'down';

  return (
    <div className="hero-launch">
      <h1 className={app.name.length > 20 ? 'long' : ''}>
        {running ? `Putting ${app.name} up`
          : deploy.status === 'success' ? `${app.name} is live`
            : deploy.status === 'failed' ? 'That didn\'t work'
              : app.name}
      </h1>
      <p className="lead" aria-live="polite">
        {running ? (lastTook ? `Last time it took ${lastTook}.` : 'You can leave this page. It keeps going.')
          : deploy.status === 'success' ? url && <a href={url.href} target="_blank" rel="noreferrer">{url.label}</a>
            : deploy.status === 'failed' ? (serving ? 'The version before it is still up.' : 'The log below has the details.')
              : 'Lost touch with the deploy. The log below is what arrived.'}
      </p>
      <div className={`rise rise-${step}`}><SiteWindow app={app} url={url} coming={running && !serving} /></div>
    </div>
  );
}

interface LaunchDeckProps extends LaunchProps {
  problem?: Problem;
  onDomain: () => void;
  onDone: () => void;
  onRetry: () => void;
  onFixed: () => void;
}

export function LaunchDeck({ deploy, app, url, problem, onDomain, onDone, onRetry, onFixed }: LaunchDeckProps) {
  const { stages, current } = deployStages(deploy.lines, app);
  const failed = deploy.status === 'failed';
  const done = deploy.status === 'success';
  const said = failed ? [...deploy.lines].reverse().find(l => !l.startsWith('===') && isErrorLine(l)) : undefined;

  return (
    <>
      <ol className="stages">
        {stages.map((label, i) => {
          const state = done || i < current ? 'done' : i === current ? (failed ? 'failed' : 'now') : 'next';
          return (
            <li key={label} className={`stage stage-${state}`} aria-current={state === 'now' ? 'step' : undefined}>
              <span className="stage-bar"><span /></span>
              {label}
            </li>
          );
        })}
      </ol>
      {failed && deploy.detail && <p className="notice notice-bad">{sentence(deploy.detail)}{said && <> The log says: <code>{said}</code></>}</p>}
      {failed && problem?.missing_env && <SetEnvForm app={app} name={problem.missing_env} onDone={onFixed} />}
      <div className="launch-deck">
        <LogViewer lines={deploy.lines} filename={`${app.name}-deploy.log`} emptyText="Starting" compact />
        {!(deploy.status === 'running') && (
          <div className="launch-next">
            {done && url && <a className="btn btn-main" href={url.href} target="_blank" rel="noreferrer">Open {app.name.length > 16 ? 'it' : app.name}</a>}
            {done && app.domains.length === 0 && <button className="btn" onClick={onDomain}>Use your own domain</button>}
            {failed && <button className="btn btn-main" onClick={onRetry}>Try again</button>}
            <button className="btn" onClick={onDone}>{done ? 'Done' : 'Close'}</button>
          </div>
        )}
      </div>
    </>
  );
}

const sentence = (s: string) => {
  const t = s.trim();
  return t.charAt(0).toUpperCase() + t.slice(1) + (/[.!?)\]]$/.test(t) ? '' : '.');
};
