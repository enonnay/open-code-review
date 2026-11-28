// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'fs';
import { homedir, tmpdir } from 'os';
import { join } from 'path';
import { CliService } from '../CliService';
import { ConfigService } from '../ConfigService';

jest.mock('os', () => ({ ...jest.requireActual('os'), homedir: jest.fn() }));

it('rejects a connection test when the saved endpoint or credentials changed', async () => {
  const home = mkdtempSync(join(tmpdir(), 'ocr-test-revision-'));
  jest.mocked(homedir).mockReturnValue(home);
  try {
    const cli = new CliService();
    const service = new ConfigService(cli);
    const test = jest.spyOn(cli, 'testConnection').mockResolvedValue({ ok: true });
    const dir = join(home, '.opencodereview');
    mkdirSync(dir);
    const path = join(dir, 'config.json');
    writeFileSync(path, '{"llm":{"url":"https://old.invalid","auth_token":"old"}}');
    const shown = service.read()!;
    writeFileSync(path, '{"llm":{"url":"https://new.invalid","auth_token":"new"}}');

    const result = await service.testWithEntries([{ key: 'llm.model', value: 'edited' }], shown.revision!);

    expect(result.ok).toBe(false);
    expect(test).not.toHaveBeenCalled();
  } finally {
    rmSync(home, { recursive: true, force: true });
  }
});
