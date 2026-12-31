package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRooms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rooms.json")
	if _, err := loadRooms(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing room file: %v", err)
	}
	if _, err := loadRooms(""); err == nil {
		t.Fatal("accepted empty room file path")
	}
	const valid = `{"7":{"playerCount":8,"durationSeconds":12,"maxLives":6}}`
	for _, data := range []string{valid,
		`{"7":{"playerCount":2,"durationSeconds":12,"maxLives":0}}`,
		`{"7":{"playerCount":2,"durationSeconds":12,"maxLives":-1}}`,
		`{"7":{"playerCount":8,"durationSeconds":0}}`,
		`{"7":{"playerCount":2,"durationSeconds":4294967295}}`,
		`{"7":{"playerCount":3,"durationSeconds":12}}`,
		`{"7":{"durationSeconds":12}}`, `{"7":12}`, `{}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := loadRooms(path)
		if data == valid {
			if err != nil || got[7].PlayerCount != 8 || got[7].Duration != 12*time.Second || got[7].MaxLives != 6 {
				t.Fatalf("room config: %v, %v", got, err)
			}
		} else if err == nil {
			t.Fatalf("accepted %s", data)
		}
	}
}
