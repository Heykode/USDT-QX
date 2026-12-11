package data

import (
	"testing"
	"time"

	"github.com/GMWalletApp/epusdt/config"
	"github.com/GMWalletApp/epusdt/internal/testutil"
	"github.com/GMWalletApp/epusdt/model/dao"
	"github.com/GMWalletApp/epusdt/model/mdb"
)

func TestRateCacheMigrationAndValidityRoundTrip(t *testing.T) {
	cleanup := testutil.SetupTestDatabases(t)
	defer cleanup()
	// Reproduce the v2.0.0 table before the new metadata is introduced.
	if err := dao.Mdb.Migrator().DropTable(&mdb.RateCache{}); err != nil {
		t.Fatal(err)
	}
	if err := dao.Mdb.Exec(`CREATE TABLE rate_cache (
		base text PRIMARY KEY, rates text, source_url text,
		last_success_at datetime, last_attempt_at datetime,
		last_refresh_ok numeric NOT NULL DEFAULT false, last_error text,
		created_at datetime, updated_at datetime
	)`).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := dao.Mdb.Exec(
		"INSERT INTO rate_cache (base,rates,source_url,last_success_at,last_attempt_at,last_refresh_ok) VALUES (?,?,?,?,?,?)",
		"cny", `{"usdt":0.125}`, "https://custom.test", now, now, true,
	).Error; err != nil {
		t.Fatal(err)
	}
	if err := dao.Mdb.AutoMigrate(&mdb.RateCache{}); err != nil {
		t.Fatal(err)
	}
	legacy, err := LoadRateCacheSnapshot("CNY")
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Rates["usdt"] != 0.125 || legacy.ExpiresAt != nil || legacy.QuoteDate != "" {
		t.Fatalf("migration changed old payload or invented validity: %+v", legacy)
	}
	config.RateCacheLoad = LoadRateCacheSnapshot
	config.RateCacheLoadAll = ListRateCacheSnapshots
	config.RateCacheSave = SaveRateCacheSnapshot
	if err := SetSetting("rate", "rate.api_url", "https://custom.test", "string"); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting("rate", "rate.mode", "auto", "string"); err != nil {
		t.Fatal(err)
	}
	if status := config.GetRateStatus(); len(status.Bases) != 1 || status.Bases[0].IsUsable {
		t.Fatalf("legacy payload should need refreshing: %+v", status)
	}
	for i := 1; i <= 2; i++ {
		expires := now.Add(time.Duration(i) * time.Hour)
		legacy.QuoteDate = now.Format(time.DateOnly)
		legacy.ExpiresAt = &expires
		legacy.Rates["usdt"] = float64(i) * 0.1
		if err := SaveRateCacheSnapshot(legacy); err != nil {
			t.Fatal(err)
		}
		config.ResetRateCacheRuntime()
		row, err := LoadRateCacheSnapshot("cny")
		if err != nil {
			t.Fatal(err)
		}
		if !row.LastRefreshOK || row.QuoteDate != legacy.QuoteDate || row.ExpiresAt == nil || !row.ExpiresAt.Equal(expires) || row.Rates["usdt"] != legacy.Rates["usdt"] {
			t.Fatalf("metadata lost on persistence/upsert/reload: %+v", row)
		}
	}
}

func TestUSDTUpgradeCopiesFixedPriceOnceAndProtectsBothPolicies(t *testing.T) {
	cleanup := testutil.SetupTestDatabases(t)
	defer cleanup()
	for k, v := range map[string]string{"rate.forced_rate_list": `{"cny":{"usdt":0.125,"usdc":0.14}}`, config.LegacyVerifiedRateSettingKey: `{"enabled":false,"currency":"usd","cmc_api_key":"test-old-key"}`} {
		if err := SetSetting("rate", k, v, "string"); err != nil {
			t.Fatal(err)
		}
	}
	if err := EnsureUSDTPricing(); err != nil {
		t.Fatal(err)
	}
	c, err := config.GetVerifiedRateConfig()
	if err != nil || c.Currency != "cny" || c.Enabled || c.FallbackPrice != 8 || c.CMCAPIKey != "test-old-key" {
		t.Fatal("did not preserve active fixed rate / stored credentials")
	}
	if config.GetRateForCoin("usdc", "cny") != 0.14 {
		t.Fatal("other token altered")
	}
	for _, key := range []string{config.LegacyVerifiedRateSettingKey, config.VerifiedRateSettingKey} {
		if !IsProtectedSettingKey(key) {
			t.Fatal("unprotected pricing key")
		}
	}
	if err := SetSetting("rate", "rate.forced_rate_list", `{"cny":{"usdt":0.25}}`, "json"); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting("rate", "rate.mode", "auto", "string"); err != nil {
		t.Fatal(err)
	}
	if err := EnsureUSDTPricing(); err != nil {
		t.Fatal(err)
	}
	if config.GetRateForCoin("usdt", "cny") != 0.125 || config.GetRateMode() != "fixed" {
		t.Fatal("restart or old editor repriced an order")
	}
	if GetSettingString(config.LegacyVerifiedRateSettingKey, "") == "" {
		t.Fatal("legacy policy removed")
	}
}
