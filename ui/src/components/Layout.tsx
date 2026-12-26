import { useState, useEffect, type ReactNode } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { subscribeConnectivity } from '../api';
import type { Mood } from '../lib/mood';
import { PlusIcon } from './Icons';
import Brand from './Brand';
import Sky from './Sky';

const MAIN = [
  { to: '/', label: 'Apps' },
  { to: '/agents', label: 'Agents' },
  { to: '/server', label: 'Server' },
];

interface LayoutProps {
  title?: string;
  mood: Mood;
  // On an app's pages: its name, and its sections in place of the main links.
  app?: string;
  sections?: { key: string; label: string }[];
  section?: string;
  onSection?: (key: string) => void;
  // What sits in the sky, and the horizon under it.
  hero: ReactNode;
  hills?: ReactNode;
  children?: ReactNode;
}

/*
Every signed-in page is the same place: sky above, the horizon, and the
deck below with the details. Layout draws that and the navigation.
*/
export default function Layout({ title, mood, app, sections, section, onSection, hero, hills, children }: LayoutProps) {
  const [offline, setOffline] = useState(false);
  const { pathname } = useLocation();

  useEffect(() => {
    subscribeConnectivity(setOffline);
    return () => subscribeConnectivity(null);
  }, []);

  // Each page starts at the top, not where the last one was scrolled to.
  useEffect(() => { window.scrollTo(0, 0); }, [pathname]);

  useEffect(() => {
    document.title = title ? `${title} · flightdeck` : 'flightdeck';
    return () => { document.title = 'flightdeck'; };
  }, [title]);

  return (
    <div className="page">
      <div className="scene">
        <Sky mood={mood} />
        <header className={`nav ${app ? 'nav-app' : ''}`}>
          <Link to="/" className="nav-brand" aria-label="flightdeck, all apps"><Brand /></Link>
          {app && <span className="nav-crumb" title={app}>{app}</span>}
          <nav className="nav-links" aria-label={app ? `${app} sections` : 'Main'}>
            {sections
              ? sections.map(s => (
                <button key={s.key} className="nav-link" aria-current={s.key === section ? 'page' : undefined} onClick={() => onSection?.(s.key)}>
                  {s.label}
                </button>
              ))
              : MAIN.map(l => (
                <Link key={l.to} to={l.to} className="nav-link" aria-current={pathname === l.to ? 'page' : undefined}>{l.label}</Link>
              ))}
          </nav>
          <Link to="/deploy" className="btn nav-new" aria-label="New app"><PlusIcon /><span>New app</span></Link>
        </header>
        {offline && (
          <p className="offline" role="alert">Can't reach the server. These numbers may be old. Still trying.</p>
        )}
        <section className="hero" aria-label={title || 'Summary'}>{hero}</section>
        {hills || <div className="hills hills-plain" />}
      </div>
      <main className="deck">{children}</main>
    </div>
  );
}
