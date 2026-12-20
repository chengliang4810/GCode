package accounting

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestReportedCacheCountsOnlyValidInput(t *testing.T) {
	var totals contracts.ModelRequestTotals
	for _, usage := range []model.Usage{
		{CacheKnown: true, Input: 100, Cached: 80},
		{CacheKnown: true, Input: 300, Cached: 30},
		{Known: true, Input: 10000},
		{CacheKnown: true, Input: 100, Cached: 0},
		{Input: 200, Cached: 50},
		{CacheKnown: true, Input: 10, Cached: 20},
	} {
		Attempt{Usage: usage}.AddTo(&totals)
	}
	if !totals.CacheKnown || totals.Cached != 110 || totals.Input != 10710 {
		t.Fatalf("cached input was missing, invalid, or billed twice: %+v", totals)
	}
	for _, tc := range []struct {
		name  string
		usage model.Usage
		known bool
	}{
		{"missing", model.Usage{Input: 100}, false},
		{"explicit zero", model.Usage{CacheKnown: true, Input: 100}, true},
		{"zero input", model.Usage{CacheKnown: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var totals contracts.ModelRequestTotals
			Attempt{Usage: tc.usage}.AddTo(&totals)
			if totals.CacheKnown != tc.known || totals.Cached != 0 {
				t.Fatalf("cached input: %+v", totals)
			}
		})
	}
}
