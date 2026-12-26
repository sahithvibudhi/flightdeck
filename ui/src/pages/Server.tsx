import { useState, useEffect, useCallback, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  getSettings, getSystemInfo, getStatus, getServerMetrics, listApps, updatePanelDomain, changePassword, updateGitToken,
  installRuntime, updateNotifications, testNotifications, clearToken, errMsg,
  type Settings, type SystemInfo, type Status, type App,
} from '../api';
import { parseTimestamp } from '../lib/time';
import { gb, memoryText } from '../lib/format';
import { calmMood } from '../lib/mood';
import { serverHost } from '../lib/appUrl';
import { getThemePref, applyTheme, type ThemePref } from '../lib/theme';
import { toast } from '../components/toastBus';
import ConfirmDialog from '../components/ConfirmDialog';
import Layout from '../components/Layout';
import Hills, { type HillSample } from '../components/Hills';

const THEMES: { key: ThemePref; label: string }[] = [
  { key: 'system', label: 'Like my computer' },
  { key: 'dark', label: 'Dark' },
  { key: 'light', label: 'Light' },
];

const emptyNotify = { discord: '', telegram_token: '', telegram_chat: '', webhook: '' };

export default function Server() {
  const navigate = useNavigate();
  const [settings, setSettings] = useState<Settings | null>(null);
  const [system, setSystem] = useState<SystemInfo | null>(null);
  const [status, setStatus] = useState<Status | null>(null);
  const [apps, setApps] = useState<App[]>([]);
  const [samples, setSamples] = useState<HillSample[]>([]);
  const [domain, setDomain] = useState('');
  const [gitToken, setGitToken] = useState('');
  const [notify, setNotify] = useState(emptyNotify);
  const [pw, setPw] = useState({ current: '', next: '' });
  const [pwError, setPwError] = useState('');
  const [installing, setInstalling] = useState('');
  const [latestTag, setLatestTag] = useState('');
  const [theme, setTheme] = useState<ThemePref>(getThemePref);
  const [confirmingGit, setConfirmingGit] = useState(false);

  const loadSettings = useCallback(() => Promise.all([getSettings(), getSystemInfo()])
    .then(([s, sys]) => {
      setSettings(s);
      setSystem(sys);
      setDomain(s.panel_domain || '');
      setNotify({
        discord: s.notify_discord || '', telegram_token: s.notify_telegram_token || '',
        telegram_chat: s.notify_telegram_chat || '', webhook: s.notify_webhook || '',
      });
    })
    .catch(() => { /* the offline line covers hard failures */ }), []);

  const loadUsage = useCallback(() => {
    getStatus().then(setStatus).catch(() => { /* transient */ });
    listApps().then(setApps).catch(() => { /* transient */ });
    getServerMetrics().then(m => setSamples(m.snapshots.map(s => ({
      at: parseTimestamp(s.timestamp)?.getTime() ?? 0, cpu: s.cpu_percent, mem: s.memory_used_mb,
    })))).catch(() => { /* transient */ });
  }, []);

  useEffect(() => {
    loadSettings();
    loadUsage();
    const interval = setInterval(loadUsage, 10000);
    return () => clearInterval(interval);
  }, [loadSettings, loadUsage]);

  /*
  Update check runs in the visitor's browser against the public GitHub
  API, so the server needs no outbound access. Silent on any failure.
  */
  useEffect(() => {
    fetch('https://api.github.com/repos/sahithvibudhi/flightdeck/releases/latest')
      .then(r => (r.ok ? r.json() : null))
      .then(rel => { if (rel?.tag_name) setLatestTag(rel.tag_name); })
      .catch(() => { /* offline or rate limited */ });
  }, []);

  async function save(action: () => Promise<unknown>, message: string) {
    try {
      await action();
      await loadSettings();
      toast(message);
      return true;
    } catch (err) {
      toast(errMsg(err), 'error');
      return false;
    }
  }

  async function install(name: string) {
    setInstalling(name);
    await save(() => installRuntime(name), `${name} is ready`);
    setInstalling('');
    loadUsage();
  }

  async function savePassword(e: FormEvent) {
    e.preventDefault();
    setPwError('');
    if (pw.next.length < 8) {
      setPwError('Use at least 8 characters');
      return;
    }
    try {
      await changePassword(pw.current, pw.next);
      setPw({ current: '', next: '' });
      toast('Password changed');
    } catch (err) {
      setPwError(errMsg(err));
    }
  }

  const server = status?.server;
  const outdated = latestTag && system && system.version !== 'dev' && latestTag !== system.version;
  const runtimes = system ? [{ name: 'caddy', version: system.caddy.version || '', installed: system.caddy.running }, ...system.runtimes] : [];

  return (
    <Layout
      title="Server"
      mood={calmMood()}
      hero={
        <div className="hero-short">
          <h1>{serverHost(system) || 'This server'}</h1>
          <p className="lead">{system ? `${osName(system.os)} on ${system.arch}, flightdeck ${system.version}` : ''}</p>
        </div>
      }
      hills={<Hills of="This server" samples={samples} memTotal={server?.memory_total_mb || 0} />}
    >
      {server && (
        <dl className="specs">
          <div><dt>CPU</dt><dd>{server.cpu_percent.toFixed(0)}<small>%</small></dd></div>
          <div><dt>Memory</dt><dd>{gb(server.memory_used_mb)}<small>of {gb(server.memory_total_mb)} GB</small></dd></div>
          <div><dt>Disk</dt><dd>{gb(server.disk_used_mb)}<small>of {gb(server.disk_total_mb)} GB</small></dd></div>
          <div><dt>Apps up</dt><dd>{apps.filter(a => a.status === 'running').length}<small>of {apps.length}</small></dd></div>
        </dl>
      )}

      {server && <MemoryBar used={server.memory_used_mb} total={server.memory_total_mb} apps={apps} />}

      <div className="split">
        <div>
          <section>
            <h2>What it can run</h2>
            <ul className="rows">
              {runtimes.map(r => (
                <li key={r.name} className="row-between">
                  <strong>{runtimeName(r.name)}</strong>
                  {r.installed ? <span className="dim">{r.version && r.version !== 'unknown' ? r.version : 'Ready'}</span> : (
                    <button className="link" onClick={() => install(r.name)} disabled={installing !== ''}>
                      {installing === r.name ? <><span className="spinner" /> Installing, this can take minutes</> : r.name === 'caddy' ? 'Set up' : 'Install'}
                    </button>
                  )}
                </li>
              ))}
            </ul>
          </section>

          <section>
            <h2>Update</h2>
            <p className="dim">
              {outdated ? `${latestTag} is out. ` : ''}Run <code>sudo flightdeck upgrade</code> on the server. Your apps keep running.{' '}
              <a href="https://github.com/sahithvibudhi/flightdeck/releases" target="_blank" rel="noreferrer">What's new</a>
            </p>
          </section>

          <section>
            <h2>Look</h2>
            <div className="choice choice-flat" role="radiogroup" aria-label="Look">
              {THEMES.map(t => (
                <label key={t.key} className={theme === t.key ? 'choice-on' : ''}>
                  <input type="radio" name="theme" checked={theme === t.key} onChange={() => { applyTheme(t.key); setTheme(t.key); }} className="visually-hidden" />
                  <strong>{t.label}</strong>
                </label>
              ))}
            </div>
          </section>
        </div>

        <div>
          <section>
            <h2>Dashboard address</h2>
            <form className="inline-form" onSubmit={e => { e.preventDefault(); save(() => updatePanelDomain(domain.trim().toLowerCase()), 'Saved'); }}>
              <input aria-label="Dashboard address" value={domain} onChange={e => setDomain(e.target.value)} placeholder="deck.example.com" />
              <button className="btn" disabled={!settings || domain.trim().toLowerCase() === (settings.panel_domain || '')}>Save</button>
            </form>
            <p className="hint">Opens this dashboard over HTTPS. Point an A record at the server first.</p>
          </section>

          <section>
            <h2>Private repositories</h2>
            {settings?.has_git_token ? (
              <div className="row-between">
                <span className="dim">A GitHub token is saved.</span>
                <button className="link" onClick={() => setConfirmingGit(true)}>Remove</button>
              </div>
            ) : (
              <>
                <form className="inline-form" onSubmit={async e => { e.preventDefault(); if (await save(() => updateGitToken(gitToken.trim()), 'Saved')) setGitToken(''); }}>
                  <input aria-label="GitHub token" type="password" autoComplete="off" value={gitToken} onChange={e => setGitToken(e.target.value)} placeholder="github_pat_..." />
                  <button className="btn" disabled={!gitToken.trim()}>Save</button>
                </form>
                <p className="hint">A token with read access to Contents.</p>
              </>
            )}
          </section>

          <section>
            <details>
              <summary>Tell me when something breaks{(notify.discord || notify.telegram_token || notify.webhook) && settings ? ' (on)' : ''}</summary>
              <form onSubmit={e => { e.preventDefault(); save(() => updateNotifications(notify), 'Saved'); }}>
                <p className="hint">Crashes, failed deploys, and finished deploys. Fill in the ones you want.</p>
                <div className="field"><label htmlFor="n-discord">Discord webhook URL</label><input id="n-discord" value={notify.discord} onChange={e => setNotify({ ...notify, discord: e.target.value })} placeholder="https://discord.com/api/webhooks/..." /></div>
                <div className="field"><label htmlFor="n-tg">Telegram bot token</label><input id="n-tg" type="password" autoComplete="off" value={notify.telegram_token} onChange={e => setNotify({ ...notify, telegram_token: e.target.value })} placeholder="123456:ABC..." /></div>
                <div className="field"><label htmlFor="n-chat">Telegram chat ID</label><input id="n-chat" value={notify.telegram_chat} onChange={e => setNotify({ ...notify, telegram_chat: e.target.value })} placeholder="-100123456789" /></div>
                <div className="field"><label htmlFor="n-hook">Any other webhook URL</label><input id="n-hook" value={notify.webhook} onChange={e => setNotify({ ...notify, webhook: e.target.value })} placeholder="https://example.com/hook" /></div>
                <div className="actions">
                  <button className="btn btn-main">Save</button>
                  <button type="button" className="btn" onClick={() => save(async () => { await updateNotifications(notify); await testNotifications(); }, 'Saved and sent. Check that it arrived.')}>Save and send a test</button>
                </div>
              </form>
            </details>
          </section>

          <section>
            <details>
              <summary>Change password</summary>
              <form onSubmit={savePassword}>
                <div className="field"><label htmlFor="pw-now">Current password</label><input id="pw-now" type="password" autoComplete="current-password" value={pw.current} onChange={e => setPw({ ...pw, current: e.target.value })} /></div>
                <div className="field"><label htmlFor="pw-new">New password</label><input id="pw-new" type="password" autoComplete="new-password" value={pw.next} onChange={e => setPw({ ...pw, next: e.target.value })} placeholder="At least 8 characters" /></div>
                {pwError && <p className="error" role="alert">{pwError}</p>}
                <button className="btn btn-main" disabled={!pw.current || !pw.next}>Change it</button>
              </form>
            </details>
          </section>

          <section>
            <button className="link" onClick={() => { clearToken(); navigate('/login'); }}>
              Log out{settings ? ` ${settings.admin_username}` : ''}
            </button>
          </section>
        </div>
      </div>

      <ConfirmDialog
        open={confirmingGit}
        title="Remove the GitHub token?"
        message="Deploys of private repositories fail until you add another."
        confirmLabel="Remove"
        danger
        onConfirm={() => { setConfirmingGit(false); save(() => updateGitToken(''), 'Removed'); }}
        onCancel={() => setConfirmingGit(false)}
      />
    </Layout>
  );
}

// Where the memory goes: each app, everything else, and what is free.
function MemoryBar({ used, total, apps }: { used: number; total: number; apps: App[] }) {
  const running = apps.filter(a => a.status === 'running' && a.memory_mb > 0).sort((a, b) => b.memory_mb - a.memory_mb);
  const inApps = running.reduce((n, a) => n + a.memory_mb, 0);
  const top = running.slice(0, 4);
  const more = running.slice(4);
  const parts = [
    ...top.map(a => ({ key: a.id, label: a.name, mb: a.memory_mb, kind: 'app' })),
    ...(more.length > 0 ? [{ key: 'more', label: `${more.length} more`, mb: more.reduce((n, a) => n + a.memory_mb, 0), kind: 'app' }] : []),
    { key: 'system', label: 'The system', mb: Math.max(used - inApps, 0), kind: 'system' },
    { key: 'free', label: 'Free', mb: Math.max(total - used, 0), kind: 'free' },
  ];
  return (
    <section>
      <h2>Where the memory goes</h2>
      <div className="membar" aria-hidden="true">
        {parts.map(p => <span key={p.key} className={`membar-${p.kind}`} style={{ flexGrow: p.mb }} />)}
      </div>
      <ul className="membar-key">
        {parts.map(p => <li key={p.key}><span className={`swatch membar-${p.kind}`} />{p.label} <span className="dim num">{memoryText(p.mb)}</span></li>)}
      </ul>
    </section>
  );
}

const osName = (os: string) => ({ linux: 'Linux', darwin: 'macOS' })[os] || os;
const runtimeName = (n: string) => ({ caddy: 'Caddy, for domains and HTTPS', node: 'Node.js', nodejs: 'Node.js', python: 'Python', go: 'Go', bun: 'Bun', deno: 'Deno', docker: 'Docker' })[n.toLowerCase()] || n;
