// Output of the fictional SSH session (web01): a login banner and a few
// commands, with the colours of a usual Debian shell.
import { now } from './scene';

const esc = '\x1b[';
const green = (s: string) => `${esc}1;32m${s}${esc}0m`;
const blue = (s: string) => `${esc}1;34m${s}${esc}0m`;
const cyan = (s: string) => `${esc}36m${s}${esc}0m`;
const dim = (s: string) => `${esc}2m${s}${esc}0m`;
const yellow = (s: string) => `${esc}33m${s}${esc}0m`;
const prompt = (host: string, user: string, dir = '~') => `${green(`${user}@${host}`)}:${blue(dir)}$ `;

const pad = (n: number) => String(n).padStart(2, '0');
const days = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const clock = (d: Date) => `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;

export function sshOutput(host: string, user: string): string {
  const last = new Date(now - 26 * 3600_000);
  const started = new Date(now - (2 * 60 + 31) * 60_000);
  const day = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  const p = prompt(host, user);
  const access = Array.from({ length: 5 }, (_, i) => {
    const t = new Date(now - (5 - i) * 7_000);
    const paths = ['/api/v2/orders?page=3', '/healthz', '/api/v2/customers/10247', '/static/app.4f2c9e.js', '/api/v2/orders/1284302'];
    const codes = ['200', '200', '200', '304', '201'];
    return `203.0.113.${20 + i * 7} - - [${pad(t.getDate())}/${months[t.getMonth()]}/${t.getFullYear()}:${clock(t)} +0100] "${i === 4 ? 'POST' : 'GET'} ${paths[i]} HTTP/2.0" ${codes[i] === '200' || codes[i] === '201' ? green(codes[i]) : yellow(codes[i])} ${[5321, 2, 1288, 0, 412][i]}`;
  });
  const lines = [
    `Linux ${host} 6.1.0-28-amd64 #1 SMP PREEMPT_DYNAMIC Debian 6.1.119-1 x86_64`,
    '',
    dim('  Access through the PAM gateway — this session may be recorded.'),
    '',
    `Last login: ${days[last.getDay()]} ${months[last.getMonth()]} ${String(last.getDate()).padStart(2)} ${clock(last)} ${last.getFullYear()} from 198.51.100.24`,
    `${p}systemctl status nginx --no-pager`,
    `${green('●')} nginx.service - A high performance web server and a reverse proxy server`,
    `     Loaded: loaded (/lib/systemd/system/nginx.service; ${green('enabled')}; preset: ${green('enabled')})`,
    `     Active: ${green('active (running)')} since ${days[started.getDay()]} ${day(started)} ${clock(started)} CET; 2h 31min ago`,
    '       Docs: man:nginx(8)',
    '   Main PID: 1184 (nginx)',
    '      Tasks: 9 (limit: 9431)',
    '     Memory: 18.4M',
    '        CPU: 2.913s',
    '     CGroup: /system.slice/nginx.service',
    `             ├─1184 "nginx: master process /usr/sbin/nginx -g daemon on; master_process on;"`,
    `             └─1185 "nginx: worker process"`,
    `${p}df -h /srv`,
    'Filesystem             Size  Used Avail Use% Mounted on',
    '/dev/mapper/vg0-srv     98G   41G   53G  44% /srv',
    `${p}ls -l releases/`,
    'total 12',
    `drwxr-xr-x 6 deploy deploy 4096 ${months[last.getMonth()]} ${String(last.getDate()).padStart(2)} 18:02 ${blue('1.18.0')}`,
    `drwxr-xr-x 6 deploy deploy 4096 ${months[last.getMonth()]} ${String(last.getDate()).padStart(2)} 21:47 ${blue('1.18.1')}`,
    `lrwxrwxrwx 1 deploy deploy    6 ${months[last.getMonth()]} ${String(last.getDate()).padStart(2)} 21:47 ${cyan('current')} -> ${blue('1.18.1')}`,
    `${p}tail -n 5 /var/log/nginx/access.log`,
    ...access,
    p,
  ];
  return lines.join('\r\n');
}
