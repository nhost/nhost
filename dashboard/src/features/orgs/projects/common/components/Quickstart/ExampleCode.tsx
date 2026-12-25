import type { Language } from '@codemirror/language';
import { githubDark, githubLight } from '@uiw/codemirror-theme-github';
import { EditorView } from '@uiw/react-codemirror';
import { CodeEditor } from '@/components/ui/v3/code-editor';
import {
  codeMirrorAppBackground,
  codeMirrorConsoleBackground,
} from '@/lib/codeMirrorAppTheme';
import { useThemePreference } from '@/providers/Theme';

interface ExampleCodeProps {
  filename: string;
  code: string;
  language: Language;
}

export default function ExampleCode({
  filename,
  code,
  language,
}: ExampleCodeProps) {
  const { resolvedTheme } = useThemePreference();
  return (
    <CodeEditor
      aria-label={filename}
      value={code}
      readOnly
      editable={false}
      theme={resolvedTheme === 'light' ? githubLight : githubDark}
      extensions={[
        language,
        ...(resolvedTheme === 'dark' ? [codeMirrorConsoleBackground] : []),
        codeMirrorAppBackground,
        EditorView.lineWrapping,
      ]}
      basicSetup={{
        foldGutter: false,
        highlightActiveLine: false,
        highlightActiveLineGutter: false,
      }}
      className="flex-1 py-3 text-xs dark:bg-console-background sm:text-sm- [&_.cm-content]:pl-1.5 sm:[&_.cm-content]:pl-3 [&_.cm-line]:leading-6 [&_.cm-lineNumbers]:leading-6 sm:[&_.cm-lineNumbers]:px-2"
    />
  );
}
