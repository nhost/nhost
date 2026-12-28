import CodeMirror, {
  EditorView,
  runScopeHandlers,
} from '@uiw/react-codemirror';
import { type ComponentProps, type KeyboardEvent, useMemo } from 'react';

// A non-modal dialog, such as Ask AI, cancels Escape before it reaches the page
// so that it stays open. CodeMirror ignores cancelled events, so run its Escape
// commands here, for example to close the suggestions.
function handleCancelledEscape(event: KeyboardEvent<HTMLDivElement>) {
  const view = EditorView.findFromDOM(event.currentTarget);
  if (view && event.key === 'Escape' && event.defaultPrevented) {
    runScopeHandlers(view, event.nativeEvent, 'editor');
  }
}

// React CodeMirror forwards HTML attributes to its wrapper, not the textbox.
export function CodeEditor({
  'aria-label': label,
  extensions,
  ...props
}: ComponentProps<typeof CodeMirror>) {
  const editorExtensions = useMemo(
    () =>
      label
        ? [
            EditorView.contentAttributes.of({ 'aria-label': label }),
            ...(extensions ?? []),
          ]
        : extensions,
    [extensions, label],
  );

  return (
    <CodeMirror
      onKeyDownCapture={handleCancelledEscape}
      {...props}
      extensions={editorExtensions}
    />
  );
}
