package push

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidate(t *testing.T) {
	keys := webpush.Keys{P256dh: "key", Auth: "auth"}
	tests := []struct {
		name     string
		endpoint string
		keys     webpush.Keys
		wantOK   bool
	}{
		{"chrome", "https://fcm.googleapis.com/fcm/send/abc", keys, true},
		{"safari", "https://web.push.apple.com/abc", keys, true},
		{"firefox", "https://updates.push.services.mozilla.com/wpush/v2/abc", keys, true},
		{"edge", "https://wns2-by3p.notify.windows.com/w/?token=abc", keys, true},

		{"empty", "", keys, false},
		{"not https", "http://fcm.googleapis.com/fcm/send/abc", keys, false},
		{"unknown host", "https://example.com/abc", keys, false},
		{"inside our network", "https://localhost/abc", keys, false},
		{"looks like a known host", "https://fcm.googleapis.com.example.com/abc", keys, false},
		{"known host as the user name", "https://fcm.googleapis.com@example.com/abc", keys, false},
		{"ends like a known host", "https://evilpush.apple.com/abc", keys, false},
		{"other port", "https://fcm.googleapis.com:8443/abc", keys, false},
		{"no keys", "https://fcm.googleapis.com/fcm/send/abc", webpush.Keys{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(Subscription{Endpoint: tt.endpoint, Keys: tt.keys})
			assert.Equal(t, tt.wantOK, err == nil)
		})
	}
}

// newSubscription makes the keys that a browser would make.
func newSubscription(t *testing.T, endpoint string) Subscription {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	encode := base64.RawURLEncoding.EncodeToString
	return Subscription{
		Endpoint: endpoint,
		Keys: webpush.Keys{
			P256dh: encode(key.PublicKey().Bytes()),
			Auth:   encode([]byte("16 random bytes!")),
		},
	}
}

func newClient(t *testing.T, httpClient *http.Client) *Client {
	t.Helper()
	private, public, err := webpush.GenerateVAPIDKeys()
	require.NoError(t, err)
	return NewClient(public, private, "https://example.com", httpClient)
}

func TestSend(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr string
	}{
		{"accepted", http.StatusCreated, ""},
		{"rejected", http.StatusForbidden, "status 403: bad key"},
		{"gone", http.StatusGone, ErrGone.Error()},
		{"not found", http.StatusNotFound, ErrGone.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got http.Header
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					got = r.Header
					http.Error(w, "bad key", tt.status)
				}),
			)
			defer server.Close()

			client := newClient(t, server.Client())
			err := client.Send(
				t.Context(),
				newSubscription(t, server.URL),
				Message{Title: "Hi", Body: "Test"},
			)
			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
			assert.Contains(t, got.Get("Authorization"), client.PublicKey())
			assert.Equal(t, "43200", got.Get("TTL"))
			assert.Equal(t, "high", got.Get("Urgency")) // or a sleeping phone may get it later
		})
	}
}

func TestSendDoesNotLeakTheEndpoint(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close() // nothing is listening anymore

	err := newClient(
		t,
		http.DefaultClient,
	).Send(t.Context(), newSubscription(t, server.URL+"/secret"), Message{})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret")
}

// Plays the phone: it decrypts what the push service gets. Without web_push and
// notification, iPhones have to wake up sw.js to show the alert.
func TestSendArrives(t *testing.T) {
	const auth = "16 random bytes!"
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	encode := base64.RawURLEncoding.EncodeToString
	s := Subscription{Endpoint: server.URL, Keys: webpush.Keys{
		P256dh: encode(key.PublicKey().Bytes()), Auth: encode([]byte(auth)),
	}}
	require.NoError(t, newClient(t, server.Client()).Send(t.Context(), s, Message{Title: "Hi", Body: "Test"}))
	assert.JSONEq(t, `{
		"title": "Hi", "body": "Test", "web_push": 8030,
		"notification": {"title": "Hi", "body": "Test", "navigate": "https://example.com", "tag": "heat"}
	}`, decrypt(t, key, auth, body))
}

func TestService(t *testing.T) {
	assert.Equal(t, "web.push.apple.com", Service(Subscription{Endpoint: "https://web.push.apple.com/secret"}))
	assert.Equal(t, "unknown", Service(Subscription{Endpoint: "https://bad host/secret"}))
}
