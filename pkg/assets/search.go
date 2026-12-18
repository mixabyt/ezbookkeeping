package assets

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/mayswind/ezbookkeeping/pkg/core"
)

// MaxSearchResults is the most search results returned
const MaxSearchResults = 20

var invalidSymbolChars = regexp.MustCompile(`[^A-Z0-9.\-]`)

// SearchResult is an asset found by name or symbol, ready to be added: Symbol is normalized like an
// asset code, ProviderId is what the price source needs
type SearchResult struct {
	Symbol     string
	ProviderId string
	Name       string
	Rank       int    // market cap rank of a coin, 0 when unknown
	Kind       string // stock type, e.g. "Common Stock" or "ETP"
}

// AssetSearcher finds assets by free text
type AssetSearcher interface {
	Search(c core.Context, query string) ([]SearchResult, error)
}

// NormalizeSymbol makes a provider symbol usable as an asset code: upper case, A-Z 0-9 . - only,
// at most 10 characters; empty when nothing is left
func NormalizeSymbol(symbol string) string {
	symbol = invalidSymbolChars.ReplaceAllString(strings.ToUpper(strings.TrimSpace(symbol)), "")
	symbol = strings.TrimLeft(symbol, ".-")

	if len(symbol) > 10 {
		symbol = symbol[:10]
	}

	return symbol
}

type coinGeckoSearchResponse struct {
	Coins []struct {
		Id            string `json:"id"`
		Name          string `json:"name"`
		Symbol        string `json:"symbol"`
		MarketCapRank int    `json:"market_cap_rank"`
	} `json:"coins"`
}

// Search finds coins on coingecko (ordered by coingecko relevance: market cap first)
func (s *CoinGeckoSource) Search(c core.Context, query string) ([]SearchResult, error) {
	req, err := http.NewRequestWithContext(c, http.MethodGet, s.BaseUrl+"/search?query="+url.QueryEscape(query), nil)

	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/json")

	if s.ApiKey != "" {
		req.Header.Set("x-cg-demo-api-key", s.ApiKey)
	}

	var body coinGeckoSearchResponse

	if err := doJson(s.HttpClient, req, &body); err != nil {
		return nil, fmt.Errorf("coingecko: %w", err)
	}

	results := make([]SearchResult, 0, MaxSearchResults)

	for _, coin := range body.Coins {
		symbol := NormalizeSymbol(coin.Symbol)

		if symbol == "" || coin.Id == "" {
			continue
		}

		results = append(results, SearchResult{Symbol: symbol, ProviderId: coin.Id, Name: coin.Name, Rank: coin.MarketCapRank})

		if len(results) >= MaxSearchResults {
			break
		}
	}

	return results, nil
}

type finnhubSearchResponse struct {
	Result []struct {
		Description   string `json:"description"`
		DisplaySymbol string `json:"displaySymbol"`
		Symbol        string `json:"symbol"`
		Type          string `json:"type"`
	} `json:"result"`
}

// Search finds US stocks and funds on finnhub by ticker or company name
func (s *FinnhubSource) Search(c core.Context, query string) ([]SearchResult, error) {
	if s.ApiKey == "" {
		return nil, fmt.Errorf("finnhub: api key is not configured")
	}

	req, err := http.NewRequestWithContext(c, http.MethodGet, s.BaseUrl+"/search?q="+url.QueryEscape(query)+"&exchange=US", nil)

	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Finnhub-Token", s.ApiKey)

	var body finnhubSearchResponse

	if err := doJson(s.HttpClient, req, &body); err != nil {
		return nil, fmt.Errorf("finnhub: %w", err)
	}

	results := make([]SearchResult, 0, MaxSearchResults)

	for _, item := range body.Result {
		ticker := strings.ToUpper(strings.TrimSpace(item.Symbol))
		symbol := NormalizeSymbol(item.DisplaySymbol)

		if symbol == "" || ticker == "" {
			continue
		}

		results = append(results, SearchResult{Symbol: symbol, ProviderId: ticker, Name: item.Description, Kind: item.Type})

		if len(results) >= MaxSearchResults {
			break
		}
	}

	return results, nil
}
