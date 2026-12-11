package config

import (
	"context"
	"time"
)

const (
	freeRateProfile = "free"
	dailyProvider   = "currency-api"
	marketProvider  = "coinxview"
)

type dailyFX struct {
	Rate       float64   `json:"cny_per_usd"`
	UpdatedAt  time.Time `json:"updated_at"`
	NextUpdate time.Time `json:"next_update"`
}

func (fx *dailyFX) valid(now time.Time) bool {
	return fx != nil && positiveFinite(fx.Rate) && !fx.UpdatedAt.IsZero() && !fx.UpdatedAt.After(now) && now.Before(fx.UpdatedAt.Add(MaxRateQuoteAge)) && fx.NextUpdate.After(fx.UpdatedAt) && !fx.NextUpdate.After(fx.UpdatedAt.Add(MaxRateQuoteAge))
}

// Source time always determines expiry. A second observation of the same
// daily file or market snapshot must never add another day or ten minutes.
func quoteExpiry(q ProviderQuote, cfg VerifiedRateConfig) time.Time {
	if cfg.SourceProfile == freeRateProfile && q.Provider == dailyProvider {
		return q.QuotedAt.Add(MaxRateQuoteAge)
	}
	end := q.QuotedAt.Add(time.Duration(cfg.MaxAgeSeconds) * time.Second)
	if cfg.SourceProfile == freeRateProfile && q.FX != nil {
		if fxEnd := q.FX.UpdatedAt.Add(MaxRateQuoteAge); fxEnd.Before(end) {
			return fxEnd
		}
	}
	return end
}

func fetchDailyUSDT(ctx context.Context, c VerifiedRateConfig, accepted ProviderQuote) (ProviderQuote, *quoteFailure) {
	now := rateNow().UTC()
	if accepted.Provider == dailyProvider && accepted.Currency == c.Currency && accepted.QuotedAt.Equal(now.Truncate(24*time.Hour)) && positiveFinite(accepted.Price) {
		return accepted, nil
	}
	q := ProviderQuote{Provider: dailyProvider, Currency: c.Currency}
	var failure *quoteFailure
	for _, base := range []string{DefaultRateAPIURL, DefaultRateFallbackURL} {
		var d struct {
			Date string             `json:"date"`
			USDT map[string]float64 `json:"usdt"`
		}
		// Reserve time for the official mirror even if the CDN stalls.
		attempt, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		e := providerJSON(attempt, base+"/usdt.json", "", "", nil, &d)
		cancel()
		if e == nil {
			day, err := time.Parse(time.DateOnly, d.Date)
			if err == nil && !day.After(now) && now.Before(day.Add(MaxRateQuoteAge)) && positiveFinite(d.USDT[c.Currency]) {
				q.Price = d.USDT[c.Currency]
				q.QuotedAt = day
				return q, nil
			}
			e = badQuote("invalid date or daily USDT price")
		}
		if failure == nil || e.Kind != "unavailable" {
			failure = e
		}
	}
	failure.Message = "currency-api: " + failure.Message
	return q, failure
}

func fetchFreeMarket(ctx context.Context, c VerifiedRateConfig, fx *dailyFX) (ProviderQuote, *quoteFailure) {
	q := ProviderQuote{Provider: marketProvider, Currency: c.Currency}
	var d struct {
		Updated int64 `json:"updated"`
		Data    struct {
			Symbol string  `json:"symbol"`
			Stable bool    `json:"stablecoin"`
			USD    float64 `json:"price_usd"`
		} `json:"data"`
	}
	e := providerJSON(ctx, "https://coinxview.com/api/v1/coins/USDT", "", "", nil, &d)
	if e != nil {
		e.Message = "CoinXview: " + e.Message
		return q, e
	}
	now := rateNow()
	if d.Data.Symbol != "USDT" || !d.Data.Stable || !positiveFinite(d.Data.USD) || d.Updated <= 0 || d.Updated > now.UnixMilli() {
		return q, badQuote("CoinXview: invalid USDT quote")
	}
	q.QuotedAt = time.UnixMilli(d.Updated).UTC()
	if !now.Before(quoteExpiry(q, c)) {
		return q, badQuote("CoinXview: expired market quote")
	}
	if c.Currency == "usd" {
		q.Price = d.Data.USD
		return q, nil
	}
	if !fx.valid(now) || !now.Before(fx.NextUpdate) {
		var f struct {
			Result  string             `json:"result"`
			Base    string             `json:"base_code"`
			Updated int64              `json:"time_last_update_unix"`
			Next    int64              `json:"time_next_update_unix"`
			Rates   map[string]float64 `json:"rates"`
		}
		if e := providerJSON(ctx, "https://open.er-api.com/v6/latest/USD", "", "", nil, &f); e != nil {
			e.Message = "ExchangeRate-API: " + e.Message
			return q, e
		}
		if f.Result != "success" || f.Base != "USD" || f.Updated <= 0 || f.Updated > now.Unix() || f.Next <= f.Updated || f.Next > f.Updated+int64(MaxRateQuoteAge/time.Second) {
			return q, badQuote("ExchangeRate-API: invalid USD snapshot")
		}
		fx = &dailyFX{Rate: f.Rates["CNY"], UpdatedAt: time.Unix(f.Updated, 0).UTC(), NextUpdate: time.Unix(f.Next, 0).UTC()}
		if !fx.valid(now) {
			return q, badQuote("ExchangeRate-API: invalid or expired USD/CNY quote")
		}
	}
	value := d.Data.USD * fx.Rate
	if !positiveFinite(value) {
		return q, badQuote("invalid combined USDT/CNY price")
	}
	q.FX = fx
	q.Price = value
	return q, nil
}
