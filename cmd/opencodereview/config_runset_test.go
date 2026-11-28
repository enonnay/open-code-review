// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func supportsBatchConfig(t *testing.T, dir string, creating bool) bool {
	t.Helper()
	probe, err := os.CreateTemp(dir, "batch-capability-*")
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	err = probeBatchVolume(probe, creating)
	if errors.Is(err, errors.ErrUnsupported) {
		return false
	}
	if err != nil {
		t.Fatalf("probe batch support in %s: %v", dir, err)
	}
	return true
}

func TestConfigSetHardLinkAndConcurrentEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	alias := filepath.Join(dir, "alias.json")
	if err := os.WriteFile(path, []byte(`{"model":"before"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	change := func(cfg *Config) error { cfg.Model = "after"; return nil }
	if err := editConfigSet(t.Context(), path, true, change); err == nil || !strings.Contains(err.Error(), "one key/value pair") {
		t.Fatalf("hard-linked batch error = %v", err)
	}
	if err := editConfigSet(t.Context(), path, false, change); err != nil {
		t.Fatal(err)
	}
	if cfg, err := loadOrCreateConfig(alias); err != nil || cfg.Model != "after" {
		t.Fatalf("single-field update through hard link = %v, %v", cfg, err)
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if !supportsBatchConfig(t, dir, false) {
		return // The single-field fallback was verified above.
	}
	// A legacy writer can change the same inode without acquiring the sidecar.
	legacy := []byte(`{"model":"newer-external-value"}`)
	err := editConfigSet(t.Context(), path, true, func(cfg *Config) error {
		cfg.Model = "stale"
		return os.WriteFile(path, legacy, 0o600)
	})
	if !errors.Is(err, errConfigChanged) {
		t.Fatalf("concurrent change error = %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(legacy) {
		t.Fatalf("legacy update lost: %q, %v", data, err)
	}
}

// TestRunConfigSetPersists drives runConfigSet end-to-end (HOME points at a temp
// dir) covering the success path and the API-key masking branch.
func TestRunConfigSetPersists(t *testing.T) {
	setTestHome(t, t.TempDir())

	t.Run("plain value success", func(t *testing.T) {
		out := captureStdout(t, func() {
			if err := runConfigSet("language", "zh"); err != nil {
				t.Fatalf("runConfigSet: %v", err)
			}
		})
		if !strings.Contains(out, "Set language = zh") {
			t.Errorf("stdout = %q, want confirmation", out)
		}
		configPath, err := defaultConfigPath()
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := loadOrCreateConfig(configPath)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if cfg.Language != "zh" {
			t.Errorf("language = %q, want zh", cfg.Language)
		}
	})

	t.Run("api key value is masked in output", func(t *testing.T) {
		out := captureStdout(t, func() {
			if err := runConfigSet("providers.openai.api_key", "sk-supersecretvalue"); err != nil {
				t.Fatalf("runConfigSet: %v", err)
			}
		})
		if strings.Contains(out, "sk-supersecretvalue") {
			t.Errorf("stdout leaks the raw API key: %q", out)
		}
		if !strings.Contains(out, "Set providers.openai.api_key") {
			t.Errorf("stdout = %q, want confirmation line", out)
		}
	})

	t.Run("invalid key returns error", func(t *testing.T) {
		if err := runConfigSet("no_such_key", "x"); err == nil {
			t.Error("expected error for unknown config key")
		}
	})
}

func TestConfigSetMultiplePairs(t *testing.T) {
	dir := t.TempDir()
	setTestHome(t, dir)
	args := []string{"--", "llm.retry_codes", "429,403",
		"providers.openai.api_key", "-synthetic-secret", "provider", "local", "model", "-local-model"}
	rootCmd.SetArgs(append([]string{"config", "set"}, args...))
	t.Cleanup(func() { rootCmd.SetArgs(nil) })
	var stdout string
	var err error
	stderr := captureConfigStderr(t, func() {
		stdout = captureStdout(t, func() { err = rootCmd.Execute() })
	})
	if !supportsBatchConfig(t, dir, true) {
		if !batchLayoutOnly(err) || stdout != "" || stderr != "" {
			t.Fatalf("batch on unsupported volume: %v, stdout=%q stderr=%q", err, stdout, stderr)
		}
		path := filepath.Join(dir, ".opencodereview", "config.json")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("refused batch created a profile: %v", err)
		}
		if err := runConfigSet("language", "zh"); err != nil {
			t.Fatalf("single-field fallback: %v", err)
		}
		if cfg, err := loadOrCreateConfig(path); err != nil || cfg.Language != "zh" {
			t.Fatalf("single-field value was not saved: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	want := "Set llm.retry_codes = 429,403\nSet providers.openai.api_key = " +
		maskKey("-synthetic-secret") + "\nSet provider = local\nSet model = -local-model\n"
	if stdout != want || strings.Contains(stdout, "-synthetic-secret") {
		t.Errorf("unexpected confirmations: %q", stdout)
	}
	if !strings.Contains(stderr, "429") || !strings.Contains(stderr, `provider "local" is active`) {
		t.Errorf("missing warning for the final provider: %q", stderr)
	}
	path, err := defaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := loadOrCreateConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "local" || cfg.CustomProviders["local"].Model != "-local-model" ||
		cfg.Providers["openai"].APIKey != "-synthetic-secret" {
		t.Error("saved config does not reflect the pairs in order")
	}
}

func TestConfigSetInvalidBatchPreservesConfig(t *testing.T) {
	for name, initial := range map[string]string{"missing": "", "existing": "{ \"language\": \"zh\" }\n"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			setTestHome(t, dir)
			path, err := defaultConfigPath()
			if err != nil {
				t.Fatal(err)
			}
			if initial != "" {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var stdout string
			stderr := captureConfigStderr(t, func() {
				stdout = captureStdout(t, func() {
					err = runConfigSet("llm.auth_token", "private-test-token", "llm.retry_codes", "429,403", "max_tokens", "zero")
				})
			})
			if err == nil {
				t.Fatal("invalid batch succeeded")
			}
			// On an existing profile a filesystem can refuse the lock before validation.
			refusedLayout := initial != "" && batchLayoutOnly(err) && !supportsBatchConfig(t, dir, false)
			if !refusedLayout && !strings.Contains(err.Error(), "must be a positive integer") ||
				strings.Contains(err.Error(), "private-test-token") || stdout != "" || stderr != "" {
				t.Fatalf("failed batch: err=%v stdout=%q stderr=%q", err, stdout, stderr)
			}
			got, err := os.ReadFile(path)
			if initial == "" && !os.IsNotExist(err) || initial != "" && (err != nil || string(got) != initial) {
				t.Fatalf("config changed: got %q, err %v", got, err)
			}
		})
	}
}

// TestRunConfigUnsetPaths drives runConfigUnset across its dispatch branches.
func TestRunConfigUnsetPaths(t *testing.T) {
	t.Run("unset active provider clears provider and model", func(t *testing.T) {
		setTestHome(t, t.TempDir())
		configPath, err := defaultConfigPath()
		if err != nil {
			t.Fatal(err)
		}
		if err := saveConfig(configPath, &Config{Provider: "openai", Model: "gpt-4"}); err != nil {
			t.Fatalf("save: %v", err)
		}
		out := captureStdout(t, func() {
			if err := runConfigUnset("provider"); err != nil {
				t.Fatalf("runConfigUnset: %v", err)
			}
		})
		if !strings.Contains(out, "Cleared active provider") {
			t.Errorf("stdout = %q", out)
		}
		cfg, err := loadOrCreateConfig(configPath)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if cfg.Provider != "" || cfg.Model != "" {
			t.Errorf("provider/model not cleared: %q/%q", cfg.Provider, cfg.Model)
		}
	})

	t.Run("unset custom provider", func(t *testing.T) {
		setTestHome(t, t.TempDir())
		configPath, err := defaultConfigPath()
		if err != nil {
			t.Fatal(err)
		}
		cfg := &Config{
			CustomProviders: map[string]ProviderEntry{
				"cp": {URL: "https://x.example", Protocol: "openai"},
			},
		}
		if err := saveConfig(configPath, cfg); err != nil {
			t.Fatalf("save: %v", err)
		}
		out := captureStdout(t, func() {
			if err := runConfigUnset("custom_providers.cp"); err != nil {
				t.Fatalf("runConfigUnset: %v", err)
			}
		})
		if !strings.Contains(out, "Deleted custom provider") {
			t.Errorf("stdout = %q", out)
		}
	})

	t.Run("unset mcp server", func(t *testing.T) {
		setTestHome(t, t.TempDir())
		configPath, err := defaultConfigPath()
		if err != nil {
			t.Fatal(err)
		}
		cfg := &Config{
			MCPServers: map[string]MCPServerConfig{
				"srv": {Type: "stdio", Command: "echo"},
			},
		}
		if err := saveConfig(configPath, cfg); err != nil {
			t.Fatalf("save: %v", err)
		}
		out := captureStdout(t, func() {
			if err := runConfigUnset("mcp_servers.srv"); err != nil {
				t.Fatalf("runConfigUnset: %v", err)
			}
		})
		if !strings.Contains(out, "srv") {
			t.Errorf("stdout = %q", out)
		}
	})

	t.Run("malformed key returns error", func(t *testing.T) {
		setTestHome(t, t.TempDir())
		if err := runConfigUnset("custom_providers"); err == nil {
			t.Error("expected error for key without a name segment")
		}
	})

	t.Run("unknown prefix returns error", func(t *testing.T) {
		setTestHome(t, t.TempDir())
		if err := runConfigUnset("bogus.name"); err == nil {
			t.Error("expected error for unknown unset prefix")
		}
	})
}
