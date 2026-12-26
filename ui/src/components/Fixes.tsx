import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { listEnvs, replaceEnvs, restartApp, rollbackDeployment, errMsg, type App, type Problem } from '../api';
import { toast } from './toastBus';

// The two ways out when an app is down: go back, or read the log.
export function FixButtons({ app, problem, onLog }: { app: App; problem: Problem; onLog: () => void }) {
  const [busy, setBusy] = useState(false);
  const navigate = useNavigate();
  const good = problem.last_good;

  async function goBack() {
    if (!good) return;
    setBusy(true);
    try {
      await rollbackDeployment(app.id, good.id);
      navigate(`/apps/${app.id}`);
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="actions">
      {good && (
        <button className="btn btn-main" onClick={goBack} disabled={busy} title={`${good.commit_sha.slice(0, 7)} ${good.commit_msg}`}>
          {busy ? <span className="spinner" /> : 'Go back to the last version that worked'}
        </button>
      )}
      <button className={`btn ${good ? 'btn-glass' : 'btn-main'}`} onClick={onLog}>See the log</button>
    </div>
  );
}

// Shown when the log plainly says a variable is missing.
export function SetEnvForm({ app, name, onDone }: { app: App; name: string; onDone: () => void }) {
  const [value, setValue] = useState('');
  const [busy, setBusy] = useState(false);

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      const envs = await listEnvs(app.id);
      await replaceEnvs(app.id, [...envs.filter(v => v.key !== name), { key: name, value }]);
      await restartApp(app.id);
      toast(`${name} is set. ${app.name} is starting again.`);
      onDone();
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className="set-env" onSubmit={save}>
      <label htmlFor="set-env">Set {name}</label>
      <div className="inline-form">
        <input id="set-env" className="mono" type="password" autoComplete="off" value={value} onChange={e => setValue(e.target.value)} placeholder="Value" />
        <button className="btn btn-main" disabled={!value || busy}>{busy ? <span className="spinner" /> : 'Save and restart'}</button>
      </div>
      <p className="hint">{app.name} needs it to start. It is kept on this server with the app's other variables.</p>
    </form>
  );
}
