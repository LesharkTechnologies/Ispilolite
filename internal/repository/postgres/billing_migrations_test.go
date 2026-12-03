package postgres

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These checks deliberately validate the irreversible security guarantees in
// migrations without requiring a developer's local PostgreSQL instance.
func TestBillingSecurityMigrationsContainRequiredGuards(t *testing.T) {
	root := filepath.Join("..", "..", "..", "migrations")
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(data)
	}
	security := read("0053_billing_security_hardening.sql")
	for _, required := range []string{"billing_audit_logs_immutable", "BEFORE UPDATE OR DELETE", "billing_claims_claimant_created_idx"} {
		if !strings.Contains(security, required) {
			t.Fatalf("0053 missing %q", required)
		}
	}
	operational := read("0054_billing_audit_fraud_and_notifications.sql")
	for _, required := range []string{"BEFORE TRUNCATE", "billing_notification_preferences", "billing_outbox_idempotency_uidx", "is_fraud_report"} {
		if !strings.Contains(operational, required) {
			t.Fatalf("0054 missing %q", required)
		}
	}
}

func TestBillingDeliveryTemplateAndCategory(t *testing.T) {
	if got := billingDeliveryTemplate("billing.protection.expired"); got != "billing_protection_expired" {
		t.Fatalf("template=%q", got)
	}
	if got := billingNotificationCategory("billing.claim.response"); got != "dispute_notice" {
		t.Fatalf("category=%q", got)
	}
	if got := billingNotificationCategory("billing.protection.activated"); got != "protection_expiry" {
		t.Fatalf("category=%q", got)
	}
}
