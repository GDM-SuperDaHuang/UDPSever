// Command rules compiles native/config into the 60 Hz rules used by both C++ targets.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"regexp"
	"strings"
)

type fields = map[string]any
type hero struct {
	ID         int               `json:"heroType"`
	Name       string            `json:"name"`
	Role       string            `json:"role"`
	Stats      fields            `json:"stats"`
	Skills     map[string]fields `json:"skills"`
	Animations map[string]struct {
		FPS float64 `json:"fps"`
	} `json:"animations"`
}
type arena struct {
	Lives     map[string]int `json:"practiceLives"`
	Platforms []struct {
		Left   float64 `json:"left"`
		Right  float64 `json:"right"`
		Height float64 `json:"height"`
	} `json:"platforms"`
}

var special = []map[string]string{
	{"K": "durationSeconds damage stunSeconds", "U": "healthMultiplier heal sizeMultiplier", "I": "durationSeconds damage speedMultiplier jumpMultiplier"},
	{"J": "comboWindowSeconds thirdDamage", "K": "range damage", "U": "durationSeconds attackMultiplier", "I": "range damage stunSeconds intervalSeconds speedMultiplier"},
	{"K": "durationSeconds intervalSeconds heal speedMultiplier", "U": "range damage stunSeconds intervalSeconds speedMultiplier", "I": "range distance"},
	{"K": "durationSeconds frontDamage backDamage backStunSeconds", "U": "damage intervalSeconds kicks", "I": "damage distance range dashSeconds"},
	{"K": "durationSeconds range", "U": "heal range immunitySeconds", "I": "heal range damageMultiplier intervalSeconds"},
}
var placeholder = regexp.MustCompile(`\{(\w+)\}`)
var soundFile = regexp.MustCompile(`^([a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]+\.(ogg|wav|mp3)$`)

func compile(id int, key string, src fields) (fields, error) {
	out := fields{}
	required := "hp attack moveSpeed crouchSpeed jumpSpeed respawnSeconds respawnProtectionSeconds"
	if key != "stats" {
		required = "windupSeconds recoverySeconds cooldownSeconds " + special[id-1][key]
		if key == "J" {
			required += " damage range stunSeconds"
		}
		if key == "L" {
			required += " distance"
		}
		name, _ := src["name"].(string)
		tip, ok := src["tip"].(string)
		if name == "" || !ok {
			return nil, fmt.Errorf("missing name or tip")
		}
		out["name"], out["tip"] = name, tip
	}
	names := strings.Fields(required)
	for _, field := range names {
		raw, ok := src[field]
		if field == "cooldownSeconds" && ok && raw == nil {
			continue
		}
		v, ok := raw.(float64)
		if !ok || v < 0 {
			return nil, fmt.Errorf("invalid %s", field)
		}
		if strings.HasSuffix(field, "Seconds") {
			ticks := math.Round(v * 60)
			if ticks > math.MaxInt32 || (v > 0 && ticks == 0) {
				return nil, fmt.Errorf("invalid frame count for %s", field)
			}
			field = strings.TrimSuffix(field, "Seconds")
			v = ticks
		}
		switch field {
		case "hp", "respawn", "interval", "dash", "healthMultiplier", "sizeMultiplier":
			if v == 0 {
				return nil, fmt.Errorf("%s must be positive", field)
			}
		case "kicks":
			if v < 1 || v != math.Trunc(v) || v > math.MaxInt32 {
				return nil, fmt.Errorf("invalid kicks")
			}
		}
		out[field] = v
	}
	if key == "stats" {
		if len(src) != len(names) {
			return nil, fmt.Errorf("unknown stat")
		}
		return out, nil
	}
	expected := len(names) + 2
	if raw, ok := src["sound"]; ok {
		sound, ok := raw.(string)
		if !ok || !soundFile.MatchString(sound) {
			return nil, fmt.Errorf("invalid sound path")
		}
		out["sound"] = sound
		expected++
		if raw, ok := src["soundAfterWindup"]; ok {
			afterWindup, ok := raw.(bool)
			if !ok {
				return nil, fmt.Errorf("invalid soundAfterWindup")
			}
			out["soundAfterWindup"] = afterWindup
			expected++
		}
	}
	if len(src) != expected {
		return nil, fmt.Errorf("unknown skill field")
	}
	recovery := out["recovery"].(float64)
	if dash, ok := out["dash"].(float64); ok && dash > recovery {
		return nil, fmt.Errorf("dash exceeds recovery")
	}
	var bad string
	out["tip"] = placeholder.ReplaceAllStringFunc(src["tip"].(string), func(token string) string {
		field := token[1 : len(token)-1]
		if interval, ok := out["interval"].(float64); field == "hits" && ok {
			return fmt.Sprint(math.Ceil(max(1, recovery) / interval))
		}
		v, ok := src[field].(float64)
		if !ok {
			bad = field
		}
		return fmt.Sprint(v)
	})
	if bad != "" {
		return nil, fmt.Errorf("unknown tip parameter %s", bad)
	}
	out["wind"] = out["windup"]
	out["cd"] = out["cooldown"]
	if out["cd"] == nil {
		out["cd"] = out["wind"].(float64) + recovery
	}
	delete(out, "windup")
	delete(out, "cooldown")
	return out, nil
}

func read(path string, dst any) {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	if err = json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), dst); err != nil {
		log.Fatalf("%s: %v", path, err)
	}
}
func main() {
	var config struct {
		Heroes []hero `json:"heroes"`
	}
	var world arena
	read("config/skills.json", &config)
	read("config/arena.json", &world)
	if len(config.Heroes) != 5 {
		log.Fatal("expected five heroes")
	}
	var heroes [5]hero
	for _, h := range config.Heroes {
		if h.ID < 1 || h.ID > 5 || heroes[h.ID-1].ID != 0 || h.Name == "" || h.Role == "" {
			log.Fatalf("invalid hero %d", h.ID)
		}
		for _, key := range []string{"idle", "walk", "crouch"} {
			if fps := h.Animations[key].FPS; fps <= 0 || fps > 60 {
				log.Fatalf("hero %d: invalid %s fps", h.ID, key)
			}
		}
		stats, err := compile(h.ID, "stats", h.Stats)
		if err != nil {
			log.Fatalf("hero %d stats: %v", h.ID, err)
		}
		h.Stats = stats
		for _, key := range []string{"J", "K", "L", "U", "I"} {
			skill, err := compile(h.ID, key, h.Skills[key])
			if err != nil {
				log.Fatalf("hero %d %s: %v", h.ID, key, err)
			}
			h.Skills[key] = skill
		}
		heroes[h.ID-1] = h
	}
	if world.Platforms == nil || world.Lives["1"] < 1 || world.Lives["2"] < 1 || world.Lives["3"] < 1 {
		log.Fatal("invalid arena")
	}
	for _, p := range world.Platforms {
		if p.Left < 0 || p.Left >= p.Right || p.Right > 480 || p.Height <= 0 {
			log.Fatalf("invalid platform: %+v", p)
		}
	}
	data, err := json.Marshal(fields{"heroes": heroes, "platforms": world.Platforms, "practiceLives": world.Lives})
	if err != nil {
		log.Fatal(err)
	}
	if err = os.MkdirAll("Content", 0755); err != nil {
		log.Fatal(err)
	}
	if err = os.WriteFile("Content/rules.json", data, 0644); err != nil {
		log.Fatal(err)
	}
}
