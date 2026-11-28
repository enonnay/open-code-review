// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

import { env } from 'vscode';
import { CliService } from '../CliService';
import { ConfigService } from '../ConfigService';

describe('ConfigService.setMany', () => {
  const cli = new CliService();
  const service = new ConfigService(cli);
  const run = jest.spyOn(cli, 'runRaw');
  jest.spyOn(service, 'read').mockReturnValue(null);
  const batch = [{ key: 'provider', value: 'custom' }, { key: 'custom_providers.custom.api_key', value: '--private-value' }];

  beforeEach(() => { run.mockReset().mockResolvedValue(''); });

  it('submits the ordered batch in one CLI invocation', async () => {
    await service.setMany(batch);
    expect(run.mock.calls.map(([args]) => args)).toEqual([
      ['config', 'set', '--', 'provider', 'custom', 'custom_providers.custom.api_key', '--private-value'],
    ]);
  });

  it('skips an empty batch and passes a single flag-like value literally', async () => {
    await service.setMany([]);
    await service.set('model', '--help');
    expect(run.mock.calls.map(([args]) => args)).toEqual([['config', 'set', '--', 'model', '--help']]);
  });

  it.each([
    ['en', '"ocr config set" requires exactly 2 argument(s) (<key> <value>)', /^Update the ocr CLI with npm install -g /],
    ['zh-CN', 'accepts 2 arg(s), received 4', /^[\u4e00-\u9fff]+ npm install -g /],
  ] as const)('asks for a CLI update in %s on legacy arity errors', async (language, message, expected) => {
    const locale = jest.replaceProperty(env, 'language', language);
    try {
      run.mockRejectedValue(new Error(message));
      await expect(service.setMany(batch)).rejects.toThrow(expected);
      expect(run).toHaveBeenCalledTimes(1);
    } finally {
      locale.restore();
    }
  });

  it('preserves the CLI validation error', async () => {
    const error = new Error('invalid URL for custom_providers.custom.url');
    run.mockRejectedValue(error);
    await expect(service.setMany(batch)).rejects.toBe(error);
  });
});
