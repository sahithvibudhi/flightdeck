import type { ReactNode } from 'react';
import Brand from './Brand';
import Sky from './Sky';

// The page around the setup and login forms: night, before anything is up.
export default function Welcome({ title, lead, children }: { title: string; lead?: string; children: ReactNode }) {
  return (
    <div className="scene welcome">
      <Sky mood="night" />
      <header className="nav"><Brand /></header>
      <main className="welcome-box">
        <h1>{title}</h1>
        {lead && <p className="lead">{lead}</p>}
        {children}
      </main>
      <div className="hills hills-plain" />
    </div>
  );
}
