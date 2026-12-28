import { buildSchema, graphql } from './_utils/graphql/index.js';

const schema = buildSchema(`
  type Query { getInvoice(id: ID!): Invoice }
  type Invoice { id: ID!, total: Float! }
`);

export default async (request, response) => {
  const { query, operationName, variables } = request.body;
  response.json(
    await graphql({
      schema,
      source: query,
      operationName,
      variableValues: variables,
      rootValue: { getInvoice: ({ id }) => ({ id, total: 25 }) },
    }),
  );
};
