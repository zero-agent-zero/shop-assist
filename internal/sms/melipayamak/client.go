// Package melipayamak sends sign-in codes through Melipayamak's shared service
// line with an approved template (pattern SMS). It implements auth.Sender.
//
// The call is the REST form of SendByBaseNumber, as Melipayamak's own SDK
// makes it: POST form fields username, password, text, to and bodyId to
// /api/SendSMS/BaseServiceNumber. The reply is JSON whose Value is the message
// id (more than 15 digits) on success, or an error number.
package melipayamak

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is Melipayamak's REST origin.
const DefaultBaseURL = "https://rest.payamak-panel.com"

// Options configures a Client.
type Options struct {
	BaseURL  string // default DefaultBaseURL
	Username string // panel username
	Password string // secret: the console API key or panel password, never logged
	// BodyID is the approved template; its only variable is the code.
	BodyID int
	// HTTPClient defaults to a client with a 10 s timeout.
	HTTPClient *http.Client
}

// Client sends OTP codes by Melipayamak.
type Client struct {
	endpoint string
	username string
	password string
	bodyID   string
	http     *http.Client
}

// New builds a Client.
func New(o Options) (*Client, error) {
	if o.Username == "" || o.Password == "" || o.BodyID <= 0 {
		return nil, errors.New("melipayamak: username, password and a template body id are required")
	}
	if o.BaseURL == "" {
		o.BaseURL = DefaultBaseURL
	}
	base, err := url.Parse(strings.TrimSuffix(o.BaseURL, "/"))
	if err != nil || base.Hostname() == "" || (base.Scheme != "https" && base.Scheme != "http") {
		return nil, errors.New("melipayamak: base URL must be an HTTP(S) origin")
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		endpoint: base.String() + "/api/SendSMS/BaseServiceNumber",
		username: o.Username,
		password: o.Password,
		bodyID:   fmt.Sprint(o.BodyID),
		http:     o.HTTPClient,
	}, nil
}

// SendOTP sends code to phone, given as +989XXXXXXXXX.
func (c *Client) SendOTP(ctx context.Context, phone, code string) error {
	to, err := localNumber(phone)
	if err != nil {
		return err
	}
	form := url.Values{
		"username": {c.username},
		"password": {c.password},
		"text":     {code},
		"to":       {to},
		"bodyId":   {c.bodyID},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("melipayamak: build request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		// The error names only the endpoint: credentials travel in the body.
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		return fmt.Errorf("melipayamak: send: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return errors.New("melipayamak: read reply")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("melipayamak: HTTP %d", resp.StatusCode)
	}
	var reply struct {
		Value json.RawMessage `json:"Value"`
	}
	if err := json.Unmarshal(body, &reply); err != nil || len(reply.Value) == 0 {
		return errors.New("melipayamak: unexpected reply")
	}
	value := strings.Trim(string(reply.Value), `"`)
	if isRecID(value) {
		return nil
	}
	if meaning, ok := errorText[value]; ok {
		return fmt.Errorf("melipayamak: rejected (%s): %s", value, meaning)
	}
	return fmt.Errorf("melipayamak: rejected (%.20s)", value)
}

// localNumber turns +989XXXXXXXXX into 09XXXXXXXXX.
func localNumber(phone string) (string, error) {
	if len(phone) != 13 || !strings.HasPrefix(phone, "+989") || !digits(phone[1:]) {
		return "", errors.New("melipayamak: phone must be +989XXXXXXXXX")
	}
	return "0" + phone[3:], nil
}

// isRecID reports whether value is a message id: more than 15 digits.
func isRecID(value string) bool { return len(value) > 15 && digits(value) }

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// errorText is Melipayamak's documented list of SendByBaseNumber results.
var errorText = map[string]string{
	"-110": "use the API key instead of the password",
	"-109": "an allowed IP must be set in the panel",
	"-108": "IP blocked after failed attempts",
	"-10":  "a variable contains a link",
	"-7":   "sender number error",
	"-6":   "internal error",
	"-5":   "text does not match the template variables",
	"-4":   "template body id is invalid or not approved",
	"-3":   "line not defined",
	"-2":   "only one recipient per request",
	"-1":   "web service access is disabled",
	"0":    "wrong username or password",
	"2":    "insufficient credit",
	"6":    "system under maintenance",
	"7":    "text contains a filtered word",
	"10":   "user is not active",
	"11":   "not sent",
	"12":   "user documents incomplete",
	"16":   "no recipient found",
	"17":   "text is empty",
	"18":   "invalid recipient number",
	"19":   "hourly limit exceeded",
}
