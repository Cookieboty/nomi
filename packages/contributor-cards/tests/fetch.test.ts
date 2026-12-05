import { describe, expect, it } from 'vitest';

import { fetchContributions } from '../src/github/client';

describe('GitHub fetch', () => {
  it('refuses to issue cards without a token', async () => {
    const result = await fetchContributions({ token: null, fetchImpl: fetch });
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.reason).toBe('unauthenticated');
  });

  it('stops on a rate limit instead of returning a partial snapshot', async () => {
    const fetchImpl = (async () =>
      new Response(JSON.stringify({ message: 'rate limit' }), {
        status: 403,
        headers: { 'x-ratelimit-remaining': '0' },
      })) as typeof fetch;
    const result = await fetchContributions({ token: 'test-token', fetchImpl });
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.reason).toBe('rate_limited');
  });

  it('degrades permissions to unavailable when collaborators query returns non-rate-limit 403', async () => {
    const fetchImpl = (async (_url: unknown, init?: RequestInit) => {
      const body = JSON.parse(String(init?.body ?? '{}')) as { query?: string };
      const query = body.query ?? '';
      if (query.includes('collaborators(')) {
        return new Response(JSON.stringify({ message: 'Must have push access' }), { status: 403 });
      }
      if (query.includes('defaultBranchRef')) {
        return new Response(
          JSON.stringify({
            data: {
              repository: {
                defaultBranchRef: {
                  target: { history: { pageInfo: { hasNextPage: false }, nodes: [] } },
                },
              },
            },
          }),
          { status: 200 },
        );
      }
      if (query.includes('pullRequests(')) {
        return new Response(
          JSON.stringify({
            data: {
              repository: { pullRequests: { pageInfo: { hasNextPage: false }, nodes: [] } },
            },
          }),
          { status: 200 },
        );
      }
      if (query.includes('issues(')) {
        return new Response(
          JSON.stringify({
            data: {
              repository: { issues: { pageInfo: { hasNextPage: false }, nodes: [] } },
            },
          }),
          { status: 200 },
        );
      }
      return new Response(
        JSON.stringify({
          data: {
            repository: {
              owner: { login: 'Cookieboty', databaseId: 1 },
              github: { text: '* @Cookieboty\n' },
              root: null,
              docs: null,
            },
          },
        }),
        { status: 200 },
      );
    }) as typeof fetch;

    const result = await fetchContributions({ token: 'test-token', fetchImpl });
    expect(result.ok).toBe(true);
    if (result.ok) {
      expect(result.permissions).toBe('unavailable');
      expect(result.signals.privilegedLogins).toBeNull();
    }
  });
});
