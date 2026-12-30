import { describe, expect, it } from 'vitest';

import { appContract, LOCAL_ONLY_EVENT_PREFIXES } from '../src/app';

describe('appContract · remotePolicy', () => {
  it('all procedures carry an explicit remotePolicy', () => {
    for (const [name, def] of Object.entries(appContract.procedures)) {
      expect(['local-only', 'host-routable', 'remote-denied'], name).toContain(def.remotePolicy);
      if (def.remotePolicy === 'host-routable') {
        expect(def.remoteScope, name).toBeTruthy();
      } else {
        expect(def.remoteScope, name).toBeUndefined();
      }
    }
  });

  it('keeps local-only controls local and blocks dangerous/native procedures remotely', () => {
    const procs = appContract.procedures as Record<
      string,
      { remotePolicy?: string; remoteScope?: string }
    >;
    expect(procs['remotePeers.state']?.remotePolicy).toBe('local-only');
    expect(procs['remotePeers.setActiveHost']?.remotePolicy).toBe('local-only');
    expect(procs['theme.set']?.remotePolicy).toBe('local-only');
    expect(procs['mobileCp.setAllowPhone']?.remotePolicy).toBe('local-only');
    expect(procs['window.platform']?.remotePolicy).toBe('local-only');

    expect(procs['harness.pickDir']?.remotePolicy).toBe('remote-denied');
    expect(procs['harness.pickDirs']?.remotePolicy).toBe('remote-denied');
    expect(procs['gateway.resetToken']?.remotePolicy).toBe('remote-denied');
    expect(procs['gateway.confirmPrivateHost']?.remotePolicy).toBe('remote-denied');
    expect(procs['desktop.state']?.remotePolicy).toBe('remote-denied');
    expect(procs['diagnostics.get']?.remotePolicy).toBe('remote-denied');
    let deniedChecked = 0;
    for (const [name, def] of Object.entries(procs)) {
      if (
        name.startsWith('browserWindow.') ||
        name.startsWith('desktop.') ||
        name.startsWith('diagnostics.') ||
        name.startsWith('screen.')
      ) {
        deniedChecked++;
        expect(def.remotePolicy, name).toBe('remote-denied');
      }
    }
    expect(deniedChecked).toBeGreaterThan(10);

    expect(procs['conversations.state']?.remotePolicy).toBe('host-routable');
    expect(procs['conversations.state']?.remoteScope).toBe('control');
    expect(procs['sideTerminal.open']?.remotePolicy).toBe('host-routable');
    expect(procs['sideTerminal.open']?.remoteScope).toBe('terminal');
    expect(procs['gateway.upsertProvider']?.remoteScope).toBe('providers.write');
    expect(procs['harness.workspaceRead']?.remoteScope).toBe('workspace.read');
    expect(LOCAL_ONLY_EVENT_PREFIXES).toContain('remotePeers.');
    expect(LOCAL_ONLY_EVENT_PREFIXES).toContain('mobileCp.');
  });
});
