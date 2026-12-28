import { Braces, Globe, Hand, type LucideIcon } from 'lucide-react';

export interface FunctionExample {
  name: string;
  description: string;
  icon: LucideIcon;
  slug: string;
  async?: boolean;
  body: string;
  query?: string;
  payload?: string;
  response: string;
}

export const FunctionExamples: FunctionExample[] = [
  {
    name: 'Hello world',
    description: 'Read a name from the URL and return a greeting.',
    icon: Hand,
    slug: 'hello',
    body: `  const name = req.query.name || 'world'
  res.json({ message: \`Hello, \${name}!\` })`,
    query: '?name=Ada',
    response: '{ "message": "Hello, Ada!" }',
  },
  {
    name: 'Validate input',
    description: 'Check a username sent in a JSON request.',
    icon: Braces,
    slug: 'username',
    body: `  if (req.method !== 'POST') return res.sendStatus(405)

  const name = req.body?.username
  if (typeof name !== 'string' || !/^\\w{3,20}$/.test(name)) {
    return res.status(400).json({ valid: false })
  }
  res.json({ valid: true })`,
    payload: '{"username":"ada"}',
    response: '{ "valid": true }',
  },
  {
    name: 'Call an API',
    description: 'Fetch repository details from GitHub.',
    icon: Globe,
    slug: 'repo',
    async: true,
    body: `  if (req.method !== 'GET') return res.sendStatus(405)

  const url = 'https://api.github.com/repos/nhost/nhost'
  const result = await fetch(url)
  const repo = result.ok ? await result.json() : null

  if (repo && typeof repo === 'object' && 'full_name' in repo) {
    return res.json({ name: repo.full_name })
  }
  res.sendStatus(502)`,
    response: '{ "name": "nhost/nhost" }',
  },
];
