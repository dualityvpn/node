// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package xray

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

const trojanProtocol = "trojan"

var (
	// ErrClientExists is returned when a client with the same id is already in the file.
	ErrClientExists = errors.New("client already exists")
	// ErrClientNotFound is returned when the file has no client with the given id.
	ErrClientNotFound = errors.New("client not found")
)

// Client is one entry of the client list of the Trojan inbound. Xray calls the identifier
// "email"; the backend puts a random UUID there.
type Client struct {
	ID       string `json:"email"`
	Password string `json:"password"`
	Level    int    `json:"level"`
}

// ClientFile keeps the client list of the Trojan inbound in the Xray configuration file, so
// that the users added through the API are still there after Xray restarts.
type ClientFile struct {
	path string

	mu      sync.Mutex
	clients map[string]Client
}

// OpenClientFile loads the client list from the Xray configuration file at path. A missing
// file gives an empty list.
func OpenClientFile(path string) (*ClientFile, error) {
	file := &ClientFile{path: path, clients: make(map[string]Client)}

	config, err := file.readConfig()
	if errors.Is(err, fs.ErrNotExist) {
		return file, nil
	}
	if err != nil {
		return nil, err
	}

	inbound, err := trojanInbound(config)
	if err != nil {
		return nil, err
	}
	settings, _ := inbound["settings"].(map[string]any)
	entries, _ := settings["clients"].([]any)
	for _, entry := range entries {
		fields, _ := entry.(map[string]any)
		id, _ := fields["email"].(string)
		password, _ := fields["password"].(string)
		level, _ := fields["level"].(float64)
		file.clients[id] = Client{ID: id, Password: password, Level: int(level)}
	}

	return file, nil
}

// Add stores a new client. It returns ErrClientExists if the id is taken.
func (f *ClientFile) Add(client Client) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, exists := f.clients[client.ID]; exists {
		return ErrClientExists
	}

	f.clients[client.ID] = client
	if err := f.save(); err != nil {
		delete(f.clients, client.ID)
		return err
	}
	return nil
}

// Remove deletes a client and returns it. It returns ErrClientNotFound if there is none with
// this id.
func (f *ClientFile) Remove(id string) (Client, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	client, exists := f.clients[id]
	if !exists {
		return Client{}, ErrClientNotFound
	}

	delete(f.clients, id)
	if err := f.save(); err != nil {
		f.clients[id] = client
		return Client{}, err
	}
	return client, nil
}

// save writes the client list into the Trojan inbound of the configuration file and leaves
// the rest of the file as it is. The caller holds f.mu.
func (f *ClientFile) save() error {
	config, err := f.readConfig()
	if err != nil {
		return err
	}

	inbound, err := trojanInbound(config)
	if err != nil {
		return err
	}
	settings, ok := inbound["settings"].(map[string]any)
	if !ok {
		return fmt.Errorf("xray config %s: the trojan inbound has no settings", f.path)
	}

	clients := make([]Client, 0, len(f.clients))
	for _, client := range f.clients {
		clients = append(clients, client)
	}
	settings["clients"] = clients

	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("encode xray config: %w", err)
	}
	return replaceFile(f.path, data)
}

func (f *ClientFile) readConfig() (map[string]any, error) {
	data, err := os.ReadFile(f.path)
	if err != nil {
		return nil, fmt.Errorf("read xray config: %w", err)
	}

	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("parse xray config %s: %w", f.path, err)
	}
	return config, nil
}

func trojanInbound(config map[string]any) (map[string]any, error) {
	inbounds, _ := config["inbounds"].([]any)
	for _, entry := range inbounds {
		inbound, _ := entry.(map[string]any)
		if inbound["protocol"] == trojanProtocol {
			return inbound, nil
		}
	}
	return nil, errors.New("xray config has no trojan inbound")
}

// replaceFile writes data next to path and renames it over path, so a crash in the middle of
// a write cannot leave Xray with half a configuration. The file keeps its permissions.
func replaceFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	temp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())

	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Chmod(info.Mode().Perm()); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
