package quotation

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"ispilolite/api/dto"
	"ispilolite/internal/models"
	"ispilolite/internal/repository"
	"ispilolite/internal/utils"
	"ispilolite/internal/validation"
	"ispilolite/pkg/documents"
	"ispilolite/pkg/monitoring"
	"ispilolite/pkg/queue"
)

var (
	ErrInvalidQuotation = errors.New("invalid quotation")
	ErrForbidden        = errors.New("quotation access denied")
	ErrNotFound         = errors.New("quotation not found")
)

type Service struct {
	quotations repository.QuotationRepository
	users      repository.UserRepository
	documents  interface {
		SaveQuotation(*models.Quotation) (*models.Document, error)
	}
}

func NewService(q repository.QuotationRepository, u repository.UserRepository) *Service {
	return &Service{quotations: q, users: u, documents: documents.NewStore()}
}

// NewServiceWithDocuments allows tests and alternate object stores to supply a
// document generator while preserving the default local encrypted-volume path.
func NewServiceWithDocuments(q repository.QuotationRepository, u repository.UserRepository, store interface {
	SaveQuotation(*models.Quotation) (*models.Document, error)
}) *Service {
	return &Service{quotations: q, users: u, documents: store}
}

func (s *Service) Finalize(issuerID, role string, req dto.FinalizeQuotationRequest) (*models.Quotation, error) {
	if role != "isp" && role != "technician" {
		return nil, ErrForbidden
	}
	if strings.TrimSpace(req.CustomerID) == "" || len(req.Items) == 0 || len(req.Items) > 100 {
		return nil, ErrInvalidQuotation
	}
	issuer, err := s.users.GetUserByID(issuerID)
	if err != nil {
		return nil, ErrForbidden
	}
	customer, err := s.users.GetUserByID(req.CustomerID)
	if err != nil || customer.Role != "customer" {
		return nil, fmt.Errorf("%w: customer not found", ErrInvalidQuotation)
	}
	allowed, err := s.quotations.CanQuoteRequest(req.RequestID, issuerID, req.CustomerID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrForbidden
	}
	now := time.Now().UTC()
	number, err := s.quotations.NextQuotationNumber(now)
	if err != nil {
		return nil, err
	}
	code, err := s.uniquePublicCode()
	if err != nil {
		return nil, err
	}
	companyAddress := strings.TrimSpace(req.CompanyAddress)
	if companyAddress == "" {
		companyAddress = joinLocation(issuer.Town, issuer.County)
	}
	notes := strings.TrimSpace(req.Notes)
	if len([]rune(notes)) > 1500 {
		return nil, fmt.Errorf("%w: project description is too long", ErrInvalidQuotation)
	}
	paymentDetails, err := cleanPaymentDetails(req.PaymentDetails)
	if err != nil {
		return nil, err
	}
	topology, err := cleanTopology(req.Topology)
	if err != nil {
		return nil, err
	}
	q := &models.Quotation{ID: utils.GenerateID(), PublicCode: code, QuotationNumber: number, IssuerID: issuerID, IssuerRole: role, IssuerUsername: issuer.Username, CustomerID: customer.ID, RequestID: strings.TrimSpace(req.RequestID), CompanyName: issuer.Name, CompanyPhone: issuer.Phone, CompanyEmail: issuer.Email, CompanyAddress: companyAddress, CompanyLogoURL: strings.TrimSpace(req.CompanyLogoURL), BusinessType: strings.ToUpper(role), CustomerName: customer.Name, CustomerPhone: customer.Phone, CustomerEmail: customer.Email, CustomerLocation: joinLocation(customer.Town, customer.County), Currency: strings.ToUpper(strings.TrimSpace(req.Currency)), TransportAmount: money(req.TransportAmount), PaymentMethod: strings.ToUpper(strings.TrimSpace(req.PaymentMethod)), PaymentDetails: paymentDetails, Terms: cleanTerms(req.Terms), Notes: notes, Topology: topology, Status: "FINALIZED", CreatedAt: now, UpdatedAt: now, FinalizedAt: now}
	if q.CompanyLogoURL != "" {
		urls, err := validation.MediaURLs([]string{q.CompanyLogoURL}, 1)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidQuotation, err)
		}
		q.CompanyLogoURL = urls[0]
	}
	if q.Currency == "" {
		q.Currency = "KES"
	}
	if q.TransportAmount < 0 {
		return nil, ErrInvalidQuotation
	}
	q.TransportEnabled = q.TransportAmount > 0
	if q.PaymentMethod == "" {
		q.PaymentMethod = "NONE"
	}
	if !validPayment(q.PaymentMethod) {
		return nil, fmt.Errorf("%w: unsupported payment method", ErrInvalidQuotation)
	}
	if req.ExpiresAt != "" {
		expires, err := time.Parse(time.RFC3339, req.ExpiresAt)
		if err != nil || !expires.After(now) {
			return nil, fmt.Errorf("%w: expires_at must be a future RFC3339 timestamp", ErrInvalidQuotation)
		}
		q.ExpiresAt = &expires
	}
	for _, input := range req.Items {
		item, err := s.calculateItem(issuerID, q.ID, input, now)
		if err != nil {
			return nil, err
		}
		q.Items = append(q.Items, item)
		q.Subtotal = money(q.Subtotal + item.Amount)
		q.DiscountAmount = money(q.DiscountAmount + item.DiscountAmount)
	}
	q.TaxableAmount = money(q.Subtotal + q.TransportAmount)
	q.TaxMode = strings.ToUpper(strings.TrimSpace(req.TaxMode))
	if req.TaxRateID != "" || q.TaxMode != "" && q.TaxMode != "NONE" {
		if q.TaxMode != "EXCLUSIVE" && q.TaxMode != "INCLUSIVE" {
			return nil, fmt.Errorf("%w: tax_mode must be EXCLUSIVE or INCLUSIVE", ErrInvalidQuotation)
		}
		rate, err := s.quotations.GetTaxRate(req.TaxRateID)
		if err != nil {
			return nil, fmt.Errorf("%w: tax rate not found", ErrInvalidQuotation)
		}
		q.TaxEnabled = true
		q.TaxRateID = rate.ID
		q.TaxRate = rate.Rate
		if q.TaxMode == "EXCLUSIVE" {
			q.TaxAmount = money(q.TaxableAmount * q.TaxRate / 100)
			q.TotalAmount = money(q.TaxableAmount + q.TaxAmount)
		} else {
			q.TotalAmount = q.TaxableAmount
			q.TaxAmount = money(q.TotalAmount * q.TaxRate / (100 + q.TaxRate))
		}
	} else {
		q.TaxMode = "NONE"
		q.TotalAmount = q.TaxableAmount
	}
	if err := s.quotations.FinalizeQuotation(q); err != nil {
		monitoring.BusinessEvents.WithLabelValues("quotation.finalized", "error").Inc()
		return nil, err
	}
	monitoring.BusinessEvents.WithLabelValues("quotation.finalized", "success").Inc()
	if s.documents != nil {
		docQ := *q
		docQ.CustomerPhone = utils.MaskPhone(q.CustomerPhone)
		document, documentErr := s.documents.SaveQuotation(&docQ)
		if documentErr != nil {
			// The quotation is already committed. Keep the business operation
			// successful and expose document generation as an operational error.
			log.Printf("quotation %s PDF generation failed: %v", q.ID, documentErr)
		} else if documentErr = s.quotations.CreateQuotationDocument(document); documentErr != nil {
			log.Printf("quotation %s document record failed: %v", q.ID, documentErr)
		} else {
			document.DownloadURL = "/api/v1/documents/" + document.ID + "/download"
			q.Document = document
		}
	}
	data := map[string]interface{}{"quotation_id": q.ID, "quotation_number": q.QuotationNumber, "public_code": q.PublicCode,
		"total": q.TotalAmount, "currency": q.Currency, "customer_email": q.CustomerEmail}
	data["destination"] = "/quotations/" + q.ID
	if q.Document != nil {
		data["document_url"] = q.Document.DownloadURL
	}
	queue.PublishBestEffort(queue.NotificationExchange, "notification.push", queue.Event{Type: "quotation.finalized", AggregateID: q.ID, RecipientID: q.CustomerID, Data: data})
	return q, nil
}

// Update replaces the editable contents of an issuer-owned quotation and
// regenerates its PDF. Accepted, rejected, and expired quotations are immutable.
func (s *Service) Update(issuerID, role, id string, req dto.FinalizeQuotationRequest) (*models.Quotation, error) {
	if role != "isp" && role != "technician" {
		return nil, ErrForbidden
	}
	if strings.TrimSpace(id) == "" || len(req.Items) == 0 || len(req.Items) > 100 {
		return nil, ErrInvalidQuotation
	}
	existing, err := s.quotations.GetQuotationByID(id)
	if err != nil {
		return nil, ErrNotFound
	}
	if existing.IssuerID != issuerID || existing.IssuerRole != role {
		return nil, ErrForbidden
	}
	now := time.Now().UTC()
	switch strings.ToUpper(existing.Status) {
	case "ACCEPTED", "REJECTED", "EXPIRED":
		return nil, fmt.Errorf("%w: this quotation can no longer be edited", ErrForbidden)
	}
	if existing.ExpiresAt != nil && !existing.ExpiresAt.After(now) {
		return nil, fmt.Errorf("%w: this quotation has expired and can no longer be edited", ErrForbidden)
	}
	if req.CustomerID != "" && req.CustomerID != existing.CustomerID {
		return nil, fmt.Errorf("%w: customer cannot be changed", ErrInvalidQuotation)
	}
	if req.RequestID != "" && req.RequestID != existing.RequestID {
		return nil, fmt.Errorf("%w: request cannot be changed", ErrInvalidQuotation)
	}

	q := *existing
	q.Items = nil
	q.Document = nil
	q.Subtotal = 0
	q.DiscountAmount = 0
	q.TaxableAmount = 0
	q.TaxAmount = 0
	q.TotalAmount = 0
	q.TaxEnabled = false
	q.TaxRate = 0
	q.TaxRateID = ""
	q.UpdatedAt = now
	q.Status = "FINALIZED"

	if address := strings.TrimSpace(req.CompanyAddress); address != "" {
		q.CompanyAddress = address
	}
	q.CompanyLogoURL = strings.TrimSpace(req.CompanyLogoURL)
	if q.CompanyLogoURL != "" {
		urls, validateErr := validation.MediaURLs([]string{q.CompanyLogoURL}, 1)
		if validateErr != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidQuotation, validateErr)
		}
		q.CompanyLogoURL = urls[0]
	}
	q.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))
	if q.Currency == "" {
		q.Currency = "KES"
	}
	q.TransportAmount = money(req.TransportAmount)
	if q.TransportAmount < 0 {
		return nil, ErrInvalidQuotation
	}
	q.TransportEnabled = q.TransportAmount > 0
	q.PaymentMethod = strings.ToUpper(strings.TrimSpace(req.PaymentMethod))
	if q.PaymentMethod == "" {
		q.PaymentMethod = "NONE"
	}
	if !validPayment(q.PaymentMethod) {
		return nil, fmt.Errorf("%w: unsupported payment method", ErrInvalidQuotation)
	}
	q.PaymentDetails, err = cleanPaymentDetails(req.PaymentDetails)
	if err != nil {
		return nil, err
	}
	q.Terms = cleanTerms(req.Terms)
	q.Notes = strings.TrimSpace(req.Notes)
	if len([]rune(q.Notes)) > 1500 {
		return nil, fmt.Errorf("%w: project description is too long", ErrInvalidQuotation)
	}
	q.Topology, err = cleanTopology(req.Topology)
	if err != nil {
		return nil, err
	}
	q.ExpiresAt = nil
	if req.ExpiresAt != "" {
		expires, parseErr := time.Parse(time.RFC3339, req.ExpiresAt)
		if parseErr != nil || !expires.After(now) {
			return nil, fmt.Errorf("%w: expires_at must be a future RFC3339 timestamp", ErrInvalidQuotation)
		}
		q.ExpiresAt = &expires
	}

	for _, input := range req.Items {
		item, itemErr := s.calculateItem(issuerID, q.ID, input, now)
		if itemErr != nil {
			return nil, itemErr
		}
		q.Items = append(q.Items, item)
		q.Subtotal = money(q.Subtotal + item.Amount)
		q.DiscountAmount = money(q.DiscountAmount + item.DiscountAmount)
	}
	q.TaxableAmount = money(q.Subtotal + q.TransportAmount)
	q.TaxMode = strings.ToUpper(strings.TrimSpace(req.TaxMode))
	if req.TaxRateID != "" || q.TaxMode != "" && q.TaxMode != "NONE" {
		if q.TaxMode != "EXCLUSIVE" && q.TaxMode != "INCLUSIVE" {
			return nil, fmt.Errorf("%w: tax_mode must be EXCLUSIVE or INCLUSIVE", ErrInvalidQuotation)
		}
		rate, rateErr := s.quotations.GetTaxRate(req.TaxRateID)
		if rateErr != nil {
			return nil, fmt.Errorf("%w: tax rate not found", ErrInvalidQuotation)
		}
		q.TaxEnabled = true
		q.TaxRateID = rate.ID
		q.TaxRate = rate.Rate
		if q.TaxMode == "EXCLUSIVE" {
			q.TaxAmount = money(q.TaxableAmount * q.TaxRate / 100)
			q.TotalAmount = money(q.TaxableAmount + q.TaxAmount)
		} else {
			q.TotalAmount = q.TaxableAmount
			q.TaxAmount = money(q.TotalAmount * q.TaxRate / (100 + q.TaxRate))
		}
	} else {
		q.TaxMode = "NONE"
		q.TotalAmount = q.TaxableAmount
	}
	if err = s.quotations.UpdateQuotation(&q); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrForbidden
		}
		return nil, err
	}
	if s.documents != nil {
		docQ := q
		docQ.CustomerPhone = utils.MaskPhone(q.CustomerPhone)
		document, documentErr := s.documents.SaveQuotation(&docQ)
		if documentErr != nil {
			log.Printf("quotation %s PDF regeneration failed: %v", q.ID, documentErr)
		} else if documentErr = s.quotations.CreateQuotationDocument(document); documentErr != nil {
			log.Printf("quotation %s document record update failed: %v", q.ID, documentErr)
		} else {
			document.DownloadURL = "/api/v1/documents/" + document.ID + "/download"
			q.Document = document
		}
	}
	queue.PublishBestEffort(queue.NotificationExchange, "notification.push", queue.Event{
		Type: "quotation.updated", AggregateID: q.ID, RecipientID: q.CustomerID,
		Data: map[string]interface{}{"quotation_id": q.ID, "quotation_number": q.QuotationNumber, "destination": "/quotations/" + q.ID},
	})
	return &q, nil
}

func (s *Service) calculateItem(issuerID, quotationID string, in dto.QuotationItemRequest, now time.Time) (*models.QuotationItem, error) {
	if strings.TrimSpace(in.Item) == "" || strings.TrimSpace(in.UnitID) == "" || in.Quantity <= 0 || in.UnitPrice < 0 {
		return nil, ErrInvalidQuotation
	}
	unit, err := s.quotations.GetUnit(in.UnitID, issuerID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid unit", ErrInvalidQuotation)
	}
	kind := strings.ToUpper(strings.TrimSpace(in.DiscountType))
	if kind == "" {
		kind = "NONE"
	}
	gross := money(in.Quantity * in.UnitPrice)
	discount := 0.0
	switch kind {
	case "NONE":
		if in.DiscountValue != 0 {
			return nil, ErrInvalidQuotation
		}
	case "FIXED":
		if in.DiscountValue < 0 || in.DiscountValue > gross {
			return nil, ErrInvalidQuotation
		}
		discount = money(in.DiscountValue)
	case "PERCENTAGE":
		if in.DiscountValue < 0 || in.DiscountValue > 100 {
			return nil, ErrInvalidQuotation
		}
		discount = money(gross * in.DiscountValue / 100)
	default:
		return nil, ErrInvalidQuotation
	}
	return &models.QuotationItem{ID: utils.GenerateID(), QuotationID: quotationID, Item: strings.TrimSpace(in.Item), Description: strings.TrimSpace(in.Description), UnitID: unit.ID, UnitName: unit.Name, UnitSymbol: unit.Symbol, Quantity: in.Quantity, UnitPrice: money(in.UnitPrice), GrossAmount: gross, DiscountType: kind, DiscountValue: in.DiscountValue, DiscountAmount: discount, Amount: money(gross - discount), CreatedAt: now}, nil
}

func (s *Service) enrichQuotation(q *models.Quotation) {
	if q == nil {
		return
	}
	if q.IssuerUsername == "" && s.users != nil && q.IssuerID != "" {
		if issuer, err := s.users.GetUserByID(q.IssuerID); err == nil && issuer != nil {
			q.IssuerUsername = issuer.Username
		}
	}
}

func (s *Service) GetForUser(id, userID, role string) (*models.Quotation, error) {
	q, err := s.quotations.GetQuotationByID(id)
	if err != nil {
		return nil, ErrNotFound
	}
	if q.IssuerID != userID && q.CustomerID != userID {
		return nil, ErrForbidden
	}
	s.enrichQuotation(q)
	isCustomer := userID == q.CustomerID
	isAccepted := strings.EqualFold(q.Status, "ACCEPTED")
	if !isCustomer && !isAccepted {
		q.CustomerPhone = utils.MaskPhone(q.CustomerPhone)
	}
	if document, err := s.quotations.GetDocumentForQuotation(q.ID, userID); err == nil {
		document.DownloadURL = "/api/v1/documents/" + document.ID + "/download"
		q.Document = document
	} else if s.documents != nil {
		docQ := *q
		if !isAccepted {
			docQ.CustomerPhone = utils.MaskPhone(q.CustomerPhone)
		}
		if doc, docErr := s.documents.SaveQuotation(&docQ); docErr == nil {
			if saveErr := s.quotations.CreateQuotationDocument(doc); saveErr == nil {
				doc.DownloadURL = "/api/v1/documents/" + doc.ID + "/download"
				q.Document = doc
			}
		}
	}
	return q, nil
}
func (s *Service) GetPublic(code string) (*models.Quotation, error) {
	q, err := s.quotations.GetQuotationByPublicCode(strings.ToUpper(strings.TrimSpace(code)))
	if err != nil {
		return nil, ErrNotFound
	}
	s.enrichQuotation(q)
	isAccepted := strings.EqualFold(q.Status, "ACCEPTED")
	if !isAccepted {
		q.CustomerPhone = utils.MaskPhone(q.CustomerPhone)
	}
	if document, err := s.quotations.GetDocumentByQuotation(q.ID); err == nil {
		document.DownloadURL = "/api/v1/documents/" + document.ID + "/download"
		q.Document = document
	} else if s.documents != nil {
		docQ := *q
		if !isAccepted {
			docQ.CustomerPhone = utils.MaskPhone(q.CustomerPhone)
		}
		if doc, docErr := s.documents.SaveQuotation(&docQ); docErr == nil {
			if saveErr := s.quotations.CreateQuotationDocument(doc); saveErr == nil {
				doc.DownloadURL = "/api/v1/documents/" + doc.ID + "/download"
				q.Document = doc
			}
		}
	}
	return q, nil
}

func (s *Service) GetDocument(documentID, userID string, public bool) (*models.Document, error) {
	d, err := s.quotations.GetDocumentForUser(documentID, userID, public)
	if err != nil {
		return nil, ErrNotFound
	}
	d.DownloadURL = "/api/v1/documents/" + d.ID + "/download"
	return d, nil
}
func (s *Service) List(userID, role, status string, limit int) ([]*models.Quotation, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	items, err := s.quotations.ListQuotations(userID, role, strings.ToUpper(strings.TrimSpace(status)), limit)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		s.enrichQuotation(item)
		if (role == "isp" || role == "technician" || item.IssuerID == userID) && !strings.EqualFold(item.Status, "ACCEPTED") {
			item.CustomerPhone = utils.MaskPhone(item.CustomerPhone)
		}
	}
	return items, nil
}
func (s *Service) Respond(customerID, id, status string) error {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status != "ACCEPTED" && status != "REJECTED" {
		return ErrInvalidQuotation
	}
	if err := s.quotations.UpdateQuotationStatus(id, customerID, status); err != nil {
		return ErrNotFound
	}
	if status == "ACCEPTED" && s.documents != nil {
		if q, err := s.quotations.GetQuotationByID(id); err == nil && q != nil {
			s.enrichQuotation(q)
			if doc, docErr := s.documents.SaveQuotation(q); docErr == nil {
				_ = s.quotations.CreateQuotationDocument(doc)
			}
		}
	}
	return nil
}
func (s *Service) Units(issuerID, query string, limit int) ([]*models.QuotationUnit, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	return s.quotations.ListUnits(issuerID, strings.TrimSpace(query), limit)
}
func (s *Service) CreateUnit(issuerID string, req dto.CustomUnitRequest) (*models.QuotationUnit, error) {
	u := &models.QuotationUnit{ID: utils.GenerateID(), Name: strings.TrimSpace(req.Name), SingularName: strings.TrimSpace(req.SingularName), PluralName: strings.TrimSpace(req.PluralName), Symbol: strings.TrimSpace(req.Symbol)}
	if u.Name == "" || u.SingularName == "" || u.PluralName == "" {
		return nil, ErrInvalidQuotation
	}
	if err := s.quotations.CreateUnit(u, issuerID); err != nil {
		return nil, err
	}
	return u, nil
}

func publicCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i := range buf {
		buf[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return "ILO" + string(buf), nil
}
func (s *Service) uniquePublicCode() (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		code, err := publicCode()
		if err != nil {
			return "", err
		}
		exists, err := s.quotations.PublicCodeExists(code)
		if err != nil {
			return "", err
		}
		if !exists {
			return code, nil
		}
	}
	return "", errors.New("failed to allocate unique quotation public code")
}
func money(v float64) float64 { return math.Round((v+1e-9)*100) / 100 }
func validPayment(v string) bool {
	switch v {
	case "NONE", "TILL", "PAYBILL", "BANK", "CASH", "OTHER":
		return true
	}
	return false
}
func cleanTerms(in []string) []string {
	out := []string{}
	for _, v := range in {
		if len(out) >= 20 {
			break
		}
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, string([]rune(v)[:min(len([]rune(v)), 500)]))
		}
	}
	return out
}

func cleanPaymentDetails(in map[string]string) (map[string]string, error) {
	if len(in) > 8 {
		return nil, fmt.Errorf("%w: too many payment fields", ErrInvalidQuotation)
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if key == "" || len(key) > 64 || len([]rune(value)) > 160 {
			return nil, fmt.Errorf("%w: invalid payment details", ErrInvalidQuotation)
		}
		if value != "" {
			out[key] = value
		}
	}
	return out, nil
}

func joinLocation(parts ...string) string {
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			clean = append(clean, part)
		}
	}
	return strings.Join(clean, ", ")
}

func cleanTopology(in *dto.QuotationTopologyRequest) (*models.QuotationTopology, error) {
	if in == nil || len(in.Nodes) == 0 {
		return nil, nil
	}
	if len(in.Nodes) > 40 || len(in.Links) > 80 || len([]rune(in.Title)) > 120 {
		return nil, fmt.Errorf("%w: network topology is too large", ErrInvalidQuotation)
	}
	allowedTypes := map[string]bool{
		"router": true, "access_point": true, "radio": true,
		"switch": true, "building": true, "client": true,
		"server": true, "internet": true, "other": true,
	}
	out := &models.QuotationTopology{Title: strings.TrimSpace(in.Title)}
	ids := make(map[string]bool, len(in.Nodes))
	for _, node := range in.Nodes {
		id := strings.TrimSpace(node.ID)
		kind := strings.ToLower(strings.TrimSpace(node.Type))
		label := strings.TrimSpace(node.Label)
		if id == "" || len(id) > 64 || ids[id] || !allowedTypes[kind] || label == "" || len([]rune(label)) > 80 || node.X < 0 || node.X > 1 || node.Y < 0 || node.Y > 1 {
			return nil, fmt.Errorf("%w: invalid topology node", ErrInvalidQuotation)
		}
		ids[id] = true
		out.Nodes = append(out.Nodes, &models.QuotationTopologyNode{ID: id, Type: kind, Label: label, X: node.X, Y: node.Y})
	}
	seenLinks := map[string]bool{}
	for _, link := range in.Links {
		from, to := strings.TrimSpace(link.From), strings.TrimSpace(link.To)
		kind := strings.ToLower(strings.TrimSpace(link.Type))
		if kind == "" {
			kind = "wireless"
		}
		if !ids[from] || !ids[to] || from == to || (kind != "wireless" && kind != "ethernet") {
			return nil, fmt.Errorf("%w: invalid topology link", ErrInvalidQuotation)
		}
		key := from + "\x00" + to + "\x00" + kind
		reverse := to + "\x00" + from + "\x00" + kind
		if seenLinks[key] || seenLinks[reverse] {
			continue
		}
		seenLinks[key] = true
		out.Links = append(out.Links, &models.QuotationTopologyLink{From: from, To: to, Type: kind})
	}
	return out, nil
}
