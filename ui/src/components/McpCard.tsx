import { useState } from 'react';
import { createApiToken } from '../api';
import { toast } from './toastBus';

const TOKEN_PLACEHOLDER = '<token>';

/*
Connect a coding agent over MCP. The endpoint is this panel's own
origin + /mcp; credentials are ordinary API tokens, so this card can
mint one and fill it straight into the setup snippets.
*/
export default function McpCard({ onTokenCreated }: { onTokenCreated: () => void }) {
  const [scope, setScope] = useState('deploy');
  const [token, setToken] = useState('');
  const [creating, setCreating] = useState(false);
  const [copied, setCopied] = useState('');

  const endpoint = `${window.location.origin}/mcp`;
  const tok = token || TOKEN_PLACEHOLDER;
  const insecure =
    window.location.protocol === 'http:' &&
    !['localhost', '127.0.0.1', '[::1]'].includes(window.location.hostname);

  const snippets = [
    {
      key: 'claude',
      label: 'Claude Code',
      text: `claude mcp add --transport http flightdeck ${endpoint} --header "Authorization: Bearer ${tok}"`,
    },
    {
      key: 'json',
      label: 'Cursor and other clients (mcp.json)',
      text: JSON.stringify(
        { mcpServers: { flightdeck: { url: endpoint, headers: { Authorization: `Bearer ${tok}` } } } },
        null,
        2,
      ),
    },
  ];

  async function handleCreate() {
    setCreating(true);
    try {
      const created = await createApiToken(`mcp-${scope}`, scope);
      setToken(created.token);
      onTokenCreated();
      toast('Token created and filled in below');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Failed to create token', 'error');
    } finally {
      setCreating(false);
    }
  }

  async function copy(key: string, text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(key);
      setTimeout(() => setCopied(''), 1500);
    } catch {
      toast('Copy failed, select the text instead', 'error');
    }
  }

  return (
    <div className="card">
      <h2>Connect a coding agent</h2>
      <p className="form-hint mcp-intro">
        flightdeck is an MCP server. Connect Claude Code, Cursor, or any MCP client and it can list apps,
        read logs, deploy, roll back, and debug for you. <code>read</code> tokens only look,{' '}
        <code>deploy</code> can also deploy and restart, <code>admin</code> can create apps, domains, and
        env vars too.
      </p>

      <div className="flex gap-sm mcp-create">
        <select aria-label="Token scope" value={scope} onChange={e => setScope(e.target.value)}>
          <option value="read">read</option>
          <option value="deploy">deploy</option>
          <option value="admin">admin</option>
        </select>
        <button className="btn btn-primary btn-sm" onClick={handleCreate} disabled={creating}>
          {creating ? <span className="spinner" /> : token ? 'Create another token' : 'Create token'}
        </button>
      </div>
      {token && <p className="form-hint">The token is shown once. Copy a command now.</p>}

      {snippets.map(s => (
        <div key={s.key} className="mcp-snippet">
          <div className="mcp-snippet-head">
            <span className="form-hint">{s.label}</span>
            <button className="btn btn-secondary btn-sm" onClick={() => copy(s.key, s.text)}>
              {copied === s.key ? 'Copied' : 'Copy'}
            </button>
          </div>
          <pre className="mcp-code">{s.text}</pre>
        </div>
      ))}

      {insecure && (
        <p className="form-hint mcp-warn">
          This panel is on plain http, so the token travels unencrypted. Set a dashboard domain under Server to get HTTPS
          before connecting from outside this network.
        </p>
      )}
    </div>
  );
}
