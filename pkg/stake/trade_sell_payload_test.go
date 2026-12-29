package stake

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// payloadServer records the JSON body posted to the US buy or sell endpoint and answers the
// product lookup and transaction verification so the trade completes.
func payloadServer(t *testing.T) (*Client, *string, *map[string]any) {
	t.Helper()
	var path string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/user":
			writeJSON(t, w, map[string]any{"userId": "user-1"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/products/searchProduct":
			writeJSON(t, w, map[string]any{"products": []map[string]any{{"id": "product-1", "symbol": r.URL.Query().Get("symbol")}}})
		case r.Method == http.MethodPost && (r.URL.Path == "/api/sellorders" || r.URL.Path == "/api/purchaseorders/v2/quickBuy"):
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read body: %v", err)
			}
			body = nil
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("decode body %q: %v", raw, err)
			}
			path = r.URL.Path
			writeJSON(t, w, []map[string]any{{"dwOrderId": "order-1", "id": "trade-1", "symbol": "ANT", "side": "S"}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/users/accounts/transactions":
			writeJSON(t, w, map[string]any{"transactions": []map[string]any{{"orderId": "order-1", "updatedReason": ""}}})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(WithBaseURL(server.URL), WithSessionToken("token"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	client.User = &User{ID: "user-1"}
	return client, &path, &body
}

func assertPayload(t *testing.T, got map[string]any, want map[string]any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Fatalf("payload mismatch\n got: %s\nwant: %s", g, w)
	}
}

// Market sell matches Stake's web app: uppercase MARKET, timeInForce GFD, no price field.
func TestNYSEMarketSellPayloadMatchesWebApp(t *testing.T) {
	fastVerify(t)
	client, path, body := payloadServer(t)
	if _, err := client.NYSE.Trades.Sell(context.Background(), NYSEMarketSellRequest{Symbol: "ANT", Quantity: 0.79929796}); err != nil {
		t.Fatalf("Sell: %v", err)
	}
	if *path != "/api/sellorders" {
		t.Fatalf("posted to %q, want /api/sellorders", *path)
	}
	assertPayload(t, *body, map[string]any{
		"itemType":    "instrument",
		"orderType":   "MARKET",
		"userId":      "user-1",
		"itemId":      "product-1",
		"quantity":    0.79929796,
		"timeInForce": "GFD",
	})
	for _, k := range []string{"price", "limitPrice", "stopPrice", "amountCash"} {
		if _, ok := (*body)[k]; ok {
			t.Errorf("market sell payload must not contain %q", k)
		}
	}
}

func TestNYSELimitAndStopSellPayloadsUseUppercaseOrderType(t *testing.T) {
	fastVerify(t)
	client, _, body := payloadServer(t)
	if _, err := client.NYSE.Trades.Sell(context.Background(), NYSELimitSellRequest{Symbol: "ANT", Quantity: 2, LimitPrice: 160}); err != nil {
		t.Fatalf("limit Sell: %v", err)
	}
	assertPayload(t, *body, map[string]any{
		"itemType":   "instrument",
		"orderType":  "LIMIT",
		"userId":     "user-1",
		"itemId":     "product-1",
		"quantity":   float64(2),
		"limitPrice": float64(160),
	})

	if _, err := client.NYSE.Trades.Sell(context.Background(), NYSEStopSellRequest{Symbol: "ANT", Quantity: 1.5, StopPrice: 120}); err != nil {
		t.Fatalf("stop Sell: %v", err)
	}
	assertPayload(t, *body, map[string]any{
		"itemType":  "instrument",
		"orderType": "STOP",
		"userId":    "user-1",
		"itemId":    "product-1",
		"quantity":  1.5,
		"stopPrice": float64(120),
	})
}

// Buys keep the lowercase order types that already work.
func TestNYSEBuyPayloadsUnchanged(t *testing.T) {
	fastVerify(t)
	client, path, body := payloadServer(t)
	if _, err := client.NYSE.Trades.Buy(context.Background(), NYSEMarketBuyRequest{Symbol: "ANT", AmountCash: 350}); err != nil {
		t.Fatalf("market Buy: %v", err)
	}
	if *path != "/api/purchaseorders/v2/quickBuy" {
		t.Fatalf("posted to %q, want quickBuy", *path)
	}
	assertPayload(t, *body, map[string]any{
		"itemType":   "instrument",
		"orderType":  "market",
		"userId":     "user-1",
		"itemId":     "product-1",
		"amountCash": float64(350),
	})

	if _, err := client.NYSE.Trades.Buy(context.Background(), NYSELimitBuyRequest{Symbol: "ANT", Quantity: 1, LimitPrice: 140}); err != nil {
		t.Fatalf("limit Buy: %v", err)
	}
	assertPayload(t, *body, map[string]any{
		"itemType":   "instrument",
		"orderType":  "limit",
		"userId":     "user-1",
		"itemId":     "product-1",
		"quantity":   float64(1),
		"limitPrice": float64(140),
	})

	if _, err := client.NYSE.Trades.Buy(context.Background(), NYSEStopBuyRequest{Symbol: "ANT", AmountCash: 100, Price: 170}); err != nil {
		t.Fatalf("stop Buy: %v", err)
	}
	assertPayload(t, *body, map[string]any{
		"itemType":   "instrument",
		"orderType":  "stop",
		"userId":     "user-1",
		"itemId":     "product-1",
		"amountCash": float64(100),
		"price":      float64(170),
	})
}
