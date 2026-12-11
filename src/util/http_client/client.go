package http_client

import (
	"net/http"
	"time"

	"github.com/GMWalletApp/epusdt/util/security"
	"github.com/go-resty/resty/v2"
)

// ClientFactory is overridden in tests to stub outbound HTTP calls.
var ClientFactory = resty.New

// CallbackClientFactory is separate so callback delivery can apply stricter
// network controls without changing RPC, rate-source, or provider requests.
var CallbackClientFactory = newCallbackClient

func newCallbackClient() *resty.Client {
	client := ClientFactory()
	if transport, ok := client.GetClient().Transport.(*http.Transport); ok {
		transport = transport.Clone()
		transport.Proxy = nil
		transport.DialContext = security.DialPublicContext
		transport.DialTLSContext = nil
		client.SetTransport(transport)
	}
	return client.SetRedirectPolicy(resty.NoRedirectPolicy())
}

// GetHttpClient 获取请求客户端
func GetHttpClient(proxys ...string) *resty.Client {
	client := ClientFactory()
	// 如果有代理
	if len(proxys) > 0 {
		proxy := proxys[0]
		client.SetProxy(proxy)
	}
	client.SetTimeout(time.Second * 10)
	return client
}

// GetCallbackHttpClient creates an HTTP client that pins callback connections
// to validated public addresses and never forwards signed callbacks via redirects.
func GetCallbackHttpClient() *resty.Client {
	return CallbackClientFactory().SetTimeout(time.Second * 10)
}
