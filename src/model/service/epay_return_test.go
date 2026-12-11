package service

import (
	"net/url"
	"testing"

	"github.com/GMWalletApp/epusdt/config"
	"github.com/GMWalletApp/epusdt/internal/testutil"
	"github.com/GMWalletApp/epusdt/model/dao"
	"github.com/GMWalletApp/epusdt/model/mdb"
	"github.com/GMWalletApp/epusdt/util/constant"
	"github.com/GMWalletApp/epusdt/util/sign"
)

func TestBuildPublicRedirectURLRewritesOnlyEpayOrders(t *testing.T) {
	cleanup := testutil.SetupTestDatabases(t)
	defer cleanup()

	epayOrder := &mdb.Orders{
		TradeId:     "trade_epay_redirect",
		PaymentType: mdb.PaymentTypeEpay,
		RedirectUrl: "https://merchant.example/return",
	}
	wantRedirect := config.GetAppUri() + "/pay/return/trade_epay_redirect"
	if got := buildPublicRedirectURL(epayOrder); got != wantRedirect {
		t.Fatalf("epay redirect_url = %q, want internal return route", got)
	}

	gmpayOrder := &mdb.Orders{
		TradeId:     "trade_gmpay_redirect",
		PaymentType: mdb.PaymentTypeGmpay,
		RedirectUrl: "https://merchant.example/return",
	}
	if got := buildPublicRedirectURL(gmpayOrder); got != "https://merchant.example/return" {
		t.Fatalf("gmpay redirect_url = %q, want merchant raw redirect_url", got)
	}

	if got := buildPublicRedirectURL(&mdb.Orders{TradeId: "trade_empty", PaymentType: mdb.PaymentTypeEpay}); got != "" {
		t.Fatalf("empty redirect_url = %q, want empty", got)
	}
}

func TestBuildEPayResultParamsUsesOriginalType(t *testing.T) {
	params, err := BuildEPayResultParams(&mdb.Orders{
		TradeId:  "trade_epay_params",
		OrderId:  "order_epay_params",
		Name:     "VIP",
		Amount:   1,
		EpayType: "usdt.tron",
	}, &mdb.ApiKey{
		Pid:       "1001",
		SecretKey: "epay-secret",
	})
	if err != nil {
		t.Fatalf("BuildEPayResultParams(): %v", err)
	}

	expected := map[string]string{
		"pid":          "1001",
		"trade_no":     "trade_epay_params",
		"out_trade_no": "order_epay_params",
		"type":         "usdt.tron",
		"name":         "VIP",
		"money":        "1.0000",
		"trade_status": "TRADE_SUCCESS",
		"sign_type":    "MD5",
	}
	for key, want := range expected {
		if got := params[key]; got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}

	signParams := map[string]interface{}{
		"pid":          params["pid"],
		"trade_no":     params["trade_no"],
		"out_trade_no": params["out_trade_no"],
		"type":         params["type"],
		"name":         params["name"],
		"money":        params["money"],
		"trade_status": params["trade_status"],
	}
	wantSign, err := sign.Get(signParams, "epay-secret")
	if err != nil {
		t.Fatalf("sign.Get(): %v", err)
	}
	if got := params["sign"]; got != wantSign {
		t.Fatalf("sign = %q, want %q", got, wantSign)
	}
}

func TestBuildEPayResultParamsFallsBackToAlipayWhenTypeMissing(t *testing.T) {
	params, err := BuildEPayResultParams(&mdb.Orders{
		TradeId: "trade_epay_fallback",
		OrderId: "order_epay_fallback",
		Name:    "VIP",
		Amount:  1,
	}, &mdb.ApiKey{
		Pid:       "1001",
		SecretKey: "epay-secret",
	})
	if err != nil {
		t.Fatalf("BuildEPayResultParams(): %v", err)
	}
	if got := params["type"]; got != "alipay" {
		t.Fatalf("type = %q, want alipay", got)
	}
}

func TestResolveEPayReturnForPaidChildUsesMerchantParentOrder(t *testing.T) {
	cleanup := testutil.SetupTestDatabases(t)
	defer cleanup()

	apiKey := &mdb.ApiKey{
		Name:      "epay-return-parent",
		Pid:       "9301",
		SecretKey: "epay-return-parent-secret",
		Status:    mdb.ApiKeyStatusEnable,
	}
	if err := dao.Mdb.Create(apiKey).Error; err != nil {
		t.Fatalf("create api key: %v", err)
	}
	parent := &mdb.Orders{
		TradeId:     "epay-return-parent-trade",
		OrderId:     "newapi-original-order",
		Amount:      70,
		Currency:    "CNY",
		Status:      mdb.StatusPaySuccess,
		EpayType:    "usdt.bsc",
		PaymentType: mdb.PaymentTypeEpay,
		RedirectUrl: "https://newapi.example/pay/return",
		ApiKeyID:    apiKey.ID,
	}
	if err := dao.Mdb.Create(parent).Error; err != nil {
		t.Fatalf("create parent order: %v", err)
	}
	child := &mdb.Orders{
		TradeId:       "epay-return-child-trade",
		OrderId:       "epay-return-child-trade",
		ParentTradeId: parent.TradeId,
		Amount:        parent.Amount,
		Currency:      parent.Currency,
		Status:        mdb.StatusPaySuccess,
		PaymentType:   mdb.PaymentTypeEpay,
		EpayType:      "usdt.bsc",
		ApiKeyID:      apiKey.ID,
	}
	if err := dao.Mdb.Create(child).Error; err != nil {
		t.Fatalf("create paid child order: %v", err)
	}
	if err := dao.Mdb.Model(parent).Update("pay_by_sub_id", child.ID).Error; err != nil {
		t.Fatalf("link paid child to parent: %v", err)
	}

	redirect, err := ResolveEPayReturnRedirect(child.TradeId)
	if err != nil {
		t.Fatalf("resolve child return: %v", err)
	}
	target, err := url.Parse(redirect.TargetURL)
	if err != nil {
		t.Fatalf("parse merchant return: %v", err)
	}
	query := target.Query()
	if !redirect.IsMerchantRedirect ||
		query.Get("trade_no") != parent.TradeId ||
		query.Get("out_trade_no") != parent.OrderId ||
		query.Get("type") != parent.EpayType {
		t.Fatalf("return was not signed from original parent order: %+v", query)
	}
	signParams := map[string]interface{}{
		"pid":          query.Get("pid"),
		"trade_no":     query.Get("trade_no"),
		"out_trade_no": query.Get("out_trade_no"),
		"type":         query.Get("type"),
		"name":         query.Get("name"),
		"money":        query.Get("money"),
		"trade_status": query.Get("trade_status"),
	}
	wantSignature, err := sign.Get(signParams, apiKey.SecretKey)
	if err != nil {
		t.Fatalf("sign original order return: %v", err)
	}
	if query.Get("sign") != wantSignature {
		t.Fatal("merchant return signature does not match original parent order")
	}

	if err := dao.Mdb.Model(parent).Update("pay_by_sub_id", child.ID+1).Error; err != nil {
		t.Fatalf("break parent settlement link: %v", err)
	}
	if _, err := ResolveEPayReturnRedirect(child.TradeId); err != constant.EPayReturnSignatureErr {
		t.Fatalf("mismatched paid attempt error = %v, want %v", err, constant.EPayReturnSignatureErr)
	}
}

func TestBuildEPayResultParamsRejectsNonNumericPid(t *testing.T) {
	_, err := BuildEPayResultParams(&mdb.Orders{
		TradeId: "trade_bad_pid",
		OrderId: "order_bad_pid",
		Name:    "VIP",
		Amount:  1,
	}, &mdb.ApiKey{
		Pid:       "not-a-number",
		SecretKey: "epay-secret",
	})
	if err != constant.EPayReturnSignatureErr {
		t.Fatalf("error = %v, want %v", err, constant.EPayReturnSignatureErr)
	}
}

func TestResolveOrderApiKeyRejectsUnavailableRows(t *testing.T) {
	cleanup := testutil.SetupTestDatabases(t)
	defer cleanup()

	if _, err := ResolveOrderApiKey(&mdb.Orders{TradeId: "missing_api_key_id"}); err != constant.OrderApiKeyUnavailableErr {
		t.Fatalf("missing api_key_id error = %v, want %v", err, constant.OrderApiKeyUnavailableErr)
	}

	row := &mdb.ApiKey{
		Name:      "disabled",
		Pid:       "1201",
		SecretKey: "disabled-secret",
		Status:    mdb.ApiKeyStatusDisable,
	}
	if err := dao.Mdb.Create(row).Error; err != nil {
		t.Fatalf("create disabled api key: %v", err)
	}
	if _, err := ResolveOrderApiKey(&mdb.Orders{TradeId: "disabled_api_key", ApiKeyID: row.ID}); err != constant.OrderApiKeyUnavailableErr {
		t.Fatalf("disabled api key error = %v, want %v", err, constant.OrderApiKeyUnavailableErr)
	}
}

func TestAppendQueryParamsPreservesMerchantQuery(t *testing.T) {
	target, err := appendQueryParams("https://merchant.example/return?from=merchant", map[string]string{
		"pid":          "1001",
		"trade_no":     "trade_epay_redirect",
		"trade_status": "TRADE_SUCCESS",
	})
	if err != nil {
		t.Fatalf("appendQueryParams(): %v", err)
	}

	parsed, err := url.Parse(target)
	if err != nil {
		t.Fatalf("url.Parse(): %v", err)
	}
	query := parsed.Query()
	if got := query.Get("from"); got != "merchant" {
		t.Fatalf("from = %q, want merchant", got)
	}
	if got := query.Get("pid"); got != "1001" {
		t.Fatalf("pid = %q, want 1001", got)
	}
	if got := query.Get("trade_no"); got != "trade_epay_redirect" {
		t.Fatalf("trade_no = %q, want trade_epay_redirect", got)
	}
	if got := query.Get("trade_status"); got != "TRADE_SUCCESS" {
		t.Fatalf("trade_status = %q, want TRADE_SUCCESS", got)
	}
}
