// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package xray

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const testConfig = `{
  "log": {"loglevel": "error"},
  "inbounds": [
    {"protocol": "dokodemo-door", "tag": "api"},
    {
      "protocol": "trojan",
      "tag": "inbound",
      "settings": {"clients": [{"email": "existing", "password": "secret", "level": 0}]}
    }
  ]
}`

func writeTestConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(testConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// clientsOnDisk reads the client list of the Trojan inbound straight from the file.
func clientsOnDisk(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Log      map[string]string `json:"log"`
		Inbounds []struct {
			Protocol string `json:"protocol"`
			Settings struct {
				Clients []Client `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if config.Log["loglevel"] != "error" {
		t.Fatalf("the rest of the config changed: log = %v", config.Log)
	}
	passwords := make(map[string]string)
	for _, inbound := range config.Inbounds {
		if inbound.Protocol != trojanProtocol {
			continue
		}
		for _, client := range inbound.Settings.Clients {
			passwords[client.ID] = client.Password
		}
	}
	return passwords
}

func TestClientFileAddAndRemove(t *testing.T) {
	path := writeTestConfig(t)
	file, err := OpenClientFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := file.Add(Client{ID: "new", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	if got := clientsOnDisk(t, path); got["new"] != "pw" || got["existing"] != "secret" {
		t.Fatalf("after Add the file holds %v", got)
	}

	removed, err := file.Remove("existing")
	if err != nil {
		t.Fatal(err)
	}
	if removed.Password != "secret" {
		t.Fatalf("Remove returned %+v", removed)
	}
	if got := clientsOnDisk(t, path); len(got) != 1 || got["new"] != "pw" {
		t.Fatalf("after Remove the file holds %v", got)
	}
}

func TestClientFileSurvivesReopen(t *testing.T) {
	path := writeTestConfig(t)
	file, err := OpenClientFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Add(Client{ID: "new", Password: "pw"}); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenClientFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Add(Client{ID: "new", Password: "other"}); !errors.Is(err, ErrClientExists) {
		t.Fatalf("Add of a stored client: got %v, want ErrClientExists", err)
	}
}

func TestClientFileErrors(t *testing.T) {
	path := writeTestConfig(t)
	file, err := OpenClientFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := file.Add(Client{ID: "existing"}); !errors.Is(err, ErrClientExists) {
		t.Errorf("Add of a duplicate: got %v, want ErrClientExists", err)
	}
	if _, err := file.Remove("unknown"); !errors.Is(err, ErrClientNotFound) {
		t.Errorf("Remove of an unknown client: got %v, want ErrClientNotFound", err)
	}
}

func TestClientFileKeepsPermissions(t *testing.T) {
	path := writeTestConfig(t)
	file, err := OpenClientFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Add(Client{ID: "new", Password: "pw"}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode is %o, want 600", info.Mode().Perm())
	}
}

func TestClientFileFailedSaveLeavesListUnchanged(t *testing.T) {
	path := writeTestConfig(t)
	file, err := OpenClientFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if err := file.Add(Client{ID: "new"}); err == nil {
		t.Fatal("Add without a config file succeeded")
	}
	if err := os.WriteFile(path, []byte(testConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := file.Add(Client{ID: "new"}); err != nil {
		t.Fatalf("Add after the failed one: %v", err)
	}
}

func TestOpenClientFileWithoutFile(t *testing.T) {
	if _, err := OpenClientFile(filepath.Join(t.TempDir(), "missing.json")); err != nil {
		t.Fatalf("a missing file must give an empty list, got %v", err)
	}
}

// A node may carry more inbounds than the Trojan one. Saving the client list must leave them
// as they are, settings included.
func TestClientFileKeepsOtherInbounds(t *testing.T) {
	other := map[string]any{
		"protocol": "vless",
		"tag":      "other",
		"settings": map[string]any{"clients": []any{map[string]any{"id": "other-id"}}, "decryption": "none"},
		"streamSettings": map[string]any{
			"network":         "xhttp",
			"security":        "reality",
			"xhttpSettings":   map[string]any{"path": "/placeholder"},
			"realitySettings": map[string]any{"target": "placeholder.example:443"},
		},
	}
	config := map[string]any{
		"inbounds": []any{
			other,
			map[string]any{"protocol": "trojan", "tag": "inbound", "settings": map[string]any{"clients": []any{}}},
		},
	}
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	file, err := OpenClientFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Add(Client{ID: "new", Password: "pw"}); err != nil {
		t.Fatal(err)
	}

	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Inbounds []map[string]any `json:"inbounds"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(other)
	got, _ := json.Marshal(saved.Inbounds[0])
	if string(got) != string(want) {
		t.Fatalf("the other inbound changed:\n got %s\nwant %s", got, want)
	}
}
