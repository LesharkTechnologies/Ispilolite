package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"ispilolite/pkg/database"
)

func TestMeaningfulReason(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		expected bool
	}{
		{"Too short", "short", false},
		{"Repeated single char", "aaaaaaaaaaaaaaaaaaaaaaaaa", false},
		{"Low unique characters", "abababababababababababab", false},
		{"Valid substantive reason", "This billing listing has domain misconfiguration and incorrect support contact details", true},
		{"Substantive Kenyan ISP reason", "Authorized representative of Safaricom ISP billing platform Kenya office", true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := meaningfulReason(c.input)
			if got != c.expected {
				t.Errorf("meaningfulReason(%q) = %v; want %v", c.input, got, c.expected)
			}
		})
	}
}

func TestProtectionExpiry(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)

	exp30d, err := protectionExpiry(now, "30d")
	if err != nil || !exp30d.Equal(now.Add(30*24*time.Hour)) {
		t.Fatalf("unexpected 30d expiry: %v, %v", exp30d, err)
	}

	exp3mo, err := protectionExpiry(now, "3mo")
	if err != nil || !exp3mo.Equal(now.AddDate(0, 3, 0)) {
		t.Fatalf("unexpected 3mo expiry: %v, %v", exp3mo, err)
	}

	exp6mo, err := protectionExpiry(now, "6mo")
	if err != nil || !exp6mo.Equal(now.AddDate(0, 6, 0)) {
		t.Fatalf("unexpected 6mo expiry: %v, %v", exp6mo, err)
	}

	exp1yr, err := protectionExpiry(now, "1yr")
	if err != nil || !exp1yr.Equal(now.AddDate(1, 0, 0)) {
		t.Fatalf("unexpected 1yr expiry: %v, %v", exp1yr, err)
	}

	if _, err := protectionExpiry(now, "invalid"); err == nil {
		t.Fatal("expected error for invalid term")
	}
}

func TestBillingNotificationMandatoryRules(t *testing.T) {
	mandatory := []string{
		"ownership_transfer",
		"claim_decision",
		"fraud_investigation",
		"dispute_notice",
	}

	for _, cat := range mandatory {
		if !mandatoryBillingNotificationCategories[cat] {
			t.Errorf("expected %s to be mandatory", cat)
		}
	}

	optional := []string{
		"protection_expiry",
		"directory_updates",
	}

	for _, cat := range optional {
		if mandatoryBillingNotificationCategories[cat] {
			t.Errorf("expected %s to be optional", cat)
		}
	}
}

// TestBillingAuditImmutabilityDatabase tests that PostgreSQL triggers strictly
// enforce append-only constraints on billing_audit_logs (preventing UPDATE, DELETE, TRUNCATE).
func TestBillingAuditImmutabilityDatabase(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping database integration test")
	}
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("DATABASE_READ_URL", dsn)
	t.Setenv("SKIP_MIGRATIONS", "true")
	if err := database.InitDB("../../config/config.yaml"); err != nil {
		t.Fatal(err)
	}
	defer database.CloseDB()

	ctx := context.Background()
	db := database.GetWriter()

	logID := uuid.NewString()
	_, err := db.ExecContext(ctx, `
		INSERT INTO billing_audit_logs(id, action, target_type, target_id, reason, metadata, created_at)
		VALUES($1, 'test.create', 'billing_system', gen_random_uuid(), 'Audit log creation test', '{}'::jsonb, now())`,
		logID)
	if err != nil {
		t.Fatalf("inserting audit log should succeed: %v", err)
	}

	// UPDATE must be rejected by trigger
	_, err = db.ExecContext(ctx, `UPDATE billing_audit_logs SET reason = 'Tampered' WHERE id = $1`, logID)
	if err == nil || !strings.Contains(err.Error(), "billing audit logs are append-only") {
		t.Fatalf("expected append-only error on UPDATE, got: %v", err)
	}

	// DELETE must be rejected by trigger
	_, err = db.ExecContext(ctx, `DELETE FROM billing_audit_logs WHERE id = $1`, logID)
	if err == nil || !strings.Contains(err.Error(), "billing audit logs are append-only") {
		t.Fatalf("expected append-only error on DELETE, got: %v", err)
	}
}
