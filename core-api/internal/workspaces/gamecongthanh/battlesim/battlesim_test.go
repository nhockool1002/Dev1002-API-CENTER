package battlesim

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

type vectorFile struct {
	Cases []struct {
		Input  Input `json:"input"`
		Expect struct {
			Winner        string    `json:"winner"`
			Ticks         int       `json:"ticks"`
			GateHP        int       `json:"gateHp"`
			Breached      bool      `json:"breached"`
			CiviliansLost int       `json:"civiliansLost"`
			Events        int       `json:"events"`
			Checksum      uint32    `json:"checksum"`
			Alive         string    `json:"alive"`
			HP            []float64 `json:"hp"`
		} `json:"expect"`
	} `json:"cases"`
}

// TestMatchesTypeScriptReference: bản Go phải tái tạo ĐÚNG mọi trận tham chiếu của bản TS —
// người thắng, số nhịp, máu cổng, ai sống ai chết, máu từng đơn vị và toàn bộ nhật ký sự kiện.
func TestMatchesTypeScriptReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var file vectorFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) < 200 {
		t.Fatalf("chỉ có %d trận tham chiếu", len(file.Cases))
	}
	for n, c := range file.Cases {
		if err := Validate(c.Input); err != nil {
			t.Fatalf("trận %d: %v", n, err)
		}
		r := Simulate(c.Input)
		alive := make([]byte, len(r.Units))
		for i, u := range r.Units {
			alive[i] = '0'
			if u.Alive {
				alive[i] = '1'
			}
		}
		e := c.Expect
		if r.Winner != e.Winner || r.Ticks != e.Ticks || r.GateHP != e.GateHP || r.Breached != e.Breached || r.CiviliansLost != e.CiviliansLost ||
			len(r.Events) != e.Events || Checksum(r.Events) != e.Checksum || string(alive) != e.Alive {
			t.Fatalf("trận %d (seed %v) lệch bản TS: got winner=%s ticks=%d gate=%d breached=%v civ=%d events=%d sum=%d; want winner=%s ticks=%d gate=%d breached=%v civ=%d events=%d sum=%d",
				n, c.Input.Seed, r.Winner, r.Ticks, r.GateHP, r.Breached, r.CiviliansLost, len(r.Events), Checksum(r.Events),
				e.Winner, e.Ticks, e.GateHP, e.Breached, e.CiviliansLost, e.Events, e.Checksum)
		}
		for i, u := range r.Units {
			if math.Abs(u.HP-e.HP[i]) > 0.0006 {
				t.Fatalf("trận %d: máu đơn vị %d = %v, bản TS = %v", n, i, u.HP, e.HP[i])
			}
		}
	}
}

func TestDeterministic(t *testing.T) {
	in := Input{Seed: 12345, Defenders: []Squad{{"militia", 1, 6}, {"archer", 2, 3}}, Attackers: []Squad{{"spearman", 1, 12}, {"cannon", 1, 1}}, GateHP: 520, Cover: 0.42, Ram: true, Ladders: 2}
	a, b := Simulate(in), Simulate(in)
	if a.Winner != b.Winner || a.Ticks != b.Ticks || Checksum(a.Events) != Checksum(b.Events) {
		t.Fatal("cùng input phải cho cùng kết quả")
	}
	in.Seed = 54321
	if c := Simulate(in); Checksum(c.Events) == Checksum(a.Events) {
		t.Fatal("đổi seed phải đổi diễn biến")
	}
}

func TestValidateRejectsBadInput(t *testing.T) {
	bad := []Input{
		{Attackers: []Squad{{"dragon", 1, 1}}},
		{Attackers: []Squad{{"militia", 1, -1}}},
		{Attackers: []Squad{{"militia", 9, 1}}},
		{Attackers: []Squad{{"militia", 1, MaxUnits + 1}}},
		{Attackers: []Squad{{"militia", 1, 1}}, Cover: 2},
	}
	for i, in := range bad {
		if Validate(in) == nil {
			t.Fatalf("input xấu %d phải bị từ chối", i)
		}
	}
}
