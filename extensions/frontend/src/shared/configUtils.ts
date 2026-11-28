// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

import { isPresetProvider, lookupPreset } from './providers';
import { OcrConfig } from './types';

export type ProviderTab = 'official' | 'custom';

export type ConfigPanelFocus = {
  step?: 1 | 2;
  tab?: ProviderTab;
  customView?: 'list' | 'form';
  customSelection?: string;
};

export interface ConfigEntry {
  key: string;
  value: string;
}

export function isValidProviderName(name: string): boolean {
  return name.split('.').every((segment) => segment.trim() !== '');
}

export function detectInitialTab(config: OcrConfig | null): ProviderTab {
  if (!config) return 'official';
  if (config.provider) {
    return isPresetProvider(config.provider) ? 'official' : 'custom';
  }
  return 'official';
}

export type ActiveProviderKind = 'official' | 'custom' | 'legacy';

export interface ActiveProviderSummary {
  kind: ActiveProviderKind;
  name: string;
  displayName: string;
  model: string;
  detail?: string;
}

/** Describes the provider currently active in config.json (not the form draft). */
export function describeActiveProvider(config: OcrConfig | null): ActiveProviderSummary | null {
  if (!config) return null;

  if (config.provider) {
    const preset = lookupPreset(config.provider);
    const model = savedProviderModel(config, config.provider);
    if (!model) return null;
    if (preset) {
      return {
        kind: 'official',
        name: config.provider,
        displayName: preset.displayName,
        model,
      };
    }
    const entry = config.customProviders[config.provider];
    if (!entry) return null;
    return {
      kind: 'custom',
      name: config.provider,
      displayName: config.provider,
      model,
      detail: entry.url,
    };
  }

  if (config.llm.url && config.llm.model && config.llm.authToken) {
    return {
      kind: 'legacy',
      name: 'legacy',
      displayName: 'Legacy LLM endpoint',
      model: config.llm.model,
      detail: config.llm.url,
    };
  }

  return null;
}

/** Checks whether the config is sufficient to start a review (aligned with resolver requirements; an official provider may rely solely on the API key from the environment). */
export function isConfigReady(config: OcrConfig | null): boolean {
  if (!config) return false;

  if (config.provider) {
    const preset = lookupPreset(config.provider);
    const entry = preset
      ? config.providers[config.provider]
      : config.customProviders[config.provider];
    if (!entry || !savedProviderModel(config, config.provider)) return false;
    if (preset) return true;
    return Boolean(entry?.url && entry.protocol && entry.apiKey);
  }

  return Boolean(config.llm.url && config.llm.model && config.llm.authToken);
}

export function savedProviderModel(config: OcrConfig | null | undefined, name: string): string {
  const entry = lookupPreset(name) ? config?.providers[name] : config?.customProviders[name];
  return entry?.model || (config?.provider === name && config.model) || '';
}

function addFormField(entries: ConfigEntry[], key: string, input: string, stored: string | undefined) {
  const value = input.trim();
  if (input !== stored && value !== stored) entries.push({ key, value });
}

export function buildOfficialSaveEntries(
  providerName: string,
  model: string,
  apiKey: string,
  apiKeyChanged: boolean,
  saved?: OcrConfig | null,
): ConfigEntry[] {
  const entries: ConfigEntry[] = [];
  if (providerName !== saved?.provider) entries.push({ key: 'provider', value: providerName });
  addFormField(entries, `providers.${providerName}.model`, model, savedProviderModel(saved, providerName));
  if (apiKeyChanged && apiKey.trim() && apiKey.trim() !== saved?.providers[providerName]?.apiKey) {
    entries.push({ key: `providers.${providerName}.api_key`, value: apiKey.trim() });
  }
  // Selecting a preset creates its entry, which the CLI needs even with an environment key.
  if (!entries.length && !saved?.providers[providerName]) entries.push({ key: 'provider', value: providerName });
  return entries;
}

export function buildCustomCreateSaveEntries(params: {
  name: string;
  protocol: string;
  url: string;
  model: string;
  models: string;
  apiKey: string;
  authHeader: string;
}): ConfigEntry[] {
  const entries: ConfigEntry[] = [
    { key: 'provider', value: params.name.trim() },
    { key: `custom_providers.${params.name}.protocol`, value: params.protocol },
    { key: `custom_providers.${params.name}.url`, value: params.url.trim() },
    { key: `custom_providers.${params.name}.model`, value: params.model.trim() },
    { key: `custom_providers.${params.name}.api_key`, value: params.apiKey.trim() },
  ];
  const models = params.models.trim();
  if (models) {
    entries.splice(4, 0, { key: `custom_providers.${params.name}.models`, value: models });
  }
  if (params.authHeader.trim()) {
    entries.push({ key: `custom_providers.${params.name}.auth_header`, value: params.authHeader.trim() });
  }
  return entries;
}

export function buildCustomUpdateSaveEntries(params: {
  name: string;
  protocol: string;
  url: string;
  model: string;
  models: string;
  apiKey: string;
  apiKeyChanged: boolean;
  authHeader: string;
}, saved?: OcrConfig | null): ConfigEntry[] {
  const previous = saved?.customProviders[params.name];
  const prefix = `custom_providers.${params.name}.`;
  const entries: ConfigEntry[] = [];
  for (const field of ['protocol', 'url', 'model'] as const) {
    const original = field === 'model' ? savedProviderModel(saved, params.name) : previous?.[field];
    if (!saved && field === 'protocol') {
      entries.push({ key: prefix + field, value: params.protocol });
    } else {
      addFormField(entries, prefix + field, params[field], original);
    }
  }
  if (params.models.trim()) {
    addFormField(entries, prefix + 'models', params.models, previous?.models?.join(', '));
  }
  if (params.name !== saved?.provider) entries.push({ key: 'provider', value: params.name });
  if (params.apiKeyChanged && params.apiKey.trim() && params.apiKey.trim() !== previous?.apiKey) {
    entries.push({ key: prefix + 'api_key', value: params.apiKey.trim() });
  }
  if (params.authHeader.trim()) {
    addFormField(entries, prefix + 'auth_header', params.authHeader, previous?.authHeader);
  }
  return entries;
}

export function listCustomProviderNames(config: OcrConfig | null): string[] {
  return Object.keys(config?.customProviders ?? {}).sort();
}
