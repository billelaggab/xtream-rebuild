package migrate_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"xtream-rebuild/internal/api"
	"xtream-rebuild/internal/migrate"
	"xtream-rebuild/internal/platform/config"
	"xtream-rebuild/internal/platform/db"
)

// TestRunIntegration exercises the full migration against a real legacy copy
// and a disposable target database:
//
//	XTREAM_MIGRATE_SOURCE_DSN=user:pass@tcp(...)/legacy_copy?parseTime=true&charset=utf8mb4&loc=UTC
//	XTREAM_MIGRATE_TARGET_DSN=user:pass@tcp(...)/target_test?parseTime=true&multiStatements=true&charset=utf8mb4&loc=UTC
//
// The target database is wiped (all tables dropped), migrated, bootstrapped
// like the API would do in production, then used for dry-run, apply and an
// idempotent re-run.
func TestRunIntegration(t *testing.T) {
	sourceDSN := os.Getenv("XTREAM_MIGRATE_SOURCE_DSN")
	targetDSN := os.Getenv("XTREAM_MIGRATE_TARGET_DSN")
	if sourceDSN == "" || targetDSN == "" {
		t.Skip("XTREAM_MIGRATE_SOURCE_DSN / XTREAM_MIGRATE_TARGET_DSN not set; skipping migration integration test")
	}
	if sameDatabase(t, sourceDSN, targetDSN) {
		t.Fatal("source and target DSNs must point to different databases; target is wiped by this test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	source, err := db.Open(ctx, sourceDSN)
	if err != nil {
		t.Fatalf("open source: %v", err)
	}
	defer source.Close()

	target, err := db.Open(ctx, targetDSN)
	if err != nil {
		t.Fatalf("open target: %v", err)
	}
	defer target.Close()

	resetTables(t, target)
	migrationsDir := filepath.Join("..", "..", "migrations")
	if err := db.Migrate(ctx, target, migrationsDir); err != nil {
		t.Fatalf("migrate target schema: %v", err)
	}
	cfg := config.Config{
		DBDSN:                  targetDSN,
		MigrationsDir:          migrationsDir,
		PublicHost:             "example.test",
		PublicHTTPPort:         "8080",
		InternalToken:          "test-internal-token",
		BootstrapAdminUser:     "bootstrap_admin",
		BootstrapAdminPassword: "bootstrap-pass",
	}
	if err := api.Bootstrap(ctx, target, cfg); err != nil {
		t.Fatalf("bootstrap target: %v", err)
	}

	baseline := tableCounts(t, target, []string{
		"subscribers", "staff_accounts", "streams", "series", "episodes",
		"bouquets", "packages", "servers", "epg_sources", "epg_programmes",
		"blocked_entities", "migration_runs",
	})
	sourceCounts := map[string]int{
		"users":      countIfExists(t, source, "users"),
		"reg_users":  countIfExists(t, source, "reg_users"),
		"streams":    countIfExists(t, source, "streams"),
		"series":     countIfExists(t, source, "series"),
		"bouquets":   countIfExists(t, source, "bouquets"),
		"packages":   countIfExists(t, source, "packages"),
		"servers":    countIfExists(t, source, "streaming_servers"),
		"epg":        countIfExists(t, source, "epg"),
		"epg_data":   countIfExists(t, source, "epg_data"),
		"blocked_ip": countIfExists(t, source, "blocked_ips"),
	}
	if sourceCounts["users"] == 0 {
		t.Fatal("source database has no legacy users rows")
	}

	// --- dry-run: report matches apply but target is untouched ------------
	dry, err := migrate.Run(ctx, migrate.Options{
		SourceDSN: sourceDSN, TargetDSN: targetDSN, SourceLabel: "integration",
	})
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if dry.Mode != "dry-run" || dry.Applied {
		t.Fatalf("dry-run report flags wrong: mode=%q applied=%v", dry.Mode, dry.Applied)
	}
	if dry.SectionByName("subscribers") == nil {
		t.Fatal("dry-run report missing subscribers section")
	}
	if got := dry.SectionByName("subscribers").Inserted; got != sourceCounts["users"] {
		t.Fatalf("dry-run subscribers inserted = %d, want %d", got, sourceCounts["users"])
	}
	if got := tableCounts(t, target, keysOf(baseline)); !equalCounts(got, baseline) {
		t.Fatalf("dry-run modified target: before=%v after=%v", baseline, got)
	}

	// --- apply ------------------------------------------------------------
	rep, err := migrate.Run(ctx, migrate.Options{
		SourceDSN: sourceDSN, TargetDSN: targetDSN, SourceLabel: "integration", Apply: true,
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rep.Mode != "apply" || !rep.Applied {
		t.Fatalf("apply report flags wrong: mode=%q applied=%v", rep.Mode, rep.Applied)
	}
	if rep.WarningCount < len(rep.Warnings) {
		t.Fatalf("warning_count %d < len(warnings) %d", rep.WarningCount, len(rep.Warnings))
	}
	for _, name := range []string{"subscribers", "staff_accounts", "streams", "series", "bouquets", "packages", "servers", "epg_sources"} {
		sec := rep.SectionByName(name)
		if sec == nil {
			t.Fatalf("apply report missing section %q", name)
		}
		if sec.Source == 0 {
			t.Fatalf("apply report section %q saw no legacy rows", name)
		}
	}
	if got := rep.SectionByName("subscribers").Inserted; got != sourceCounts["users"] {
		t.Fatalf("subscribers inserted = %d, want %d", got, sourceCounts["users"])
	}
	if got := rep.SectionByName("staff_accounts").Inserted; got != sourceCounts["reg_users"] {
		t.Fatalf("staff_accounts inserted = %d, want %d", got, sourceCounts["reg_users"])
	}

	applied := tableCounts(t, target, keysOf(baseline))
	if applied["subscribers"] < sourceCounts["users"] {
		t.Fatalf("subscribers count %d < source users %d", applied["subscribers"], sourceCounts["users"])
	}
	if applied["epg_programmes"] == 0 && sourceCounts["epg_data"] > 0 {
		t.Fatalf("no EPG programmes imported from %d legacy rows", sourceCounts["epg_data"])
	}
	if applied["blocked_entities"] < sourceCounts["blocked_ip"] {
		t.Fatalf("blocked_entities count %d < legacy blocked IPs %d", applied["blocked_entities"], sourceCounts["blocked_ip"])
	}
	if applied["migration_runs"] != 1 {
		t.Fatalf("migration_runs count = %d, want 1", applied["migration_runs"])
	}

	// Every imported subscriber must carry a legacy link and a non-empty hash.
	var bad int
	if err := target.QueryRowContext(ctx, `SELECT COUNT(*) FROM subscribers WHERE legacy_id IS NULL OR password_hash = ''`).Scan(&bad); err != nil {
		t.Fatalf("check subscribers: %v", err)
	}
	if bad != 0 {
		t.Fatalf("%d imported subscribers are missing legacy_id or password_hash", bad)
	}
	var importedStaff int
	if err := target.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff_accounts WHERE legacy_id IS NOT NULL AND password_hash <> ''`).Scan(&importedStaff); err != nil {
		t.Fatalf("check staff: %v", err)
	}
	if importedStaff != sourceCounts["reg_users"] {
		t.Fatalf("imported staff linked via legacy_id = %d, want %d", importedStaff, sourceCounts["reg_users"])
	}

	// Referential sanity across the migrated graph.
	orphanQueries := []string{
		`SELECT COUNT(*) FROM subscribers s LEFT JOIN staff_accounts a ON a.id = s.reseller_id WHERE s.reseller_id IS NOT NULL AND a.id IS NULL`,
		`SELECT COUNT(*) FROM subscribers s LEFT JOIN packages p ON p.id = s.package_id WHERE s.package_id IS NOT NULL AND p.id IS NULL`,
		`SELECT COUNT(*) FROM package_bouquets pb LEFT JOIN bouquets b ON b.id = pb.bouquet_id WHERE b.id IS NULL`,
		`SELECT COUNT(*) FROM bouquet_items bi LEFT JOIN streams st ON st.id = bi.stream_id WHERE st.id IS NULL`,
		`SELECT COUNT(*) FROM bouquet_series bs LEFT JOIN series se ON se.id = bs.series_id WHERE se.id IS NULL`,
		`SELECT COUNT(*) FROM episodes e LEFT JOIN series se ON se.id = e.series_id WHERE se.id IS NULL`,
		`SELECT COUNT(*) FROM mag_devices d LEFT JOIN subscribers s ON s.id = d.subscriber_id WHERE s.id IS NULL`,
		`SELECT COUNT(*) FROM enigma_devices d LEFT JOIN subscribers s ON s.id = d.subscriber_id WHERE s.id IS NULL`,
		`SELECT COUNT(*) FROM epg_programmes p LEFT JOIN epg_channels c ON c.xmltv_id = p.epg_channel_id WHERE c.xmltv_id IS NULL`,
		`SELECT COUNT(*) FROM staff_accounts a LEFT JOIN staff_accounts p ON p.id = a.parent_id WHERE a.parent_id IS NOT NULL AND p.id IS NULL`,
	}
	for _, q := range orphanQueries {
		var n int
		if err := target.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatalf("orphan check %q: %v", q, err)
		}
		if n != 0 {
			t.Fatalf("orphan check returned %d rows: %s", n, q)
		}
	}

	// The run row stores parseable section JSON.
	var sectionsRaw string
	if err := target.QueryRowContext(ctx, `SELECT sections FROM migration_runs ORDER BY id DESC LIMIT 1`).Scan(&sectionsRaw); err != nil {
		t.Fatalf("read migration_runs: %v", err)
	}
	var sections []migrate.Section
	if err := json.Unmarshal([]byte(sectionsRaw), &sections); err != nil {
		t.Fatalf("decode migration_runs.sections: %v", err)
	}
	if len(sections) == 0 {
		t.Fatal("migration_runs.sections is empty")
	}

	// --- idempotent re-run ------------------------------------------------
	again, err := migrate.Run(ctx, migrate.Options{
		SourceDSN: sourceDSN, TargetDSN: targetDSN, SourceLabel: "integration", Apply: true,
	})
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	for _, sec := range again.Sections {
		if sec.Inserted != 0 || sec.Updated != 0 {
			t.Fatalf("re-run changed section %s: inserted=%d updated=%d", sec.Name, sec.Inserted, sec.Updated)
		}
	}
	rerunCounts := tableCounts(t, target, keysOf(applied))
	if rerunCounts["migration_runs"] != 2 {
		t.Fatalf("migration_runs count after re-run = %d, want 2", rerunCounts["migration_runs"])
	}
	delete(rerunCounts, "migration_runs")
	appliedNoRuns := applied
	delete(appliedNoRuns, "migration_runs")
	if !equalCounts(rerunCounts, appliedNoRuns) {
		t.Fatalf("re-run changed row counts: before=%v after=%v", appliedNoRuns, rerunCounts)
	}
}

func sameDatabase(t *testing.T, sourceDSN, targetDSN string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s, err := db.Open(ctx, sourceDSN)
	if err != nil {
		t.Fatalf("open source: %v", err)
	}
	defer s.Close()
	d, err := db.Open(ctx, targetDSN)
	if err != nil {
		t.Fatalf("open target: %v", err)
	}
	defer d.Close()
	var a, b string
	_ = s.QueryRowContext(ctx, `SELECT DATABASE()`).Scan(&a)
	_ = d.QueryRowContext(ctx, `SELECT DATABASE()`).Scan(&b)
	return strings.EqualFold(a, b)
}

func resetTables(t *testing.T, conn *sql.DB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := conn.QueryContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatalf("scan table: %v", err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	if _, err := conn.ExecContext(ctx, `SET FOREIGN_KEY_CHECKS = 0`); err != nil {
		t.Fatalf("disable fk checks: %v", err)
	}
	for _, name := range tables {
		if _, err := conn.ExecContext(ctx, "DROP TABLE IF EXISTS `"+strings.ReplaceAll(name, "`", "``")+"`"); err != nil {
			t.Fatalf("drop %s: %v", name, err)
		}
	}
	if _, err := conn.ExecContext(ctx, `SET FOREIGN_KEY_CHECKS = 1`); err != nil {
		t.Fatalf("enable fk checks: %v", err)
	}
}

func tableCounts(t *testing.T, conn *sql.DB, tables []string) map[string]int {
	t.Helper()
	out := make(map[string]int, len(tables))
	for _, name := range tables {
		var n int
		if err := conn.QueryRow("SELECT COUNT(*) FROM `" + name + "`").Scan(&n); err != nil {
			t.Fatalf("count %s: %v", name, err)
		}
		out[name] = n
	}
	return out
}

func countIfExists(t *testing.T, conn *sql.DB, table string) int {
	t.Helper()
	var exists int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?`, table).Scan(&exists); err != nil {
		t.Fatalf("check table %s: %v", table, err)
	}
	if exists == 0 {
		return 0
	}
	var n int
	if err := conn.QueryRow("SELECT COUNT(*) FROM `" + table + "`").Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func equalCounts(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
