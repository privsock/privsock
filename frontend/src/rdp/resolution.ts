import type { Settings } from '../api';

/**
 * Resolution of embedded sessions:
 *  - "hidpi": physical pixels (sharp on HiDPI screens);
 *  - "logical": logical points (4 times fewer pixels on a Retina-class screen, upscaled);
 *  - "auto": HiDPI, switched to logical points when the server has no graphics
 *    pipeline (legacy bitmap updates encoded in software: 4 times the pixels
 *    make window moves jerky).
 */
export type ResolutionMode = 'auto' | 'hidpi' | 'logical';

export function resolutionMode(s: Settings | null): ResolutionMode {
  if (s?.rdpResolution === 'hidpi' || s?.rdpResolution === 'logical' || s?.rdpResolution === 'auto') return s.rdpResolution;
  return s?.rdpNoHiDpi ? 'logical' : 'auto';
}

/** Connections whose server had no graphics pipeline (this run): next sessions start in logical points. */
export const legacyGraphics = new Set<string>();
