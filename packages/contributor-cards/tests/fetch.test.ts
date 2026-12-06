import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { describe, expect, it } from 'vitest';

import { runCli } from '../src/cli';
import { fetchContributions } from '../src/github/client';

const jsonRes = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

const okMetaBody = {
  data: {
    repository: {
      owner: { login: 'Cookieboty', databaseId: 1 },
      github: { text: '* @Cookieboty\n' },
      root: null,
      docs: null,
    },
  },
};

const emptyCommitsBody = {
  data: {
    repository: {
      defaultBranchRef: {
        target: { history: { pageInfo: { hasNextPage: false, endCursor: null }, nodes: [] } },
      },
    },
  },
};

const emptyPullsBody = {
  data: {
    repository: { pullRequests: { pageInfo: { hasNextPage: false, endCursor: null }, nodes: [] } },
  },
};

const emptyIssuesBody = {
  data: {
    repository: { issues: { pageInfo: { hasNextPage: false, endCursor: null }, nodes: [] } },
  },
};

const emptyCollabsBody = {
  data: {
    repository: {
      collaborators: { pageInfo: { hasNextPage: false, endCursor: null }, edges: [] },
    },
  },
};

function parseGraphQlRequest(init?: RequestInit): { query: string; cursor: string | null } {
  const body = JSON.parse(String(init?.body ?? '{}')) as {
    query?: string;
    variables?: { cursor?: string | null; number?: number };
  };
  return { query: body.query ?? '', cursor: body.variables?.cursor ?? null };
}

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
      const { query } = parseGraphQlRequest(init);
      if (query.includes('collaborators(')) {
        return jsonRes({ message: 'Must have push access' }, 403);
      }
      if (query.includes('defaultBranchRef')) return jsonRes(emptyCommitsBody);
      if (query.includes('pullRequests(')) return jsonRes(emptyPullsBody);
      if (query.includes('issues(')) return jsonRes(emptyIssuesBody);
      return jsonRes(okMetaBody);
    }) as typeof fetch;

    const result = await fetchContributions({ token: 'test-token', fetchImpl });
    expect(result.ok).toBe(true);
    if (result.ok) {
      expect(result.permissions).toBe('unavailable');
      expect(result.signals.privilegedLogins).toBeNull();
    }
  });

  it('degrades permissions on GraphQL FORBIDDEN for collaborators, but fails on non-permission errors or missing cursor', async () => {
    const forbiddenFetch = (async (_url: unknown, init?: RequestInit) => {
      const { query } = parseGraphQlRequest(init);
      if (query.includes('collaborators(')) {
        return jsonRes({
          data: { repository: { collaborators: null } },
          errors: [{ type: 'FORBIDDEN', message: 'Resource not accessible by integration' }],
        });
      }
      if (query.includes('defaultBranchRef')) return jsonRes(emptyCommitsBody);
      if (query.includes('pullRequests(')) return jsonRes(emptyPullsBody);
      if (query.includes('issues(')) return jsonRes(emptyIssuesBody);
      return jsonRes(okMetaBody);
    }) as typeof fetch;

    const degraded = await fetchContributions({ token: 'test-token', fetchImpl: forbiddenFetch });
    expect(degraded.ok).toBe(true);
    if (degraded.ok) {
      expect(degraded.permissions).toBe('unavailable');
    }

    const internalErrFetch = (async (_url: unknown, init?: RequestInit) => {
      const { query } = parseGraphQlRequest(init);
      if (query.includes('collaborators(')) {
        return jsonRes({
          data: { repository: { collaborators: null } },
          errors: [{ type: 'INTERNAL', message: 'Something went wrong' }],
        });
      }
      if (query.includes('defaultBranchRef')) return jsonRes(emptyCommitsBody);
      if (query.includes('pullRequests(')) return jsonRes(emptyPullsBody);
      if (query.includes('issues(')) return jsonRes(emptyIssuesBody);
      return jsonRes(okMetaBody);
    }) as typeof fetch;

    const failedInternal = await fetchContributions({
      token: 'test-token',
      fetchImpl: internalErrFetch,
    });
    expect(failedInternal.ok).toBe(false);

    const missingCollabCursorFetch = (async (_url: unknown, init?: RequestInit) => {
      const { query } = parseGraphQlRequest(init);
      if (query.includes('collaborators(')) {
        return jsonRes({
          data: {
            repository: {
              collaborators: {
                pageInfo: { hasNextPage: true, endCursor: null },
                edges: [{ permission: 'ADMIN', node: { login: 'Cookieboty' } }],
              },
            },
          },
        });
      }
      if (query.includes('defaultBranchRef')) return jsonRes(emptyCommitsBody);
      if (query.includes('pullRequests(')) return jsonRes(emptyPullsBody);
      if (query.includes('issues(')) return jsonRes(emptyIssuesBody);
      return jsonRes(okMetaBody);
    }) as typeof fetch;

    const failedCursor = await fetchContributions({
      token: 'test-token',
      fetchImpl: missingCollabCursorFetch,
    });
    expect(failedCursor.ok).toBe(false);
  });

  it('rejects partial GraphQL responses that include both data and errors on required pages', async () => {
    const fetchImpl = (async (_url: unknown, init?: RequestInit) => {
      const { query, cursor } = parseGraphQlRequest(init);
      if (query.includes('defaultBranchRef')) {
        if (!cursor) {
          return jsonRes({
            data: {
              repository: {
                defaultBranchRef: {
                  target: {
                    history: {
                      pageInfo: { hasNextPage: true, endCursor: 'c1' },
                      nodes: [
                        {
                          oid: 'aaa',
                          authoredDate: '2026-01-01T00:00:00Z',
                          author: {
                            user: { login: 'ada', databaseId: 2, name: 'Ada', avatarUrl: null },
                          },
                        },
                      ],
                    },
                  },
                },
              },
            },
          });
        }
        return jsonRes({
          data: {
            repository: {
              defaultBranchRef: {
                target: {
                  history: {
                    pageInfo: { hasNextPage: false, endCursor: null },
                    nodes: [],
                  },
                },
              },
            },
          },
          errors: [{ type: 'SERVICE_UNAVAILABLE', message: 'Backend timeout on page 2' }],
        });
      }
      return jsonRes(okMetaBody);
    }) as typeof fetch;

    const result = await fetchContributions({ token: 'test-token', fetchImpl });
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.reason).toBe('http');
  });

  it('rejects pages with hasNextPage=true and missing endCursor across commits, pulls, and reviews', async () => {
    const makeFetch = (mode: 'commits' | 'pulls' | 'reviews'): typeof fetch =>
      (async (_url: unknown, init?: RequestInit) => {
        const { query, cursor } = parseGraphQlRequest(init);
        if (query.includes('defaultBranchRef')) {
          if (mode === 'commits') {
            return jsonRes({
              data: {
                repository: {
                  defaultBranchRef: {
                    target: {
                      history: {
                        pageInfo: { hasNextPage: true, endCursor: cursor ? null : 'c1' },
                        nodes: [],
                      },
                    },
                  },
                },
              },
            });
          }
          return jsonRes(emptyCommitsBody);
        }
        if (query.includes('pullRequests(')) {
          if (mode === 'pulls') {
            return jsonRes({
              data: {
                repository: {
                  pullRequests: {
                    pageInfo: { hasNextPage: true, endCursor: cursor ? null : 'p1' },
                    nodes: [],
                  },
                },
              },
            });
          }
          if (mode === 'reviews') {
            return jsonRes({
              data: {
                repository: {
                  pullRequests: {
                    pageInfo: { hasNextPage: false, endCursor: null },
                    nodes: [
                      {
                        number: 10,
                        mergedAt: '2026-02-01T00:00:00Z',
                        author: { login: 'ada', __typename: 'User', databaseId: 2 },
                        reviews: {
                          pageInfo: { hasNextPage: true, endCursor: 'r1' },
                          nodes: [],
                        },
                      },
                    ],
                  },
                },
              },
            });
          }
          return jsonRes(emptyPullsBody);
        }
        if (query.includes('pullRequest(number:')) {
          return jsonRes({
            data: {
              repository: {
                pullRequest: {
                  reviews: {
                    pageInfo: { hasNextPage: true, endCursor: null },
                    nodes: [],
                  },
                },
              },
            },
          });
        }
        if (query.includes('issues(')) return jsonRes(emptyIssuesBody);
        if (query.includes('collaborators(')) return jsonRes(emptyCollabsBody);
        return jsonRes(okMetaBody);
      }) as typeof fetch;

    for (const mode of ['commits', 'pulls', 'reviews'] as const) {
      const result = await fetchContributions({ token: 'test-token', fetchImpl: makeFetch(mode) });
      expect(result.ok, mode).toBe(false);
    }
  });

  it('collects complete multi-page commits, pulls, and review continuations', async () => {
    const fetchImpl = (async (_url: unknown, init?: RequestInit) => {
      const { query, cursor } = parseGraphQlRequest(init);
      if (query.includes('defaultBranchRef')) {
        if (!cursor) {
          return jsonRes({
            data: {
              repository: {
                defaultBranchRef: {
                  target: {
                    history: {
                      pageInfo: { hasNextPage: true, endCursor: 'c1' },
                      nodes: [
                        {
                          oid: 'aaa',
                          authoredDate: '2026-01-01T00:00:00Z',
                          author: {
                            user: { login: 'ada', databaseId: 2, name: 'Ada', avatarUrl: null },
                          },
                        },
                      ],
                    },
                  },
                },
              },
            },
          });
        }
        return jsonRes({
          data: {
            repository: {
              defaultBranchRef: {
                target: {
                  history: {
                    pageInfo: { hasNextPage: false, endCursor: null },
                    nodes: [
                      {
                        oid: 'bbb',
                        authoredDate: '2026-01-02T00:00:00Z',
                        author: {
                          user: { login: 'ada', databaseId: 2, name: 'Ada', avatarUrl: null },
                        },
                      },
                    ],
                  },
                },
              },
            },
          },
        });
      }
      if (query.includes('pullRequests(')) {
        return jsonRes({
          data: {
            repository: {
              pullRequests: {
                pageInfo: { hasNextPage: false, endCursor: null },
                nodes: [
                  {
                    number: 11,
                    mergedAt: '2026-02-01T00:00:00Z',
                    author: { login: 'ada', __typename: 'User', databaseId: 2 },
                    reviews: {
                      pageInfo: { hasNextPage: true, endCursor: 'r1' },
                      nodes: [
                        {
                          databaseId: 101,
                          state: 'APPROVED',
                          submittedAt: '2026-02-01T01:00:00Z',
                          author: { login: 'bob', __typename: 'User', databaseId: 3 },
                        },
                      ],
                    },
                  },
                ],
              },
            },
          },
        });
      }
      if (query.includes('pullRequest(number:')) {
        return jsonRes({
          data: {
            repository: {
              pullRequest: {
                reviews: {
                  pageInfo: { hasNextPage: false, endCursor: null },
                  nodes: [
                    {
                      databaseId: 102,
                      state: 'COMMENTED',
                      submittedAt: '2026-02-01T02:00:00Z',
                      author: { login: 'carol', __typename: 'User', databaseId: 4 },
                    },
                  ],
                },
              },
            },
          },
        });
      }
      if (query.includes('issues(')) return jsonRes(emptyIssuesBody);
      if (query.includes('collaborators(')) return jsonRes(emptyCollabsBody);
      return jsonRes(okMetaBody);
    }) as typeof fetch;

    const result = await fetchContributions({ token: 'test-token', fetchImpl });
    expect(result.ok).toBe(true);
    if (result.ok) {
      expect(result.permissions).toBe('resolved');
      expect(result.events.map((e) => e.key)).toEqual([
        'commit:aaa',
        'commit:bbb',
        'pr:11',
        'review:101',
        'review:102',
      ]);
    }
  });

  it('runCli exits non-zero and preserves existing edition.json on partial page or missing cursor', async () => {
    const dir = mkdtempSync(join(tmpdir(), 'nomi-cards-cli-'));
    const snapshot = join(dir, 'edition.json');
    const original = '{"repo":"Cookieboty/nomi-ai","cards":[{"login":"keep"}]}\n';
    writeFileSync(snapshot, original);
    try {
      const fetchImpl = (async (_url: unknown, init?: RequestInit) => {
        const { query, cursor } = parseGraphQlRequest(init);
        if (query.includes('defaultBranchRef')) {
          if (!cursor) {
            return jsonRes({
              data: {
                repository: {
                  defaultBranchRef: {
                    target: {
                      history: { pageInfo: { hasNextPage: true, endCursor: 'c1' }, nodes: [] },
                    },
                  },
                },
              },
            });
          }
          return jsonRes({
            data: {
              repository: {
                defaultBranchRef: {
                  target: {
                    history: { pageInfo: { hasNextPage: true, endCursor: null }, nodes: [] },
                  },
                },
              },
            },
            errors: [{ message: 'partial failure' }],
          });
        }
        return jsonRes(okMetaBody);
      }) as typeof fetch;

      let errOut = '';
      const code = await runCli({
        argv: ['node', 'cli.ts', '--snapshot', snapshot, '--year', '2026'],
        token: 'test-token',
        fetchImpl,
        stdout: () => {},
        stderr: (s) => {
          errOut += s;
        },
      });
      expect(code).toBe(1);
      expect(errOut).toContain('http:');
      expect(readFileSync(snapshot, 'utf8')).toBe(original);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
});
