import { useState } from 'react';
import { getDeploymentLogs, errMsg, type App, type Deployment } from '../api';
import { relativeTime, exactTime, duration } from '../lib/time';
import { deployedBy } from '../lib/format';
import { toast } from './toastBus';
import LogViewer from './LogViewer';

interface DeployHistoryProps {
  app: App;
  deployments: Deployment[];
  liveId?: string;
  // The current version keeps crashing.
  down: boolean;
  busy: boolean;
  onRollback: (d: Deployment) => void;
}

export default function DeployHistory({ app, deployments, liveId, down, busy, onRollback }: DeployHistoryProps) {
  const [open, setOpen] = useState<string | null>(null);
  const [lines, setLines] = useState<string[]>([]);

  async function toggle(id: string) {
    if (open === id) {
      setOpen(null);
      return;
    }
    try {
      setLines((await getDeploymentLogs(app.id, id)).lines);
      setOpen(id);
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  if (deployments.length === 0) return <p className="dim">No deploys yet.</p>;

  return (
    <ul className="rows history">
      {deployments.map(d => {
        const live = d.id === liveId;
        const goBack = !live && d.status === 'success' && !!d.commit_sha && !!app.repo_url;
        return (
          <li key={d.id}>
            <div className="history-row">
              <button className="history-main" aria-expanded={open === d.id} onClick={() => toggle(d.id)}>
                <strong>{d.commit_msg || 'Deployed'}</strong>
                <span className="mono dim">{d.commit_sha ? d.commit_sha.slice(0, 7) : ''}{open === d.id ? ' Hide log' : ' Show log'}</span>
              </button>
              <span className="dim">{deployedBy(d.triggered_by)}</span>
              <span className="dim" title={exactTime(d.started_at)}>{relativeTime(d.started_at)}</span>
              <span className="dim num">{duration(d.started_at, d.finished_at)}</span>
              <span className="history-end">
                {d.status === 'running' ? <span className="busy">Deploying</span>
                  : d.status === 'failed' ? <span className="bad">Failed</span>
                    : live ? <span className={down ? 'bad' : 'ok'}>{down ? 'Crashing' : app.status === 'running' ? 'Live' : 'Current'}</span>
                      : goBack ? <button className="btn btn-small" onClick={() => onRollback(d)} disabled={busy}>Go back to this</button>
                        : <span className="dim">Replaced</span>}
              </span>
            </div>
            {open === d.id && (
              <LogViewer lines={lines} filename={`${app.name}-deploy.log`} emptyText="No log was kept for this deploy." compact />
            )}
          </li>
        );
      })}
    </ul>
  );
}
