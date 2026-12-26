import { PROTECTED_EXTENSIONS } from '@/features/orgs/projects/common/extensions/constants';
import type { PostgresExtension } from '@/features/orgs/projects/common/extensions/hooks/usePostgresExtensionsQuery';

export default function isExtensionBuiltIn(
  extension: PostgresExtension,
): boolean {
  return (
    extension.installed_version !== null &&
    PROTECTED_EXTENSIONS.has(extension.name)
  );
}
