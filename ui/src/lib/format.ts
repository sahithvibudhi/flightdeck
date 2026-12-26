export function memory(mb: number): [string, string] {
  if (mb >= 1024) return [(mb / 1024).toFixed(1), 'GB'];
  return [mb >= 10 || mb === 0 ? mb.toFixed(0) : mb.toFixed(1), 'MB'];
}

export const memoryText = (mb: number) => memory(mb).join(' ');

export const gb = (mb: number) => (mb / 1024).toFixed(mb < 10240 ? 1 : 0);

export const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

// Who started a deploy. Tokens go by the name they were given.
export function deployedBy(trigger: string): string {
  if (trigger === 'webhook') return 'Git push';
  if (trigger === 'rollback') return 'You, going back';
  if (trigger.startsWith('rollback:token:')) return `${trigger.slice(15)}, going back`;
  if (trigger.startsWith('token:')) return trigger.slice(6);
  return 'You';
}
