# Nhost JavaScript SDK

Use the Nhost JavaScript SDK to chat with AI agents, authenticate users, manage files, run GraphQL queries and mutations, and call serverless functions.

## Installation

```bash
# npm
npm install @nhost/nhost-js

# yarn
yarn add @nhost/nhost-js

# pnpm
pnpm add @nhost/nhost-js
```

## Quick Start

```typescript
import { createClient } from '@nhost/nhost-js'

// Initialize the Nhost client
const nhost = createClient({
  subdomain: 'your-project',
  region: 'eu-central-1'
})

// Use authentication features
const signinResponse = await nhost.auth.signInEmailPassword({
  email: 'user@example.com',
  password: 'password123'
})

if (signinResponse.body.session) {
  console.log('Signed in successfully!')
}

// Use GraphQL features
const graphqlResponse = await nhost.graphql.request({
  query: `
    query GetUsers {
      users {
        id
        displayName
        email
      }
    }
  `
})


// Use storage features
const storageResponse = await nhost.storage.uploadFiles({
  'file[]': [file]
})

return storageResponse.body.processedFiles[0]

// call a serverless function
const functionsResponse = await nhost.functions.fetch('/echo', {
  method: 'POST',
  body: JSON.stringify({
    message: 'Hello, world!'
  }),
  headers: {
    'Content-Type': 'application/json'
  }
})
```

## Modules

The Nhost SDK consists of several modules:

- **Auth**: User authentication and session management
- **Storage**: File upload, download, and management
- **GraphQL**: Executing queries and mutations against your Hasura GraphQL API
- **Functions**: Invoking serverless functions
- **AI**: Managing agent sessions, streaming typed events, approving tool calls, and reading saved context, usage, and turn metrics

To use `nhost.ai`, pass `aiUrl` to `createClient` or `createServerClient`. Use the public URL of your [AI service](https://docs.nhost.io/products/ai/agents), including the API prefix (for example, `https://ai.example.com/v1`). The project subdomain and region alone don't point to this service.

Import types such as `AgentEvent` from `@nhost/nhost-js/ai`. See the [AI SDK reference](https://docs.nhost.io/reference/javascript/nhost-js/ai) for examples.

## Documentation

For detailed documentation and API reference, see the [Nhost Documentation](https://docs.nhost.io).

## License

MIT
