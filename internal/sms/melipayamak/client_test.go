package melipayamak

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func server(t *testing.T, reply string, got *url.Values) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/SendSMS/BaseServiceNumber" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if got != nil {
			*got, _ = url.ParseQuery(string(body))
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	c, err := New(Options{BaseURL: srv.URL, Username: "user", Password: "secret-key", BodyID: 12345})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSendOTP(t *testing.T) {
	var form url.Values
	c := server(t, `{"Value":"5012345678901234567","RetStatus":1,"StrRetStatus":"Ok"}`, &form)
	if err := c.SendOTP(context.Background(), "+989121234567", "042137"); err != nil {
		t.Fatal(err)
	}
	want := url.Values{"username": {"user"}, "password": {"secret-key"}, "text": {"042137"}, "to": {"09121234567"}, "bodyId": {"12345"}}
	if form.Encode() != want.Encode() {
		t.Fatalf("form %v, want %v", form, want)
	}
}

func TestSendOTPRejected(t *testing.T) {
	for reply, want := range map[string]string{
		`{"Value":"2"}`:     "insufficient credit",
		`{"Value":"-4"}`:    "not approved",
		`{"Value":"0"}`:     "wrong username",
		`{"Value":"12345"}`: "rejected (12345)",
		`not json`:          "unexpected reply",
	} {
		err := server(t, reply, nil).SendOTP(context.Background(), "+989121234567", "042137")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("reply %s: error %v, want %q", reply, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "secret-key") {
			t.Errorf("error leaks the password: %v", err)
		}
	}
}

func TestNewAndPhone(t *testing.T) {
	if _, err := New(Options{Username: "u", Password: "p"}); err == nil {
		t.Error("accepted a missing body id")
	}
	c, err := New(Options{Username: "u", Password: "p", BodyID: 1})
	if err != nil || c.endpoint != DefaultBaseURL+"/api/SendSMS/BaseServiceNumber" {
		t.Fatalf("default endpoint %v, %v", c, err)
	}
	if err := c.SendOTP(context.Background(), "09121234567", "000000"); err == nil {
		t.Error("accepted an unnormalized phone")
	}
}
