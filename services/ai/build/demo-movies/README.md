# Demo: Movies

The fixtures here belong to an older local demo. The `demo-movies-*` and `quickstart-movies-*`
Make targets use legacy CLI configuration and are not a setup path for the current AI service.

To try movie embeddings with the current service, start the stack from the
[AI development guide](../../DEVELOPMENT.md) with `OPENAI_API_KEY` set. Then follow the
[movie embeddings example](../../../../docs/src/content/docs/products/ai/auto-embeddings.mdx#example-movie-embeddings).

If you adapt an older embedding configuration, the worker sends no variables to the source query
and sends only `id` and `embeddings` to the update mutation. Use a condition on the source table to
select rows with missing or outdated embeddings instead of requiring a `$lastRun` query variable
or an `$updatedAt` mutation variable.
