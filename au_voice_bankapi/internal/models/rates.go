package models

type RateDocument struct {
	DocID         int64  `json:"doc_id"`
	DocCode       string `json:"doc_code"`
	Title         string `json:"title"`
	BankName      string `json:"bank_name"`
	EffectiveFrom string `json:"effective_from"`
	Disclaimer    string `json:"disclaimer"`
}

type ProductSearchHit struct {
	EntityType    string `json:"entity_type"`
	EntityID      int64  `json:"entity_id"`
	CanonicalName string `json:"canonical_name"`
}

type SavingsVariantRate struct {
	EffectiveFrom   string `json:"effective_from"`
	Residency       string `json:"residency"`
	AccountCategory string `json:"account_category"`
	VariantName     string `json:"variant_name"`
	UrbanMinBalance *int   `json:"urban_min_balance"`
	CoreMinBalance  *int   `json:"core_min_balance"`
	BalanceMetric   string `json:"balance_metric"`
	SourcePage      int    `json:"source_page"`
}

type SavingsInterestSlab struct {
	EffectiveFrom string   `json:"effective_from"`
	Residency     string   `json:"residency"`
	SlabCode      string   `json:"slab_code"`
	SlabLabel     string   `json:"slab_label"`
	MinBalanceINR int64    `json:"min_balance_inr"`
	MaxBalanceINR *int64   `json:"max_balance_inr"`
	RatePct       *float64 `json:"rate_pct"`
	SpecialNote   string   `json:"special_note,omitempty"`
	SourcePage    int      `json:"source_page"`
}

type SavingsSlabBreakdown struct {
	SlabCode       string   `json:"slab_code"`
	SlabLabel      string   `json:"slab_label"`
	AmountInSlab   int64    `json:"amount_in_slab"`
	RatePct        *float64 `json:"rate_pct"`
	AnnualInterest float64  `json:"annual_interest"`
}

type SavingsInterestCalc struct {
	Residency             string                 `json:"residency"`
	BalanceINR            int64                  `json:"balance_inr"`
	MatchedSlab           *SavingsInterestSlab   `json:"matched_slab,omitempty"`
	TotalAnnualInterest   float64                `json:"total_annual_interest"`
	EffectiveRatePct      float64                `json:"effective_rate_pct"`
	ContactBranchRequired bool                   `json:"contact_branch_required"`
	Breakdown             []SavingsSlabBreakdown `json:"breakdown"`
}

type FDRate struct {
	EffectiveFrom string  `json:"effective_from"`
	Residency     string  `json:"residency"`
	DepositType   string  `json:"deposit_type"`
	IsCallable    bool    `json:"is_callable"`
	CustomerType  string  `json:"customer_type"`
	MinAmountINR  int64   `json:"min_amount_inr"`
	MaxAmountINR  int64   `json:"max_amount_inr"`
	TenureLabel   string  `json:"tenure_label"`
	MinDays       int     `json:"min_days"`
	MaxDays       int     `json:"max_days"`
	RatePct       float64 `json:"rate_pct"`
	SourcePage    int     `json:"source_page"`
}

type FDOverview struct {
	EffectiveFrom         string `json:"effective_from"`
	Residency             string `json:"residency"`
	TenureLabel           string `json:"tenure_label"`
	MinDays               int    `json:"min_days"`
	MaxDays               int    `json:"max_days"`
	CallableRegular       string `json:"callable_regular"`
	CallableSeniorCitizen string `json:"callable_senior_citizen"`
	NonCallableRegular    string `json:"non_callable_regular"`
	SourcePage            int    `json:"source_page"`
}

type FCNRRate struct {
	EffectiveFrom string  `json:"effective_from"`
	Currency      string  `json:"currency"`
	AmountBand    string  `json:"amount_band"`
	TenureLabel   string  `json:"tenure_label"`
	MinYears      int     `json:"min_years"`
	MaxYearsExcl  *int    `json:"max_years_excl"`
	RatePct       float64 `json:"rate_pct"`
	SourcePage    int     `json:"source_page"`
}

type FCNROverview struct {
	EffectiveFrom string `json:"effective_from"`
	CurrencyBand  string `json:"currency_band"`
	Yr1To2        string `json:"yr_1_to_2"`
	Yr2To3        string `json:"yr_2_to_3"`
	Yr3To4        string `json:"yr_3_to_4"`
	Yr4To5        string `json:"yr_4_to_5"`
	Yr5Max        string `json:"yr_5_max"`
	SourcePage    int    `json:"source_page"`
}

type LoanRate struct {
	EffectiveFrom     string  `json:"effective_from"`
	ID                int64   `json:"id"`
	LoanCategory      string  `json:"loan_category"`
	SubVariant        string  `json:"sub_variant"`
	RateType          string  `json:"rate_type,omitempty"`
	TenureSlab        string  `json:"tenure_slab,omitempty"`
	AmountRangeText   string  `json:"amount_range_text,omitempty"`
	MaxRatePct        float64 `json:"max_rate_pct"`
	RateDisplay       string  `json:"rate_display"`
	ProcessingFeeText string  `json:"processing_fee_text"`
	Notes             string  `json:"notes,omitempty"`
	SourcePage        int     `json:"source_page"`
}

type LoanOverview struct {
	EffectiveFrom     string `json:"effective_from"`
	LoanCategory      string `json:"loan_category"`
	SubVariant        string `json:"sub_variant"`
	RateType          string `json:"rate_type"`
	TenureSlabs       string `json:"tenure_slabs"`
	AmountRange       string `json:"amount_range"`
	RateOfInterest    string `json:"rate_of_interest"`
	ProcessingCharges string `json:"processing_charges"`
	Notes             string `json:"notes,omitempty"`
	SourcePage        int    `json:"source_page"`
}

type LockerCharge struct {
	EffectiveFrom  string `json:"effective_from"`
	LockerSize     string `json:"locker_size"`
	BranchCategory string `json:"branch_category"`
	BranchTierHint string `json:"branch_tier_hint"`
	AnnualRentINR  int    `json:"annual_rent_inr"`
	SourcePage     int    `json:"source_page"`
}

type LockerOverview struct {
	EffectiveFrom string `json:"effective_from"`
	LockerSize    string `json:"locker_size"`
	CatAMetro     *int   `json:"cat_a_metro"`
	CatBUrban     *int   `json:"cat_b_urban"`
	CatCSemiUrban *int   `json:"cat_c_semi_urban"`
	CatDRural     *int   `json:"cat_d_rural"`
	SourcePage    int    `json:"source_page"`
}

type CreditCardProduct struct {
	EffectiveFrom        string   `json:"effective_from"`
	ID                   int64    `json:"id"`
	CardName             string   `json:"card_name"`
	CardNameNorm         string   `json:"card_name_norm"`
	FeeFrequency         string   `json:"fee_frequency"`
	BaseFeeINR           float64  `json:"base_fee_inr"`
	PlusApplicableTaxes  bool     `json:"plus_applicable_taxes"`
	FeeRawText           string   `json:"fee_raw_text"`
	ForexMarkupPct       *float64 `json:"forex_markup_pct"`
	RevolvingRateMonthly float64  `json:"revolving_rate_monthly"`
	RevolvingRateAnnual  float64  `json:"revolving_rate_annual"`
	CashAdvanceWaived    bool     `json:"cash_advance_waived"`
	SourcePage           int      `json:"source_page"`
}

type DebitCardProduct struct {
	EffectiveFrom       string  `json:"effective_from"`
	ID                  int64   `json:"id"`
	CardName            string  `json:"card_name"`
	CardNameNorm        string  `json:"card_name_norm"`
	BaseAnnualFeeINR    float64 `json:"base_annual_fee_inr"`
	WaiverConditions    string  `json:"waiver_conditions"`
	CrossCurrencyMarkup string  `json:"cross_currency_markup"`
	GSTNote             string  `json:"gst_note"`
	SourcePage          int     `json:"source_page"`
}

type TransferCharge struct {
	EffectiveFrom string   `json:"effective_from"`
	TransferMode  string   `json:"transfer_mode"`
	Direction     string   `json:"direction"`
	MinAmountINR  *int64   `json:"min_amount_inr"`
	MaxAmountINR  *int64   `json:"max_amount_inr"`
	FeeAmountINR  *float64 `json:"fee_amount_inr"`
	FeeDisplay    string   `json:"fee_display"`
	SourcePage    int      `json:"source_page"`
}

type ServiceCharge struct {
	EffectiveFrom    string   `json:"effective_from"`
	ID               int64    `json:"id"`
	ServiceCategory  string   `json:"service_category"`
	ChargeName       string   `json:"charge_name"`
	DirectionOrScope string   `json:"direction_or_scope"`
	MinAmountINR     *int64   `json:"min_amount_inr"`
	MaxAmountINR     *int64   `json:"max_amount_inr"`
	FeeAmountINR     *float64 `json:"fee_amount_inr"`
	FeeDisplay       string   `json:"fee_display"`
	SourcePage       int      `json:"source_page"`
}
