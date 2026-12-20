// Keyboard of the splitters of the database tab (explorer | content, editor /
// results), like the tile splitters: the arrows of its axis move it.
import type { KeyboardEvent } from 'react';

/**
 * Direction an arrow key moves a splitter (-1 left / up, 1 right / down), 0 for
 * another key. A vertical splitter (side by side panes) takes ←/→, a horizontal
 * one ↑/↓.
 */
export function splitterStep(e: KeyboardEvent, orientation: 'vertical' | 'horizontal'): -1 | 0 | 1 {
  const [back, fwd] = orientation === 'vertical' ? ['ArrowLeft', 'ArrowRight'] : ['ArrowUp', 'ArrowDown'];
  return e.key === back ? -1 : e.key === fwd ? 1 : 0;
}
