package httpapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"shop-assist/internal/auth"
	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
	"shop-assist/internal/testdb"
)

func TestBuildAPIKeepsSelectionsAndPricesPrivate(t *testing.T) {
	db := testdb.OpenWithLegacyParts(t)
	service, err := auth.New(db, strings.Repeat("x", 32), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterAuth(mux, service, "https://shop.example", true)
	RegisterBuilds(mux, db, service, testSigner, "https://shop.example", true)
	call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "https://shop.example")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	expectStatus := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status %d, want %d, body %s", w.Code, status, w.Body)
		}
	}
	decodeBuild := func(w *httptest.ResponseRecorder, status int) builder.Build {
		t.Helper()
		expectStatus(w, status)
		var build builder.Build
		if err := json.Unmarshal(w.Body.Bytes(), &build); err != nil {
			t.Fatal(err)
		}
		return build
	}
	signIn := func(phone string) *http.Cookie {
		t.Helper()
		code, err := service.Request(context.Background(), phone, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		w := call(http.MethodPost, "/api/auth/verify-otp", fmt.Sprintf(`{"phone":%q,"code":%q}`, phone, code), nil)
		expectStatus(w, http.StatusOK)
		return w.Result().Cookies()[0]
	}
	owner := signIn("09120000001")
	other := signIn("09120000002")

	listed := call("GET", "/api/catalog", "", nil)
	expectStatus(listed, 200)
	if strings.TrimSpace(listed.Body.String()) != "[]" {
		t.Fatalf("retired parts visible: %s", listed.Body)
	}
	guest := call("POST", "/api/compatibility", `{"selections":[{"category":"cpu","customName":"Old CPU","specs":{"socket":"LGA1155"}},{"category":"motherboard","catalogId":"asrock-b650m-pro-rs"}]}`, nil)
	expectStatus(guest, 200)
	if !strings.Contains(guest.Body.String(), `"status":"mismatch"`) {
		t.Fatalf("guest result: %s", guest.Body)
	}
	for _, selections := range []string{
		`[{"category":"wrong","customName":"Part"}]`,
		`[{"category":"cpu","catalogId":"missing"}]`,
		`[{"category":"cpu","catalogId":"asrock-b650m-pro-rs"}]`,
	} {
		expectStatus(call("POST", "/api/compatibility", `{"selections":`+selections+`}`, nil), 400)
	}
	unknownSelections := `[{"category":"cpu","customName":"Unknown CPU","specs":{"socket":"LGA9999"},"priceTomans":45},{"category":"motherboard","catalogId":"asrock-b650m-pro-rs"},{"category":"memory","catalogId":"kingston-kf556c40bbk2-32"}]`
	unknown := call("POST", "/api/compatibility", `{"selections":`+unknownSelections+`}`, nil)
	expectStatus(unknown, 200)
	if !strings.Contains(unknown.Body.String(), `"status":"insufficient"`) || !strings.Contains(unknown.Body.String(), `"status":"match"`) || !strings.Contains(unknown.Body.String(), `"totalTomans":45`) {
		t.Fatalf("unknown socket suppressed unrelated checks or totals: %s", unknown.Body)
	}
	savedUnknown := decodeBuild(call("POST", "/api/builds", `{"name":"Unknown socket","selections":`+unknownSelections+`}`, owner), 201)
	savedUnknown = decodeBuild(call("GET", "/api/builds/"+savedUnknown.ID, "", owner), 200)
	if savedUnknown.Checks[0].Status != "insufficient" || savedUnknown.Checks[1].Status != "match" || savedUnknown.TotalTomans != 45 || savedUnknown.Selections[0].Specs.Socket != "LGA9999" {
		t.Fatalf("unexpected reopened build: %+v", savedUnknown)
	}
	draft := `{"name":"اسمبل اول","selections":[{"category":"cpu","customName":"Test CPU","specs":{"socket":"am5"},"priceTomans":0},{"category":"memory","catalogId":"kingston-kf556c40bbk2-32","priceTomans":null}]}`
	build := decodeBuild(call("POST", "/api/builds", draft, owner), 201)
	path := "/api/builds/" + build.ID
	expectStatus(call("GET", path, "", nil), 401)
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		expectStatus(call(method, path, draft, other), 404)
	}
	w := call("GET", "/api/builds", "", other)
	expectStatus(w, 200)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("other account sees builds: %s", w.Body)
	}

	loaded := decodeBuild(call("GET", path, "", owner), 200)
	cpu := loaded.Selections[0]
	if cpu.Specs.Socket != "AM5" || cpu.CustomName != "Test CPU" || cpu.PriceTomans == nil || *cpu.PriceTomans != 0 || cpu.PriceUpdatedAt == nil || loaded.Selections[1].PriceTomans != nil || loaded.MissingPrices != 1 {
		t.Fatalf("reopened build: %+v", loaded)
	}
	repeated := decodeBuild(call("PUT", path, draft, owner), 200)
	if !cpu.PriceUpdatedAt.Equal(*repeated.Selections[0].PriceUpdatedAt) {
		t.Fatal("unchanged price lost timestamp")
	}
	changed := strings.Replace(draft, "Test CPU", "Different CPU", 1)
	updated := decodeBuild(call("PUT", path, changed, owner), 200)
	if updated.Selections[0].PriceTomans != nil || updated.MissingPrices != 2 {
		t.Fatalf("price was not reset: %+v", updated)
	}
	replacement := `{"name":"اسمبل اول","selections":[{"category":"cpu","customName":"Third CPU","priceTomans":0,"priceEdited":true}]}`
	updated = decodeBuild(call("PUT", path, replacement, owner), 200)
	if updated.Selections[0].PriceTomans == nil || *updated.Selections[0].PriceTomans != 0 {
		t.Fatal("explicit replacement price was dropped")
	}

	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			name := fmt.Sprintf("Concurrent %d", i)
			body := fmt.Sprintf(`{"name":%q,"selections":[{"category":"cpu","customName":%q},{"category":"memory","customName":%q}]}`, name, name, name)
			w := call("PUT", path, body, owner)
			if w.Code != 200 {
				t.Errorf("concurrent update %d: %s", w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	loaded = decodeBuild(call("GET", path, "", owner), 200)
	if len(loaded.Selections) != 2 || loaded.Selections[0].CustomName != loaded.Name || loaded.Selections[1].CustomName != loaded.Name {
		t.Fatalf("partial build after concurrent updates: %+v", loaded)
	}
	expectStatus(call("POST", path+"/share", "", other), 404)
	shared := call("POST", path+"/share", "", owner)
	expectStatus(shared, 200)
	var link struct{ ShareToken string }
	if err := json.Unmarshal(shared.Body.Bytes(), &link); err != nil || len(link.ShareToken) != 24 {
		t.Fatalf("share response %s", shared.Body)
	}
	again := call("POST", path+"/share", "", owner)
	if !strings.Contains(again.Body.String(), link.ShareToken) {
		t.Fatal("sharing twice should keep the same link")
	}
	public := call("GET", "/api/shared/"+link.ShareToken, "", nil)
	expectStatus(public, 200)
	if strings.Contains(public.Body.String(), build.ID) || strings.Contains(public.Body.String(), "09120000001") || !strings.Contains(public.Body.String(), loaded.Name) {
		t.Fatalf("public view leaks private data or misses the build: %s", public.Body)
	}
	expectStatus(call("DELETE", path+"/share", "", owner), 204)
	expectStatus(call("GET", "/api/shared/"+link.ShareToken, "", nil), 404)

	expectStatus(call("POST", "/api/builds", `{"name":"Budget","budgetTomans":-1,"selections":[]}`, owner), 400)
	budgeted := decodeBuild(call("POST", "/api/builds", `{"name":"Budget","budgetTomans":45000000,"selections":[]}`, owner), 201)
	if budgeted.BudgetTomans == nil || *budgeted.BudgetTomans != 45000000 {
		t.Fatalf("budget not stored: %+v", budgeted)
	}
	expectStatus(call("GET", "/api/presets", "", nil), 404)

	expectStatus(call("DELETE", path, "", owner), 204)
	expectStatus(call("GET", path, "", owner), 404)
}

type buildHarness struct {
	t   *testing.T
	mux *http.ServeMux
}

func (h buildHarness) call(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", testOrigin)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, r)
	return w
}

func (h buildHarness) build(w *httptest.ResponseRecorder, status int) builder.Build {
	h.t.Helper()
	if w.Code != status {
		h.t.Fatalf("status %d, want %d, body %s", w.Code, status, w.Body)
	}
	var build builder.Build
	if err := json.Unmarshal(w.Body.Bytes(), &build); err != nil {
		h.t.Fatal(err)
	}
	return build
}

// newBuildHarness registers builds against a test database and signs one
// account in. The price source is nil, as when Digikala is disabled.
func newBuildHarness(t *testing.T) (buildHarness, *http.Cookie) {
	db := testdb.OpenWithLegacyParts(t)
	service, err := auth.New(db, strings.Repeat("x", 32), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterAuth(mux, service, testOrigin, true)
	RegisterBuilds(mux, db, service, testSigner, testOrigin, true)
	RegisterPrices(mux, nil, testSigner, testOrigin)
	RegisterFeatures(mux, Features{})
	h := buildHarness{t: t, mux: mux}
	code, err := service.Request(context.Background(), "09120000003", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	w := h.call("POST", "/api/auth/verify-otp", `{"phone":"09120000003","code":"`+code+`"}`, nil)
	if w.Code != 200 {
		t.Fatalf("sign in: %d %s", w.Code, w.Body)
	}
	return h, w.Result().Cookies()[0]
}

func TestResolveRejectsForgedDigikalaPrice(t *testing.T) {
	// No database: the token is checked before any catalog lookup.
	mux := http.NewServeMux()
	RegisterBuilds(mux, nil, nil, testSigner, testOrigin, true)
	h := buildHarness{t: t, mux: mux}
	quote := builder.DigikalaQuote{ProductID: 7, Title: "Ryzen", PriceTomans: tomans(9_000_000), FetchedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}
	valid := testSigner.Sign(quote)
	payload, signature, _ := strings.Cut(valid, ".")
	forgedQuote := quote
	forgedQuote.PriceTomans = tomans(1)
	forgedPayload, _, _ := strings.Cut(testSigner.Sign(forgedQuote), ".")
	other := pricing.NewSigner(strings.Repeat("y", 32)).Sign(quote)
	snapshot := `"digikala":{"productId":7,"title":"Ryzen","priceTomans":1,"fetchedAt":"2026-11-01T00:00:00Z","inStock":true,"checkedAt":"2026-11-01T00:00:00Z"}`
	for name, extra := range map[string]string{
		"no token":         snapshot,
		"empty token":      snapshot + `,"digikalaToken":""`,
		"tampered payload": `"digikalaToken":"` + forgedPayload + "." + signature + `"`,
		"tampered sig":     `"digikalaToken":"` + payload + ".AAAA" + `"`,
		"other key":        `"digikalaToken":"` + other + `"`,
	} {
		body := `{"selections":[{"category":"cpu","customName":"Ryzen","priceSource":"digikala","priceTomans":1,` + extra + `}]}`
		if w := h.call("POST", "/api/compatibility", body, nil); w.Code != 400 || !strings.Contains(w.Body.String(), `"error":"invalid_quote"`) {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}

	// A valid token wins over the client's price and snapshot.
	body := `{"selections":[{"category":"cpu","customName":"Ryzen","priceSource":"digikala","priceTomans":1,` + snapshot + `,"digikalaToken":"` + valid + `"}]}`
	w := h.call("POST", "/api/compatibility", body, nil)
	var review builder.Review
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &review) != nil {
		t.Fatalf("valid token: %d %s", w.Code, w.Body)
	}
	if review.TotalTomans != 9_000_000 || review.Prices.DigikalaCount != 1 || review.Prices.DigikalaTomans != 9_000_000 || review.Prices.ManualCount != 0 {
		t.Fatalf("review used client data: %+v", review)
	}

	// A manual selection cannot smuggle a snapshot into the Digikala totals.
	body = `{"selections":[{"category":"cpu","customName":"Ryzen","priceTomans":5,` + snapshot + `,"digikalaToken":"` + valid + `"}]}`
	w = h.call("POST", "/api/compatibility", body, nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &review) != nil {
		t.Fatalf("manual: %d %s", w.Code, w.Body)
	}
	if review.TotalTomans != 5 || review.Prices.DigikalaCount != 0 || review.Prices.ManualTomans != 5 {
		t.Fatalf("manual selection counted as Digikala: %+v", review)
	}
	expectError(t, h.call("POST", "/api/compatibility", `{"selections":[{"category":"cpu","customName":"Ryzen","priceSource":"shop"}]}`, nil), 400, "invalid_selections")
}

func TestDigikalaPriceSavesFromToken(t *testing.T) {
	h, owner := newBuildHarness(t)
	fetched := time.Date(2026, 11, 1, 10, 30, 0, 0, time.UTC)
	quote := builder.DigikalaQuote{ProductID: 7, Title: "Ryzen 5 7600", URL: "https://www.digikala.com/product/dkp-7/", PriceTomans: tomans(9_000_000), FetchedAt: fetched, InStock: true, CheckedAt: fetched.Add(time.Hour)}
	body := `{"name":"Digikala","selections":[{"category":"cpu","customName":"Ryzen","priceSource":"digikala","priceTomans":1,"priceUpdatedAt":"2020-01-01T00:00:00Z","digikalaToken":"` + testSigner.Sign(quote) + `"}]}`
	saved := h.build(h.call("POST", "/api/builds", body, owner), 201)
	check := func(label string, build builder.Build) {
		t.Helper()
		s := build.Selections[0]
		if s.PriceSource != builder.PriceDigikala || s.PriceTomans == nil || *s.PriceTomans != 9_000_000 || s.PriceUpdatedAt == nil || !s.PriceUpdatedAt.Equal(fetched) || build.TotalTomans != 9_000_000 || build.Prices.DigikalaCount != 1 {
			t.Fatalf("%s: %+v / %+v", label, build, s)
		}
		verified, err := testSigner.Verify(s.DigikalaToken)
		if err != nil {
			t.Fatalf("%s token: %v", label, err)
		}
		sameQuote(t, verified, quote)
		sameQuote(t, *s.Digikala, quote)
	}
	check("save", saved)
	loaded := h.build(h.call("GET", "/api/builds/"+saved.ID, "", owner), 200)
	check("get", loaded)

	// The returned token saves again unchanged.
	again, _ := json.Marshal(builder.BuildInput{Name: "Digikala", Selections: []builder.SelectionInput{{Selection: loaded.Selections[0]}}})
	check("resave", h.build(h.call("PUT", "/api/builds/"+saved.ID, string(again), owner), 200))

	share := h.call("POST", "/api/builds/"+saved.ID+"/share", "", owner)
	var link struct{ ShareToken string }
	if share.Code != 200 || json.Unmarshal(share.Body.Bytes(), &link) != nil {
		t.Fatalf("share: %d %s", share.Code, share.Body)
	}
	public := h.call("GET", "/api/shared/"+link.ShareToken, "", nil)
	var shared builder.SharedBuild
	if public.Code != 200 || json.Unmarshal(public.Body.Bytes(), &shared) != nil || len(shared.Selections) != 1 {
		t.Fatalf("shared: %d %s", public.Code, public.Body)
	}
	if verified, err := testSigner.Verify(shared.Selections[0].DigikalaToken); err != nil || verified.ProductID != 7 {
		t.Fatalf("shared token: %+v, %v", verified, err)
	}

	list := h.call("GET", "/api/builds", "", owner)
	if list.Code != 200 || strings.Contains(list.Body.String(), "digikalaToken") {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
}

func TestSaveKeepsOnlyPresentAIFields(t *testing.T) {
	h, owner := newBuildHarness(t)
	custom := `{"name":"AI","selections":[{"category":"cpu","customName":"Ryzen","specs":{"socket":"AM5"},"aiFields":["socket","powerWatts","bogus"]}]}`
	saved := h.build(h.call("POST", "/api/builds", custom, owner), 201)
	if got := saved.Selections[0].AIFields; len(got) != 1 || got[0] != "socket" {
		t.Fatalf("custom aiFields %v", got)
	}
	catalogCPU := h.call("GET", "/api/catalog/legacy?id=amd-ryzen-5-7600", "", nil)
	var parts []struct{ ID, Category string }
	if err := json.Unmarshal(catalogCPU.Body.Bytes(), &parts); catalogCPU.Code != 200 || err != nil || len(parts) != 1 || parts[0].Category != "cpu" {
		t.Fatalf("no retired catalog cpu in %s", catalogCPU.Body)
	}
	catalog := `{"name":"Cat","selections":[{"category":"cpu","catalogId":"` + parts[0].ID + `","aiFields":["socket"]}]}`
	saved = h.build(h.call("POST", "/api/builds", catalog, owner), 201)
	if got := saved.Selections[0].AIFields; len(got) != 0 {
		t.Fatalf("catalog aiFields %v", got)
	}
}

func TestDigikalaSnapshotSavesWhenDisabled(t *testing.T) {
	h, owner := newBuildHarness(t)
	quote := builder.DigikalaQuote{ProductID: 9, Title: "SSD", PriceTomans: tomans(3_000_000), FetchedAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}
	body := `{"name":"Offline","selections":[{"category":"storage","customName":"SSD","priceSource":"digikala","digikalaToken":"` + testSigner.Sign(quote) + `"}]}`
	saved := h.build(h.call("POST", "/api/builds", body, owner), 201)
	if s := saved.Selections[0]; s.PriceSource != builder.PriceDigikala || s.PriceTomans == nil || *s.PriceTomans != 3_000_000 || saved.Prices.DigikalaCount != 1 {
		t.Fatalf("saved: %+v", saved)
	}
}

func TestSaveFromOldTabCannotDropDrives(t *testing.T) {
	h, owner := newBuildHarness(t)
	twoDrives := `{"name":"Drives","schema":2,"selections":[{"category":"storage","customName":"SSD","priceTomans":5},{"category":"storage","customName":"HDD","priceTomans":3}]}`
	saved := h.build(h.call("POST", "/api/builds", twoDrives, owner), 201)
	oldTab := `{"name":"Drives","selections":[{"category":"storage","customName":"SSD","priceTomans":5}]}`
	expectError(t, h.call("PUT", "/api/builds/"+saved.ID, oldTab, owner), 409, "reload_needed")
	if got := h.build(h.call("GET", "/api/builds/"+saved.ID, "", owner), 200); len(got.Selections) != 2 {
		t.Fatalf("stored build changed: %+v", got.Selections)
	}
	h.build(h.call("PUT", "/api/builds/"+saved.ID, strings.Replace(oldTab, `"name":"Drives",`, `"name":"Drives","schema":2,`, 1), owner), 200)

	sticks := h.build(h.call("POST", "/api/builds", `{"name":"Sticks","schema":2,"selections":[{"category":"memory","customName":"RAM","quantity":2}]}`, owner), 201)
	expectError(t, h.call("PUT", "/api/builds/"+sticks.ID, `{"name":"Sticks","selections":[{"category":"memory","customName":"RAM"}]}`, owner), 409, "reload_needed")

	simple := h.build(h.call("POST", "/api/builds", `{"name":"Simple","selections":[{"category":"storage","customName":"SSD"},{"category":"memory","customName":"RAM"}]}`, owner), 201)
	h.build(h.call("PUT", "/api/builds/"+simple.ID, `{"name":"Simple","selections":[{"category":"storage","customName":"NVMe"}]}`, owner), 200)
}

func TestSaveDigikalaMemoryTimesTwo(t *testing.T) {
	h, owner := newBuildHarness(t)
	fetched := time.Date(2026, 11, 1, 10, 30, 0, 0, time.UTC)
	quote := builder.DigikalaQuote{ProductID: 8, Title: "RAM 8GB", PriceTomans: tomans(8_000_000), FetchedAt: fetched, InStock: true, CheckedAt: fetched}
	body := `{"name":"RAM","schema":2,"selections":[{"category":"memory","customName":"RAM 8GB","priceSource":"digikala","quantity":2,"digikalaToken":"` + testSigner.Sign(quote) + `"}]}`
	saved := h.build(h.call("POST", "/api/builds", body, owner), 201)
	if saved.TotalTomans != 16_000_000 || saved.Selections[0].Quantity != 2 || saved.Prices.DigikalaTomans != 16_000_000 {
		t.Fatalf("saved %+v", saved)
	}
	if _, err := testSigner.Verify(saved.Selections[0].DigikalaToken); err != nil {
		t.Fatal(err)
	}
}
