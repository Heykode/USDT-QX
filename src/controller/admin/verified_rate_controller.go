package admin

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"

	"github.com/GMWalletApp/epusdt/config"
	"github.com/GMWalletApp/epusdt/model/data"
	"github.com/GMWalletApp/epusdt/util/constant"
	"github.com/labstack/echo/v4"
)

func (c *BaseAdminController) VerifiedRateStatus(ctx echo.Context) error {
	return c.SucJson(ctx, config.GetVerifiedRateStatus())
}

var pricingSaveMu sync.Mutex

// Blank credential inputs preserve stored credentials; they are never echoed.
// A single setting update publishes the complete policy atomically.
func (c *BaseAdminController) SaveVerifiedRateConfig(ctx echo.Context) error {
	pricingSaveMu.Lock()
	defer pricingSaveMu.Unlock()
	previous, err := config.GetVerifiedRateConfig()
	if err != nil {
		// An upgraded single-source installation can lack only the price guards.
		// Keep stored credentials and limits when the administrator completes them.
		if config.SettingsGetString == nil {
			return c.FailJson(ctx, constant.SettingItemErr)
		}
	}
	rawBody, err := io.ReadAll(io.LimitReader(ctx.Request().Body, 8193))
	if err != nil || len(rawBody) > 8192 {
		return c.FailJson(ctx, constant.SettingItemErr)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(rawBody, &fields) != nil || fields == nil {
		return c.FailJson(ctx, constant.SettingItemErr)
	}
	for _, v := range fields {
		if string(v) == "null" {
			return c.FailJson(ctx, constant.SettingItemErr)
		}
	}
	next := previous
	// Use the same JSON field matching as the policy decoder so any change
	// of denomination clears all inherited monetary values before the merge.
	unit := struct {
		Currency string `json:"currency"`
	}{previous.Currency}
	if json.Unmarshal(rawBody, &unit) != nil {
		return c.FailJson(ctx, constant.SettingItemErr)
	}
	if unit.Currency != previous.Currency {
		next.FallbackPrice, next.ReferencePrice, next.MinPrice, next.MaxPrice = 0, 0, 0, 0
		next.FallbackEnabled = false
		next.FallbackExpiresAt = ""
	}
	decoder := json.NewDecoder(bytes.NewReader(rawBody))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&next) != nil {
		return c.FailJson(ctx, constant.SettingItemErr)
	}
	next.CMCAPIKey = strings.TrimSpace(next.CMCAPIKey)
	next.CoinGeckoAPIKey = strings.TrimSpace(next.CoinGeckoAPIKey)
	if next.CMCAPIKey == "" {
		next.CMCAPIKey = previous.CMCAPIKey
	}
	if next.CoinGeckoAPIKey == "" {
		next.CoinGeckoAPIKey = previous.CoinGeckoAPIKey
	}
	if config.ValidateVerifiedRateConfig(next) != nil || next.ValidateSavedPrice() != nil {
		return c.FailJson(ctx, constant.SettingItemErr)
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return c.FailJson(ctx, constant.SettingItemErr)
	}
	if err = data.SetSetting("rate", config.VerifiedRateSettingKey, string(raw), "json"); err != nil {
		return c.FailJson(ctx, constant.SystemErr)
	}
	return c.SucJson(ctx, config.GetVerifiedRateStatus())
}
func (c *BaseAdminController) RefreshVerifiedRate(ctx echo.Context) error {
	return c.SucJson(ctx, config.RefreshVerifiedRate())
}
