package postgres

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"ispilolite/internal/models"
	"ispilolite/pkg/database"
)

type ispRepo struct {
	dbReader *sql.DB
	dbWriter *sql.DB
}

func NewISPRepo() (*ispRepo, error) {
	reader, err := database.MustReader()
	if err != nil {
		return nil, err
	}
	writer, err := database.MustWriter()
	if err != nil {
		return nil, err
	}
	return &ispRepo{
		dbReader: reader,
		dbWriter: writer,
	}, nil
}

func (r *ispRepo) GetISPs() ([]*models.ISP, error) {
	query := `SELECT id, name, description, logo_url, customer_care_number, technicians_available, avg_response_time, avg_price FROM isps`
	rows, err := r.dbReader.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var isps []*models.ISP
	for rows.Next() {
		var isp models.ISP
		if err := rows.Scan(&isp.ID, &isp.Name, &isp.Description, &isp.LogoURL, &isp.CustomerCareNumber, &isp.TechniciansAvailable, &isp.AvgResponseTime, &isp.AvgPrice); err != nil {
			return nil, err
		}
		isps = append(isps, &isp)
	}

	return isps, rows.Err()
}

func (r *ispRepo) GetISPByID(ispID string) (*models.ISP, error) {
	query := `
		SELECT 
			i.id, 
			i.name, 
			COALESCE(NULLIF(i.display_name, ''), NULLIF(u.display_name, ''), i.name),
			COALESCE(i.description, ''), 
			COALESCE(NULLIF(i.logo_url,''), NULLIF(u.avatar_url,''), ''), 
			COALESCE(NULLIF(i.avatar_url,''), NULLIF(u.avatar_url,''), ''), 
			COALESCE(NULLIF(i.customer_care_number, ''), NULLIF(u.phone, ''), ''), 
			COALESCE(i.technicians_available, 0), 
			COALESCE(i.avg_response_time, 0), 
			COALESCE(i.avg_price, 0),
			COALESCE(i.rating, u.rating, 0),
			COALESCE(i.review_count, u.total_ratings, 0),
			COALESCE(NULLIF(i.county,''), NULLIF(u.county,''), ''),
			COALESCE(i.sub_county, ''),
			COALESCE(i.village, ''),
			COALESCE(NULLIF(i.identity_status, ''), NULLIF(u.identity_status, ''), 'unverified'),
			COALESCE(i.verified_name, ''),
			i.is_active
		FROM isps i
		LEFT JOIN users u ON u.id = i.id
		WHERE i.id = $1`
	var isp models.ISP
	err := r.dbReader.QueryRow(query, ispID).Scan(
		&isp.ID, &isp.Name, &isp.DisplayName,
		&isp.Description, &isp.LogoURL, &isp.AvatarURL,
		&isp.CustomerCareNumber, &isp.TechniciansAvailable,
		&isp.AvgResponseTime, &isp.AvgPrice,
		&isp.Rating, &isp.ReviewCount,
		&isp.County, &isp.SubCounty, &isp.Village,
		&isp.IdentityStatus, &isp.VerifiedName,
		&isp.IsActive,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Fallback: if ISP table record doesn't exist yet, check users table
			userQuery := `SELECT id, name, COALESCE(display_name, name), COALESCE(avatar_url, ''), phone, rating, total_ratings, COALESCE(county, ''), COALESCE(town, ''), COALESCE(identity_status, 'unverified'), COALESCE(verified_name, '')
				FROM users WHERE id = $1`
			var u models.User
			var dName string
			uErr := r.dbReader.QueryRow(userQuery, ispID).Scan(&u.ID, &u.Name, &dName, &u.AvatarURL, &u.Phone, &u.Rating, &u.TotalRatings, &u.County, &u.Town, &u.IdentityStatus, &u.VerifiedName)
			if uErr == nil {
				_, _ = r.dbWriter.Exec(`INSERT INTO isps (id, name, display_name, avatar_url, logo_url, customer_care_number, county, sub_county, is_active, created_at, updated_at)
					VALUES ($1, $2, $3, $4, $4, $5, $6, $7, true, now(), now())
					ON CONFLICT (id) DO UPDATE SET updated_at = now()`,
					u.ID, u.Name, dName, u.AvatarURL, u.Phone, u.County, u.Town)

				isp = models.ISP{
					ID:                 u.ID,
					Name:               u.Name,
					DisplayName:        dName,
					LogoURL:            u.AvatarURL,
					AvatarURL:          u.AvatarURL,
					CustomerCareNumber: u.Phone,
					Rating:             u.Rating,
					ReviewCount:        u.TotalRatings,
					County:             u.County,
					SubCounty:          u.Town,
					IdentityStatus:     u.IdentityStatus,
					VerifiedName:       u.VerifiedName,
					IsActive:           true,
				}
				err = nil
			} else {
				return nil, err
			}
		} else {
			return nil, err
		}
	}

	coverageMap := make(map[string]bool)
	if strings.TrimSpace(isp.County) != "" {
		coverageMap[strings.TrimSpace(isp.County)] = true
	}
	covRows, covErr := r.dbReader.Query(`
		SELECT DISTINCT l.county FROM isp_coverage_locations c JOIN locations l ON l.id = c.location_id WHERE c.isp_id = $1 AND l.county <> ''
		UNION
		SELECT DISTINCT county FROM isp_coverage_polygons WHERE isp_id = $1 AND active = true AND county <> ''
		UNION
		SELECT DISTINCT county FROM isp_serviceability WHERE isp_id = $1 AND active = true AND county <> ''
	`, ispID)
	if covErr == nil {
		defer covRows.Close()
		for covRows.Next() {
			var c string
			if covRows.Scan(&c) == nil && strings.TrimSpace(c) != "" {
				coverageMap[strings.TrimSpace(c)] = true
			}
		}
		if err := covRows.Err(); err != nil {
			return nil, err
		}
	}

	isp.Coverage = make([]string, 0, len(coverageMap))
	for c := range coverageMap {
		isp.Coverage = append(isp.Coverage, c)
	}
	sort.Strings(isp.Coverage)

	packages, err := r.GetISPPackages(ispID)
	if err != nil {
		return nil, err
	}
	isp.Packages = packages
	_ = r.dbReader.QueryRow(`SELECT count(*) FROM service_requests WHERE (assigned_isp_id = $1 OR target_isp_id = $1) AND status = 'completed'`, ispID).Scan(&isp.JobsDone)

	return &isp, nil
}

func (r *ispRepo) GetISPPackages(ispID string) ([]*models.ISPPackage, error) {
	query := `SELECT p.id,p.isp_id,p.name,p.category,p.speed_value,COALESCE(p.speed_unit_id::text,''),COALESCE(su.symbol,''),p.base_price,p.base_price,p.billing_cycle,p.capacity_type,COALESCE(p.capacity_value,0),COALESCE(p.capacity_unit_id::text,''),COALESCE(cu.symbol,''),p.is_active,p.description,p.tier,p.overage_price FROM isp_packages p LEFT JOIN package_units su ON su.id=p.speed_unit_id LEFT JOIN package_units cu ON cu.id=p.capacity_unit_id WHERE p.isp_id=$1 ORDER BY p.is_active DESC,p.base_price,p.speed_value`
	rows, err := r.dbReader.Query(query, ispID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var packages []*models.ISPPackage
	for rows.Next() {
		var pkg models.ISPPackage
		if err := scanPackage(rows, &pkg); err != nil {
			return nil, err
		}
		packages = append(packages, &pkg)
	}

	return packages, nil
}

func (r *ispRepo) CreateISP(isp *models.ISP) error {
	_, err := r.dbWriter.Exec(`INSERT INTO isps (id, name, description, logo_url, customer_care_number, technicians_available, avg_response_time, avg_price, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, isp.ID, isp.Name, isp.Description, isp.LogoURL, isp.CustomerCareNumber, isp.TechniciansAvailable, isp.AvgResponseTime, isp.AvgPrice, isp.CreatedAt, isp.UpdatedAt)
	return err
}

func (r *ispRepo) UpdateISP(isp *models.ISP) error {
	_, err := r.dbWriter.Exec(`INSERT INTO isps(id,name,description,avatar_url,logo_url,customer_care_number,avg_response_time,avg_price,county,sub_county,display_name,is_active,created_at,updated_at)
		VALUES($7,$1,$2,$3,$3,$4,$5,$6,COALESCE($8,''),COALESCE($9,''),COALESCE($10,''),true,now(),now())
		ON CONFLICT(id) DO UPDATE SET
			name=CASE WHEN EXCLUDED.name <> '' THEN EXCLUDED.name ELSE isps.name END,
			display_name=CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE isps.display_name END,
			description=CASE WHEN EXCLUDED.description <> '' THEN EXCLUDED.description ELSE isps.description END,
			avatar_url=CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE isps.avatar_url END,
			logo_url=CASE WHEN EXCLUDED.logo_url <> '' THEN EXCLUDED.logo_url ELSE isps.logo_url END,
			customer_care_number=CASE WHEN EXCLUDED.customer_care_number <> '' THEN EXCLUDED.customer_care_number ELSE isps.customer_care_number END,
			avg_response_time=CASE WHEN EXCLUDED.avg_response_time > 0 THEN EXCLUDED.avg_response_time ELSE isps.avg_response_time END,
			avg_price=CASE WHEN EXCLUDED.avg_price > 0 THEN EXCLUDED.avg_price ELSE isps.avg_price END,
			county=CASE WHEN EXCLUDED.county <> '' THEN EXCLUDED.county ELSE isps.county END,
			sub_county=CASE WHEN EXCLUDED.sub_county <> '' THEN EXCLUDED.sub_county ELSE isps.sub_county END,
			is_active=true,
			updated_at=now()`,
		isp.Name, isp.Description, isp.LogoURL, isp.CustomerCareNumber, isp.AvgResponseTime, isp.AvgPrice, isp.ID, isp.County, isp.SubCounty, isp.DisplayName)
	return err
}

func (r *ispRepo) CreatePackage(pkg *models.ISPPackage) error {
	tx, err := r.dbWriter.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if pkg.SpeedUnitID == "" {
		_ = tx.QueryRow(`SELECT id::text FROM package_units WHERE symbol='Mbps' LIMIT 1`).Scan(&pkg.SpeedUnitID)
	}
	_, err = tx.Exec(`INSERT INTO isp_packages (id,isp_id,name,category,speed_value,speed_unit_id,base_price,billing_cycle,capacity_type,capacity_value,capacity_unit_id,is_active,description,version,max_subscriptions,tier,overage_price,updated_at) VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8,$9,NULLIF($10,0),NULLIF($11,'')::uuid,$12,$13,1,NULLIF($14,0),$15,$16,now())`, pkg.ID, pkg.ISP_ID, pkg.Name, pkg.Category, pkg.SpeedValue, pkg.SpeedUnitID, pkg.BasePrice, pkg.BillingCycle, pkg.CapacityType, pkg.CapacityValue, pkg.CapacityUnitID, pkg.IsActive, pkg.Description, pkg.MaxSubscriptions, pkg.Tier, pkg.OveragePrice)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO isp_package_versions(id,package_id,version,name,category,speed_value,speed_unit_id,base_price,billing_cycle,capacity_type,capacity_value,capacity_unit_id,description,max_subscriptions,tier,overage_price) VALUES(gen_random_uuid(),$1,1,$2,$3,$4,NULLIF($5,'')::uuid,$6,$7,$8,NULLIF($9,0),NULLIF($10,'')::uuid,$11,NULLIF($12,0),$13,$14)`, pkg.ID, pkg.Name, pkg.Category, pkg.SpeedValue, pkg.SpeedUnitID, pkg.BasePrice, pkg.BillingCycle, pkg.CapacityType, pkg.CapacityValue, pkg.CapacityUnitID, pkg.Description, pkg.MaxSubscriptions, pkg.Tier, pkg.OveragePrice)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *ispRepo) UpdatePackage(pkg *models.ISPPackage) error {
	tx, err := r.dbWriter.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if pkg.SpeedUnitID == "" {
		_ = tx.QueryRow(`SELECT id::text FROM package_units WHERE symbol='Mbps' LIMIT 1`).Scan(&pkg.SpeedUnitID)
	}
	var version int
	err = tx.QueryRow(`SELECT version+1 FROM isp_packages WHERE id=$1 AND isp_id=$2 AND archived_at IS NULL FOR UPDATE`, pkg.ID, pkg.ISP_ID).Scan(&version)
	if err != nil {
		return err
	}
	var activeSubscriptions int
	if err = tx.QueryRow(`SELECT count(*) FROM package_subscriptions WHERE package_id=$1 AND status IN ('pending','active','suspended')`, pkg.ID).Scan(&activeSubscriptions); err != nil {
		return err
	}
	if activeSubscriptions > 0 {
		return fmt.Errorf("package has active subscriptions and cannot be changed")
	}
	_, err = tx.Exec(`UPDATE isp_packages SET name=$1,category=$2,speed_value=$3,speed_unit_id=NULLIF($4,'')::uuid,base_price=$5,billing_cycle=$6,capacity_type=$7,capacity_value=NULLIF($8,0),capacity_unit_id=NULLIF($9,'')::uuid,is_active=$10,description=$11,version=$12,max_subscriptions=NULLIF($13,0),tier=$14,overage_price=$15,updated_at=now() WHERE id=$16 AND isp_id=$17`, pkg.Name, pkg.Category, pkg.SpeedValue, pkg.SpeedUnitID, pkg.BasePrice, pkg.BillingCycle, pkg.CapacityType, pkg.CapacityValue, pkg.CapacityUnitID, pkg.IsActive, pkg.Description, version, pkg.MaxSubscriptions, pkg.Tier, pkg.OveragePrice, pkg.ID, pkg.ISP_ID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO isp_package_versions(id,package_id,version,name,category,speed_value,speed_unit_id,base_price,billing_cycle,capacity_type,capacity_value,capacity_unit_id,description,max_subscriptions,tier,overage_price) VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,0),NULLIF($11,'')::uuid,$12,NULLIF($13,0),$14,$15)`, pkg.ID, version, pkg.Name, pkg.Category, pkg.SpeedValue, pkg.SpeedUnitID, pkg.BasePrice, pkg.BillingCycle, pkg.CapacityType, pkg.CapacityValue, pkg.CapacityUnitID, pkg.Description, pkg.MaxSubscriptions, pkg.Tier, pkg.OveragePrice)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *ispRepo) ListISPsByPackage(filter models.PackageFilter) ([]*models.ISP, error) {
	args := []interface{}{strings.TrimSpace(filter.County)}
	where := []string{"i.is_active=true", "p.is_active=true"}
	add := func(condition string, value interface{}) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}
	if filter.County != "" {
		where = append(where, "(lower(COALESCE(i.county,''))=lower($1) OR EXISTS (SELECT 1 FROM isp_coverage_locations coverage JOIN locations l ON l.id=coverage.location_id WHERE coverage.isp_id=i.id AND lower(l.county)=lower($1)))")
	}
	if filter.Category != "" {
		add("p.category=$%d", filter.Category)
	}
	if filter.MinPrice > 0 {
		add("COALESCE(cp.price,p.base_price)>=$%d", filter.MinPrice)
	}
	if filter.MaxPrice > 0 {
		add("COALESCE(cp.price,p.base_price)<=$%d", filter.MaxPrice)
	}
	speedMultiplier := 1.0
	if strings.EqualFold(filter.SpeedUnit, "Gbps") {
		speedMultiplier = 1000
	}
	if filter.MinSpeed > 0 {
		add("p.speed_value*su.multiplier>=$%d", filter.MinSpeed*speedMultiplier)
	}
	if filter.MaxSpeed > 0 {
		add("p.speed_value*su.multiplier<=$%d", filter.MaxSpeed*speedMultiplier)
	}
	if filter.Limit <= 0 || filter.Limit > 100 {
		filter.Limit = 50
	}
	args = append(args, filter.Limit)
	order := "cheapest_price ASC,i.rating DESC"
	switch filter.Sort {
	case "price_desc":
		order = "cheapest_price DESC,i.rating DESC"
	case "rating":
		order = "i.rating DESC,cheapest_price ASC"
	}
	query := fmt.Sprintf(`SELECT i.id,i.name,i.description,COALESCE(i.logo_url,''),COALESCE(i.customer_care_number,''),COALESCE(i.technicians_available,0),COALESCE(i.avg_response_time,0),MIN(COALESCE(cp.price,p.base_price)) AS cheapest_price FROM isps i JOIN isp_packages p ON p.isp_id=i.id JOIN package_units su ON su.id=p.speed_unit_id LEFT JOIN isp_package_county_prices cp ON cp.package_id=p.id AND lower(cp.county)=lower($1) WHERE %s GROUP BY i.id,i.name,i.description,i.logo_url,i.customer_care_number,i.technicians_available,i.avg_response_time,i.rating ORDER BY %s LIMIT $%d`, strings.Join(where, " AND "), order, len(args))
	rows, err := r.dbReader.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.ISP{}
	for rows.Next() {
		item := &models.ISP{}
		if err := rows.Scan(&item.ID, &item.Name, &item.Description, &item.LogoURL, &item.CustomerCareNumber, &item.TechniciansAvailable, &item.AvgResponseTime, &item.AvgPrice); err != nil {
			return nil, err
		}
		packages, err := r.GetISPPackages(item.ID)
		if err != nil {
			return nil, err
		}
		item.Packages = packages
		out = append(out, item)
	}
	return out, rows.Err()
}

func scanPackage(scanner interface{ Scan(...interface{}) error }, pkg *models.ISPPackage) error {
	if err := scanner.Scan(&pkg.ID, &pkg.ISP_ID, &pkg.Name, &pkg.Category, &pkg.SpeedValue, &pkg.SpeedUnitID, &pkg.SpeedUnit, &pkg.BasePrice, &pkg.EffectivePrice, &pkg.BillingCycle, &pkg.CapacityType, &pkg.CapacityValue, &pkg.CapacityUnitID, &pkg.CapacityUnit, &pkg.IsActive, &pkg.Description, &pkg.Tier, &pkg.OveragePrice); err != nil {
		return err
	}
	pkg.Speed = fmt.Sprintf("%g %s", pkg.SpeedValue, pkg.SpeedUnit)
	pkg.Price = pkg.EffectivePrice
	return nil
}

func (r *ispRepo) ListPackages(filter models.PackageFilter) ([]*models.ISPPackage, error) {
	args := []interface{}{strings.TrimSpace(filter.County)}
	where := []string{"p.is_active=true"}
	add := func(condition string, value interface{}) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}
	if filter.Category != "" {
		add("p.category=$%d", filter.Category)
	}
	if filter.MinPrice > 0 {
		add("COALESCE(cp.price,p.base_price)>=$%d", filter.MinPrice)
	}
	if filter.MaxPrice > 0 {
		add("COALESCE(cp.price,p.base_price)<=$%d", filter.MaxPrice)
	}
	speedMultiplier := 1.0
	if strings.EqualFold(filter.SpeedUnit, "Gbps") {
		speedMultiplier = 1000
	}
	if filter.MinSpeed > 0 {
		add("p.speed_value*su.multiplier>=$%d", filter.MinSpeed*speedMultiplier)
	}
	if filter.MaxSpeed > 0 {
		add("p.speed_value*su.multiplier<=$%d", filter.MaxSpeed*speedMultiplier)
	}
	order := "COALESCE(cp.price,p.base_price),p.speed_value*su.multiplier DESC"
	switch filter.Sort {
	case "speed_asc":
		order = "p.speed_value*su.multiplier ASC"
	case "speed_desc":
		order = "p.speed_value*su.multiplier DESC"
	case "price_desc":
		order = "COALESCE(cp.price,p.base_price) DESC"
	}
	if filter.Limit <= 0 || filter.Limit > 100 {
		filter.Limit = 50
	}
	args = append(args, filter.Limit)
	query := fmt.Sprintf(`SELECT p.id,p.isp_id,p.name,p.category,p.speed_value,p.speed_unit_id,su.symbol,p.base_price,COALESCE(cp.price,p.base_price),p.billing_cycle,p.capacity_type,COALESCE(p.capacity_value,0),COALESCE(p.capacity_unit_id::text,''),COALESCE(cu.symbol,''),p.is_active,p.description,p.tier,p.overage_price FROM isp_packages p JOIN package_units su ON su.id=p.speed_unit_id LEFT JOIN package_units cu ON cu.id=p.capacity_unit_id LEFT JOIN isp_package_county_prices cp ON cp.package_id=p.id AND lower(cp.county)=lower($1) WHERE %s ORDER BY %s LIMIT $%d`, strings.Join(where, " AND "), order, len(args))
	rows, err := r.dbReader.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.ISPPackage{}
	for rows.Next() {
		pkg := &models.ISPPackage{}
		if err := scanPackage(rows, pkg); err != nil {
			return nil, err
		}
		out = append(out, pkg)
	}
	return out, rows.Err()
}
func (r *ispRepo) SetPackageCountyPrice(packageID, ispID, county string, price float64) error {
	result, err := r.dbWriter.Exec(`INSERT INTO isp_package_county_prices (package_id,county,price,updated_at) SELECT id,$3,$4,now() FROM isp_packages WHERE id=$1 AND isp_id=$2 ON CONFLICT (package_id,county) DO UPDATE SET price=EXCLUDED.price,updated_at=now()`, packageID, ispID, strings.TrimSpace(county), price)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
func (r *ispRepo) ListPackageUnits(dimension string) ([]*models.PackageUnit, error) {
	rows, err := r.dbReader.Query(`SELECT id,name,symbol,dimension,multiplier FROM package_units WHERE ($1='' OR dimension=$1) ORDER BY multiplier`, dimension)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.PackageUnit{}
	for rows.Next() {
		unit := &models.PackageUnit{}
		if err := rows.Scan(&unit.ID, &unit.Name, &unit.Symbol, &unit.Dimension, &unit.Multiplier); err != nil {
			return nil, err
		}
		out = append(out, unit)
	}
	return out, rows.Err()
}
func (r *ispRepo) ValidatePackageUnits(speedUnitID, capacityUnitID, capacityType string) error {
	var dimension string
	if speedUnitID == "" {
		if err := r.dbReader.QueryRow(`SELECT dimension FROM package_units WHERE symbol='Mbps' LIMIT 1`).Scan(&dimension); err != nil {
			return nil
		}
		return nil
	}
	if err := r.dbReader.QueryRow(`SELECT dimension FROM package_units WHERE id=$1`, speedUnitID).Scan(&dimension); err != nil {
		return fmt.Errorf("speed unit not found: %w", err)
	}
	if dimension != "bandwidth" {
		return fmt.Errorf("speed unit must be a bandwidth unit")
	}
	if capacityType == "capped" {
		if err := r.dbReader.QueryRow(`SELECT dimension FROM package_units WHERE id=$1`, capacityUnitID).Scan(&dimension); err != nil {
			return fmt.Errorf("capacity unit not found: %w", err)
		}
		if dimension != "data" {
			return fmt.Errorf("capacity unit must be a data unit")
		}
	}
	return nil
}
func (r *ispRepo) ArchivePackage(id, ispID string) error {
	res, err := r.dbWriter.Exec(`UPDATE isp_packages SET is_active=false,archived_at=now(),updated_at=now() WHERE id=$1 AND isp_id=$2 AND archived_at IS NULL`, id, ispID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
func (r *ispRepo) DeletePackage(id, ispID string) error {
	tx, err := r.dbWriter.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err = tx.QueryRow(`SELECT count(*) FROM package_subscriptions WHERE package_id=$1`, id).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("package has subscriptions and can only be archived")
	}
	if err = tx.QueryRow(`SELECT count(*) FROM package_capacity_reservations WHERE package_id=$1 AND status='reserved' AND expires_at>now()`, id).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("package has active reservations")
	}
	res, err := tx.Exec(`DELETE FROM isp_packages WHERE id=$1 AND isp_id=$2`, id, ispID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}
func (r *ispRepo) ReservePackage(packageID, customerID, county string, expires time.Time) (string, error) {
	tx, err := r.dbWriter.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var versionID string
	var max sql.NullInt64
	var used int
	err = tx.QueryRow(`SELECT v.id,p.max_subscriptions FROM isp_packages p JOIN isp_package_versions v ON v.package_id=p.id AND v.version=p.version WHERE p.id=$1 AND p.is_active=true AND p.archived_at IS NULL FOR UPDATE`, packageID).Scan(&versionID, &max)
	if err != nil {
		return "", err
	}
	_, _ = tx.Exec(`UPDATE package_capacity_reservations SET status='expired',updated_at=now() WHERE package_id=$1 AND status='reserved' AND expires_at<=now()`, packageID)
	err = tx.QueryRow(`SELECT (SELECT count(*) FROM package_subscriptions WHERE package_id=$1 AND status IN('pending','active','suspended'))+(SELECT count(*) FROM package_capacity_reservations WHERE package_id=$1 AND status='reserved' AND expires_at>now())`, packageID).Scan(&used)
	if err != nil {
		return "", err
	}
	if max.Valid && used >= int(max.Int64) {
		return "", fmt.Errorf("package capacity is sold out")
	}
	id := uuid.NewString()
	_, err = tx.Exec(`INSERT INTO package_capacity_reservations(id,package_id,package_version_id,customer_id,county,status,expires_at) VALUES($1,$2,$3,$4,$5,'reserved',$6) ON CONFLICT(package_id,customer_id) WHERE status='reserved' DO UPDATE SET package_version_id=EXCLUDED.package_version_id,county=EXCLUDED.county,expires_at=EXCLUDED.expires_at,updated_at=now()`, id, packageID, versionID, customerID, county, expires)
	if err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}
func (r *ispRepo) CreatePackageSubscription(reservationID, customerID string) (*models.PackageSubscription, error) {
	tx, err := r.dbWriter.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	s := &models.PackageSubscription{ID: uuid.NewString(), Status: "pending", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	err = tx.QueryRow(`SELECT r.package_id,r.package_version_id,p.isp_id,r.county,COALESCE(cp.price,v.base_price),v.name,v.category,v.speed_value,u.symbol,v.tier,v.billing_cycle,COALESCE(v.capacity_value,0),v.overage_price FROM package_capacity_reservations r JOIN isp_packages p ON p.id=r.package_id JOIN isp_package_versions v ON v.id=r.package_version_id JOIN package_units u ON u.id=v.speed_unit_id LEFT JOIN isp_package_county_prices cp ON cp.package_id=p.id AND lower(cp.county)=lower(r.county) WHERE r.id=$1 AND r.customer_id=$2 AND r.status='reserved' AND r.expires_at>now() FOR UPDATE`, reservationID, customerID).Scan(&s.PackageID, &s.PackageVersionID, &s.ISPID, &s.County, &s.Price, &s.PackageName, &s.Category, &s.SpeedValue, &s.SpeedUnit, &s.Tier, &s.BillingCycle, &s.IncludedUsage, &s.OveragePrice)
	if err != nil {
		return nil, err
	}
	s.CustomerID = customerID
	_, err = tx.Exec(`INSERT INTO package_subscriptions(id,package_id,package_version_id,customer_id,isp_id,reservation_id,status,county,price,package_name,category,speed_value,speed_unit,tier,billing_cycle,included_usage,overage_price,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,'pending',$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$17)`, s.ID, s.PackageID, s.PackageVersionID, s.CustomerID, s.ISPID, reservationID, s.County, s.Price, s.PackageName, s.Category, s.SpeedValue, s.SpeedUnit, s.Tier, s.BillingCycle, s.IncludedUsage, s.OveragePrice, s.CreatedAt)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(`UPDATE package_capacity_reservations SET status='converted',updated_at=now() WHERE id=$1`, reservationID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return s, nil
}
func (r *ispRepo) UpdatePackageSubscription(id, actor, status string, endsAt *time.Time) error {
	tx, err := r.dbWriter.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err = tx.QueryRow(`SELECT status FROM package_subscriptions WHERE id=$1 AND (customer_id=$2 OR isp_id=$2) FOR UPDATE`, id, actor).Scan(&current); err != nil {
		return err
	}
	allowed := map[string]map[string]bool{"pending": {"active": true, "cancelled": true, "expired": true}, "active": {"suspended": true, "cancelled": true, "expired": true}, "suspended": {"active": true, "cancelled": true, "expired": true}}
	if !allowed[current][status] {
		return fmt.Errorf("invalid subscription transition from %s to %s", current, status)
	}
	res, err := tx.Exec(`UPDATE package_subscriptions SET status=$1,
		started_at=CASE WHEN $1='active' AND started_at IS NULL THEN now() ELSE started_at END,
		current_period_start=CASE WHEN $1='active' AND current_period_start IS NULL THEN now() ELSE current_period_start END,
		current_period_end=CASE WHEN $1='active' AND current_period_end IS NULL THEN now()+CASE billing_cycle WHEN 'weekly' THEN interval '7 days' WHEN 'yearly' THEN interval '1 year' ELSE interval '1 month' END ELSE current_period_end END,
		ends_at=COALESCE($2,ends_at),updated_at=now() WHERE id=$3`, status, endsAt, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}
func (r *ispRepo) ListPackageSubscriptions(userID, role, status string, limit int) ([]*models.PackageSubscription, error) {
	if _, err := r.dbWriter.Exec(`UPDATE package_subscriptions SET status='expired',updated_at=now() WHERE status IN ('pending','active','suspended') AND ends_at IS NOT NULL AND ends_at<=now()`); err != nil {
		return nil, err
	}
	field := "customer_id"
	if role == "isp" {
		field = "isp_id"
	}
	rows, err := r.dbReader.Query(`SELECT id,package_id,package_version_id,customer_id,isp_id,status,county,price,package_name,category,speed_value,speed_unit,tier,billing_cycle,auto_renew,included_usage,usage_value,overage_price,overage_amount,started_at,ends_at,current_period_start,current_period_end,created_at,updated_at FROM package_subscriptions WHERE `+field+`=$1 AND ($2='' OR status=$2) ORDER BY created_at DESC LIMIT $3`, userID, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.PackageSubscription{}
	for rows.Next() {
		s := &models.PackageSubscription{}
		if err := rows.Scan(&s.ID, &s.PackageID, &s.PackageVersionID, &s.CustomerID, &s.ISPID, &s.Status, &s.County, &s.Price, &s.PackageName, &s.Category, &s.SpeedValue, &s.SpeedUnit, &s.Tier, &s.BillingCycle, &s.AutoRenew, &s.IncludedUsage, &s.UsageValue, &s.OveragePrice, &s.OverageAmount, &s.StartedAt, &s.EndsAt, &s.CurrentPeriodStart, &s.CurrentPeriodEnd, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *ispRepo) SetPackageAutoRenew(subscriptionID, customerID string, enabled bool) error {
	result, err := r.dbWriter.Exec(`UPDATE package_subscriptions SET auto_renew=$1,updated_at=now()
		WHERE id=$2 AND customer_id=$3 AND status IN ('pending','active','suspended')`, enabled, subscriptionID, customerID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *ispRepo) RecordPackageUsage(event *models.PackageUsageEvent) (*models.PackageSubscription, error) {
	tx, err := r.dbWriter.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`INSERT INTO package_usage_events(id,subscription_id,isp_id,usage_value,external_ref,measured_at)
		SELECT $1,s.id,$3,$4,$5,$6 FROM package_subscriptions s WHERE s.id=$2 AND s.isp_id=$3 AND s.status='active'
		ON CONFLICT(subscription_id,external_ref) DO NOTHING`, event.ID, event.SubscriptionID, event.ISPID, event.UsageValue, event.ExternalRef, event.MeasuredAt)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	_, err = tx.Exec(`UPDATE package_subscriptions SET usage_value=usage_value+$1,
		overage_amount=ROUND(GREATEST(usage_value+$1-included_usage,0)*overage_price,2),updated_at=now() WHERE id=$2`, event.UsageValue, event.SubscriptionID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	items, err := r.ListPackageSubscriptions(event.ISPID, "isp", "", 100)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.ID == event.SubscriptionID {
			return item, nil
		}
	}
	return nil, sql.ErrNoRows
}

func (r *ispRepo) SetWorkingCounties(ispID string, counties []string) error {
	tx, err := r.dbWriter.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Deactivate existing serviceability entries for this ISP so removed counties are updated
	if _, err := tx.Exec(`UPDATE isp_serviceability SET active = false, updated_at = now() WHERE isp_id = $1`, ispID); err != nil {
		return err
	}

	for _, c := range counties {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		res, execErr := tx.Exec(`
			UPDATE isp_serviceability
			SET active = true, updated_at = now()
			WHERE isp_id = $1 AND location_id IS NULL AND lower(county) = lower($2) AND town = '' AND estate = '' AND building = ''
		`, ispID, c)
		if execErr != nil {
			return execErr
		}
		rowsAff, _ := res.RowsAffected()
		if rowsAff == 0 {
			_, err = tx.Exec(`
				INSERT INTO isp_serviceability (id, isp_id, county, town, technology, status, active)
				VALUES (gen_random_uuid(), $1, $2, '', 'fibre', 'serviceable', true)
			`, ispID, c)
			if err != nil {
				// Fallback update if conflict or race occurred
				_, _ = tx.Exec(`UPDATE isp_serviceability SET active = true, updated_at = now() WHERE isp_id = $1 AND lower(county) = lower($2)`, ispID, c)
			}
		}
	}
	return tx.Commit()
}
