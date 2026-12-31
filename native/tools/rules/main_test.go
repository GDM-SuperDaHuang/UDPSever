package main

import (
	"encoding/json"
	"testing"
)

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
