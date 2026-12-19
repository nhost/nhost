import { beforeEach, describe, expect, jest, test } from '@jest/globals';
import { createAPIClient } from '../client';

const mockFetch = jest.fn();

global.fetch = mockFetch as unknown as typeof global.fetch;

describe('GraphQL client', () => {
  beforeEach(() => {
    mockFetch.mockReset();
    mockFetch.mockImplementation(() =>
      Promise.resolve(
        new Response(JSON.stringify({ data: {} }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    );
  });

  test('applies the response reviver only to the requested operation', async () => {
    const client = createAPIClient('https://api.example.com/graphql');
    const query = 'query Price { price }';
    mockFetch.mockImplementation(() =>
      Promise.resolve(new Response('{"data":{"price":1.2300}}')),
    );

    const result = await client.request({
      query,
      responseReviver: (key, value, context) =>
        key === 'price' ? context?.source : value,
    });
    expect(result.body.data).toEqual({ price: '1.2300' });
    const [, options] = mockFetch.mock.calls[0] as [string, RequestInit];
    expect(options.body).toBe(JSON.stringify({ query }));
    expect((await client.request({ query })).body.data).toEqual({
      price: 1.23,
    });
  });

  test('keeps the JSON content type when request options include headers', async () => {
    const client = createAPIClient('https://api.example.com/graphql');

    await client.request(
      { query: 'query Test { test }' },
      {
        headers: {
          Authorization: 'Bearer token',
        },
      },
    );

    const [, options] = mockFetch.mock.calls[0] as [string, RequestInit];
    const headers = new Headers(options.headers);

    expect(headers.get('Content-Type')).toBe('application/json');
    expect(headers.get('Authorization')).toBe('Bearer token');
  });
});
