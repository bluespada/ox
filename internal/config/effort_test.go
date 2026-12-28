package config

import "testing"

func TestShouldRejectUnknownDefaultEffortWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"defaultEffort":"bogus"}`))
	if err == nil {
		t.Fatal("DecodeSettings() error = nil, want error for unknown defaultEffort")
	}
}

func TestShouldFitEffortToOfferedLevels(t *testing.T) {
	model := &Model{Efforts: []string{"low", "high"}}
	cases := []struct {
		wish string
		want string
	}{
		{"low", "low"},
		{"high", "high"},
		{"max", "high"},
		{"medium", "low"},
		{"minimal", "low"},
		{"off", "low"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := FitEffort(model, tc.wish); got != tc.want {
			t.Errorf("FitEffort(%q) = %q, want %q", tc.wish, got, tc.want)
		}
	}
}

func TestShouldOfferEveryLevelWhenModelEffortsEmpty(t *testing.T) {
	model := &Model{}
	if got := model.ModelEfforts(); len(got) != len(EffortLevels) {
		t.Fatalf("ModelEfforts() = %v, want every level", got)
	}
	if !EffortOffered(model, "max") {
		t.Fatal("EffortOffered(max) = false, want true for default model")
	}
	if EffortOffered(&Model{Efforts: []string{"low"}}, "high") {
		t.Fatal("EffortOffered(high) = true, want false when only low is offered")
	}
}
