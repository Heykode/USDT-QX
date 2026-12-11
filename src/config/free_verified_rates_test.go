package config

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type freeFeed struct {
	*verifiedFixture
	day, fxDay, marketAt             time.Time
	daily, marketUSD, fxCNY          float64
	symbol                           string
	status                           int
	dailyCalls, marketCalls, fxCalls atomic.Int32
}

func setupFree(t *testing.T) *freeFeed {
	t.Helper()
	v := setupVerified(t)
	f := &freeFeed{verifiedFixture: v, day: v.now, fxDay: v.now, daily: 7.01, marketUSD: 1, fxCNY: 7, symbol: "USDT", status: 200}
	f.now = f.now.Add(22 * time.Hour)
	f.marketAt = f.now
	f.cfg.SourceProfile, f.cfg.CMCAPIKey, f.cfg.CoinGeckoAPIKey = freeRateProfile, "", ""
	installMockHTTPClient(t, func(r *http.Request) (*http.Response, error) {
		for _, h := range []string{"Authorization", "X-CMC_PRO_API_KEY", "x-cg-pro-api-key", "x-cg-demo-api-key"} {
			if r.Header.Get(h) != "" {
				t.Errorf("unnecessary credential sent to free feed: %s", h)
			}
		}
		var body string
		status := 200
		switch r.URL.String() {
		case DefaultRateAPIURL + "/usdt.json", DefaultRateFallbackURL + "/usdt.json":
			f.dailyCalls.Add(1)
			body = fmt.Sprintf(`{"date":%q,"usdt":{%q:%g}}`, f.day.Format(time.DateOnly), f.cfg.Currency, f.daily)
		case "https://coinxview.com/api/v1/coins/USDT":
			f.marketCalls.Add(1)
			status = f.status
			body = fmt.Sprintf(`{"updated":%d,"data":{"symbol":%q,"stablecoin":true,"price_usd":%g}}`, f.marketAt.UnixMilli(), f.symbol, f.marketUSD)
		case "https://open.er-api.com/v6/latest/USD":
			f.fxCalls.Add(1)
			body = fmt.Sprintf(`{"result":"success","base_code":"USD","time_last_update_unix":%d,"time_next_update_unix":%d,"rates":{"CNY":%g}}`, f.fxDay.Unix(), f.fxDay.Add(24*time.Hour).Unix(), f.fxCNY)
		default:
			t.Fatalf("unexpected endpoint %s", r.URL)
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	return f
}

func TestFreeRateCalendarAndOrderPrice(t *testing.T) {
	f := setupFree(t)
	// Existing saved keys must not be forwarded when the profile is switched.
	f.cfg.CMCAPIKey, f.cfg.CoinGeckoAPIKey = "old-secret-a", "old-secret-b"
	f.cfg.FallbackEnabled, f.cfg.FallbackPrice = true, 6.98
	rate, snap := GetPaymentRate("USDT", "CNY")
	if rate != 1.0/7 || !strings.Contains(snap, `"source_profile":"free"`) || strings.Contains(snap, "old-secret") {
		t.Fatalf("wrong initial quote: %g", rate)
	}
	f.now = f.now.Add(4 * time.Minute)
	if GetRateForCoin("usdt", "cny") != rate || f.marketCalls.Load() != 1 {
		t.Fatal("healthy within-interval quote fetched again")
	}
	f.now = f.now.Add(time.Minute)
	f.marketAt = f.now
	f.marketUSD = 1.003
	want := 1 / f.daily
	if got := GetRateForCoin("usdt", "cny"); got != want || f.marketCalls.Load() != 2 || f.dailyCalls.Load() != 1 || f.fxCalls.Load() != 1 {
		t.Fatalf("five-minute refresh: got %g, requests %d/%d/%d", got, f.marketCalls.Load(), f.dailyCalls.Load(), f.fxCalls.Load())
	}
	if got := verifiedLegacyStatus().Bases[0].Rates["usdt"]; got != want {
		t.Fatalf("status disagrees with order: %g", got)
	}
	f.day = f.day.Add(24 * time.Hour)
	f.fxDay = f.day
	f.now = f.day.Add(time.Minute)
	f.marketAt = f.now
	f.daily, f.fxCNY = 7.04, 7.06
	if GetRateForCoin("usdt", "cny") != 1/f.daily || f.dailyCalls.Load() != 2 || f.fxCalls.Load() != 2 {
		t.Fatal("did not fetch new day/FX period")
	}
	var audit struct {
		Rate float64 `json:"rate"`
	}
	if json.Unmarshal([]byte(snap), &audit) != nil || audit.Rate != rate {
		t.Fatal("original order snapshot changed")
	}
}

func TestFreeRateFreshnessAndBounds(t *testing.T) {
	tests := []struct {
		name   string
		change func(*freeFeed)
	}{
		{"daily expired", func(f *freeFeed) { f.day = f.day.Add(-48 * time.Hour) }},
		{"daily future", func(f *freeFeed) { f.day = f.day.Add(24 * time.Hour) }},
		{"FX expired", func(f *freeFeed) { f.fxDay = f.fxDay.Add(-48 * time.Hour) }},
		{"market expires exactly at ten minutes", func(f *freeFeed) { f.marketAt = f.now.Add(-10 * time.Minute) }},
		{"market future", func(f *freeFeed) { f.marketAt = f.now.Add(time.Millisecond) }},
		{"market missing timestamp", func(f *freeFeed) { f.marketAt = time.UnixMilli(0) }},
		{"wrong token", func(f *freeFeed) { f.symbol = "USDC" }},
		{"just above one percent", func(f *freeFeed) { f.daily = 7.07001 }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := setupFree(t)
			tc.change(f)
			if rate, _ := GetPaymentRate("usdt", "cny"); rate != 0 || !f.stored.Paused {
				t.Fatalf("accepted unchecked quote: %g", rate)
			}
		})
	}
	t.Run("exact one percent", func(t *testing.T) {
		f := setupFree(t)
		f.daily = 7.07
		if GetRateForCoin("usdt", "cny") != 1.0/7 {
			t.Fatal("rejected inclusive 1% threshold")
		}
	})
}

func TestFreeRateFallbackRetriedNextOrder(t *testing.T) {
	f := setupFree(t)
	f.cfg.FallbackEnabled, f.cfg.FallbackPrice = true, 6.95
	f.daily = 7.1
	if rate, snap := GetPaymentRate("usdt", "cny"); rate != 1/f.cfg.FallbackPrice || !strings.Contains(snap, `"fixed_fallback"`) {
		t.Fatalf("no per-order fallback: %g", rate)
	}
	f.daily = 6.99
	if rate, snap := GetPaymentRate("usdt", "cny"); rate != 1/f.daily || !strings.Contains(snap, `"auto_verified"`) || f.marketCalls.Load() != 2 {
		t.Fatalf("next order did not recheck both sources: %g", rate)
	}
}

func TestFreeRateOutageDoesNotExtendValidity(t *testing.T) {
	f := setupFree(t)
	if GetRateForCoin("usdt", "cny") == 0 {
		t.Fatal("missing initial quote")
	}
	expires := f.stored.ExpiresAt
	f.status = 503
	f.now = f.now.Add(5 * time.Minute)
	if GetRateForCoin("usdt", "cny") == 0 || !expires.Equal(f.stored.ExpiresAt) {
		t.Fatal("valid cache lost or renewed")
	}
	f.now = expires
	if GetRateForCoin("usdt", "cny") != 0 {
		t.Fatal("reused expired quote on outage")
	}
}

func TestFreeRateUSDUsesMarketWithoutFiatFeed(t *testing.T) {
	f := setupFree(t)
	f.cfg.Currency = "usd"
	f.cfg.MinPrice, f.cfg.MaxPrice, f.cfg.ReferencePrice = .95, 1.05, 1
	f.daily, f.marketUSD = .999, 1.001
	if GetRateForCoin("usdt", "usd") != 1/f.daily || f.fxCalls.Load() != 0 {
		t.Fatal("USD quote used fixed peg or unnecessary CNY feed")
	}
}

func TestUnifiedSwitchSelectsFixedOrDualWithoutLegacySwitch(t *testing.T) {
	f := setupFree(t)
	prev := SettingsGetString
	SettingsGetString = func(k string) string {
		if k == "rate.mode" {
			return "fixed"
		}
		return prev(k)
	}
	f.cfg.FallbackPrice = 7.5
	f.cfg.FallbackEnabled = false
	for _, tc := range []struct {
		on    bool
		want  float64
		mode  string
		calls int32
	}{{false, 1 / 7.5, "fixed", 0}, {true, 1.0 / 7, "auto_verified", 1}, {false, 1 / 7.5, "fixed", 1}} {
		f.cfg.Enabled = tc.on
		rate, raw := GetPaymentRate("USDT", "CNY")
		if rate != tc.want || !strings.Contains(raw, `"mode":"`+tc.mode+`"`) || f.marketCalls.Load() != tc.calls {
			t.Fatalf("switch=%v: rate=%v calls=%v", tc.on, rate, f.marketCalls.Load())
		}
		if v := GetRateStatus(); v.Mode != f.cfg.mode() || v.Bases[0].Rates["usdt"] != tc.want {
			t.Fatalf("mode/status differs from checkout: %+v", v)
		}
	}
	if rate, _ := GetPaymentRate("usdt", "usd"); rate != 0 {
		t.Fatal("used CNY fixed price for USD order")
	}
}

func TestRateUpgradePreservesVerifiedStateIdentityAndRequiresReviewForSingleSource(t *testing.T) {
	f := setupFree(t)
	f.cfg.FallbackPrice = 0
	raw, _ := json.Marshal(f.cfg)
	old := map[string]string{"rate.mode": "auto", "rate.forced_rate_list": `{"cny":{"usdt":0.125}}`, LegacyVerifiedRateSettingKey: string(raw)}
	get := func(k string) string { return old[k] }
	migrated, err := InitialUSDTPolicy(get)
	if err != nil || verifiedConfigID(migrated) != verifiedConfigID(f.cfg) {
		t.Fatal("upgrade lost an existing pause or trusted quote")
	}
	f.cfg.Enabled = false
	f.cfg.FallbackEnabled = true
	f.cfg.FallbackPrice = 7
	raw, _ = json.Marshal(f.cfg)
	old[LegacyVerifiedRateSettingKey] = string(raw)
	migrated, err = InitialUSDTPolicy(get)
	if err != nil || !migrated.Enabled || migrated.FallbackEnabled || migrated.FallbackPrice != 8 || migrated.SourceProfile != "free" || ValidateVerifiedRateConfig(migrated) == nil {
		t.Fatal("old single-source configuration was silently priced")
	}
}

func TestAdminPriceOnlyAdvertisesUsableQuotes(t *testing.T) {
	f := setupFree(t)
	f.cfg.FallbackEnabled, f.cfg.FallbackPrice = true, 6.95
	if r, _ := GetPaymentRate("usdt", "cny"); r != 1.0/7 {
		t.Fatal("expected lower automatic price")
	}
	if s := GetVerifiedRateStatus(); !s.Usable || s.UsablePrice != 7 || !s.AsOf.Equal(f.now) {
		t.Fatal("status disagrees with order")
	}
	f.marketUSD = 1.018
	if r := RefreshRateBase("cny", true); r.OK || len(r.Rates) != 0 {
		t.Fatal("conflicting refresh published a historic rate")
	}
	s := GetRateStatus()
	if s.Verified.UsablePrice != 0 || !s.Verified.FallbackAvailable || s.Verified.State.Check.Price != 7 || len(s.Bases[0].Rates) != 0 {
		t.Fatal("paused quote was published as usable, or its audit was lost")
	}
	if rate, raw := GetPaymentRate("usdt", "cny"); rate != 1/6.95 || !strings.Contains(raw, `"fixed_fallback"`) {
		t.Fatal("fallback mismatch")
	}
	f.marketUSD = 1
	if r, _ := GetPaymentRate("usdt", "cny"); r != 1.0/7 {
		t.Fatal("order did not recover")
	}
	f.now = f.stored.ExpiresAt
	if s := GetRateStatus(); s.Verified.UsablePrice != 0 || len(s.Bases[0].Rates) != 0 {
		t.Fatal("expired price presented as usable")
	}
}
