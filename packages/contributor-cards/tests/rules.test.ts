import { readFileSync } from 'node:fs';

import { repoPath } from '@nomi-ai/repo-paths';
import { describe, expect, it } from 'vitest';

import { aggregateContributions } from '../src/aggregate';
import { isBot, isCodingAgent, isExcludedAccount } from '../src/bots';
import { codeownersRootLogins, patternCoversRepository } from '../src/codeowners';
import { eventsFromCollected, signalsFromMeta } from '../src/github/map';
import { issueEdition, resolveRole } from '../src/issue';
import { assignRarities, percentileOf } from '../src/rarity';
import {
  CARD_THEMES,
  deriveContributorBadges,
  generateBarcodeBars,
  loadEdition,
  sanitizeEdition,
} from '../src/render';
import { impactScore } from '../src/score';
import { initials, renderCardSvg, safeAvatarHref, sizedAvatarUrl } from '../src/svg/render';
import { CARD_SLOGAN } from '../src/types';
import type { CardEdition, ContributionEvent, RawContributor, RoleSignals } from '../src/types';

const signals: RoleSignals = {
  ownerId: 1,
  ownerLogin: 'Cookieboty',
  privilegedLogins: ['Ada'],
  codeownersRootLogins: ['Bo'],
};

function person(
  partial: Partial<RawContributor> & Pick<RawContributor, 'id' | 'login'>,
): RawContributor {
  return {
    name: partial.login,
    type: 'User',
    avatarUrl: null,
    mergedPrs: 0,
    commits: 0,
    prReviews: 0,
    closedIssues: 0,
    firstContribution: '2025-01-01T00:00:00.000Z',
    ...partial,
  };
}

function event(
  partial: Partial<ContributionEvent> & Pick<ContributionEvent, 'key' | 'kind'>,
): ContributionEvent {
  return {
    at: '2025-06-01T00:00:00.000Z',
    user: { id: 7, login: 'ada', name: 'Ada', type: 'User', avatarUrl: null },
    ...partial,
  };
}

describe('impact score', () => {
  it('uses the published formula and caps commits only inside the score', () => {
    expect(impactScore({ mergedPrs: 2, commits: 250, prReviews: 3, closedIssues: 1 })).toBe(
      10 * 2 + 2 * 200 + 4 * 3 + 3 * 1,
    );
    expect(impactScore({ mergedPrs: 0, commits: 0, prReviews: 0, closedIssues: 0 })).toBe(0);
    expect(
      impactScore({ mergedPrs: -4, commits: Number.NaN, prReviews: 1.9, closedIssues: 0 }),
    ).toBe(4);
  });
});

describe('bots', () => {
  it('drops logins containing bot, the [bot] suffix, and type Bot', () => {
    expect(isBot('dependabot[bot]', 'Bot')).toBe(true);
    expect(isBot('renovate[bot]', 'User')).toBe(true);
    expect(isBot('dependabot', 'User')).toBe(true);
    expect(isBot('helper', 'Bot')).toBe(true);
    expect(isBot('Abbott', 'User')).toBe(false);
    expect(isBot('Cookieboty', 'User')).toBe(false);
    expect(isBot('ada', 'User')).toBe(false);
  });

  it('excludes identifiable Cursor, Claude, and other AI coding agent accounts, not humans', () => {
    expect(isCodingAgent('cursoragent', 'Cursor Agent')).toBe(true);
    expect(isCodingAgent('cursor-agent', null)).toBe(true);
    expect(isCodingAgent('cursor[bot]', null)).toBe(true);
    expect(isCodingAgent('cursor-ai', null)).toBe(true);
    expect(isCodingAgent('claude', null)).toBe(true);
    expect(isCodingAgent('claude[bot]', null)).toBe(true);
    expect(isCodingAgent('claude-code', 'Claude Code')).toBe(true);
    expect(isCodingAgent('claude-ai', null)).toBe(true);
    expect(isCodingAgent('github-copilot', 'GitHub Copilot')).toBe(true);
    expect(isCodingAgent('openai-codex', null)).toBe(true);
    expect(isCodingAgent('devin-ai', 'Devin')).toBe(true);
    expect(isCodingAgent('coderabbitai[bot]', null)).toBe(true);
    expect(isExcludedAccount('cursoragent', 'User', 'Cursor Agent')).toBe(true);
    expect(isExcludedAccount('claude', 'User', 'Claude')).toBe(true);
    expect(isExcludedAccount('Cookieboty', 'User', 'CookieBoty')).toBe(false);
    expect(isExcludedAccount('ada', 'User', 'Ada Lovelace')).toBe(false);
    expect(isExcludedAccount('claudette', 'User', 'Claudette')).toBe(false);
    expect(isExcludedAccount('curtis', 'User', 'Curtis')).toBe(false);
  });
});

describe('codeowners', () => {
  it('treats a repository-wide pattern as covering the root and ignores narrower ones', () => {
    expect(patternCoversRepository('*')).toBe(true);
    expect(patternCoversRepository('*.md')).toBe(false);
    expect(patternCoversRepository('/docs/')).toBe(false);
    expect(codeownersRootLogins('# note\n* @Alice @org/team\ndocs/* @Bob\n')).toEqual(['Alice']);
    expect(codeownersRootLogins('* @Alice\n* @Carol\n')).toEqual(['Carol']);
  });

  it('reads the real CODEOWNERS root owner', () => {
    const text = readFileSync(repoPath('.github/CODEOWNERS'), 'utf8');
    expect(codeownersRootLogins(text)).toEqual(['Cookieboty']);
  });
});

describe('roles', () => {
  it('is Maintainer for the owner, admin/maintain, or a root codeowner, and nothing else', () => {
    expect(resolveRole({ id: 1, login: 'someone' }, signals)).toBe('Maintainer');
    expect(resolveRole({ id: 9, login: 'cookieboty' }, signals)).toBe('Maintainer');
    expect(resolveRole({ id: 3, login: 'ada' }, signals)).toBe('Maintainer');
    expect(resolveRole({ id: 4, login: 'bo' }, signals)).toBe('Maintainer');
    expect(resolveRole({ id: 5, login: 'writer' }, signals)).toBe('Contributor');
    expect(
      resolveRole(
        { id: 5, login: 'writer' },
        { ...signals, ownerId: 1, ownerLogin: 'Cookieboty', privilegedLogins: null },
      ),
    ).toBe('Contributor');
  });
});

describe('rarity', () => {
  it('gives every maintainer Core and uses percentile plus absolute floors', () => {
    const people = [
      {
        id: 1,
        login: 'owner',
        score: 1,
        firstContribution: '2024-01-01T00:00:00.000Z',
        role: 'Maintainer' as const,
      },
      ...Array.from({ length: 19 }, (_, index) => ({
        id: index + 2,
        login: `p${String(index).padStart(2, '0')}`,
        score: 100 - index,
        firstContribution: '2025-01-01T00:00:00.000Z',
        role: 'Contributor' as const,
      })),
    ];
    const rarities = assignRarities(people);
    expect(rarities.get(1)).toBe('core');
    expect(
      percentileOf(
        100,
        people.map((item) => item.score),
      ),
    ).toBe(100);
    expect(rarities.get(2)).toBe('core');
  });

  it('promotes exactly one non-core person when fewer than five qualify', () => {
    const people = [
      {
        id: 1,
        login: 'owner',
        score: 100,
        firstContribution: '2024-01-01T00:00:00.000Z',
        role: 'Maintainer' as const,
      },
      {
        id: 2,
        login: 'zoe',
        score: 20,
        firstContribution: '2025-06-01T00:00:00.000Z',
        role: 'Contributor' as const,
      },
      {
        id: 3,
        login: 'amy',
        score: 20,
        firstContribution: '2025-01-01T00:00:00.000Z',
        role: 'Contributor' as const,
      },
      {
        id: 4,
        login: 'bea',
        score: 4,
        firstContribution: '2024-02-01T00:00:00.000Z',
        role: 'Contributor' as const,
      },
    ];
    const rarities = assignRarities(people);
    expect(rarities.get(1)).toBe('core');
    expect(rarities.get(3)).toBe('starlight');
    expect(rarities.get(2)).toBe('board');
    expect(rarities.get(4)).toBe('build');
  });

  it('does not promote anyone when the highest non-core score is under 15', () => {
    const rarities = assignRarities([
      {
        id: 1,
        login: 'a',
        score: 14,
        firstContribution: '2025-01-01T00:00:00.000Z',
        role: 'Contributor',
      },
      {
        id: 2,
        login: 'b',
        score: 4,
        firstContribution: '2025-02-01T00:00:00.000Z',
        role: 'Contributor',
      },
    ]);
    expect(rarities.get(1)).toBe('board');
    expect(rarities.get(2)).toBe('build');
  });

  it('keeps tied scores in the higher tier', () => {
    const scores = [30, 30, 1];
    expect(percentileOf(30, scores)).toBe(100);
    const rarities = assignRarities([
      {
        id: 1,
        login: 'a',
        score: 30,
        firstContribution: '2025-02-01T00:00:00.000Z',
        role: 'Contributor',
      },
      {
        id: 2,
        login: 'b',
        score: 30,
        firstContribution: '2025-01-01T00:00:00.000Z',
        role: 'Contributor',
      },
      {
        id: 3,
        login: 'c',
        score: 1,
        firstContribution: '2025-03-01T00:00:00.000Z',
        role: 'Contributor',
      },
    ]);
    expect(rarities.get(1)).toBe('core');
    expect(rarities.get(2)).toBe('core');
  });

  it('uses the build floor when the percentile is low but S is at least 5', () => {
    const people = Array.from({ length: 10 }, (_, index) => ({
      id: index + 1,
      login: `p${index}`,
      score: index === 0 ? 5 : 100 - index,
      firstContribution: '2025-01-01T00:00:00.000Z',
      role: 'Contributor' as const,
    }));
    expect(assignRarities(people).get(1)).toBe('build');
  });

  it('leaves someone under the 20th percentile and under S 5 as Ink', () => {
    const people = [
      ...Array.from({ length: 9 }, (_, index) => ({
        id: index + 1,
        login: `p${index}`,
        score: 40 - index,
        firstContribution: '2025-01-01T00:00:00.000Z',
        role: 'Contributor' as const,
      })),
      {
        id: 10,
        login: 'ink',
        score: 4,
        firstContribution: '2025-02-01T00:00:00.000Z',
        role: 'Contributor' as const,
      },
    ];
    expect(assignRarities(people).get(10)).toBe('ink');
  });
});

describe('edition', () => {
  it('excludes bots from the percentile denominator and skips S < 1', () => {
    const edition = issueEdition(
      [
        person({
          id: 1,
          login: 'Cookieboty',
          name: 'CookieBoty',
          commits: 1,
          firstContribution: '2025-05-02T00:00:00.000Z',
        }),
        person({
          id: 2,
          login: 'ada',
          mergedPrs: 1,
          firstContribution: '2025-08-15T00:00:00.000Z',
        }),
        person({
          id: 3,
          login: 'dependabot[bot]',
          type: 'Bot',
          mergedPrs: 50,
          firstContribution: '2025-01-01T00:00:00.000Z',
        }),
        person({ id: 4, login: 'quiet', firstContribution: '2025-01-01T00:00:00.000Z' }),
      ],
      signals,
      { editionYear: 2026, generatedAt: '2026-12-05T00:00:00.000Z', permissions: 'resolved' },
    );
    expect(edition.cards.map((card) => card.login)).toEqual(['Cookieboty', 'ada']);
    expect(edition.cards[0]).toMatchObject({
      role: 'Maintainer',
      rarity: 'core',
      serial: 'NOMI-2026-#0001',
      sinceLabel: 'Since May 2025',
      commits: 1,
    });
    expect(edition.cards[1]?.serial).toBe('NOMI-2026-#0002');
  });

  it('numbers by first contribution, not by score, and shows the real commit count', () => {
    const edition = issueEdition(
      [
        person({
          id: 8,
          login: 'late',
          commits: 250,
          firstContribution: '2025-11-01T00:00:00.000Z',
        }),
        person({
          id: 9,
          login: 'early',
          closedIssues: 2,
          firstContribution: '2025-03-01T00:00:00.000Z',
        }),
      ],
      {
        ...signals,
        ownerId: 99,
        ownerLogin: 'other',
        privilegedLogins: [],
        codeownersRootLogins: [],
      },
      { editionYear: 2026, generatedAt: '2026-12-05T00:00:00.000Z', permissions: 'resolved' },
    );
    expect(edition.cards.map((card) => card.login)).toEqual(['early', 'late']);
    expect(edition.cards[0]).toMatchObject({ closedIssues: 2, serial: 'NOMI-2026-#0001' });
    expect(edition.cards[1]).toMatchObject({ commits: 250, serial: 'NOMI-2026-#0002' });
  });

  it('drops an AI agent account and does not give its events to anyone else', () => {
    const edition = issueEdition(
      aggregateContributions([
        event({
          key: 'commit:human',
          kind: 'commit',
          at: '2025-05-01T00:00:00.000Z',
          user: { id: 1, login: 'Cookieboty', name: 'CookieBoty', type: 'User', avatarUrl: null },
        }),
        event({
          key: 'commit:agent',
          kind: 'commit',
          at: '2026-11-01T00:00:00.000Z',
          user: {
            id: 9,
            login: 'cursoragent',
            name: 'Cursor Agent',
            type: 'User',
            avatarUrl: null,
          },
        }),
        event({
          key: 'pr:9',
          kind: 'merged_pr',
          at: '2026-11-02T00:00:00.000Z',
          user: {
            id: 9,
            login: 'cursoragent',
            name: 'Cursor Agent',
            type: 'User',
            avatarUrl: null,
          },
        }),
        event({
          key: 'issue:3',
          kind: 'closed_issue',
          at: '2026-11-03T00:00:00.000Z',
          user: { id: 8, login: 'claude', name: 'Claude', type: 'User', avatarUrl: null },
        }),
      ]),
      signals,
      { editionYear: 2026, generatedAt: '2026-12-05T00:00:00.000Z', permissions: 'resolved' },
    );
    expect(edition.cards.map((card) => card.login)).toEqual(['Cookieboty']);
    expect(edition.cards[0]).toMatchObject({ commits: 1, mergedPrs: 0, prReviews: 0 });
  });

  it('breaks serial ties by login ASCII', () => {
    const edition = issueEdition(
      [
        person({ id: 1, login: 'zoe', commits: 1, firstContribution: '2025-01-01T00:00:00.000Z' }),
        person({ id: 2, login: 'amy', commits: 1, firstContribution: '2025-01-01T00:00:00.000Z' }),
      ],
      {
        ...signals,
        ownerLogin: 'nobody',
        ownerId: 0,
        privilegedLogins: [],
        codeownersRootLogins: [],
      },
      { editionYear: 2026, generatedAt: '2026-12-05T00:00:00.000Z', permissions: 'unavailable' },
    );
    expect(edition.cards.map((card) => card.serial)).toEqual([
      'NOMI-2026-#0001',
      'NOMI-2026-#0002',
    ]);
    expect(edition.cards.map((card) => card.login)).toEqual(['amy', 'zoe']);
  });
});

describe('github events', () => {
  it('counts merged pulls, submitted reviews, linked commits, and closed issues only', () => {
    const events = eventsFromCollected({
      commits: [
        {
          oid: 'a',
          authoredDate: '2025-01-02T00:00:00.000Z',
          author: { user: { login: 'ada', databaseId: 7, __typename: 'User' } },
        },
        { oid: 'b', authoredDate: '2025-01-03T00:00:00.000Z', author: { user: null } },
        {
          oid: 'a',
          authoredDate: '2025-01-02T00:00:00.000Z',
          author: { user: { login: 'ada', databaseId: 7, __typename: 'User' } },
        },
      ],
      pullRequests: [
        {
          number: 4,
          mergedAt: null,
          author: { login: 'ada', databaseId: 7, __typename: 'User' },
          reviews: { nodes: [] },
        },
        {
          number: 5,
          mergedAt: '2025-02-01T00:00:00.000Z',
          author: { login: 'ada', databaseId: 7, __typename: 'User', name: 'Ada' },
          reviews: {
            nodes: [
              {
                databaseId: 1,
                state: 'APPROVED',
                submittedAt: '2025-02-02T00:00:00.000Z',
                author: { login: 'bea', databaseId: 8, __typename: 'User' },
              },
              {
                databaseId: 2,
                state: 'PENDING',
                submittedAt: null,
                author: { login: 'bea', databaseId: 8, __typename: 'User' },
              },
              {
                databaseId: 3,
                state: 'COMMENTED',
                submittedAt: '2025-02-03T00:00:00.000Z',
                author: { login: 'dependabot[bot]', databaseId: 9, __typename: 'Bot' },
              },
            ],
          },
        },
      ],
      issues: [
        {
          number: 9,
          createdAt: '2025-03-01T00:00:00.000Z',
          stateReason: 'COMPLETED',
          author: { login: 'ada', databaseId: 7, __typename: 'User' },
        },
        {
          number: 10,
          createdAt: '2025-03-02T00:00:00.000Z',
          stateReason: 'NOT_PLANNED',
          author: { login: 'ada', databaseId: 7, __typename: 'User' },
        },
      ],
    });
    const people = aggregateContributions([...events, event({ key: 'commit:a', kind: 'commit' })]);
    const ada = people.find((item) => item.login === 'ada');
    const bea = people.find((item) => item.login === 'bea');
    expect(ada).toMatchObject({ mergedPrs: 1, commits: 1, closedIssues: 1, prReviews: 0 });
    expect(bea).toMatchObject({ prReviews: 1, mergedPrs: 0 });
    expect(people.some((item) => item.login.includes('bot'))).toBe(false);
  });

  it('marks permissions unavailable when the collaborator list is missing', () => {
    expect(
      signalsFromMeta({
        ownerLogin: 'Cookieboty',
        ownerId: 1,
        codeownersText: '* @Cookieboty\n',
        collaborators: null,
      }).privilegedLogins,
    ).toBeNull();
    expect(
      signalsFromMeta({
        ownerLogin: 'Cookieboty',
        ownerId: 1,
        codeownersText: null,
        collaborators: [
          { login: 'Cookieboty', permission: 'ADMIN' },
          { login: 'ada', permission: 'WRITE' },
          { login: 'bo', permission: 'MAINTAIN' },
        ],
      }).privilegedLogins,
    ).toEqual(['Cookieboty', 'bo']);
  });
});

describe('card svg', () => {
  const card = {
    id: 1,
    login: 'example-maint',
    displayName: 'Lin <X>',
    avatarUrl: null,
    role: 'Maintainer' as const,
    rarity: 'core' as const,
    rarityLabel: '核心 · Core',
    mergedPrs: 48,
    commits: 612,
    prReviews: 0,
    closedIssues: 7,
    firstContribution: '2025-05-01T00:00:00.000Z',
    sinceLabel: 'Since May 2025',
    serial: 'NOMI-2026-#0001',
  };

  it('draws every required field including Issues, badges, and barcode across all themes', () => {
    const svg = renderCardSvg(card, { standalone: true });
    expect(svg).toContain('width="750"');
    expect(svg).toContain('height="1050"');
    expect(svg).toContain(CARD_SLOGAN);
    expect(svg).toContain('Lin &lt;X&gt;');
    expect(svg).toContain('@example-maint');
    expect(svg).toContain('MAINTAINER');
    expect(svg).toContain('>48<');
    expect(svg).toContain('>612<');
    expect(svg).toContain('>0<');
    expect(svg).toContain('>7<');
    expect(svg).toContain('>ISSUES<');
    expect(svg).toContain('PROJECT ARCHITECT');
    expect(svg).toContain('CORE BUILDER');
    expect(svg).toContain('SINCE MAY 2025');
    expect(svg).toContain('NOMI-2026-#0001');
    expect(svg).toContain('核心 · Core');
    expect(svg).toContain('SIG //');
    expect(initials('Lin X.', 'example-maint')).toBe('LX');
    expect(initials('Kai', 'example-new')).toBe('K');

    expect(deriveContributorBadges(card)).toEqual(['PROJECT ARCHITECT', 'CORE BUILDER']);
    expect(
      deriveContributorBadges({
        ...card,
        role: 'Contributor',
        mergedPrs: 0,
        commits: 0,
        prReviews: 0,
        closedIssues: 5,
      }),
    ).toEqual(['ISSUE HUNTER']);
    expect(generateBarcodeBars(card).length).toBeGreaterThan(20);

    for (const theme of CARD_THEMES) {
      const themed = renderCardSvg(card, { theme });
      expect(themed).toContain('width="750"');
      expect(themed).toContain(CARD_SLOGAN);
      expect(themed).toContain('#FB9466');
    }
  });

  it('gives Ink a restrained frame and atelier a warm light surface', () => {
    const svg = renderCardSvg(
      {
        ...card,
        rarity: 'ink',
        rarityLabel: '墨迹 · Ink',
        role: 'Contributor',
      },
      { theme: 'atelier' },
    );
    expect(svg).toContain('#FCEFE1');
    expect(svg).toContain('WARM ATELIER');
    expect(svg).toContain('#FB9466');
  });

  it('rejects avatar hosts other than GitHub and rejects svg data URIs', () => {
    const svg = renderCardSvg(card, { avatarHref: 'https://evil.example/a.png' });
    expect(svg).not.toContain('evil.example');
    expect(svg).toContain('>LX<');
    expect(safeAvatarHref('data:image/svg+xml;base64,PHN2Zz4=')).toBeNull();
    expect(safeAvatarHref('data:image/png;base64,iVBORw0KGgo=')).toBe(
      'data:image/png;base64,iVBORw0KGgo=',
    );
    expect(sizedAvatarUrl('https://avatars.githubusercontent.com/u/1?v=4', 64)).toBe(
      'https://avatars.githubusercontent.com/u/1?v=4&s=64',
    );
    expect(sizedAvatarUrl('https://evil.example/a.png', 64)).toBeNull();
  });

  it('sanitizes editions by dropping excluded coding agents and falls back on network error', async () => {
    const fallback: CardEdition = {
      repo: 'nomi-agents/nomi',
      editionYear: 2026,
      generatedAt: '2026-12-05T00:00:00.000Z',
      permissions: 'resolved',
      cards: [
        card,
        { ...card, id: 2, login: 'cursoragent', displayName: 'Cursor Agent' },
        { ...card, id: 3, login: 'claude', displayName: 'Claude' },
      ],
    };
    const sanitized = sanitizeEdition(fallback);
    expect(sanitized?.cards.map((item) => item.login)).toEqual(['example-maint']);

    const remoteFail = await loadEdition({
      remoteUrl: 'https://withnomi.app/edition.json',
      fallback,
      fetchImpl: (async () => {
        throw new Error('offline');
      }) as typeof fetch,
    });
    expect(remoteFail.cards.map((item) => item.login)).toEqual(['example-maint']);

    const remoteOk = await loadEdition({
      remoteUrl: 'https://withnomi.app/edition.json',
      fallback,
      fetchImpl: (async () =>
        new Response(
          JSON.stringify({
            ...fallback,
            editionYear: 2027,
            cards: [{ ...card, id: 4, login: 'ada', displayName: 'Ada' }],
          }),
          { status: 200 },
        )) as typeof fetch,
    });
    expect(sanitizeEdition({ ...fallback, repo: 'Cookieboty/nomi-ai' })?.repo).toBe(
      'nomi-agents/nomi',
    );
    expect(remoteOk.editionYear).toBe(2027);
    expect(remoteOk.cards.map((item) => item.login)).toEqual(['ada']);
  });

  it('keeps the embedded wordmark paths in sync with the brand file for dark and light themes', () => {
    const brand = readFileSync(repoPath('docs/brand/nomi-wordmark.svg'), 'utf8');
    const darkSvg = renderCardSvg(card, { theme: 'cyber' });
    const lightSvg = renderCardSvg(card, { theme: 'atelier' });
    const star = brand.match(/fill="#FB9466"/);
    expect(star).toBeTruthy();
    expect(darkSvg).toContain('M200 30 C203 50');
    expect(darkSvg).toContain('fill="#FCEFE1"');
    expect(darkSvg).toContain('fill="#FB9466"');
    expect(lightSvg).toContain('fill="#33291F"');
    expect(lightSvg).toContain('fill="#FB9466"');
  });
});
