import getRunServiceMetricsUrl from './getRunServiceMetricsUrl';

const grafana = 'https://test.grafana.eu-central-1.nhost.run/dashboards';

describe('getRunServiceMetricsUrl', () => {
  it('opens one Explore pane with both measurements on the same timeline', () => {
    const url = new URL(getRunServiceMetricsUrl(grafana, 'run-worker'));
    expect(url.searchParams.get('schemaVersion')).toBe('1');
    const panes = JSON.parse(url.searchParams.get('panes')!);
    expect(Object.keys(panes)).toEqual(['run']);
    expect(panes.run.datasource).toBe('nhost');
    expect(panes.run.range).toEqual({ from: 'now-1h', to: 'now' });
    expect(panes.run.queries).toHaveLength(2);
    const [cpu, memory] = panes.run.queries;
    expect(cpu.refId).not.toEqual(memory.refId);
    for (const measurement of [cpu, memory]) {
      expect(measurement).toMatchObject({
        datasource: { uid: 'nhost', type: 'prometheus' },
        range: true,
        expr: expect.stringContaining('sum by (pod)'),
        legendFormat: expect.stringContaining('% of limit'),
      });
    }
  });

  it('uses the CPU quota and memory limit for the same replica, skipping nonpositive limits', () => {
    const url = new URL(getRunServiceMetricsUrl(grafana, 'run-worker'));
    const { run } = JSON.parse(url.searchParams.get('panes')!);
    const [cpu, memory] = run.queries;
    expect(cpu.expr).toContain('rate(container_cpu_usage_seconds_total');
    expect(cpu.expr).toContain(
      'container_spec_cpu_quota{container="run-worker"} > 0',
    );
    expect(cpu.expr).toContain(
      'container_spec_cpu_period{container="run-worker"} > 0',
    );
    expect(memory.expr).toContain('container_memory_working_set_bytes');
    expect(memory.expr).toContain(
      'container_spec_memory_limit_bytes{container="run-worker"} > 0',
    );
  });

  it('quotes service names as a single literal label value', () => {
    const name = 'run-task" & batch';
    const url = new URL(getRunServiceMetricsUrl(grafana, name));
    const { run } = JSON.parse(url.searchParams.get('panes')!);
    for (const { expr } of run.queries) {
      expect(expr).toContain(`{container=${JSON.stringify(name)}}`);
    }
  });
});
