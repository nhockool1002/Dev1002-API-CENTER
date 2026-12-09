package motobrawl

import "testing"

func TestStatSnapshotMetricValue(t *testing.T) {
	s := statSnapshot{
		races: 10, wins: 4, top3: 7, kos: 20, wheelieS: 30, policeEscapes: 2,
		distanceM: 12500,
	}
	cases := []struct {
		metric    string
		wantVal   int
		wantFound bool
	}{
		{"races", 10, true},
		{"wins", 4, true},
		{"top3", 7, true},
		{"kos", 20, true},
		{"wheelie_s", 30, true},
		{"police_escapes", 2, true},
		{"distance_km", 12, true}, // 12500m -> 12km (int division)
		{"not_a_metric", 0, false},
	}
	for _, c := range cases {
		gotVal, gotFound := s.metricValue(c.metric)
		if gotVal != c.wantVal || gotFound != c.wantFound {
			t.Errorf("metricValue(%q) = (%d,%v), want (%d,%v)", c.metric, gotVal, gotFound, c.wantVal, c.wantFound)
		}
	}
}
