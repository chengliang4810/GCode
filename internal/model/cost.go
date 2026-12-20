package model

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// Cost uses the user's price unit. The provider's cached tokens are already in the input count.
type Cost struct {
	Amount     float64 `json:"amount"`
	Incomplete bool    `json:"incomplete,omitempty"`
}

func (m Model) Estimate(usage Usage) Cost {
	if m.InputPrice == 0 && m.OutputPrice == 0 {
		return Cost{Incomplete: true}
	}
	total := float64(max(0, usage.Input))*m.InputPrice + float64(max(0, usage.Output))*m.OutputPrice
	if math.IsInf(total, 0) || math.IsNaN(total) || total < 0 {
		return Cost{Incomplete: true}
	}
	return Cost{Amount: total / 1_000_000, Incomplete: !usage.Known || usage.Input < 0 || usage.Output < 0}
}

func (c *Cost) Add(other Cost) {
	sum := c.Amount + other.Amount
	if math.IsInf(sum, 0) {
		c.Incomplete = true
		return
	}
	c.Amount = sum
	c.Incomplete = c.Incomplete || other.Incomplete
}

var ErrModelPrice = errors.New("model token prices must be finite and nonnegative")

func validPrice(price float64) bool {
	return price >= 0 && !math.IsInf(price, 0)
}

func (m *Model) SetPrices(input, output string) error {
	var prices [2]float64
	for i, raw := range [...]string{input, output} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || !validPrice(value) {
			return ErrModelPrice
		}
		prices[i] = value
	}
	m.InputPrice, m.OutputPrice = prices[0], prices[1]
	return nil
}
