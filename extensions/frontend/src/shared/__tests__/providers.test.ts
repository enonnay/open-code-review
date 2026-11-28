// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

import { PROVIDER_PRESETS as generatedPresets } from '../providers.generated';
import { isPresetProvider, lookupPreset, mergeModelLists, PROVIDER_PRESETS, usesAmbientAuth } from '../providers';
import { buildCustomUpdateSaveEntries, buildOfficialSaveEntries, detectInitialTab, isConfigReady, isValidProviderName } from '../configUtils';
import { OcrConfig } from '../types';

describe('generated provider presets', () => {
  it.each(['my-gateway', 'mimo-v2.6-flash', 'foo.api_key'])('accepts provider name %s', (name) => {
    expect(isValidProviderName(name)).toBe(true);
  });

  it.each(['', ' ', '.a', 'a.', 'a..b', 'a. .b'])('rejects provider name %s', (name) => {
    expect(isValidProviderName(name)).toBe(false);
  });

  it('keeps providers sorted by name with the existing initial provider', () => {
    const names = PROVIDER_PRESETS.map((preset) => preset.name);
    expect(names).toEqual([...names].sort());
    expect(PROVIDER_PRESETS[0].name).toBe('anthropic');
  });

  it.each(generatedPresets)('preserves metadata, model order and the default for $name', (preset) => {
    const found = lookupPreset(`  ${preset.name.toUpperCase()}  `);
    expect(found).toEqual(preset);
    expect(isPresetProvider(`  ${preset.name.toUpperCase()}  `)).toBe(true);
    const userModels = preset.models.length > 0 ? ['user-model', preset.models[0]] : ['user-model'];
    const models = mergeModelLists(found?.models ?? [], userModels);
    expect(models).toEqual([...preset.models, 'user-model']);
    if (preset.models.length > 0) {
      expect(models[0]).toBe(preset.models[0]);
    } else {
      expect(models).toEqual(['user-model']);
    }
  });

  it.each(['bedrock', 'openai-responses'])('uses the built-in configuration path for %s', (name) => {
    const preset = lookupPreset(name);
    expect(preset).toBeDefined();
    const model = preset?.models[0] ?? '';
    const config: OcrConfig = {
      provider: name,
      model,
      providers: { [name]: { apiKey: 'saved' } },
      customProviders: {},
      llm: { url: '', authToken: '', model: '', useAnthropic: false },
      language: 'English',
    };
    expect(detectInitialTab(config)).toBe('official');
    expect(isConfigReady(config)).toBe(true);
    expect(buildOfficialSaveEntries(name, model, '', false)).toEqual([
      { key: 'provider', value: name },
      { key: `providers.${name}.model`, value: model },
    ]);
    expect(buildOfficialSaveEntries(name, 'edited', 'saved', true, config)).toEqual([
      { key: `providers.${name}.model`, value: 'edited' },
    ]);
    expect(buildOfficialSaveEntries(name, model + ' ', 'updated', true, config)).toEqual([
      { key: `providers.${name}.api_key`, value: 'updated' },
    ]);
    const missingEntry = { ...config, providers: {} };
    expect(isConfigReady(missingEntry)).toBe(false);
    expect(buildOfficialSaveEntries(name, model, '', false, missingEntry)).toEqual([{ key: 'provider', value: name }]);
  });

  it('preserves the Bedrock authentication and Responses protocol metadata', () => {
    expect(lookupPreset('bedrock')).toMatchObject({
      protocol: 'anthropic-bedrock', ambientAuth: true, envVar: '', baseUrl: '',
    });
    expect(lookupPreset('openai-responses')?.protocol).toBe('openai-responses');
    expect(lookupPreset('anthropic')?.authHeader).toBe('x-api-key');
  });

  it('tests the complete dotted provider form and saves only its edited model', () => {
    const entry = { model: 'gpt-x ', protocol: ' openai ', url: 'https://example.com' };
    const name = 'team.local';
    const config: OcrConfig = {
      provider: name, providers: {}, customProviders: { [name]: entry },
      llm: { url: '', model: '', authToken: '', useAnthropic: false }, language: 'English',
    };
    const form = { ...entry, name, model: 'gpt-x', models: '', apiKey: '', apiKeyChanged: false, authHeader: '' };
    expect(buildCustomUpdateSaveEntries(form)).toEqual([
      { key: 'custom_providers.team.local.protocol', value: ' openai ' },
      { key: 'custom_providers.team.local.url', value: entry.url },
      { key: 'custom_providers.team.local.model', value: 'gpt-x' },
      { key: 'provider', value: name },
    ]);
    expect(buildCustomUpdateSaveEntries(form, config)).toEqual([
      { key: 'custom_providers.team.local.model', value: 'gpt-x' },
    ]);
  });

  it('derives ambient authentication from the effective protocol', () => {
    const bedrock = lookupPreset('bedrock');
    const openai = lookupPreset('openai');
    expect(bedrock).toBeDefined();
    expect(openai).toBeDefined();
    expect(usesAmbientAuth(bedrock!)).toBe(true);
    expect(usesAmbientAuth(bedrock!, 'openai')).toBe(false);
    expect(usesAmbientAuth(openai!, 'anthropic-bedrock')).toBe(true);
    expect(usesAmbientAuth(openai!, ' OPENAI ')).toBe(false);
  });

  it('keeps unknown providers outside the built-in preset path', () => {
    expect(lookupPreset('my-custom-provider')).toBeUndefined();
    expect(isPresetProvider('my-custom-provider')).toBe(false);
  });
});
