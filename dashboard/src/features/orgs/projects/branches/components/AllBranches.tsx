import { Shield } from 'lucide-react';
import { useProject } from '@/features/orgs/projects/hooks/useProject';

export default function AllBranches() {
  const { project } = useProject();
  if (!project) {
    return null;
  }
  const branch = project.githubRepository && project.repositoryProductionBranch;
  return (
    <div className="grid gap-6">
      <section className="grid gap-2">
        <h2 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">
          Production
        </h2>
        <div className="flex min-h-16 items-center gap-2 rounded-lg border bg-muted/30 px-4 py-3">
          {branch ? (
            <>
              <Shield className="size-4 shrink-0" />
              <span
                className="truncate font-medium font-mono text-sm"
                title={branch}
              >
                {branch}
              </span>
            </>
          ) : (
            <p className="text-muted-foreground text-sm">
              {project.githubRepository
                ? 'No production branch configured.'
                : 'No GitHub repository connected.'}
            </p>
          )}
        </div>
      </section>
      <section className="grid gap-2">
        <h2 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">
          Branches
        </h2>
        <p className="rounded-lg border border-dashed px-6 py-12 text-center text-muted-foreground text-sm">
          Branch listing is unavailable.
        </p>
      </section>
    </div>
  );
}
