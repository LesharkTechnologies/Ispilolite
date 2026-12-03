package postgres

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContentAndReleaseMigrationGuards(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "0056_content_pages_and_app_releases.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	migration := string(data)
	for _, required := range []string{
		"CREATE TABLE IF NOT EXISTS content_pages",
		"CREATE TABLE IF NOT EXISTS app_releases",
		"app_releases_one_current_idx",
		"WHERE is_current AND status = 'published'",
		"'about-us'",
		"'terms'",
		"'privacy'",
		"'security'",
		"'user-registration'",
		"'customer-security'",
		"'user-logout'",
		"ON CONFLICT (slug) DO NOTHING",
	} {
		if !strings.Contains(migration, required) {
			t.Fatalf("migration missing %q", required)
		}
	}
	if strings.Contains(migration, "DROP TABLE") {
		t.Fatal("content migration must not drop existing data")
	}
}
