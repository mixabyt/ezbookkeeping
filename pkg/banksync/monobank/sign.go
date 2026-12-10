// Package monobank verifies and parses Monobank personal webhooks and registers webhook urls.
package monobank

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/patrickmn/go-cache"
)

// DefaultBaseUrl is the monobank open api base url
const DefaultBaseUrl = "https://api.monobank.ua"

const (
	pubKeyPath      = "/bank/sync"
	currentKeyCache = "pubkey:current"
)

// Signature errors that mean the request is not from the bank (as opposed to key fetch failures)
var (
	ErrNoSignature        = errors.New("monobank: X-Sign header is missing")
	ErrBadSignatureFormat = errors.New("monobank: X-Sign has invalid format")
	ErrBadPubKey          = errors.New("monobank: bank public key is invalid")
	ErrUnknownKeyId       = errors.New("monobank: unknown X-Key-Id")
)

type serverPubKey struct {
	ServerKeyId  string `json:"serverKeyId"`
	ServerPubKey string `json:"serverPubKey"`
}

// Verifier checks the ECDSA secp256k1 signature of webhook body.
// X-Sign is base64 of r||s (64 bytes, not DER) over SHA-256 of the raw body, X-Key-Id selects the key.
type Verifier struct {
	baseUrl string
	client  *http.Client
	keys    *cache.Cache
}

// NewVerifier returns a verifier fetching bank public keys from baseUrl
func NewVerifier(baseUrl string) *Verifier {
	return &Verifier{
		baseUrl: baseUrl,
		client:  &http.Client{Timeout: 5 * time.Second},
		keys:    cache.New(5*time.Minute, 10*time.Minute),
	}
}

// Verify returns whether raw body is signed by the bank. A non-nil error means the
// signature could not be checked: ErrNoSignature / ErrBadSignatureFormat mean the
// request is broken, other errors (key fetch) may succeed on retry.
func (v *Verifier) Verify(ctx context.Context, header http.Header, raw []byte) (bool, error) {
	sign := header.Get("X-Sign")

	if sign == "" {
		return false, ErrNoSignature
	}

	sig, err := base64.StdEncoding.DecodeString(sign)

	if err != nil || len(sig) != 64 {
		return false, ErrBadSignatureFormat
	}

	var r, s secp256k1.ModNScalar

	if r.SetByteSlice(sig[:32]) || s.SetByteSlice(sig[32:]) {
		return false, ErrBadSignatureFormat
	}

	pub, err := v.pubKeyFor(ctx, header.Get("X-Key-Id"))

	if err != nil {
		return false, err
	}

	hash := sha256.Sum256(raw)

	return ecdsa.NewSignature(&r, &s).Verify(hash[:], pub), nil
}

// SetKey puts a known key into cache (used by tests)
func (v *Verifier) SetKey(keyId string, key *secp256k1.PublicKey) {
	v.keys.Set(keyId, key, cache.NoExpiration)
	v.keys.Set(currentKeyCache, key, cache.DefaultExpiration)
}

// pubKeyFor returns the bank key by id. A key with known id is cached forever: the bank
// rotates keys by issuing a new id, and webhooks signed by the old one may still arrive from the spool.
func (v *Verifier) pubKeyFor(ctx context.Context, keyId string) (*secp256k1.PublicKey, error) {
	cacheKey := keyId

	if cacheKey == "" {
		cacheKey = currentKeyCache
	}

	if cached, found := v.keys.Get(cacheKey); found {
		return cached.(*secp256k1.PublicKey), nil
	}

	fetched, err := v.fetchPubKey(ctx)

	if err != nil {
		return nil, err
	}

	keyRaw, err := base64.StdEncoding.DecodeString(fetched.ServerPubKey)

	if err != nil {
		return nil, errors.Join(ErrBadPubKey, err)
	}

	pub, err := secp256k1.ParsePubKey(keyRaw)

	if err != nil {
		return nil, errors.Join(ErrBadPubKey, err)
	}

	v.SetKey(fetched.ServerKeyId, pub)

	if keyId != "" && fetched.ServerKeyId != keyId {
		return nil, fmt.Errorf("%w: request is signed by %s, bank returns %s", ErrUnknownKeyId, keyId, fetched.ServerKeyId)
	}

	return pub, nil
}

func (v *Verifier) fetchPubKey(ctx context.Context) (*serverPubKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.baseUrl+pubKeyPath, nil)

	if err != nil {
		return nil, err
	}

	resp, err := v.client.Do(req)

	if err != nil {
		return nil, fmt.Errorf("monobank %s: %w", pubKeyPath, err)
	}

	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("monobank %s: status %d", pubKeyPath, resp.StatusCode)
	}

	key := &serverPubKey{}

	if err := json.NewDecoder(resp.Body).Decode(key); err != nil {
		return nil, fmt.Errorf("monobank %s: decode: %w", pubKeyPath, err)
	}

	if key.ServerPubKey == "" || key.ServerKeyId == "" {
		return nil, fmt.Errorf("monobank %s: empty response", pubKeyPath)
	}

	return key, nil
}
