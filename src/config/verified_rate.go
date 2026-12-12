package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"time"
)

const VerifiedRateSettingKey = "rate.usdt_pricing"

// All fields live in one setting so a policy and its credentials change atomically.
// This setting is never included in the generic settings-list response.
type VerifiedRateConfig struct {
	SourceProfile      string  `json:"source_profile,omitempty"` // empty preserves existing keyed policies and their cache IDs
	Enabled            bool    `json:"enabled"`
	Currency           string  `json:"currency"`
	CMCAPIKey          string  `json:"cmc_api_key,omitempty"`
	CoinGeckoAPIKey    string  `json:"coingecko_api_key,omitempty"`
	CoinGeckoPlan      string  `json:"coingecko_plan"`
	MinPrice           float64 `json:"min_price"`
	MaxPrice           float64 `json:"max_price"`
	MaxSpreadPercent   float64 `json:"max_spread_percent"`
	RefreshSeconds     int     `json:"refresh_seconds"`
	MaxAgeSeconds      int     `json:"max_age_seconds"`
	MaxTimeSkewSeconds int     `json:"max_time_skew_seconds"`
	FallbackEnabled    bool    `json:"fallback_enabled"`
	FallbackPrice      float64 `json:"fallback_price"`      // billing currency per USDT
	FallbackExpiresAt  string  `json:"fallback_expires_at"` // optional RFC3339 deadline
}

func DefaultVerifiedRateConfig() VerifiedRateConfig {
	return VerifiedRateConfig{Currency: "cny", CoinGeckoPlan: "pro", MaxSpreadPercent: 1, RefreshSeconds: 300, MaxAgeSeconds: 600, MaxTimeSkewSeconds: 180}
}

func ParseVerifiedRateConfig(raw string) (VerifiedRateConfig, error) {
	cfg := DefaultVerifiedRateConfig()
	if strings.TrimSpace(raw) == "" {
		return cfg, nil
	}
	if strings.TrimSpace(raw) == "null" {
		return cfg, fmt.Errorf("invalid verified rate configuration")
	}
	if err := DecodeVerifiedRateConfig(strings.NewReader(raw), &cfg); err != nil {
		return cfg, err
	}
	return cfg, ValidateVerifiedRateConfig(cfg)
}

func DecodeVerifiedRateConfig(r io.Reader, cfg *VerifiedRateConfig) error {
	// Read pre-upgrade policies without reapplying the retired price checks.
	input := struct {
		*VerifiedRateConfig
		ReferencePrice json.RawMessage `json:"reference_price"`
		MaxJumpPercent json.RawMessage `json:"max_jump_percent"`
	}{VerifiedRateConfig: cfg}
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil {
		return fmt.Errorf("invalid verified rate configuration")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("invalid verified rate configuration")
	}
	return nil
}

func ValidateVerifiedRateConfig(c VerifiedRateConfig) error {
	if c.FallbackPrice < 0 || (c.FallbackPrice != 0 && (!positiveFinite(c.FallbackPrice) || !positiveFinite(1/c.FallbackPrice))) {
		return fmt.Errorf("invalid fixed USDT price")
	}
	if c.FallbackExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, c.FallbackExpiresAt); err != nil {
			return fmt.Errorf("invalid fixed fallback expiry")
		}
	}
	if c.Enabled && c.FallbackEnabled && (!positiveFinite(c.FallbackPrice) || !positiveFinite(1/c.FallbackPrice) || c.FallbackPrice < c.MinPrice || c.FallbackPrice > c.MaxPrice) {
		return fmt.Errorf("fixed fallback price must be positive and within administrator limits")
	}
	if c.Currency != "cny" && c.Currency != "usd" {
		return fmt.Errorf("currency must be cny or usd")
	}
	if c.SourceProfile != "" && c.SourceProfile != freeRateProfile {
		return fmt.Errorf("unknown rate source profile")
	}
	if c.CoinGeckoPlan != "pro" && c.CoinGeckoPlan != "demo" {
		return fmt.Errorf("CoinGecko plan must be pro or demo")
	}
	for _, key := range []string{c.CMCAPIKey, c.CoinGeckoAPIKey} {
		if len(key) > 256 || strings.ContainsAny(key, "\r\n\t ") {
			return fmt.Errorf("invalid API key format")
		}
	}
	if !positiveFinite(c.MaxSpreadPercent) || c.MaxSpreadPercent > 5 {
		return fmt.Errorf("spread must be >0 and <=5 percent")
	}
	if c.RefreshSeconds < 60 || c.RefreshSeconds > 600 || c.MaxAgeSeconds < c.RefreshSeconds || c.MaxAgeSeconds > 1800 || (c.SourceProfile != freeRateProfile && (c.MaxTimeSkewSeconds < 1 || c.MaxTimeSkewSeconds > c.MaxAgeSeconds)) {
		return fmt.Errorf("invalid refresh, maximum age or time skew (seconds)")
	}
	if !c.Enabled {
		return nil
	}
	if c.SourceProfile != freeRateProfile && (c.CMCAPIKey == "" || c.CoinGeckoAPIKey == "") {
		return fmt.Errorf("both provider API keys are required")
	}
	if !positiveFinite(c.MinPrice) || !positiveFinite(c.MaxPrice) || c.MinPrice >= c.MaxPrice {
		return fmt.Errorf("set a positive price range with the minimum below the maximum")
	}
	return nil
}

func GetVerifiedRateConfig() (VerifiedRateConfig, error) {
	if SettingsGetString == nil {
		return VerifiedRateConfig{}, fmt.Errorf("USDT settings unavailable")
	}
	if raw := SettingsGetString(VerifiedRateSettingKey); raw != "" {
		return ParseVerifiedRateConfig(raw)
	}
	c, err := InitialUSDTPolicy(SettingsGetString)
	if err != nil {
		return c, err
	}
	return c, ValidateVerifiedRateConfig(c)
}

func verifiedConfigID(c VerifiedRateConfig) string {
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type ProviderQuote struct {
	Provider string    `json:"provider"`
	Currency string    `json:"currency"`
	Price    float64   `json:"price"` // base currency per USDT, never the reciprocal
	QuotedAt time.Time `json:"quoted_at"`
	FX       *dailyFX  `json:"fx,omitempty"` // USD/CNY component, only used by free CNY checks
}

type VerifiedRateState struct {
	Base            string        `json:"base"`
	ConfigID        string        `json:"config_id"`
	Primary         ProviderQuote `json:"primary"` // last ACCEPTED quotes; never overwritten by bad data
	Check           ProviderQuote `json:"check"`
	ObservedPrimary ProviderQuote `json:"observed_primary"`
	ObservedCheck   ProviderQuote `json:"observed_check"`
	SpreadPercent   float64       `json:"spread_percent"`
	AcceptedAt      time.Time     `json:"accepted_at"`
	ExpiresAt       time.Time     `json:"expires_at"`
	LastAttemptAt   time.Time     `json:"last_attempt_at"`
	Paused          bool          `json:"paused"`
	LastError       string        `json:"last_error"`
	FailureKind     string        `json:"failure_kind"`
	LastAlertAt     time.Time     `json:"last_alert_at"`
}

var (
	VerifiedRateLoad   func(base string) (VerifiedRateState, bool, error)
	VerifiedRateSave   func(VerifiedRateState) error
	VerifiedRateAlert  func(string)
	verifiedRateMu     sync.Mutex
	verifiedRateMemory = map[string]VerifiedRateState{}
)

func resetVerifiedRateMemory() {
	verifiedRateMu.Lock()
	defer verifiedRateMu.Unlock()
	verifiedRateMemory = map[string]VerifiedRateState{}
}

// GetPaymentRate returns the conversion rate and the exact audit snapshot used
// by this call. Callers must store that snapshot with the newly created order.
func GetPaymentRate(coin, base string) (float64, string) {
	coin, base = normalizeRateKey(coin), normalizeRateKey(base)
	if coin == "usdt" {
		cfg, err := GetVerifiedRateConfig()
		if err != nil {
			return 0, ""
		}
		if cfg.Enabled {
			return verifiedPaymentRate(coin, base, cfg)
		}
		return fixedOrderQuote(cfg, base)
	}
	// Other tokens retain their previous gateway policy; USDT can never enter it.
	mode := legacyRateMode()
	if mode == RateModeAuto && SettingsGetString != nil {
		old, err := ParseVerifiedRateConfig(SettingsGetString(LegacyVerifiedRateSettingKey))
		if err != nil || old.Enabled {
			return 0, ""
		}
	}
	rate := getLegacyRateForCoin(coin, base, mode)
	if !positiveFinite(rate) {
		return 0, ""
	}
	raw, _ := json.Marshal(map[string]any{"mode": mode, "coin": coin, "base": base, "rate": rate})
	return rate, string(raw)
}

func verifiedPaymentRate(coin, base string, cfg VerifiedRateConfig) (float64, string) {
	if coin != "usdt" || base != cfg.Currency {
		return 0, ""
	} // never fall back to unverified pairs (including USD 1:1)
	// Keyed fallback preserves its original forced refresh. Free sources reuse
	// healthy quotes on their own schedules; a previous fallback never sticks.
	state, err := refreshVerifiedRate(cfg, false, true)
	if err != nil || GetRateMode() != RateModeAuto {
		return 0, ""
	}
	if !verifiedStateUsable(state, cfg, rateNow()) {
		return fixedFallbackRate(state, cfg, rateNow())
	}
	rate := 1 / settlementPrice(state, cfg)
	raw, _ := json.Marshal(struct {
		Mode    string            `json:"mode"`
		Profile string            `json:"source_profile,omitempty"`
		Coin    string            `json:"coin"`
		Rate    float64           `json:"rate"`
		State   VerifiedRateState `json:"verification"`
	}{"auto_verified", cfg.SourceProfile, "usdt", rate, state})
	return rate, string(raw)
}

func fallbackUsable(s VerifiedRateState, cfg VerifiedRateConfig, now time.Time) bool {
	current, err := GetVerifiedRateConfig()
	if err != nil || !current.Enabled || !cfg.FallbackEnabled || GetRateMode() != RateModeAuto ||
		verifiedConfigID(current) != verifiedConfigID(cfg) || s.ConfigID != verifiedConfigID(cfg) ||
		s.LastAttemptAt.IsZero() || s.FailureKind == "storage" ||
		!positiveFinite(cfg.FallbackPrice) || !positiveFinite(1/cfg.FallbackPrice) {
		return false
	}
	if cfg.FallbackExpiresAt != "" {
		expiry, err := time.Parse(time.RFC3339, cfg.FallbackExpiresAt)
		if err != nil || !now.Before(expiry) {
			return false
		}
	}
	return true
}

func fixedFallbackRate(s VerifiedRateState, cfg VerifiedRateConfig, now time.Time) (float64, string) {
	if !fallbackUsable(s, cfg, now) {
		return 0, ""
	}
	reason := s.LastError
	if reason == "" {
		reason = "no usable verified quote"
	}
	raw, err := json.Marshal(map[string]any{
		"mode": "fixed_fallback", "coin": "usdt", "base": cfg.Currency,
		"rate": 1 / cfg.FallbackPrice, "price": cfg.FallbackPrice,
		"expires_at": cfg.FallbackExpiresAt, "decided_at": now,
		"fallback_reason": reason, "verification": s,
	})
	if err != nil {
		return 0, ""
	}
	return 1 / cfg.FallbackPrice, string(raw)
}

const verifiedRateRetryDelay = time.Minute

func nextVerifiedCheck(cfg VerifiedRateConfig, state VerifiedRateState, now time.Time) time.Time {
	if state.LastAttemptAt.IsZero() || state.LastAttemptAt.After(now) {
		return now
	}
	if state.FailureKind != "" {
		return state.LastAttemptAt.Add(verifiedRateRetryDelay)
	}
	next := state.LastAttemptAt.Add(time.Duration(cfg.RefreshSeconds) * time.Second)
	if state.ExpiresAt.Before(next) {
		return state.ExpiresAt
	}
	return next
}

// Serialized refreshes avoid publishing out of order and collapse concurrent
// order requests. Refresh is synchronous when due: detected anomalies cannot
// leak through a stale-while-revalidate return path.
func refreshVerifiedRate(cfg VerifiedRateConfig, force, forPayment bool) (VerifiedRateState, error) {
	startedAt := rateNow()
	verifiedRateMu.Lock()
	defer verifiedRateMu.Unlock()
	id := verifiedConfigID(cfg)
	state := VerifiedRateState{Base: cfg.Currency, ConfigID: id}
	if cached, ok := verifiedRateMemory[cfg.Currency]; ok {
		state = cached
	} else if VerifiedRateLoad != nil {
		loaded, found, err := VerifiedRateLoad(cfg.Currency)
		if err != nil {
			return state, fmt.Errorf("cannot load verified quote state")
		}
		if found {
			state = loaded
		}
	}
	if state.ConfigID != id {
		state = VerifiedRateState{Base: cfg.Currency, ConfigID: id}
	}
	current, err := GetVerifiedRateConfig()
	if err != nil || !current.Enabled || verifiedConfigID(current) != id {
		return state, fmt.Errorf("verified rate configuration changed")
	}
	now := rateNow()
	force = force || (forPayment && cfg.FallbackEnabled && cfg.SourceProfile != freeRateProfile)
	retryFallback := forPayment && cfg.SourceProfile == freeRateProfile && cfg.FallbackEnabled && state.FailureKind != "" && (state.Paused || !now.Before(state.ExpiresAt))
	if (force || retryFallback) && state.LastAttemptAt.After(startedAt) && state.FailureKind != "storage" {
		return state, nil
	}
	if !force && !retryFallback && now.Before(nextVerifiedCheck(cfg, state, now)) {
		return state, nil
	}

	primary, check, fetchErr := fetchVerifiedQuotes(cfg, state)
	now = rateNow()
	current, err = GetVerifiedRateConfig()
	if err != nil || !current.Enabled || verifiedConfigID(current) != id {
		return state, fmt.Errorf("verified rate configuration changed; response discarded")
	}
	state.LastAttemptAt = now
	state.ObservedPrimary, state.ObservedCheck = primary, check
	state.SpreadPercent = 0
	if positiveFinite(primary.Price) && positiveFinite(check.Price) {
		state.SpreadPercent = priceSpread(primary.Price, check.Price)
	}
	if fetchErr == nil {
		fetchErr = validateVerifiedQuotes(primary, check, state, cfg, now)
	}
	previous := state
	if fetchErr != nil {
		state.LastError = fetchErr.Message
		state.FailureKind = fetchErr.Kind
		// Network/429/5xx failure may use a SHORT, previously verified quote.
		// Any malformed quote or conflicting price pauses even an unexpired quote.
		if fetchErr.Kind != "unavailable" {
			state.Paused = true
		}
	} else {
		state.Primary, state.Check = primary, check
		state.AcceptedAt = now
		state.ExpiresAt = quoteExpiry(primary, cfg)
		if end := quoteExpiry(check, cfg); end.Before(state.ExpiresAt) {
			state.ExpiresAt = end
		}
		state.Paused = false
		state.FailureKind = ""
		state.LastError = ""
	}
	alert := state.LastError != "" && (state.LastAlertAt.IsZero() || now.Sub(state.LastAlertAt) >= 15*time.Minute)
	if alert {
		state.LastAlertAt = now
	}
	if VerifiedRateSave == nil || VerifiedRateSave(state) != nil {
		// Never expose an unpersisted accepted quote. Also remember a failed safety
		// write in memory so a subsequent read cannot silently revive the old cache.
		previous.Paused = true
		previous.FailureKind = "storage"
		previous.LastError = "cannot persist verified quote state"
		previous.LastAttemptAt = now
		verifiedRateMemory[cfg.Currency] = previous
		return previous, fmt.Errorf("cannot persist verified quote state")
	}
	verifiedRateMemory[cfg.Currency] = state
	if alert && VerifiedRateAlert != nil {
		VerifiedRateAlert("USDT " + strings.ToUpper(cfg.Currency) + " rate alert: " + state.LastError)
	}
	return state, nil
}

type quoteFailure struct {
	Kind    string
	Message string
}

func badQuote(message string) *quoteFailure { return &quoteFailure{"invalid_quote", message} }
func positiveFinite(v float64) bool         { return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) }
func priceSpread(a, b float64) float64 {
	spread := math.Abs(a-b) / math.Min(a, b) * 100
	// Keep rejected observations serializable so even a huge finite quote can
	// durably pause the engine. The cap still exceeds every allowed threshold.
	if math.IsInf(spread, 0) || math.IsNaN(spread) {
		return math.MaxFloat64
	}
	return spread
}
func validateVerifiedQuotes(p, q ProviderQuote, previous VerifiedRateState, c VerifiedRateConfig, now time.Time) *quoteFailure {
	for _, v := range []ProviderQuote{p, q} {
		if failure := validateProviderQuote(v, c, now); failure != nil {
			return failure
		}
	}
	if c.SourceProfile == freeRateProfile && (p.Provider != dailyProvider || q.Provider != marketProvider) {
		return badQuote("unexpected free rate providers")
	}
	if c.SourceProfile != freeRateProfile && math.Abs(p.QuotedAt.Sub(q.QuotedAt).Seconds()) > float64(c.MaxTimeSkewSeconds) {
		return badQuote("provider timestamps are too far apart")
	}
	// Decimal input prices can land a few float ulps above an exact 1% boundary.
	if priceSpread(p.Price, q.Price) > c.MaxSpreadPercent+1e-12 {
		return &quoteFailure{"price_conflict", "provider prices disagree"}
	}
	if positiveFinite(previous.Primary.Price) {
		if p.QuotedAt.Before(previous.Primary.QuotedAt) || q.QuotedAt.Before(previous.Check.QuotedAt) {
			return badQuote("provider timestamp moved backwards")
		}
		if q.FX != nil && previous.Check.FX != nil && q.FX.UpdatedAt.Before(previous.Check.FX.UpdatedAt) {
			return badQuote("FX timestamp moved backwards")
		}
	}
	return nil
}

func verifiedStateUsable(s VerifiedRateState, c VerifiedRateConfig, now time.Time) bool {
	current, err := GetVerifiedRateConfig()
	return err == nil && current.Enabled && verifiedConfigID(current) == s.ConfigID && s.ConfigID == verifiedConfigID(c) && !s.Paused && !s.AcceptedAt.IsZero() && !s.AcceptedAt.After(now) && now.Before(s.ExpiresAt) && positiveFinite(s.Primary.Price) && validateVerifiedQuotes(s.Primary, s.Check, VerifiedRateState{}, c, now) == nil
}

type VerifiedRateStatus struct {
	AsOf        time.Time  `json:"as_of"`
	NextCheckAt *time.Time `json:"next_check_at,omitempty"`
	UsablePrice float64    `json:"usable_price,omitempty"` // billing currency per USDT; never an unverified fallback

	Config                 VerifiedRateConfig `json:"config"`
	Mode                   string             `json:"mode"`
	CMCKeyConfigured       bool               `json:"cmc_key_configured"`
	CoinGeckoKeyConfigured bool               `json:"coingecko_key_configured"`
	State                  VerifiedRateState  `json:"state"`
	Usable                 bool               `json:"usable"`
	FallbackAvailable      bool               `json:"fallback_available"`
	Error                  string             `json:"error,omitempty"`
}

func GetVerifiedRateStatus() VerifiedRateStatus {
	cfg, err := GetVerifiedRateConfig()
	result := VerifiedRateStatus{AsOf: rateNow().UTC(), Config: cfg, Mode: cfg.mode(), CMCKeyConfigured: cfg.CMCAPIKey != "", CoinGeckoKeyConfigured: cfg.CoinGeckoAPIKey != ""}
	result.Config.CMCAPIKey = ""
	result.Config.CoinGeckoAPIKey = ""
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if !cfg.Enabled {
		rate, _ := fixedOrderQuote(cfg, cfg.Currency)
		result.Usable = rate > 0
		if result.Usable {
			result.UsablePrice = cfg.FallbackPrice
		}
		return result
	}
	verifiedRateMu.Lock()
	defer verifiedRateMu.Unlock()
	if s, ok := verifiedRateMemory[cfg.Currency]; ok {
		result.State = s
	} else if VerifiedRateLoad != nil {
		s, _, e := VerifiedRateLoad(cfg.Currency)
		if e != nil {
			result.Error = "cannot load verified quote state"
			result.AsOf = rateNow().UTC()
			result.NextCheckAt = timePointer(result.AsOf.Add(verifiedRateRetryDelay))
			return result
		}
		result.State = s
	}
	if result.State.ConfigID != verifiedConfigID(cfg) {
		result.State = VerifiedRateState{Base: cfg.Currency}
	}
	result.AsOf = rateNow().UTC()
	next := nextVerifiedCheck(cfg, result.State, result.AsOf)
	if next.Before(result.AsOf) {
		next = result.AsOf
	}
	result.NextCheckAt = timePointer(next)
	result.Usable = verifiedStateUsable(result.State, cfg, result.AsOf)
	if result.Usable {
		result.UsablePrice = settlementPrice(result.State, cfg)
	} else {
		result.FallbackAvailable = fallbackUsable(result.State, cfg, result.AsOf)
	}
	return result
}

func RefreshVerifiedRate(force bool) VerifiedRateStatus {
	cfg, err := GetVerifiedRateConfig()
	if err == nil && cfg.Enabled {
		_, err = refreshVerifiedRate(cfg, force, false)
	}
	result := GetVerifiedRateStatus()
	if err != nil {
		result.Error = err.Error()
	}
	return result
}

func validateProviderQuote(v ProviderQuote, c VerifiedRateConfig, now time.Time) *quoteFailure {

	if v.Currency != c.Currency || !positiveFinite(v.Price) || !positiveFinite(1/v.Price) {
		return badQuote("invalid currency or price")
	}
	// Future timestamps are not accepted; fetching again cannot extend source age.
	if v.QuotedAt.IsZero() || v.QuotedAt.After(now) || !now.Before(quoteExpiry(v, c)) {
		return badQuote(v.Provider + ": quote timestamp is stale or in the future")
	}
	if c.SourceProfile == freeRateProfile && v.Provider == marketProvider && c.Currency == "cny" && !v.FX.valid(now) {
		return badQuote("invalid or expired USD/CNY component")
	}
	if v.Price < c.MinPrice || v.Price > c.MaxPrice {
		return &quoteFailure{"price_range", v.Provider + ": price outside administrator limits"}
	}
	return nil
}

func verifiedSourceName(c VerifiedRateConfig) string {
	if c.SourceProfile == freeRateProfile {
		if c.Currency == "usd" {
			return "verified-usdt:currency-api+coinxview"
		}
		return "verified-usdt:currency-api+coinxview+exchangerate-api"
	}
	return "verified-usdt:coinmarketcap+coingecko"
}

func settlementPrice(s VerifiedRateState, c VerifiedRateConfig) float64 {
	if c.SourceProfile == freeRateProfile {
		return math.Min(s.Primary.Price, s.Check.Price)
	}
	return s.Primary.Price
}

func refreshVerifiedRateBase(base string, cfg VerifiedRateConfig, force bool) RateRefreshResult {
	base = normalizeRateKey(base)
	if base != cfg.Currency {
		return RateRefreshResult{Base: base, SourceURL: verifiedSourceName(cfg), Error: "unsupported verified billing currency"}
	}
	state, err := refreshVerifiedRate(cfg, force, false)
	usable := err == nil && verifiedStateUsable(state, cfg, rateNow())
	result := RateRefreshResult{Base: base, SourceURL: verifiedSourceName(cfg), OK: usable && state.LastError == "", Error: state.LastError}
	if err != nil {
		result.Error = err.Error()
	}
	if usable {
		result.Rates = map[string]float64{"usdt": 1 / settlementPrice(state, cfg)}
	}
	if !state.AcceptedAt.IsZero() {
		result.LastSuccessAt = timePointer(state.AcceptedAt)
	}
	if !state.LastAttemptAt.IsZero() {
		result.LastAttemptAt = timePointer(state.LastAttemptAt)
	}
	if !state.ExpiresAt.IsZero() {
		result.ExpiresAt = timePointer(state.ExpiresAt)
	}
	return result
}
func verifiedLegacyStatus() RateStatus {
	verified := GetVerifiedRateStatus()
	state := verified.State
	if !verified.Config.Enabled {
		base := RateBaseStatus{Base: verified.Config.Currency, SourceURL: "fixed", IsUsable: verified.Usable, LastRefreshOK: verified.Usable, LastError: verified.Error}
		if verified.Usable {
			rate, _ := fixedOrderQuote(verified.Config, base.Base)
			base.Rates = map[string]float64{"usdt": rate}
		}
		return RateStatus{Mode: RateModeFixed, APIURL: "fixed", Verified: &verified, Bases: []RateBaseStatus{base}}
	}
	base := RateBaseStatus{Base: verified.Config.Currency, SourceURL: verifiedSourceName(verified.Config), IsUsable: verified.Usable, IsStale: !verified.Usable || !rateNow().Before(state.AcceptedAt.Add(time.Duration(verified.Config.RefreshSeconds)*time.Second)), LastRefreshOK: !state.AcceptedAt.IsZero() && state.LastError == "" && verified.Error == "", LastError: state.LastError}
	if verified.Error != "" {
		base.LastError = verified.Error
	}
	if verified.Usable {
		base.Rates = map[string]float64{"usdt": 1 / verified.UsablePrice}
	}
	if !state.AcceptedAt.IsZero() {
		base.LastSuccessAt = timePointer(state.AcceptedAt)
	}
	if !state.LastAttemptAt.IsZero() {
		base.LastAttemptAt = timePointer(state.LastAttemptAt)
	}
	if !state.ExpiresAt.IsZero() {
		base.ExpiresAt = timePointer(state.ExpiresAt)
	}
	return RateStatus{Mode: verified.Mode, APIURL: verifiedSourceName(verified.Config), CacheTTLSeconds: verified.Config.RefreshSeconds, Bases: []RateBaseStatus{base}, Verified: &verified}
}
