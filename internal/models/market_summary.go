package models

import "time"

// MarketSummary is a privacy-safe aggregate of marketplace activity. It never
// includes customer identities or individual request descriptions.
type MarketSummary struct {
	GeneratedAt       time.Time              `json:"generated_at"`
	From              time.Time              `json:"from"`
	To                time.Time              `json:"to"`
	Period            string                 `json:"period"`
	County            string                 `json:"county,omitempty"`
	ServiceType       string                 `json:"service_type,omitempty"`
	Overview          MarketOverview         `json:"overview"`
	Services          []MarketServiceDemand  `json:"services"`
	Areas             []MarketAreaDemand     `json:"areas"`
	HardToFill        []MarketHardToFill     `json:"hard_to_fill"`
	ISPLeaders        []MarketLeader         `json:"isp_leaders"`
	TechnicianLeaders []MarketLeader         `json:"technician_leaders"`
	BudgetBands       []MarketBudgetBand     `json:"budget_bands"`
	Speed             MarketSpeedSummary     `json:"speed"`
	Funnel            MarketConversionFunnel `json:"funnel"`
	Methodology       MarketMethodology      `json:"methodology"`
}

type MarketOverview struct {
	TotalRequests       int     `json:"total_requests"`
	OpenRequests        int     `json:"open_requests"`
	CompletedRequests   int     `json:"completed_requests"`
	ActiveTechnicians   int     `json:"active_technicians"`
	ActiveISPs          int     `json:"active_isps"`
	MedianBudget        float64 `json:"median_budget"`
	MedianAcceptedQuote float64 `json:"median_accepted_quote"`
	Currency            string  `json:"currency"`
}

type MarketServiceDemand struct {
	ServiceType      string  `json:"service_type"`
	Requests         int     `json:"requests"`
	Completed        int     `json:"completed"`
	Open             int     `json:"open"`
	PreviousRequests int     `json:"previous_requests"`
	ChangePercent    float64 `json:"change_percent"`
	MedianBudget     float64 `json:"median_budget"`
	MedianQuote      float64 `json:"median_quote"`
}

type MarketAreaDemand struct {
	County       string  `json:"county"`
	Town         string  `json:"town,omitempty"`
	Requests     int     `json:"requests"`
	Completed    int     `json:"completed"`
	TopService   string  `json:"top_service"`
	MedianBudget float64 `json:"median_budget"`
}

type MarketHardToFill struct {
	ServiceType         string  `json:"service_type"`
	OpenRequests        int     `json:"open_requests"`
	NoApplicationJobs   int     `json:"no_application_jobs"`
	NoApplicationRate   float64 `json:"no_application_rate"`
	AverageApplications float64 `json:"average_applications"`
}

type MarketLeader struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	CompletedJobs int     `json:"completed_jobs"`
	Rating        float64 `json:"rating"`
	ReviewCount   int     `json:"review_count"`
	County        string  `json:"county,omitempty"`
}

type MarketBudgetBand struct {
	Label          string `json:"label"`
	RequestCount   int    `json:"request_count"`
	QuotationCount int    `json:"quotation_count"`
}

type MarketSpeedSummary struct {
	Published      bool    `json:"published"`
	SampleCount    int     `json:"sample_count"`
	MedianDownload float64 `json:"median_download_mbps"`
	MedianUpload   float64 `json:"median_upload_mbps"`
	MedianLatency  float64 `json:"median_latency_ms"`
}

type MarketConversionFunnel struct {
	Requests            int     `json:"requests"`
	ReceivedResponse    int     `json:"received_response"`
	Assigned            int     `json:"assigned"`
	Completed           int     `json:"completed"`
	NoResponse          int     `json:"no_response"`
	MedianResponseHours float64 `json:"median_response_hours"`
}

type MarketMethodology struct {
	RequestCount           int    `json:"request_count"`
	AcceptedQuotationCount int    `json:"accepted_quotation_count"`
	SpeedTestCount         int    `json:"speed_test_count"`
	LeaderboardMinimum     int    `json:"leaderboard_minimum_completed_jobs"`
	SpeedMinimumSamples    int    `json:"speed_minimum_samples"`
	Note                   string `json:"note"`
}
