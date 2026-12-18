import { act, cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PTR_FLAGS_BUTTON1, PTR_FLAGS_BUTTON2, PTR_FLAGS_DOWN, PTR_FLAGS_WHEEL } from './keymap';
import RdpView from './RdpView';

vi.mock('../filedrop', () => ({ isFileDrag: () => false, useFileDrop: () => {} }));

/** The viewer stream: records the messages sent by the view. */
class FakeSocket {
  static OPEN = 1;
  static last: FakeSocket | null = null;
  readyState = 1;
  binaryType = '';
  sent: { t: string; f?: number; x?: number; y?: number }[] = [];
  onmessage: ((ev: { data: unknown }) => void) | null = null;
  onclose: (() => void) | null = null;
  constructor(public url: string) {
    FakeSocket.last = this;
  }
  send(data: string) {
    this.sent.push(JSON.parse(data));
  }
  close() {}
}

beforeEach(() => {
  vi.stubGlobal('WebSocket', FakeSocket);
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({} as unknown as CanvasRenderingContext2D);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const mouse = () => FakeSocket.last!.sent.filter((m) => m.t === 'm');

function setup() {
  const { container } = render(<RdpView url="ws://127.0.0.1/x" title="srv01" active />);
  const canvas = container.querySelector('canvas')!;
  return { canvas };
}

describe('RdpView mouse buttons', () => {
  it('releases on the server a button released outside the view', () => {
    const { canvas } = setup();
    fireEvent.mouseDown(canvas, { button: 0, clientX: 10, clientY: 10 });
    // Dragged out of the view, released over another element.
    fireEvent.mouseUp(document.body, { button: 0, clientX: 900, clientY: 900 });
    expect(mouse().map((m) => m.f)).toEqual([PTR_FLAGS_BUTTON1 | PTR_FLAGS_DOWN, PTR_FLAGS_BUTTON1]);
  });

  it('sends a release on the view once', () => {
    const { canvas } = setup();
    fireEvent.mouseDown(canvas, { button: 2 });
    fireEvent.mouseUp(canvas, { button: 2 });
    expect(mouse().map((m) => m.f)).toEqual([PTR_FLAGS_BUTTON2 | PTR_FLAGS_DOWN, PTR_FLAGS_BUTTON2]);
  });

  it('releases the held buttons when the window loses the focus', () => {
    const { canvas } = setup();
    fireEvent.mouseDown(canvas, { button: 0 });
    act(() => void window.dispatchEvent(new Event('blur')));
    fireEvent.mouseUp(document.body, { button: 0 });
    expect(mouse().map((m) => m.f)).toEqual([PTR_FLAGS_BUTTON1 | PTR_FLAGS_DOWN, PTR_FLAGS_BUTTON1]);
  });

  it('ignores a release outside the view of a button not pressed on it', () => {
    setup();
    fireEvent.mouseUp(document.body, { button: 0 });
    expect(mouse()).toEqual([]);
  });
});

describe('RdpView wheel', () => {
  it('adds up the small deltas of a trackpad', () => {
    const { canvas } = setup();
    for (let i = 0; i < 50; i++) fireEvent.wheel(canvas, { deltaY: 2, deltaMode: 0 });
    // 100 px: two notches (one of them at the start of the gesture), not 50.
    const wheel = mouse().filter((m) => (m.f! & PTR_FLAGS_WHEEL) !== 0);
    expect(wheel.length).toBeLessThanOrEqual(2);
    expect(wheel.length).toBeGreaterThan(0);
  });
});
