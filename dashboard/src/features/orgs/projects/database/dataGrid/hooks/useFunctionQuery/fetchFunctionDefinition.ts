import { getPreparedReadOnlyHasuraQuery } from '@/features/orgs/projects/database/common/utils/hasuraQueryHelpers';
import type {
  MutationOrQueryBaseOptions,
  QueryError,
  QueryResult,
} from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';

export interface FetchFunctionDefinitionOptions
  extends Omit<MutationOrQueryBaseOptions, 'schema' | 'table'> {
  /**
   * Function OID to fetch.
   */
  functionOID: string;
}

export interface FunctionParameter {
  name: string | null;
  /** Raw type name (e.g., "int4", "varchar") */
  type: string;
  /** Human-readable type name (e.g., "integer", "character varying(255)") */
  displayType: string;
  schema: string | null;
}

/**
 * Return type kind from `pg_type.typtype`:
 * - `b` base/scalar
 * - `c` composite
 * - `d` domain
 * - `e` enum
 * - `p` pseudo
 * - `r` range
 * - `m` multirange
 */
export type PostgresTypeKind = 'b' | 'c' | 'd' | 'e' | 'p' | 'r' | 'm';

/**
 * Shape of a single row returned by the SQL query in
 * `fetchFunctionDefinition`. Keys are snake_case to mirror the Postgres
 * columns; the function maps them to the camelCase `FunctionMetadata`.
 */
export interface FunctionDefinitionRow {
  function_definition: string;
  function_name: string;
  function_schema: string;
  function_type: 'IMMUTABLE' | 'STABLE' | 'VOLATILE' | null;
  return_type_name: string;
  return_type_schema: string;
  return_type_kind: PostgresTypeKind;
  returns_set: boolean;
  has_variadic: boolean;
  language: string;
  input_arg_types: Array<{
    name: string;
    schema: string;
    display_type: string;
    arg_name: string | null;
  }>;
  default_args_count: number;
  return_table_name: string | null;
  return_table_schema: string | null;
  comment: string | null;
}

export interface FetchFunctionDefinitionReturnType {
  /**
   * The CREATE FUNCTION SQL definition.
   */
  functionDefinition: string;
  /**
   * Function metadata
   */
  functionMetadata: {
    functionName: string;
    functionSchema: string;
    functionType: 'IMMUTABLE' | 'STABLE' | 'VOLATILE' | null;
    returnTypeName: string;
    returnTypeSchema: string;
    returnTypeKind: PostgresTypeKind;
    /** Whether the function returns a set (SETOF). */
    returnsSet: boolean;
    /** Whether the function has any variadic argument. */
    hasVariadic: boolean;
    language: string;
    parameters: FunctionParameter[];
    defaultArgsCount: number;
    /** Table name if the function returns a composite type from a table */
    returnTableName: string | null;
    /** Schema of the return table */
    returnTableSchema: string | null;
    /** Function comment from pg_catalog */
    comment: string | null;
  } | null;
  /**
   * Error message if any.
   */
  error: string | null;
}

/**
 * Fetch the CREATE FUNCTION SQL definition for a table-returning function.
 *
 * @param options - Options to use for the fetch call.
 * @returns The function definition SQL.
 */
// biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default async function fetchFunctionDefinition({
  dataSource,
  functionOID,
  appUrl,
  adminSecret,
}: FetchFunctionDefinitionOptions): Promise<FetchFunctionDefinitionReturnType> {
  const response = await fetch(`${appUrl}/v2/query`, {
    method: 'POST',
    headers: {
      'x-hasura-admin-secret': adminSecret,
    },
    body: JSON.stringify({
      args: [
        getPreparedReadOnlyHasuraQuery(
          dataSource,
          `SELECT row_to_json(func_data) as data FROM (
            SELECT
              pg_get_functiondef(p.oid) as function_definition,
              p.proname as function_name,
              n.nspname as function_schema,
              CASE p.provolatile
                WHEN 'i' THEN 'IMMUTABLE'
                WHEN 's' THEN 'STABLE'
                WHEN 'v' THEN 'VOLATILE'
              END AS function_type,
              rt.typname as return_type_name,
              rtn.nspname as return_type_schema,
              rt.typtype as return_type_kind,
              p.proretset as returns_set,
              (p.provariadic <> 0) as has_variadic,
              l.lanname as language,
              (SELECT COALESCE(json_agg(json_build_object(
                'name', pt.typname,
                'schema', pns.nspname,
                'display_type', format_type(pat.oid, NULL),
                'arg_name', p.proargnames[pat.ordinality::int]
               ) ORDER BY pat.ordinality), '[]'::json)
               FROM unnest(COALESCE(p.proallargtypes, p.proargtypes::oid[])) WITH ORDINALITY pat(oid, ordinality)
               LEFT JOIN pg_type pt ON pt.oid = pat.oid
               LEFT JOIN pg_namespace pns ON pt.typnamespace = pns.oid
               WHERE COALESCE(p.proargmodes[pat.ordinality::int], 'i') IN ('i', 'b', 'v')) as input_arg_types,
              p.pronargdefaults as default_args_count,
              CASE
                WHEN rt.typrelid != 0 THEN
                  (SELECT c.relname FROM pg_class c WHERE c.oid = rt.typrelid)
                ELSE NULL
              END AS return_table_name,
              CASE
                WHEN rt.typrelid != 0 THEN
                  (SELECT ns.nspname FROM pg_class c
                   JOIN pg_namespace ns ON c.relnamespace = ns.oid
                   WHERE c.oid = rt.typrelid)
                ELSE NULL
              END AS return_table_schema,
              pg_catalog.obj_description(p.oid, 'pg_proc') AS comment
            FROM pg_proc p
            JOIN pg_namespace n ON p.pronamespace = n.oid
            JOIN pg_type rt ON rt.oid = p.prorettype
            JOIN pg_namespace rtn ON rtn.oid = rt.typnamespace
            JOIN pg_language l ON l.oid = p.prolang
            WHERE p.oid = %1$L::oid
            LIMIT 1
          ) func_data`,
          String(functionOID),
        ),
      ],
      type: 'bulk',
      version: 1,
    }),
  });

  const responseData: QueryResult<string[]>[] | QueryError =
    await response.json();

  if (!response.ok || 'error' in responseData) {
    if ('internal' in responseData) {
      const queryError = responseData as QueryError;
      return {
        functionDefinition: '',
        functionMetadata: null,
        error: queryError.internal?.error?.message || 'Unknown error occurred.',
      };
    }

    if ('error' in responseData) {
      const queryError = responseData as QueryError;
      return {
        functionDefinition: '',
        functionMetadata: null,
        error: queryError.error || 'Unknown error occurred.',
      };
    }
  }

  const [, ...rawResults] = responseData[0].result;

  if (rawResults.length === 0) {
    return {
      functionDefinition: '',
      functionMetadata: null,
      error: 'Function definition not found.',
    };
  }

  const result: FunctionDefinitionRow = JSON.parse(rawResults[0]);
  const functionDefinition = result.function_definition || '';

  const inputArgTypes = result.input_arg_types || [];
  const defaultArgsCount = result.default_args_count || 0;

  const parameters: FunctionParameter[] = inputArgTypes.map((argType) => ({
    name: argType.arg_name || null,
    type: argType.name,
    displayType: argType.display_type,
    schema: argType.schema,
  }));

  const functionMetadata = result.function_name
    ? {
        functionName: result.function_name,
        functionSchema: result.function_schema,
        functionType: result.function_type,
        returnTypeName: result.return_type_name,
        returnTypeSchema: result.return_type_schema,
        returnTypeKind: result.return_type_kind,
        returnsSet: Boolean(result.returns_set),
        hasVariadic: Boolean(result.has_variadic),
        language: result.language,
        parameters,
        defaultArgsCount,
        returnTableName: result.return_table_name || null,
        returnTableSchema: result.return_table_schema || null,
        comment: result.comment || null,
      }
    : null;

  return {
    functionDefinition,
    functionMetadata,
    error: null,
  };
}
