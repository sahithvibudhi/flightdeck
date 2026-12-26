import { useState, useEffect, useRef, type FormEvent } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import {
  createApp, createSampleApp, deployApp, detectRepo, detectFolder, detectZip, uploadZip, installRuntime,
  replaceEnvs, updateGitToken, errMsg, findInvalidEnv, ApiError,
  type Detected, type EnvVar,
} from '../api';
import { FolderIcon, UploadIcon, BranchIcon, PlusIcon, SparkIcon } from '../components/Icons';
import { repoLabel } from '../lib/repo';
import { toast } from '../components/toastBus';
import EnvEditor from '../components/EnvEditor';
import Layout from '../components/Layout';

type Source = 'repo' | 'zip' | 'folder';

const ASK: Record<Source, string> = {
  repo: 'Paste a Git repository. flightdeck works out how to run it.',
  zip: 'Choose a zip of your code. flightdeck works out how to run it.',
  folder: 'Enter the full path. The app runs from there and your files stay where they are.',
};

function toAppName(path: string): string {
  const last = path.replace(/\/+$/, '').split('/').pop() || '';
  return last.replace(/\.(git|zip)$/, '').toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 63);
}

/*
Two steps. First, where the code is; the server reads it and works out
how to run it. Then a prefilled form to check, and Deploy. The app page
takes over from there and shows the deploy live.
*/
export default function Deploy({ first = false }: { first?: boolean }) {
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
    setBusy('Reading the code');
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
        setBusy(`Installing ${found.runtime}, about a minute`);
        await installRuntime(found.runtime);
        setFound({ ...found, runtime_ready: true });
      }
      setBusy('Getting the code');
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

  async function trySample() {
    setBusy('Starting');
    try {
      const app = await createSampleApp();
      navigate(`/apps/${app.id}`);
    } catch (err) {
      setError(errMsg(err));
      setBusy('');
    }
  }

  const heroForm = (
    <form className="ask" onSubmit={e => { e.preventDefault(); inspect(); }}>
      {source === 'repo' && (
        <input
          key="repo"
          aria-label="Repository URL"
          value={repoUrl}
          onChange={e => setRepoUrl(e.target.value)}
          placeholder="https://github.com/you/your-app"
          autoFocus
        />
      )}
      {source === 'folder' && (
        <input
          key="folder"
          aria-label="Folder on this server"
          value={workDir}
          onChange={e => setWorkDir(e.target.value)}
          placeholder="/home/you/your-app"
          autoFocus
        />
      )}
      {source === 'zip' && (
        <label
          className="ask-zip"
          onDragOver={e => e.preventDefault()}
          onDrop={e => {
            e.preventDefault();
            const f = e.dataTransfer.files[0];
            if (f?.name.endsWith('.zip')) setZip(f);
            else toast('Only .zip files can be uploaded', 'error');
          }}
        >
          {zip ? `${zip.name} (${(zip.size / 1024 / 1024).toFixed(1)} MB)` : 'Drop a .zip here, or click to choose one'}
          <input type="file" accept=".zip" className="visually-hidden" onChange={e => setZip(e.target.files?.[0] || null)} />
        </label>
      )}
      <button type="submit" className="btn btn-main" disabled={!ready || !!busy}>
        {busy ? <><span className="spinner" /> Reading</> : 'Continue'}
      </button>
    </form>
  );

  if (!found) {
    const others = ([
      { key: 'repo', icon: <BranchIcon />, title: 'Git repository', note: 'Public or private, on any host.' },
      { key: 'zip', icon: <UploadIcon size={24} />, title: 'Upload a zip', note: 'For code that isn\'t in Git.' },
      { key: 'folder', icon: <FolderIcon size={24} />, title: 'Folder on the server', note: 'Runs where it is. Nothing is moved.' },
    ] as const).filter(o => o.key !== source);
    return (
      <Layout
        title="New app"
        mood="dawn"
        hero={
          <div className="hero-center">
            <h1>{first ? 'Put your first app up' : 'What are you putting up?'}</h1>
            <p className="lead">{ASK[source]}</p>
            {heroForm}
            {error && <p className="error" role="alert">{error}</p>}
            {needsToken && (
              <div className="ask-token">
                <label htmlFor="deploy-token">GitHub token</label>
                <input
                  id="deploy-token"
                  type="password"
                  autoComplete="off"
                  value={gitToken}
                  onChange={e => setGitToken(e.target.value)}
                  placeholder="github_pat_..."
                />
                <p className="hint">
                  <a href="https://github.com/settings/personal-access-tokens/new" target="_blank" rel="noreferrer">Create one</a>{' '}
                  with read access to Contents. It is saved on this server for later deploys.
                </p>
              </div>
            )}
          </div>
        }
      >
        <ul className="ways">
          {others.map(o => (
            <li key={o.key}>
              <button onClick={() => chooseSource(o.key)}>{o.icon}<span><strong>{o.title}</strong><span className="dim">{o.note}</span></span></button>
            </li>
          ))}
          <li>
            <button onClick={trySample} disabled={!!busy}><PlusIcon size={24} /><span><strong>Try a sample</strong><span className="dim">A tiny site, to see how it goes.</span></span></button>
          </li>
          <li>
            <Link to="/agents"><SparkIcon /><span><strong>Let your AI do it</strong><span className="dim">Connect Claude Code or Cursor, then ask.</span></span></Link>
          </li>
        </ul>
      </Layout>
    );
  }

  return (
    <Layout
      title="New app"
      mood="dawn"
      hero={
        <div className="hero-center">
          <h1>{found.start_command ? `Looks like ${/^[aeiou]/i.test(found.label) ? 'an' : 'a'} ${found.label}${found.runtime ? ' app' : ''}` : 'How does it start?'}</h1>
          <p className="lead">
            {source === 'repo' ? repoLabel(from) : from}{branch && `, ${branch} branch`}.{' '}
            {!found.start_command ? 'Enter the command that runs it below.'
              : !found.runtime ? '' : found.runtime_ready ? `${found.runtime} is ready on this server.` : `${found.runtime} gets installed first.`}
          </p>
          <div className="actions">
            <button type="submit" form="deploy-form" className="btn btn-main btn-big" disabled={!!busy || !nameValid || !startCmd.trim()}>
              {busy ? <><span className="spinner" /> {busy}</> : 'Put it online'}
            </button>
            <button type="button" className="btn btn-glass btn-big" onClick={() => { setFound(null); setError(''); }} disabled={!!busy}>Back</button>
          </div>
          {error && <p className="error" role="alert">{error}</p>}
        </div>
      }
    >
      <form id="deploy-form" onSubmit={handleDeploy}>
        <div className="fields-3">
          <div className="field">
            <label htmlFor="deploy-name">Name</label>
            <input id="deploy-name" className="mono" value={name} onChange={e => setName(e.target.value)} placeholder="my-app" />
            {!nameValid && <p className="error">Use lowercase letters, digits, and hyphens</p>}
          </div>
          <div className="field">
            <label htmlFor="deploy-build">Build</label>
            <input id="deploy-build" className="mono" value={buildCmd} onChange={e => setBuildCmd(e.target.value)} placeholder="Nothing to build" />
          </div>
          <div className="field">
            <label htmlFor="deploy-start">Start</label>
            <input id="deploy-start" className="mono" value={startCmd} onChange={e => setStartCmd(e.target.value)} placeholder="node server.js" />
            <p className="hint">It must listen on the <code>PORT</code> variable.</p>
          </div>
        </div>

        <details>
          <summary>Variables</summary>
          <EnvEditor envs={envs} onChange={setEnvs} />
        </details>

        <details>
          <summary>More options</summary>
          <div className="fields-3">
            {source === 'repo' && (
              <div className="field">
                <label htmlFor="deploy-branch">Branch</label>
                <input id="deploy-branch" className="mono" value={branch} onChange={e => setBranch(e.target.value)} />
              </div>
            )}
            <div className="field">
              <label htmlFor="deploy-health">Health check path</label>
              <input id="deploy-health" className="mono" value={healthPath} onChange={e => setHealthPath(e.target.value)} placeholder="/health" />
              <p className="hint">Later deploys wait for it to answer before switching over, so there is no downtime.</p>
            </div>
            <div className="field">
              <label htmlFor="deploy-port">Port</label>
              <input id="deploy-port" className="mono" inputMode="numeric" value={port} onChange={e => setPort(e.target.value.replace(/\D/g, ''))} placeholder="Picked for you" />
            </div>
          </div>
        </details>
      </form>
    </Layout>
  );
}
