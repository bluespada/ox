package config

import (
	"errors"
	"math"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldDecodeModelCostRatesWhenPresent(t *testing.T) {
	data := []byte(`{"providers":{"p":{"models":{"m":{"name":"M","cost":{"input":3,"output":15,"cacheRead":0.3,"cacheWrite":3.75}}}}}}`)
	m, err := DecodeModels(data)
	if err != nil {
		t.Fatalf("DecodeModels error: %v", err)
	}
	cost := m.Providers["p"].Models["m"].Cost
	if cost == nil {
		t.Fatal("Cost = nil, want rates")
	}
	if cost.Input != 3 || cost.Output != 15 || cost.CacheRead != 0.3 || cost.CacheWrite != 3.75 {
		t.Errorf("Cost = %+v, want 3/15/0.3/3.75", cost)
	}
}

func TestShouldLeaveModelCostNilWhenJsonOmitsIt(t *testing.T) {
	data := []byte(`{"providers":{"p":{"models":{"m":{"name":"M"}}}}}`)
	m, err := DecodeModels(data)
	if err != nil {
		t.Fatalf("DecodeModels error: %v", err)
	}
	if m.Providers["p"].Models["m"].Cost != nil {
		t.Errorf("Cost = %+v, want nil", m.Providers["p"].Models["m"].Cost)
	}
}

func TestShouldRejectNegativeModelCostWhenDecodingModels(t *testing.T) {
	data := []byte(`{"providers":{"p":{"models":{"m":{"cost":{"input":-1}}}}}}`)
	_, err := DecodeModels(data)
	if !errors.Is(err, ErrInvalidModels) {
		t.Errorf("DecodeModels error = %v, want ErrInvalidModels", err)
	}
}

func TestShouldReturnNilCostWhenRatesOrUsageMissing(t *testing.T) {
	usage := &transport.Usage{Input: 1}
	if got := CalculateCost(nil, usage); got != nil {
		t.Errorf("CalculateCost(nil, usage) = %+v, want nil", got)
	}
	if got := CalculateCost(&ModelCost{Input: 1}, nil); got != nil {
		t.Errorf("CalculateCost(rates, nil) = %+v, want nil", got)
	}
}

func TestShouldPriceEachTokenBucketWhenCalculateCostCalled(t *testing.T) {
	rates := &ModelCost{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}
	usage := &transport.Usage{Input: 1_000_000, Output: 1_000_000, CacheRead: 1_000_000, CacheWrite: 1_000_000}

	cost := CalculateCost(rates, usage)
	if cost == nil {
		t.Fatal("CalculateCost() = nil, want cost")
	}
	if got := cost.Input; math.Abs(got-3) > 1e-9 {
		t.Errorf("Input = %v, want 3", got)
	}
	if got := cost.Output; math.Abs(got-15) > 1e-9 {
		t.Errorf("Output = %v, want 15", got)
	}
	if got := cost.CacheRead; math.Abs(got-0.3) > 1e-9 {
		t.Errorf("CacheRead = %v, want 0.3", got)
	}
	if got := cost.CacheWrite; math.Abs(got-3.75) > 1e-9 {
		t.Errorf("CacheWrite = %v, want 3.75", got)
	}
	if want := 3 + 15 + 0.3 + 3.75; math.Abs(cost.Total-want) > 1e-9 {
		t.Errorf("Total = %v, want %v", cost.Total, want)
	}
	if cost.FromProvider {
		t.Errorf("FromProvider = true, want false")
	}
}

func TestShouldChargeLongCacheWritesAtDoubleInputWhenCacheWrite1hSet(t *testing.T) {
	rates := &ModelCost{Input: 2, CacheWrite: 5}
	long := 1_000_000
	usage := &transport.Usage{CacheWrite: 2_000_000, CacheWrite1h: &long}

	cost := CalculateCost(rates, usage)
	if cost == nil {
		t.Fatal("CalculateCost() = nil, want cost")
	}
	if want := 5.0 + 4.0; math.Abs(cost.CacheWrite-want) > 1e-9 {
		t.Errorf("CacheWrite = %v, want %v", cost.CacheWrite, want)
	}
}

func TestShouldClampLongCacheWritesWhenCacheWrite1hExceedsCacheWrite(t *testing.T) {
	rates := &ModelCost{Input: 2, CacheWrite: 5}
	long := 5_000_000
	usage := &transport.Usage{CacheWrite: 1_000_000, CacheWrite1h: &long}

	cost := CalculateCost(rates, usage)
	if cost == nil {
		t.Fatal("CalculateCost() = nil, want cost")
	}
	if want := 4.0; math.Abs(cost.CacheWrite-want) > 1e-9 {
		t.Errorf("CacheWrite = %v, want %v", cost.CacheWrite, want)
	}
}

func TestShouldTreatNonFiniteRateAsZeroWhenCalculatingCost(t *testing.T) {
	rates := &ModelCost{Input: math.NaN(), Output: 1}
	usage := &transport.Usage{Input: 1_000_000, Output: 1_000_000}

	cost := CalculateCost(rates, usage)
	if cost == nil {
		t.Fatal("CalculateCost() = nil, want cost")
	}
	if cost.Input != 0 {
		t.Errorf("Input = %v, want 0", cost.Input)
	}
	if math.Abs(cost.Total-1) > 1e-9 {
		t.Errorf("Total = %v, want 1", cost.Total)
	}
}
