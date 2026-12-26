import { useState, type CSSProperties, type PointerEvent } from 'react';
import { memoryText } from '../lib/format';

export interface HillSample {
  at: number;
  cpu: number;
  // Megabytes.
  mem: number;
}

export interface HillMark {
  id: string;
  at: number;
  label: string;
  tone: 'ok' | 'bad' | 'busy';
}

interface HillsProps {
  // What is being measured, e.g. "Server" or the app's name.
  of: string;
  samples: HillSample[];
  memTotal: number;
  marks?: HillMark[];
  // A stopped app uses nothing, whatever its last sample says.
  stopped?: boolean;
}

const HOUR = 3600_000;

/*
The horizon is a chart of the last hour. The hills are CPU and the paler
ridge behind them is memory. CPU is drawn on a square-root scale, because
most servers idle at a few percent and would otherwise look flat; exact
numbers are one hover away. Nothing here is decoration: a quiet server
has a flat horizon.
*/
export default function Hills({ of, samples: measured, memTotal, marks = [], stopped = false }: HillsProps) {
  const samples = stopped ? [] : measured;
  const [hover, setHover] = useState<number | null>(null);
  const to = samples.length > 0 ? samples[samples.length - 1].at : 0;
  const x = (at: number) => 1000 * (1 - (to - at) / HOUR);

  const cpuPoints = samples.map(s => [x(s.at), 100 - 100 * Math.sqrt(Math.min(s.cpu, 100) / 100)]);
  const memPoints = samples.map(s => [x(s.at), 100 - 100 * Math.min(s.mem / (memTotal || 1), 1)]);

  const near = hover === null || samples.length === 0 ? null
    : samples.reduce((a, b) => (Math.abs(x(b.at) - hover) < Math.abs(x(a.at) - hover) ? b : a));
  const shown = near || samples[samples.length - 1];

  // Marks sit on the hill at the moment they mark.
  const heightAt = (at: number) => (samples.length === 0 ? 0
    : Math.sqrt(Math.min(samples.reduce((a, b) => (Math.abs(b.at - at) < Math.abs(a.at - at) ? b : a)).cpu, 100) / 100));

  const visible = marks
    .filter(m => x(m.at) >= 0 && x(m.at) <= 1010)
    .sort((a, b) => b.at - a.at);
  // Labels that would run into a newer one are left out; the dot stays.
  const labelled = new Set<string>();
  let edge = 1200;
  for (const m of visible) {
    if (edge - x(m.at) >= 170) {
      labelled.add(m.id);
      edge = x(m.at);
    }
  }

  function track(e: PointerEvent<HTMLDivElement>) {
    const r = e.currentTarget.getBoundingClientRect();
    setHover(((e.clientX - r.left) / r.width) * 1000);
  }

  const summary = shown ? `CPU ${shown.cpu.toFixed(shown.cpu > 0 && shown.cpu < 10 ? 1 : 0)}%, memory ${memoryText(shown.mem)}` : stopped ? 'not running' : 'Measuring. The first numbers take a minute.';

  return (
    <div className={`hills ${labelled.size > 0 ? 'hills-marked' : ''}`}>
      <svg viewBox="0 0 1000 100" preserveAspectRatio="none" className="hills-back" aria-hidden="true">
        <path d={area(memPoints)} />
      </svg>
      <svg viewBox="0 0 1000 100" preserveAspectRatio="none" className="hills-front" role="img" aria-label={`${of}, last hour. Now: ${summary}`}>
        <path d={area(cpuPoints)} />
        <path d={line(cpuPoints)} className="hills-edge" vectorEffect="non-scaling-stroke" />
      </svg>
      <div className="hills-over" aria-hidden="true">
        {visible.map(m => {
          const at = Math.min(x(m.at), 994) / 10;
          return (
            <div key={m.id} className={`mark mark-${m.tone} ${at > 85 ? 'mark-end' : at < 12 ? 'mark-start' : ''}`} style={{ left: `${at}%` }}>
              <span className="mark-dot" style={{ '--up': heightAt(m.at) } as CSSProperties} />
              {labelled.has(m.id) && <span className="mark-label">{m.label}</span>}
            </div>
          );
        })}
        {near && <span className="hills-cursor" style={{ left: `${x(near.at) / 10}%` }} />}
      </div>
      <div className="hills-band" onPointerMove={track} onPointerLeave={() => setHover(null)} aria-hidden="true">
        <span>1 hour ago</span>
        <span className="hills-now">
          {near ? `${new Date(near.at).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}: ` : `${of}: `}
          {summary}
        </span>
        <span>now</span>
      </div>
    </div>
  );
}

// A soft line through the points, held flat out to both edges.
function line(pts: number[][]): string {
  if (pts.length === 0) return 'M0 99.5H1000';
  const all = [[-5, pts[0][0] > 40 ? 100 : pts[0][1]], ...(pts[0][0] > 40 ? [[pts[0][0] - 10, 100]] : []), ...pts, [1005, pts[pts.length - 1][1]]];
  let d = `M${all[0].map(n => n.toFixed(1)).join(' ')}`;
  for (let i = 1; i < all.length - 1; i++) {
    const [px, py] = all[i];
    const mx = (px + all[i + 1][0]) / 2;
    const my = (py + all[i + 1][1]) / 2;
    d += `Q${px.toFixed(1)} ${py.toFixed(1)} ${mx.toFixed(1)} ${my.toFixed(1)}`;
  }
  return d + `L${all[all.length - 1].map(n => n.toFixed(1)).join(' ')}`;
}

const area = (pts: number[][]) => `${line(pts)}V101H-5Z`;
