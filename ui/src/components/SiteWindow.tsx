import { useEffect, useRef, useState, type CSSProperties } from 'react';
import { getFace, type App, type Face } from '../api';
import { serverHost } from '../lib/appUrl';

const FRAME_WIDTH = 1280;
const FRAME_HEIGHT = 800;

const TINTS = ['#31557c', '#5b4a86', '#2f6b5e', '#8a4a3c', '#6b5a2e', '#3d4f8f'];

function tint(name: string): string {
  let h = 0;
  for (const c of name) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return TINTS[h % TINTS.length];
}

interface SiteWindowProps {
  app: App;
  url: { href: string } | null;
  // Nothing to show yet: the first version is still on its way.
  coming?: boolean;
}

/*
A small window showing the app itself: its real home page, scaled down.
When the page can't be framed (it forbids it, or this dashboard is on
HTTPS and the app isn't), the window shows its title or its plain text
instead. The frame is sandboxed and can't be clicked or focused.
*/
export default function SiteWindow({ app, url, coming = false }: SiteWindowProps) {
  const [face, setFace] = useState<Face | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [width, setWidth] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  const running = app.status === 'running';
  // A finished deploy means a new page to show.
  const version = `${app.last_deploy_at}${app.last_deploy_status}`;

  useEffect(() => {
    if (!running) return;
    let timer: ReturnType<typeof setTimeout>;
    let stale = false;
    // An app that just started may need a moment to answer.
    const ask = (tries: number) => {
      getFace(app.id)
        .then(f => {
          if (stale) return;
          setFace(f);
          if (!f.kind && tries > 1) timer = setTimeout(ask, 2000, tries - 1);
        })
        .catch(() => { /* the plain window is fine */ });
    };
    ask(5);
    return () => { stale = true; clearTimeout(timer); };
  }, [app.id, running, version]);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const secure = window.location.protocol === 'https:';
  const reachable = !!url && (secure
    ? url.href.startsWith('https:')
    : app.domains.length > 0 || serverHost(null) !== '');
  const live = running && !coming && face?.kind === 'page' && face.embed && reachable;
  const style = { '--tint': face?.color || tint(app.name) } as CSSProperties;

  return (
    <div ref={box} className={`window ${coming ? 'window-coming' : running ? '' : 'window-off'}`} style={style} aria-hidden="true">
      {running && face?.kind === 'text' && face.text
        ? <pre className="window-text">{face.text}</pre>
        : !coming && <span className="window-name">{(running && face?.title) || app.name}</span>}
      {live && width > 0 && (
        <iframe
          key={version}
          src={url.href}
          title={app.name}
          className={loaded ? 'window-loaded' : ''}
          sandbox="allow-scripts allow-same-origin"
          referrerPolicy="no-referrer"
          loading="lazy"
          tabIndex={-1}
          width={FRAME_WIDTH}
          height={FRAME_HEIGHT}
          style={{ transform: `scale(${width / FRAME_WIDTH})` }}
          onLoad={() => setLoaded(true)}
        />
      )}
    </div>
  );
}
