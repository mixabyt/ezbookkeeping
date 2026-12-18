package assets

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mayswind/ezbookkeeping/pkg/core"
)

func TestCoinGeckoSource_FetchUsdPrices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/simple/price", r.URL.Path)
		assert.Equal(t, "bitcoin,binancecoin,nope", r.URL.Query().Get("ids"))
		assert.Equal(t, "usd", r.URL.Query().Get("vs_currencies"))
		assert.Equal(t, "demo", r.Header.Get("x-cg-demo-api-key"))
		_, _ = w.Write([]byte(`{"bitcoin":{"usd":104250.5},"binancecoin":{"usd":712.1}}`))
	}))
	defer server.Close()

	source := &CoinGeckoSource{BaseUrl: server.URL, ApiKey: "demo", HttpClient: server.Client()}
	prices, err := source.FetchUsdPrices(core.NewNullContext(), []string{"bitcoin", "binancecoin", "nope"})

	require.NoError(t, err)
	assert.Equal(t, map[string]float64{"bitcoin": 104250.5, "binancecoin": 712.1}, prices)
}

func TestCoinGeckoSource_RateLimited(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	source := &CoinGeckoSource{BaseUrl: server.URL, HttpClient: server.Client()}
	_, err := source.FetchUsdPrices(core.NewNullContext(), []string{"bitcoin"})

	assert.ErrorContains(t, err, "429")
}

func TestFinnhubSource_FetchUsdPrices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/quote", r.URL.Path)
		assert.Equal(t, "secret", r.Header.Get("X-Finnhub-Token"))
		assert.Empty(t, r.URL.Query().Get("token"), "key must not be in the url")

		switch r.URL.Query().Get("symbol") {
		case "AAPL":
			_, _ = w.Write([]byte(`{"c":231.47,"d":1.2,"t":1766000000}`))
		case "BRK.B":
			_, _ = w.Write([]byte(`{"c":502.3}`))
		default:
			_, _ = w.Write([]byte(`{"c":0,"d":null,"t":0}`))
		}
	}))
	defer server.Close()

	source := &FinnhubSource{BaseUrl: server.URL, ApiKey: "secret", HttpClient: server.Client()}
	prices, err := source.FetchUsdPrices(core.NewNullContext(), []string{"AAPL", "BRK.B", "NOPE"})

	require.NoError(t, err)
	assert.Equal(t, map[string]float64{"AAPL": 231.47, "BRK.B": 502.3}, prices)
}

func TestFinnhubSource_NoKey(t *testing.T) {
	source := &FinnhubSource{BaseUrl: "http://127.0.0.1:1", HttpClient: http.DefaultClient}
	_, err := source.FetchUsdPrices(core.NewNullContext(), []string{"AAPL"})

	assert.Error(t, err)
}

func TestFinnhubSource_AllFailed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	source := &FinnhubSource{BaseUrl: server.URL, ApiKey: "bad", HttpClient: server.Client()}
	_, err := source.FetchUsdPrices(core.NewNullContext(), []string{"AAPL", "MSFT"})

	assert.ErrorContains(t, err, "401")
}

func TestNormalizeSymbol(t *testing.T) {
	cases := map[string]string{
		"btc":                 "BTC",
		" brk.b ":             "BRK.B",
		"usd₮":                "USD",
		"$wif":                "WIF",
		".abc":                "ABC",
		"averyverylongsymbol": "AVERYVERYL",
		"🚀":                   "",
	}

	for in, want := range cases {
		assert.Equal(t, want, NormalizeSymbol(in), in)
	}
}

func TestCoinGeckoSource_Search(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/search", r.URL.Path)
		assert.Equal(t, "sol", r.URL.Query().Get("query"))
		_, _ = w.Write([]byte(`{"coins":[{"id":"solana","name":"Solana","symbol":"SOL","market_cap_rank":7},{"id":"weird","name":"Weird","symbol":"🚀"},{"id":"solv-protocol","name":"Solv Protocol","symbol":"SOLV","market_cap_rank":645}]}`))
	}))
	defer server.Close()

	source := &CoinGeckoSource{BaseUrl: server.URL, HttpClient: server.Client()}
	results, err := source.Search(core.NewNullContext(), "sol")

	require.NoError(t, err)
	assert.Equal(t, []SearchResult{
		{Symbol: "SOL", ProviderId: "solana", Name: "Solana", Rank: 7},
		{Symbol: "SOLV", ProviderId: "solv-protocol", Name: "Solv Protocol", Rank: 645},
	}, results)
}

func TestFinnhubSource_Search(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/search", r.URL.Path)
		assert.Equal(t, "take-two", r.URL.Query().Get("q"))
		assert.Equal(t, "US", r.URL.Query().Get("exchange"))
		assert.Equal(t, "secret", r.Header.Get("X-Finnhub-Token"))
		assert.Empty(t, r.URL.Query().Get("token"))
		_, _ = w.Write([]byte(`{"count":2,"result":[{"description":"Take-Two Interactive Software, Inc.","displaySymbol":"TTWO","symbol":"TTWO","type":"Common Stock"},{"description":"Berkshire B","displaySymbol":"BRK.B","symbol":"BRK.B","type":"Common Stock"}]}`))
	}))
	defer server.Close()

	source := &FinnhubSource{BaseUrl: server.URL, ApiKey: "secret", HttpClient: server.Client()}
	results, err := source.Search(core.NewNullContext(), "take-two")

	require.NoError(t, err)
	assert.Equal(t, []SearchResult{
		{Symbol: "TTWO", ProviderId: "TTWO", Name: "Take-Two Interactive Software, Inc.", Kind: "Common Stock"},
		{Symbol: "BRK.B", ProviderId: "BRK.B", Name: "Berkshire B", Kind: "Common Stock"},
	}, results)
}
