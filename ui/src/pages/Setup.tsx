import { useState, useEffect, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { getSetupStatus, completeSetup, setToken, errMsg } from '../api';
import Brand from '../components/Brand';

export default function Setup() {
  // The installer's link carries the code after the "#", which browsers
  // never send over the network.
  const [linkCode] = useState(() => decodeURIComponent(window.location.hash.slice(1)));
  const [setupCode, setSetupCode] = useState(linkCode);
  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('');
  const [show, setShow] = useState(false);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();

  useEffect(() => {
    getSetupStatus()
      .then(res => {
        if (!res.needs_setup) navigate('/login', { replace: true });
      })
      .catch(() => {});
  }, [navigate]);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    setError('');
    if (!setupCode.trim()) {
      setError('Enter the setup code from the install output');
      return;
    }
    if (password.length < 8) {
      setError('Password must be at least 8 characters');
      return;
    }
    setLoading(true);
    try {
      const res = await completeSetup(setupCode, username, password);
      setToken(res.token);
      navigate('/');
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="login-wrapper">
      <div className="login-box">
        <div className="login-brand"><Brand /></div>
        <h1 className="login-title">Create your login</h1>
        <p className="setup-intro">Your server is ready. This is the only account it needs.</p>
        <form onSubmit={handleSubmit}>
          {!linkCode && (
            <div className="form-group">
              <label htmlFor="setup-code">Setup code</label>
              <input
                id="setup-code"
                value={setupCode}
                onChange={e => setSetupCode(e.target.value)}
                placeholder="XXXX-XXXX"
                autoComplete="off"
                spellCheck={false}
                autoFocus
              />
              <p className="form-hint">
                Printed at the end of the install. Lost it? Run <code>sudo flightdeck setup-code</code> on the server.
              </p>
            </div>
          )}
          <div className="form-group">
            <label htmlFor="setup-username">Username</label>
            <input id="setup-username" value={username} onChange={e => setUsername(e.target.value)} autoComplete="username" />
          </div>
          <div className="form-group">
            <label htmlFor="setup-password">Password</label>
            <div className="input-with-action">
              <input
                id="setup-password"
                type={show ? 'text' : 'password'}
                value={password}
                onChange={e => setPassword(e.target.value)}
                placeholder="At least 8 characters"
                autoComplete="new-password"
                autoFocus={!!linkCode}
              />
              <button type="button" className="btn-text" onClick={() => setShow(!show)}>{show ? 'Hide' : 'Show'}</button>
            </div>
          </div>
          {error && <p className="error-msg">{error}</p>}
          <button type="submit" className="btn btn-primary btn-block" disabled={loading}>
            {loading ? <span className="spinner" /> : 'Continue'}
          </button>
        </form>
      </div>
    </div>
  );
}
