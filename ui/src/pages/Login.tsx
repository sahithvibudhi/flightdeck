import { useState, useEffect, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import Welcome from '../components/Welcome';
import { login, setToken, getSetupStatus, errMsg, SESSION_EXPIRED_KEY } from '../api';

export default function Login() {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();

  useEffect(() => {
    if (sessionStorage.getItem(SESSION_EXPIRED_KEY)) {
      sessionStorage.removeItem(SESSION_EXPIRED_KEY);
      setNotice('Your session expired. Sign in again to continue.');
    }
    getSetupStatus()
      .then(res => {
        if (res.needs_setup) navigate('/setup', { replace: true });
      })
      .catch(() => {});
  }, [navigate]);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!username.trim() || !password) {
      setError('Enter your username and password');
      return;
    }
    setError('');
    setNotice('');
    setLoading(true);
    try {
      const res = await login(username, password);
      setToken(res.token);
      navigate('/');
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setLoading(false);
    }
  }

  return (
    <Welcome title="Welcome back" lead={notice}>
      <form onSubmit={handleSubmit}>
        <div className="field">
          <label htmlFor="login-username">Username</label>
          <input id="login-username" value={username} onChange={e => setUsername(e.target.value)} autoComplete="username" autoFocus />
        </div>
        <div className="field">
          <label htmlFor="login-password">Password</label>
          <input id="login-password" type="password" value={password} onChange={e => setPassword(e.target.value)} autoComplete="current-password" />
        </div>
        {error && <p className="error" role="alert">{error}</p>}
        <button type="submit" className="btn btn-main btn-block" disabled={loading}>
          {loading ? <span className="spinner" /> : 'Log in'}
        </button>
      </form>
    </Welcome>
  );
}
