import * as TOML from '@iarna/toml';
import {
  formatServiceToml,
  getServiceConfig,
  ServiceTemplates,
} from './templates';

describe('Run template TOML', () => {
  it.each(ServiceTemplates)(
    'left-aligns resource tables and fields in $name',
    (template) => {
      const config = getServiceConfig(template);
      const toml = formatServiceToml(config);
      const resources = toml.slice(toml.indexOf('[resources]'));

      expect(resources).toContain('\n[resources.compute]\ncpu = ');
      expect(resources).not.toMatch(/^ +/m);
      expect(TOML.parse(toml)).toEqual(config);
    },
  );

  it('keeps multiline command arguments indented', () => {
    const config = getServiceConfig({
      ...ServiceTemplates[0],
      command: [
        'node',
        '-e',
        'console.log("An intentionally long command for the test")',
      ],
    });
    expect(formatServiceToml(config)).toContain('command = [\n  "node",');
  });
});
