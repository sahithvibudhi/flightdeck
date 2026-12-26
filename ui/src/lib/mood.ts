/*
The sky says how things are before you read a word: day or night when all
is well, dawn while something new comes up, storm when visitors can't
reach an app. Words always say the same thing, so color is never the only
signal.
*/
export type Mood = 'day' | 'night' | 'dawn' | 'storm';

export function calmMood(now = new Date()): Mood {
  const h = now.getHours();
  return h >= 6 && h < 19 ? 'day' : 'night';
}
