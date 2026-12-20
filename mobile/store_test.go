package main

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
)

func TestPhoneStoreKeepsParallelPairingsInTheirOwnProfile(t *testing.T) {
	a, b := &phoneStore{dir: t.TempDir()}, &phoneStore{dir: t.TempDir()}
	var writers sync.WaitGroup
	for i := range 12 {
		for name, store := range map[string]*phoneStore{"a": a, "b": b} {
			writers.Go(func() {
				host := credentials{Host: fmt.Sprintf("https://host-%d.example", i), Name: name}
				if err := store.saveBinding(host, "", ""); err != nil {
					t.Error(err)
				}
			})
		}
	}
	writers.Wait()
	for name, store := range map[string]*phoneStore{"a": a, "b": b} {
		reopened := phoneStore{dir: store.dir}
		saved, err := reopened.readBindings()
		if err != nil || len(saved.Hosts) != 12 {
			t.Fatalf("profile %s, hosts=%d, err=%v", name, len(saved.Hosts), err)
		}
		for _, host := range saved.Hosts {
			if host.Name != name {
				t.Errorf("profile %s contains a binding from %s", name, host.Name)
			}
		}
	}
	for _, want := range []error{nil, os.ErrPermission} {
		store := phoneStore{err: want}
		if want == nil {
			want = os.ErrInvalid
		}
		if _, err := store.readBindings(); !errors.Is(err, want) {
			t.Fatalf("reading with unavailable directory: %v", err)
		}
		if err := store.saveBinding(credentials{}, "", ""); !errors.Is(err, want) {
			t.Fatalf("saving with unavailable directory: %v", err)
		}
	}
}
