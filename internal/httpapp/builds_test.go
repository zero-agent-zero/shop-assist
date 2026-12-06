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

	"shop-assist/internal/auth"
	"shop-assist/internal/builder"
	"shop-assist/internal/testdb"
)

func TestBuildAPIKeepsSelectionsAndPricesPrivate(t *testing.T) {
	db := testdb.Open(t)
	service, err := auth.New(db, strings.Repeat("x", 32), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterAuth(mux, service, "https://shop.example", true)
	RegisterBuilds(mux, db, service, "https://shop.example", true)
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

	expectStatus(call("GET", "/api/catalog", "", nil), 200)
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
	expectStatus(call("GET", "/api/presets", "", nil), 200)

	expectStatus(call("DELETE", path, "", owner), 204)
	expectStatus(call("GET", path, "", owner), 404)
}
