import { useState, useEffect } from 'react';
import { listApiTokens, createApiToken, deleteApiToken, errMsg, type ApiToken } from '../api';
import { relativeTime, exactTime } from '../lib/time';
import { toast } from '../components/toastBus';
import ConfirmDialog from '../components/ConfirmDialog';
import Layout from '../components/Layout';

const SCOPES = [
  { key: 'read', label: 'Look', note: 'Status and logs' },
  { key: 'deploy', label: 'Deploy', note: 'And restart, and go back' },
  { key: 'admin', label: 'Everything', note: 'And add apps, set variables' },
];

const scopeLabel = (key: string) => SCOPES.find(s => s.key === key)?.label || key;

const ASKS = [
  'Is everything OK on my server?',
  'Put github.com/you/portfolio online.',
  'shop-api is down. Find out why and fix it.',
];

/*
Connect a coding agent over MCP. The endpoint is this dashboard's own
address plus /mcp, and the credentials are ordinary API tokens, which
also work for scripts and CI.
*/
export default function Agents() {
  const [scope, setScope] = useState('deploy');
  const [name, setName] = useState('claude');
  const [token, setToken] = useState('');
  const [creating, setCreating] = useState(false);
  const [client, setClient] = useState<'claude' | 'json'>('claude');
  const [tokens, setTokens] = useState<ApiToken[]>([]);
  const [deleting, setDeleting] = useState<ApiToken | null>(null);

  const load = () => listApiTokens().then(setTokens).catch(() => { /* transient */ });
  useEffect(() => { load(); }, []);

  const endpoint = `${window.location.origin}/mcp`;
  const insecure = window.location.protocol === 'http:' && !['localhost', '127.0.0.1', '[::1]'].includes(window.location.hostname);
  const snippet = client === 'claude'
    ? `claude mcp add --transport http flightdeck ${endpoint} --header "Authorization: Bearer ${token}"`
    : JSON.stringify({ mcpServers: { flightdeck: { url: endpoint, headers: { Authorization: `Bearer ${token}` } } } }, null, 2);

  async function create() {
    setCreating(true);
    try {
      setToken((await createApiToken(name.trim(), scope)).token);
      await load();
    } catch (err) {
      toast(errMsg(err), 'error');
    } finally {
      setCreating(false);
    }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast('Copied');
    } catch {
      toast('Could not copy. Select the text instead.', 'error');
    }
  }

  async function remove() {
    if (!deleting) return;
    const target = deleting;
    setDeleting(null);
    try {
      await deleteApiToken(target.id);
      await load();
      toast(`${target.name} can no longer connect`);
    } catch (err) {
      toast(errMsg(err), 'error');
    }
  }

  return (
    <Layout
      title="Agents"
      mood="dawn"
      hero={
        <div className="hero-agents">
          <div>
            <h1>Your AI can run this server</h1>
            <p className="lead">Connect it once, then just ask.</p>
          </div>
          <ul className="asks" aria-label="Things to ask">
            {ASKS.map(a => <li key={a}>{a}</li>)}
          </ul>
        </div>
      }
    >
      <div className="split">
        <section>
          {!token ? (
            <form onSubmit={e => { e.preventDefault(); create(); }}>
              <h2>What may it do?</h2>
              <div className="choice" role="radiogroup" aria-label="What may it do?">
                {SCOPES.map(s => (
                  <label key={s.key} className={scope === s.key ? 'choice-on' : ''}>
                    <input type="radio" name="scope" value={s.key} checked={scope === s.key} onChange={() => setScope(s.key)} className="visually-hidden" />
                    <strong>{s.label}</strong>
                    <span>{s.note}</span>
                  </label>
                ))}
              </div>
              <div className="field">
                <label htmlFor="agent-name">Name</label>
                <input id="agent-name" value={name} onChange={e => setName(e.target.value)} maxLength={60} />
                <p className="hint">Its deploys show up under this name.</p>
              </div>
              <button className="btn btn-main" disabled={creating || !name.trim()}>{creating ? <span className="spinner" /> : 'Connect'}</button>
            </form>
          ) : (
            <>
              <div className="section-head">
                <h2>{client === 'claude' ? 'Run this where your AI runs' : 'Add this to mcp.json'}</h2>
                <button className="link" onClick={() => setClient(client === 'claude' ? 'json' : 'claude')}>
                  {client === 'claude' ? 'Cursor or another client' : 'Claude Code'}
                </button>
              </div>
              <pre className="snippet">{snippet}</pre>
              <div className="actions">
                <button className="btn btn-main" onClick={() => copy(snippet)}>Copy</button>
                <button className="btn" onClick={() => copy(token)}>Copy only the token</button>
                <button className="btn btn-quiet" onClick={() => setToken('')}>Done</button>
              </div>
              <p className="hint">The token is shown only this once.</p>
              {insecure && (
                <p className="notice">
                  This dashboard is on plain HTTP, so the token can be read on the way here. Outside your own network, set a
                  dashboard address on the Server page first.
                </p>
              )}
            </>
          )}
        </section>

        <section>
          <h2>Connected</h2>
          {tokens.length === 0 && <p className="dim">Nothing yet. Scripts and CI can use these tokens too.</p>}
          <ul className="rows">
            {tokens.map(t => (
              <li key={t.id} className="row-between">
                <span>
                  <strong>{t.name}</strong><br />
                  <span className="dim" title={exactTime(t.last_used || t.created_at)}>
                    {scopeLabel(t.scope)}, {t.last_used ? `last used ${relativeTime(t.last_used)}` : 'never used'}
                  </span>
                </span>
                <button className="link" onClick={() => setDeleting(t)}>Remove</button>
              </li>
            ))}
          </ul>
        </section>
      </div>

      <ConfirmDialog
        open={deleting !== null}
        title={`Remove ${deleting?.name}?`}
        message="Anything still using this token stops working right away."
        confirmLabel="Remove"
        danger
        onConfirm={remove}
        onCancel={() => setDeleting(null)}
      />
    </Layout>
  );
}
