package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRooms(t *testing.T) {
	rooms, err := loadRooms("")
	if err != nil ||
		rooms[1].MaxLives != 3 || rooms[2].MaxLives != 4 || rooms[3].MaxLives != 5 ||
		rooms[1].PlayerCount != 2 || rooms[1].Duration != 90*time.Second ||
		rooms[2].PlayerCount != 4 || rooms[2].Duration != 150*time.Second ||
		rooms[3].PlayerCount != 6 || rooms[3].Duration != 240*time.Second {
		t.Fatalf("defaults: %v, %v", rooms, err)
	}
	path := filepath.Join(t.TempDir(), "rooms.json")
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
				t.Fatalf("override: %v, %v", got, err)
			}
		} else if err == nil {
			t.Fatalf("accepted %s", data)
		}
	}
}
