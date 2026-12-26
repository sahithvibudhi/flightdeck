import { useState, useEffect, useRef, type FormEvent } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import {
  createApp, deployApp, detectRepo, detectFolder, detectZip, uploadZip, installRuntime,
  replaceEnvs, updateGitToken, errMsg, findInvalidEnv, ApiError,
  type Detected, type EnvVar,
} from '../api';
import { FolderIcon, UploadIcon, GitHubIcon } from '../components/Icons';
import { repoLabel } from '../lib/repo';
import { toast } from '../components/toastBus';
import EnvEditor from '../components/EnvEditor';
import Layout from '../components/Layout';

type Source = 'repo' | 'zip' | 'folder';

const SOURCES: { key: Source; label: string; icon: React.ReactNode }[] = [
  { key: 'repo', label: 'Git repository', icon: <GitHubIcon /> },
  { key: 'zip', label: 'Zip file', icon: <UploadIcon /> },
  { key: 'folder', label: 'Folder on server', icon: <FolderIcon /> },
];

function toAppName(path: string): string {
  const last = path.replace(/\/+$/, '').split('/').pop() || '';
  return last.replace(/\.(git|zip)$/, '').toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 63);
}

/*
Two steps. First, where the code is; the server reads it and works out
how to run it. Then a prefilled form to check, and Deploy. The app page
takes over from there and shows the deploy live.
*/
export default function Deploy() {
  const navigate = useNavigate();
  const [params] = useSearchParams();

  const [source, setSource] = useState<Source>('repo');
  const [repoUrl, setRepoUrl] = useState(params.get('repo') || '');
  const [workDir, setWorkDir] = useState('');
  const [zip, setZip] = useState<File | null>(null);
  const [gitToken, setGitToken] = useState('');
  const [needsToken, setNeedsToken] = useState(false);

  const [found, setFound] = useState<Detected | null>(null);
  const [name, setName] = useState('');
  const [branch, setBranch] = useState('');
  const [startCmd, setStartCmd] = useState('');
  const [buildCmd, setBuildCmd] = useState('');
  const [port, setPort] = useState('');
  const [healthPath, setHealthPath] = useState('');
  const [envs, setEnvs] = useState<EnvVar[]>([]);

  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');

  const ready = source === 'repo' ? repoUrl.trim() : source === 'zip' ? zip : workDir.trim();
  const from = source === 'repo' ? repoUrl.trim() : source === 'zip' ? zip?.name || '' : workDir.trim();

  async function inspect() {
    setError('');
    setBusy('Reading the code...');
    try {
      if (gitToken.trim()) await updateGitToken(gitToken.trim());
      const d = source === 'repo' ? await detectRepo(from)
        : source === 'zip' ? await detectZip(zip!)
        : await detectFolder(from);
      setName(toAppName(from));
      setBranch(d.branch);
      setStartCmd(d.start_command);
      setBuildCmd(d.build_command);
      setNeedsToken(false);
      setFound(d);
    } catch (err) {
      setNeedsToken(err instanceof ApiError && err.needsAuth);
      setError(errMsg(err));
    } finally {
      setBusy('');
    }
  }

  // Arriving with ?repo= (from the dashboard) skips straight to step two.
  const started = useRef(false);
  useEffect(() => {
    if (started.current || !params.get('repo')) return;
    started.current = true;
    inspect();
  });

  function chooseSource(s: Source) {
    setSource(s);
    setError('');
    setNeedsToken(false);
  }

  const nameValid = /^[a-z0-9][a-z0-9-]{0,62}$/.test(name);

  async function handleDeploy(e: FormEvent) {
    e.preventDefault();
    setError('');
    const vars = envs.filter(v => v.key.trim() !== '');
    const invalid = findInvalidEnv(vars);
    if (invalid) {
      setError(invalid);
      return;
    }

    let appId = '';
    try {
      if (found && !found.runtime_ready) {
        setBusy(`Installing ${found.runtime}. This can take a minute...`);
        await installRuntime(found.runtime);
        setFound({ ...found, runtime_ready: true });
      }
      setBusy('Creating the app...');
      const app = await createApp({
        name,
        start_command: startCmd,
        build_command: buildCmd || undefined,
        port: port ? parseInt(port, 10) : undefined,
        health_path: healthPath || undefined,
        ...(source === 'repo' ? { repo_url: from, branch: branch || undefined } : {}),
        ...(source === 'folder' ? { work_dir: from } : {}),
      });
      appId = app.id;
      if (source === 'zip') await uploadZip(app.id, zip!);
      if (vars.length > 0) await replaceEnvs(app.id, vars);
      await deployApp(app.id);
      navigate(`/apps/${app.id}`);
    } catch (err) {
      // Once the app exists its own page is the place to fix things.
      if (appId) {
        toast(errMsg(err), 'error');
        navigate(`/apps/${appId}`);
        return;
      }
      setError(errMsg(err));
      setBusy('');
    }
  }

  if (!found) {
    return (
      <Layout title="New app">
        <div className="deploy-wizard fade-in">
          <h1 className="step-title">Deploy an app</h1>
          <p className="step-subtitle">Point to your code. Flightdeck works out how to run it.</p>

          <div className="source-tabs">
            {SOURCES.map(s => (
              <button
                key={s.key}
                type="button"
                className={`source-tab ${source === s.key ? 'source-tab-active' : ''}`}
                aria-pressed={source === s.key}
                onClick={() => chooseSource(s.key)}
              >
                {s.icon} {s.label}
              </button>
            ))}
          </div>

          <form onSubmit={e => { e.preventDefault(); inspect(); }}>
            {source === 'repo' && (
              <div className="form-group">
                <label htmlFor="deploy-repo">Repository URL</label>
                <input
                  id="deploy-repo"
                  className="input-lg"
                  value={repoUrl}
                  onChange={e => setRepoUrl(e.target.value)}
                  placeholder="https://github.com/you/your-app"
                  autoFocus
                />
              </div>
            )}

            {source === 'folder' && (
              <div className="form-group">
                <label htmlFor="deploy-folder">Folder</label>
                <input
                  id="deploy-folder"
                  className="input-lg"
                  value={workDir}
                  onChange={e => setWorkDir(e.target.value)}
                  placeholder="/home/you/your-app"
                  autoFocus
                />
                <p className="form-hint">The app runs from this folder. Your files stay where they are.</p>
              </div>
            )}

            {source === 'zip' && (
              <label
                className={`upload-zone ${zip ? 'upload-zone-active' : ''}`}
                onDragOver={e => e.preventDefault()}
                onDrop={e => {
                  e.preventDefault();
                  const f = e.dataTransfer.files[0];
                  if (f?.name.endsWith('.zip')) setZip(f);
                  else toast('Only .zip files can be uploaded', 'error');
                }}
              >
                {zip ? `${zip.name} (${(zip.size / 1024 / 1024).toFixed(1)} MB)` : 'Drop a .zip here, or click to choose one'}
                <input
                  type="file"
                  accept=".zip"
                  className="visually-hidden"
                  onChange={e => setZip(e.target.files?.[0] || null)}
                />
              </label>
            )}

            {needsToken && (
              <div className="form-group fade-in">
                <label htmlFor="deploy-token">GitHub token</label>
                <input
                  id="deploy-token"
                  type="password"
                  autoComplete="off"
                  value={gitToken}
                  onChange={e => setGitToken(e.target.value)}
                  placeholder="github_pat_..."
                />
                <p className="form-hint">
                  <a href="https://github.com/settings/personal-access-tokens/new" target="_blank" rel="noreferrer">Create one</a>{' '}
                  with read access to Contents. It is saved on this server for later deploys.
                </p>
              </div>
            )}

            {error && <p className="error-msg">{error}</p>}
            <button type="submit" className="btn btn-primary btn-lg btn-block mt-md" disabled={!ready || !!busy}>
              {busy ? <><span className="spinner" /> {busy}</> : 'Continue'}
            </button>
          </form>
        </div>
      </Layout>
    );
  }

  return (
    <Layout title="New app">
      <form className="deploy-wizard fade-in" onSubmit={handleDeploy}>
        <h1 className="step-title">
          {found.start_command ? `Looks like ${/^[aeiou]/i.test(found.label) ? 'an' : 'a'} ${found.label}${found.runtime ? ' app' : ''}` : 'How does it start?'}
        </h1>
        <p className="step-subtitle">
          {source === 'repo' ? repoLabel(from) : from}
          {branch && ` (${branch})`}
          {' · '}
          <button type="button" className="btn-link" onClick={() => { setFound(null); setError(''); }} disabled={!!busy}>Change</button>
        </p>

        {!found.start_command && (
          <div className="warning-banner">
            Couldn't tell how to run this code. Enter the command that starts it.
          </div>
        )}

        <div className="form-group">
          <label htmlFor="deploy-name">Name</label>
          <input id="deploy-name" value={name} onChange={e => setName(e.target.value)} placeholder="my-app" />
          {!nameValid && <p className="error-msg">Use lowercase letters, digits, and hyphens</p>}
        </div>
        <div className="form-group">
          <label htmlFor="deploy-build">Build command <span className="label-optional">(optional)</span></label>
          <input id="deploy-build" className="mono" value={buildCmd} onChange={e => setBuildCmd(e.target.value)} placeholder="None" />
        </div>
        <div className="form-group">
          <label htmlFor="deploy-start">Start command</label>
          <input id="deploy-start" className="mono" value={startCmd} onChange={e => setStartCmd(e.target.value)} placeholder="node server.js" />
          <p className="form-hint">Your app must listen on the <code>PORT</code> variable.</p>
        </div>

        <details className="disclosure">
          <summary>Environment variables</summary>
          <EnvEditor envs={envs} onChange={setEnvs} />
        </details>

        <details className="disclosure">
          <summary>Advanced</summary>
          {source === 'repo' && (
            <div className="form-group">
              <label htmlFor="deploy-branch">Branch</label>
              <input id="deploy-branch" value={branch} onChange={e => setBranch(e.target.value)} />
            </div>
          )}
          <div className="form-group">
            <label htmlFor="deploy-health">Health check path</label>
            <input id="deploy-health" value={healthPath} onChange={e => setHealthPath(e.target.value)} placeholder="/health" />
            <p className="form-hint">Later deploys wait for this path to answer before switching over, with zero downtime.</p>
          </div>
          <div className="form-group">
            <label htmlFor="deploy-port">Port</label>
            <input id="deploy-port" inputMode="numeric" value={port} onChange={e => setPort(e.target.value.replace(/\D/g, ''))} placeholder="Chosen automatically" />
          </div>
        </details>

        {error && <p className="error-msg">{error}</p>}
        <div className="deploy-actions">
          <Link to="/" className="btn btn-ghost btn-lg">Cancel</Link>
          <button type="submit" className="btn btn-primary btn-lg" disabled={!!busy || !nameValid || !startCmd.trim()}>
            {busy ? <><span className="spinner" /> {busy}</>
              : found.runtime_ready ? 'Deploy' : `Install ${found.runtime} and deploy`}
          </button>
        </div>
      </form>
    </Layout>
  );
}
