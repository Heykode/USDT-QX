package service

import (
	"encoding/json"
	"testing"

	"github.com/GMWalletApp/epusdt/config"
	"github.com/GMWalletApp/epusdt/internal/testutil"
	"github.com/GMWalletApp/epusdt/model/data"
)

// New API applies its discount before passing the payable amount to this
// gateway. Changing the external quote must only affect newly created orders.
func TestQXFixedPriceUsesDiscountAndPreservesExistingOrder(t *testing.T) {
	cleanup := testutil.SetupTestDatabases(t)
	defer cleanup()
	if err := data.SetSetting("rate", "rate.forced_rate_list", `{"cny":{"usdt":0.125}}`, "json"); err != nil {
		t.Fatal(err)
	}
	if err := data.EnsureUSDTPricing(); err != nil {
		t.Fatal(err)
	}
	if _, err := data.AddWalletAddress("qx-rate-test-wallet"); err != nil {
		t.Fatal(err)
	}
	first, err := CreateTransaction(newCreateTransactionRequest("discounted-fixed", 90), nil)
	if err != nil || first.ActualAmount != 11.25 {
		t.Fatalf("fixed: %+v %v", first, err)
	}
	cfg, err := config.GetVerifiedRateConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.FallbackPrice = 7.5
	raw, _ := json.Marshal(cfg)
	if err := data.SetSetting("rate", config.VerifiedRateSettingKey, string(raw), "json"); err != nil {
		t.Fatal(err)
	}
	second, err := CreateTransaction(newCreateTransactionRequest("updated-fixed", 90), nil)
	if err != nil || second.ActualAmount != 12 {
		t.Fatalf("updated: %+v %v", second, err)
	}
	config.ResetRateCacheRuntime()
	checkout, err := GetCheckoutCounterByTradeId(first.TradeId)
	if err != nil || checkout.ActualAmount != 11.25 || checkout.ReceiveAddress != first.ReceiveAddress || checkout.ConversionRate != "0.125" {
		t.Fatalf("existing checkout changed: %+v %v", checkout, err)
	}
	owner, err := data.GetTradeIdByWalletAddressAndAmountAndToken("tron", first.ReceiveAddress, "USDT", first.ActualAmount)
	if err != nil || owner != first.TradeId {
		t.Fatal("existing reservation changed")
	}
}
