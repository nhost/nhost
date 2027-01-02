/**
 * Aliases for PostgreSQL error codes.
 *
 * @docs https://www.postgresql.org/docs/current/errcodes-appendix.html
 */
export const POSTGRESQL_ERROR_CODES = {
  UNIQUE_VIOLATION: '23505',
  SCHEMA_NOT_FOUND: '3F000',
  TABLE_NOT_FOUND: '42P01',
  TABLE_ALREADY_EXISTS: '42P07',
  COLUMNS_NOT_FOUND: '42P10',
  DEPENDENT_OBJECTS_STILL_EXIST: '2BP01',
};
