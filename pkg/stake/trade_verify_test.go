package stake

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// verifyServer serves a quickBuy that returns dwOrderId and a transactions feed that returns the
// feeds[i] on the i-th GET (the last feed repeats).
func verifyServer(t *testing.T, dwOrderID string, feeds ...[]map[string]any) (*Client, *int32) {
	t.Helper()
	var gets int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/products/searchProduct":
			writeJSON(t, w, map[string]any{"products": []map[string]any{{"id": "product-1", "symbol": "SPCX"}}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/purchaseorders/v2/quickBuy":
			writeJSON(t, w, []map[string]any{{"dwOrderId": dwOrderID, "id": "trade-1", "symbol": "SPCX", "side": "B"}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/users/accounts/transactions":
			n := int(atomic.AddInt32(&gets, 1)) - 1
			if n >= len(feeds) {
				n = len(feeds) - 1
			}
			writeJSON(t, w, map[string]any{"transactions": feeds[n]})
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(WithBaseURL(server.URL), WithSessionToken("token"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	client.User = &User{ID: "user-1"}
	return client, &gets
}

func fastVerify(t *testing.T) {
	t.Helper()
	a, d := verifyTradeAttempts, verifyTradeDelay
	verifyTradeAttempts, verifyTradeDelay = 4, time.Millisecond
	t.Cleanup(func() { verifyTradeAttempts, verifyTradeDelay = a, d })
}

func buySPCX(client *Client) (*NYSETradeResponse, error) {
	return client.NYSE.Trades.Buy(context.Background(), NYSEMarketBuyRequest{Symbol: "SPCX", AmountCash: 190})
}

const spcxOrder = "NL.06a41064-6b3e-43f1-aef1-6573733a5933"

// Split fill (PART + FULL rows sharing the Stake order id) is verified.
func TestVerifyTradeSplitFillRows(t *testing.T) {
	fastVerify(t)
	client, _ := verifyServer(t, spcxOrder, []map[string]any{
		{"orderID": spcxOrder, "updatedReason": ""},
		{"orderId": spcxOrder, "updatedReason": ""},
		{"orderId": "NL.other", "updatedReason": ""},
	})
	if _, err := buySPCX(client); err != nil {
		t.Fatalf("split fill should verify: %v", err)
	}
}

// A failure reason on ANY row of the order fails the trade, even after a clean first row.
func TestVerifyTradeFailureOnLaterRowFailsClosed(t *testing.T) {
	fastVerify(t)
	client, gets := verifyServer(t, spcxOrder, []map[string]any{
		{"orderId": spcxOrder, "updatedReason": ""},
		{"orderId": spcxOrder, "updatedReason": "1001 rejected"},
	})
	_, err := buySPCX(client)
	if err == nil || !errors.Is(err, ErrTradeFailed) || !strings.Contains(err.Error(), "1001") {
		t.Fatalf("want failed trade with reason, got %v", err)
	}
	if *gets != 1 {
		t.Fatalf("a rejection must not be retried away, got %d feed reads", *gets)
	}
}

// The feed lagging the order (empty, then other orders only, then the order) is waited out.
func TestVerifyTradeWaitsForLaggingFeed(t *testing.T) {
	fastVerify(t)
	client, gets := verifyServer(t, spcxOrder,
		[]map[string]any{},
		[]map[string]any{{"orderId": "NL.other"}},
		[]map[string]any{{"orderId": spcxOrder}},
	)
	if _, err := buySPCX(client); err != nil {
		t.Fatalf("lagging feed should verify after retries: %v", err)
	}
	if *gets != 3 {
		t.Fatalf("feed reads = %d, want 3", *gets)
	}
}

// An order that never appears still fails (guard -> outcome_unknown), with the existing messages.
func TestVerifyTradeMissingStaysFailed(t *testing.T) {
	fastVerify(t)
	empty, _ := verifyServer(t, spcxOrder, []map[string]any{})
	if _, err := buySPCX(empty); err == nil || !errors.Is(err, ErrTradeFailed) || !strings.Contains(err.Error(), "no transaction found") {
		t.Fatalf("want no transaction found, got %v", err)
	}
	other, gets := verifyServer(t, spcxOrder, []map[string]any{{"orderId": "NL.d78b971e"}, {"orderId": "NL.dff21ea1"}})
	_, err := buySPCX(other)
	if err == nil || !errors.Is(err, ErrTradeFailed) || !strings.Contains(err.Error(), "matching transaction not found") {
		t.Fatalf("want matching transaction not found, got %v", err)
	}
	if !strings.Contains(err.Error(), "NL.d78b971e") || *gets != int32(verifyTradeAttempts) {
		t.Fatalf("error should list feed ids and all attempts used: %v (%d reads)", err, *gets)
	}
}

// A response without an order id can never be "verified" by an empty row id.
func TestVerifyTradeEmptyOrderIDNeverMatches(t *testing.T) {
	fastVerify(t)
	client, _ := verifyServer(t, "", []map[string]any{{"updatedReason": ""}})
	if _, err := buySPCX(client); err == nil {
		t.Fatal("empty dwOrderId must not verify against rows with no order id")
	}
}
