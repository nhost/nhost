import '@testing-library/jest-dom/extend-expect';
import matchers from '@testing-library/jest-dom/matchers';
import { fetch, Headers, Request, Response } from 'undici';
import { vi } from 'vitest';

// Restore Node.js native fetch (powered by undici)
Object.assign(global, {
  fetch,
  Headers,
  Request,
  Response,
});

// Goober looks up its stylesheet by ID on window. Vitest doesn't expose
// dynamically added IDs there, so each toast render would add more styles.
Object.defineProperty(window, '_goober', {
  configurable: true,
  get: () => document.getElementById('_goober'),
});

// Mock the ResizeObserver
class ResizeObserverMock {
  observe = vi.fn();
  unobserve = vi.fn();
  disconnect = vi.fn();
}

// Stub the global ResizeObserver
vi.stubGlobal('ResizeObserver', ResizeObserverMock);

// Mock the IntersectionObserver (jsdom has none)
class IntersectionObserverMock {
  observe = vi.fn();
  unobserve = vi.fn();
  disconnect = vi.fn();
  takeRecords = vi.fn(() => []);
}

vi.stubGlobal('IntersectionObserver', IntersectionObserverMock);

// Many tests replace `@uiw/react-codemirror` with a bare stub, which breaks
// this module's top-level `Prec`/`EditorView` calls. The theme is purely
// visual, so tests get an empty extension instead.
vi.mock('@/lib/codeMirrorAppTheme', () => ({
  codeMirrorAppBackground: [],
  codeMirrorConsoleBackground: [],
}));

expect.extend(matchers);
