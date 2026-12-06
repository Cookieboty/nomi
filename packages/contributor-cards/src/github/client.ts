import type { ContributionEvent, RoleSignals } from '../types';

import {
  eventsFromCollected,
  signalsFromMeta,
  type CommitNode,
  type IssueNode,
  type PullNode,
  type ReviewNode,
} from './map';

const ENDPOINT = 'https://api.github.com/graphql';
const OWNER = 'Cookieboty';
const NAME = 'nomi-ai';

export type FetchFailureReason = 'unauthenticated' | 'rate_limited' | 'http';

export type FetchContributionsResult =
  | {
      ok: true;
      events: ContributionEvent[];
      signals: RoleSignals;
      permissions: 'resolved' | 'unavailable';
    }
  | { ok: false; reason: FetchFailureReason; message: string };

interface GraphQlError {
  message?: string;
  type?: string;
}

interface GraphQlBody<T> {
  data?: T;
  errors?: GraphQlError[];
}

const ACTOR = `
  login
  __typename
  ... on User { databaseId name avatarUrl }
  ... on Bot { databaseId avatarUrl }
  ... on Organization { databaseId avatarUrl }
  ... on Mannequin { databaseId avatarUrl }
`;

const COMMIT_QUERY = `
  query($cursor: String) {
    repository(owner: "${OWNER}", name: "${NAME}") {
      defaultBranchRef {
        target {
          ... on Commit {
            history(first: 100, after: $cursor) {
              pageInfo { hasNextPage endCursor }
              nodes { oid authoredDate author { user { login databaseId name avatarUrl } } }
            }
          }
        }
      }
    }
  }
`;

const PULL_QUERY = `
  query($cursor: String) {
    repository(owner: "${OWNER}", name: "${NAME}") {
      pullRequests(states: MERGED, first: 25, after: $cursor) {
        pageInfo { hasNextPage endCursor }
        nodes {
          number
          mergedAt
          author { ${ACTOR} }
          reviews(first: 100) {
            pageInfo { hasNextPage endCursor }
            nodes { databaseId state submittedAt author { ${ACTOR} } }
          }
        }
      }
    }
  }
`;

const REVIEW_QUERY = `
  query($number: Int!, $cursor: String) {
    repository(owner: "${OWNER}", name: "${NAME}") {
      pullRequest(number: $number) {
        reviews(first: 100, after: $cursor) {
          pageInfo { hasNextPage endCursor }
          nodes { databaseId state submittedAt author { ${ACTOR} } }
        }
      }
    }
  }
`;

const ISSUE_QUERY = `
  query($cursor: String) {
    repository(owner: "${OWNER}", name: "${NAME}") {
      issues(states: CLOSED, first: 100, after: $cursor) {
        pageInfo { hasNextPage endCursor }
        nodes { number createdAt stateReason author { ${ACTOR} } }
      }
    }
  }
`;

const META_QUERY = `
  query {
    repository(owner: "${OWNER}", name: "${NAME}") {
      owner { login __typename ... on User { databaseId } ... on Organization { databaseId } }
      github: object(expression: "HEAD:.github/CODEOWNERS") { ... on Blob { text } }
      root: object(expression: "HEAD:CODEOWNERS") { ... on Blob { text } }
      docs: object(expression: "HEAD:docs/CODEOWNERS") { ... on Blob { text } }
    }
  }
`;

const COLLAB_QUERY = `
  query($cursor: String) {
    repository(owner: "${OWNER}", name: "${NAME}") {
      collaborators(first: 100, after: $cursor) {
        pageInfo { hasNextPage endCursor }
        edges { permission node { login } }
      }
    }
  }
`;

export interface FetchContributionsOptions {
  token: string | null;
  fetchImpl?: typeof fetch;
}

/**
 * 拉取本仓库的合并 PR、默认分支提交、已提交的 review、已关闭的 issue。
 * 没有 token、被限流或中途失败时不返回半份数据。
 */
export async function fetchContributions(
  options: FetchContributionsOptions,
): Promise<FetchContributionsResult> {
  if (!options.token) {
    return {
      ok: false,
      reason: 'unauthenticated',
      message:
        'GitHub API needs a token (GITHUB_TOKEN or GH_TOKEN, or `gh auth token`). Unauthenticated GraphQL cannot finish a full snapshot, so no partial cards are issued.',
    };
  }
  const fetchImpl = options.fetchImpl ?? fetch;
  const gql = makeClient(fetchImpl, options.token);

  try {
    const meta = await gql<MetaData>(META_QUERY, {});
    const owner = meta.repository?.owner;
    const ownerLogin = owner?.login;
    if (!ownerLogin) {
      throw new GitHubRequestError('http', 'GitHub returned incomplete repository metadata.');
    }
    const commits = await paginate<CommitNode, CommitPage>(gql, COMMIT_QUERY, 'commits', (data) => {
      const history = data.repository?.defaultBranchRef?.target?.history;
      return { nodes: history?.nodes, page: history?.pageInfo };
    });
    const pulls = await collectPulls(gql);
    const issues = await paginate<IssueNode, IssuePage>(gql, ISSUE_QUERY, 'issues', (data) => ({
      nodes: data.repository?.issues?.nodes,
      page: data.repository?.issues?.pageInfo,
    }));
    const collaborators = await collectCollaborators(gql);
    const codeowners =
      meta.repository?.github?.text ??
      meta.repository?.root?.text ??
      meta.repository?.docs?.text ??
      null;
    return {
      ok: true,
      events: eventsFromCollected({ commits, pullRequests: pulls, issues }),
      signals: signalsFromMeta({
        ownerLogin,
        ownerId: typeof owner.databaseId === 'number' ? owner.databaseId : null,
        codeownersText: codeowners,
        collaborators,
      }),
      permissions: collaborators == null ? 'unavailable' : 'resolved',
    };
  } catch (error) {
    if (error instanceof GitHubRequestError) {
      return { ok: false, reason: error.reason, message: error.message };
    }
    return {
      ok: false,
      reason: 'http',
      message: error instanceof Error ? error.message : 'GitHub request failed.',
    };
  }
}

interface Gql {
  <T>(query: string, variables: Record<string, unknown>): Promise<T>;
}

class GitHubRequestError extends Error {
  constructor(
    readonly reason: FetchFailureReason,
    message: string,
    readonly permissionDenied: boolean = false,
  ) {
    super(message);
  }
}

function isPermissionGraphQlError(item: GraphQlError): boolean {
  const type = (item.type ?? '').toUpperCase();
  if (type === 'FORBIDDEN' || type === 'INSUFFICIENT_SCOPES') return true;
  return /must have push access|resource not accessible|forbidden|insufficient/i.test(
    item.message ?? '',
  );
}

function isUnauthenticatedGraphQlError(item: GraphQlError): boolean {
  const type = (item.type ?? '').toUpperCase();
  if (type === 'UNAUTHENTICATED') return true;
  return /bad credentials|requires authentication|unauthorized/i.test(item.message ?? '');
}

function makeClient(fetchImpl: typeof fetch, token: string): Gql {
  return async function gql<T>(query: string, variables: Record<string, unknown>): Promise<T> {
    let response: Response;
    try {
      response = await fetchImpl(ENDPOINT, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${token}`,
          'Content-Type': 'application/json',
          'User-Agent': 'nomi-contributor-cards',
          Accept: 'application/json',
        },
        body: JSON.stringify({ query, variables }),
      });
    } catch (error) {
      throw new GitHubRequestError(
        'http',
        error instanceof Error ? error.message : 'GitHub request failed.',
      );
    }
    if (response.status === 401) {
      throw new GitHubRequestError(
        'unauthenticated',
        'GitHub rejected the token. No partial cards are issued.',
      );
    }
    if (response.status === 429) {
      throw new GitHubRequestError(
        'rate_limited',
        'GitHub rate limit reached. No partial cards are issued.',
      );
    }
    if (response.status === 403) {
      const remaining = response.headers.get('x-ratelimit-remaining');
      const retryAfter = response.headers.get('retry-after');
      const raw = await response.text().catch(() => '');
      if (remaining === '0' || Boolean(retryAfter) || /rate limit|abuse/i.test(raw)) {
        throw new GitHubRequestError(
          'rate_limited',
          'GitHub rate limit reached. No partial cards are issued.',
        );
      }
      throw new GitHubRequestError('http', 'GitHub denied access (403).', true);
    }
    if (!response.ok) {
      throw new GitHubRequestError('http', `GitHub responded ${response.status}.`);
    }
    const body = (await response.json()) as GraphQlBody<T>;
    const errors = Array.isArray(body.errors) ? body.errors : [];
    if (errors.length > 0) {
      const blocked = errors.some((item) =>
        /rate limit|abuse/i.test(item.message ?? item.type ?? ''),
      );
      if (blocked) {
        throw new GitHubRequestError(
          'rate_limited',
          'GitHub rate limit reached. No partial cards are issued.',
        );
      }
      if (errors.some(isUnauthenticatedGraphQlError)) {
        throw new GitHubRequestError(
          'unauthenticated',
          errors[0]?.message ?? 'GitHub rejected the token. No partial cards are issued.',
        );
      }
      if (errors.every(isPermissionGraphQlError)) {
        throw new GitHubRequestError('http', errors[0]?.message ?? 'GitHub denied access.', true);
      }
      throw new GitHubRequestError('http', errors[0]?.message ?? 'GitHub returned GraphQL errors.');
    }
    if (!body.data) {
      throw new GitHubRequestError('http', 'GitHub returned no data.');
    }
    return body.data;
  };
}

interface PageInfo {
  hasNextPage?: boolean;
  endCursor?: string | null;
}

async function paginate<T, TPage>(
  gql: Gql,
  query: string,
  label: string,
  pick: (data: TPage) => { nodes: Array<T | null> | null | undefined; page?: PageInfo | null },
): Promise<T[]> {
  const collected: T[] = [];
  let cursor: string | null = null;
  for (;;) {
    const data = await gql<TPage>(query, { cursor });
    const { nodes, page } = pick(data);
    if (!Array.isArray(nodes) || page == null || typeof page.hasNextPage !== 'boolean') {
      throw new GitHubRequestError('http', `GitHub returned incomplete ${label} page.`);
    }
    for (const node of nodes) if (node) collected.push(node);
    if (!page.hasNextPage) return collected;
    if (!page.endCursor) {
      throw new GitHubRequestError('http', `GitHub omitted pagination cursor for ${label}.`);
    }
    cursor = page.endCursor;
  }
}

interface CommitPage {
  repository?: {
    defaultBranchRef?: {
      target?: { history?: { pageInfo?: PageInfo; nodes?: CommitNode[] } };
    } | null;
  };
}

interface PullPage {
  repository?: {
    pullRequests?: { pageInfo?: PageInfo; nodes?: PullNode[] };
  };
}

interface IssuePage {
  repository?: {
    issues?: { pageInfo?: PageInfo; nodes?: IssueNode[] };
  };
}

interface MetaData {
  repository?: {
    owner?: { login?: string; databaseId?: number };
    github?: { text?: string | null } | null;
    root?: { text?: string | null } | null;
    docs?: { text?: string | null } | null;
  };
}

interface ReviewPage {
  repository?: {
    pullRequest?: {
      reviews?: {
        pageInfo?: PageInfo;
        nodes?: Array<ReviewNode | null> | null;
      };
    } | null;
  };
}

async function collectPulls(gql: Gql): Promise<PullNode[]> {
  const pulls = await paginate<PullNode, PullPage>(gql, PULL_QUERY, 'pullRequests', (data) => ({
    nodes: data.repository?.pullRequests?.nodes,
    page: data.repository?.pullRequests?.pageInfo,
  }));
  for (const pull of pulls) {
    const connection = pull.reviews;
    const initialPage = (connection as { pageInfo?: PageInfo } | null | undefined)?.pageInfo;
    if (
      pull.number == null ||
      !connection ||
      !Array.isArray(connection.nodes) ||
      initialPage == null ||
      typeof initialPage.hasNextPage !== 'boolean'
    ) {
      throw new GitHubRequestError('http', 'GitHub returned incomplete pull request reviews page.');
    }
    let page: PageInfo = initialPage;
    const nodes: Array<ReviewNode | null> = [...connection.nodes];
    while (page.hasNextPage) {
      if (!page.endCursor) {
        throw new GitHubRequestError(
          'http',
          'GitHub omitted pagination cursor for pull request reviews.',
        );
      }
      const more: ReviewPage = await gql<ReviewPage>(REVIEW_QUERY, {
        number: pull.number,
        cursor: page.endCursor,
      });
      const reviews = more.repository?.pullRequest?.reviews;
      if (
        !reviews ||
        !Array.isArray(reviews.nodes) ||
        reviews.pageInfo == null ||
        typeof reviews.pageInfo.hasNextPage !== 'boolean'
      ) {
        throw new GitHubRequestError(
          'http',
          'GitHub returned incomplete pull request reviews page.',
        );
      }
      for (const node of reviews.nodes) nodes.push(node);
      page = reviews.pageInfo;
    }
    pull.reviews = { nodes };
  }
  return pulls;
}

interface CollabPage {
  repository?: {
    collaborators?: {
      pageInfo?: PageInfo;
      edges?: Array<{ permission?: string; node?: { login?: string } } | null>;
    };
  };
}

async function collectCollaborators(
  gql: Gql,
): Promise<Array<{ login: string; permission: string }> | null> {
  try {
    const people: Array<{ login: string; permission: string }> = [];
    let cursor: string | null = null;
    for (;;) {
      const data: CollabPage = await gql(COLLAB_QUERY, { cursor });
      const connection = data.repository?.collaborators;
      const page = connection?.pageInfo;
      if (
        !connection ||
        !Array.isArray(connection.edges) ||
        page == null ||
        typeof page.hasNextPage !== 'boolean'
      ) {
        throw new GitHubRequestError('http', 'GitHub returned incomplete collaborators page.');
      }
      for (const edge of connection.edges) {
        if (edge?.node?.login && edge.permission) {
          people.push({ login: edge.node.login, permission: edge.permission });
        }
      }
      if (!page.hasNextPage) return people;
      if (!page.endCursor) {
        throw new GitHubRequestError('http', 'GitHub omitted pagination cursor for collaborators.');
      }
      cursor = page.endCursor;
    }
  } catch (error) {
    if (error instanceof GitHubRequestError && error.permissionDenied) return null;
    throw error;
  }
}
