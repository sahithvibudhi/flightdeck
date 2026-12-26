import { useEffect, useState } from 'react';
import type { Mood } from '../lib/mood';
import day from '../assets/sky-day.webp';
import night from '../assets/sky-night.webp';
import dawn from '../assets/sky-dawn.webp';
import storm from '../assets/sky-storm.webp';

const SKIES: Record<Mood, string> = { day, night, dawn, storm };

// The last mood shown anywhere, so a page change carries on from it.
let lastMood: Mood | null = null;

// Crossfades from one sky to the next. Only skies that are needed load.
export default function Sky({ mood }: { mood: Mood }) {
  const [shown, setShown] = useState<Mood[]>(() => (lastMood && lastMood !== mood ? [lastMood, mood] : [mood]));
  const top = shown[shown.length - 1];
  if (top !== mood) setShown([top, mood]);
  useEffect(() => { lastMood = mood; }, [mood]);

  return (
    <div className={`sky sky-${mood}`} aria-hidden="true">
      {shown.map((m, i) => (
        <img key={m} src={SKIES[m]} alt="" className={i > 0 ? 'sky-in' : undefined} />
      ))}
    </div>
  );
}
