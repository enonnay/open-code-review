// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, unlinkSync, writeFileSync } from 'fs';
import { tmpdir } from 'os';
import { dirname, join } from 'path';
import * as vscode from 'vscode';
import { ConfigEntry } from '@shared/configUtils';
import { resolveLocale, t } from '@shared/i18n';
import { OcrConfig } from '@shared/types';
import { CliService } from './CliService';
import { cachedShellEnv, getShellEnv, loadShellEnv } from './shellEnv';
import { applyConfigEntries, RawConfig } from './configDraft';
import { parseConfig } from './configParse';

export class ConfigService {
  constructor(private cli: CliService) {}

  private configPath(env: NodeJS.ProcessEnv = getShellEnv()): string {
    const home = process.platform === 'win32' ? env.USERPROFILE : env.HOME;
    if (!home) throw new Error(t(resolveLocale(vscode.env.language), 'ext.config.noProfileHome'));
    return join(home, '.opencodereview', 'config.json');
  }

  async readForPanel(): Promise<OcrConfig | null> {
    return this.readFile(this.configPath(await loadShellEnv()));
  }

  read(): OcrConfig | null {
    const env = cachedShellEnv();
    if (!(process.platform === 'win32' ? env.USERPROFILE : env.HOME)) return null;
    try {
      return this.readFile(this.configPath(env));
    } catch {
      return null;
    }
  }

  private readFile(p: string): OcrConfig | null {
    const text = this.readText(p);
    if (text === null) return null;
    return parseConfig(text.trim() ? text : '{}');
  }

  private readText(path: string): string | null {
    try {
      return readFileSync(path, 'utf8');
    } catch (e) {
      if ((e as NodeJS.ErrnoException).code === 'ENOENT') return null;
      throw e;
    }
  }

  private readRaw(): RawConfig {
    const p = this.configPath();
    if (!existsSync(p)) return {};
    try {
      return JSON.parse(readFileSync(p, 'utf8')) as RawConfig;
    } catch {
      return {};
    }
  }

  private writeRaw(raw: RawConfig): OcrConfig | null {
    const p = this.configPath();
    const hasContent = Boolean(
      raw.provider
      || raw.model
      || (raw.providers && Object.keys(raw.providers).length > 0)
      || (raw.custom_providers && Object.keys(raw.custom_providers).length > 0)
      || (raw.llm && Object.keys(raw.llm).length > 0),
    );
    if (!hasContent) {
      if (existsSync(p)) unlinkSync(p);
      return null;
    }
    const dir = dirname(p);
    if (!existsSync(dir)) mkdirSync(dir, { recursive: true, mode: 0o755 });
    writeFileSync(p, JSON.stringify(raw, null, 2), { encoding: 'utf8', mode: 0o600 });
    return this.read();
  }

  deleteCustomProvider(name: string): OcrConfig | null {
    const raw = this.readRaw();
    if (!raw.custom_providers?.[name]) return this.read();
    delete raw.custom_providers[name];
    if (Object.keys(raw.custom_providers).length === 0) {
      delete raw.custom_providers;
    }
    if (raw.provider === name) {
      delete raw.provider;
      delete raw.model;
    }
    return this.writeRaw(raw);
  }

  /** Run ocr llm test with an isolated temporary HOME without modifying ~/.opencodereview/config.json. */
  async testWithEntries(entries: ConfigEntry[]): Promise<{ ok: boolean; message?: string }> {
    const draft = applyConfigEntries(this.readRaw(), entries);
    const testHome = mkdtempSync(join(tmpdir(), 'ocr-test-home-'));
    const configDir = join(testHome, '.opencodereview');
    const configPath = join(configDir, 'config.json');
    mkdirSync(configDir, { recursive: true, mode: 0o700 });
    writeFileSync(configPath, JSON.stringify(draft, null, 2), { encoding: 'utf8', mode: 0o600 });
    try {
      return await this.cli.testConnection({ home: testHome });
    } finally {
      if (existsSync(testHome)) rmSync(testHome, { recursive: true, force: true });
    }
  }

  async set(key: string, value: string): Promise<OcrConfig | null> {
    return this.setMany([{ key, value }]);
  }

  async setMany(entries: ConfigEntry[]): Promise<OcrConfig | null> {
    if (!entries.length) return this.read();
    const args = ['config', 'set', '--', ...entries.flatMap(({ key, value }) => [key, value])];
    try {
      await this.cli.runRaw(args, process.cwd(), () => {});
    } catch (error) {
      const oldArity = /^(?:"ocr config set" requires exactly 2 argument\(s\)(?: \(<key> <value>\))?|accepts 2 arg\(s\), received \d+)$/;
      if (entries.length > 1 && error instanceof Error && oldArity.test(error.message)) {
        throw new Error(t(resolveLocale(vscode.env.language), 'ext.config.upgradeCli')
          .replace('{command}', 'npm install -g @alibaba-group/open-code-review'));
      }
      throw error;
    }
    return this.read();
  }
}
