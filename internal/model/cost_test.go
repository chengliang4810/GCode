package model

import (
	"errors"
	"testing"
)

func TestModelPricesAndUsage(t *testing.T) {
	var m Model
	if !m.Estimate(Usage{Known: true, Input: 2}).Incomplete {
		t.Fatal("missing prices reported a free request")
	}
	if err := m.SetPrices(" 0.75 ", "5"); err != nil {
		t.Fatal(err)
	}
	usage := Usage{Known: true, Input: 1000, Cached: 400, Output: 50}
	estimate := m.Estimate(usage)
	if estimate.Incomplete || estimate.Amount != 0.001 {
		t.Fatalf("cached input counted twice: %+v", estimate)
	}
	for _, value := range []string{"NaN", "-1", "Inf", "-Inf", "bad", "1e900"} {
		if !errors.Is(m.SetPrices("3", value), ErrModelPrice) || m.InputPrice != 0.75 || m.OutputPrice != 5 {
			t.Fatalf("invalid price pair changed a rate: %q", value)
		}
	}
	if err := m.SetPrices("2", ""); err != nil || m.OutputPrice != 0 {
		t.Fatalf("blank price not cleared: %v", err)
	}
	estimate.Add(m.Estimate(Usage{Input: 1000}))
	if !estimate.Incomplete || estimate.Amount != 0.003 {
		t.Fatalf("lost partial cost or repriced old tokens: %+v", estimate)
	}
}
