export interface QueryError {
  code: string;
  error: string;
  path: string;
  message?: string;
  internal?: {
    // biome-ignore lint/suspicious/noExplicitAny: TODO
    arguments: any[];
    prepared: boolean;
    statement: string;
    error: {
      exec_status: string;
      message: string;
      status_code: string;
      hint?: string;
      description?: string;
    };
  };
}

export interface QueryResult<T> {
  result: T;
  result_type: string;
}
