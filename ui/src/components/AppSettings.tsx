import { useState, useEffect, type FormEvent } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import {
  updateApp, restartApp, deleteApp, listEnvs, replaceEnvs, listDomains, addDomain, removeDomain,
  rotateWebhookSecret, findInvalidEnv, errMsg,
  type App, type EnvVar, type DomainEntry, type Status,
} from '../api';
import { serverHost } from '../lib/appUrl';
import { toast } from './toastBus';
import ConfirmDialog from './ConfirmDialog';
import EnvEditor from './EnvEditor';

interface AppSettingsProps {
  app: App;
  status: Status | null;
  onChange: () => Promise<void>;
  onDeploy: () => void;
}

const formOf = (app: App) => ({
  name: app.name,
  build: app.build_command || '',
  start: app.start_command,
  port: String(app.port),
  repo: app.repo_url || '',
  branch: app.branch || '',
  dir: app.work_dir || '',
  health: app.health_path || '',
});

export default function AppSettings({ app, status, onChange, onDeploy }: AppSettingsProps) {
  const navigate = useNavigate();
  const [form, setForm] = useState(() => formOf(app));
  const [formError, setFormError] = useState('');
  const [envs, setEnvs] = useState<EnvVar[]>([]);
  const [envsEdited, setEnvsEdited] = useState(false);
  const [envError, setEnvError] = useState('');
  const [domains, setDomains] = useState<DomainEntry[]>([]);
  const [newDomain, setNewDomain] = useState('');
  const [domainError, setDomainError] = useState('');
  // What it takes for saved changes to reach the running app.
  const [pending, setPending] = useState<'' | 'restart' | 'deploy'>('');
  const [restarting, setRestarting] = useState(false);
  const [confirming, setConfirming] = useState<'' | 'rotate' | 'delete'>('');

  useEffect(() => {
    listEnvs(app.id).then(setEnvs).catch(() => { /* transient */ });
    listDomains(app.id).then(setDomains).catch(() => { /* transient */ });
  }, [app.id]);

  const host = serverHost(status);
  const saved = formOf(app);
  const edited = (Object.keys(saved) as (keyof typeof saved)[]).some(k => saved[k] !== form[k]);
  const needs = (n: 'restart' | 'deploy') => setPending(p => (app.status !== 'running' ? '' : p === 'deploy' ? p : n));

  const field = (key: keyof typeof form) => ({
    id: `app-${key}`,
    className: 'mono',
    value: form[key],
    onChange: (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value }),
  });

  async function saveForm(e: FormEvent) {
    e.preventDefault();
    setFormError('');
    try {
      await updateApp(app.id, {
        name: form.name,
        start_command: form.start,
        build_command: form.build,
        port: parseInt(form.port, 10) || undefined,
        repo_url: form.repo || undefined,
        branch: form.branch || undefined,
        work_dir: form.dir || undefined,
        health_path: form.health,
      });
      const rebuild = form.build !== saved.build || form.repo !== saved.repo || form.branch !== saved.branch;
      await onChange();
      needs(rebuild ? 'deploy' : 'restart');
      toast('Saved');
    } catch (err) {
      setFormError(errMsg(err));
    }
  }

  async function saveEnvs(e: FormEvent) {
    e.preventDefault();
    setEnvError('');
    const list = envs.filter(v => v.key.trim() !== '');
    const invalid = findInvalidEnv(list);
    if (invalid) {
      setEnvError(invalid);
      return;
    }
    try {
      await replaceEnvs(app.id, list);
      setEnvs(list);
      setEnvsEdited(false);
      needs('restart');
      toast('Saved');
    } catch (err) {
      setEnvError(errMsg(err));
    }
  }

  async function restart() {
    setRestarting(true);
    try {
      await restartApp(app.id);
      setPending('');
      toast(`${app.name} restarted with the new settings`);
      await onChange();
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setRestarting(false);
    }
  }

  async function changeDomains(action: () => Promise<unknown>, message: string) {
    setDomainError('');
    try {
      await action();
      setNewDomain('');
      setDomains(await listDomains(app.id));
      toast(message);
      await onChange();
    } catch (err) {
      setDomainError(errMsg(err));
    }
  }

  async function copyWebhook() {
    try {
      await navigator.clipboard.writeText(`${window.location.origin}/hooks/${app.id}?secret=${app.webhook_secret}`);
      toast('Copied');
    } catch {
      toast('Copying needs HTTPS. Set a dashboard address on the Server page first.', 'error');
    }
  }

  async function rotate() {
    setConfirming('');
    try {
      await rotateWebhookSecret(app.id);
      await onChange();
      toast('New URL made. The old one no longer works.');
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function remove() {
    setConfirming('');
    try {
      await deleteApp(app.id);
      navigate('/');
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  return (
    <>
      {pending && (
        <div className="notice notice-act" role="status">
          <span>Saved. {app.name} is still running with the old settings.</span>
          {pending === 'restart'
            ? <button className="btn btn-main btn-small" onClick={restart} disabled={restarting}>{restarting ? <span className="spinner" /> : 'Restart it'}</button>
            : <button className="btn btn-main btn-small" onClick={onDeploy}>Deploy it</button>}
        </div>
      )}

      <div className="split">
        <div>
          <section>
            <h2>Your own domain</h2>
            <ul className="rows">
              {domains.map(d => (
                <li key={d.id} className="row-between">
                  <a href={`https://${d.domain}`} target="_blank" rel="noreferrer">{d.domain}</a>
                  <button className="link" onClick={() => changeDomains(() => removeDomain(app.id, d.domain), 'Domain removed')}>Remove</button>
                </li>
              ))}
            </ul>
            <form
              className="inline-form"
              onSubmit={e => {
                e.preventDefault();
                const domain = newDomain.trim().toLowerCase();
                if (domain) changeDomains(() => addDomain(app.id, domain), 'Added. HTTPS turns on once its DNS points here.');
              }}
            >
              <input placeholder="example.com" aria-label="Domain" value={newDomain} onChange={e => setNewDomain(e.target.value)} />
              <button className="btn" disabled={!newDomain.trim() || !status?.caddy.running}>Add</button>
            </form>
            {domainError && <p className="error" role="alert">{domainError}</p>}
            <p className="hint">
              {status && !status.caddy.running
                ? <>Caddy isn't running, so domains can't be served. <Link to="/">Set it up</Link> first.</>
                : <>Point an A record at {host ? <code>{host}</code> : 'this server'}. HTTPS is set up for you.</>}
            </p>
          </section>

          <section>
            <h2>Variables</h2>
            <form onSubmit={saveEnvs}>
              <EnvEditor envs={envs} onChange={next => { setEnvs(next); setEnvsEdited(true); }} />
              {envError && <p className="error" role="alert">{envError}</p>}
              {envsEdited && <button className="btn btn-main form-save">Save variables</button>}
            </form>
          </section>
        </div>

        <div>
          <section>
            <h2>How it runs</h2>
            <form onSubmit={saveForm}>
              <div className="field"><label htmlFor="app-build">Build</label><input {...field('build')} placeholder="Nothing to build" /></div>
              <div className="field"><label htmlFor="app-start">Start</label><input {...field('start')} /></div>
              <div className="field">
                <label htmlFor="app-health">Health check path</label>
                <input {...field('health')} placeholder="/health" />
                <p className="hint">Deploys wait for it to answer before moving visitors over, so there is no downtime.</p>
              </div>
              <details>
                <summary>Name, port, and code</summary>
                <div className="field"><label htmlFor="app-name">Name</label><input {...field('name')} /></div>
                <div className="field"><label htmlFor="app-port">Port</label><input {...field('port')} inputMode="numeric" /></div>
                {app.work_dir
                  ? <div className="field"><label htmlFor="app-dir">Folder</label><input {...field('dir')} /></div>
                  : <>
                    <div className="field"><label htmlFor="app-repo">Repository</label><input {...field('repo')} placeholder="https://github.com/you/your-app" /></div>
                    <div className="field"><label htmlFor="app-branch">Branch</label><input {...field('branch')} placeholder="main" /></div>
                  </>}
              </details>
              {formError && <p className="error" role="alert">{formError}</p>}
              {edited && (
                <div className="actions form-save">
                  <button className="btn btn-main">Save</button>
                  <button type="button" className="btn" onClick={() => { setForm(saved); setFormError(''); }}>Undo</button>
                </div>
              )}
            </form>
          </section>

          {app.webhook_secret && app.repo_url && (
            <section>
              <h2>Deploy on every push</h2>
              <p className="dim">
                In GitHub, open the repository's Settings, then Webhooks. Add this URL with content type
                application/json. Pushes to <code>{app.branch || 'main'}</code> then deploy by themselves.
              </p>
              <div className="actions form-save">
                <button className="btn" onClick={copyWebhook}>Copy the URL</button>
                <button className="btn btn-quiet" onClick={() => setConfirming('rotate')}>Make a new one</button>
              </div>
            </section>
          )}

          <section>
            <button className="link link-bad" onClick={() => setConfirming('delete')}>Delete {app.name}</button>
          </section>
        </div>
      </div>

      <ConfirmDialog
        open={confirming === 'rotate'}
        title="Make a new webhook URL?"
        message="The current one stops working right away. Update GitHub or your CI with the new one."
        confirmLabel="Make a new one"
        danger
        onConfirm={rotate}
        onCancel={() => setConfirming('')}
      />
      <ConfirmDialog
        open={confirming === 'delete'}
        title={`Delete ${app.name}?`}
        message={app.work_dir
          ? 'It stops and leaves flightdeck. Your folder on the server is left alone.'
          : 'It stops, and its files and logs on this server are deleted. This cannot be undone.'}
        confirmLabel={`Delete ${app.name}`}
        danger
        onConfirm={remove}
        onCancel={() => setConfirming('')}
      />
    </>
  );
}
