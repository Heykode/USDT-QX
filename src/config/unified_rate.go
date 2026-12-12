package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

const LegacyVerifiedRateSettingKey = "rate.verified_usdt"

// Build the upgrade policy from existing settings without mutating them. The
// old fixed table is tokens per fiat unit; the single price in QX is fiat per token.
func InitialUSDTPolicy(get func(string) string) (VerifiedRateConfig, error) {
	c, err := ParseVerifiedRateConfig(get(LegacyVerifiedRateSettingKey))
	if err != nil {
		// Never price from a partially decoded legacy record. These clean fields
		// are only an editing template; the error keeps checkout paused until save.
		draft := DefaultVerifiedRateConfig()
		draft.Enabled = strings.EqualFold(strings.TrimSpace(get("rate.mode")), RateModeAuto)
		draft.SourceProfile = freeRateProfile
		if normalizeRateKey(get("epay.default_currency")) == "usd" {
			draft.Currency = "usd"
		}
		return draft, fmt.Errorf("legacy USDT pricing needs review")
	}
	wasDual := c.Enabled
	auto := strings.EqualFold(strings.TrimSpace(get("rate.mode")), RateModeAuto)
	if !auto || !wasDual {
		// A disabled verified policy never selected the old fixed billing currency.
		c.Currency = normalizeRateKey(get("epay.default_currency"))
		if c.Currency == "" {
			c.Currency = "cny"
		}
		if c.CMCAPIKey == "" && c.CoinGeckoAPIKey == "" {
			c.SourceProfile = freeRateProfile
		}
	}
	c.Enabled = auto
	if auto && !wasDual {
		c.SourceProfile = freeRateProfile
		c.MinPrice, c.MaxPrice = 0, 0
	}
	if !auto || !wasDual {
		price := 0.0
		if rate := forcedRateFromTable(get("rate.forced_rate_list"), "usdt", c.Currency); positiveFinite(rate) && positiveFinite(1/rate) {
			price = 1 / rate
		} else if c.Currency == "usd" {
			price = 1
		}
		c.FallbackPrice = price
		c.FallbackEnabled = false
		c.FallbackExpiresAt = ""
	}
	return c, nil // An unconfigured legacy automatic policy stays paused until explicitly configured.
}

func fixedOrderQuote(c VerifiedRateConfig, base string) (float64, string) {
	if base != c.Currency || !positiveFinite(c.FallbackPrice) || !positiveFinite(1/c.FallbackPrice) {
		return 0, ""
	}
	rate := 1 / c.FallbackPrice
	raw, _ := json.Marshal(map[string]any{"mode": RateModeFixed, "coin": "usdt", "base": base, "rate": rate, "price": c.FallbackPrice})
	return rate, string(raw)
}

func (c VerifiedRateConfig) mode() string {
	if c.Enabled {
		return RateModeAuto
	}
	return RateModeFixed
}

// ValidateSavedPrice prevents switching off verification without a working fixed price.
func (c VerifiedRateConfig) ValidateSavedPrice() error {
	if !c.Enabled && (!positiveFinite(c.FallbackPrice) || !positiveFinite(1/c.FallbackPrice)) {
		return fmt.Errorf("a positive fixed USDT price is required")
	}
	return nil
}
