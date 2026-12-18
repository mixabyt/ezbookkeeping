// Package assets fetches prices of assets (fork): crypto from coingecko, stocks from finnhub.
// Prices are in USD.
package assets

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/mayswind/ezbookkeeping/pkg/core"
)

const (
	// DefaultCoinGeckoBaseUrl is the public coingecko api
	DefaultCoinGeckoBaseUrl = "https://api.coingecko.com/api/v3"

	// DefaultFinnhubBaseUrl is the finnhub api
	DefaultFinnhubBaseUrl = "https://finnhub.io/api/v1"

	maxResponseSize = 1 << 20
)

// PriceSource returns USD prices by provider ids. A missing id in the result means the provider
// does not know it; an error means the request as a whole failed.
type PriceSource interface {
	FetchUsdPrices(c core.Context, providerIds []string) (map[string]float64, error)
}

// CoinGeckoSource fetches crypto prices from coingecko simple/price (one request for all coins)
type CoinGeckoSource struct {
	BaseUrl    string
	ApiKey     string
	HttpClient *http.Client
}

// FetchUsdPrices returns USD prices by coingecko coin id (e.g. bitcoin, ethereum, binancecoin)
func (s *CoinGeckoSource) FetchUsdPrices(c core.Context, providerIds []string) (map[string]float64, error) {
	result := make(map[string]float64, len(providerIds))

	if len(providerIds) < 1 {
		return result, nil
	}

	query := url.Values{}
	query.Set("ids", strings.Join(providerIds, ","))
	query.Set("vs_currencies", "usd")

	req, err := http.NewRequestWithContext(c, http.MethodGet, s.BaseUrl+"/simple/price?"+query.Encode(), nil)

	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/json")

	if s.ApiKey != "" {
		req.Header.Set("x-cg-demo-api-key", s.ApiKey)
	}

	var body map[string]map[string]float64

	if err := doJson(s.HttpClient, req, &body); err != nil {
		return nil, fmt.Errorf("coingecko: %w", err)
	}

	for _, id := range providerIds {
		if prices, ok := body[id]; ok {
			if price, ok := prices["usd"]; ok && price > 0 {
				result[id] = price
			}
		}
	}

	return result, nil
}

// FinnhubSource fetches stock prices from finnhub quote (one request per ticker)
type FinnhubSource struct {
	BaseUrl    string
	ApiKey     string
	HttpClient *http.Client
}

type finnhubQuote struct {
	Current float64 `json:"c"`
}

// FetchUsdPrices returns the last price by ticker (US exchanges, USD). The key goes in a header,
// not in the url, so it never appears in logs of urls.
func (s *FinnhubSource) FetchUsdPrices(c core.Context, providerIds []string) (map[string]float64, error) {
	result := make(map[string]float64, len(providerIds))

	if len(providerIds) < 1 {
		return result, nil
	}

	if s.ApiKey == "" {
		return nil, fmt.Errorf("finnhub: api key is not configured")
	}

	var lastErr error

	for _, ticker := range providerIds {
		req, err := http.NewRequestWithContext(c, http.MethodGet, s.BaseUrl+"/quote?symbol="+url.QueryEscape(ticker), nil)

		if err != nil {
			return nil, err
		}

		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Finnhub-Token", s.ApiKey)

		var quote finnhubQuote

		if err := doJson(s.HttpClient, req, &quote); err != nil {
			lastErr = fmt.Errorf("finnhub %s: %w", ticker, err)
			continue
		}

		// finnhub answers zeros for an unknown ticker
		if quote.Current > 0 {
			result[ticker] = quote.Current
		}
	}

	if len(result) < 1 && lastErr != nil {
		return nil, lastErr
	}

	return result, nil
}

func doJson(client *http.Client, req *http.Request, target any) error {
	resp, err := client.Do(req)

	if err != nil {
		return err
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))

	if err != nil {
		return err
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("response code is %d", resp.StatusCode)
	}

	return json.Unmarshal(body, target)
}
