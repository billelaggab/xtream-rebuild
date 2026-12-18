// Command migrate imports a legacy Xtream UI database into the rebuild schema.
//
// By default it runs in dry-run mode: every step executes inside a single
// target transaction that is rolled back at the end, producing a full report
// of what would change. Pass --apply to commit the changes.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"xtream-rebuild/internal/migrate"
	"xtream-rebuild/internal/platform/db"
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	var (
		sourceDSN   = flag.String("source-dsn", envOr("MIGRATE_SOURCE_DSN", ""), "legacy database DSN (env MIGRATE_SOURCE_DSN)")
		targetDSN   = flag.String("target-dsn", envOr("MIGRATE_TARGET_DSN", envOr("DB_DSN", "")), "target database DSN (env MIGRATE_TARGET_DSN or DB_DSN)")
		sourceLabel = flag.String("source-label", envOr("MIGRATE_SOURCE_LABEL", ""), "label stored with the migration run")
		applyFlag   = flag.Bool("apply", false, "commit changes to the target database")
		dryRunFlag  = flag.Bool("dry-run", false, "force dry-run mode (default when --apply is not given)")
		autoMigrate = flag.Bool("migrate-target", false, "apply pending target schema migrations before running")
		migrations  = flag.String("migrations-dir", envOr("MIGRATIONS_DIR", "migrations"), "directory holding target .sql migrations")
		jsonOut     = flag.Bool("json", false, "print the report as JSON instead of a table")
		reportPath  = flag.String("report", "", "write the JSON report to this file")
		showVersion = flag.Bool("version", false, "print the migrate tool version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println("xtream migrate", migrate.Version)
		return
	}
	if *applyFlag && *dryRunFlag {
		fmt.Fprintln(os.Stderr, "error: --apply and --dry-run cannot be combined")
		os.Exit(2)
	}
	if *sourceDSN == "" {
		fmt.Fprintln(os.Stderr, "error: --source-dsn (or MIGRATE_SOURCE_DSN) is required")
		os.Exit(2)
	}
	if *targetDSN == "" {
		fmt.Fprintln(os.Stderr, "error: --target-dsn (or MIGRATE_TARGET_DSN / DB_DSN) is required")
		os.Exit(2)
	}
	apply := *applyFlag && !*dryRunFlag

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *autoMigrate {
		conn, err := db.Open(ctx, *targetDSN)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: open target database: %v\n", err)
			os.Exit(2)
		}
		if err := db.Migrate(ctx, conn, *migrations); err != nil {
			_ = conn.Close()
			fmt.Fprintf(os.Stderr, "error: migrate target schema: %v\n", err)
			os.Exit(2)
		}
		_ = conn.Close()
	}

	rep, err := migrate.Run(ctx, migrate.Options{
		SourceDSN:   *sourceDSN,
		TargetDSN:   *targetDSN,
		Apply:       apply,
		SourceLabel: *sourceLabel,
		Now:         time.Now().UTC(),
	})
	if err != nil {
		if rep != nil && !*jsonOut {
			fmt.Print(rep.Summary())
		}
		fmt.Fprintf(os.Stderr, "migration failed: %v\n", err)
		os.Exit(2)
	}

	if rep != nil && *reportPath != "" {
		body, merr := json.MarshalIndent(rep, "", "  ")
		if merr != nil {
			fmt.Fprintf(os.Stderr, "error: encode report: %v\n", merr)
			os.Exit(2)
		}
		if werr := os.WriteFile(*reportPath, append(body, '\n'), 0o600); werr != nil {
			fmt.Fprintf(os.Stderr, "error: write report %q: %v\n", *reportPath, werr)
			os.Exit(2)
		}
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(os.Stderr, "error: encode report: %v\n", err)
			os.Exit(2)
		}
	} else if rep != nil {
		fmt.Print(rep.Summary())
	}

	if rep != nil {
		for _, sec := range rep.Sections {
			if sec.Failed > 0 {
				os.Exit(1)
			}
		}
	}
}
