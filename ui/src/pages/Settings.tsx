import { useState, useEffect, type FormEvent } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
  getSettings, updatePanelDomain, changePassword,
  updateGitToken, getSystemInfo, installRuntime,
  updateNotifications, testNotifications,
  listApiTokens, createApiToken, deleteApiToken,
  errMsg,
  type Settings as SettingsType, type SystemInfo, type ApiToken,
} from '../api';
import { toast } from '../components/toastBus';
import { relativeTime, exactTime } from '../lib/time';
import ConfirmDialog from '../components/ConfirmDialog';
import Layout from '../components/Layout';
import McpCard from '../components/McpCard';

const TABS = [
  { key: 'server', label: 'Server' },
  { key: 'git', label: 'Git' },
  { key: 'agents', label: 'Agents & tokens' },
  { key: 'notifications', label: 'Notifications' },
  { key: 'account', label: 'Account' },
];

export default function Settings() {
  const [params, setParams] = useSearchParams();
  const tab = TABS.find(t => t.key === params.get('tab'))?.key || 'server';
  const [settings, setSettings] = useState<SettingsType | null>(null);
  const [system, setSystem] = useState<SystemInfo | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [domain, setDomain] = useState('');
  const [gitToken, setGitToken] = useState('');
  const [currentPw, setCurrentPw] = useState('');
  const [newPw, setNewPw] = useState('');
  const [confirmPw, setConfirmPw] = useState('');
  const [pwError, setPwError] = useState('');
  const [installing, setInstalling] = useState<string | null>(null);
  const [installOutput, setInstallOutput] = useState<{ name: string; output: string } | null>(null);
  const [replacingToken, setReplacingToken] = useState(false);
  const [confirmingTokenRemoval, setConfirmingTokenRemoval] = useState(false);
  const [notifyDiscord, setNotifyDiscord] = useState('');
  const [notifyTgToken, setNotifyTgToken] = useState('');
  const [notifyTgChat, setNotifyTgChat] = useState('');
  const [notifyWebhook, setNotifyWebhook] = useState('');
  const [testingNotify, setTestingNotify] = useState(false);
  const [apiTokens, setApiTokens] = useState<ApiToken[]>([]);
  const [tokenName, setTokenName] = useState('');
  const [tokenScope, setTokenScope] = useState('read');
  const [newToken, setNewToken] = useState('');
  const [tokenCopied, setTokenCopied] = useState(false);
  const [deletingToken, setDeletingToken] = useState<ApiToken | null>(null);
  const [latestTag, setLatestTag] = useState('');

  useEffect(() => { loadAll(); }, []);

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

  async function loadAll() {
    try {
      const [s, sys, tokens] = await Promise.all([getSettings(), getSystemInfo(), listApiTokens()]);
      setSettings(s);
      setSystem(sys);
      setApiTokens(tokens);
      setDomain(s.panel_domain || '');
      setNotifyDiscord(s.notify_discord || '');
      setNotifyTgToken(s.notify_telegram_token || '');
      setNotifyTgChat(s.notify_telegram_chat || '');
      setNotifyWebhook(s.notify_webhook || '');
      setLoaded(true);
    } catch { /* transient; the offline banner covers hard failures */ }
  }

  async function handleDomain(e: FormEvent) {
    e.preventDefault();
    try {
      await updatePanelDomain(domain.trim().toLowerCase());
      toast('Domain updated');
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function handleGitToken(e: FormEvent) {
    e.preventDefault();
    try {
      await updateGitToken(gitToken);
      setGitToken('');
      setReplacingToken(false);
      await loadAll();
      toast('Git token updated');
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function handleRemoveToken() {
    setConfirmingTokenRemoval(false);
    try {
      await updateGitToken('');
      await loadAll();
      toast('Git token removed');
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function handleInstall(name: string) {
    setInstalling(name);
    setInstallOutput(null);
    try {
      const res = await installRuntime(name);
      toast(`${name} installed`);
      if (res.output?.trim()) {
        setInstallOutput({ name, output: res.output.trim() });
      }
      await loadAll();
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setInstalling(null);
    }
  }

  async function handleNotifications(e: FormEvent) {
    e.preventDefault();
    try {
      await updateNotifications({
        discord: notifyDiscord,
        telegram_token: notifyTgToken,
        telegram_chat: notifyTgChat,
        webhook: notifyWebhook,
      });
      toast('Notification settings saved');
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function handleCreateToken(e: FormEvent) {
    e.preventDefault();
    try {
      const created = await createApiToken(tokenName.trim(), tokenScope);
      setNewToken(created.token);
      setTokenCopied(false);
      setTokenName('');
      setApiTokens(await listApiTokens());
      toast(`Token "${created.name}" created`);
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  /*
  Testing unsaved values is a trap: save the form first so the test
  exercises exactly what is on screen.
  */
  async function handleTestNotifications() {
    setTestingNotify(true);
    try {
      await updateNotifications({
        discord: notifyDiscord,
        telegram_token: notifyTgToken,
        telegram_chat: notifyTgChat,
        webhook: notifyWebhook,
      });
      await testNotifications();
      toast('Saved and sent. Check that the test arrived.');
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setTestingNotify(false);
    }
  }

  async function handleDeleteToken() {
    if (!deletingToken) return;
    const target = deletingToken;
    setDeletingToken(null);
    try {
      await deleteApiToken(target.id);
      setApiTokens(await listApiTokens());
      toast(`Token "${target.name}" deleted`);
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  async function copyNewToken() {
    try {
      await navigator.clipboard.writeText(newToken);
      setTokenCopied(true);
      setTimeout(() => setTokenCopied(false), 2000);
    } catch {
      toast('Could not copy the token, copy it manually', 'error');
    }
  }

  async function handlePassword(e: FormEvent) {
    e.preventDefault();
    setPwError('');
    if (newPw.length < 8) {
      setPwError('New password must be at least 8 characters');
      return;
    }
    if (newPw !== confirmPw) {
      setPwError('New passwords do not match');
      return;
    }
    try {
      await changePassword(currentPw, newPw);
      setCurrentPw('');
      setNewPw('');
      setConfirmPw('');
      toast('Password updated');
    } catch (err) {
      setPwError(errMsg(err));
    }
  }

  if (!loaded) {
    return (
      <Layout title="Settings">
        <div className="container">
          <h1>Settings</h1>
          <div className="settings-grid">
            {[0, 1, 2].map(i => <div key={i} className="skeleton" style={{ height: 180 }} />)}
          </div>
        </div>
      </Layout>
    );
  }

  return (
    <Layout title="Settings">
      <div className="container fade-in">
        <h1 className="step-title">Settings</h1>
        <div className="tabs-wrap">
          <div className="tabs" role="tablist" aria-label="Settings sections">
            {TABS.map(t => (
              <button
                key={t.key}
                role="tab"
                aria-selected={tab === t.key}
                className={`tab ${tab === t.key ? 'tab-active' : ''}`}
                onClick={() => setParams({ tab: t.key }, { replace: true })}
              >
                {t.label}
              </button>
            ))}
          </div>
        </div>

        <div className="settings-grid">
          {tab === 'server' && <>
          {system && (
            <div className="card">
              <h2>Runtimes</h2>
              <div className="runtime-grid">
                <div className={`runtime-card ${system.caddy.running ? '' : 'runtime-card-missing'}`}>
                  <div className="runtime-card-header">
                    <span className={`runtime-dot ${system.caddy.running ? 'runtime-dot-ok' : 'runtime-dot-fail'}`} />
                    <span className="runtime-card-name">Caddy</span>
                  </div>
                  <span className="runtime-card-version">
                    {system.caddy.running
                      ? (system.caddy.version && system.caddy.version !== 'unknown' ? system.caddy.version : 'running')
                      : 'Not running, so domains and HTTPS are off'}
                  </span>
                  {!system.caddy.running && (
                    <button
                      className="btn btn-primary btn-sm"
                      onClick={() => handleInstall('caddy')}
                      disabled={installing !== null}
                      style={{ width: '100%', marginTop: 8 }}
                    >
                      {installing === 'caddy' ? <><span className="spinner" /> Installing...</> : 'Install & start'}
                    </button>
                  )}
                </div>
                {system.runtimes.map(r => (
                  <div key={r.name} className={`runtime-card ${r.installed ? '' : 'runtime-card-installable'}`}>
                    <div className="runtime-card-header">
                      <span className={`runtime-dot ${r.installed ? 'runtime-dot-ok' : 'runtime-dot-fail'}`} />
                      <span className="runtime-card-name">{r.name}</span>
                    </div>
                    <span className="runtime-card-version">
                      {r.installed ? r.version : 'Not installed'}
                    </span>
                    {!r.installed && (
                      <button
                        className="btn btn-primary btn-sm"
                        onClick={() => handleInstall(r.name)}
                        disabled={installing !== null}
                        style={{ width: '100%', marginTop: 8 }}
                      >
                        {installing === r.name ? <><span className="spinner" /> Installing...</> : 'Install'}
                      </button>
                    )}
                  </div>
                ))}
              </div>
              {installing && (
                <p className="form-hint mt-sm">
                  Installing {installing}. This can take a few minutes; other installs are disabled meanwhile.
                </p>
              )}
              {installOutput && (
                <div className="mt-sm">
                  <div className="flex-between">
                    <span className="form-hint">Install output for {installOutput.name}</span>
                    <button className="btn btn-ghost btn-sm" onClick={() => setInstallOutput(null)}>Dismiss</button>
                  </div>
                  <div className="pull-output">{installOutput.output}</div>
                </div>
              )}
              <p className="form-hint mt-sm">
                {system.os}/{system.arch}
              </p>
            </div>
          )}

          <div className="card">
            <h2>Dashboard domain</h2>
            <form onSubmit={handleDomain}>
              <div className="form-group">
                <label htmlFor="panel-domain">Domain</label>
                <input id="panel-domain" value={domain} onChange={e => setDomain(e.target.value)} placeholder="admin.example.com" />
                <p className="form-hint">Serves this dashboard over HTTPS. Point the domain's A record at this server first.</p>
              </div>
              <button type="submit" className="btn btn-primary btn-sm">Update domain</button>
            </form>
          </div>

          <div className="card">
            <div className="about-row">
              <div>
                <div className="about-name">flightdeck {system?.version || ''}</div>
                <p className="form-hint">
                  {latestTag && system?.version && system.version !== 'dev' && latestTag !== system.version
                    ? `${latestTag} is available. Run: sudo flightdeck upgrade`
                    : 'Update with: sudo flightdeck upgrade. Running apps are not touched.'}
                </p>
              </div>
              <a
                className="btn btn-secondary btn-sm"
                href="https://github.com/sahithvibudhi/flightdeck/releases"
                target="_blank"
                rel="noreferrer"
              >
                Releases
              </a>
            </div>
          </div>
          </>}

          {tab === 'git' && <>
          <div className="card">
            <h2>Git Authentication</h2>
            {settings?.has_git_token && !replacingToken ? (
              <div>
                <div className="token-display">
                  <span>••••••••••••••••••••</span>
                </div>
                <div className="flex gap-sm mt-sm">
                  <button className="btn btn-ghost btn-sm" onClick={() => { setGitToken(''); setReplacingToken(true); }}>Replace</button>
                  <button className="btn btn-danger btn-sm" onClick={() => setConfirmingTokenRemoval(true)}>Remove token</button>
                </div>
              </div>
            ) : (
              <form onSubmit={handleGitToken}>
                <div className="form-group">
                  <label htmlFor="git-token">Personal access token</label>
                  <input
                    id="git-token"
                    type="password"
                    value={gitToken}
                    onChange={e => setGitToken(e.target.value)}
                    placeholder="ghp_xxxxxxxxxxxxxxxxxxxx"
                  />
                  <p className="form-hint">Required for private repositories</p>
                </div>
                <div className="flex gap-sm">
                  <button type="submit" className="btn btn-primary btn-sm" disabled={!gitToken}>Save token</button>
                  {replacingToken && (
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => setReplacingToken(false)}>Cancel</button>
                  )}
                </div>
              </form>
            )}
          </div>
          </>}

          {tab === 'agents' && <>
          <McpCard onTokenCreated={async () => setApiTokens(await listApiTokens())} />

          <div className="card">
            <h2>API Tokens</h2>
            <p className="form-hint" style={{ marginBottom: 12 }}>
              Revocable tokens for scripts, CI, and agents. <code>read</code> allows GET requests;
              <code> deploy</code> also allows start, stop, restart, deploy, and rollback;
              <code> admin</code> allows everything except managing tokens.
            </p>

            {newToken && (
              <div style={{ marginBottom: 16 }}>
                <div className="webhook-row">
                  <code className="webhook-url">{newToken}</code>
                  <button className="btn btn-secondary btn-sm" onClick={copyNewToken}>
                    {tokenCopied ? 'Copied' : 'Copy'}
                  </button>
                </div>
                <p className="form-hint" style={{ marginTop: 8 }}>
                  Copy it now, it is not shown again.
                </p>
              </div>
            )}

            {apiTokens.length === 0 ? (
              <p className="list-empty">No tokens yet</p>
            ) : (
              apiTokens.map(t => (
                <div key={t.id} className="webhook-row" style={{ marginBottom: 8 }}>
                  <div style={{ flex: 1 }}>
                    <div>{t.name} <span className="form-hint" style={{ display: 'inline' }}>({t.scope})</span></div>
                    <p className="form-hint">
                      <span title={exactTime(t.created_at)}>Created {relativeTime(t.created_at)}</span>
                      {' · '}
                      {t.last_used
                        ? <span title={exactTime(t.last_used)}>Last used {relativeTime(t.last_used)}</span>
                        : 'Never used'}
                    </p>
                  </div>
                  <button className="btn btn-danger btn-sm" onClick={() => setDeletingToken(t)}>Delete</button>
                </div>
              ))
            )}

            <form onSubmit={handleCreateToken} className="flex gap-sm mt-sm" style={{ alignItems: 'flex-end' }}>
              <div className="form-group" style={{ flex: 1, marginBottom: 0 }}>
                <label htmlFor="token-name">Name</label>
                <input
                  id="token-name"
                  value={tokenName}
                  onChange={e => setTokenName(e.target.value)}
                  placeholder="deploy-bot"
                  maxLength={60}
                />
              </div>
              <div className="form-group" style={{ marginBottom: 0 }}>
                <label htmlFor="token-scope">Scope</label>
                <select id="token-scope" value={tokenScope} onChange={e => setTokenScope(e.target.value)}>
                  <option value="read">read</option>
                  <option value="deploy">deploy</option>
                  <option value="admin">admin</option>
                </select>
              </div>
              <button type="submit" className="btn btn-primary btn-sm" disabled={!tokenName.trim()}>Create token</button>
            </form>
          </div>
          </>}

          {tab === 'notifications' && <>
          <div className="card">
            <h2>Notifications</h2>
            <p className="form-hint" style={{ marginBottom: 12 }}>
              Sent on deploy success, deploy failure, and app crashes. Leave a field blank to disable that channel.
            </p>
            <form onSubmit={handleNotifications}>
              <div className="form-group">
                <label htmlFor="notify-discord">Discord webhook URL</label>
                <input id="notify-discord" value={notifyDiscord} onChange={e => setNotifyDiscord(e.target.value)} placeholder="https://discord.com/api/webhooks/..." />
              </div>
              <div className="form-group">
                <label htmlFor="notify-tg-token">Telegram bot token</label>
                <input id="notify-tg-token" type="password" autoComplete="off" value={notifyTgToken} onChange={e => setNotifyTgToken(e.target.value)} placeholder="123456:ABC..." />
              </div>
              <div className="form-group">
                <label htmlFor="notify-tg-chat">Telegram chat ID</label>
                <input id="notify-tg-chat" value={notifyTgChat} onChange={e => setNotifyTgChat(e.target.value)} placeholder="-100123456789" />
              </div>
              <div className="form-group">
                <label htmlFor="notify-webhook">Generic webhook URL</label>
                <input id="notify-webhook" value={notifyWebhook} onChange={e => setNotifyWebhook(e.target.value)} placeholder="https://example.com/hook" />
                <p className="form-hint">Receives JSON: title, message, timestamp</p>
              </div>
              <div className="flex gap-sm">
                <button type="submit" className="btn btn-primary btn-sm">Save</button>
                <button type="button" className="btn btn-secondary btn-sm" onClick={handleTestNotifications} disabled={testingNotify}>
                  {testingNotify ? <><span className="spinner" /> Sending...</> : 'Send test'}
                </button>
              </div>
            </form>
          </div>
          </>}

          {tab === 'account' && <>
          <div className="card">
            <h2>Change Password</h2>
            <form onSubmit={handlePassword}>
              <div className="form-group">
                <label htmlFor="current-pw">Current password</label>
                <input id="current-pw" type="password" autoComplete="current-password" value={currentPw} onChange={e => setCurrentPw(e.target.value)} />
              </div>
              <div className="form-group">
                <label htmlFor="new-pw">New password</label>
                <input id="new-pw" type="password" autoComplete="new-password" value={newPw} onChange={e => setNewPw(e.target.value)} placeholder="Minimum 8 characters" />
              </div>
              <div className="form-group">
                <label htmlFor="confirm-pw">Confirm new password</label>
                <input id="confirm-pw" type="password" autoComplete="new-password" value={confirmPw} onChange={e => setConfirmPw(e.target.value)} />
              </div>
              {pwError && <p className="error-msg" style={{ marginBottom: 8 }}>{pwError}</p>}
              <button type="submit" className="btn btn-primary btn-sm" disabled={!currentPw || !newPw || !confirmPw}>Update password</button>
            </form>
          </div>
          </>}
        </div>
      </div>

      <ConfirmDialog
        open={confirmingTokenRemoval}
        title="Remove git token?"
        message="Pulls and deploys of private repositories will start failing until a new token is saved."
        confirmLabel="Remove token"
        danger
        onConfirm={handleRemoveToken}
        onCancel={() => setConfirmingTokenRemoval(false)}
      />

      <ConfirmDialog
        open={deletingToken !== null}
        title="Delete API token"
        message={`Delete token "${deletingToken?.name}"? Anything still using it will stop working immediately.`}
        confirmLabel="Delete"
        danger
        onConfirm={handleDeleteToken}
        onCancel={() => setDeletingToken(null)}
      />
    </Layout>
  );
}
