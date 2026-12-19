package models

import "encoding/json"

type AssetSubProductRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AssetProductCompact struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Category    string               `json:"category"`
	Overview    string               `json:"overview"`
	Collateral  json.RawMessage      `json:"collateral"`
	LoanTerms   json.RawMessage      `json:"loan_terms"`
	SubProducts []AssetSubProductRef `json:"sub_products"`
}

type AssetProductResult struct {
	Product           json.RawMessage `json:"product"`
	MatchedSubProduct json.RawMessage `json:"matched_sub_product,omitempty"`
}

type AssetFilterParams struct {
	Category           string
	CollateralRequired string
	NoCreditHistoryOK  *bool
	NoIncomeProofOnly  *bool
	MinAmountLTE       *float64
	Age                *int
}

type AssetFilterResult struct {
	Mode  string `json:"mode"` // "full" when <= 2 matches, "compact" when > 2
	Count int    `json:"count"`
	Items any    `json:"items"`
}

type AssetSearchResult struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Rank    float64         `json:"bm25_rank"`
	Payload json.RawMessage `json:"payload"`
}
