import type { App } from '../api';

/*
Stages come from the "=== ... ===" lines the server writes to the deploy
log. Each entry is [label, the text that starts it].
*/
const STAGES: [string, RegExp][] = [
  ['Get code', /^=== (Pulling|Rolling back)/],
  ['Build', /^=== Running build/],
  ['Start', /^=== Starting/],
  ['Live', /^=== Deploy complete/],
];

export function deployStages(lines: string[], app: App): { stages: string[]; current: number } {
  const stages = STAGES.filter(([label]) =>
    (label !== 'Get code' || app.repo_url) && (label !== 'Build' || app.build_command));
  let current = 0;
  stages.forEach(([, re], i) => {
    if (lines.some(l => re.test(l))) current = i;
  });
  return { stages: stages.map(([label]) => label), current };
}

// Until the old process is stopped, it is what visitors see.
export function oldVersionStillUp(lines: string[]): boolean {
  return !lines.some(l => /^=== (Stopping old process|Starting on port)/.test(l));
}

export const isErrorLine = (line: string) =>
  /\b(error|exception|fatal|panic|traceback)\b|\b[A-Z]\w*Error\b/i.test(line);
