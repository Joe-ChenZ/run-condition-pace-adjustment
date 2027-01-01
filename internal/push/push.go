// Package push sends notifications to browsers with web push.
package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// Subscription is one browser that wants alerts. The browser creates it: an
// endpoint, which is a private URL at Google, Apple, Mozilla or Microsoft, and
// the keys to encrypt messages for it.
type Subscription = webpush.Subscription

// Message is what the phone shows.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// payload has the message twice. Most browsers run the service worker (sw.js),
// which reads Title and Body. iPhones don't always wake it up, such as after a
// night. Since iOS 18.4, they can show an alert without it, if it has the fields
// below. This is called Declarative Web Push:
// https://webkit.org/blog/16535/meet-declarative-web-push/
type payload struct {
	Message
	WebPush      int          `json:"web_push"` // always 8030, which marks this format
	Notification notification `json:"notification"`
}

type notification struct {
	Message
	Navigate string `json:"navigate"` // the page to open after a tap
	Tag      string `json:"tag"`      // a new alert replaces the old one, as in sw.js
}

func (c *Client) payload(m Message) payload {
	return payload{
		Message:      m,
		WebPush:      8030,
		Notification: notification{Message: m, Navigate: c.subject, Tag: "heat"},
	}
}

// Service returns which push service a subscription belongs to, such as
// web.push.apple.com. Unlike the whole endpoint, it's safe to log.
func Service(s Subscription) string {
	u, err := url.Parse(s.Endpoint)
	if err != nil {
		return "unknown"
	}
	return u.Hostname()
}

var errBadSubscription = errors.New("invalid push subscription")

// ErrGone means the push service doesn't know the subscription: the person
// turned alerts off, or it's so new that it isn't active yet.
var ErrGone = errors.New("push subscription is gone")

// Validate checks a subscription sent by a browser. The server makes a request
// to the endpoint, so only known push services are allowed. Otherwise anyone
// could make the server call any address, even inside its own network.
func Validate(s Subscription) error {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.Port() != "" || !knownHost(u.Hostname()) {
		return errBadSubscription
	}
	if s.Keys.P256dh == "" || s.Keys.Auth == "" {
		return errBadSubscription
	}
	return nil
}

func knownHost(host string) bool {
	return host == "fcm.googleapis.com" || // Chrome, and most Android browsers
		strings.HasSuffix(host, ".push.apple.com") || // Safari
		strings.HasSuffix(host, ".push.services.mozilla.com") || // Firefox
		strings.HasSuffix(host, ".notify.windows.com") // Edge
}

// Client sends messages. The keys (called VAPID) prove to the push services
// that messages come from the same server the person subscribed to.
type Client struct {
	publicKey  string
	privateKey string
	subject    string
	http       *http.Client
}

// NewClient returns a Client. The subject is the URL of the website: push
// services want to know who sends the messages, and a tap on an alert opens it.
func NewClient(publicKey, privateKey, subject string, httpClient *http.Client) *Client {
	return &Client{publicKey: publicKey, privateKey: privateKey, subject: subject, http: httpClient}
}

// PublicKey is what the browser needs to subscribe. It isn't secret.
func (c *Client) PublicKey() string {
	return c.publicKey
}

func (c *Client) Send(ctx context.Context, s Subscription, m Message) error {
	body, err := json.Marshal(c.payload(m))
	if err != nil {
		return fmt.Errorf("encode message: %w", err)
	}
	resp, err := webpush.SendNotificationWithContext(ctx, body, &s, &webpush.Options{
		HTTPClient:      c.http,
		Subscriber:      c.subject,
		TTL:             12 * 3600, // 12 hours to keep trying if the phone is offline
		Urgency:         webpush.UrgencyHigh,
		VAPIDPublicKey:  c.publicKey,
		VAPIDPrivateKey: c.privateKey,
	})
	if err != nil {
		// Leave the URL out of the error: whoever has it can reach that phone.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("send push message: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound {
		return ErrGone
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		reason, _ := io.ReadAll(io.LimitReader(resp.Body, 300)) // only for the log
		return fmt.Errorf("send push message: status %d: %s", resp.StatusCode, reason)
	}
	return nil
}
