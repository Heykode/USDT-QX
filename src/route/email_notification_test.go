package route

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/GMWalletApp/epusdt/model/data"
	"github.com/GMWalletApp/epusdt/model/mdb"
)

func TestAdminEmailNotificationLifecycle(t *testing.T) {
	e, token := setupAdminTestEnv(t)
	const path = "/admin/api/v1/notification-channels"
	const password = "local-only-test-password"
	cfg := map[string]any{
		"smtp_host": "127.0.0.1", "smtp_port": 465, "security": "tls",
		"username": "sender@example.test", "password": password,
		"from": "sender@example.test", "to": "owner@example.test",
	}
	created := doPostAdmin(e, path, map[string]any{
		"type": "email", "name": "Email", "enabled": false, "config": cfg,
	}, token)
	row := assertOK(t, created)["data"].(map[string]any)
	id := uint64(row["id"].(float64))
	item := fmt.Sprintf("%s/%d", path, id)
	if row["enabled"] != false {
		t.Fatal("channel enabled on creation despite explicit false")
	}
	for _, response := range []string{created.Body.String(), doGetAdmin(e, path, token).Body.String(), doGetAdmin(e, path+"?type=email", token).Body.String()} {
		if strings.Contains(response, password) || strings.Contains(response, "password_encrypted") || !strings.Contains(response, "password_configured") {
			t.Fatal("expected only password configuration status in channel response")
		}
	}
	stored, err := data.GetNotificationChannelByID(id)
	if err != nil || stored.Enabled || strings.Contains(stored.Config, password) || !strings.Contains(stored.Config, "password_encrypted") {
		t.Fatal("expected disabled channel with encrypted password", err)
	}
	assertUnauthorized(t, doPost(e, item+"/test", map[string]any{}))
	// The test endpoint must reject private destinations without opening a socket.
	blocked := doPostAdmin(e, item+"/test", map[string]any{}, token)
	if blocked.Code != 400 || !strings.Contains(blocked.Body.String(), "10047") {
		t.Fatalf("unexpected test response: %s", blocked.Body.String())
	}
	checkSubscribers := func(event string, want int) {
		t.Helper()
		rows, err := data.ListEnabledChannelsByEvent(event)
		if err != nil || len(rows) != want {
			t.Fatalf("%s subscribers=%d, want %d, err=%v", event, len(rows), want, err)
		}
	}
	checkSubscribers(mdb.NotifyEventPaySuccess, 0)
	delete(cfg, "password")
	cfg["to"] = "accounting@example.test"
	assertOK(t, doPatchAdmin(e, item, map[string]any{"config": cfg, "enabled": true}, token))
	checkSubscribers(mdb.NotifyEventPaySuccess, 1)
	checkSubscribers(mdb.NotifyEventRateAlert, 0)
	assertOK(t, doPatchAdmin(e, item, map[string]any{"events": map[string]bool{"rate_alert": true}}, token))
	checkSubscribers(mdb.NotifyEventPaySuccess, 0)
	checkSubscribers(mdb.NotifyEventRateAlert, 1)
	for key, value := range map[string]any{
		"smtp_host": "another.example.test", "smtp_port": 587, "security": "starttls", "username": "changed",
		"to": "invalid", "from": "sender@example.test\r\nCc: unwanted@example.test",
	} {
		old := cfg[key]
		cfg[key] = value
		failed := doPatchAdmin(e, item, map[string]any{"config": cfg}, token)
		if failed.Code != http.StatusBadRequest || !strings.Contains(failed.Body.String(), "10036") {
			t.Fatalf("unexpected update accepted for %s", key)
		}
		cfg[key] = old
	}
	list := assertOK(t, doGetAdmin(e, path+"?type=email", token))["data"].([]any)
	var visible map[string]any
	if err := json.Unmarshal([]byte(list[0].(map[string]any)["config"].(string)), &visible); err != nil ||
		visible["password_configured"] != true || visible["to"] != cfg["to"] || visible["password"] != nil {
		t.Fatal("invalid email settings after edit", err)
	}
	assertOK(t, doPostAdmin(e, item+"/status", map[string]any{"enabled": false}, token))
	checkSubscribers(mdb.NotifyEventRateAlert, 0)
}
