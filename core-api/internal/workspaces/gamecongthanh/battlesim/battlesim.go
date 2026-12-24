// Package battlesim là bản Go của mô phỏng công thành trong game Công Thành
// (repo Citadel_Assault_Army_Commander_FE, src/sim/battle.ts).
//
// Mô phỏng TẤT ĐỊNH: cùng Input thì cùng Result và cùng chuỗi sự kiện, trùng khớp từng bước với
// bản TypeScript chạy trên máy người chơi. Nhờ vậy máy chủ tự phân xử được một trận thay vì tin
// kết quả client gửi lên. testdata/vectors.json là 240 trận tham chiếu sinh từ bản TS
// (tools/battle_vectors.ts); battlesim_test.go bắt buộc bản Go tái tạo đúng TẤT CẢ.
//
// Ba điều phải giữ khi sửa file này, nếu không hai bản sẽ lệch nhau:
//  1. Thứ tự gọi rng() phải y hệt bản TS — mỗi lần gọi thừa/thiếu làm lệch toàn bộ phần sau.
//  2. Số thực: mọi phép nhân nằm trong một phép cộng/trừ đều bọc float64(...) để trình biên dịch
//     Go KHÔNG gộp thành FMA (arm64 gộp, amd64 không) — FMA cho kết quả khác JavaScript ở bit cuối.
//  3. Làm tròn dùng jsRound (nửa làm tròn lên, như Math.round), không dùng math.Round.
//
// Khi bản TS hoặc units.json đổi: sinh lại vectors.json, cập nhật units.json ở đây, sửa cho test qua.
package battlesim

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

//go:embed units.json
var unitsJSON []byte

type unitDef struct {
	Kind   string  `json:"kind"`
	HP     float64 `json:"hp"`
	Attack float64 `json:"attack"`
}

var catalog struct {
	StatPerLevel float64            `json:"statPerLevel"`
	MaxLevel     int                `json:"maxLevel"`
	Units        map[string]unitDef `json:"units"`
}

func init() {
	if err := json.Unmarshal(unitsJSON, &catalog); err != nil {
		panic("battlesim: units.json hỏng: " + err.Error())
	}
}

// Squad là một nhóm lính cùng loại, cùng cấp.
type Squad struct {
	Unit  string `json:"unit"`
	Level int    `json:"level"`
	Count int    `json:"count"`
}

// Input khớp từng trường với BattleInput của bản TS.
type Input struct {
	Seed             float64 `json:"seed"`
	Defenders        []Squad `json:"defenders"`
	Attackers        []Squad `json:"attackers"`
	GateHP           float64 `json:"gateHp"`
	Cover            float64 `json:"cover"`
	Ram              bool    `json:"ram"`
	Ladders          int     `json:"ladders"`
	ExposedCivilians int     `json:"exposedCivilians"`
}

// Unit là một người lính hoặc một khí cụ trong trận.
type Unit struct {
	Side   string // "defender" | "attacker"
	Unit   string
	Kind   string
	HP     float64
	Attack float64
	Alive  bool
}

// Event là một dòng trong nhật ký trận. Kind: shot, blast, kill, gate, breach, civilian, end.
// From/To/Unit là chỉ số trong Result.Units; To = -1 nghĩa là bắn vào cổng thành.
type Event struct {
	T      int
	Kind   string
	From   int
	To     int
	Hit    bool
	Unit   int
	HP     int
	Winner string
}

// Result là kết cục trận đánh.
type Result struct {
	Winner        string
	Ticks         int
	Units         []Unit
	Events        []Event
	GateHP        int
	Breached      bool
	CiviliansLost int
}

const (
	// MaxTicks: quá số nhịp này quân công rút lui.
	MaxTicks      = 240
	approachTicks = 6
	cannonEvery   = 5
	// MaxUnits chặn một input quá lớn làm tốn CPU máy chủ.
	MaxUnits = 600
)

// ErrInvalidInput: input không mô phỏng được (binh chủng lạ, số lượng âm hoặc quá lớn...).
var ErrInvalidInput = errors.New("battlesim: input không hợp lệ")

func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

// toInt32 làm đúng phép `seed | 0` của JavaScript.
func toInt32(f float64) uint32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return uint32(int64(math.Trunc(math.Mod(f, 4294967296))))
}

// mulberry32 giống hệt src/engine/rng.ts.
type mulberry32 struct{ s uint32 }

func (r *mulberry32) next() float64 {
	r.s += 0x6d2b79f5
	t := (r.s ^ (r.s >> 15)) * (1 | r.s)
	t = (t + (t^(t>>7))*(61|t)) ^ t
	return float64(t^(t>>14)) / 4294967296
}

func isEngine(kind string) bool { return kind == "tower" || kind == "cannon" }
func isFoot(kind string) bool   { return kind == "infantry" || kind == "cavalry" }

// IsEngine: true cho khí cụ (tower/cannon) — dùng ngoài gói này (PvP) để loại khí cụ khỏi
// "còn lính không phải khí cụ" mà KHÔNG lặp lại danh sách kind ở nơi khác.
func IsEngine(kind string) bool { return isEngine(kind) }

// UnitStats trả hp/attack của một binh chủng ở một cấp luyện, đúng công thức muster() dùng khi
// mô phỏng — dùng để tính power (PvP: squadPower/cityPower), KHÔNG dùng trong Simulate (Simulate
// tự tính nội bộ, giữ nguyên hàm riêng để không ảnh hưởng tính TẤT ĐỊNH của mô phỏng).
func UnitStats(unit string, level int) (hp, attack float64, ok bool) {
	def, exists := catalog.Units[unit]
	if !exists {
		return 0, 0, false
	}
	k := 1 + float64(catalog.StatPerLevel*float64(level-1))
	return jsRound(float64(def.HP * k)), jsRound(float64(float64(def.Attack*k)*10)) / 10, true
}

// UnitKind trả "kind" (infantry/ranged/cavalry/tower/cannon) của một mã binh chủng.
func UnitKind(unit string) (kind string, ok bool) {
	def, exists := catalog.Units[unit]
	if !exists {
		return "", false
	}
	return def.Kind, true
}

// Validate kiểm tra input trước khi mô phỏng.
func Validate(in Input) error {
	total := 0
	for _, list := range [][]Squad{in.Defenders, in.Attackers} {
		for _, q := range list {
			if _, ok := catalog.Units[q.Unit]; !ok {
				return fmt.Errorf("%w: binh chủng %q không tồn tại", ErrInvalidInput, q.Unit)
			}
			if q.Count < 0 || q.Level < 1 || q.Level > catalog.MaxLevel {
				return fmt.Errorf("%w: số lượng hoặc cấp của %q không hợp lệ", ErrInvalidInput, q.Unit)
			}
			total += q.Count
		}
	}
	if total > MaxUnits {
		return fmt.Errorf("%w: quá %d đơn vị", ErrInvalidInput, MaxUnits)
	}
	if in.Ladders < 0 || in.Ladders > 10 || in.ExposedCivilians < 0 || in.Cover < 0 || in.Cover > 1 || math.IsNaN(in.GateHP) || math.IsNaN(in.Cover) {
		return fmt.Errorf("%w: thông số tường/cổng không hợp lệ", ErrInvalidInput)
	}
	return nil
}

// Simulate chạy một trận. Gọi Validate trước với input không tin cậy.
func Simulate(in Input) Result {
	rng := &mulberry32{s: toInt32(in.Seed)}
	fortuneDefender := 0.75 + float64(rng.next()*0.5)
	fortuneAttacker := 0.75 + float64(rng.next()*0.5)

	units := []Unit{}
	muster := func(side string, squads []Squad, fortune float64) {
		for _, q := range squads {
			def := catalog.Units[q.Unit]
			k := 1 + float64(catalog.StatPerLevel*float64(q.Level-1))
			hp := jsRound(float64(def.HP * k))
			attack := jsRound(float64(float64(def.Attack*k)*10)) / 10
			for i := 0; i < q.Count; i++ {
				units = append(units, Unit{Side: side, Unit: q.Unit, Kind: def.Kind, HP: hp, Attack: float64(attack * fortune), Alive: true})
			}
		}
	}
	muster("defender", in.Defenders, fortuneDefender)
	muster("attacker", in.Attackers, fortuneAttacker)

	events := []Event{}
	gateHP := in.GateHP
	breached := gateHP <= 0
	exposed := in.ExposedCivilians
	civiliansLost := 0
	t := 0

	alive := func(side string, test func(string) bool) []int {
		out := []int{}
		for i := range units {
			u := &units[i]
			if u.Alive && u.Side == side && (test == nil || test(u.Kind)) {
				out = append(out, i)
			}
		}
		return out
	}
	notEngine := func(k string) bool { return !isEngine(k) }
	fighters := func(side string) []int { return alive(side, notEngine) }
	fightersAtStart := len(fighters("attacker"))
	pickFrom := func(list []int) int { return list[int(math.Floor(float64(rng.next()*float64(len(list)))))] }
	// target: thường nhắm lính; khí cụ chỉ thỉnh thoảng bị nhắm, hoặc khi không còn ai khác. Trả -1 nếu hết mục tiêu.
	target := func(side string) int {
		men, engines := fighters(side), alive(side, isEngine)
		if len(men) == 0 && len(engines) == 0 {
			return -1
		}
		if len(men) > 0 && (len(engines) == 0 || rng.next() < 0.85) {
			return pickFrom(men)
		}
		return pickFrom(engines)
	}
	hurt := func(to int, damage float64) {
		u := &units[to]
		u.HP -= damage
		if u.HP <= 0 && u.Alive {
			u.Alive = false
			events = append(events, Event{T: t, Kind: "kill", Unit: to})
		}
	}
	strike := func(from, to int, damage float64, hit bool) {
		events = append(events, Event{T: t, Kind: "shot", From: from, To: to, Hit: hit})
		if hit {
			hurt(to, damage)
		}
	}
	civilian := func(chance float64) {
		if exposed > 0 && rng.next() < chance {
			exposed--
			civiliansLost++
			events = append(events, Event{T: t, Kind: "civilian"})
		}
	}
	gateNow := func() int { return int(math.Max(0, jsRound(gateHP))) }
	batter := func(damage float64) {
		if breached {
			return
		}
		gateHP -= damage
		if gateHP <= 0 {
			breached = true
			events = append(events, Event{T: t, Kind: "gate", HP: 0}, Event{T: t, Kind: "breach"})
		}
	}
	finish := func(winner string) Result {
		events = append(events, Event{T: t, Kind: "end", Winner: winner})
		return Result{Winner: winner, Ticks: t, Units: units, Events: events, GateHP: gateNow(), Breached: breached, CiviliansLost: civiliansLost}
	}

	for t = 1; t <= MaxTicks; t++ {
		// 1. Quân thủ: cung và pháo bắn từ tường; số còn lại ném đá cho tới khi cổng vỡ rồi đánh ở cửa.
		for _, i := range alive("defender", nil) {
			u := units[i]
			if u.Kind == "tower" {
				continue
			}
			if u.Kind == "cannon" {
				if (t+i)%cannonEvery != 0 {
					continue
				}
				foe := target("attacker")
				if foe < 0 {
					break
				}
				events = append(events, Event{T: t, Kind: "blast", From: i, To: foe})
				hurt(foe, u.Attack)
				if second := target("attacker"); second >= 0 && second != foe {
					hurt(second, float64(u.Attack*0.5))
				}
				continue
			}
			foe := target("attacker")
			if foe < 0 {
				break
			}
			if u.Kind == "ranged" {
				if rng.next() < 0.32 {
					strike(i, foe, u.Attack, true)
				}
			} else if breached {
				if rng.next() < 0.6 {
					mult := 1.1
					if u.Kind == "cavalry" {
						mult = 1.5
					}
					strike(i, foe, float64(u.Attack*mult), true)
				}
			} else if t > approachTicks && rng.next() < 0.12 {
				strike(i, foe, 3, true)
			}
		}
		// 2. Quân công đánh xa: cung thủ bắn lên tường (tường che phần lớn), pháo nã vào cổng.
		if t > 4 {
			for _, i := range alive("attacker", func(k string) bool { return k == "ranged" }) {
				foe := target("defender")
				if foe >= 0 && rng.next() < 0.4 {
					limit := in.Cover
					if breached {
						limit = 0.9
					}
					hit := rng.next() < limit
					strike(i, foe, units[i].Attack, hit)
				}
				civilian(0.04)
			}
			for _, i := range alive("attacker", func(k string) bool { return k == "cannon" }) {
				if (t+i)%cannonEvery != 0 {
					continue
				}
				if !breached {
					events = append(events, Event{T: t, Kind: "blast", From: i, To: -1})
					batter(float64(units[i].Attack * 1.5))
					events = append(events, Event{T: t, Kind: "gate", HP: gateNow()})
				} else if foe := target("defender"); foe >= 0 {
					events = append(events, Event{T: t, Kind: "blast", From: i, To: foe})
					hurt(foe, units[i].Attack)
				}
				civilian(0.1)
			}
		}
		if t > approachTicks {
			foot := alive("attacker", isFoot)
			if breached {
				for _, i := range foot {
					foe := target("defender")
					if foe < 0 {
						break
					}
					if rng.next() < 0.55 {
						mult := 1.0
						if units[i].Kind == "cavalry" {
							mult = 1.5
						}
						strike(i, foe, float64(units[i].Attack*mult), true)
					}
					civilian(0.03)
				}
			} else {
				// 3. Tường: vài lính công leo lên đấu tay đôi ở thế yếu. Tháp công thành thêm hai đường và san bằng thế trận.
				towers := len(alive("attacker", func(k string) bool { return k == "tower" }))
				lanes := in.Ladders + towers*2
				climbers := alive("attacker", func(k string) bool { return k == "infantry" })
				for l := 0; l < lanes && l < len(climbers); l++ {
					climber := climbers[l]
					anyFoe := alive("defender", isFoot)
					if len(anyFoe) == 0 {
						anyFoe = fighters("defender")
					}
					if len(anyFoe) == 0 {
						break
					}
					foe := pickFrom(anyFoe)
					fromTower := l >= in.Ladders
					if rng.next() < 0.5 {
						mult := 1.3
						if fromTower {
							mult = 1
						}
						strike(foe, climber, float64(units[foe].Attack*mult), true)
					}
					if units[climber].Alive && rng.next() < 0.45 {
						mult := 0.7
						if fromTower {
							mult = 1
						}
						strike(climber, foe, float64(units[climber].Attack*mult), true)
					}
				}
				// 4. Cổng: có xe húc thì vỡ nhanh, tay không thì chậm.
				if crew := float64(len(alive("attacker", isFoot))); crew > 0 {
					if in.Ram && crew >= 2 {
						batter(math.Min(14, 5+float64(crew*0.5)))
					} else {
						batter(math.Min(8, float64(crew*0.8)))
					}
					if t%2 == 0 && !breached {
						events = append(events, Event{T: t, Kind: "gate", HP: gateNow()})
					}
				}
			}
		}
		// 5. Ai còn đứng? Quân công rút khi mất ba phần tư; quân thủ thua khi không còn ai giữ tường.
		foesLeft := len(fighters("attacker"))
		ownLeft := len(fighters("defender")) + len(alive("defender", func(k string) bool { return k == "cannon" }))
		if foesLeft == 0 || float64(foesLeft) <= float64(float64(fightersAtStart)*0.25) {
			return finish("defender")
		}
		if ownLeft == 0 && t > approachTicks+4 {
			return finish("attacker")
		}
	}
	t = MaxTicks
	return finish("defender")
}

var eventKinds = map[string]int32{"shot": 0, "blast": 1, "kill": 2, "gate": 3, "breach": 4, "civilian": 5, "end": 6}

// Checksum: tổng kiểm 32-bit trên toàn bộ nhật ký, cùng công thức với tools/battle_vectors.ts.
// Hai bản mô phỏng khớp nhau khi và chỉ khi checksum (cùng Winner, Ticks) trùng.
func Checksum(events []Event) uint32 {
	var h int32 = 17
	mix := func(v int32) { h = h*31 + v }
	b := func(v bool) int32 {
		if v {
			return 1
		}
		return 0
	}
	for _, e := range events {
		mix(int32(e.T))
		mix(eventKinds[e.Kind])
		switch e.Kind {
		case "shot":
			mix(int32(e.From))
			mix(int32(e.To))
			mix(b(e.Hit))
		case "blast":
			mix(int32(e.From))
			mix(int32(e.To))
		case "kill":
			mix(int32(e.Unit))
		case "gate":
			mix(int32(e.HP))
		case "end":
			mix(b(e.Winner == "attacker"))
		}
	}
	return uint32(h)
}
