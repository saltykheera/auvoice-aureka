package models

import "encoding/json"

type WealthProductResult struct {
	Product        json.RawMessage `json:"product"`
	MatchedSubPlan json.RawMessage `json:"matched_sub_plan,omitempty"`
	AMCNotice      string          `json:"amc_completeness_notice,omitempty"`
}

type WealthSearchResult struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Rank      float64         `json:"bm25_rank"`
	Payload   json.RawMessage `json:"payload"`
	AMCNotice string          `json:"amc_completeness_notice,omitempty"`
}
