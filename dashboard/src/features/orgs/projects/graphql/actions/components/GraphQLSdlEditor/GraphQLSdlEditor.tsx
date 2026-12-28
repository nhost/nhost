import { githubDark, githubLight } from '@uiw/codemirror-theme-github';
import { graphql } from 'cm6-graphql';
import { CodeEditor } from '@/components/ui/v3/code-editor';
import { codeMirrorAppBackground } from '@/lib/codeMirrorAppTheme';
import { cn } from '@/lib/utils';
import { useThemePreference } from '@/providers/Theme';

const GRAPHQL_EXTENSIONS = [graphql(), codeMirrorAppBackground];

export interface GraphQLSdlEditorProps {
  value: string;
  onChange?: (value: string) => void;
  readOnly?: boolean;
  className?: string;
  'aria-label'?: string;
}

export default function GraphQLSdlEditor({
  value,
  onChange,
  readOnly = false,
  className,
  'aria-label': ariaLabel,
}: GraphQLSdlEditorProps) {
  const { resolvedTheme } = useThemePreference();

  return (
    <CodeEditor
      value={value}
      aria-label={ariaLabel}
      className={cn('overflow-hidden rounded-md border text-sm', className)}
      theme={resolvedTheme === 'light' ? githubLight : githubDark}
      extensions={GRAPHQL_EXTENSIONS}
      onChange={onChange}
      readOnly={readOnly}
      editable={!readOnly}
      basicSetup={{
        foldGutter: false,
        highlightActiveLine: !readOnly,
        highlightActiveLineGutter: !readOnly,
      }}
    />
  );
}
