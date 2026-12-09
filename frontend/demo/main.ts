// Entry point of the demo build (vite.demo.config.ts): installs the fake RDP
// stream, the notifications history and the window chrome of the capture,
// then starts the real interface (frontend/src/main.tsx).
import './demo.css';
import { installFakeRdp } from './rdp';
import { seedNotices } from './notices';
import { scene, theme } from './scene';

document.documentElement.dataset.theme = theme;
document.documentElement.dataset.demoScene = scene;
installFakeRdp();
if (scene !== 'login') seedNotices();

// macOS window buttons, where the hidden-inset title bar of the app puts them
// (the header reserves 88 px on the left for them).
// A detached session window has the standard title bar instead.
const lights = document.createElement('div');
lights.className = 'demo-traffic-lights';
lights.setAttribute('aria-hidden', 'true');
lights.innerHTML = '<i></i><i></i><i></i>';
if (scene === 'detached') {
  const bar = document.createElement('div');
  bar.className = 'demo-title-bar';
  bar.setAttribute('aria-hidden', 'true');
  bar.append(lights, Object.assign(document.createElement('span'), { textContent: 'jump-win01 — Privilege Socket' }));
  document.body.appendChild(bar);
} else {
  document.body.appendChild(lights);
}

import('../src/main.tsx');
