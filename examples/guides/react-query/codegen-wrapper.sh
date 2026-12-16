#!/bin/sh
set -e

pnpm graphql-codegen --config codegen.ts
biome check --write src/lib/graphql/__generated__/graphql.ts schema.graphql
