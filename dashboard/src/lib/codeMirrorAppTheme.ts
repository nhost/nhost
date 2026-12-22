import { EditorView, Prec } from '@uiw/react-codemirror';

/**
 * Use the dashboard's surfaces and bundled font without changing syntax
 * highlighting. The completion list sets its own font outside the scroller.
 */
export const codeMirrorAppBackground = Prec.highest(
  EditorView.theme({
    '&, .cm-scroller': {
      backgroundColor: 'hsl(var(--background))',
    },
    '.cm-scroller, .cm-tooltip.cm-tooltip-autocomplete > ul': {
      fontFamily: '"Roboto Mono", ui-monospace, monospace',
    },
    '.cm-gutters': {
      backgroundColor: 'hsl(var(--background))',
      borderRight: '1px solid hsl(var(--border))',
    },
    '.cm-activeLine': {
      backgroundColor: 'hsl(var(--muted) / 0.4)',
    },
    '.cm-activeLineGutter': {
      backgroundColor: 'hsl(var(--muted) / 0.4)',
    },
  }),
);

/**
 * In dark mode, puts the code a step darker than the page, on the console
 * background, so it reads as its own surface under a card header. List it
 * before `codeMirrorAppBackground` so it wins over it: at the same precedence,
 * earlier wins, because EditorView mounts theme styles in reverse order.
 */
export const codeMirrorConsoleBackground = Prec.highest(
  EditorView.theme({
    '&, .cm-scroller, .cm-gutters': {
      backgroundColor: 'hsl(var(--console-background))',
    },
  }),
);
