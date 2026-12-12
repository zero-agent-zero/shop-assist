package httpapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"shop-assist/internal/aiquota"
	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
)

type fakeSpecSource struct {
	mu        sync.Mutex
	requested []int64
	err       error
}

func (f *fakeSpecSource) Search(context.Context, string) ([]shop.Listing, []string) { return nil, nil }

func (f *fakeSpecSource) Listing(context.Context, shop.Ref) (shop.Listing, error) {
	return shop.Listing{}, shop.ErrNotFound
}

func (f *fakeSpecSource) Specs(_ context.Context, ref shop.Ref) (shop.ProductSpecs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, _ := strconv.ParseInt(ref.ID, 10, 64)
	f.requested = append(f.requested, id)
	if f.err != nil {
		return shop.ProductSpecs{}, f.err
	}
	return shop.ProductSpecs{Title: "Ryzen", Rows: []shop.SpecRow{{Group: "g", Title: "t", Value: "v"}}}, nil
}

type fakeChatter struct {
	mu    sync.Mutex
	calls int
	reply string
	err   error
}

func (f *fakeChatter) Chat(context.Context, []llm.Message) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.reply, f.err
}

type memSpecStore struct {
	mu   sync.Mutex
	rows map[string]specread.Cached
}

func (m *memSpecStore) CachedSpecRead(_ context.Context, id shop.Ref, c builder.Category) (specread.Cached, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[fmt.Sprint(id, c)]
	return row, ok, nil
}

func (m *memSpecStore) SaveSpecRead(_ context.Context, row specread.Cached) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[fmt.Sprint(row.Ref, row.Category)] = row
	return nil
}

func specsFixture(dailyLimit int) (*http.ServeMux, *fakeSpecSource, *fakeChatter) {
	source := &fakeSpecSource{}
	chat := &fakeChatter{reply: `{"socket":"AM5","powerWatts":88,"integratedGraphics":true}`}
	reader := specread.NewReader(specread.Options{Chat: chat, Store: &memSpecStore{rows: map[string]specread.Cached{}}, Model: "m"})
	mux := http.NewServeMux()
	RegisterSpecs(mux, source, reader, testSigner, testOrigin, aiquota.NewDaily(dailyLimit, time.Now))
	return mux, source, chat
}

func specBody(id int64, category string) string {
	return fmt.Sprintf(`{"offerToken":%q,"category":%q}`, testSigner.Sign(builder.Offer{Shop: "digikala", ListingID: strconv.FormatInt(id, 10), Title: "x"}), category)
}

const specsPath = "/api/specs"

func TestSpecsEndpointReadsVerifiedProduct(t *testing.T) {
	mux, source, chat := specsFixture(500)
	want := `{"specs":{"socket":"AM5","powerWatts":88,"integratedGraphics":true},"aiFields":["socket","powerWatts"],"matchesCategory":true,"cached":false,"fieldSources":{"integratedGraphics":"table","powerWatts":"table","socket":"table"}}`
	w := priceCall(mux, "POST", specsPath, specBody(7, "cpu"), "10.0.0.1:1")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != want {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if len(source.requested) != 1 || source.requested[0] != 7 {
		t.Fatalf("source asked for %v", source.requested)
	}
	w = priceCall(mux, "POST", specsPath, specBody(7, "cpu"), "10.0.0.1:1")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"cached":true`) || chat.calls != 1 {
		t.Fatalf("second: %d %s, chat calls %d", w.Code, w.Body, chat.calls)
	}
}

func TestSpecsRejectsBadInput(t *testing.T) {
	mux, source, chat := specsFixture(500)
	expectError(t, priceCall(mux, "POST", specsPath, `{"category":"cpu"}`, ""), 400, "invalid_quote")
	tampered := strings.Replace(specBody(7, "cpu"), `"offerToken":"`, `"offerToken":"x`, 1)
	expectError(t, priceCall(mux, "POST", specsPath, tampered, ""), 400, "invalid_quote")
	expectError(t, priceCall(mux, "POST", specsPath, specBody(7, "gpu"), ""), 400, "invalid_request")
	expectError(t, priceCall(mux, "POST", specsPath, `not json`, ""), 400, "invalid_request")
	r := priceCall(mux, "POST", specsPath, specBody(7, "cpu"), "")
	if r.Code != 200 {
		t.Fatal(r.Body)
	}
	source.requested, chat.calls = nil, 0

	req := httptest.NewRequest("POST", specsPath, strings.NewReader(specBody(7, "cpu")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	expectError(t, w, 403, "invalid_origin")
	if len(source.requested) != 0 || chat.calls != 0 {
		t.Fatal("rejected requests reached the source or chat")
	}
}

func TestSpecsDisabled(t *testing.T) {
	mux := http.NewServeMux()
	RegisterSpecs(mux, nil, nil, testSigner, testOrigin, aiquota.NewDaily(500, time.Now))
	RegisterFeatures(mux, Features{Shops: []string{"digikala"}})
	expectError(t, priceCall(mux, "POST", specsPath, specBody(7, "cpu"), ""), 503, "ai_disabled")
	w := priceCall(mux, "GET", "/api/features", "", "")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"shops":["digikala"],"aiSpecs":false,"interview":false}` {
		t.Fatalf("features: %d %s", w.Code, w.Body)
	}
}

func TestSpecsRateLimits(t *testing.T) {
	mux, _, chat := specsFixture(500)
	for id := int64(1); id <= 10; id++ {
		if w := priceCall(mux, "POST", specsPath, specBody(id, "cpu"), "10.0.0.1:1"); w.Code != 200 {
			t.Fatalf("read %d: %d %s", id, w.Code, w.Body)
		}
	}
	w := priceCall(mux, "POST", specsPath, specBody(11, "cpu"), "10.0.0.1:1")
	expectError(t, w, 429, "rate_limited")
	if w.Header().Get("Retry-After") != "3600" || chat.calls != 10 {
		t.Fatalf("Retry-After %q, chat calls %d", w.Header().Get("Retry-After"), chat.calls)
	}
	if w := priceCall(mux, "POST", specsPath, specBody(3, "cpu"), "10.0.0.1:1"); w.Code != 200 {
		t.Fatalf("cached: %d %s", w.Code, w.Body)
	}
	if w := priceCall(mux, "POST", specsPath, specBody(12, "cpu"), "10.0.0.2:1"); w.Code != 200 {
		t.Fatalf("other ip: %d %s", w.Code, w.Body)
	}

	daily, _, _ := specsFixture(3)
	for id := int64(1); id <= 3; id++ {
		ip := fmt.Sprintf("10.0.1.%d:1", id)
		if w := priceCall(daily, "POST", specsPath, specBody(id, "cpu"), ip); w.Code != 200 {
			t.Fatalf("daily %d: %d %s", id, w.Code, w.Body)
		}
	}
	expectError(t, priceCall(daily, "POST", specsPath, specBody(4, "cpu"), "10.0.1.9:1"), 429, "rate_limited")
}

func TestSpecsDailyDenialDoesNotChargeHourly(t *testing.T) {
	s := &specs{hourly: newLimiter(10, time.Hour), daily: aiquota.NewDaily(1, time.Now)}
	if !s.allowRead("10.0.0.1") {
		t.Fatal("first read denied")
	}
	for range 5 {
		if s.allowRead("10.0.0.1") {
			t.Fatal("read allowed past the daily limit")
		}
	}
	if n := s.hourly.windows["10.0.0.1"].count; n != 1 {
		t.Errorf("hourly count = %d after daily denials, want 1", n)
	}
}

func TestSpecsMapsFailures(t *testing.T) {
	mux, source, _ := specsFixture(500)
	source.err = errors.New("down")
	expectError(t, priceCall(mux, "POST", specsPath, specBody(1, "cpu"), ""), 502, "shop_unavailable")
	source.err = nil

	mux, _, chat := specsFixture(500)
	chat.err = errors.New("relay down")
	expectError(t, priceCall(mux, "POST", specsPath, specBody(1, "cpu"), ""), 502, "ai_unavailable")
}

// Storage has fields now (drive type, capacity), so the endpoint reads it.
func TestStorageSpecsAreRead(t *testing.T) {
	mux, source, chat := specsFixture(500)
	chat.reply = `{"driveType":"NVME","capacityGB":1000}`
	w := priceCall(mux, "POST", specsPath, specBody(1, "storage"), "")
	want := `{"specs":{"driveType":"NVME","capacityGB":1000},"aiFields":["driveType","capacityGB"],"matchesCategory":true,"cached":false,"fieldSources":{"capacityGB":"table","driveType":"table"}}`
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != want {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if len(source.requested) != 1 || chat.calls != 1 {
		t.Fatal("storage did not read the spec table once")
	}
}
