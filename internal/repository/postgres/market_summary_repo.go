package postgres

import (
	"context"
	"database/sql"
	"math"
	"strings"
	"time"

	"ispilolite/internal/models"
)

const (
	marketLeaderboardMinimum  = 3
	marketSpeedMinimumSamples = 10
)

// GetMarketSummary calculates live marketplace aggregates. All queries return
// grouped statistics only; no customer identifiers or free-text fields leave
// the repository.
func (r *CardsRepository) GetMarketSummary(ctx context.Context, county, serviceType, period string) (*models.MarketSummary, error) {
	now := time.Now().UTC()
	duration, normalizedPeriod := marketPeriod(period)
	since := now.Add(-duration)
	previousSince := since.Add(-duration)
	county = strings.TrimSpace(county)
	serviceType = strings.TrimSpace(serviceType)

	summary := &models.MarketSummary{
		GeneratedAt:       now,
		From:              since,
		To:                now,
		Period:            normalizedPeriod,
		County:            county,
		ServiceType:       serviceType,
		Overview:          models.MarketOverview{Currency: "KES"},
		Services:          []models.MarketServiceDemand{},
		Areas:             []models.MarketAreaDemand{},
		HardToFill:        []models.MarketHardToFill{},
		ISPLeaders:        []models.MarketLeader{},
		TechnicianLeaders: []models.MarketLeader{},
		BudgetBands:       []models.MarketBudgetBand{},
		Methodology: models.MarketMethodology{
			LeaderboardMinimum:  marketLeaderboardMinimum,
			SpeedMinimumSamples: marketSpeedMinimumSamples,
			Note:                "Requests are counted when created. Typical prices use the median, so unusually high or low values do not distort them. Leaderboards use verified completed work and are not paid placements. Speed figures include accepted public tests only.",
		},
	}

	if err := r.loadMarketOverview(ctx, summary, since, county, serviceType); err != nil {
		return nil, err
	}
	if err := r.loadMarketServices(ctx, summary, since, previousSince, county, serviceType); err != nil {
		return nil, err
	}
	if err := r.loadMarketAreas(ctx, summary, since, county, serviceType); err != nil {
		return nil, err
	}
	if err := r.loadHardToFill(ctx, summary, since, county, serviceType); err != nil {
		return nil, err
	}
	if err := r.loadMarketLeaders(ctx, summary, since, county, serviceType); err != nil {
		return nil, err
	}
	if err := r.loadBudgetBands(ctx, summary, since, county, serviceType); err != nil {
		return nil, err
	}
	if err := r.loadMarketSpeed(ctx, summary, since, county); err != nil {
		return nil, err
	}
	if err := r.loadMarketFunnel(ctx, summary, since, county, serviceType); err != nil {
		return nil, err
	}

	summary.Methodology.RequestCount = summary.Overview.TotalRequests
	return summary, nil
}

func marketPeriod(raw string) (time.Duration, string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "7d":
		return 7 * 24 * time.Hour, "7d"
	case "90d":
		return 90 * 24 * time.Hour, "90d"
	case "365d", "1y":
		return 365 * 24 * time.Hour, "365d"
	default:
		return 30 * 24 * time.Hour, "30d"
	}
}

func (r *CardsRepository) loadMarketOverview(ctx context.Context, summary *models.MarketSummary, since time.Time, county, serviceType string) error {
	var medianBudget sql.NullFloat64
	err := r.reader.QueryRowContext(ctx, `
		SELECT count(*),
			count(*) FILTER (WHERE status='open' AND is_available=true),
			count(*) FILTER (WHERE status='completed'),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY budget) FILTER (WHERE budget > 0)
		FROM service_requests
		WHERE deleted_at IS NULL AND created_at >= $1
			AND ($2='' OR lower(county)=lower($2))
			AND ($3='' OR lower(service_type)=lower($3))`, since, county, serviceType).
		Scan(&summary.Overview.TotalRequests, &summary.Overview.OpenRequests, &summary.Overview.CompletedRequests, &medianBudget)
	if err != nil {
		return err
	}
	if medianBudget.Valid {
		summary.Overview.MedianBudget = medianBudget.Float64
	}

	err = r.reader.QueryRowContext(ctx, `SELECT count(*) FROM users
		WHERE status='active' AND role IN ('technician','both')
		AND ($1='' OR lower(county)=lower($1))`, county).Scan(&summary.Overview.ActiveTechnicians)
	if err != nil {
		return err
	}
	err = r.reader.QueryRowContext(ctx, `SELECT count(*) FROM isps
		WHERE is_active=true AND ($1='' OR lower(county)=lower($1))`, county).Scan(&summary.Overview.ActiveISPs)
	if err != nil {
		return err
	}

	var medianQuote sql.NullFloat64
	err = r.reader.QueryRowContext(ctx, `
		SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY q.total_amount)
		FROM quotations q
		JOIN service_requests s ON s.id=q.request_id
		WHERE q.status='ACCEPTED' AND q.created_at >= $1 AND q.total_amount > 0
			AND s.deleted_at IS NULL
			AND ($2='' OR lower(s.county)=lower($2))
			AND ($3='' OR lower(s.service_type)=lower($3))`, since, county, serviceType).Scan(&medianQuote)
	if err != nil {
		return err
	}
	if medianQuote.Valid {
		summary.Overview.MedianAcceptedQuote = medianQuote.Float64
	}
	return nil
}

func (r *CardsRepository) loadMarketServices(ctx context.Context, summary *models.MarketSummary, since, previousSince time.Time, county, serviceType string) error {
	rows, err := r.reader.QueryContext(ctx, `
		WITH current_period AS (
			SELECT service_type, count(*) requests,
				count(*) FILTER (WHERE status='completed') completed,
				count(*) FILTER (WHERE status='open' AND is_available=true) open,
				percentile_cont(0.5) WITHIN GROUP (ORDER BY budget) FILTER (WHERE budget > 0) median_budget
			FROM service_requests
			WHERE deleted_at IS NULL AND created_at >= $1
				AND ($3='' OR lower(county)=lower($3))
				AND ($4='' OR lower(service_type)=lower($4))
			GROUP BY service_type
		), previous_period AS (
			SELECT service_type, count(*) requests
			FROM service_requests
			WHERE deleted_at IS NULL AND created_at >= $2 AND created_at < $1
				AND ($3='' OR lower(county)=lower($3))
				AND ($4='' OR lower(service_type)=lower($4))
			GROUP BY service_type
		), accepted_quotes AS (
			SELECT s.service_type,
				percentile_cont(0.5) WITHIN GROUP (ORDER BY q.total_amount) median_quote
			FROM quotations q JOIN service_requests s ON s.id=q.request_id
			WHERE q.status='ACCEPTED' AND q.created_at >= $1 AND q.total_amount > 0
				AND s.deleted_at IS NULL
				AND ($3='' OR lower(s.county)=lower($3))
				AND ($4='' OR lower(s.service_type)=lower($4))
			GROUP BY s.service_type
		)
		SELECT c.service_type,c.requests,c.completed,c.open,
			COALESCE(p.requests,0),COALESCE(c.median_budget,0),COALESCE(q.median_quote,0)
		FROM current_period c
		LEFT JOIN previous_period p ON p.service_type=c.service_type
		LEFT JOIN accepted_quotes q ON q.service_type=c.service_type
		ORDER BY c.requests DESC,c.service_type LIMIT 12`, since, previousSince, county, serviceType)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item models.MarketServiceDemand
		if err := rows.Scan(&item.ServiceType, &item.Requests, &item.Completed, &item.Open, &item.PreviousRequests, &item.MedianBudget, &item.MedianQuote); err != nil {
			return err
		}
		if item.PreviousRequests > 0 {
			item.ChangePercent = math.Round(((float64(item.Requests-item.PreviousRequests)/float64(item.PreviousRequests))*100)*10) / 10
		} else if item.Requests > 0 {
			item.ChangePercent = 100
		}
		summary.Services = append(summary.Services, item)
	}
	return rows.Err()
}

func (r *CardsRepository) loadMarketAreas(ctx context.Context, summary *models.MarketSummary, since time.Time, county, serviceType string) error {
	rows, err := r.reader.QueryContext(ctx, `
		WITH filtered AS (
			SELECT county,town,service_type,status,budget
			FROM service_requests
			WHERE deleted_at IS NULL AND created_at >= $1
				AND ($2='' OR lower(county)=lower($2))
				AND ($3='' OR lower(service_type)=lower($3))
		), area_totals AS (
			SELECT county,town,count(*) requests,
				count(*) FILTER (WHERE status='completed') completed,
				percentile_cont(0.5) WITHIN GROUP (ORDER BY budget) FILTER (WHERE budget > 0) median_budget
			FROM filtered GROUP BY county,town
		), service_rank AS (
			SELECT county,town,service_type,count(*) service_requests,
				row_number() OVER (PARTITION BY county,town ORDER BY count(*) DESC,service_type) rank
			FROM filtered GROUP BY county,town,service_type
		)
		SELECT a.county,a.town,a.requests,a.completed,COALESCE(s.service_type,''),COALESCE(a.median_budget,0)
		FROM area_totals a LEFT JOIN service_rank s
			ON s.county=a.county AND s.town=a.town AND s.rank=1
		WHERE trim(a.county)<>''
		ORDER BY a.requests DESC,a.county,a.town LIMIT 10`, since, county, serviceType)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item models.MarketAreaDemand
		if err := rows.Scan(&item.County, &item.Town, &item.Requests, &item.Completed, &item.TopService, &item.MedianBudget); err != nil {
			return err
		}
		summary.Areas = append(summary.Areas, item)
	}
	return rows.Err()
}

func (r *CardsRepository) loadHardToFill(ctx context.Context, summary *models.MarketSummary, since time.Time, county, serviceType string) error {
	rows, err := r.reader.QueryContext(ctx, `
		WITH open_requests AS (
			SELECT s.id,s.service_type,count(a.id) applications
			FROM service_requests s
			LEFT JOIN service_request_applications a ON a.request_id=s.id
			WHERE s.deleted_at IS NULL AND s.created_at >= $1
				AND s.status='open' AND s.is_available=true
				AND ($2='' OR lower(s.county)=lower($2))
				AND ($3='' OR lower(s.service_type)=lower($3))
			GROUP BY s.id,s.service_type
		)
		SELECT service_type,count(*),count(*) FILTER (WHERE applications=0),COALESCE(avg(applications),0)
		FROM open_requests GROUP BY service_type
		ORDER BY count(*) FILTER (WHERE applications=0) DESC,count(*) DESC LIMIT 8`, since, county, serviceType)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item models.MarketHardToFill
		if err := rows.Scan(&item.ServiceType, &item.OpenRequests, &item.NoApplicationJobs, &item.AverageApplications); err != nil {
			return err
		}
		if item.OpenRequests > 0 {
			item.NoApplicationRate = math.Round((float64(item.NoApplicationJobs)/float64(item.OpenRequests))*1000) / 10
		}
		summary.HardToFill = append(summary.HardToFill, item)
	}
	return rows.Err()
}

func (r *CardsRepository) loadMarketLeaders(ctx context.Context, summary *models.MarketSummary, since time.Time, county, serviceType string) error {
	ispRows, err := r.reader.QueryContext(ctx, `
		WITH completed AS (
			SELECT COALESCE(assigned_isp_id,target_isp_id) provider_id,count(*) completed_jobs
			FROM service_requests
			WHERE deleted_at IS NULL AND status='completed' AND created_at >= $1
				AND COALESCE(assigned_isp_id,target_isp_id) IS NOT NULL
				AND ($2='' OR lower(county)=lower($2))
				AND ($3='' OR lower(service_type)=lower($3))
			GROUP BY COALESCE(assigned_isp_id,target_isp_id)
		)
		SELECT i.id::text,i.name,c.completed_jobs,COALESCE(i.rating,0),COALESCE(i.review_count,0),i.county
		FROM completed c JOIN isps i ON i.id=c.provider_id
		WHERE c.completed_jobs >= $4 AND i.is_active=true
		ORDER BY c.completed_jobs DESC,i.rating DESC,i.name LIMIT 3`, since, county, serviceType, marketLeaderboardMinimum)
	if err != nil {
		return err
	}
	for ispRows.Next() {
		var item models.MarketLeader
		if err := ispRows.Scan(&item.ID, &item.Name, &item.CompletedJobs, &item.Rating, &item.ReviewCount, &item.County); err != nil {
			ispRows.Close()
			return err
		}
		summary.ISPLeaders = append(summary.ISPLeaders, item)
	}
	if err := ispRows.Err(); err != nil {
		ispRows.Close()
		return err
	}
	if err := ispRows.Close(); err != nil {
		return err
	}

	techRows, err := r.reader.QueryContext(ctx, `
		WITH completed AS (
			SELECT COALESCE(assigned_technician_id,target_technician_id) provider_id,count(*) completed_jobs
			FROM service_requests
			WHERE deleted_at IS NULL AND status='completed' AND created_at >= $1
				AND COALESCE(assigned_technician_id,target_technician_id) IS NOT NULL
				AND ($2='' OR lower(county)=lower($2))
				AND ($3='' OR lower(service_type)=lower($3))
			GROUP BY COALESCE(assigned_technician_id,target_technician_id)
		)
		SELECT t.id::text,COALESCE(NULLIF(t.name,''),u.name,'Technician'),c.completed_jobs,
			COALESCE(t.rating,u.rating,0),
			(SELECT count(*) FROM reviews r WHERE r.target_type='technician' AND (r.target_id=t.id OR r.target_id=t.user_id)),
			COALESCE(NULLIF(t.county,''),u.county,'')
		FROM completed c
		JOIN technicians t ON t.id=c.provider_id OR t.user_id=c.provider_id
		LEFT JOIN users u ON u.id=t.user_id
		WHERE c.completed_jobs >= $4
		ORDER BY c.completed_jobs DESC,COALESCE(t.rating,u.rating,0) DESC,2 LIMIT 3`, since, county, serviceType, marketLeaderboardMinimum)
	if err != nil {
		return err
	}
	defer techRows.Close()
	for techRows.Next() {
		var item models.MarketLeader
		if err := techRows.Scan(&item.ID, &item.Name, &item.CompletedJobs, &item.Rating, &item.ReviewCount, &item.County); err != nil {
			return err
		}
		summary.TechnicianLeaders = append(summary.TechnicianLeaders, item)
	}
	return techRows.Err()
}

func (r *CardsRepository) loadBudgetBands(ctx context.Context, summary *models.MarketSummary, since time.Time, county, serviceType string) error {
	labels := []string{"Under KES 5K", "KES 5K–15K", "KES 15K–50K", "Over KES 50K"}
	bands := make(map[string]*models.MarketBudgetBand, len(labels))
	for _, label := range labels {
		bands[label] = &models.MarketBudgetBand{Label: label}
	}

	requestRows, err := r.reader.QueryContext(ctx, `
		SELECT CASE WHEN budget < 5000 THEN 'Under KES 5K'
			WHEN budget < 15000 THEN 'KES 5K–15K'
			WHEN budget < 50000 THEN 'KES 15K–50K' ELSE 'Over KES 50K' END band,
			count(*)
		FROM service_requests
		WHERE deleted_at IS NULL AND created_at >= $1 AND budget > 0
			AND ($2='' OR lower(county)=lower($2))
			AND ($3='' OR lower(service_type)=lower($3))
		GROUP BY band`, since, county, serviceType)
	if err != nil {
		return err
	}
	for requestRows.Next() {
		var label string
		var count int
		if err := requestRows.Scan(&label, &count); err != nil {
			requestRows.Close()
			return err
		}
		if band := bands[label]; band != nil {
			band.RequestCount = count
		}
	}
	if err := requestRows.Err(); err != nil {
		requestRows.Close()
		return err
	}
	if err := requestRows.Close(); err != nil {
		return err
	}

	quoteRows, err := r.reader.QueryContext(ctx, `
		SELECT CASE WHEN q.total_amount < 5000 THEN 'Under KES 5K'
			WHEN q.total_amount < 15000 THEN 'KES 5K–15K'
			WHEN q.total_amount < 50000 THEN 'KES 15K–50K' ELSE 'Over KES 50K' END band,
			count(*)
		FROM quotations q JOIN service_requests s ON s.id=q.request_id
		WHERE q.status='ACCEPTED' AND q.created_at >= $1 AND q.total_amount > 0
			AND s.deleted_at IS NULL
			AND ($2='' OR lower(s.county)=lower($2))
			AND ($3='' OR lower(s.service_type)=lower($3))
		GROUP BY band`, since, county, serviceType)
	if err != nil {
		return err
	}
	defer quoteRows.Close()
	for quoteRows.Next() {
		var label string
		var count int
		if err := quoteRows.Scan(&label, &count); err != nil {
			return err
		}
		if band := bands[label]; band != nil {
			band.QuotationCount = count
		}
	}
	if err := quoteRows.Err(); err != nil {
		return err
	}
	for _, label := range labels {
		summary.BudgetBands = append(summary.BudgetBands, *bands[label])
	}
	return nil
}

func (r *CardsRepository) loadMarketSpeed(ctx context.Context, summary *models.MarketSummary, since time.Time, county string) error {
	var download, upload, latency sql.NullFloat64
	err := r.reader.QueryRowContext(ctx, `
		SELECT count(*),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY download_mbps),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY upload_mbps),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY latency_ms)
		FROM speed_tests
		WHERE status='accepted' AND include_in_public_stats=true AND created_at >= $1
			AND ($2='' OR lower(county)=lower($2))`, since, county).
		Scan(&summary.Speed.SampleCount, &download, &upload, &latency)
	if err != nil {
		return err
	}
	summary.Methodology.SpeedTestCount = summary.Speed.SampleCount
	if summary.Speed.SampleCount >= marketSpeedMinimumSamples && download.Valid && upload.Valid && latency.Valid {
		summary.Speed.Published = true
		summary.Speed.MedianDownload = download.Float64
		summary.Speed.MedianUpload = upload.Float64
		summary.Speed.MedianLatency = latency.Float64
	}
	return nil
}

func (r *CardsRepository) loadMarketFunnel(ctx context.Context, summary *models.MarketSummary, since time.Time, county, serviceType string) error {
	var responseHours sql.NullFloat64
	err := r.reader.QueryRowContext(ctx, `
		WITH first_application AS (
			SELECT request_id,min(created_at) created_at
			FROM service_request_applications GROUP BY request_id
		), filtered AS (
			SELECT s.id,s.status,s.assigned_isp_id,s.assigned_technician_id,s.created_at,a.created_at first_response
			FROM service_requests s LEFT JOIN first_application a ON a.request_id=s.id
			WHERE s.deleted_at IS NULL AND s.created_at >= $1
				AND ($2='' OR lower(s.county)=lower($2))
				AND ($3='' OR lower(s.service_type)=lower($3))
		)
		SELECT count(*),count(*) FILTER (WHERE first_response IS NOT NULL),
			count(*) FILTER (WHERE assigned_isp_id IS NOT NULL OR assigned_technician_id IS NOT NULL),
			count(*) FILTER (WHERE status='completed'),
			count(*) FILTER (WHERE first_response IS NULL),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM (first_response-created_at))/3600)
				FILTER (WHERE first_response IS NOT NULL)
		FROM filtered`, since, county, serviceType).
		Scan(&summary.Funnel.Requests, &summary.Funnel.ReceivedResponse, &summary.Funnel.Assigned,
			&summary.Funnel.Completed, &summary.Funnel.NoResponse, &responseHours)
	if err != nil {
		return err
	}
	if responseHours.Valid {
		summary.Funnel.MedianResponseHours = responseHours.Float64
	}

	return r.reader.QueryRowContext(ctx, `
		SELECT count(*) FROM quotations q JOIN service_requests s ON s.id=q.request_id
		WHERE q.status='ACCEPTED' AND q.created_at >= $1 AND s.deleted_at IS NULL
			AND ($2='' OR lower(s.county)=lower($2))
			AND ($3='' OR lower(s.service_type)=lower($3))`, since, county, serviceType).
		Scan(&summary.Methodology.AcceptedQuotationCount)
}
