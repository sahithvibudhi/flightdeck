import type { App } from '../api';

// The parts of the server's state that addresses depend on.
interface Server {
  server_ip: string;
  caddy: { running: boolean };
}

const IPV4 = /^\d+\.\d+\.\d+\.\d+$/;

/*
The IP to reach this server on. When the panel is open on an IP, that
one is known to work; the server itself may only know a private address.
*/
export function serverHost(system: Server | null): string {
  const here = window.location.hostname;
  if (IPV4.test(here) && !here.startsWith('127.')) return here;
  return system?.server_ip || '';
}

/*
Where to open an app: its own domain, else the built-in address that
works without DNS setup (needs Caddy), else the bare port.
*/
export function appUrl(app: App, system: Server | null): { href: string; label: string } | null {
  if (app.domains.length > 0) {
    return { href: `https://${app.domains[0]}`, label: app.domains[0] };
  }
  const host = serverHost(system);
  if (!host) return null;
  if (system?.caddy.running && IPV4.test(host)) {
    const label = `${app.name}.${host.replaceAll('.', '-')}.sslip.io`;
    return { href: `http://${label}`, label };
  }
  return { href: `http://${host}:${app.url_port}`, label: `${host}:${app.url_port}` };
}
