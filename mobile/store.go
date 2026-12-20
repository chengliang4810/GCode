package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"gcode/internal/storage"
)

// A binding keeps the latest authenticated route and token for one device.
type credentials struct {
	Host  string `json:"host"`
	Token string `json:"token"`
	Name  string `json:"name,omitempty"`
	ID    string `json:"id,omitempty"`
}

type bindings struct {
	RelayPasswords map[string]string `json:"relayPasswords,omitempty"`
	Selected       string            `json:"selected,omitempty"`
	Hosts          []credentials     `json:"hosts"`
}

func (b bindings) get(address string) (credentials, bool) {
	for _, host := range b.Hosts {
		if host.Host == address {
			return host, true
		}
	}
	return credentials{}, false
}

type phoneStore struct {
	dir string
	err error
	mu  sync.Mutex
}

func (store *phoneStore) file(name string) (string, error) {
	if store.err != nil {
		return "", store.err
	}
	if store.dir == "" {
		return "", os.ErrInvalid
	}
	return filepath.Join(store.dir, name), nil
}

func (store *phoneStore) readBindings() (bindings, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	path, err := store.file("hosts.json")
	if err != nil {
		return bindings{}, err
	}
	return readBindingsFile(path)
}

func readBindingsFile(path string) (bindings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return bindings{}, nil
	}
	if err != nil {
		return bindings{}, err
	}
	var saved bindings
	if err := json.Unmarshal(data, &saved); err != nil {
		return bindings{}, err
	}
	return saved, nil
}

func (store *phoneStore) changeBindings(edit func(*bindings)) (bindings, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	path, err := store.file("hosts.json")
	if err != nil {
		return bindings{}, err
	}
	saved, err := readBindingsFile(path)
	if err != nil {
		return bindings{}, err
	}
	edit(&saved)
	if err := storage.WriteJSON(path, saved); err != nil {
		return bindings{}, err
	}
	return saved, nil
}

func (store *phoneStore) saveBinding(host credentials, relayURL, password string) error {
	_, err := store.changeBindings(func(saved *bindings) {
		if relayURL != "" && password != "" {
			saved.setRelayPassword(relayURL, password)
		}
		saved.put(host)
	})
	return err
}

func (b *bindings) put(host credentials) {
	first := -1
	matches := func(previous credentials) bool {
		return previous.Host == host.Host || host.ID != "" && previous.ID == host.ID
	}
	for i, previous := range b.Hosts {
		if !matches(previous) {
			continue
		}
		if first < 0 {
			first = i
		}
		if previous.ID == host.ID && previous.Name != "" {
			host.Name = previous.Name
		}
		if b.Selected == previous.Host {
			b.Selected = host.Host
		}
	}
	if first < 0 {
		b.Hosts = append(b.Hosts, host)
		return
	}
	b.Hosts[first] = host
	b.Hosts = append(b.Hosts[:first+1], slices.DeleteFunc(b.Hosts[first+1:], matches)...)
}

func (store *phoneStore) saveRelayPassword(relayURL, password string) error {
	if relayURL == "" {
		return nil
	}
	_, err := store.changeBindings(func(saved *bindings) {
		saved.setRelayPassword(relayURL, password)
	})
	return err
}

func (b *bindings) setRelayPassword(relayURL, password string) {
	if b.RelayPasswords == nil {
		b.RelayPasswords = make(map[string]string)
	}
	b.RelayPasswords[relayURL] = password
}

func (store *phoneStore) selectBinding(address string) (bindings, error) {
	return store.changeBindings(func(saved *bindings) { saved.Selected = address })
}

func (store *phoneStore) renameBinding(address, name string) (bindings, error) {
	return store.changeBindings(func(saved *bindings) {
		for i := range saved.Hosts {
			if saved.Hosts[i].Host == address {
				saved.Hosts[i].Name = name
				return
			}
		}
	})
}

func (store *phoneStore) removeBinding(address string) (bindings, error) {
	return store.changeBindings(func(saved *bindings) {
		saved.Hosts = slices.DeleteFunc(saved.Hosts, func(host credentials) bool {
			return host.Host == address
		})
		if saved.Selected == address {
			saved.Selected = ""
			if len(saved.Hosts) > 0 {
				saved.Selected = saved.Hosts[0].Host
			}
		}
	})
}
