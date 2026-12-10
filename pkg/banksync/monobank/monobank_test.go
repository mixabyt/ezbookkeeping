package monobank

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
)

func signBody(t *testing.T, key *secp256k1.PrivateKey, body []byte) string {
	t.Helper()
	hash := sha256.Sum256(body)
	compact := ecdsa.SignCompact(key, hash[:], false) // 1 byte recovery code + r||s
	return base64.StdEncoding.EncodeToString(compact[1:])
}

func newTestVerifier(t *testing.T) (*Verifier, *secp256k1.PrivateKey, *int) {
	t.Helper()
	key, err := secp256k1.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	fetches := 0
	bank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches++
		_ = json.NewEncoder(w).Encode(map[string]string{
			"serverKeyId":  "k1",
			"serverPubKey": base64.StdEncoding.EncodeToString(key.PubKey().SerializeUncompressed()),
		})
	}))
	t.Cleanup(bank.Close)
	return NewVerifier(bank.URL), key, &fetches
}

func TestVerify(t *testing.T) {
	v, key, fetches := newTestVerifier(t)
	body := []byte(`{"type":"StatementItem"}`)

	header := http.Header{}
	header.Set("X-Key-Id", "k1")
	header.Set("X-Sign", signBody(t, key, body))

	ok, err := v.Verify(context.Background(), header, body)
	if err != nil || !ok {
		t.Fatalf("valid signature: ok=%v err=%v", ok, err)
	}

	ok, err = v.Verify(context.Background(), header, []byte(`{"type":"forged"}`))
	if err != nil || ok {
		t.Fatalf("changed body: ok=%v err=%v", ok, err)
	}

	if *fetches != 1 {
		t.Fatalf("key must be cached, fetched %d times", *fetches)
	}
}

func TestVerifyBrokenSignature(t *testing.T) {
	v, _, _ := newTestVerifier(t)

	if _, err := v.Verify(context.Background(), http.Header{}, nil); !errors.Is(err, ErrNoSignature) {
		t.Fatalf("no sign: %v", err)
	}

	header := http.Header{}
	header.Set("X-Sign", base64.StdEncoding.EncodeToString([]byte("short")))
	if _, err := v.Verify(context.Background(), header, nil); !errors.Is(err, ErrBadSignatureFormat) {
		t.Fatalf("short sign: %v", err)
	}
}

func TestVerifyUnknownKeyId(t *testing.T) {
	v, key, _ := newTestVerifier(t)
	body := []byte(`{}`)
	header := http.Header{}
	header.Set("X-Key-Id", "rotated")
	header.Set("X-Sign", signBody(t, key, body))

	if _, err := v.Verify(context.Background(), header, body); !errors.Is(err, ErrUnknownKeyId) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseStatementItem(t *testing.T) {
	event, err := ParseStatementItem([]byte(`{"type":"StatementItem","data":{"account":"acc","statementItem":{"id":"tx1","time":1700000000,"description":"Сільпо","mcc":5411,"amount":-12345,"hold":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	item := event.Data.StatementItem
	if event.Data.Account != "acc" || item.Id != "tx1" || item.Mcc != 5411 || item.Amount != -12345 || !item.Hold || item.Description != "Сільпо" {
		t.Fatalf("parsed %+v", event)
	}

	if _, err := ParseStatementItem([]byte(`{"type":"StatementItem","data":{}}`)); !errors.Is(err, ErrInvalidWebhook) {
		t.Fatalf("empty item: %v", err)
	}
	if _, err := ParseStatementItem([]byte(`not json`)); !errors.Is(err, ErrInvalidWebhook) {
		t.Fatalf("broken json: %v", err)
	}
}

func TestSetWebhook(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   error
	}{
		{"success", http.StatusOK, nil},
		{"forbidden", http.StatusForbidden, ErrBadToken},
		{"unauthorized", http.StatusUnauthorized, ErrBadToken},
		{"rate limit", http.StatusTooManyRequests, ErrRateLimited},
		{"url rejected", http.StatusBadRequest, ErrRejected},
		{"bank failure", http.StatusBadGateway, ErrUnavailable},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotToken, gotUrl, gotPath string
			bank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotToken = r.Header.Get("X-Token")
				var body struct {
					WebHookUrl string `json:"webHookUrl"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				gotUrl = body.WebHookUrl
				w.WriteHeader(tc.status)
			}))
			defer bank.Close()

			err := NewRegistrar(bank.URL).SetWebhook(context.Background(), " mono-key ", "https://example.test/mono-webhook/abc")

			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if gotPath != setWebhookPath || gotToken != "mono-key" || gotUrl != "https://example.test/mono-webhook/abc" {
				t.Fatalf("request: path=%q token=%q url=%q", gotPath, gotToken, gotUrl)
			}
		})
	}
}

func TestSetWebhookBankUnreachable(t *testing.T) {
	bank := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := bank.URL
	bank.Close()

	if err := NewRegistrar(url).SetWebhook(context.Background(), "k", "u"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}
