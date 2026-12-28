import { ArrowUpRight, ChartLine, FileText } from 'lucide-react';
import Link from 'next/link';
import { Button } from '@/components/ui/v3/button';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { useProjectPath } from '@/features/orgs/projects/services/hooks/useProjectPath';
import { getRunServiceMetricsUrl } from '@/features/orgs/projects/services/utils/getRunServiceMetricsUrl';

interface ServiceLinksProps {
  name: string;
  grafanaUrl?: string;
}

export default function ServiceLinks({ name, grafanaUrl }: ServiceLinksProps) {
  const { projectPath } = useProjectPath();
  const service = `run-${name}`;
  return (
    <>
      <Tooltip>
        <TooltipTrigger asChild>
          <Button asChild variant="subtle">
            <Link
              href={{ pathname: `${projectPath}/logs`, query: { service } }}
              aria-label={`View logs for ${name}`}
              prefetch={false}
            >
              <FileText aria-hidden />
            </Link>
          </Button>
        </TooltipTrigger>
        <TooltipContent>View logs</TooltipContent>
      </Tooltip>
      {grafanaUrl && (
        <Tooltip>
          <TooltipTrigger asChild>
            <Button asChild variant="subtle">
              <a
                href={getRunServiceMetricsUrl(grafanaUrl, service)}
                target="_blank"
                rel="noopener noreferrer"
                aria-label={`View metrics for ${name} in Grafana (opens in a new tab)`}
              >
                <ChartLine aria-hidden />
              </a>
            </Button>
          </TooltipTrigger>
          <TooltipContent className="flex items-center gap-1">
            View metrics in Grafana{' '}
            <ArrowUpRight aria-hidden className="size-3.5" />
          </TooltipContent>
        </Tooltip>
      )}
    </>
  );
}
