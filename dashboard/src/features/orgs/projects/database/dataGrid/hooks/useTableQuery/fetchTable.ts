import { formatWithArray } from 'node-pg-format';
import { getPreparedReadOnlyHasuraQuery } from '@/features/orgs/projects/database/common/utils/hasuraQueryHelpers';
import { normalizeTableConstraints } from '@/features/orgs/projects/database/common/utils/normalizeTableConstraints';
import {
  COLUMN_DEFINITION_QUERY,
  CONSTRAINT_DEFINITION_QUERY,
  MATERIALIZED_VIEW_COLUMN_DEFINITION_QUERY,
} from '@/features/orgs/projects/database/common/utils/sqlTemplates';
import type { DataGridFilter } from '@/features/orgs/projects/database/dataGrid/components/DataBrowserGrid/DataGridQueryParamsProvider';
import { DEFAULT_ROWS_LIMIT } from '@/features/orgs/projects/database/dataGrid/constants';
import type {
  CandidateKey,
  ForeignKeyRelation,
  MutationOrQueryBaseOptions,
  NormalizedQueryDataRow,
  OrderBy,
  QueryError,
  QueryResult,
  TableLikeObjectType,
} from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import { formatSelectList } from '@/features/orgs/projects/database/dataGrid/utils/formatSelectList';
import { POSTGRESQL_ERROR_CODES } from '@/features/orgs/projects/database/dataGrid/utils/postgresqlConstants';
import { isSpatialType } from '@/features/orgs/projects/database/dataGrid/utils/spatialTypeHelpers';
import { buildDefaultOrderByClause } from './buildDefaultOrderByClause';
import { filtersToWhere } from './filtersToWhere';

function isQueryError(payload: unknown): payload is QueryError {
  return 'error' in (payload as QueryError);
}

export interface FetchTableOptions extends MutationOrQueryBaseOptions {
  /**
   * Limit of rows to fetch.
   */
  limit?: number;
  /**
   * Offset of rows to fetch.
   */
  offset?: number;
  /**
   * Ordering configuration.
   *
   * @default []
   */
  orderBy?: OrderBy[];
  /**
   * Filtering configuration.
   *
   * @default []
   */
  filters?: DataGridFilter[];
  /**
   * The relation kind (`'ORDINARY TABLE'`, `'VIEW'`, `'MATERIALIZED VIEW'`,
   * `'FOREIGN TABLE'`). Materialized views use a pg_attribute-based column
   * query; regular views and foreign tables skip the `ctid` tiebreaker since
   * they don't have a usable `ctid`.
   */
  tableType?: TableLikeObjectType;
}

export interface FetchTableReturnType {
  /**
   * List of columns in the table.
   */
  columns: NormalizedQueryDataRow[];
  /**
   * List of rows in the table.
   */
  rows: NormalizedQueryDataRow[];
  /**
   * Error for querying the rows
   */
  error: string | null;
  /**
   * Foreign key relations in the table.
   */
  foreignKeyRelations: ForeignKeyRelation[];
  /**
   * Primary key and unique constraints in the table.
   */
  candidateKeys: CandidateKey[];
  /**
   * Total number of rows in the table.
   */
  numberOfRows: number;
  /**
   * Response metadata that usually contains information about the schema and
   * the table for which the query was run.
   */
  // biome-ignore lint/suspicious/noExplicitAny: TODO
  metadata?: Record<string, any>;
}

/**
 * Fetch the available columns and rows of a table.
 *
 * @param options - Options to use for the fetch call.
 * @returns The available columns and rows in the table.
 */
// biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default async function fetchTable({
  dataSource,
  schema,
  table,
  appUrl,
  adminSecret,
  limit,
  offset,
  orderBy,
  filters,
  tableType,
}: FetchTableOptions): Promise<FetchTableReturnType> {
  let limitAndOffsetClause = '';

  if (limit && offset) {
    limitAndOffsetClause = `LIMIT ${limit} OFFSET ${offset}`;
  } else if (limit) {
    limitAndOffsetClause = `LIMIT ${limit}`;
  } else {
    limitAndOffsetClause = `LIMIT ${DEFAULT_ROWS_LIMIT}`;
  }

  let orderByClause = '';
  if (orderBy && orderBy.length > 0) {
    // Note: This part will be added to the SQL template
    const pgFormatTemplate = orderBy.map(() => '%I %s').join(' ');

    // Note: We are flattening object values so that we can pass them to the
    // formatter function as arguments
    const flattenedOrderByValues = orderBy.reduce<OrderBy[]>(
      (values, currentOrderBy) => {
        const currentValues = Object.values(currentOrderBy) as OrderBy[];
        return [...values, ...currentValues];
      },
      [],
    );

    orderByClause = formatWithArray(
      `ORDER BY ${pgFormatTemplate}`,
      flattenedOrderByValues,
    );
  }

  const whereClause = filtersToWhere(filters);

  const columnDefinitionQuery =
    tableType === 'MATERIALIZED VIEW'
      ? MATERIALIZED_VIEW_COLUMN_DEFINITION_QUERY
      : COLUMN_DEFINITION_QUERY;

  const tableDataResponse = await fetch(`${appUrl}/v2/query`, {
    method: 'POST',
    headers: {
      'x-hasura-admin-secret': adminSecret,
    },
    body: JSON.stringify({
      args: [
        getPreparedReadOnlyHasuraQuery(
          dataSource,
          columnDefinitionQuery,
          schema,
          table,
        ),
        getPreparedReadOnlyHasuraQuery(
          dataSource,
          CONSTRAINT_DEFINITION_QUERY,
          schema,
          table,
        ),
      ],
      type: 'bulk',
      version: 1,
    }),
  });

  const responseData: QueryResult<string[]>[] | QueryError =
    await tableDataResponse.json();

  if (!tableDataResponse.ok || 'error' in responseData) {
    if ('internal' in responseData) {
      const queryError = responseData as QueryError;
      const schemaNotFound =
        POSTGRESQL_ERROR_CODES.SCHEMA_NOT_FOUND ===
        queryError.internal?.error?.status_code;

      const tableNotFound =
        POSTGRESQL_ERROR_CODES.TABLE_NOT_FOUND ===
        queryError.internal?.error?.status_code;

      if (schemaNotFound || tableNotFound) {
        return {
          columns: [],
          rows: [],
          error: null,
          numberOfRows: 0,
          foreignKeyRelations: [],
          candidateKeys: [],
          metadata: { schema, table, schemaNotFound, tableNotFound },
        };
      }

      if (
        queryError.internal?.error?.status_code ===
        POSTGRESQL_ERROR_CODES.COLUMNS_NOT_FOUND
      ) {
        return {
          columns: [],
          rows: [],
          error: null,
          numberOfRows: 0,
          foreignKeyRelations: [],
          candidateKeys: [],
          metadata: { schema, table, columnsNotFound: true },
        };
      }

      throw new Error(queryError.internal?.error?.message);
    }

    if ('error' in responseData) {
      const queryError = responseData as QueryError;
      throw new Error(queryError.error);
    }
  }

  const [, ...rawColumns] = responseData[0].result;
  const [, ...rawConstraints] = responseData[1].result;

  const { columns, foreignKeyRelations, candidateKeys } =
    normalizeTableConstraints(rawColumns, rawConstraints, schema);

  if (!orderByClause) {
    orderByClause = buildDefaultOrderByClause(columns, tableType);
  }

  const selectList = formatSelectList(
    columns.map((column) => ({
      name: column.column_name,
      isSpatial: isSpatialType(column.udt_name),
    })),
  );

  const rowDataResponse = await fetch(`${appUrl}/v2/query`, {
    method: 'POST',
    headers: {
      'x-hasura-admin-secret': adminSecret,
    },
    body: JSON.stringify({
      args: [
        // Filtering and ordering run on the table's own columns in the inner
        // query; the outer query only converts PostGIS values to GeoJSON, so
        // sorting by a spatial column keeps using the geometry itself.
        getPreparedReadOnlyHasuraQuery(
          dataSource,
          `SELECT ROW_TO_JSON(TABLE_DATA) FROM (SELECT %s FROM (SELECT * FROM %I.%I %s %s %s) SOURCE_ROWS) TABLE_DATA`,
          selectList,
          schema,
          table,
          whereClause,
          orderByClause,
          limitAndOffsetClause,
        ),
        getPreparedReadOnlyHasuraQuery(
          dataSource,
          `SELECT COUNT(*) FROM %I.%I %s`,
          schema,
          table,
          whereClause,
        ),
      ],
      type: 'bulk',
      version: 1,
    }),
  });

  const rawData: QueryResult<string[]> | QueryError =
    await rowDataResponse.json();

  if (!rowDataResponse.ok && isQueryError(rawData)) {
    return {
      columns,
      rows: [],
      error:
        rawData.internal?.error.message ||
        'Something went wrong while fetching the table rows.',
      foreignKeyRelations,
      candidateKeys,
      numberOfRows: 0,
    };
  }

  const [, ...rowData] = rawData[0].result as string[];
  const [, [rowAggregate]] = rawData[1].result as string[];

  return {
    columns,
    rows: rowData.map((row) => JSON.parse(row)) as NormalizedQueryDataRow[],
    error: null,
    foreignKeyRelations,
    candidateKeys,
    numberOfRows: parseInt(rowAggregate, 10) || 0,
  };
}
