package route

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GMWalletApp/epusdt/config"
	"github.com/GMWalletApp/epusdt/model/data"
)

func TestVerifiedRateAdminConfigProtectsCredentials(t *testing.T) {
	e, token := setupAdminTestEnv(t)
	path := "/admin/api/v1/settings/rate/verified"
	request := func(method, body, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	if r := request(http.MethodGet, "", ""); r.Code != 401 {
		t.Fatalf("unauthenticated status=%d", r.Code)
	}
	cfg := config.DefaultVerifiedRateConfig()
	cfg.Enabled = true
	cfg.CMCAPIKey = "test-cmc-secret"
	cfg.CoinGeckoAPIKey = "test-cg-secret"
	cfg.ReferencePrice = 7
	cfg.MinPrice = 6
	cfg.MaxPrice = 8
	b, _ := json.Marshal(cfg)
	r := request(http.MethodPut, string(b), token)
	if r.Code != 200 {
		t.Fatalf("save status=%d body=%s", r.Code, r.Body.String())
	}
	for _, rec := range []*httptest.ResponseRecorder{r, request(http.MethodGet, "", token), doGetAdmin(e, "/admin/api/v1/settings?group=rate", token), doGetAdmin(e, "/admin/api/v1/settings/rate/status", token)} {
		if strings.Contains(rec.Body.String(), "test-cmc-secret") || strings.Contains(rec.Body.String(), "test-cg-secret") {
			t.Fatal("API exposed keys")
		}
	}
	if rec := request(http.MethodPut, `{"cmc_api_key":"","coingecko_api_key":"","max_spread_percent":0.8}`, token); rec.Code != 200 {
		t.Fatal("update failed")
	}
	stored, _ := config.GetVerifiedRateConfig()
	if stored.CMCAPIKey != cfg.CMCAPIKey || stored.CoinGeckoAPIKey != cfg.CoinGeckoAPIKey || stored.MaxSpreadPercent != .8 {
		t.Fatal("blank fields overwrote credentials")
	}
	old := data.GetSettingString(config.VerifiedRateSettingKey, "")
	if rec := request(http.MethodPut, `{"max_spread_percent":0}`, token); rec.Code == 200 {
		t.Fatal("invalid policy accepted")
	}
	if data.GetSettingString(config.VerifiedRateSettingKey, "") != old {
		t.Fatal("invalid update modified live config")
	}
}

func TestUSDTPriceCannotBeAccidentallyReusedInAnotherCurrency(t *testing.T) {
	e, token := setupAdminTestEnv(t)
	path := "/admin/api/v1/settings/rate/verified"
	save := func(payload map[string]any) int { return doPutAdmin(e, path, payload, token).Code }
	if save(map[string]any{"enabled": false, "fallback_price": 7.5}) != 200 {
		t.Fatal("valid fixed price rejected")
	}
	for _, p := range []map[string]any{{"currency": "usd"}, {"Currency": "usd"}, {"fallback_price": 0}, {"enabled": true, "source_profile": "free"}} {
		if save(p) == 200 {
			t.Fatal("accepted incomplete or unsafe update", p)
		}
	}
	if config.GetRateForCoin("usdt", "cny") != 1/7.5 {
		t.Fatal("failed update changed fixed price")
	}
	if save(map[string]any{"currency": "usd", "fallback_price": 0.99}) != 200 || config.GetRateForCoin("usdt", "usd") != 1/0.99 {
		t.Fatal("could not explicitly set new currency price")
	}
}

func TestMalformedLegacyPolicyPausesPricingWithoutBlockingRepair(t *testing.T) {
	e, token := setupAdminTestEnv(t)
	const invalid = `{"enabled":false,"fallback_price":7,"currency":""}broken`
	if err := data.SetSetting("rate", config.LegacyVerifiedRateSettingKey, invalid, "json"); err != nil {
		t.Fatal(err)
	}
	if err := data.EnsureUSDTPricing(); err != nil {
		t.Fatal("admin startup blocked", err)
	}
	if cfg, err := config.GetVerifiedRateConfig(); err == nil || cfg.Currency != "cny" || cfg.FallbackPrice != 0 {
		t.Fatal("invalid legacy policy treated as usable")
	}
	if rate, _ := config.GetPaymentRate("usdt", "cny"); rate != 0 {
		t.Fatal("used partially decoded fixed price")
	}
	const path = "/admin/api/v1/settings/rate/verified"
	if r := doGetAdmin(e, path, token); r.Code != 200 || !strings.Contains(r.Body.String(), "legacy USDT pricing needs review") {
		t.Fatal("repair page cannot report reason")
	}
	if r := doPutAdmin(e, path, map[string]any{"enabled": false, "currency": "cny", "fallback_price": 8}, token); r.Code != 200 {
		t.Fatal("valid repair rejected", r.Code)
	}
	if err := data.EnsureUSDTPricing(); err != nil {
		t.Fatal(err)
	}
	if rate, _ := config.GetPaymentRate("usdt", "cny"); rate != 0.125 || data.GetSettingString(config.LegacyVerifiedRateSettingKey, "") != invalid {
		t.Fatal("explicit repair was not preserved across upgrade")
	}
}
