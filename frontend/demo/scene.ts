// Scene of the demo, from the URL: ?demo=<scene>&theme=dark|light.
// The scene only changes the initial state served by the fictional backend
// (signed in or not, current custom view…); the capture script
// (website/screenshots/capture.mjs) does the clicks.
const params = new URLSearchParams(location.search);

export const scene = params.get('demo') || 'home';
export const theme: 'dark' | 'light' = params.get('theme') === 'light' ? 'light' : 'dark';

/** Fixed "now" of the fictional data: relative times stay the same in every capture. */
export const now = Date.now();
export const ago = (minutes: number) => new Date(now - minutes * 60_000).toISOString();
