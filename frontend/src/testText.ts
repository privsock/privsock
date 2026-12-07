// Tests: Testing Library collapses the text of the page with /\s+/ (which
// takes the no-break spaces of French typography, U+00A0 / U+202F, for
// spaces) but not the text searched; plain() makes a translated text
// comparable.
export const plain = (s: string) => s.replace(/[\u00a0\u202f]/g, ' ');
