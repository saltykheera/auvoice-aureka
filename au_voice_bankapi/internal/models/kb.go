package models

import "encoding/json"

type KBProductSummary struct {
	ID                string   `json:"id"`
	Category          string   `json:"category"`
	Name              string   `json:"name"`
	TargetSegment     string   `json:"target_segment"`
	OnboardingStatus  string   `json:"onboarding_status"`
	ZeroBalance       bool     `json:"zero_balance"`
	BalanceMetric     string   `json:"balance_metric,omitempty"`
	MinBalanceINR     *int64   `json:"min_balance_inr"`
	MaxRatePct        *float64 `json:"max_rate_pct"`
	HasLounge         bool     `json:"has_lounge"`
	HasCashback       bool     `json:"has_cashback"`
	LockerDiscountPct *int     `json:"locker_discount_pct"`
	HasRM             bool     `json:"has_rm"`
	SummaryText       string   `json:"summary_text"`
}

type KBSearchHit struct {
	ID               string `json:"id"`
	Category         string `json:"category"`
	Name             string `json:"name"`
	TargetSegment    string `json:"target_segment"`
	OnboardingStatus string `json:"onboarding_status"`
	SummaryText      string `json:"summary_text"`
	Snippet          string `json:"snippet"`
}

type KBDataQualityFlag struct {
	ID                string  `json:"id"`
	Severity          string  `json:"severity"`
	Status            string  `json:"status"`
	ProductID         *string `json:"product_id"`
	Issue             string  `json:"issue"`
	ResolutionApplied string  `json:"resolution_applied"`
}

type KBProductDetail struct {
	Product json.RawMessage     `json:"product"`
	Flags   []KBDataQualityFlag `json:"flags"`
}
