import CodeMirror, { EditorView } from '@uiw/react-codemirror';
import { type ComponentProps, useMemo } from 'react';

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

  return <CodeMirror {...props} extensions={editorExtensions} />;
}
