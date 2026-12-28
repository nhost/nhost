import { Braces, CodeXml, Webhook } from 'lucide-react';
import { useState } from 'react';
import { Quickstart } from '@/features/orgs/projects/common/components/Quickstart';
import DeploymentSteps from './DeploymentSteps';
import ExamplePicker from './ExamplePicker';
import { FunctionExamples } from './examples';
import FunctionPreview, { type Language } from './FunctionPreview';

function Introduction() {
  return (
    <header className="flex items-center justify-between gap-6">
      <div className="max-w-xl space-y-2">
        <h1 className="font-semibold text-2xl tracking-tight sm:text-2.5xl">
          Create your first function
        </h1>
        <p className="text-muted-foreground text-sm+ leading-6">
          Each JavaScript or TypeScript file in{' '}
          <code className="text-sm text-foreground">functions/</code> becomes an
          HTTP endpoint. Use functions to handle webhooks, validate input, or
          call other APIs from the server.
        </p>
      </div>
      <div
        aria-hidden
        className="pointer-events-none relative hidden w-64 shrink-0 items-center justify-center py-5 text-primary lg:flex"
      >
        <div className="absolute inset-0 bg-[radial-gradient(hsl(var(--primary)/0.28)_1px,transparent_1px)] [background-size:12px_12px] [mask-image:radial-gradient(ellipse,black_30%,transparent_75%)]" />
        <Webhook className="relative size-9 rounded-lg border bg-background p-2 shadow-sm" />
        <div className="w-8 border-primary/50 border-t border-dashed" />
        <CodeXml className="btn-emboss btn-emboss-primary relative size-14 rounded-xl p-3" />
        <div className="w-8 border-primary/50 border-t border-dashed" />
        <Braces className="relative size-9 rounded-lg border bg-background p-2 shadow-sm" />
      </div>
    </header>
  );
}

export default function FunctionsQuickstart() {
  const [slug, setSlug] = useState(FunctionExamples[0].slug);
  const [language, setLanguage] = useState<Language>('ts');
  const example =
    FunctionExamples.find((item) => item.slug === slug) ?? FunctionExamples[0];
  const filename = `${example.slug}.${language}`;

  return (
    <Quickstart>
      <Introduction />
      <ExamplePicker value={slug} onValueChange={setSlug}>
        <FunctionPreview
          example={example}
          filename={filename}
          language={language}
          onLanguageChange={setLanguage}
        />
      </ExamplePicker>
      <DeploymentSteps filename={filename} />
    </Quickstart>
  );
}
