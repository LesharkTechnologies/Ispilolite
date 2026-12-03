package quotation

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ispilolite/api/dto"
	"ispilolite/internal/models"
	"ispilolite/pkg/documents"
)

type stubQuotationRepo struct {
	quotations map[string]*models.Quotation
	documents  map[string]*models.Document
	unit       *models.QuotationUnit
}

func newStubQuotationRepo() *stubQuotationRepo {
	return &stubQuotationRepo{
		quotations: map[string]*models.Quotation{},
		documents:  map[string]*models.Document{},
		unit: &models.QuotationUnit{
			ID:           "unit-1",
			Name:         "Piece",
			SingularName: "piece",
			PluralName:   "pieces",
			Symbol:       "pc",
			IsSystem:     true,
		},
	}
}

func (r *stubQuotationRepo) NextQuotationNumber(at time.Time) (string, error) {
	return "QT-2026-11-00001", nil
}
func (r *stubQuotationRepo) PublicCodeExists(code string) (bool, error) { return false, nil }
func (r *stubQuotationRepo) FinalizeQuotation(q *models.Quotation) error {
	cp := *q
	r.quotations[q.ID] = &cp
	return nil
}
func (r *stubQuotationRepo) UpdateQuotation(q *models.Quotation) error {
	cp := *q
	r.quotations[q.ID] = &cp
	return nil
}
func (r *stubQuotationRepo) GetQuotationByID(id string) (*models.Quotation, error) {
	q, ok := r.quotations[id]
	if !ok {
		return nil, errors.New("not found")
	}
	cp := *q
	return &cp, nil
}
func (r *stubQuotationRepo) GetQuotationByPublicCode(code string) (*models.Quotation, error) {
	return nil, errors.New("not found")
}
func (r *stubQuotationRepo) ListQuotations(userID, role, status string, limit int) ([]*models.Quotation, error) {
	return nil, nil
}
func (r *stubQuotationRepo) UpdateQuotationStatus(id, customerID, status string) error { return nil }
func (r *stubQuotationRepo) GetUnit(unitID, issuerID string) (*models.QuotationUnit, error) {
	if unitID == r.unit.ID {
		return r.unit, nil
	}
	return nil, errors.New("not found")
}
func (r *stubQuotationRepo) ListUnits(issuerID, query string, limit int) ([]*models.QuotationUnit, error) {
	return []*models.QuotationUnit{r.unit}, nil
}
func (r *stubQuotationRepo) CreateUnit(unit *models.QuotationUnit, issuerID string) error { return nil }
func (r *stubQuotationRepo) GetTaxRate(id string) (*models.TaxRate, error) {
	return &models.TaxRate{ID: "tax-1", Name: "VAT", Rate: 16}, nil
}
func (r *stubQuotationRepo) CanQuoteRequest(requestID, issuerID, customerID string) (bool, error) {
	return true, nil
}
func (r *stubQuotationRepo) GetDocumentForUser(documentID, userID string, public bool) (*models.Document, error) {
	return nil, errors.New("not found")
}
func (r *stubQuotationRepo) GetDocumentForQuotation(quotationID, userID string) (*models.Document, error) {
	if d, ok := r.documents[quotationID]; ok {
		return d, nil
	}
	return nil, errors.New("not found")
}
func (r *stubQuotationRepo) GetDocumentByQuotation(quotationID string) (*models.Document, error) {
	if d, ok := r.documents[quotationID]; ok {
		return d, nil
	}
	return nil, errors.New("not found")
}
func (r *stubQuotationRepo) CreateQuotationDocument(doc *models.Document) error {
	if existing, ok := r.documents[doc.QuotationID]; ok {
		doc.ID = existing.ID
	}
	cp := *doc
	r.documents[doc.QuotationID] = &cp
	return nil
}

func TestUpdateQuotationEnforcesIssuerStatusExpiryAndRegeneratesSamePDF(t *testing.T) {
	repo := newStubQuotationRepo()
	future := time.Now().UTC().Add(7 * 24 * time.Hour)
	repo.quotations["q-1"] = &models.Quotation{
		ID:              "q-1",
		PublicCode:      "PUB123",
		QuotationNumber: "QT-2026-11-00001",
		IssuerID:        "isp-1",
		IssuerRole:      "isp",
		CustomerID:      "cust-1",
		RequestID:       "req-1",
		CompanyName:     "FastNet",
		CustomerName:    "Jane Doe",
		Currency:        "KES",
		Status:          "FINALIZED",
		ExpiresAt:       &future,
		CreatedAt:       time.Now().UTC().Add(-time.Hour),
	}
	store := &documents.Store{Root: t.TempDir()}
	initialDoc, err := store.SaveQuotation(repo.quotations["q-1"])
	if err != nil {
		t.Fatalf("SaveQuotation: %v", err)
	}
	initialDocID := initialDoc.ID
	if err := repo.CreateQuotationDocument(initialDoc); err != nil {
		t.Fatalf("CreateQuotationDocument: %v", err)
	}

	svc := NewServiceWithDocuments(repo, nil, store)
	validReq := dto.FinalizeQuotationRequest{
		CustomerID:      "cust-1",
		RequestID:       "req-1",
		Currency:        "KES",
		TransportAmount: 500,
		Notes:           "Updated installation scope",
		Items: []dto.QuotationItemRequest{
			{Item: "Router", UnitID: "unit-1", Quantity: 2, UnitPrice: 3500},
		},
	}

	// Non-issuer and wrong role are blocked.
	if _, err := svc.Update("isp-other", "isp", "q-1", validReq); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-issuer, got %v", err)
	}
	if _, err := svc.Update("isp-1", "technician", "q-1", validReq); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for mismatched role, got %v", err)
	}
	if _, err := svc.Update("cust-1", "customer", "q-1", validReq); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for customer, got %v", err)
	}

	// Issuer can update and regenerates the same PDF document ID and path.
	updated, err := svc.Update("isp-1", "isp", "q-1", validReq)
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if updated.TotalAmount != 7500 {
		t.Fatalf("expected total 7500, got %.2f", updated.TotalAmount)
	}
	if updated.Document == nil {
		t.Fatal("expected regenerated document")
	}
	if updated.Document.ID != initialDocID {
		t.Fatalf("expected same document ID %s, got %s", initialDocID, updated.Document.ID)
	}
	expectedPath := filepath.Join(store.Root, "q-1.pdf")
	if updated.Document.StoragePath != expectedPath {
		t.Fatalf("expected same PDF path %s, got %s", expectedPath, updated.Document.StoragePath)
	}
	if info, statErr := os.Stat(expectedPath); statErr != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty PDF on disk at %s: %v", expectedPath, statErr)
	}

	// Blocked after ACCEPTED, REJECTED, EXPIRED, or past ExpiresAt.
	for _, status := range []string{"ACCEPTED", "REJECTED", "EXPIRED"} {
		repo.quotations["q-1"].Status = status
		if _, err := svc.Update("isp-1", "isp", "q-1", validReq); !errors.Is(err, ErrForbidden) {
			t.Fatalf("expected ErrForbidden for status %s, got %v", status, err)
		}
	}

	past := time.Now().UTC().Add(-time.Minute)
	repo.quotations["q-1"].Status = "FINALIZED"
	repo.quotations["q-1"].ExpiresAt = &past
	if _, err := svc.Update("isp-1", "isp", "q-1", validReq); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for past ExpiresAt, got %v", err)
	}
}
