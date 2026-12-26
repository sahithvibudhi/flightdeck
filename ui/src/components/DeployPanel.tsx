import { useState, type CSSProperties } from 'react';
import type { App } from '../api';
import { ExternalLinkIcon } from './Icons';
import LogViewer from './LogViewer';
import Plane from './Plane';

export interface DeployState {
  depId: string;
  lines: string[];
  // Unset when the log stream dropped before the outcome was known.
  status?: 'running' | 'success' | 'failed';
  detail?: string;
}

/*
Stages come from the "=== ... ===" lines the server writes to the deploy
log. Each entry is [label, the text that starts it].
*/
const STAGES: [string, RegExp][] = [
  ['Get code', /^=== (Pulling|Rolling back)/],
  ['Build', /^=== Running build/],
  ['Start', /^=== Starting/],
  ['Live', /^=== Deploy complete/],
];

interface DeployPanelProps {
  deploy: DeployState;
  app: App;
  url: { href: string; label: string } | null;
  onDismiss: () => void;
}

export default function DeployPanel({ deploy, app, url, onDismiss }: DeployPanelProps) {
  const [showLog, setShowLog] = useState(false);
  const running = deploy.status === 'running';
  const failed = deploy.status === 'failed';

  const stages = STAGES.filter(([label]) =>
    (label !== 'Get code' || app.repo_url) && (label !== 'Build' || app.build_command));
  let current = -1;
  stages.forEach(([, re], i) => {
    if (deploy.lines.some(l => re.test(l))) current = i;
  });

  // Until the old process is stopped, a failure leaves it serving.
  const oldStillUp = failed && app.status === 'running'
    && !deploy.lines.some(l => /^=== (Stopping old process|Starting on port)/.test(l));

  const title = running ? 'Deploying' : failed ? 'Deploy failed' : deploy.status === 'success' ? 'Your app is live' : 'Last deploy';

  return (
    <section className={`deploy-panel deploy-panel-${deploy.status || 'unknown'} fade-in`} aria-live="polite">
      <div className="deploy-panel-head">
        <div className="deploy-panel-title">
          {deploy.status === 'success' && <Plane className="takeoff" />}
          {title}
        </div>
        {!running && (
          <div className="flex-center gap-sm">
            {!failed && (
              <button className="btn btn-ghost btn-sm" onClick={() => setShowLog(!showLog)}>{showLog ? 'Hide log' : 'Show log'}</button>
            )}
            <button className="btn btn-ghost btn-sm" onClick={onDismiss}>Dismiss</button>
          </div>
        )}
      </div>

      {deploy.status === 'success' && url && (
        <a className="deploy-panel-url" href={url.href} target="_blank" rel="noreferrer">
          {url.label} <ExternalLinkIcon size={16} />
        </a>
      )}

      {failed && (
        <p className="deploy-panel-detail">
          {oldStillUp && 'The previous version is still running. '}
          Reason: {deploy.detail || 'see the log below'}.
        </p>
      )}

      {(running || failed) && (
        <div className="route" style={{ '--at': Math.max(current, 0) / (stages.length - 1) } as CSSProperties}>
          <div className="route-line"><Plane className="route-plane" /></div>
          <ol>
            {stages.map(([label], i) => (
              <li key={label} className={i < current ? 'route-done' : i === current ? 'route-here' : ''} aria-current={i === current ? 'step' : undefined}>
                {label}
              </li>
            ))}
          </ol>
        </div>
      )}

      {(running || failed || showLog) && (
        <LogViewer lines={deploy.lines} filename={`${app.name}-deploy.log`} emptyText="Starting..." compact />
      )}
    </section>
  );
}
