package motobrawl

import "testing"

func TestContainsBannedWord(t *testing.T) {
	banned := []string{"admin", "Admin123", "the_mod_squad", "gm_master", "ADMIN"}
	for _, name := range banned {
		if !containsBannedWord(name) {
			t.Errorf("containsBannedWord(%q) = false, want true", name)
		}
	}
	allowed := []string{"racer99", "SpeedDemon", "player_one"}
	for _, name := range allowed {
		if containsBannedWord(name) {
			t.Errorf("containsBannedWord(%q) = true, want false", name)
		}
	}
}
