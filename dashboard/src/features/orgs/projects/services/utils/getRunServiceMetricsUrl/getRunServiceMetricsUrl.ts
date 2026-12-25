const datasource = { uid: 'nhost', type: 'prometheus' };

function query(refId: string, expr: string, legendFormat: string) {
  return {
    refId,
    datasource,
    expr,
    legendFormat,
    range: true,
    instant: false,
    editorMode: 'code',
  };
}

export default function getRunServiceMetricsUrl(
  grafanaUrl: string,
  service: string,
) {
  const selector = `{container=${JSON.stringify(service)}}`;

  // Use the limits recorded at each sample so CPU and memory share a percentage
  // scale even when a replica was resized during the displayed hour.
  const cpu = `sum by (pod) (rate(container_cpu_usage_seconds_total${selector}[$__rate_interval]))`;
  const quota = `sum by (pod) (container_spec_cpu_quota${selector} > 0)`;
  const period = `sum by (pod) (container_spec_cpu_period${selector} > 0)`;
  const memory = `sum by (pod) (container_memory_working_set_bytes${selector})`;
  const memoryLimit = `sum by (pod) (container_spec_memory_limit_bytes${selector} > 0)`;

  const pane = {
    datasource: datasource.uid,
    compact: true,
    range: { from: 'now-1h', to: 'now' },
    queries: [
      query(
        'A',
        `100 * ${cpu} / (${quota} / ${period})`,
        'CPU (% of limit) · {{pod}}',
      ),
      query(
        'B',
        `100 * ${memory} / ${memoryLimit}`,
        'Memory (% of limit) · {{pod}}',
      ),
    ],
  };

  const url = new URL('/explore', grafanaUrl);
  url.searchParams.set('schemaVersion', '1');
  url.searchParams.set('orgId', '1');
  url.searchParams.set('panes', JSON.stringify({ run: pane }));
  return `${url.href}&kiosk`;
}
