package main

import (
	"encoding/json"
	"testing"
)

func TestSkillSound(t *testing.T) {
	skill := fields{"name": "test", "tip": "", "windupSeconds": 0.0, "recoverySeconds": 0.0, "cooldownSeconds": 1.0, "distance": 1.0}
	for _, sound := range []string{"sounds/orange/ha_7.ogg", "sounds/milk/laowu_3_3-trim.wav"} {
		skill["sound"] = sound
		if got, err := compile(1, "L", skill); err != nil || got["sound"] != sound {
			t.Fatalf("sound: %v, %v", got, err)
		}
	}
	for _, invalid := range []any{nil, 42, "", "../a.ogg", "sounds/../a.ogg", "/a.wav", "D:/a.mp3", "clip.txt"} {
		skill["sound"] = invalid
		if _, err := compile(1, "L", skill); err == nil {
			t.Errorf("accepted sound %v", invalid)
		}
	}
	skill["sound"] = "sounds/calico/cc.mp3"
	skill["soundAfterWindup"] = true
	if got, err := compile(1, "L", skill); err != nil || got["sound"] != skill["sound"] || got["soundAfterWindup"] != true {
		t.Fatalf("windup sound: %v, %v", got, err)
	}
	skill["soundAfterWindup"] = "true"
	if _, err := compile(1, "L", skill); err == nil {
		t.Fatal("accepted a non-boolean soundAfterWindup")
	}
}

func TestSkillTiming(t *testing.T) {
	var skill fields
	if err := json.Unmarshal([]byte(`{"name":"test","tip":"{hits} x {damage}","windupSeconds":0.1,"recoverySeconds":1.3,"cooldownSeconds":null,"range":2,"damage":25,"stunSeconds":0.2,"intervalSeconds":0.08,"speedMultiplier":0.3}`), &skill); err != nil {
		t.Fatal(err)
	}
	got, err := compile(2, "I", skill)
	if err != nil || got["wind"] != 6.0 || got["interval"] != 5.0 || got["cd"] != 84.0 || got["tip"] != "16 x 25" {
		t.Fatalf("timing: %v, %v", got, err)
	}
	for _, interval := range []float64{0, -1, 0.001} {
		skill["intervalSeconds"] = interval
		if _, err := compile(2, "I", skill); err == nil {
			t.Errorf("accepted interval %v", interval)
		}
	}
}
